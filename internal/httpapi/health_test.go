package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthReturns200(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)

	New(Deps{}).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, ожидали 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, ожидали application/json", ct)
	}
	if body := rec.Body.String(); body != `{"status":"ok"}` {
		t.Errorf("тело = %q, ожидали {\"status\":\"ok\"}", body)
	}
}

func TestHealthRejectsOtherMethods(t *testing.T) {
	for _, m := range []string{http.MethodHead, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
		rec := httptest.NewRecorder()
		New(Deps{}).ServeHTTP(rec, httptest.NewRequest(m, "/health", nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s /health: статус %d, ожидали 404", m, rec.Code)
		}
		if m != http.MethodHead && !strings.Contains(rec.Body.String(), `"NO_ROUTE"`) {
			t.Errorf("%s /health: тело %q", m, rec.Body)
		}
	}
}
