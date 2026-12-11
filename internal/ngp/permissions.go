package ngp

import (
	"context"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/types/known/emptypb"
)

// SetupRights — глобальные права настройки сеанса, которые нужны бакенду (В-Б2, ADR-032).
type SetupRights struct {
	Devices  bool // FEATURE_ACCESS_DEVICES_SETUP: ChangeConfig устройств, полное чтение устройств
	Archives bool // FEATURE_ACCESS_ARCHIVES_SETUP: чтение и запись хранилищ, томов и привязок
	Settings bool // FEATURE_ACCESS_SETTINGS_SETUP: ChangeTimeZones исполнителя расписаний
}

// UserGlobalPermissions читает глобальные права активных ролей текущего сеанса.
// В отличие от Roles и GlobalPermissions вызов доступен любому вошедшему пользователю.
func (c *Conn) UserGlobalPermissions(ctx context.Context) (map[string]GlobalPermissions, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.sec.ListUserGlobalPermissions(callCtx, &emptypb.Empty{})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := make(map[string]GlobalPermissions, len(resp.GetPermissions()))
	for roleID, permissions := range resp.GetPermissions() {
		result[roleID] = globalFromProto(permissions)
	}
	return result, nil
}

// BuiltinAdminRoleID — фиксированный UUID встроенной роли «Администратор» NGP
// (docs/dev-notes/ngp-ответы-3.2.md:404, ../ngp.axxon/CIS/SecurityManagerCommon/include/SecurityManagerCommon/BasicTypes.h:422-430).
// В контракте это роль с global.unr (internal/access/model.go, nativeRole).
const BuiltinAdminRoleID = "9745b902-2a36-4035-bdd6-012e0dae66c0"

// IsAdmin — у сеанса активна встроенная роль «Администратор» (роль контракта с unr). Правила
// контракта «только Администратор» строже прав NGP, поэтому их проверяет бакенд (П0-2 приёмки 3.2).
func (c *Conn) IsAdmin(ctx context.Context) (bool, error) {
	permissions, err := c.UserGlobalPermissions(ctx)
	if err != nil {
		return false, err
	}
	_, ok := permissions[BuiltinAdminRoleID]
	return ok, nil
}

// SetupRights читает права настройки устройств и архивов сеанса одним ListUserGlobalPermissions —
// по тому же правилу, что NGP: хоть одна активная роль с unrestricted_access=YES или с правом в
// feature_access (../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1245-1255, :249-253). Право архивов
// NGP проверяет перед чтением и записью хранилищ (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1026);
// ответ — GlobalPermissions активных ролей (../ngp.axxon/BL/NativeBL/SecurityService.cpp:4012-4035).
func (c *Conn) SetupRights(ctx context.Context) (SetupRights, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.sec.ListUserGlobalPermissions(callCtx, &emptypb.Empty{})
	if err != nil {
		return SetupRights{}, ToProblem(err)
	}
	return setupRightsOf(resp.GetPermissions()), nil
}

// setupRightsOf сводит GlobalPermissions активных ролей в права настройки: unrestricted_access=YES
// у любой роли даёт оба права, иначе право есть, если оно в feature_access хоть одной роли.
func setupRightsOf(permissions map[string]*securitypb.GlobalPermissions) SetupRights {
	var rights SetupRights
	for _, gp := range permissions {
		if gp.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			return SetupRights{Devices: true, Archives: true, Settings: true}
		}
		for _, f := range gp.GetFeatureAccess() {
			switch f {
			case securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP:
				rights.Devices = true
			case securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP:
				rights.Archives = true
			case securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP:
				rights.Settings = true
			}
		}
	}
	return rights
}

// CanSetupDevices сообщает, даёт ли хоть одна активная роль сеанса право настройки устройств —
// то, что NGP проверяет перед ChangeConfig (план 1.1, раздел 3.4; SetupRights).
func (c *Conn) CanSetupDevices(ctx context.Context) (bool, error) {
	rights, err := c.SetupRights(ctx)
	return rights.Devices, err
}
