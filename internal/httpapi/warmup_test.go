package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/standreset"
	"configurator-backend/tests/fakengp"
)

// memFlags — общие флаги стенда в памяти: прогрев и частичный ответ (Т10).
type memFlags struct {
	mu          sync.Mutex
	warmUntil   time.Time
	unavailable json.RawMessage
	actor       string
	err         error
}

func (m *memFlags) Warmup(_ context.Context, until time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.warmUntil = until
	return m.err
}

func (m *memFlags) Partial(_ context.Context, unavailable json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unavailable = unavailable
	return m.err
}

func (m *memFlags) State(context.Context) (standreset.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return standreset.State{WarmUntil: m.warmUntil, Unavailable: m.unavailable}, nil
}

var warmNow = time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

func flagsServer(t *testing.T, flags *memFlags) http.Handler {
	t.Helper()
	h, _ := newTestServerWith(t, Deps{
		Sessions: stubSessions{}, IndexSource: staticIndexSource{idx: handlerTestIndex(t)},
		Tests: TestSupport{Enabled: true, Flags: flags, Now: func() time.Time { return warmNow }},
	})
	return WithStandState(h, flags, true)
}

// ../consolem/api/openapi.json — testWarmup: seconds секунд чтения индекса отвечают 503, ответ {until}.
func TestTestWarmupStoresUntil(t *testing.T) {
	flags := &memFlags{}
	h := flagsServer(t, flags)
	rec := doReq(h, http.MethodPost, "/test/warmup", `{"seconds":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var body struct{ Until time.Time }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.Until.Equal(warmNow.Add(3*time.Second)) {
		t.Fatalf("тело %s: %v", rec.Body, err)
	}
	if !flags.warmUntil.Equal(warmNow.Add(3 * time.Second)) {
		t.Fatalf("warmUntil = %v", flags.warmUntil)
	}
	rec = doReq(h, http.MethodPost, "/test/warmup", `{"seconds":0}`)
	if rec.Code != http.StatusOK || !flags.warmUntil.Equal(warmNow) {
		t.Fatalf("seconds 0: %d %s, warmUntil %v", rec.Code, rec.Body, flags.warmUntil)
	}
	for _, bad := range []string{`{}`, `{"seconds":-1}`, `{"seconds":3601}`, `{"seconds":1.5}`, `{"seconds":"1"}`, `{"seconds":1,"x":1}`, `[]`} {
		wantProblem(t, doReq(h, http.MethodPost, "/test/warmup", bad), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
}

func TestTestPartialStoresList(t *testing.T) {
	flags := &memFlags{}
	h := flagsServer(t, flags)
	list := `[{"what":"server","id":"srv-x","reason":"Нет связи"},{"what":"cluster","id":"c-2"}]`
	rec := doReq(h, http.MethodPost, "/test/partial", `{"unavailable": `+list+`}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if string(flags.unavailable) != list {
		t.Fatalf("unavailable = %s", flags.unavailable)
	}
	if rec := doReq(h, http.MethodPost, "/test/partial", `{"unavailable":[]}`); rec.Code != http.StatusNoContent || len(flags.unavailable) != 0 {
		t.Fatalf("пустой список: %d, unavailable %s", rec.Code, flags.unavailable)
	}
	for _, bad := range []string{
		`{}`, `{"unavailable":null}`, `{"unavailable":[{"what":"server"}]}`, `{"unavailable":[{"id":"x"}]}`,
		`{"unavailable":[{"what":"","id":"x"}]}`, `{"unavailable":[{"what":"s","id":"x","extra":1}]}`,
		`{"unavailable":[{"what":"s","id":"x","reason":1}]}`, `{"unavailable":[],"x":1}`,
	} {
		rec := doReq(h, http.MethodPost, "/test/partial", bad)
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
	assertField(t, doReq(h, http.MethodPost, "/test/partial", `{"unavailable":[{"what":"server"}]}`), "/unavailable/0/id")
}

// Прогрев: чтения индекса — 503 UPSTREAM_UNAVAILABLE, Retry-After = params.retryAfter, params.reason: starting
// (../consolem/tests/api-read.js:75-93); прочее читается.
func TestWarmupAnswers503OnIndexReads(t *testing.T) {
	flags := &memFlags{}
	h := flagsServer(t, flags)
	flags.warmUntil = time.Now().Add(2500 * time.Millisecond)
	for _, path := range []string{"/units?limit=1", "/units/" + renderCameraUID, "/units?q=" + "Камера" + "&limit=1",
		"/tree/children?layout=folders", "/tree/paths?layout=folders&ids=" + renderCameraUID} {
		rec := doReq(h, http.MethodGet, path, "")
		wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
		var p struct {
			Params struct {
				Reason     string `json:"reason"`
				RetryAfter int    `json:"retryAfter"`
			} `json:"params"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.Params.Reason != "starting" || p.Params.RetryAfter != 3 || rec.Header().Get("Retry-After") != "3" {
			t.Fatalf("%s: params %+v, Retry-After %q", path, p.Params, rec.Header().Get("Retry-After"))
		}
	}
	if rec := doReq(h, http.MethodGet, "/kinds", ""); rec.Code == http.StatusServiceUnavailable {
		t.Fatalf("GET /kinds во время прогрева = 503: %s", rec.Body)
	}
	flags.warmUntil = time.Now().Add(-time.Millisecond)
	if rec := doReq(h, http.MethodGet, "/units/"+renderCameraUID, ""); rec.Code != http.StatusOK {
		t.Fatalf("после прогрева = %d %s", rec.Code, rec.Body)
	}
}

// Частичный ответ: unavailable у списка, поиска, ids, детей и цепочек дерева; у GET /units/{uid} нет
// (../consolem/tests/api-read.js:96-118).
func TestPartialAddsUnavailable(t *testing.T) {
	flags := &memFlags{}
	h := flagsServer(t, flags)
	reads := []string{"/units?limit=1", "/units?q=Камера&limit=1", "/units?ids=" + renderCameraUID,
		"/tree/children?layout=folders", "/tree/paths?layout=folders&ids=" + renderCameraUID}
	check := func(want string) {
		t.Helper()
		for _, path := range reads {
			rec := doReq(h, http.MethodGet, path, "")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("%s: %v: %s", path, err, rec.Body)
			}
			if string(body["unavailable"]) != want || body["items"] == nil {
				t.Fatalf("%s: unavailable %s, ожидали %q; тело %s", path, body["unavailable"], want, rec.Body)
			}
		}
	}
	check("")
	list := `[{"what":"server","id":"srv-x","reason":"Нет связи"},{"what":"cluster","id":"c-2"}]`
	flags.unavailable = json.RawMessage(list)
	check(list)
	rec := doReq(h, http.MethodGet, "/units/"+renderCameraUID, "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"unavailable"`) {
		t.Fatalf("GET /units/{uid}: %d %s", rec.Code, rec.Body)
	}
	flags.unavailable = nil
	check("")
}

// Т10 целиком на поддельном NGP: /test/warmup и /test/partial пишут флаги в управление подделки,
// состояние стенда читает их обратно; /test/reset снимает.
func TestWarmupAndPartialThroughFakeNGP(t *testing.T) {
	fake := fakengp.New(fakengp.Options{Password: "p"})
	ctl := httptest.NewServer(fake.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, Tests: TestSupport{Enabled: true, Resetter: stand, Flags: stand}})
	if rec := doReq(h, http.MethodPost, "/test/warmup", `{"seconds":3}`); rec.Code != http.StatusOK {
		t.Fatalf("warmup: %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, http.MethodPost, "/test/partial", `{"unavailable":[{"what":"server","id":"s"}]}`); rec.Code != http.StatusNoContent {
		t.Fatalf("partial: %d %s", rec.Code, rec.Body)
	}
	state, err := stand.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if left := time.Until(state.WarmUntil); left <= 2*time.Second || left > 3*time.Second || string(state.Unavailable) != `[{"what":"server","id":"s"}]` {
		t.Fatalf("состояние: %+v", state)
	}
	if rec := doReq(h, http.MethodPost, "/test/reset", `{"fixture":"one-domain","freezeClock":false}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if state, _ := stand.State(t.Context()); !state.WarmUntil.IsZero() || len(state.Unavailable) != 0 {
		t.Fatalf("после сброса: %+v", state)
	}
}

func (m *memFlags) ActAs(_ context.Context, login string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if login == "nobody" {
		return standreset.ErrUnknownLogin
	}
	m.actor = login
	return m.err
}

// ../consolem/api/openapi.json — testActAs: ответ {login}; нет логина — 404 NOT_FOUND.
func TestTestActAsSwitchesActor(t *testing.T) {
	flags := &memFlags{}
	h := flagsServer(t, flags)
	rec := doReq(h, http.MethodPost, "/test/act-as", `{"login":"admin"}`)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"login":"admin"}` {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if flags.actor != "admin" {
		t.Fatalf("actor = %q", flags.actor)
	}
	wantProblem(t, doReq(h, http.MethodPost, "/test/act-as", `{"login":"nobody"}`), http.StatusNotFound, "NOT_FOUND")
	for _, bad := range []string{`{}`, `{"login":""}`, `{"login":1}`, `{"login":"a","x":1}`} {
		wantProblem(t, doReq(h, http.MethodPost, "/test/act-as", bad), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
}
