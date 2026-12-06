package standreset

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
)

// SecurityStore — вызовы SecurityService, нужные сбросу прав (обёртки N8 в *ngp.Conn).
type SecurityStore interface {
	Roles(ctx context.Context) ([]ngp.Role, error)
	Users(ctx context.Context, page ngp.UserPage) (ngp.UsersPage, error)
	ChangeSecurityConfig(ctx context.Context, change ngp.SecurityChange) error
	SetGlobalPermissions(ctx context.Context, permissions map[string]ngp.GlobalPermissions) error
}

// usersPageSize — размер страницы ListUsers при чтении модели.
const usersPageSize = 500

// NGPAccess — AccessStore поверх SecurityService NGP.
//
// Права ролей набора на папки и объекты сброс стенда не пишет: объекты стенда берутся из
// desired.json, а не из набора, и uid папок и камер набора на стенде нет. Глобальные права и
// права по умолчанию (kindAccess) пишутся полностью.
type NGPAccess struct {
	Store SecurityStore
	Log   *slog.Logger
}

// CurrentAccess читает роли, пользователей и назначения NGP.
func (n *NGPAccess) CurrentAccess(ctx context.Context) (CurrentAccess, error) {
	roles, err := n.Store.Roles(ctx)
	if err != nil {
		return CurrentAccess{}, fmt.Errorf("роли: %w", err)
	}
	var cur CurrentAccess
	for _, role := range roles {
		cur.Roles = append(cur.Roles, CurrentRole{UID: role.ID, Name: role.Name})
	}
	assigned := map[string][]string{}
	var users []ngp.User
	token := ""
	for {
		page, err := n.Store.Users(ctx, ngp.UserPage{PageSize: usersPageSize, PageToken: token})
		if err != nil {
			return CurrentAccess{}, fmt.Errorf("пользователи: %w", err)
		}
		users = append(users, page.Users...)
		for _, a := range page.Assignments {
			assigned[a.UserID] = append(assigned[a.UserID], a.RoleID)
		}
		if page.NextPageToken == "" {
			break
		}
		if page.NextPageToken == token {
			return CurrentAccess{}, fmt.Errorf("пользователи: ListUsers зациклил страницы")
		}
		token = page.NextPageToken
	}
	for _, user := range users {
		cur.Users = append(cur.Users, CurrentUser{UID: user.ID, Login: user.Login, RoleIDs: assigned[user.ID]})
	}
	return cur, nil
}

// ApplyAccessPlan пишет план строго по шагам: удаление, затем создание и правка, затем глобальные
// права ролей. Шаги не идут параллельно: параллельные записи NGP теряет (стенд-3.2-пробы.md:7).
//
// 1. ChangeConfig с удалениями: лишние пользователи и роли, лишние назначения оставшихся
// пользователей. NGP сам снимает назначения удаляемой роли и её права на группы
// (../ngp.axxon/CIS/SecurityManager/ChangeSetConverter.h:936-944). Отдельный шаг нужен, чтобы
// пользователь набора мог занять логин удалённого пользователя стенда.
// 2. ChangeConfig с ролями, пользователями и новыми назначениями.
// 3. SetGlobalPermissions всех ролей набора одним вызовом.
func (n *NGPAccess) ApplyAccessPlan(ctx context.Context, plan AccessPlan) error {
	roles := make([]access.RoleNGP, 0, len(plan.Roles))
	for _, planned := range plan.Roles {
		var contract access.ContractRole
		if err := json.Unmarshal(planned.Fixture.Raw, &contract); err != nil {
			return fmt.Errorf("роль набора %s: %w", planned.Fixture.ID, err)
		}
		role, err := access.RoleToNGP(contract, planned.UID)
		if err != nil {
			return err
		}
		if len(role.Skipped) > 0 || len(contract.FolderAccess) > 0 || len(contract.ObjectAccess) > 0 {
			n.logger().Info("сброс прав: часть роли набора не записана в NGP", "role", contract.Name,
				"featuresWithoutNGP", role.Skipped, "folderAccess", len(contract.FolderAccess), "objectAccess", len(contract.ObjectAccess))
		}
		roles = append(roles, role)
	}
	users := make([]ngp.User, 0, len(plan.Users))
	for _, planned := range plan.Users {
		var contract access.ContractUser
		if err := json.Unmarshal(planned.Fixture.Raw, &contract); err != nil {
			return fmt.Errorf("пользователь набора %s: %w", planned.Fixture.ID, err)
		}
		user, err := access.UserToNGP(contract, planned.UID)
		if err != nil {
			return err
		}
		users = append(users, user)
	}

	current := map[string][]string{}
	for _, user := range plan.Current.Users {
		current[user.UID] = user.RoleIDs
	}
	wanted := map[string][]string{}
	for _, user := range plan.Users {
		wanted[user.UID] = user.RoleUIDs
	}
	for _, user := range plan.Protected {
		wanted[user.UID] = user.RoleUIDs
	}

	removal := ngp.SecurityChange{RemovedUsers: plan.RemoveUsers, RemovedRoles: plan.RemoveRoles}
	for _, uid := range sortedKeys(wanted) {
		for _, role := range current[uid] {
			// Назначения удаляемой роли NGP снимает сам; дважды их не передаём.
			if !slices.Contains(wanted[uid], role) && !slices.Contains(plan.RemoveRoles, role) {
				removal.RemovedAssignments = append(removal.RemovedAssignments, ngp.UserAssignment{UserID: uid, RoleID: role})
			}
		}
	}
	if len(removal.RemovedUsers)+len(removal.RemovedRoles)+len(removal.RemovedAssignments) > 0 {
		if err := n.Store.ChangeSecurityConfig(ctx, removal); err != nil {
			return fmt.Errorf("удаление ролей, пользователей и назначений: %w", err)
		}
	}

	var upsert ngp.SecurityChange
	for i, planned := range plan.Roles {
		if planned.Exists {
			upsert.ModifiedRoles = append(upsert.ModifiedRoles, roles[i].Role)
		} else {
			upsert.AddedRoles = append(upsert.AddedRoles, roles[i].Role)
		}
	}
	for i, planned := range plan.Users {
		if planned.Exists {
			upsert.ModifiedUsers = append(upsert.ModifiedUsers, users[i])
		} else {
			upsert.AddedUsers = append(upsert.AddedUsers, users[i])
		}
	}
	for _, uid := range sortedKeys(wanted) {
		for _, role := range wanted[uid] {
			if !slices.Contains(current[uid], role) {
				upsert.AddedAssignments = append(upsert.AddedAssignments, ngp.UserAssignment{UserID: uid, RoleID: role})
			}
		}
	}
	if err := n.Store.ChangeSecurityConfig(ctx, upsert); err != nil {
		return fmt.Errorf("запись ролей, пользователей и назначений: %w", err)
	}

	// Встроенную роль пропускаем: сброс идёт под системной учёткой с этой ролью, а свои глобальные
	// права NGP менять не даёт (../ngp.axxon/BL/NativeBL/SecurityService.cpp:2765-2779). Её права —
	// неограниченный доступ, как у роли global.unr набора.
	global := make(map[string]ngp.GlobalPermissions, len(roles))
	for _, role := range roles {
		if role.Role.ID != access.BuiltinAdminRoleID {
			global[role.Role.ID] = role.Global
		}
	}
	if err := n.Store.SetGlobalPermissions(ctx, global); err != nil {
		return fmt.Errorf("глобальные права ролей: %w", err)
	}
	return nil
}

func (n *NGPAccess) logger() *slog.Logger {
	if n.Log != nil {
		return n.Log
	}
	return slog.Default()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
