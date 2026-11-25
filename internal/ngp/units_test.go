package ngp_test

import (
	"context"
	"errors"
	"net"
	"slices"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func startAdapterFake(t *testing.T, patch []byte, opts fakengp.Options, dialOpts ...grpc.DialOption) (*ngp.Conn, *fakengp.Server, context.Context) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Password == "" {
		opts.Password = testPassword
	}
	s := fakengp.New(opts)
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	dialOpts = append([]grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dialBuf(ctx, addr)
		}),
	}, dialOpts...)
	c, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"}, dialOpts...)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		stop()
	})
	session, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return c, s, ngp.WithToken(t.Context(), session.Token)
}

func TestAdapterStripsSecretProperties(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	t.Run("volume among storage children", func(t *testing.T) {
		units, notFound, unreachable, err := c.ListUnitsStream(ctx, []string{"50000009-0000-4000-8000-000000000000"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(notFound) != 0 || len(unreachable) != 0 {
			t.Fatalf("NotFound = %v, Unreachable = %v", notFound, unreachable)
		}
		if len(units) != 1 {
			t.Fatalf("units = %d, ожидали 1", len(units))
		}
		var volume *ngp.Unit
		for i := range units[0].Children {
			if units[0].Children[i].UID == "60000022-0000-4000-8000-000000000000" {
				volume = &units[0].Children[i]
				break
			}
		}
		if volume == nil {
			t.Fatal("сетевой том не найден среди детей хранилища")
		}
		assertNoSecretProperties(t, *volume)
		// ADR-018, правка Т1и: user тома — логин NAS, открыт; пароль группы отсеян, его наличие — в SecretsSet.
		params, _ := volume.Properties[ngp.ConnectionParams].(map[string]any)
		if params["user"] != "fake-user" {
			t.Errorf("connection_params.user = %#v, ожидали fake-user", params["user"])
		}
		if _, ok := params["password"]; ok || !volume.SecretsSet["password"] {
			t.Errorf("пароль тома: в группе %v, SecretsSet %v", ok, volume.SecretsSet)
		}
		if volume.Properties["volume_id"] != volume.UID {
			t.Errorf("volume_id = %v, ожидали %q", volume.Properties["volume_id"], volume.UID)
		}
	})

	t.Run("device", func(t *testing.T) {
		units, _, _, err := c.ListUnitsStream(ctx, []string{"hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(units) != 1 {
			t.Fatalf("units = %d, ожидали 1", len(units))
		}
		// ADR-018, правка 1.1: user устройства — логин камеры, не секрет (план 1.1, K1).
		if got := units[0].Properties["user"]; got != "fake-camera-login" {
			t.Errorf("user устройства = %#v, ожидали \"fake-camera-login\"", got)
		}
		assertNoSecretProperties(t, units[0], "user")
		if units[0].Properties["vendor"] == "" {
			t.Error("обычное свойство vendor потеряно")
		}
	})
}

func assertNoSecretProperties(t *testing.T, unit ngp.Unit, allowed ...string) {
	t.Helper()
	for _, properties := range []map[string]any{unit.Properties, unit.Traits} {
		for _, name := range []string{"password", "passcode", "user", "login"} {
			if slices.Contains(allowed, name) {
				continue
			}
			if _, ok := properties[name]; ok {
				t.Errorf("свойство %q не отсеяно у %s", name, unit.UID)
			}
		}
	}
}

func TestAdapterListUnitsNotFound(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	units, notFound, unreachable, err := c.ListUnitsStream(ctx, []string{"missing-unit"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 0 {
		t.Errorf("units = %v, ожидали пусто", units)
	}
	if len(notFound) != 1 || notFound[0] != "missing-unit" {
		t.Errorf("NotFound = %v", notFound)
	}
	if len(unreachable) != 0 {
		t.Errorf("Unreachable = %v", unreachable)
	}
}

func TestAdapterListUnitsUnreachable(t *testing.T) {
	const nodeUID = "20000001-0000-4000-8000-000000000000"
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{UnavailableNodes: []string{nodeUID}})

	units, notFound, unreachable, err := c.ListUnitsStream(ctx, []string{nodeUID}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 0 || len(notFound) != 0 {
		t.Errorf("units = %v, NotFound = %v", units, notFound)
	}
	if len(unreachable) != 1 || unreachable[0] != nodeUID {
		t.Errorf("Unreachable = %v", unreachable)
	}
}

func TestAdapterListUnitsErrorIsProblem(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	ctx, cancel := context.WithCancel(ctx)
	cancel()

	_, _, _, err := c.ListUnitsStream(ctx, nil, 0)
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %T %v, ожидали *problem.Problem", err, err)
	}
}

func TestAdapterReadsPrivacyMaskPolygon(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	cameras, _, _, err := c.BatchGetCameras(ctx, []string{"30000044-0000-4000-8000-000000000000"})
	if err != nil || len(cameras) != 1 {
		t.Fatalf("BatchGetCameras = %v, %v", cameras, err)
	}
	units, _, _, err := c.ListUnitsStream(ctx, []string{cameras[0].DeviceID + "/VideoChannel.0"}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("ListUnits = %v, %v", units, err)
	}
	for _, child := range units[0].Children {
		if child.Type != "PrivacyMask" {
			continue
		}
		polygon, ok := child.Properties["privacy_mask"].(ngp.SimplePolygon)
		if !ok || len(polygon.Points) != 4 || polygon.Points[0] != (ngp.Point{X: 0.62, Y: 0.08}) {
			t.Fatalf("privacy_mask = %#v", child.Properties["privacy_mask"])
		}
		return
	}
	t.Fatal("дочерний PrivacyMask не найден")
}
