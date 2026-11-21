package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/api"
	"github.com/romarus-top/configurator-backend/internal/caps"
	"github.com/romarus-top/configurator-backend/internal/config"
	"github.com/romarus-top/configurator-backend/internal/httpapi"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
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

// Origin: null при З-1 и ключе стенда с NGP не на loopback — предупреждение при старте.
func TestWarnNullOriginRisk(t *testing.T) {
	devTest := map[string]string{
		"CONFIGURATOR_DEV_LOGIN": "1", "CONFIGURATOR_VISIBILITY_ALL": "1", "CONFIGURATOR_DEV_NGP_USER": "u", "CONFIGURATOR_DEV_NGP_PASSWORD": "p",
		"CONFIGURATOR_TEST_SUPPORT": "1",
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range devTest {
			m[k] = v
		}
		for k, v := range extra {
			if v == "" {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	for _, c := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"З-1, ключ, NGP удалённый", with(map[string]string{"CONFIGURATOR_NGP_ADDR": "10.0.0.5:20109"}), true},
		{"З-1, ключ, NGP на loopback", with(map[string]string{"CONFIGURATOR_NGP_ADDR": "127.0.0.1:21109"}), false},
		{"З-1, ключ, NGP localhost", with(map[string]string{"CONFIGURATOR_NGP_ADDR": "localhost:21109"}), false},
		{"только З-1", with(map[string]string{"CONFIGURATOR_NGP_ADDR": "10.0.0.5:20109", "CONFIGURATOR_TEST_SUPPORT": ""}), false},
		{"только ключ", with(map[string]string{"CONFIGURATOR_NGP_ADDR": "10.0.0.5:20109", "CONFIGURATOR_DEV_LOGIN": ""}), false},
	} {
		cfg, err := config.Load(func(k string) string { return c.env[k] }, "127.0.0.1:18081")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var buf bytes.Buffer
		warnNullOriginRisk(slog.New(slog.NewJSONHandler(&buf, nil)), cfg)
		out := buf.String()
		got := strings.Contains(out, `"level":"WARN"`) &&
			strings.Contains(out, "страница с Origin null (в т.ч. sandbox-iframe любого сайта) получит данные учётки NGP")
		if got != c.want {
			t.Errorf("%s: предупреждение = %v, ожидали %v; журнал %q", c.name, got, c.want, out)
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
