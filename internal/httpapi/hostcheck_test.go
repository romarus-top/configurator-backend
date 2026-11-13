package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func hostReq(h http.Handler, method, target, host, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = host
	h.ServeHTTP(rec, req)
	return rec
}

// hostServer — бакенд без соединения с NGP: /me, дошедший до обработчика,
// отвечает 503 UPSTREAM_UNAVAILABLE, а отклонённый проверкой Host — 403.
func hostServer(t *testing.T, loopbackOnly bool) (http.Handler, *fakeResetter) {
	t.Helper()
	r := &fakeResetter{}
	h, _ := newTestServerWith(t, Deps{
		Sessions:         stubSessions{},
		Tests:            TestSupport{Enabled: true, Resetter: r},
		LoopbackHostOnly: loopbackOnly,
	})
	return h, r
}

const resetBody = `{"fixture":"one-domain","freezeClock":false}`

// DNS rebinding: чужой Host при З-1 или ключе стенда — 403 без выполнения обработчика.
func TestForeignHostDenied(t *testing.T) {
	h, r := hostServer(t, true)
	for _, c := range []struct{ method, path, body string }{
		{"GET", "/me", ""}, {"POST", "/test/reset", resetBody}, {"GET", "/health", ""},
	} {
		for _, host := range []string{"evil.example", "evil.example:18081", "127.0.0.1.evil.example", "10.0.0.1:18081", ""} {
			rec := hostReq(h, c.method, c.path, host, c.body)
			wantProblem(t, rec, http.StatusForbidden, "PERMISSION_DENIED")
		}
	}
	if r.calls != 0 {
		t.Fatalf("обработчик сброса выполнен %d раз", r.calls)
	}
}

func TestLoopbackHostAllowed(t *testing.T) {
	h, r := hostServer(t, true)
	for _, host := range []string{"127.0.0.1:18081", "localhost:18081", "[::1]:18081", "localhost", "127.0.0.1"} {
		wantProblem(t, hostReq(h, "GET", "/me", host, ""), http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
		if rec := hostReq(h, "POST", "/test/reset", host, resetBody); rec.Code != http.StatusOK {
			t.Errorf("Host %q: /test/reset = %d %s", host, rec.Code, rec.Body)
		}
		if rec := hostReq(h, "GET", "/health", host, ""); rec.Code != http.StatusOK {
			t.Errorf("Host %q: /health = %d", host, rec.Code)
		}
	}
	if r.calls != 5 {
		t.Fatalf("сброс выполнен %d раз, ожидали 5", r.calls)
	}
}

func TestForeignHostAllowedWithoutFlags(t *testing.T) {
	h, _ := hostServer(t, false)
	wantProblem(t, hostReq(h, "GET", "/me", "evil.example", ""), http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
	if rec := hostReq(h, "POST", "/test/reset", "evil.example", resetBody); rec.Code != http.StatusOK {
		t.Fatalf("/test/reset = %d %s", rec.Code, rec.Body)
	}
	if rec := hostReq(h, "GET", "/health", "evil.example", ""); rec.Code != http.StatusOK {
		t.Fatalf("/health = %d", rec.Code)
	}
}
