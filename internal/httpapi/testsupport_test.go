package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/standreset"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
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

// TestResetPatchRoleWithoutObjectAccessIs422: роль ответа GET /access (objectAccessCount вместо
// objectAccess) в fixturePatch.access.roles — ошибка тела запроса, 422 раньше выбора набора: тест
// шлёт её с набором demo (../consolem/tests/api-read.js:255-260).
func TestResetPatchRoleWithoutObjectAccessIs422(t *testing.T) {
	f := &fakeResetter{}
	for _, fixture := range []string{"demo", "one-domain"} {
		body := `{"fixture":"` + fixture + `","freezeClock":false,"fixturePatch":{"access":{"roles":[{"id":"r1","objectAccessCount":0}]}}}`
		rec := doReq(enabled(t, f), "POST", "/test/reset", body)
		wantProblem(t, rec, 422, "VALIDATION_FAILED")
		assertField(t, rec, "fixturePatch/access/roles/0/objectAccess")
	}
	if f.calls != 0 {
		t.Fatal("Reset вызван")
	}
	ok := `{"fixture":"one-domain","freezeClock":false,"fixturePatch":{"access":{"roles":[{"id":"r1","objectAccess":{}}]}}}`
	if rec := doReq(enabled(t, f), "POST", "/test/reset", ok); rec.Code != http.StatusOK || f.calls != 1 {
		t.Fatalf("роль с objectAccess: %d %s, вызовов %d", rec.Code, rec.Body, f.calls)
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

// okSignaler — управление событиями, которое знает все устройства, кроме lostDevice.
type okSignaler struct{}

const lostDevice = "00000000-0000-4000-8000-00000000dead"

func (okSignaler) Signal(_ context.Context, deviceID string, _ bool) error {
	if deviceID == lostDevice {
		return standreset.ErrUnknownDevice
	}
	return nil
}

// Три ответа служебных операций (план пина c698371e, раздел 3, п. 7): стенд выключен —
// TEST_SUPPORT_OFF, стенд включён, а операции нет — NO_ROUTE, операция есть, нет объекта — NOT_FOUND.
func TestTestOpsAbsentVersusOff(t *testing.T) {
	signal := func(typ, id string) string {
		return `{"type":"` + typ + `","deviceId":"` + id + `","online":true}`
	}
	device := "00000000-0000-4000-8000-000000000001"
	ops := []struct{ name, method, path, body string }{
		{"testClock", "POST", "/test/clock", `{}`},
		{"testPutKind", "PUT", "/test/kinds/camera", `{}`},
		{"testEvent", "POST", "/test/events", signal("device.signal", device)},
		{"testWarmup", "POST", "/test/warmup", `{"seconds":0}`},
		{"testPartial", "POST", "/test/partial", `{"unavailable":[]}`},
		{"testActAs", "POST", "/test/act-as", `{"login":"root"}`},
	}
	for _, stand := range []struct {
		name  string
		tests TestSupport
		code  string
		works map[string]bool
	}{
		{"выключен", TestSupport{Events: okSignaler{}, Flags: &memFlags{}}, "TEST_SUPPORT_OFF", nil},
		{"нет Flags и Signaler", TestSupport{Enabled: true}, "NO_ROUTE", nil},
		{"нет Flags", TestSupport{Enabled: true, Events: okSignaler{}}, "NO_ROUTE", map[string]bool{"testEvent": true}},
		{"нет Signaler", TestSupport{Enabled: true, Flags: &memFlags{}}, "NO_ROUTE",
			map[string]bool{"testWarmup": true, "testPartial": true, "testActAs": true}},
	} {
		h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: stand.tests})
		for _, op := range ops {
			t.Run(stand.name+"/"+op.name, func(t *testing.T) {
				rec := doReq(h, op.method, op.path, op.body)
				if !stand.works[op.name] {
					wantProblem(t, rec, 404, stand.code)
				} else if rec.Code == 404 {
					t.Fatalf("операция есть, а ответ %d %s", rec.Code, rec.Body)
				}
			})
		}
	}

	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Events: okSignaler{}}})
	wantProblem(t, doReq(h, "POST", "/test/events", signal("device.signal", lostDevice)), 404, "NOT_FOUND")
	wantProblem(t, doReq(h, "POST", "/test/events", signal("device.fault", device)), 422, "VALIDATION_FAILED")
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

// T1 (план 0.3, раздел 3.7): device.signal уходит в управление поддельного NGP.
func TestEventSignalGoesToFakeNGP(t *testing.T) {
	fake := fakengp.New(fakengp.Options{Password: "p"})
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fake.Load(st); err != nil {
		t.Fatal(err)
	}
	ctl := httptest.NewServer(fake.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: stand, Events: stand}})
	camera := st.Cameras[0].VideoAP

	rec := doReq(h, "POST", "/test/events", `{"type":"device.signal","deviceId":"`+camera+`","online":false,"fault":"auth"}`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"applied":true}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	fake.ResetCalls()

	wantProblem(t, doReq(h, "POST", "/test/events", `{"type":"device.signal","deviceId":"30009999-0000-4000-8000-000000000000","online":true}`), 404, "NOT_FOUND")
	rec = doReq(h, "POST", "/test/events", `{"type":"device.signal","deviceId":"`+camera+`"}`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "online")
	// fault NGP новому подписчику не повторяет (В-26 «б»): device.fault стенд не умеет.
	rec = doReq(h, "POST", "/test/events", `{"type":"device.fault","deviceId":"`+camera+`","fault":"drv"}`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "type")
	rec = doReq(h, "POST", "/test/events", `{"type":"device.signal","deviceId":"не-uuid","online":true}`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "deviceId")
	rec = doReq(h, "POST", "/test/events", `[]`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
}

// К2: device.lost уходит в управление поддельного NGP, тот удаляет объект; второй раз — 404.
func TestEventLostGoesToFakeNGP(t *testing.T) {
	fake := fakengp.New(fakengp.Options{Password: "p"})
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := fake.Load(st); err != nil {
		t.Fatal(err)
	}
	ctl := httptest.NewServer(fake.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: stand, Events: stand}})
	detector := st.Detectors[0].UID

	rec := doReq(h, "POST", "/test/events", `{"type":"device.lost","deviceId":"`+detector+`"}`)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"applied":true}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	wantProblem(t, doReq(h, "POST", "/test/events", `{"type":"device.lost","deviceId":"`+detector+`"}`), 404, "NOT_FOUND")
	rec = doReq(h, "POST", "/test/events", `{"type":"device.lost","deviceId":"не-uuid"}`)
	wantProblem(t, rec, 422, "VALIDATION_FAILED")
	assertField(t, rec, "deviceId")
}

type fakeStand struct {
	mu  sync.Mutex
	gen uint64
	err error
}

func (f *fakeStand) State(context.Context) (standreset.State, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return standreset.State{Generation: f.gen}, f.err
}

func (f *fakeStand) set(gen uint64) {
	f.mu.Lock()
	f.gen = gen
	f.mu.Unlock()
}

// test.reset по смене поколения (план 0.3, раздел 3.7): первое чтение — опора, не смена.
func TestStandWatchReportsGenerationChange(t *testing.T) {
	stand := &fakeStand{gen: 3}
	var got []uint64
	w := &StandWatch{Stand: stand, OnChange: func(gen uint64) { got = append(got, gen) }}
	w.Check(context.Background())
	w.Check(context.Background())
	stand.set(4)
	w.Check(context.Background())
	w.Check(context.Background())
	stand.err = errors.New("стенд недоступен")
	stand.set(5)
	w.Check(context.Background())
	stand.err = nil
	w.Check(context.Background())
	if fmt.Sprint(got) != "[4 5]" {
		t.Errorf("смены поколения: %v", got)
	}
}

// Экземпляр, принявший /test/reset, сверяет поколение сразу, до ответа.
func TestResetCallsAfterReset(t *testing.T) {
	called := 0
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{
		Enabled: true, Resetter: &fakeResetter{}, AfterReset: func(context.Context) { called++ },
	}})
	if rec := doReq(h, "POST", "/test/reset", `{"fixture":"one-domain","freezeClock":false}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if called != 1 {
		t.Errorf("AfterReset вызван %d раз", called)
	}
}

type fakeRulesReset struct {
	calls int
	err   error
}

func (f *fakeRulesReset) Reset(context.Context) error { f.calls++; return f.err }

// Сброс правил идёт после сброса набора; его отказ — 503, а не молчаливый набор без правил.
func TestResetSeedsRules(t *testing.T) {
	body := `{"fixture":"one-domain","freezeClock":false}`
	rules := &fakeRulesReset{}
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: &fakeResetter{}, Rules: rules}})
	if rec := doReq(h, "POST", "/test/reset", body); rec.Code != 200 || rules.calls != 1 {
		t.Fatalf("%d %s, вызовов сброса правил %d", rec.Code, rec.Body, rules.calls)
	}
	failing := &fakeRulesReset{err: errors.New("NGP")}
	h, _ = newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: &fakeResetter{}, Rules: failing}})
	wantProblem(t, doReq(h, "POST", "/test/reset", body), 503, "UPSTREAM_UNAVAILABLE")
	stand := &fakeResetter{err: standreset.ErrBadPatch}
	h, _ = newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: stand, Rules: rules}})
	doReq(h, "POST", "/test/reset", body)
	if rules.calls != 1 {
		t.Fatal("правила засеяны после отказа сброса набора")
	}
}
