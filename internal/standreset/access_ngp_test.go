package standreset

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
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
	conn, _, ctx := newAccessFakeServer(t)
	return conn, ctx
}

func newAccessFakeServer(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context) {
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
	return conn, server, ngp.WithToken(t.Context(), session.Token)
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

// ПС-1 приёмки 3.2 (П-32-9): сброс заводит служебную роль, не удаляет её и проходит сквозь
// застревание SecurityManager — на стенде с 18-го сброса все сбросы падали с INTERNAL.
func TestNGPAccessResetThroughStuckSecurityManager(t *testing.T) {
	conn, server, ctx := newAccessFakeServer(t)
	control := func(method, body string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(method, "/control/security", strings.NewReader(body)))
		if rec.Code >= 300 {
			t.Fatalf("/control/security: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	reset := &Access{Store: &NGPAccess{Store: conn}, Fixture: data.OneDomain, StandUsers: []StandUser{{Login: "root", Role: "admin"}}}
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatalf("первый сброс: %v", err)
	}
	if state := control(http.MethodGet, ""); !strings.Contains(state, `"roles":10`) {
		t.Fatalf("после сброса ждали 9 ролей набора и служебную: %s", state)
	}
	// Сброс пишет только разницу (ПС-2): тест портит роль, чтобы сбросу было что писать.
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{ModifiedRoles: []ngp.Role{{ID: fxOperatorRole, Name: "Оператор", Comment: "испорчено"}}}); err != nil {
		t.Fatal(err)
	}
	control(http.MethodPost, `{"stuck":true}`)
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatalf("сброс при застревании: %v", err)
	}
	if state := control(http.MethodGet, ""); !strings.Contains(state, `"stuck":false`) || !strings.Contains(state, `"roles":10`) {
		t.Fatalf("после сброса при застревании: %s", state)
	}
}

// ПС-2 приёмки 3.2 (Г-12): десятки сбросов подряд, каждый переписывал все роли и пользователей
// набора, роняли InfraServer стенда. Сброс пишет только разницу: второй сброс подряд не пишет ничего,
// а то, что тест поменял, — возвращает.
func TestNGPAccessResetWritesOnlyDifference(t *testing.T) {
	conn, server, ctx := newAccessFakeServer(t)
	reset := &Access{Store: &NGPAccess{Store: conn}, Fixture: data.OneDomain, StandUsers: []StandUser{{Login: "root", Role: "admin"}}}
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatalf("первый сброс: %v", err)
	}
	writes := func() (int, int) {
		calls := server.Calls()
		return calls["/axxonsoft.bl.security.SecurityService/ChangeConfig"], calls["/axxonsoft.bl.security.SecurityService/SetGlobalPermissions"]
	}
	cc, gp := writes()
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatalf("второй сброс: %v", err)
	}
	if cc2, gp2 := writes(); cc2 != cc || gp2 != gp {
		t.Fatalf("второй сброс подряд писал: ChangeConfig %d, SetGlobalPermissions %d", cc2-cc, gp2-gp)
	}

	// Тест поменял роль, пользователя (блокировка — поле вне набора) и глобальное право.
	roles, err := conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var role ngp.Role
	for _, r := range roles {
		if r.ID == fxOperatorRole {
			role = r
		}
	}
	role.Comment = "правка теста"
	page, err := conn.Users(ctx, ngp.UserPage{PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	var user ngp.User
	for _, u := range page.Users {
		if u.ID == "90000002-0000-4000-8000-000000000000" {
			user = u
		}
	}
	if user.ID == "" {
		t.Fatal("нет пользователя набора 90000002")
	}
	user.LockedTill = "20991231T000000"
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{ModifiedRoles: []ngp.Role{role}, ModifiedUsers: []ngp.User{user}}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{fxOperatorRole: {DefaultCameraAccess: ngp.CameraFull}}); err != nil {
		t.Fatal(err)
	}
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatalf("сброс после правок: %v", err)
	}
	roles, _ = conn.Roles(ctx)
	for _, r := range roles {
		if r.ID == fxOperatorRole && r.Comment == "правка теста" {
			t.Error("comment роли не возвращён")
		}
	}
	page, _ = conn.Users(ctx, ngp.UserPage{PageSize: 500})
	for _, u := range page.Users {
		if u.ID == user.ID && u.LockedTill != "" {
			t.Errorf("блокировка не снята: %q", u.LockedTill)
		}
	}
	global, err := conn.GlobalPermissions(ctx, []string{fxOperatorRole})
	if err != nil {
		t.Fatal(err)
	}
	if got := global[fxOperatorRole].DefaultCameraAccess; got != ngp.CameraMonitoring {
		t.Errorf("права «Оператора» на камеры = %v, ожидали MON", got)
	}
}

// Формы полей, в которых стенд NGP отдаёт то же, что записано (ПС-2, 2026-12-07): пустой пояс роли —
// нулевой UUID, ExtraFields — ключи с пустыми значениями, «нет функций» — [FORBID_ALL].
func TestResetDiffNormalizesNGPForms(t *testing.T) {
	if !sameRole(ngp.Role{ID: "r", Name: "Роль"}, ngp.Role{ID: "r", Name: "Роль", TimezoneID: zeroUUID}) {
		t.Error("пустой пояс роли и нулевой UUID должны совпадать")
	}
	if sameRole(ngp.Role{ID: "r", Name: "Роль"}, ngp.Role{ID: "r", Name: "Роль", Comment: "x"}) {
		t.Error("comment роли расходится")
	}
	want := ngp.User{ID: "u", Login: "l", Enabled: true}
	now := ngp.User{ID: "u", Login: "l", Enabled: true, DateCreated: "20261207T000000", ExtraFields: map[string]string{"CompanyId": "", "IpAddress": "", "SocialId": ""}}
	if !sameUser(want, now) {
		t.Error("пустые ExtraFields и DateCreated не должны давать разницу")
	}
	now.LockedTill = "20991231T000000"
	if sameUser(want, now) {
		t.Error("блокировка — разница: запись её снимает")
	}
	forbid := []ngp.FeatureAccess{ngp.FeatureAccess(securitypb.EFeatureAccess_FEATURE_ACCESS_FORBID_ALL)}
	for _, nowFeatures := range [][]ngp.FeatureAccess{nil, forbid} {
		if !globalCovers(ngp.GlobalPermissions{FeatureAccess: nowFeatures, MapsAccess: ngp.MapView}, ngp.GlobalPermissions{FeatureAccess: forbid, MapsAccess: ngp.MapView}) {
			t.Errorf("FORBID_ALL против %v должно совпадать", nowFeatures)
		}
	}
	if globalCovers(ngp.GlobalPermissions{FeatureAccess: []ngp.FeatureAccess{7}}, ngp.GlobalPermissions{FeatureAccess: forbid}) {
		t.Error("FORBID_ALL против непустого списка — разница")
	}
	if !globalCovers(ngp.GlobalPermissions{FeatureAccess: []ngp.FeatureAccess{7, 6}, DefaultTelemetryPriority: 1000}, ngp.GlobalPermissions{FeatureAccess: []ngp.FeatureAccess{6, 7}}) {
		t.Error("порядок функций и незаданные поля не должны давать разницу")
	}
}

// ПС-6 приёмки 3.2: на стенде NGP хранит длину пароля 1, а контракт требует от 8
// (../consolem/api/openapi.json:20932-20938). Сброс приводит длину к reference.access.passwordPolicy.minLength
// набора и пишет политику, только если длина разошлась. Сложность не трогает: в NGP она строже
// контракта и проверяет логины записываемых пользователей (../ngp.axxon/BL/NativeBL/SecurityService.cpp:309-330).
func TestNGPAccessResetPasswordMinLength(t *testing.T) {
	conn, server, ctx := newAccessFakeServer(t)
	reset := &Access{Store: &NGPAccess{Store: conn}, Fixture: data.OneDomain, StandUsers: []StandUser{{Login: "root", Role: "admin"}}}
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	policies, err := conn.Policies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	spoiled := *policies.Password
	spoiled.MinimumPasswordLength = 1
	complexity := spoiled.Complexity
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{PasswordPolicy: &spoiled}); err != nil {
		t.Fatal(err)
	}
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	policies, err = conn.Policies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if policies.Password.MinimumPasswordLength != 8 || policies.Password.Complexity != complexity {
		t.Fatalf("политика после сброса: %+v", policies.Password)
	}
	before := server.Calls()["/axxonsoft.bl.security.SecurityService/ChangeConfig"]
	if _, err := reset.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if after := server.Calls()["/axxonsoft.bl.security.SecurityService/ChangeConfig"]; after != before {
		t.Fatalf("сброс без расхождения писал политику: ChangeConfig %d", after-before)
	}
}
