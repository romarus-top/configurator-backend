package standreset

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"slices"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
)

// SecurityStore — вызовы SecurityService, нужные сбросу прав (обёртки N8 в *ngp.Conn).
type SecurityStore interface {
	Roles(ctx context.Context) ([]ngp.Role, error)
	Users(ctx context.Context, page ngp.UserPage) (ngp.UsersPage, error)
	ChangeSecurityConfig(ctx context.Context, change ngp.SecurityChange) error
	SetGlobalPermissions(ctx context.Context, permissions map[string]ngp.GlobalPermissions) error
	GlobalPermissions(ctx context.Context, roleIDs []string) (map[string]ngp.GlobalPermissions, error)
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
	users, assigned, err := n.readUsers(ctx)
	if err != nil {
		return CurrentAccess{}, err
	}
	for _, user := range users {
		cur.Users = append(cur.Users, CurrentUser{UID: user.ID, Login: user.Login, RoleIDs: assigned[user.ID]})
	}
	return cur, nil
}

// readUsers читает всех пользователей NGP и их назначения.
func (n *NGPAccess) readUsers(ctx context.Context) ([]ngp.User, map[string][]string, error) {
	assigned := map[string][]string{}
	var users []ngp.User
	token := ""
	for {
		page, err := n.Store.Users(ctx, ngp.UserPage{PageSize: usersPageSize, PageToken: token})
		if err != nil {
			return nil, nil, fmt.Errorf("пользователи: %w", err)
		}
		users = append(users, page.Users...)
		for _, a := range page.Assignments {
			assigned[a.UserID] = append(assigned[a.UserID], a.RoleID)
		}
		if page.NextPageToken == "" {
			return users, assigned, nil
		}
		if page.NextPageToken == token {
			return nil, nil, fmt.Errorf("пользователи: ListUsers зациклил страницы")
		}
		token = page.NextPageToken
	}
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
	// ПС-1 приёмки 3.2 (П-32-9): служебная роль нужна, чтобы выйти из застревания SecurityManager
	// (internal/ngp/security_recover.go). Модель NGP её не показывает, план её не удаляет. Без неё сброс
	// идёт дальше: застревания может и не быть, а при нём запись вернёт ошибку.
	if ensurer, ok := n.Store.(interface{ EnsureServiceRole(context.Context) error }); ok {
		if err := ensurer.EnsureServiceRole(ctx); err != nil {
			n.logger().Warn("сброс прав: служебная роль не заведена", "error", err)
		}
	}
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

	// ПС-2 приёмки 3.2 (Г-12): десятки сбросов подряд, каждый переписывал все роли и пользователей
	// набора, роняли InfraServer стенда. Пишется только то, что разошлось с NGP.
	nowRoles, nowUsers, err := n.readFull(ctx)
	if err != nil {
		return err
	}
	var upsert ngp.SecurityChange
	var roleDiff, userDiff []string
	for i, planned := range plan.Roles {
		if planned.Exists {
			if now, ok := nowRoles[roles[i].Role.ID]; ok {
				if sameRole(roles[i].Role, now) {
					continue
				}
				if roleDiff == nil {
					roleDiff = diffFields(normalizeRole(roles[i].Role), normalizeRole(now))
				}
			}
			upsert.ModifiedRoles = append(upsert.ModifiedRoles, roles[i].Role)
		} else {
			upsert.AddedRoles = append(upsert.AddedRoles, roles[i].Role)
		}
	}
	for i, planned := range plan.Users {
		if planned.Exists {
			if now, ok := nowUsers[users[i].ID]; ok {
				if sameUser(users[i], now) {
					continue
				}
				if userDiff == nil {
					userDiff = diffFields(normalizeUser(users[i]), normalizeUser(now))
				}
			}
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
	if !emptySecurityChange(upsert) {
		if err := n.Store.ChangeSecurityConfig(ctx, upsert); err != nil {
			return fmt.Errorf("запись ролей, пользователей и назначений: %w", err)
		}
	}

	if err := n.resetPasswordMinLength(ctx, plan.PasswordMinLength); err != nil {
		return err
	}

	// Встроенную роль пропускаем: сброс идёт под системной учёткой с этой ролью, а свои глобальные
	// права NGP менять не даёт (../ngp.axxon/BL/NativeBL/SecurityService.cpp:2765-2779). Её права —
	// неограниченный доступ, как у роли global.unr набора.
	ids := make([]string, 0, len(roles))
	for _, role := range roles {
		if role.Role.ID != access.BuiltinAdminRoleID {
			ids = append(ids, role.Role.ID)
		}
	}
	nowGlobal, err := n.Store.GlobalPermissions(ctx, ids)
	if err != nil {
		return fmt.Errorf("чтение глобальных прав ролей: %w", err)
	}
	global := make(map[string]ngp.GlobalPermissions, len(roles))
	var globalDiff []string
	for _, role := range roles {
		if role.Role.ID == access.BuiltinAdminRoleID {
			continue
		}
		now, ok := nowGlobal[role.Role.ID]
		if ok && globalCovers(now, role.Global) {
			continue
		}
		global[role.Role.ID] = role.Global
		if globalDiff == nil && ok {
			globalDiff = append([]string{role.Role.Name}, diffFields(role.Global, now)...)
		}
	}
	n.logger().Info("сброс прав: записано отличие от набора", "addedRoles", len(upsert.AddedRoles), "modifiedRoles", len(upsert.ModifiedRoles),
		"addedUsers", len(upsert.AddedUsers), "modifiedUsers", len(upsert.ModifiedUsers), "assignments", len(upsert.AddedAssignments),
		"globalRoles", len(global), "roleFields", roleDiff, "userFields", userDiff, "globalFields", globalDiff)
	if len(global) == 0 {
		return nil
	}
	if err := n.Store.SetGlobalPermissions(ctx, global); err != nil {
		return fmt.Errorf("глобальные права ролей: %w", err)
	}
	return nil
}

// resetPasswordMinLength приводит длину пароля политики NGP к набору (ПС-6 приёмки 3.2): на стенде
// NGP хранит 1, а контракт требует от 8 (../consolem/api/openapi.json:20932-20938). Сложность сброс не
// трогает: PASSWORD и LOGIN_AND_PASSWORD в NGP строже контракта, а второй ещё и проверяет логины
// записываемых пользователей (../ngp.axxon/BL/NativeBL/SecurityService.cpp:72-123, :309-330).
// Политика пишется, только если длина разошлась (ПС-2).
func (n *NGPAccess) resetPasswordMinLength(ctx context.Context, want int64) error {
	reader, ok := n.Store.(interface {
		Policies(context.Context) (ngp.Policies, error)
	})
	if want <= 0 || !ok {
		return nil
	}
	cur, err := reader.Policies(ctx)
	if err != nil {
		return fmt.Errorf("чтение политики паролей: %w", err)
	}
	if cur.Password == nil {
		return fmt.Errorf("политика паролей NGP пуста: длину %d записать не к чему", want)
	}
	if cur.Password.MinimumPasswordLength == want {
		return nil
	}
	next := *cur.Password
	n.logger().Info("сброс прав: длина пароля политики", "was", next.MinimumPasswordLength, "now", want)
	next.MinimumPasswordLength = want
	if err := n.Store.ChangeSecurityConfig(ctx, ngp.SecurityChange{PasswordPolicy: &next}); err != nil {
		return fmt.Errorf("запись длины пароля политики: %w", err)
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

// readFull читает роли и пользователей NGP целиком — для сравнения с набором перед записью.
func (n *NGPAccess) readFull(ctx context.Context) (map[string]ngp.Role, map[string]ngp.User, error) {
	roles, err := n.Store.Roles(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("роли: %w", err)
	}
	users, _, err := n.readUsers(ctx)
	if err != nil {
		return nil, nil, err
	}
	byRole := make(map[string]ngp.Role, len(roles))
	for _, role := range roles {
		byRole[role.ID] = role
	}
	byUser := make(map[string]ngp.User, len(users))
	for _, user := range users {
		byUser[user.ID] = user
	}
	return byRole, byUser, nil
}

func emptySecurityChange(c ngp.SecurityChange) bool {
	return len(c.AddedRoles)+len(c.ModifiedRoles)+len(c.AddedUsers)+len(c.ModifiedUsers)+len(c.AddedAssignments)+
		len(c.RemovedRoles)+len(c.RemovedUsers)+len(c.RemovedAssignments) == 0 &&
		c.PasswordPolicy == nil && c.IPFilters == nil && c.TrustedIPFilters == nil && c.IntegrityReactionModes == nil
}

// sameRole — запись роли ничего не изменит. ModifiedRoles переписывает роль целиком, поэтому
// сравниваются все поля; пустой и nil-список равны.
func sameRole(want, now ngp.Role) bool {
	want, now = normalizeRole(want), normalizeRole(now)
	return reflect.DeepEqual(want, now)
}

// zeroUUID — пустой часовой пояс роли: NGP отдаёт его вместо пустой строки (стенд, 2026-12-07).
const zeroUUID = "00000000-0000-0000-0000-000000000000"

func normalizeRole(role ngp.Role) ngp.Role {
	if role.TimezoneID == zeroUUID {
		role.TimezoneID = ""
	}
	return normalizeZero(role)
}

// normalizeUser убирает то, что NGP заполняет сам: DateCreated и пустые значения ExtraFields
// (NGP отдаёт CompanyId, IpAddress, SocialId с пустой строкой — стенд, 2026-12-07).
func normalizeUser(user ngp.User) ngp.User {
	user.DateCreated = ""
	if len(user.ExtraFields) > 0 {
		kept := map[string]string{}
		for key, value := range user.ExtraFields {
			if value != "" {
				kept[key] = value
			}
		}
		user.ExtraFields = kept
	}
	return normalizeZero(user)
}

// sameUser — запись пользователя ничего не изменит. ModifiedUsers переписывает пользователя целиком:
// поле вне набора (например, LockedTill после теста блокировки) запись обнулит, поэтому оно тоже
// сравнивается. DateCreated задаёт NGP — не сравнивается.
func sameUser(want, now ngp.User) bool {
	return reflect.DeepEqual(normalizeUser(want), normalizeUser(now))
}

// globalCovers — SetGlobalPermissions с want ничего не изменит. Запись сливается с текущими правами:
// незаданное (нулевое) поле want права не меняет (../ngp.axxon/BL/NativeBL/PermissionsIO.cpp:819-850),
// поэтому сравниваются только заданные поля; список функций — как множество.
func globalCovers(now, want ngp.GlobalPermissions) bool {
	// FORBID_ALL одним элементом — «нет функций»: подделка хранит пустой список
	// (PermissionsIO.cpp:819-850), стенд отдаёт [FORBID_ALL] (2026-12-07).
	if forbidAll(want.FeatureAccess) {
		if len(now.FeatureAccess) != 0 && !forbidAll(now.FeatureAccess) {
			return false
		}
		want.FeatureAccess = nil
	}
	wv, nv := reflect.ValueOf(want), reflect.ValueOf(now)
	for i := range wv.NumField() {
		wf, nf := wv.Field(i), nv.Field(i)
		if wf.IsZero() {
			continue
		}
		if wf.Kind() == reflect.Slice {
			if !sameSet(wf, nf) {
				return false
			}
			continue
		}
		if !reflect.DeepEqual(wf.Interface(), nf.Interface()) {
			return false
		}
	}
	return true
}

func sameSet(a, b reflect.Value) bool {
	if a.Len() != b.Len() {
		return false
	}
	seen := map[any]int{}
	for i := range a.Len() {
		seen[a.Index(i).Interface()]++
	}
	for i := range b.Len() {
		v := b.Index(i).Interface()
		if seen[v] == 0 {
			return false
		}
		seen[v]--
	}
	return true
}

// normalizeZero заменяет пустые срезы и словари на nil в полях первого уровня структуры.
func normalizeZero[T any](v T) T {
	rv := reflect.ValueOf(&v).Elem()
	for i := range rv.NumField() {
		f := rv.Field(i)
		if (f.Kind() == reflect.Slice || f.Kind() == reflect.Map) && f.Len() == 0 && f.CanSet() {
			f.Set(reflect.Zero(f.Type()))
		}
	}
	return v
}

// diffFields — имена полей первого уровня, в которых a и b расходятся: для журнала сброса.
func diffFields[T any](a, b T) []string {
	av, bv := reflect.ValueOf(a), reflect.ValueOf(b)
	var out []string
	for i := range av.NumField() {
		if !reflect.DeepEqual(av.Field(i).Interface(), bv.Field(i).Interface()) {
			out = append(out, fmt.Sprintf("%s: %v ≠ %v", av.Type().Field(i).Name, av.Field(i).Interface(), bv.Field(i).Interface()))
		}
	}
	return out
}

func forbidAll(features []ngp.FeatureAccess) bool {
	return len(features) == 1 && features[0] == ngp.FeatureAccess(securitypb.EFeatureAccess_FEATURE_ACCESS_FORBID_ALL)
}
