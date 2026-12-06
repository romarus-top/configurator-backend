package fakengp_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"google.golang.org/protobuf/types/known/emptypb"
)

func TestSecurityStateSharedByReplicas(t *testing.T) {
	key := []byte("security-replica-token-key")
	_, serverA, clientA, tokenA := securityEnv(t, fakengp.Options{TokenKey: key})
	_, serverB, clientB, tokenB := securityEnv(t, fakengp.Options{TokenKey: key})
	direct, err := clientB.ListUserGlobalPermissions(withToken(tokenB), &emptypb.Empty{})
	if err != nil || direct.GetPermissions()[builtinAdminRoleID] == nil {
		t.Fatalf("прямые роли вторичной реплики: %v, err=%v", direct.GetPermissions(), err)
	}
	controlA := httptest.NewServer(serverA.ControlHandler())
	controlB := httptest.NewServer(serverB.ControlHandler())
	t.Cleanup(controlA.Close)
	t.Cleanup(controlB.Close)
	postReplicaConfig(t, controlA.URL, fmt.Sprintf(`{"peer":%q,"delayMs":10,"primary":true}`, controlB.URL))
	postReplicaConfig(t, controlB.URL, fmt.Sprintf(`{"peer":%q,"delayMs":10}`, controlA.URL))
	before, err := clientB.ListUserGlobalPermissions(withToken(tokenB), &emptypb.Empty{})
	if err != nil || before.GetPermissions()[builtinAdminRoleID] == nil {
		t.Fatalf("роли токена вторичной реплики: %v, err=%v", before.GetPermissions(), err)
	}
	const roleID = "cccccccc-cccc-4ccc-8ccc-ccccccccccc1"
	newSecurityRole(t, clientB, tokenB, roleID, "through-secondary")
	for name, client := range map[string]securitypb.SecurityServiceClient{"primary": clientA, "secondary": clientB} {
		token := tokenA
		if name == "secondary" {
			token = tokenB
		}
		roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, role := range roles.GetRoles() {
			found = found || role.GetIndex() == roleID
		}
		if !found {
			t.Fatalf("%s не видит роль, записанную через вторую реплику", name)
		}
	}
	_, err = clientB.SetGlobalPermissions(withToken(tokenB), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		roleID: {FeatureAccess: []securitypb.EFeatureAccess{securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	global, err := clientB.ListGlobalPermissions(withToken(tokenB), &securitypb.ListGlobalPermissionsRequest{RoleIds: []string{roleID}})
	if err != nil {
		t.Fatal(err)
	}
	if got := global.GetPermissions()[roleID].GetFeatureAccess(); len(got) != 1 || got[0] != securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP {
		t.Fatalf("запись/чтение прав через вторую реплику: %v", got)
	}
	if rec := postControlPath(t, serverA.ControlHandler(), "/control/reset", `{"fixture":"one-domain"}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	rolesA, err := clientA.ListRoles(withToken(tokenA), &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil || len(rolesA.GetRoles()) != 9 {
		t.Fatalf("primary после reset: roles=%d err=%v", len(rolesA.GetRoles()), err)
	}
	roles, err := clientB.ListRoles(withToken(tokenB), &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles.GetRoles()) != 9 {
		t.Fatalf("после reset ролей = %d, ожидалось 9: %v", len(roles.GetRoles()), roles.GetRoles())
	}
}
