package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	values := make([]time.Duration, 200)
	for i := range values {
		values[i] = time.Duration(200-i) * time.Millisecond
	}

	if got := percentile(values, 95); got != 190*time.Millisecond {
		t.Fatalf("p95 из 200 значений = %v, ожидалось 190ms", got)
	}
}

func TestExitCodeOnThreshold(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(150 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer srv.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = srv.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"top"}
	cfg.TopP95 = 100 * time.Millisecond

	if got := runBench(cfg, io.Discard, io.Discard); got != 1 {
		t.Fatalf("код выхода = %d, ожидался 1 при p95 выше порога", got)
	}
}

func TestTopUsesPlanRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tree/children" || r.URL.Query().Get("layout") != "folders" {
			t.Errorf("неожиданный запрос: %s", r.URL.String())
		}
		if _, ok := r.URL.Query()["limit"]; ok {
			t.Errorf("сценарий из плана не задаёт limit: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"folder","kind":"folder"}]}`)
	}))
	defer srv.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = srv.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"top"}
	if got := runBench(cfg, io.Discard, io.Discard); got != 0 {
		t.Fatalf("код выхода = %d, ожидался 0", got)
	}
}

func TestNon2xxFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "маршрут не реализован", http.StatusNotFound)
	}))
	defer srv.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = srv.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"top"}

	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 1 {
		t.Fatalf("код выхода = %d, ожидался 1 при HTTP 404", got)
	}
	if !strings.Contains(stderr.String(), "HTTP 404") || !strings.Contains(stderr.String(), "верхний уровень") {
		t.Fatalf("непонятная ошибка провала: %q", stderr.String())
	}
}

func TestDiscoverIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/tree/children":
			switch r.URL.Query().Get("parentId") {
			case "":
				_, _ = io.WriteString(w, `{"items":[{"id":"domain","kind":"domain","name":"Домен","parentId":null,"hasChildren":true}]}`)
				return
			case "domain":
				if r.URL.Query().Get("layout") == "servers" {
					_, _ = io.WriteString(w, `{"items":[{"id":"server-small","kind":"server","name":"Малый","parentId":"domain","hasChildren":true},{"id":"server-large","kind":"server","name":"Большой","parentId":"domain","hasChildren":true}]}`)
					return
				}
				_, _ = io.WriteString(w, `{"items":[{"id":"folder-small","kind":"folder","name":"Малая","parentId":"domain","hasChildren":true},{"id":"folder-root","kind":"folder","name":"Корневая","parentId":"domain","hasChildren":true}]}`)
				return
			case "server-small":
				_, _ = io.WriteString(w, `{"items":[],"parentCount":2}`)
				return
			case "server-large":
				_, _ = io.WriteString(w, `{"items":[],"parentCount":15}`)
				return
			case "folder-small":
				_, _ = io.WriteString(w, `{"items":[],"parentCount":3}`)
				return
			case "folder-root":
				_, _ = io.WriteString(w, `{"items":[{"id":"folder-large","kind":"folder","name":"Вложенная","parentId":"folder-root","hasChildren":true}],"parentCount":4}`)
				return
			case "folder-large":
				_, _ = io.WriteString(w, `{"items":[],"parentCount":20}`)
				return
			}
		case "/units":
			if r.URL.Query().Get("implements") != "vms.camera/1" {
				t.Errorf("камеры запрошены без профиля: %s", r.URL.String())
			}
			if r.URL.Query().Get("cursor") == "next" {
				_, _ = io.WriteString(w, `{"items":[{"uid":"camera-3","kind":"camera","name":"Третья","parentId":null,"version":"1","properties":{}}]}`)
				return
			}
			_, _ = io.WriteString(w, `{"items":[{"uid":"camera-1","kind":"camera","name":"Первая","parentId":null,"version":"1","properties":{}},{"uid":"camera-2","kind":"camera","name":"Вторая","parentId":null,"version":"1","properties":{}}],"nextCursor":"next"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	folderTop := []byte(`{"items":[{"id":"domain","kind":"domain","name":"Домен","parentId":null,"hasChildren":true}]}`)
	got, err := discoverIDs(srv.Client(), srv.URL, folderTop)
	if err != nil {
		t.Fatalf("выбор uid: %v", err)
	}
	if got.ServerID != "server-large" {
		t.Errorf("сервер = %q, ожидался server-large", got.ServerID)
	}
	if got.FolderID != "folder-large" {
		t.Errorf("папка = %q, ожидалась folder-large", got.FolderID)
	}
	if fmt.Sprint(got.CameraIDs) != "[camera-1 camera-2 camera-3]" {
		t.Errorf("камеры = %v, ожидались три камеры из двух страниц", got.CameraIDs)
	}
}

func TestEmptyTopItemsFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer srv.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = srv.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"top"}
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 1 {
		t.Fatalf("код выхода = %d, ожидался 1 при пустом items", got)
	}
	if !strings.Contains(stderr.String(), "пустой items") {
		t.Fatalf("нет причины провала: %q", stderr.String())
	}
}

func TestColdStartRequiresAndChecksRPC(t *testing.T) {
	calls := 0
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"folder","kind":"folder"}]}`)
	}))
	defer backend.Close()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"ListUnits":%d}`, calls)
	}))
	defer control.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = control.URL
	cfg.Measurements = 1
	cfg.Scenarios = []string{"cold"}
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 1 || !strings.Contains(stderr.String(), "RPC 0, ожидалось 7") {
		t.Fatalf("нулевое число RPC построения принято: код %d, ошибка %q", got, stderr.String())
	}

	calls = 7
	stderr.Reset()
	if got := runBench(cfg, io.Discard, &stderr); got != 0 {
		t.Fatalf("построение за 7 RPC не принято: код %d, ошибка %q", got, stderr.String())
	}
	calls = 4
	stderr.Reset()
	if got := runBench(cfg, io.Discard, &stderr); got != 1 || !strings.Contains(stderr.String(), "построение индекса") {
		t.Fatalf("неверное число RPC построения принято: код %d, ошибка %q", got, stderr.String())
	}
}

func TestColdStartBuildRPCConfigurable(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"folder","kind":"folder"}]}`)
	}))
	defer backend.Close()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ListUnits":5}`)
	}))
	defer control.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = control.URL
	cfg.Measurements = 1
	cfg.Scenarios = []string{"cold"}
	cfg.BuildRPC = 5
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 0 {
		t.Fatalf("пять RPC построения не приняты при настройке 5: код %d, ошибка %q", got, stderr.String())
	}
}

func TestColdStartKeepsStartupRPC(t *testing.T) {
	var resets atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"folder","kind":"folder"}]}`)
	}))
	defer backend.Close()
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/control/calls/reset" {
			resets.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"/axxonsoft.bl.auth.AuthenticationService/AuthenticateEx2":1,"/axxonsoft.bl.config.ConfigurationService/ListUnits":3,"/axxonsoft.bl.config.ConfigurationService/ListUnitsByAccessPoints":1,"/axxonsoft.bl.domain.DomainManager/EnumerateNodes":1,"/axxonsoft.bl.domain.DomainService/ListCameras":1,"/axxonsoft.bl.groups.GroupManager/ListGroups":1}`)
	}))
	defer control.Close()

	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = control.URL
	cfg.Measurements = 1
	cfg.Scenarios = []string{"cold"}
	if got := runBench(cfg, io.Discard, io.Discard); got != 0 {
		t.Fatalf("код выхода = %d, ожидался 0 при семи RPC построения и одном входе", got)
	}
	if resets.Load() != 0 {
		t.Fatalf("сбросов счётчиков %d, ожидалось 0", resets.Load())
	}
}

func TestWarmRPCCountChecksFourOperations(t *testing.T) {
	var requests []string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/tree/paths" {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"camera-1","uid":"camera-1","kind":"camera"}]}`)
	}))
	defer backend.Close()
	var resets atomic.Int32
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			resets.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer control.Close()

	requestURLs := []string{
		treeURL(backend.URL, "folders", ""), pathsURL(backend.URL, "camera-1"),
		unitsSearchURL(backend.URL, ""), backend.URL + "/units/camera-1",
	}
	for _, requestURL := range requestURLs {
		got, err := warmOperationRPC(backend.Client(), control.URL, requestURL)
		if err != nil {
			t.Fatalf("замер RPC: %v", err)
		}
		if got != 0 {
			t.Fatalf("RPC = %d, ожидалось 0", got)
		}
	}
	if resets.Load() != 4 {
		t.Fatalf("сбросов %d, ожидалось 4", resets.Load())
	}
	want := []string{"/tree/children", "/tree/paths", "/units", "/units/camera-1"}
	if fmt.Sprint(requests) != fmt.Sprint(want) {
		t.Fatalf("запросы = %v, ожидались %v", requests, want)
	}
}

func TestCompareJSON(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.json")
	delayed := filepath.Join(dir, "delayed.json")
	writeReport := func(path string, p95 int64) {
		body := fmt.Sprintf(`{"scenarios":[{"name":"top","p95":%d}]}`, p95)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeReport(base, int64(100*time.Millisecond))
	writeReport(delayed, int64(105*time.Millisecond))
	if got := compareReports(base, delayed, io.Discard, io.Discard); got != 0 {
		t.Fatalf("рост на 5ms не принят: код %d", got)
	}
	writeReport(delayed, int64(106*time.Millisecond))
	var stderr bytes.Buffer
	if got := compareReports(base, delayed, io.Discard, &stderr); got != 1 {
		t.Fatalf("рост на 6ms принят: код %d, ошибка %q", got, stderr.String())
	}
}

func TestCompareJSONSkipsColdStart(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.json")
	delayed := filepath.Join(dir, "delayed.json")
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[{"id":"folder","kind":"folder"}]}`)
	}))
	defer backend.Close()
	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = ""
	cfg.Measurements = 1
	cfg.Scenarios = []string{"cold"}
	cfg.JSONPath = base
	if got := runBench(cfg, io.Discard, io.Discard); got != 0 {
		t.Fatalf("не записан базовый отчёт: код %d", got)
	}
	write := func(path string, cold, top time.Duration) {
		report := benchReport{Scenarios: []benchResult{{Name: "cold", P95: cold}, {Name: "top", P95: top}}}
		if err := writeReport(path, report); err != nil {
			t.Fatal(err)
		}
	}
	write(delayed, 200*time.Millisecond, 101*time.Millisecond)
	body, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	var report benchReport
	if err := json.Unmarshal(body, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Scenarios) != 1 || report.Scenarios[0].Name != "cold" {
		t.Fatalf("имя холодного старта в JSON = %+v, ожидалось cold", report.Scenarios)
	}
	report.Scenarios = append(report.Scenarios, benchResult{Name: "top", P95: 100 * time.Millisecond})
	if err := writeReport(base, report); err != nil {
		t.Fatal(err)
	}
	if got := compareReports(base, delayed, io.Discard, io.Discard); got != 0 {
		t.Fatalf("рост холодного старта учтён в сравнении: код %d", got)
	}
}

func TestCardScenariosMeasureExpectedStatus(t *testing.T) {
	for _, name := range []string{"kinds", "kinds-304", "kind", "card", "card-streams", "schema"} {
		t.Run(name, func(t *testing.T) {
			backend := newCardBenchBackend(t, 0, `{"items":[]}`)
			defer backend.Close()

			cfg := defaultBenchConfig()
			cfg.BackendURL = backend.URL
			cfg.ControlURL = ""
			cfg.Warmup = 0
			cfg.Measurements = 1
			cfg.Scenarios = []string{name}
			cfg.JSONPath = filepath.Join(t.TempDir(), "report.json")
			var stderr bytes.Buffer
			if got := runBench(cfg, io.Discard, &stderr); got != 0 {
				t.Fatalf("код выхода = %d, ожидался 0: %s", got, stderr.String())
			}
			body, err := os.ReadFile(cfg.JSONPath)
			if err != nil {
				t.Fatal(err)
			}
			var report benchReport
			if err := json.Unmarshal(body, &report); err != nil {
				t.Fatal(err)
			}
			if len(report.Scenarios) != 1 || report.Scenarios[0].Name != name || report.Scenarios[0].P95 <= 0 {
				t.Fatalf("сценарий не измерен: %+v", report.Scenarios)
			}
		})
	}
}

func TestCardScenariosFailAboveThreshold(t *testing.T) {
	delays := map[string]time.Duration{
		"kinds": 60 * time.Millisecond, "kinds-304": 20 * time.Millisecond,
		"kind": 30 * time.Millisecond, "card": 110 * time.Millisecond,
		"card-streams": 110 * time.Millisecond, "schema": 30 * time.Millisecond,
	}
	for _, name := range []string{"kinds", "kinds-304", "kind", "card", "card-streams", "schema"} {
		t.Run(name, func(t *testing.T) {
			backend := newCardBenchBackend(t, delays[name], `{"items":[]}`)
			defer backend.Close()
			cfg := defaultBenchConfig()
			cfg.BackendURL = backend.URL
			cfg.ControlURL = ""
			cfg.Warmup = 0
			cfg.Measurements = 1
			cfg.Scenarios = []string{name}
			if got := runBench(cfg, io.Discard, io.Discard); got != 1 {
				t.Fatalf("код выхода = %d, ожидался 1 при p95 выше порога", got)
			}
		})
	}
}

func TestCardScenariosFailOnWarmRPC(t *testing.T) {
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/control/calls/reset" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ListUnits":1}`)
	}))
	defer control.Close()

	for _, name := range []string{"kinds", "kinds-304", "kind", "card", "card-streams", "schema"} {
		t.Run(name, func(t *testing.T) {
			backend := newCardBenchBackend(t, 0, `{"items":[]}`)
			defer backend.Close()
			cfg := defaultBenchConfig()
			cfg.BackendURL = backend.URL
			cfg.ControlURL = control.URL
			cfg.Warmup = 0
			cfg.Measurements = 1
			cfg.Scenarios = []string{name}
			var stderr bytes.Buffer
			if got := runBench(cfg, io.Discard, &stderr); got != 1 || !strings.Contains(stderr.String(), "RPC на прогретый запрос: 1") {
				t.Fatalf("RPC на прогретом запросе принят: код %d, ошибка %q", got, stderr.String())
			}
		})
	}
}

func TestKindsNoRouteFails(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"NO_ROUTE"}`)
	}))
	defer backend.Close()
	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"kinds"}
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 1 || !strings.Contains(stderr.String(), "Описания видов") || !strings.Contains(stderr.String(), "HTTP 404") {
		t.Fatalf("404 NO_ROUTE: код %d, ошибка %q", got, stderr.String())
	}
}

func TestKindsSizeLimit(t *testing.T) {
	backend := newCardBenchBackend(t, 0, `{"items":[]}`+strings.Repeat(" ", 100*1024))
	defer backend.Close()
	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"kinds"}
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 1 || !strings.Contains(stderr.String(), "размер /kinds") {
		t.Fatalf("ответ больше 100 КБ принят: код %d, ошибка %q", got, stderr.String())
	}
}

func TestCardCameraWithMostStreams(t *testing.T) {
	backend := newCardBenchBackend(t, 0, `{"items":[]}`)
	defer backend.Close()
	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"card"}
	if got := runBench(cfg, io.Discard, io.Discard); got != 0 {
		t.Fatalf("код выхода = %d, ожидался 0", got)
	}
	if got := backend.requestedCard(); got != "camera-b" {
		t.Fatalf("выбрана камера %q, ожидалась camera-b с тремя потоками", got)
	}
}

func TestCardCameraWithoutStreamsUsesFirstAndWarns(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/units" && r.URL.Query().Get("kind") == "camera":
			_, _ = io.WriteString(w, `{"items":[{"uid":"camera-first"},{"uid":"camera-second"}]}`)
		case r.URL.Path == "/units" && r.URL.Query().Get("implements") == "vms.stream/1":
			_, _ = io.WriteString(w, `{"items":[]}`)
		case r.URL.Path == "/units/camera-first":
			_, _ = io.WriteString(w, `{"uid":"camera-first"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	cfg := defaultBenchConfig()
	cfg.BackendURL = backend.URL
	cfg.ControlURL = ""
	cfg.Warmup = 0
	cfg.Measurements = 1
	cfg.Scenarios = []string{"card"}
	var stderr bytes.Buffer
	if got := runBench(cfg, io.Discard, &stderr); got != 0 || !strings.Contains(stderr.String(), "потоков нет") {
		t.Fatalf("камера без потоков: код %d, предупреждение %q", got, stderr.String())
	}
}

type cardBenchServer struct {
	*httptest.Server
	card atomic.Value
}

func newCardBenchBackend(t *testing.T, delay time.Duration, kindsBody string) *cardBenchServer {
	t.Helper()
	result := &cardBenchServer{}
	result.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delay > 0 {
			time.Sleep(delay)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/kinds":
			if r.Header.Get("If-None-Match") != "" {
				if r.Header.Get("If-None-Match") != `"kinds-tag"` {
					t.Errorf("неверный If-None-Match: %q", r.Header.Get("If-None-Match"))
				}
				w.Header().Set("ETag", `"kinds-tag"`)
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", `"kinds-tag"`)
			_, _ = io.WriteString(w, kindsBody)
		case r.URL.Path == "/kinds/camera":
			_, _ = io.WriteString(w, `{"code":"camera"}`)
		case r.URL.Path == "/units" && r.URL.Query().Get("kind") == "camera":
			_, _ = io.WriteString(w, `{"items":[{"uid":"camera-a"},{"uid":"camera-b"},{"uid":"camera-c"}]}`)
		case r.URL.Path == "/units" && r.URL.Query().Get("implements") == "vms.stream/1":
			count := map[string]int{"camera-a": 1, "camera-b": 3, "camera-c": 0}[r.URL.Query().Get("parentId")]
			items := make([]map[string]string, count)
			for i := range items {
				items[i] = map[string]string{"uid": fmt.Sprintf("stream-%d", i)}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case strings.HasPrefix(r.URL.Path, "/units/") && strings.HasSuffix(r.URL.Path, "/schema"):
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"code":"NOT_SUPPORTED"}`)
		case strings.HasPrefix(r.URL.Path, "/units/"):
			uid := strings.TrimPrefix(r.URL.Path, "/units/")
			result.card.Store(uid)
			_, _ = fmt.Fprintf(w, `{"uid":%q}`, uid)
		default:
			http.NotFound(w, r)
		}
	}))
	return result
}

func (s *cardBenchServer) requestedCard() string {
	value := s.card.Load()
	if value == nil {
		return ""
	}
	return value.(string)
}

func TestWarmRPCCount(t *testing.T) {
	var resetCalls atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tree/children" || r.URL.Query().Get("layout") != "folders" {
			t.Errorf("неожиданный запрос бакенда: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"items":[]}`)
	}))
	defer backend.Close()

	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/control/calls/reset":
			resetCalls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/control/calls":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"/axxonsoft.bl.config.ConfigurationService/ListUnits":2,"/axxonsoft.bl.groups.GroupManager/ListGroups":1}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer control.Close()

	got, err := warmOperationRPC(backend.Client(), control.URL, treeURL(backend.URL, "folders", ""))
	if err != nil {
		t.Fatalf("замер RPC: %v", err)
	}
	if got != 3 {
		t.Fatalf("число RPC = %d, ожидалось 3", got)
	}
	if resetCalls.Load() != 1 {
		t.Fatalf("сброс счётчиков вызван %d раз, ожидался 1", resetCalls.Load())
	}
}
