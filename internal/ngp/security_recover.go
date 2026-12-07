package ngp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Выход из застревания SecurityManager (ПС-1 приёмки 3.2, решение владельца П-32-9).
//
// NGP может оставить в снимке старую ревизию части meta пакета security/SecurityManager.0, и тогда
// каждый ChangeConfig безопасности отвергается до записи — gRPC INTERNAL — пока пакет прав не
// получит новый коммит (docs/dev-notes/ngp-ответы-3.2.md, раздел 17; стенд — 17.5). Чтение и
// SetGlobalPermissions без изменений коммита не дают (../ngp.axxon/BL/NativeBL/SecurityService.cpp:2411-2423).
// Поэтому бакенд держит в NGP служебную роль: никому не назначена, бакенд её не показывает, а её
// глобальное право он меняет, чтобы получить коммит пакета прав.
//
// Общий INTERNAL не доказывает, что запись не применилась (ngp-ответы-3.2.md, 17.2), поэтому до повтора
// бакенд сверяет с NGP добавленные и удалённые роли, пользователей и назначения.

// ServiceRoleID — фиксированный uid служебной роли бакенда.
const ServiceRoleID = "5e1c0de0-c0f1-4a00-8000-000000000001"

const (
	serviceRoleName    = "Конфигуратор: служебная роль"
	serviceRoleComment = "Служебная роль бакенда конфигуратора: не назначать и не удалять"
)

// EnsureServiceRole заводит служебную роль, если её нет. Два экземпляра бакенда могут заводить её
// одновременно: проигравший получает INTERNAL (повтор uid) и видит роль при перечитывании.
func (c *Conn) EnsureServiceRole(ctx context.Context) error {
	if ok, err := c.hasServiceRole(ctx); err != nil || ok {
		return err
	}
	_, err := c.sec.ChangeConfig(ctx, &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{
		Index: ServiceRoleID, Name: serviceRoleName, Comment: serviceRoleComment,
	}}})
	if err == nil {
		return nil
	}
	if ok, readErr := c.hasServiceRole(ctx); readErr == nil && ok {
		return nil
	}
	return fmt.Errorf("служебная роль не заведена: %w", securityCallError(err))
}

func (c *Conn) hasServiceRole(ctx context.Context) (bool, error) {
	roles, err := c.allRoles(ctx)
	if err != nil {
		return false, err
	}
	for _, role := range roles {
		if role.ID == ServiceRoleID {
			return true, nil
		}
	}
	return false, nil
}

// changeSecurity вызывает ChangeConfig безопасности; при INTERNAL сверяет исход (change != nil),
// толкает пакет прав и повторяет запись один раз.
func (c *Conn) changeSecurity(ctx context.Context, req *securitypb.ChangeConfigRequest, change *SecurityChange) error {
	_, err := c.sec.ChangeConfig(ctx, req)
	if status.Code(err) != codes.Internal {
		return securityCallError(err)
	}
	if done, outErr := c.securityOutcomeDone(ctx, change, err); done {
		return outErr
	}
	if nudgeErr := c.nudgeSecurity(ctx); nudgeErr != nil {
		slog.Warn("ngp: ChangeConfig безопасности — INTERNAL, толчок пакета прав не удался", "error", nudgeErr)
		return securityCallError(err)
	}
	// Сразу после коммита прав SecurityManager ещё перечитывает пакет, и ChangeConfig в этом окне тоже
	// получает INTERNAL (стенд, .run/ps32/reset-loop.log, сброс 9): повтор — с паузами.
	for attempt, pause := range nudgeRetryPauses {
		select {
		case <-ctx.Done():
			return securityCallError(err)
		case <-time.After(pause):
		}
		_, err = c.sec.ChangeConfig(ctx, req)
		if status.Code(err) != codes.Internal {
			if err == nil {
				slog.Info("ngp: ChangeConfig безопасности — повтор после толчка пакета прав прошёл", "attempt", attempt+1)
			}
			return securityCallError(err)
		}
		if done, outErr := c.securityOutcomeDone(ctx, change, err); done {
			return outErr
		}
	}
	slog.Warn("ngp: ChangeConfig безопасности — INTERNAL, повторы после толчка не прошли", "error", err)
	return securityCallError(err)
}

// nudgeRetryPauses — паузы перед повторами ChangeConfig после толчка пакета прав.
var nudgeRetryPauses = []time.Duration{200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond}

// securityOutcomeDone сверяет исход записи после INTERNAL. done=true — повторять нельзя или незачем:
// запись применилась (nil), применилась частично или исход не проверен (исходная ошибка).
func (c *Conn) securityOutcomeDone(ctx context.Context, change *SecurityChange, err error) (bool, error) {
	if change == nil {
		return false, nil
	}
	switch outcome, checkErr := c.securityOutcome(ctx, *change); {
	case checkErr != nil:
		slog.Warn("ngp: ChangeConfig безопасности — INTERNAL, исход не проверен", "error", checkErr)
		return true, securityCallError(err)
	case outcome == outcomeApplied:
		slog.Warn("ngp: ChangeConfig безопасности — INTERNAL, но запись применилась")
		return true, nil
	case outcome == outcomeMixed:
		slog.Warn("ngp: ChangeConfig безопасности — INTERNAL, запись применилась частично")
		return true, securityCallError(err)
	}
	return false, nil
}

// nudgeSecurity меняет одно глобальное право служебной роли: это коммит пакета прав, после
// которого SecurityManager читает свежую ревизию (ngp-ответы-3.2.md, 17.5).
func (c *Conn) nudgeSecurity(ctx context.Context) error {
	perms, err := c.GlobalPermissions(ctx, []string{ServiceRoleID})
	if err != nil {
		return err
	}
	current, ok := perms[ServiceRoleID]
	if !ok {
		if ok, err := c.hasServiceRole(ctx); err != nil {
			return err
		} else if !ok {
			return errors.New("служебной роли нет в NGP")
		}
	}
	next := MapView
	if current.MapsAccess == MapView {
		next = MapForbid
	}
	return c.SetGlobalPermissions(ctx, map[string]GlobalPermissions{ServiceRoleID: {MapsAccess: next}})
}

type securityOutcomeKind int

const (
	outcomeNotApplied securityOutcomeKind = iota
	outcomeApplied
	outcomeMixed
)

// securityOutcome сверяет с NGP то, что запись добавляет и удаляет. Запись только правок
// (роли, пользователи, политика) повторять безопасно — она даёт те же значения, поэтому без
// добавлений и удалений исход считается «не применилась».
func (c *Conn) securityOutcome(ctx context.Context, change SecurityChange) (securityOutcomeKind, error) {
	if len(change.AddedRoles)+len(change.RemovedRoles)+len(change.AddedUsers)+len(change.RemovedUsers)+
		len(change.AddedAssignments)+len(change.RemovedAssignments) == 0 {
		return outcomeNotApplied, nil
	}
	roles, err := c.allRoles(ctx)
	if err != nil {
		return 0, err
	}
	roleNames := map[string]string{}
	for _, role := range roles {
		roleNames[role.ID] = role.Name
	}
	logins := map[string]string{}
	assigned := map[UserAssignment]bool{}
	token := ""
	for range 10000 {
		page, err := c.Users(ctx, UserPage{PageSize: 500, PageToken: token})
		if err != nil {
			return 0, err
		}
		for _, user := range page.Users {
			logins[user.ID] = user.Login
		}
		for _, assignment := range page.Assignments {
			assigned[assignment] = true
		}
		if page.NextPageToken == "" || page.NextPageToken == token {
			break
		}
		token = page.NextPageToken
	}
	applied, missed := 0, 0
	mark := func(ok bool) {
		if ok {
			applied++
		} else {
			missed++
		}
	}
	for _, role := range change.AddedRoles {
		name, ok := roleNames[role.ID]
		mark(ok && name == role.Name)
	}
	for _, id := range change.RemovedRoles {
		_, ok := roleNames[id]
		mark(!ok)
	}
	for _, user := range change.AddedUsers {
		login, ok := logins[user.ID]
		mark(ok && login == user.Login)
	}
	for _, id := range change.RemovedUsers {
		_, ok := logins[id]
		mark(!ok)
	}
	for _, assignment := range change.AddedAssignments {
		mark(assigned[assignment])
	}
	for _, assignment := range change.RemovedAssignments {
		mark(!assigned[assignment])
	}
	switch {
	case missed == 0:
		return outcomeApplied, nil
	case applied == 0:
		return outcomeNotApplied, nil
	default:
		return outcomeMixed, nil
	}
}
