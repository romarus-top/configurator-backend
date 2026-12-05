package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"configurator-backend/api"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/config"
	"configurator-backend/internal/httpapi"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

// okSessions — вход «выполнен», NGP не нужен.
type okSessions struct{}

func (okSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ctx, ngp.Session{Token: "t"})
}

func originNullReflected(t *testing.T, cfg config.Config) (reflected bool, d httpapi.Deps) {
	t.Helper()
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	d = httpapi.Deps{Caps: tbl}
	applyTestSupport(&d, cfg)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "null")
	rec := httptest.NewRecorder()
	httpapi.New(d).ServeHTTP(rec, req)
	return rec.Header().Get("Access-Control-Allow-Origin") == "null", d
}

func TestOriginNullOnlyWithTestSupport(t *testing.T) {
	if got, d := originNullReflected(t, config.Config{}); got || d.Tests.Enabled {
		t.Fatalf("без ключа: Origin null отражён=%v, Tests=%+v", got, d.Tests)
	}
	got, d := originNullReflected(t, config.Config{TestSupport: true})
	if !got || !d.Tests.Enabled || d.Tests.Resetter != nil {
		t.Fatalf("с ключом: отражён=%v, Tests=%+v", got, d.Tests)
	}
	if _, d := originNullReflected(t, config.Config{TestSupport: true, TestResetURL: "http://127.0.0.1:21110"}); d.Tests.Resetter == nil {
		t.Fatal("Resetter не создан при заданном URL")
	}
}

// К-4, вариант в) (С-К4): при NGP не на loopback страница тестов открывается с HTTP-адреса
// на loopback, поэтому Origin: null не отражается даже с ключом служебных операций.
func TestOriginNullRefusedWithRemoteNGP(t *testing.T) {
	for _, c := range []struct {
		addr string
		want bool
	}{
		{"", true},
		{"127.0.0.1:21109", true},
		{"localhost:21109", true},
		{"[::1]:21109", true},
		{"192.168.1.51:11010", false},
		{"10.0.0.5:20109", false},
	} {
		cfg := config.Config{TestSupport: true}
		cfg.NGP.Addr = c.addr
		got, d := originNullReflected(t, cfg)
		if got != c.want || !d.Tests.Enabled {
			t.Errorf("NGP %q: Origin null отражён=%v, ожидали %v; Tests=%+v", c.addr, got, c.want, d.Tests)
		}
	}
}

func TestVersionOptionsUseTestTiming(t *testing.T) {
	opts := versionOptions(config.Config{TestLease: 5 * time.Second, TestSkew: 100 * time.Millisecond})
	if opts.Lease != 5*time.Second || opts.Skew != 100*time.Millisecond {
		t.Fatalf("Options = %+v", opts)
	}
	if got := versionOptions(config.Config{}); got.Lease != 0 || got.Skew != 0 {
		t.Fatalf("по умолчанию сроки не должны задаваться: %+v", got)
	}
}

func TestDevLoginEnablesLocalOriginsOnly(t *testing.T) {
	env := map[string]string{
		"CONFIGURATOR_DEV_LOGIN":        "1",
		"CONFIGURATOR_VISIBILITY_ALL":   "1",
		"CONFIGURATOR_DEV_NGP_USER":     "user",
		"CONFIGURATOR_DEV_NGP_PASSWORD": "password",
	}
	cfg, err := config.Load(func(key string) string { return env[key] }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	d, err := newDeps(tbl, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !d.LocalOriginsOnly {
		t.Fatal("LocalOriginsOnly = false при CONFIGURATOR_DEV_LOGIN=1")
	}
}

func TestLocalOriginsOnlyDisabledWithoutDevLogin(t *testing.T) {
	cfg, err := config.Load(func(string) string { return "" }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	d, err := newDeps(tbl, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if d.LocalOriginsOnly {
		t.Fatal("LocalOriginsOnly = true без CONFIGURATOR_DEV_LOGIN")
	}
}

// Остановка с открытым потоком: потоки завершаются сразу, ошибки нет.
func TestServeStopsFastWithOpenStream(t *testing.T) {
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.New(httpapi.Deps{Caps: tbl, Sessions: okSessions{}})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- serve(ctx, &http.Server{Handler: h}, ln, 5*time.Second) }()

	resp, err := http.Get("http://" + ln.Addr().String() + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("статус %d", resp.StatusCode)
	}
	start := time.Now()
	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("остановка с ошибкой: %v", err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("остановка заняла %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("остановка не завершилась за 3 с")
	}
}

// Предел watch берётся из reference (limits.watchMax), а не литералом.
func TestNewDepsPassesWatchMaxFromReference(t *testing.T) {
	cfg, err := config.Load(func(string) string { return "" }, "127.0.0.1:18081")
	if err != nil {
		t.Fatal(err)
	}
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	d, err := newDeps(tbl, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if d.Stream.WatchMax != 200 {
		t.Fatalf("Stream.WatchMax = %d, ожидали 200", d.Stream.WatchMax)
	}
}

// Проверка Host (DNS rebinding) включается при З-1 или ключе служебных операций.
func TestLoopbackHostOnlyFollowsFlags(t *testing.T) {
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"без флагов", map[string]string{}, false},
		{"З-1", map[string]string{
			"CONFIGURATOR_DEV_LOGIN": "1", "CONFIGURATOR_VISIBILITY_ALL": "1", "CONFIGURATOR_DEV_NGP_USER": "u", "CONFIGURATOR_DEV_NGP_PASSWORD": "p",
		}, true},
		{"ключ стенда", map[string]string{"CONFIGURATOR_TEST_SUPPORT": "1"}, true},
	} {
		cfg, err := config.Load(func(k string) string { return c.env[k] }, "127.0.0.1:18081")
		if err != nil {
			t.Fatal(err)
		}
		d, err := newDeps(tbl, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if d.LoopbackHostOnly != c.want {
			t.Errorf("%s: LoopbackHostOnly = %v, ожидали %v", c.name, d.LoopbackHostOnly, c.want)
		}
	}
}

// С ключом стенда и NGP не на loopback бакенд пишет при старте, что Origin: null не принимает (К-4 в).
func TestLogNullOriginRefused(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  config.Config
		want bool
	}{
		{"ключ, NGP удалённый", config.Config{TestSupport: true, NGP: ngp.Config{Addr: "10.0.0.5:20109"}}, true},
		{"ключ, NGP на loopback", config.Config{TestSupport: true, NGP: ngp.Config{Addr: "127.0.0.1:21109"}}, false},
		{"без ключа, NGP удалённый", config.Config{NGP: ngp.Config{Addr: "10.0.0.5:20109"}}, false},
	} {
		var buf bytes.Buffer
		logNullOriginRefused(slog.New(slog.NewJSONHandler(&buf, nil)), c.cfg)
		got := strings.Contains(buf.String(), "Origin: null не принимается")
		if got != c.want {
			t.Errorf("%s: запись = %v, ожидали %v; журнал %q", c.name, got, c.want, buf.String())
		}
	}
}

type failedIndexSource struct{}

func (failedIndexSource) Index(context.Context, ngp.Session) (*index.Index, error) {
	return nil, errors.New("NGP недоступен")
}

func TestWarmIndexFailureIsWarning(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	warmIndex(log, failedIndexSource{}, okSessions{})
	out := logs.String()
	if !strings.Contains(out, `"level":"WARN"`) || !strings.Contains(out, "прогрев индекса") {
		t.Fatalf("нет WARN о сбое прогрева: %s", out)
	}
}

func TestFakeNodeDialerUsesLoopbackAndTargetMetadata(t *testing.T) {
	const password = "fake-dialer-test-password"
	server := fakengp.New(fakengp.Options{Password: password})
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	ca, err := fakengp.NewCA()
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig, err := ca.ServerTLSConfig("localhost", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	grpcServer := server.GRPCServer(grpc.Creds(credentials.NewTLS(tlsConfig)))
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(func() { grpcServer.Stop(); listener.Close() })
	caFile := t.TempDir() + "/ca.pem"
	if err := os.WriteFile(caFile, ca.CertPEM(), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := ngp.Config{Addr: listener.Addr().String(), CAFile: caFile, ServerName: "localhost"}
	conn, err := ngp.Dial(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := conn.Authenticate(t.Context(), "root", password)
	if err != nil {
		t.Fatal(err)
	}
	info, err := conn.SelfInfoAt(ngp.WithToken(t.Context(), session.Token), ngp.NewTestTargetDialer(cfg), "10.20.1.10:20111")
	if err != nil {
		t.Fatal(err)
	}
	if info.NodeName != "20000001-0000-4000-8000-000000000000" {
		t.Fatalf("узел по метаданным = %q", info.NodeName)
	}
}
