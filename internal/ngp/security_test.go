package ngp_test

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func startSecurityAdapterFake(t *testing.T, opts fakengp.Options) (*ngp.Conn, *fakengp.Server, context.Context, *string) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Password == "" {
		opts.Password = testPassword
	}
	server := fakengp.New(opts)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	dialed := ""
	var conn *ngp.Conn
	dialer := ngp.NodeDialerFunc(func(_ context.Context, endpoint string) (*ngp.Conn, error) {
		dialed = endpoint
		return conn, nil
	})
	conn, err = ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet", NodeDialer: dialer},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return conn, server, ngp.WithToken(t.Context(), session.Token), &dialed
}

func TestSecurityRolesAndGlobalPermissions(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	roles, err := conn.Roles(ctx)
	if err != nil || len(roles) != 9 {
		t.Fatalf("Roles = %d, %v", len(roles), err)
	}
	var admin *ngp.Role
	for i := range roles {
		if roles[i].ID == "9745b902-2a36-4035-bdd6-012e0dae66c0" {
			admin = &roles[i]
		}
	}
	if admin == nil || admin.Name != "Администратор" || admin.Comment != "Встроенная роль" {
		t.Fatalf("встроенная роль = %+v", admin)
	}
	permissions, err := conn.GlobalPermissions(ctx, []string{admin.ID})
	if err != nil || permissions[admin.ID].UnrestrictedAccess != ngp.UnrestrictedYes {
		t.Fatalf("GlobalPermissions = %+v, %v", permissions, err)
	}
}

func TestSecuritySetGlobalPermissions(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	const roleID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee6"
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{AddedRoles: []ngp.Role{{ID: roleID, Name: "global-write"}}}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{roleID: {
		FeatureAccess: []ngp.FeatureAccess{ngp.FeatureDevicesSetup}, DefaultCameraAccess: ngp.CameraMonitoring,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{roleID: {FeatureAccess: nil}}); err != nil {
		t.Fatal(err)
	}
	permissions, err := conn.GlobalPermissions(ctx, []string{roleID})
	if err != nil {
		t.Fatal(err)
	}
	got := permissions[roleID]
	if len(got.FeatureAccess) != 1 || got.FeatureAccess[0] != ngp.FeatureDevicesSetup || got.DefaultCameraAccess != ngp.CameraMonitoring {
		t.Fatalf("глобальные права после merge = %+v", got)
	}
}

func TestSecurityUsersPagesAndPolicies(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	first, err := conn.Users(ctx, ngp.UserPage{PageSize: 100})
	if err != nil || len(first.Users) != 100 || first.NextPageToken == "" {
		t.Fatalf("первая страница = %d, token=%q, err=%v", len(first.Users), first.NextPageToken, err)
	}
	second, err := conn.Users(ctx, ngp.UserPage{PageSize: 100, PageToken: first.NextPageToken})
	if err != nil || len(second.Users) != 100 {
		t.Fatalf("вторая страница = %d, err=%v", len(second.Users), err)
	}
	admins, err := conn.Users(ctx, ngp.UserPage{PageSize: 10, RoleIDs: []string{"9745b902-2a36-4035-bdd6-012e0dae66c0"}})
	if err != nil || len(admins.Users) != 3 || len(admins.Assignments) != 3 {
		t.Fatalf("назначения = %d/%d, err=%v", len(admins.Users), len(admins.Assignments), err)
	}
	if admins.Users[0].Email == "" && admins.Users[0].ID == "90000002-0000-4000-8000-000000000000" {
		t.Fatal("почта полного пользователя потеряна")
	}
	policy, err := conn.Policies(ctx)
	if err != nil || policy.Password == nil || policy.Password.MinimumPasswordLength != 8 {
		t.Fatalf("Policies = %+v, %v", policy, err)
	}
	updated := policy.Password
	updated.MinimumPasswordLength = 10
	updated.AllowRememberMe = new(bool)
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{PasswordPolicy: updated, IPFilters: []ngp.IPFilter{{GUID: "ip-1", IPAddress: "127.0.0.1", Prefix: 32}}}); err != nil {
		t.Fatal(err)
	}
	policy, err = conn.Policies(ctx)
	if err != nil || policy.Password.MinimumPasswordLength != 10 || len(policy.IPFilters) != 1 || policy.IPFilters[0].Prefix != 32 {
		t.Fatalf("политика после записи = %+v, %v", policy, err)
	}
}

func TestSecurityChangeConfigAndPasswords(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	const roleID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee1"
	const userID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee2"
	role := ngp.Role{ID: roleID, Name: "adapter-role", Comment: "full", TimezoneID: "tz-1", Supervisor: "sv-1", ExportSupervisor: "sv-1"}
	user := ngp.User{ID: userID, Login: "adapter.user", Name: "Adapter User", Comment: "full", Email: "adapter@example.test", Enabled: true, ExtraFields: map[string]string{"key": "value"}, WebSessions: 3, MobileSessions: 4}
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{
		AddedRoles: []ngp.Role{role}, AddedUsers: []ngp.User{user},
		AddedAssignments: []ngp.UserAssignment{{UserID: userID, RoleID: roleID}},
	}); err != nil {
		t.Fatal(err)
	}
	assignment := ngp.PasswordAssignment{UserID: userID, Password: "Adapter-pass-1"}
	if err := conn.SetPasswords(ctx, []ngp.PasswordAssignment{assignment}); err != nil {
		t.Fatal(err)
	}
	if printed := fmt.Sprintf("%+v", assignment); strings.Contains(printed, assignment.Password) {
		t.Fatalf("пароль попал в String: %s", printed)
	}
	if _, err := conn.Authenticate(t.Context(), user.Login, assignment.Password); err != nil {
		t.Fatalf("новый пароль не работает: %v", err)
	}
	users, err := conn.Users(ctx, ngp.UserPage{PageSize: 500, RoleIDs: []string{roleID}})
	if err != nil || len(users.Users) != 1 {
		t.Fatalf("пользователь после записи = %+v, %v", users, err)
	}
	got := users.Users[0]
	if got.Comment != "full" || got.Email != user.Email || got.WebSessions != 3 || got.MobileSessions != 4 || got.ExtraFields["key"] != "value" {
		t.Fatalf("полный пользователь = %+v", got)
	}
}

func TestSecurityGroupsAndMacrosPermissions(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	const roleID = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee3"
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{AddedRoles: []ngp.Role{{ID: roleID, Name: "groups-macros"}}}); err != nil {
		t.Fatal(err)
	}
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	groupID := store.Folders[0].UID
	notFound, err := conn.SetGroupsPermissions(ctx, map[string]map[string]ngp.GroupPermissions{roleID: {
		groupID:                                {CameraAccess: ngp.CameraFull},
		"ffffffff-ffff-4fff-8fff-ffffffffffff": {CameraAccess: ngp.CameraMonitoring},
	}})
	if err != nil || len(notFound) != 1 {
		t.Fatalf("notFound = %v, %v", notFound, err)
	}
	groups, err := conn.GroupsPermissions(ctx, roleID)
	if err != nil || groups[groupID].CameraAccess != ngp.CameraFull {
		t.Fatalf("GroupsPermissions = %+v, %v", groups, err)
	}
	if err := conn.SetMacrosPermissions(ctx, roleID, map[string]ngp.MacrosAccess{"macro-1": ngp.MacrosFull}); err != nil {
		t.Fatal(err)
	}
	macros, err := conn.MacrosPermissions(ctx, roleID)
	if err != nil || len(macros) != 1 || macros[0].ID != "macro-1" || macros[0].Access != ngp.MacrosFull {
		t.Fatalf("MacrosPermissions = %+v, %v", macros, err)
	}
	if err := conn.SetMacrosPermissions(ctx, roleID, map[string]ngp.MacrosAccess{"macro-1": ngp.MacrosUnspecified}); err != nil {
		t.Fatal(err)
	}
	macros, err = conn.MacrosPermissions(ctx, roleID)
	if err != nil || len(macros) != 0 {
		t.Fatalf("UNSPECIFIED не удалил макрос: %+v, %v", macros, err)
	}
}

func TestSecurityObjectPermissionsPartialFailed(t *testing.T) {
	conn, server, ctx, dialed := startSecurityAdapterFake(t, fakengp.Options{})
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	online := store.Cameras[0]
	offline := store.Cameras[1]
	for i := range store.Cameras {
		if store.Cameras[i].NodeUID != online.NodeUID {
			offline = store.Cameras[i]
			break
		}
	}
	postAdapterControl(t, server, "/control/node-offline", fmt.Sprintf(`{"node":%q,"offline":true}`, offline.NodeUID))
	const roleA = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee4"
	const roleB = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee5"
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{AddedRoles: []ngp.Role{{ID: roleA, Name: "object-a"}, {ID: roleB, Name: "object-b"}}}); err != nil {
		t.Fatal(err)
	}
	failed, err := conn.SetObjectPermissions(ctx, offline.NodeUID, map[string]ngp.ObjectsPermissions{
		roleA: {CameraAccess: map[string]ngp.CameraAccess{offline.VideoAP: ngp.CameraMonitoring}},
		roleB: {CameraAccess: map[string]ngp.CameraAccess{offline.VideoAP: ngp.CameraFull}},
	})
	if err != nil || len(failed) != 1 || failed[0] != offline.VideoAP {
		t.Fatalf("failed = %v, %v", failed, err)
	}
	failed, err = conn.SetObjectPermissions(ctx, online.NodeUID, map[string]ngp.ObjectsPermissions{
		roleA: {CameraAccess: map[string]ngp.CameraAccess{online.VideoAP: ngp.CameraFull}},
		roleB: {CameraAccess: map[string]ngp.CameraAccess{online.VideoAP: ngp.CameraUnspecified}},
	})
	if err != nil || len(failed) != 0 {
		t.Fatalf("запись доступного узла = %v, %v", failed, err)
	}
	permissions, unreachable, err := conn.ObjectPermissions(ctx, online.NodeUID, roleA, ngp.ObjectIDs{CameraIDs: []string{online.VideoAP}})
	if err != nil || len(unreachable) != 0 || permissions.CameraAccess[online.VideoAP] != ngp.CameraFull {
		t.Fatalf("ObjectPermissions = %+v, %v, %v", permissions, unreachable, err)
	}
	_, unreachable, err = conn.ObjectPermissions(ctx, offline.NodeUID, roleB, ngp.ObjectIDs{CameraIDs: []string{offline.VideoAP}})
	if err != nil || len(unreachable) != 1 || unreachable[0] != offline.VideoAP {
		t.Fatalf("unreachable = %v, %v", unreachable, err)
	}
	if *dialed == "" {
		t.Fatal("объектные права не использовали NodeDialer")
	}
}

func TestUserGlobalPermissionsReadsCallerRoles(t *testing.T) {
	conn, _, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	permissions, err := conn.UserGlobalPermissions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	admin, ok := permissions["9745b902-2a36-4035-bdd6-012e0dae66c0"]
	if !ok || admin.UnrestrictedAccess != ngp.UnrestrictedYes {
		t.Fatalf("права сеанса = %+v", permissions)
	}
}
