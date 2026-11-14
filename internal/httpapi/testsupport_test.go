package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/standreset"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

type fakeResetter struct {
	calls   int
	fixture string
	actAs   string
	err     error
}

func (f *fakeResetter) Reset(_ context.Context, fixture string, _ json.RawMessage, actAs string) error {
	f.calls++
	f.fixture = fixture
	f.actAs = actAs
	return f.err
}

func testOps() [][2]string {
	return [][2]string{
		{"POST", "/test/reset"}, {"POST", "/test/clock"}, {"POST", "/test/events"},
		{"POST", "/test/stream-elsewhere"}, {"PUT", "/test/kinds/camera"},
	}
}

func enabled(t *testing.T, r Resetter) http.Handler {
	t.Helper()
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: r}})
	return h
}

func TestTestSupportOffWithoutKey(t *testing.T) {
	h, _ := newTestServer(t)
	for _, op := range testOps() {
		wantProblem(t, doReq(h, op[0], op[1], `{}`), 404, "TEST_SUPPORT_OFF")
	}
}

func TestResetReloadsFixture(t *testing.T) {
	fake := fakengp.New(fakengp.Options{Password: "p"})
	ctl := httptest.NewServer(fake.ControlHandler())
	defer ctl.Close()
	h := enabled(t, standreset.HTTP{URL: ctl.URL})
	before := time.Now().UTC().Add(-time.Second)
	rec := doReq(h, "POST", "/test/reset", `{"fixture":"one-domain","freezeClock":false,"fixturePatch":{"timezone":"UTC"}}`)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var r struct {
		Fixture string
		Now     time.Time
		Frozen  *bool
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Fixture != "one-domain" || r.Frozen == nil || *r.Frozen || r.Now.Before(before) {
		t.Fatalf("%+v", r)
	}
	if fake.Timezone() != "UTC" {
		t.Fatalf("Timezone = %q", fake.Timezone())
	}
}

func TestResetRejectsFrozenClock(t *testing.T) {
	f := &fakeResetter{}
	for _, body := range []string{`{"fixture":"one-domain"}`, `{"fixture":"one-domain","freezeClock":true}`} {
		rec := doReq(enabled(t, f), "POST", "/test/reset", body)
		wantProblem(t, rec, 422, "VALIDATION_FAILED")
		assertField(t, rec, "freezeClock")
	}
	if f.calls != 0 {
		t.Fatal("Reset вызван")
	}
}

func TestResetUnknownFixtureIs422(t *testing.T) {
	f := &fakeResetter{}
	for _, body := range []string{`{"fixture":"nope","freezeClock":false}`, `{"freezeClock":false}`} {
		rec := doReq(enabled(t, f), "POST", "/test/reset", body)
		wantProblem(t, rec, 422, "VALIDATION_FAILED")
		assertField(t, rec, "fixture")
	}
	wantProblem(t, doReq(enabled(t, f), "POST", "/test/reset", `{bad`), 422, "VALIDATION_FAILED")
}

func TestResetDemoIs404(t *testing.T) {
	f := &fakeResetter{}
	wantProblem(t, doReq(enabled(t, f), "POST", "/test/reset", `{"fixture":"demo","freezeClock":false}`), 404, "NOT_FOUND")
	wantProblem(t, doReq(enabled(t, nil), "POST", "/test/reset", `{"fixture":"one-domain","freezeClock":false}`), 404, "NOT_FOUND")
	if f.calls != 0 {
		t.Fatal("Reset вызван")
	}
}

func TestResetPassesActAs(t *testing.T) {
	f := &fakeResetter{}
	rec := doReq(enabled(t, f), "POST", "/test/reset", `{"fixture":"one-domain","freezeClock":false,"actAs":"admin"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.calls != 1 || f.actAs != "admin" {
		t.Fatalf("Reset вызван %d раз, actAs = %q", f.calls, f.actAs)
	}
}

func TestResetUnknownActor404(t *testing.T) {
	fake := fakengp.New(fakengp.Options{Password: "p"})
	ctl := httptest.NewServer(fake.ControlHandler())
	defer ctl.Close()
	rec := doReq(enabled(t, standreset.HTTP{URL: ctl.URL}), "POST", "/test/reset",
		`{"fixture":"one-domain","freezeClock":false,"actAs":"no-such-login"}`)
	wantProblem(t, rec, http.StatusNotFound, "NOT_FOUND")
}

func TestResetUpstreamFailureIs503(t *testing.T) {
	f := &fakeResetter{err: context.DeadlineExceeded}
	wantProblem(t, doReq(enabled(t, f), "POST", "/test/reset", `{"fixture":"one-domain","freezeClock":false}`), 503, "UPSTREAM_UNAVAILABLE")
}

func TestStreamElsewhereReturns204(t *testing.T) {
	rec := doReq(enabled(t, nil), "POST", "/test/stream-elsewhere", "")
	if rec.Code != 204 || rec.Body.Len() != 0 {
		t.Fatalf("%d %q", rec.Code, rec.Body)
	}
}

func TestOtherTestOpsReturn404NotFound(t *testing.T) {
	h := enabled(t, nil)
	for _, op := range [][2]string{{"POST", "/test/clock"}, {"POST", "/test/events"}, {"PUT", "/test/kinds/camera"}} {
		wantProblem(t, doReq(h, op[0], op[1], `{}`), 404, "NOT_FOUND")
	}
}

func assertField(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	var p struct{ Field string }
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Field != want {
		t.Errorf("field = %q, ожидали %q", p.Field, want)
	}
}

// Мусор после JSON-объекта — тело не TestResetRequest: 422, сброс не вызывается.
func TestResetTrailingGarbageIs422(t *testing.T) {
	f := &fakeResetter{}
	for _, body := range []string{
		`{"fixture":"one-domain","freezeClock":false}x`,
		`{"fixture":"one-domain","freezeClock":false}{}`,
		`{"fixture":"one-domain","freezeClock":false} []`,
	} {
		wantProblem(t, doReq(enabled(t, f), "POST", "/test/reset", body), 422, "VALIDATION_FAILED")
	}
	if f.calls != 0 {
		t.Fatalf("Reset вызван %d раз", f.calls)
	}
	// Пробелы и перевод строки после объекта — не мусор.
	if rec := doReq(enabled(t, f), "POST", "/test/reset", "{\"fixture\":\"one-domain\",\"freezeClock\":false}\n "); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
