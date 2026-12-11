package ngp

import (
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// setupRightsOf повторяет HasFeatureAccess NGP: хоть одна роль с unrestricted_access=YES или с
// правом в feature_access (../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1245-1253, :249-253).
func TestSetupRightsOf(t *testing.T) {
	devices := securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP
	archives := securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP
	settings := securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP
	role := func(unrestricted securitypb.EUnrestrictedAccess, features ...securitypb.EFeatureAccess) *securitypb.GlobalPermissions {
		return &securitypb.GlobalPermissions{UnrestrictedAccess: unrestricted, FeatureAccess: features}
	}
	no := securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO
	yes := securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES
	cases := []struct {
		name  string
		roles map[string]*securitypb.GlobalPermissions
		want  SetupRights
	}{
		{"нет ролей", nil, SetupRights{}},
		{"роль без прав", map[string]*securitypb.GlobalPermissions{"r": role(no)}, SetupRights{}},
		{"unrestricted без feature_access", map[string]*securitypb.GlobalPermissions{"r": role(yes)}, SetupRights{Devices: true, Archives: true, Settings: true}},
		{"unrestricted у второй роли", map[string]*securitypb.GlobalPermissions{"a": role(no), "b": role(yes)}, SetupRights{Devices: true, Archives: true, Settings: true}},
		{"unrestricted не задан", map[string]*securitypb.GlobalPermissions{"r": role(securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_UNSPECIFIED, devices)}, SetupRights{Devices: true}},
		{"права по разным ролям", map[string]*securitypb.GlobalPermissions{"a": role(no, devices), "b": role(no, archives), "c": role(no, settings)}, SetupRights{Devices: true, Archives: true, Settings: true}},
		{"только архивы", map[string]*securitypb.GlobalPermissions{"r": role(no, archives)}, SetupRights{Archives: true}},
		{"только настройки", map[string]*securitypb.GlobalPermissions{"r": role(no, settings)}, SetupRights{Settings: true}},
	}
	for _, c := range cases {
		if got := setupRightsOf(c.roles); got != c.want {
			t.Errorf("%s: %+v, ожидали %+v", c.name, got, c.want)
		}
	}
}
