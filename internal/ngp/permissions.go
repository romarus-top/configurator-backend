package ngp

import (
	"context"

	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/types/known/emptypb"
)

// CanSetupDevices сообщает, даёт ли хоть одна активная роль сеанса право настройки устройств —
// по тому же правилу, что NGP проверяет перед ChangeConfig: unrestricted_access=YES или
// FEATURE_ACCESS_DEVICES_SETUP в feature_access (план 1.1, раздел 3.4).
// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1245-1255, :249-253;
// ответ — GlobalPermissions активных ролей (../ngp.axxon/BL/NativeBL/SecurityService.cpp:4012-4035).
func (c *Conn) CanSetupDevices(ctx context.Context) (bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.sec.ListUserGlobalPermissions(callCtx, &emptypb.Empty{})
	if err != nil {
		return false, ToProblem(err)
	}
	for _, gp := range resp.GetPermissions() {
		if gp.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			return true, nil
		}
		for _, f := range gp.GetFeatureAccess() {
			if f == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP {
				return true, nil
			}
		}
	}
	return false, nil
}
