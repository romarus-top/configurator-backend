package standreset

import (
	"context"
	"encoding/json"
	"net"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func fixtureRoleByName(t *testing.T, name string) access.ContractRole {
	t.Helper()
	for _, role := range oneDomainAccess(t).Roles {
		if role.Name == name {
			var contract access.ContractRole
			if err := json.Unmarshal(role.Raw, &contract); err != nil {
				t.Fatal(err)
			}
			return contract
		}
	}
	t.Fatalf("в наборе нет роли %q", name)
	return access.ContractRole{}
}

func TestRoleToNGPOperator(t *testing.T) {
	role, err := access.RoleToNGP(fixtureRoleByName(t, "Оператор"), fxOperatorRole)
	if err != nil {
		t.Fatal(err)
	}
	g := role.Global
	if role.Role.ID != fxOperatorRole || role.Role.Name != "Оператор" {
		t.Errorf("дескриптор %+v", role.Role)
	}
	if g.UnrestrictedAccess != ngp.UnrestrictedNo || g.DefaultCameraAccess != ngp.CameraMonitoring ||
		g.DefaultArchiveAccess != ngp.ArchiveFull || g.MapsAccess != ngp.MapView || g.AlertAccess != ngp.AlertFull ||
		g.BookmarkAccess != ngp.BookmarkProtect || g.UserRightsSetupAccess != ngp.UserRightsNo {
		t.Errorf("глобальные права %+v", g)
	}
	if g.ArchiveDepthHours == nil || *g.ArchiveDepthHours != 0 {
		t.Error("depth=0 не записан явно: UNSPECIFIED оставил бы прежнее ограничение")
	}
	if !slices.Contains(g.FeatureAccess, ngp.FeatureObjectPanel) || !slices.Contains(g.FeatureAccess, ngp.FeatureWebUILogin) {
		t.Errorf("функции %v", g.FeatureAccess)
	}
	// COMMENT источника в NGP не имеет (Н-144).
	if !slices.Equal(role.Skipped, []string{"COMMENT"}) {
		t.Errorf("пропуски %v, ожидали COMMENT", role.Skipped)
	}
}

func TestRoleToNGPRefuses(t *testing.T) {
	role := fixtureRoleByName(t, "Оператор")
	role.Global.Feat = nil
	got, err := access.RoleToNGP(role, "r")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Global.FeatureAccess, []ngp.FeatureAccess{ngp.FeatureForbidAll}) {
		t.Errorf("пустой список функций = %v, ожидали FORBID_ALL: пустой список NGP не меняет", got.Global.FeatureAccess)
	}
	bad := fixtureRoleByName(t, "Оператор")
	bad.KindAccess["cam"] = "SUPER"
	if _, err := access.RoleToNGP(bad, "r"); err == nil || !strings.Contains(err.Error(), "kindAccess.cam") {
		t.Errorf("неизвестный уровень: %v", err)
	}
	sched := fixtureRoleByName(t, "Оператор")
	sched.LoginSchedule = 1
	if _, err := access.RoleToNGP(sched, "r"); err == nil {
		t.Error("loginSchedule без таблицы расписаний принят")
	}
}

const accessTestPassword = "stand-access-test-password"

// newAccessFake — поддельный NGP с набором one-domain и соединение под root.
func newAccessFake(t *testing.T) (*ngp.Conn, context.Context) {
	t.Helper()
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: accessTestPassword})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", accessTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	return conn, ngp.WithToken(t.Context(), session.Token)
}

func TestNGPAccessResetRestoresFixture(t *testing.T) {
	conn, ctx := newAccessFake(t)
	const extraRole = "aaaaaaaa-0000-4000-8000-000000000001"
	const extraUser = "aaaaaaaa-0000-4000-8000-000000000002"
	// Состояние после чужих тестов: лишняя роль и пользователь, лишнее назначение у пользователя
	// набора, испорченные глобальные права роли набора.
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{
		AddedRoles:       []ngp.Role{{ID: extraRole, Name: "probe-role"}},
		AddedUsers:       []ngp.User{{ID: extraUser, Login: "probe-x", Enabled: true}},
		AddedAssignments: []ngp.UserAssignment{{UserID: extraUser, RoleID: extraRole}, {UserID: "90000002-0000-4000-8000-000000000000", RoleID: fxOperatorRole}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{fxOperatorRole: {DefaultCameraAccess: ngp.CameraFull}}); err != nil {
		t.Fatal(err)
	}

	store := &NGPAccess{Store: conn}
	reset := &Access{Store: store, Fixture: data.OneDomain, StandUsers: []StandUser{{Login: "root", Role: "admin"}}}
	for run := 1; run <= 2; run++ {
		if _, err := reset.Reset(ctx); err != nil {
			t.Fatalf("сброс %d: %v", run, err)
		}
	}

	cur, err := store.CurrentAccess(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cur.Roles) != 9 || slices.ContainsFunc(cur.Roles, func(r CurrentRole) bool { return r.UID == extraRole }) {
		t.Errorf("роли после сброса: %d, лишняя осталась: %v", len(cur.Roles), cur.Roles)
	}
	byUID := map[string]CurrentUser{}
	for _, u := range cur.Users {
		byUID[u.UID] = u
	}
	if _, ok := byUID[extraUser]; ok || len(cur.Users) != 387 {
		t.Errorf("пользователей %d, лишний удалён: %v", len(cur.Users), !ok)
	}
	plan, err := PlanAccess(oneDomainAccess(t), []StandUser{{Login: "root", Role: "admin"}}, nil, cur)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range plan.Users {
		got := slices.Sorted(slices.Values(byUID[want.UID].RoleIDs))
		if !slices.Equal(got, slices.Sorted(slices.Values(want.RoleUIDs))) {
			t.Errorf("назначения %s = %v, ожидали %v", want.Fixture.Login, got, want.RoleUIDs)
		}
	}
	global, err := conn.GlobalPermissions(ctx, []string{fxOperatorRole})
	if err != nil {
		t.Fatal(err)
	}
	if got := global[fxOperatorRole].DefaultCameraAccess; got != ngp.CameraMonitoring {
		t.Errorf("права по умолчанию «Оператора» на камеры = %v, ожидали MON из набора", got)
	}
}
