package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// TestClientOrigin: адрес клиента для x-ngp-request-origin-address — адрес сокета; заголовки
// X-Forwarded-For и X-Real-IP учитываются, только если сокет — доверенный прокси (план 4, :82).
func TestClientOrigin(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("127.0.0.1/32")}
	cases := []struct {
		name, remote, xff, realIP string
		trusted                   []netip.Prefix
		want                      string
	}{
		{name: "сокет без прокси", remote: "203.0.113.7:51234", want: "203.0.113.7"},
		{name: "чужой XFF без доверия", remote: "203.0.113.7:1", xff: "198.51.100.9", want: "203.0.113.7"},
		{name: "чужой XFF от недоверенного", remote: "203.0.113.7:1", xff: "198.51.100.9", trusted: trusted, want: "203.0.113.7"},
		{name: "доверенный прокси", remote: "127.0.0.1:1", xff: "198.51.100.9", trusted: trusted, want: "198.51.100.9"},
		{name: "цепочка прокси", remote: "10.0.0.2:1", xff: "192.0.2.66, 198.51.100.9, 10.0.0.1", trusted: trusted, want: "198.51.100.9"},
		{name: "X-Real-IP", remote: "127.0.0.1:1", realIP: "198.51.100.9", trusted: trusted, want: "198.51.100.9"},
		{name: "мусор в XFF", remote: "127.0.0.1:1", xff: "unknown", trusted: trusted, want: "127.0.0.1"},
		{name: "IPv6 сокет", remote: "[2001:db8::5]:443", want: "2001:db8::5"},
		{name: "XFF с портом", remote: "127.0.0.1:1", xff: "198.51.100.9:5555", trusted: trusted, want: "198.51.100.9"},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.realIP != "" {
			r.Header.Set("X-Real-IP", c.realIP)
		}
		if got := clientOrigin(r, c.trusted); got != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, got, c.want)
		}
	}
}

// TestOriginReachesChangeConfig: правка объекта идёт фоновым шагом операции, а ChangeConfig всё
// равно несёт ровно один адрес клиента запроса (карточка G1, план 4, :203).
func TestOriginReachesChangeConfig(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	req := httptest.NewRequest(http.MethodPatch, "/units/"+patchCamera, strings.NewReader(`{"name":"С адресом"}`))
	req.Header.Set("Content-Type", "application/merge-patch+json")
	req.Header.Set("If-Match", `"`+version+`"`)
	req.Header.Set("X-Forwarded-For", "198.51.100.9")
	req.RemoteAddr = "203.0.113.7:51234"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	origins := fakeCallOrigins(t, e.server, configpb.ConfigurationService_ChangeConfig_FullMethodName)
	if len(origins) == 0 {
		t.Fatal("ChangeConfig без адреса клиента")
	}
	for _, o := range origins {
		if o != "203.0.113.7" {
			t.Fatalf("адреса у ChangeConfig: %q, ждали только 203.0.113.7", origins)
		}
	}
	if got := ngp.Origin(e.ctx); got != "" {
		t.Fatalf("адрес попал в контекст теста: %q", got)
	}
}

func fakeCallOrigins(t *testing.T, server *fakengp.Server, method string) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/calls?details=1", nil))
	var body struct {
		Origins []struct{ Method, Address string } `json:"origins"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("calls: %v %s", err, rec.Body)
	}
	var out []string
	for _, o := range body.Origins {
		if o.Method == method {
			out = append(out, o.Address)
		}
	}
	return out
}

// TestOriginReachesOperationStep: создание объекта идёт шагом операции в фоне
// (Runner.Run с context.Background), адрес клиента доходит до ChangeConfig через запись операции.
func TestOriginReachesOperationStep(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	before := len(fakeCallOrigins(t, e.server, configpb.ConfigurationService_ChangeConfig_FullMethodName))
	req := httptest.NewRequest(http.MethodPost, "/units", strings.NewReader(`{"items":[{"kind":"archive.local","parentId":"`+writeServer+`","name":"С адресом","properties":{"storage":"block","encrypted":false,"retentionDays":14,"provider":null}}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "203.0.113.8:4000"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if code, field := failedRow(t, rec); code != "" {
		t.Fatalf("создание: %s %s", code, field)
	}
	origins := fakeCallOrigins(t, e.server, configpb.ConfigurationService_ChangeConfig_FullMethodName)[before:]
	if len(origins) == 0 {
		t.Fatal("ChangeConfig шага операции без адреса клиента")
	}
	for _, o := range origins {
		if o != "203.0.113.8" {
			t.Fatalf("адреса у ChangeConfig: %q", origins)
		}
	}
}
