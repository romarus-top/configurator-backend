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

func TestStoreWithFakeNGP(t *testing.T) {
	const (
		password = "test-only-visibility"
		roleID   = "aaaaaaaa-0000-4000-8000-000000000001"
		userID   = "aaaaaaaa-0000-4000-8000-000000000002"
		login    = "visibility-test"
	)
	fixture, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: password})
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
	system, err := conn.Authenticate(t.Context(), "root", password)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ngp.WithToken(t.Context(), system.Token)
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{
		AddedRoles:       []ngp.Role{{ID: roleID, Name: login}},
		AddedUsers:       []ngp.User{{ID: userID, Login: login, Name: login, Enabled: true}},
		AddedAssignments: []ngp.UserAssignment{{UserID: userID, RoleID: roleID}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := conn.SetPasswords(ctx, []ngp.PasswordAssignment{{UserID: userID, Password: password}}); err != nil {
		t.Fatal(err)
	}
	ap := fixture.Cameras[0].VideoAP
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "domain"},
		Cameras: []index.Camera{{AccessPoint: ap}},
	})
	if err != nil {
		t.Fatal(err)
	}

	user, err := conn.Authenticate(t.Context(), login, password)
	if err != nil {
		t.Fatal(err)
	}
	if len(user.RoleIDs) == 0 {
		t.Fatal("AuthenticateEx2 подделки не вернул roles_ids сеанса")
	}
	if !slices.Contains(user.RoleIDs, roleID) {
		t.Fatalf("сеанс не получил роль %s", roleID)
	}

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
			if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{roleID: {
				UnrestrictedAccess: ngp.UnrestrictedNo, DefaultCameraAccess: tc.access,
				// Без DEVICES_SETUP NGP отвечает not_found на AP канала (ngp-ответы-бд-5.md:232, барьер ФВ-3).
				FeatureAccess: []ngp.FeatureAccess{ngp.FeatureDevicesSetup},
			}}); err != nil {
				t.Fatal(err)
			}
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
			store := visibility.New(t.Context(), conn, conn, fixedSystem(system), visibility.IndexFunc(func() *index.Index { return idx }), 64)
			scope := ready(t, store, user)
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
