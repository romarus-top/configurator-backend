package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/api"
	"github.com/romarus-top/configurator-backend/internal/caps"
	"github.com/romarus-top/configurator-backend/internal/sse"
)

// newTestServer — обработчик с тестовой реализацией Sessions (вход «выполнен»).
func newTestServer(t *testing.T) (http.Handler, *caps.Table) {
	t.Helper()
	return newTestServerWith(t, Deps{Sessions: stubSessions{}})
}

// newTestServerWith подставляет таблицу операций в переданные зависимости.
func newTestServerWith(t *testing.T, d Deps) (http.Handler, *caps.Table) {
	t.Helper()
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	d.Caps = tbl
	return New(d), tbl
}

func doReq(h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	h.ServeHTTP(rec, req)
	return rec
}

func wantProblem(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("статус = %d, ожидали %d; тело %s", rec.Code, status, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var p struct{ Code, Message string }
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("тело не JSON: %v: %s", err, rec.Body)
	}
	if p.Code != code || p.Message == "" {
		t.Errorf("code = %q message = %q, ожидали %q", p.Code, p.Message, code)
	}
}

var paramRe = regexp.MustCompile(`\{[^}]+\}`)

func TestEveryUndeclaredOperationReturnsNoRoute(t *testing.T) {
	h, tbl := newTestServer(t)
	declared := map[string]bool{}
	for _, id := range caps.Declared {
		declared[id] = true
	}
	n := 0
	for _, op := range tbl.All() {
		if op.TestSupport || declared[op.ID] {
			continue
		}
		n++
		path := paramRe.ReplaceAllString(op.Template, "x")
		rec := doReq(h, op.Method, path, "{")
		if rec.Code != 404 {
			t.Errorf("%s %s (%s): статус %d", op.Method, path, op.ID, rec.Code)
			continue
		}
		var p struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if p.Code != "NO_ROUTE" {
			t.Errorf("%s %s (%s): code %q", op.Method, path, op.ID, p.Code)
		}
	}
	if n != 110 {
		t.Errorf("продуктовых операций вне Declared: %d, ожидали 110 (142 операции контракта минус служебные и 27 объявленных)", n)
	}
}

func TestTreeRoutedNotNoRoute(t *testing.T) {
	h, _ := newTestServer(t)
	for _, target := range []string{
		"/tree/children?layout=folders",
		"/tree/paths?layout=folders&ids=x",
		"/units",
		"/units/x",
	} {
		rec := doReq(h, http.MethodGet, target, "")
		wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
	}
}

func TestStreamIsServedBySSEHandler(t *testing.T) {
	h, _ := newTestServer(t)
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("статус %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestStreamWithoutSessionsReturns401(t *testing.T) {
	h, _ := newTestServerWith(t, Deps{})
	wantProblem(t, doReq(h, "GET", "/stream", ""), 401, "UNAUTHORIZED")
}

func TestPutStreamWatchUsesHub(t *testing.T) {
	hub := sse.NewHub(sse.HubOptions{UserOf: func(*http.Request) (string, error) { return "alice", nil }})
	h := handlers(nil, stubSessions{}, TestSupport{}, hub, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/stream/missing/watch", strings.NewReader(`{"ids":[]}`))
	req.SetPathValue("clientId", "missing")
	h["putStreamWatch"].ServeHTTP(rec, req)
	wantProblem(t, rec, http.StatusNotFound, "NOT_FOUND")
}

func TestUnknownPathReturnsNoRoute(t *testing.T) {
	h, _ := newTestServer(t)
	wantProblem(t, doReq(h, "GET", "/no-such-thing", ""), 404, "NO_ROUTE")
}

func TestOddPathsReturnNoRoute(t *testing.T) {
	h, _ := newTestServer(t)
	for _, c := range [][2]string{
		{"GET", "/reference/"}, {"GET", "//reference"}, {"GET", "/units/a%2Fb"},
		{"HEAD", "/health"}, {"POST", "/health"}, {"DELETE", "/health"},
	} {
		rec := doReq(h, c[0], c[1], "{")
		if rec.Code != 404 {
			t.Errorf("%s %s: статус %d", c[0], c[1], rec.Code)
		}
		if c[0] != "HEAD" {
			wantProblem(t, rec, 404, "NO_ROUTE")
		}
	}
}

func TestTestSupportOffBeforeTask12(t *testing.T) {
	h, _ := newTestServer(t)
	wantProblem(t, doReq(h, "POST", "/test/reset", "{"), 404, "TEST_SUPPORT_OFF")
}

type spyBody struct{ read bool }

func (s *spyBody) Read([]byte) (int, error) {
	s.read = true
	return 0, io.EOF
}

func TestBodyNotReadBeforeRouteDecision(t *testing.T) {
	h, _ := newTestServer(t)
	for _, c := range [][2]string{
		{"POST", "/domains/x/discovery"}, // необъявленная операция
		{"POST", "/no-such-thing"},       // неизвестный путь
		{"POST", "/test/reset"},          // служебная без поддержки
		{"POST", "/health"},              // не-GET на /health
	} {
		spy := &spyBody{}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(c[0], c[1], spy))
		if spy.read {
			t.Errorf("%s %s: тело было прочитано", c[0], c[1])
		}
		if rec.Code != 404 {
			t.Errorf("%s %s: статус %d", c[0], c[1], rec.Code)
		}
	}
}

func TestMissingHandlerForDeclaredOperationFails(t *testing.T) {
	full := map[string]http.Handler{}
	for _, id := range caps.Declared {
		full[id] = http.NotFoundHandler()
	}
	if err := checkDeclared(full); err != nil {
		t.Fatalf("полный набор: %v", err)
	}
	delete(full, "stream")
	if err := checkDeclared(full); err == nil || !strings.Contains(err.Error(), "stream") {
		t.Fatalf("без stream ошибка = %v", err)
	}
}

func TestMeWithoutNGPConnReturns503(t *testing.T) {
	h, _ := newTestServer(t)
	wantProblem(t, doReq(h, "GET", "/me", ""), 503, "UPSTREAM_UNAVAILABLE")
}
