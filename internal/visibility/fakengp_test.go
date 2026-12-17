package visibility_test

import (
	"context"
	"net"
	"slices"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/visibility"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

type fixedSystem ngp.Session

func (s fixedSystem) Do(ctx context.Context, f func(context.Context, ngp.Session) error) error {
	return f(ngp.WithToken(ctx, s.Token), ngp.Session(s))
}

const (
	fakePassword = "test-only-visibility"
	fakeRoleID   = "aaaaaaaa-0000-4000-8000-000000000001"
	fakeUserID   = "aaaaaaaa-0000-4000-8000-000000000002"
	fakeLogin    = "visibility-test"
)

// fakeEnv — подделка NGP с одной ограниченной ролью и её пользователем.
type fakeEnv struct {
	server *fakengp.Server
	conn   *ngp.Conn
	system ngp.Session
	user   ngp.Session
	camera fakengp.Camera
	idx    *index.Index
	// ctx несёт токен системной учётки.
	ctx context.Context
}

func newFakeEnv(t *testing.T) *fakeEnv {
	t.Helper()
	fixture, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: fakePassword})
	if err := server.Load(fixture); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	t.Cleanup(stop)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dial(ctx, addr) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	system, err := conn.Authenticate(t.Context(), "root", fakePassword)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ngp.WithToken(t.Context(), system.Token)
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{
		AddedRoles:       []ngp.Role{{ID: fakeRoleID, Name: fakeLogin}},
		AddedUsers:       []ngp.User{{ID: fakeUserID, Login: fakeLogin, Name: fakeLogin, Enabled: true}},
		AddedAssignments: []ngp.UserAssignment{{UserID: fakeUserID, RoleID: fakeRoleID}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetPasswords(ctx, []ngp.PasswordAssignment{{UserID: fakeUserID, Password: fakePassword}}); err != nil {
		t.Fatal(err)
	}
	camera := fixture.Cameras[0]
	// Устройство в индексе — под uid пакета: его называет событие 44 (ResetDevice).
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "domain"},
		Nodes:   []index.Node{{UID: camera.NodeUID, Name: "Узел", Allocated: true}},
		Devices: []index.Device{{UID: camera.DeviceUID, NodeUID: camera.NodeUID}},
		Cameras: []index.Camera{{AccessPoint: camera.VideoAP, DeviceID: camera.DeviceUID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	user, err := conn.Authenticate(t.Context(), fakeLogin, fakePassword)
	if err != nil {
		t.Fatal(err)
	}
	if len(user.RoleIDs) == 0 {
		t.Fatal("AuthenticateEx2 подделки не вернул roles_ids сеанса")
	}
	if !slices.Contains(user.RoleIDs, fakeRoleID) {
		t.Fatalf("сеанс не получил роль %s", fakeRoleID)
	}
	return &fakeEnv{server: server, conn: conn, system: system, user: user, camera: camera, idx: idx, ctx: ctx}
}

// setDefaultAccess задаёт роли доступ к камерам по умолчанию; DEVICES_SETUP — барьер ФВ-3.
func (e *fakeEnv) setDefaultAccess(t *testing.T, access ngp.CameraAccess) {
	t.Helper()
	if err := e.conn.SetGlobalPermissions(e.ctx, map[string]ngp.GlobalPermissions{fakeRoleID: {
		UnrestrictedAccess: ngp.UnrestrictedNo, DefaultCameraAccess: access,
		// Без DEVICES_SETUP NGP отвечает not_found на AP канала (ngp-ответы-бд-5.md:232, барьер ФВ-3).
		FeatureAccess: []ngp.FeatureAccess{ngp.FeatureDevicesSetup},
	}}); err != nil {
		t.Fatal(err)
	}
}

func (e *fakeEnv) store(t *testing.T) *visibility.Store {
	return visibility.New(t.Context(), e.conn, e.conn, fixedSystem(e.system), visibility.IndexFunc(func() *index.Index { return e.idx }), 64)
}

func TestStoreWithFakeNGP(t *testing.T) {
	env := newFakeEnv(t)
	conn, user, ap := env.conn, env.user, env.camera.VideoAP

	for _, tc := range []struct {
		name              string
		access            ngp.CameraAccess
		visible, readOnly bool
	}{
		{"полная форма", ngp.CameraFull, true, false},
		{"непрозрачная форма", ngp.CameraForbid, false, false},
		{"форма только для чтения", ngp.CameraOnlyArchive, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env.setDefaultAccess(t, tc.access)
			if tc.access != ngp.CameraFull {
				probe, err := conn.ListUnitsByAccessPointsComplete(ngp.WithToken(t.Context(), user.Token), []string{ap}, 5)
				if err != nil {
					t.Fatal(err)
				}
				for _, unit := range probe.Units {
					if unit.AccessPoint == ap && unit.Stripped && unit.Form == ngp.FormUnknown {
						t.Fatal("AP RPC подделки вернул Stripped с заполненным статусом вместо непрозрачного или неизменяемого видеоканала")
					}
				}
			}
			store := env.store(t)
			// П1 приёмки ФВ-1: первый запрос нового набора на подделке получает область сразу, без 503.
			scope, err := store.For(t.Context(), user)
			if err != nil {
				t.Fatalf("первый запрос набора: %v", err)
			}
			uid := extid.FromNGP(ap)
			if scope.Visible == nil || scope.ReadOnly == nil {
				t.Fatal("для ограниченной роли ожидали область с предикатами")
			}
			if v, r := scope.Visible(uid), scope.ReadOnly(uid); v != tc.visible || r != tc.readOnly {
				t.Fatalf("Visible=%v, ReadOnly=%v, ожидали %v, %v", v, r, tc.visible, tc.readOnly)
			}
		})
	}
}
