package httpapi

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"configurator-backend/api"
	"configurator-backend/internal/caps"
)

func corsServer(t *testing.T, allowNull bool) http.Handler {
	t.Helper()
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	return New(Deps{Caps: tbl, AllowNullOrigin: allowNull})
}

func corsReq(h http.Handler, method, target string, hdr map[string]string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	h.ServeHTTP(rec, req)
	return rec
}

func TestCORSEchoesNullOrigin(t *testing.T) {
	rec := corsReq(corsServer(t, true), http.MethodGet, "/health", map[string]string{"Origin": "null"})
	want := map[string]string{
		"Access-Control-Allow-Origin":      "null",
		"Access-Control-Allow-Credentials": "true",
		"Access-Control-Expose-Headers":    "ETag, Location, Retry-After, Content-Disposition, Vary, X-Unavailable",
		"Vary":                             "Origin",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, ожидали %q", k, got, v)
		}
	}
}

func TestCORSNullOriginOffWithoutTestSupport(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodGet, "/health", map[string]string{"Origin": "null"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали пусто", got)
	}
}

func TestCORSFileOriginTreatedAsNull(t *testing.T) {
	h := corsServer(t, true)
	rec := corsReq(h, http.MethodGet, "/health", map[string]string{"Origin": "file://"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "file://" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали file://", got)
	}

	rec = corsReq(h, http.MethodOptions, "/test/reset", map[string]string{
		"Origin":                        "file://",
		"Access-Control-Request-Method": "POST",
	})
	if rec.Code != http.StatusNoContent {
		t.Errorf("статус предварительного OPTIONS = %d, ожидали 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "file://" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали file://", got)
	}
}

func TestCORSFileOriginRejectedWithoutTestSupport(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodGet, "/health", map[string]string{"Origin": "file://"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали пусто", got)
	}
}

func TestCORSEchoesSiteOrigin(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodGet, "/health", map[string]string{"Origin": "http://example.test"})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://example.test" {
		t.Errorf("Access-Control-Allow-Origin = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Access-Control-Allow-Credentials = %q", got)
	}
}

func TestCORSNoHeadersWithoutOrigin(t *testing.T) {
	rec := corsReq(corsServer(t, true), http.MethodGet, "/health", nil)
	for k := range rec.Header() {
		if len(k) > 14 && k[:14] == "Access-Control" {
			t.Errorf("неожиданный заголовок %s", k)
		}
	}
}

func TestPreflightAllowsIfMatchAndLastEventID(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodOptions, "/units", map[string]string{
		"Origin":                        "http://example.test",
		"Access-Control-Request-Method": "PATCH",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("статус = %d, ожидали 204", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, PUT, PATCH, DELETE" {
		t.Errorf("Allow-Methods = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); got != "Content-Type, If-Match, Last-Event-ID" {
		t.Errorf("Allow-Headers = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://example.test" {
		t.Errorf("Allow-Origin = %q", got)
	}
}

func TestOptionsWithoutPreflightIsNoRoute(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodOptions, "/units", nil)
	wantProblem(t, rec, http.StatusNotFound, "NO_ROUTE")
}

func TestNoRouteCarriesCORS(t *testing.T) {
	rec := corsReq(corsServer(t, true), http.MethodGet, "/no-such-thing", map[string]string{"Origin": "null"})
	wantProblem(t, rec, http.StatusNotFound, "NO_ROUTE")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "null" {
		t.Errorf("Allow-Origin = %q, ожидали null", got)
	}
}

func TestPreflightOnAnyPath(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodOptions, "/no-such-thing", map[string]string{
		"Origin":                        "http://example.test",
		"Access-Control-Request-Method": "GET",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("статус = %d, ожидали 204", rec.Code)
	}
}

func corsLocalServer(t *testing.T, allowNull bool) http.Handler {
	t.Helper()
	tbl, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	return New(Deps{Caps: tbl, AllowNullOrigin: allowNull, LocalOriginsOnly: true})
}

func TestCORSLocalOnlyRejectsForeignOrigin(t *testing.T) {
	rec := corsReq(corsLocalServer(t, false), http.MethodGet, "/health", map[string]string{
		"Origin": "https://evil.example",
	})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали пусто", got)
	}
	if got := rec.Header().Get("Vary"); got != "Origin" {
		t.Errorf("Vary = %q, ожидали Origin", got)
	}
}

func TestCORSLocalOnlyAllowsLoopback(t *testing.T) {
	for _, origin := range []string{
		"http://127.0.0.1:8000",
		"http://localhost:3000",
		"http://[::1]:9",
		"https://localhost",
		// Весь 127.0.0.0/8 — loopback, как в netutil.IsLoopbackHost.
		"http://127.0.0.2:8000",
	} {
		t.Run(origin, func(t *testing.T) {
			rec := corsReq(corsLocalServer(t, false), http.MethodGet, "/health", map[string]string{
				"Origin": origin,
			})
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Errorf("Access-Control-Allow-Origin = %q, ожидали %q", got, origin)
			}
		})
	}
}

func TestCORSLocalOnlyNullNeedsTestSupport(t *testing.T) {
	for _, test := range []struct {
		name      string
		allowNull bool
		want      string
	}{
		{name: "без служебных операций", allowNull: false, want: ""},
		{name: "со служебными операциями", allowNull: true, want: "null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			rec := corsReq(corsLocalServer(t, test.allowNull), http.MethodGet, "/health", map[string]string{
				"Origin": "null",
			})
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != test.want {
				t.Errorf("Access-Control-Allow-Origin = %q, ожидали %q", got, test.want)
			}
		})
	}
}

func TestCORSFileOriginLocalOnly(t *testing.T) {
	rec := corsReq(corsLocalServer(t, true), http.MethodGet, "/health", map[string]string{
		"Origin": "file://",
	})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "file://" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали file://", got)
	}
}

func TestCORSLocalOnlyPreflightForeignNot204(t *testing.T) {
	rec := corsReq(corsLocalServer(t, false), http.MethodOptions, "/units", map[string]string{
		"Origin":                        "https://evil.example",
		"Access-Control-Request-Method": "PATCH",
	})
	if rec.Code == http.StatusNoContent {
		t.Fatal("предварительный OPTIONS чужого источника получил 204")
	}
	if rec.Code != http.StatusNotFound {
		t.Errorf("статус = %d, ожидали 404", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали пусто", got)
	}
}

func TestCORSLocalOnlyMalformedOrigin(t *testing.T) {
	for _, origin := range []string{
		"://bad",
		"http://",
		"http://localhost.evil.com",
		"http://127.0.0.1.evil.com",
		"http://evil.com#@127.0.0.1",
		"http://127.0.0.1@evil.com",
		"file://localhost",
		"file://",
		"ftp://localhost",
		"http://localhost:abc",
		"http://localhost/",
		"http://localhost?x",
		"http://127.1",
		"http://0.0.0.0:80",
	} {
		t.Run(origin, func(t *testing.T) {
			rec := corsReq(corsLocalServer(t, false), http.MethodGet, "/health", map[string]string{
				"Origin": origin,
			})
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, ожидали пусто", got)
			}
		})
	}
}

func TestCORSDefaultStillReflectsAny(t *testing.T) {
	const origin = "https://evil.example"
	rec := corsReq(corsServer(t, false), http.MethodGet, "/health", map[string]string{
		"Origin": origin,
	})
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
		t.Errorf("Access-Control-Allow-Origin = %q, ожидали %q", got, origin)
	}
	if got := rec.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Errorf("Access-Control-Allow-Credentials = %q, ожидали true", got)
	}
}

func TestCORSExposesUnavailable(t *testing.T) {
	rec := corsReq(corsServer(t, false), http.MethodGet, "/health", map[string]string{"Origin": "http://example.test"})
	headers := strings.Split(rec.Header().Get("Access-Control-Expose-Headers"), ",")
	if !slices.ContainsFunc(headers, func(name string) bool { return strings.TrimSpace(name) == "X-Unavailable" }) {
		t.Errorf("CORS не открывает X-Unavailable: %v", headers)
	}
}
