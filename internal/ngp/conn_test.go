package ngp_test

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

const testPassword = "test-pass-not-a-secret"

// startFake поднимает поддельный NGP по TLS на 127.0.0.1:0 и возвращает настройки адаптера.
func startFake(t *testing.T) ngp.Config {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: testPassword})
	s.Load(st)
	ca, err := fakengp.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := ca.ServerTLSConfig("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	gs := s.GRPCServer(grpc.Creds(credentials.NewTLS(tlsCfg)))
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go gs.Serve(lis)
	t.Cleanup(gs.Stop)
	caFile := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(caFile, ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	return ngp.Config{Addr: lis.Addr().String(), CAFile: caFile, ServerName: "localhost", CallTimeout: 3 * time.Second}
}

func dial(t *testing.T, cfg ngp.Config) *ngp.Conn {
	t.Helper()
	c, err := ngp.Dial(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestAdapterAuthenticatesAgainstFake(t *testing.T) {
	c := dial(t, startFake(t))
	s, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if s.UserID != "90000001-0000-4000-8000-000000000000" {
		t.Errorf("UserID = %q", s.UserID)
	}
	if s.Login != "root" {
		t.Errorf("Login = %q", s.Login)
	}
	if s.Token == "" {
		t.Error("пустой токен")
	}
	if !s.ExpiresAt.After(time.Now()) {
		t.Errorf("ExpiresAt = %v не в будущем", s.ExpiresAt)
	}
}

func TestWithTokenPassesFakeAuth(t *testing.T) {
	c := dial(t, startFake(t))
	s, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Config().ListUnits(t.Context(), &configpb.ListUnitsRequest{}); err == nil {
		t.Error("без токена ожидалась ошибка")
	}
	if _, err := c.Config().ListUnits(ngp.WithToken(t.Context(), s.Token), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("с токеном: %v", err)
	}
}

func TestDialRejectsBadCAFile(t *testing.T) {
	cfg := startFake(t)
	cfg.CAFile = filepath.Join(t.TempDir(), "нет.pem")
	if _, err := ngp.Dial(cfg); err == nil {
		t.Fatal("ожидалась ошибка чтения CA")
	}
}
