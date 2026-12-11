package fakengp_test

import (
	"fmt"
	"net/http"
	"testing"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const builtinAdminRoleID = "9745b902-2a36-4035-bdd6-012e0dae66c0"

func securityEnv(t *testing.T, opts fakengp.Options) (*env, *fakengp.Server, securitypb.SecurityServiceClient, string) {
	t.Helper()
	if opts.Password == "" {
		opts.Password = testPassword
	}
	e, server := newEnvWithOptions(t, opts)
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return e, server, securitypb.NewSecurityServiceClient(e.conn), e.login(t).GetTokenValue()
}

func listAllUsers(t *testing.T, client securitypb.SecurityServiceClient, token string, pageSize int32) []*securitypb.User {
	t.Helper()
	var users []*securitypb.User
	pageToken := ""
	for range 20 {
		resp, err := client.ListUsers(withToken(token), &securitypb.ListUsersRequest{PageSize: pageSize, PageToken: pageToken})
		if err != nil {
			t.Fatal(err)
		}
		users = append(users, resp.GetUsers()...)
		pageToken = resp.GetNextPageToken()
		if pageToken == "" {
			return users
		}
	}
	t.Fatal("ListUsers не закончил страницы")
	return nil
}

func TestListUsersPaged(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	first, err := client.ListUsers(withToken(token), &securitypb.ListUsersRequest{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.GetUsers()) != 100 || first.GetNextPageToken() == "" {
		t.Fatalf("первая страница: users=%d token=%q", len(first.GetUsers()), first.GetNextPageToken())
	}
	users := listAllUsers(t, client, token, 100)
	if len(users) != 387 {
		t.Fatalf("всего пользователей = %d, ожидалось 387", len(users))
	}
	seen := map[string]bool{}
	for _, user := range users {
		if seen[user.GetIndex()] {
			t.Fatalf("повтор пользователя %s", user.GetIndex())
		}
		seen[user.GetIndex()] = true
	}
}

func TestBuiltinAdminRoleFixedUUID(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	resp, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	var admin *securitypb.Role
	for _, role := range resp.GetRoles() {
		if role.GetIndex() == builtinAdminRoleID {
			admin = role
		}
		if role.GetIndex() == "80000001-0000-4000-8000-000000000000" {
			t.Fatalf("роль набора не переведена на встроенный UUID: %v", role)
		}
	}
	if admin == nil || admin.GetName() != "Администратор" || admin.GetComment() != "Встроенная роль" {
		t.Fatalf("встроенная роль = %v", admin)
	}
	permissions, err := client.ListGlobalPermissions(withToken(token), &securitypb.ListGlobalPermissionsRequest{RoleIds: []string{builtinAdminRoleID}})
	if err != nil {
		t.Fatal(err)
	}
	if permissions.GetPermissions()[builtinAdminRoleID].GetUnrestrictedAccess() != securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
		t.Fatalf("глобальные права встроенной роли = %v", permissions.GetPermissions()[builtinAdminRoleID])
	}
	if got := permissions.GetPermissions()[builtinAdminRoleID].GetDefaultVideowallAccess(); got != securitypb.EVideowallAccess_VIDEOWALL_ACCESS_FULL {
		t.Fatalf("DefaultVideowallAccess встроенной роли = %v, ожидали VIDEOWALL_ACCESS_FULL", got)
	}
}

func TestListObjectPermissionsUnreachableNode(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	store := loadOneDomain(t, nil)
	var camera *fakengp.Camera
	for i := range store.Cameras {
		if store.Cameras[i].NodeUID != store.Cameras[0].NodeUID {
			camera = &store.Cameras[i]
			break
		}
	}
	if camera == nil {
		t.Fatal("в наборе нет камеры второго узла")
	}
	rec := postControlPath(t, server.ControlHandler(), "/control/node-offline", fmt.Sprintf(`{"node":%q,"offline":true}`, camera.NodeUID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
	}
	resp, err := client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{
		RoleId: builtinAdminRoleID, CameraIds: []string{camera.VideoAP},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnreachableObjects()) != 1 || resp.GetUnreachableObjects()[0] != camera.VideoAP {
		t.Fatalf("unreachable = %v, ожидалась точка %s", resp.GetUnreachableObjects(), camera.VideoAP)
	}
}

func TestFixtureLoadsRolesUsers(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(roles.GetRoles()) != 9 {
		t.Fatalf("ролей = %d, ожидалось 9", len(roles.GetRoles()))
	}
	users, err := client.ListUsers(withToken(token), &securitypb.ListUsersRequest{PageSize: 500, RoleIds: []string{builtinAdminRoleID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(users.GetUsers()) != 3 || len(users.GetUserAssignments()) != 3 {
		t.Fatalf("назначения встроенной роли: users=%d assignments=%d", len(users.GetUsers()), len(users.GetUserAssignments()))
	}
	for _, assignment := range users.GetUserAssignments() {
		if assignment.GetRoleId() != builtinAdminRoleID {
			t.Errorf("назначение не переведено на встроенную роль: %v", assignment)
		}
	}
}

func TestListRolesRequiresRightsSetup(t *testing.T) {
	e, _, client, _ := securityEnv(t, fakengp.Options{})
	login, err := e.auth.AuthenticateEx2(t.Context(), &authpb.AuthenticateRequest{UserName: "auditor", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if login.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("вход аудитора: %v", login.GetErrorCode())
	}
	_, err = client.ListRoles(withToken(login.GetTokenValue()), &securitypb.ListRolesRequest{})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("ListRoles без USER_RIGHTS_SETUP: %v", err)
	}
}
