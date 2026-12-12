package ngp_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

const originHeader = "x-ngp-request-origin-address"

func outgoingOrigins(ctx context.Context) []string {
	md, _ := metadata.FromOutgoingContext(ctx)
	return md.Get(originHeader)
}

// TestWithOriginSingleValue: повторный WithOrigin заменяет адрес, а не добавляет второй — NGP
// взял бы первое значение (ответы-4, :141-155), а аудит должен видеть адрес текущего запроса.
func TestWithOriginSingleValue(t *testing.T) {
	ctx := ngp.WithToken(context.Background(), "tok")
	ctx = ngp.WithOrigin(ctx, "198.51.100.1")
	ctx = ngp.WithOrigin(ctx, "203.0.113.7")
	if got := outgoingOrigins(ctx); len(got) != 1 || got[0] != "203.0.113.7" {
		t.Fatalf("адрес в метаданных: %q, ожидали один 203.0.113.7", got)
	}
	if md, _ := metadata.FromOutgoingContext(ctx); len(md.Get("auth_token")) != 1 {
		t.Fatalf("токен потерян или задвоен: %v", md)
	}
	if got := ngp.Origin(ctx); got != "203.0.113.7" {
		t.Fatalf("Origin(ctx) = %q", got)
	}
}

// TestWithOriginNormalizes: в NGP уходит голый IP без порта (ADR-034, п. 8; ответы-4, :345);
// IPv4 в виде IPv6 разворачивается; мусор и пустая строка контекст не меняют.
func TestWithOriginNormalizes(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":            "203.0.113.7",
		"203.0.113.7:51234":      "203.0.113.7",
		"::ffff:203.0.113.7":     "203.0.113.7",
		"[::ffff:203.0.113.7]:1": "203.0.113.7",
		"2001:db8::1":            "2001:db8::1",
		"[2001:db8::1]:8080":     "2001:db8::1",
		"fe80::1%eth0":           "fe80::1",
		"":                       "",
		"не адрес":               "",
		"example.org:80":         "",
	}
	for in, want := range cases {
		ctx := ngp.WithOrigin(context.Background(), in)
		got := outgoingOrigins(ctx)
		if want == "" {
			if len(got) != 0 || ngp.Origin(ctx) != "" {
				t.Errorf("%q: ждали без адреса, получили %q", in, got)
			}
			continue
		}
		if len(got) != 1 || got[0] != want || ngp.Origin(ctx) != want {
			t.Errorf("%q: получили %q, Origin=%q, ждали %q", in, got, ngp.Origin(ctx), want)
		}
	}
}

// TestOriginReachesFakeAudit: поддельный NGP видит ровно один адрес у InjectNgpJournalExportEvent
// (карточка G1, план 4, :203).
func TestOriginReachesFakeAudit(t *testing.T) {
	_, server, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	dial, stop := fakengp.ServeBufconn(server)
	t.Cleanup(stop)
	cc, err := grpc.NewClient("passthrough:///bufnet-origin",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, a string) (net.Conn, error) { return dial(ctx, a) }))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cc.Close() })
	ctx = ngp.WithOrigin(ngp.WithOrigin(ctx, "198.51.100.1"), "203.0.113.7")
	_, err = auditpb.NewAuditEventInjectorClient(cc).InjectNgpJournalExportEvent(ctx,
		&auditpb.InjectNgpJournalExportEventRequest{Start: "20261212T000000", End: "20261212T010000"})
	if err != nil {
		t.Fatal(err)
	}
	origins := fakeOrigins(t, server, auditpb.AuditEventInjector_InjectNgpJournalExportEvent_FullMethodName)
	if len(origins) != 1 || origins[0] != "203.0.113.7" {
		t.Fatalf("адреса у InjectNgpJournalExportEvent: %q", origins)
	}
}

func fakeOrigins(t *testing.T, server *fakengp.Server, method string) []string {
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
