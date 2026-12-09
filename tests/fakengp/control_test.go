package fakengp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/tests/fakengp"
)

func postControl(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/reset", bytes.NewBufferString(body)))
	return rec
}

type standState struct {
	Generation int       `json:"generation"`
	Actor      string    `json:"actor"`
	Stand      standInfo `json:"stand"`
}

type standInfo struct {
	Unread     int  `json:"unread"`
	SummaryOff bool `json:"summaryOff"`
}

func getControlState(t *testing.T, h http.Handler) standState {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("state: статус %d: %s", rec.Code, rec.Body)
	}
	var state standState
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatalf("state: %v", err)
	}
	return state
}

func TestControlResetKeepsTokens(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	rec := postControl(t, s.ControlHandler(), `{"fixture":"one-domain"}`)
	if rec.Code != 200 || rec.Body.String() != "{}" {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if _, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("токен после сброса не прошёл: %v", err)
	}
}

func TestControlResetAppliesPatch(t *testing.T) {
	_, s := newEnvServer(t)
	rec := postControl(t, s.ControlHandler(), `{"fixture":"one-domain","fixturePatch":{"timezone":"UTC"}}`)
	if rec.Code != 200 || s.Timezone() != "UTC" {
		t.Fatalf("reset: %d %s tz=%q", rec.Code, rec.Body, s.Timezone())
	}
}

func TestControlResetUnknownFixtureIs404(t *testing.T) {
	_, s := newEnvServer(t)
	if rec := postControl(t, s.ControlHandler(), `{"fixture":"demo"}`); rec.Code != 404 {
		t.Fatalf("статус %d", rec.Code)
	}
}

func TestControlResetBadPatchIs400(t *testing.T) {
	_, s := newEnvServer(t)
	for _, body := range []string{
		`{"fixture":"one-domain","fixturePatch":{"units":5}}`,
		`{"fixture":"one-domain","fixturePatch":[1]`,
		`not json`,
	} {
		if rec := postControl(t, s.ControlHandler(), body); rec.Code != 400 {
			t.Errorf("%s: статус %d", body, rec.Code)
		}
	}
}

func TestControlResetFolderCycleIs400(t *testing.T) {
	const first = "40000002-0000-4000-8000-000000000000"
	const second = "40000003-0000-4000-8000-000000000000"
	patch := patchFixtureUnits(t, func(unit map[string]any) {
		switch unit["uid"] {
		case first:
			unit["parentId"] = second
		case second:
			unit["parentId"] = first
		}
	})
	body, err := json.Marshal(map[string]any{
		"fixture":      "one-domain",
		"fixturePatch": json.RawMessage(patch),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if rec := postControl(t, h, string(body)); rec.Code != http.StatusBadRequest {
		t.Fatalf("цикл папок: статус %d, тело %s", rec.Code, rec.Body)
	}
	if got := getControlState(t, h); got != (standState{}) {
		t.Fatalf("состояние после отказа = %+v", got)
	}
}

func TestControlResetActAsUnknown404(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","actAs":"admin","fixturePatch":{"timezone":"UTC"}}`); rec.Code != http.StatusOK {
		t.Fatalf("первый сброс: %d %s", rec.Code, rec.Body)
	}
	rec := postControl(t, h, `{"fixture":"one-domain","actAs":"no-such-login","fixturePatch":{"timezone":"Europe/London"}}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("неизвестный логин: статус %d", rec.Code)
	}
	if got := getControlState(t, h); got != (standState{Generation: 1, Actor: "admin"}) {
		t.Fatalf("состояние после отказа = %+v", got)
	}
	if got := s.Timezone(); got != "UTC" {
		t.Fatalf("набор после отказа: timezone = %q", got)
	}
}

func TestControlStateGenerationGrows(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if got := getControlState(t, h); got != (standState{}) {
		t.Fatalf("начальное состояние = %+v", got)
	}
	if rec := postControl(t, h, `{"fixture":"one-domain","actAs":"admin"}`); rec.Code != http.StatusOK || rec.Body.String() != "{}" {
		t.Fatalf("сброс: %d %s", rec.Code, rec.Body)
	}
	if got := getControlState(t, h); got != (standState{Generation: 1, Actor: "admin"}) {
		t.Fatalf("состояние после сброса = %+v", got)
	}
	if rec := postControl(t, h, `{"fixture":"one-domain","actAs":"root"}`); rec.Code != http.StatusOK {
		t.Fatalf("второй сброс: %d %s", rec.Code, rec.Body)
	}
	if got := getControlState(t, h); got != (standState{Generation: 2, Actor: "root"}) {
		t.Fatalf("состояние после второго сброса = %+v", got)
	}
}

func TestControlResetWithoutActAsClearsActor(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","actAs":"admin"}`); rec.Code != http.StatusOK {
		t.Fatalf("первый сброс: %d %s", rec.Code, rec.Body)
	}
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("сброс без actAs: %d %s", rec.Code, rec.Body)
	}
	if got := getControlState(t, h); got != (standState{Generation: 2}) {
		t.Fatalf("состояние = %+v", got)
	}
}

func TestControlResetBadPatchKeepsGeneration(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","actAs":"admin","fixturePatch":{"timezone":"UTC"}}`); rec.Code != http.StatusOK {
		t.Fatalf("первый сброс: %d %s", rec.Code, rec.Body)
	}
	rec := postControl(t, h, `{"fixture":"one-domain","actAs":"root","fixturePatch":{"units":5}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("плохой патч: статус %d", rec.Code)
	}
	if got := getControlState(t, h); got != (standState{Generation: 1, Actor: "admin"}) {
		t.Fatalf("состояние после ошибки = %+v", got)
	}
	if got := s.Timezone(); got != "UTC" {
		t.Fatalf("набор после ошибки: timezone = %q", got)
	}
}

func TestControlStateConcurrentAccess(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	const resets = 16
	var wg sync.WaitGroup
	errs := make(chan error, resets+1)
	for range resets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/reset", bytes.NewBufferString(`{"fixture":"one-domain"}`)))
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("сброс: статус %d: %s", rec.Code, rec.Body.String())
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 100 {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
			if rec.Code != http.StatusOK {
				errs <- fmt.Errorf("чтение: статус %d", rec.Code)
				return
			}
			var state standState
			if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
				errs <- fmt.Errorf("чтение: %w", err)
				return
			}
			if state.Generation < 0 || state.Generation > resets || state.Actor != "" {
				errs <- fmt.Errorf("чтение: состояние %+v", state)
				return
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := getControlState(t, h); got != (standState{Generation: resets}) {
		t.Fatalf("итоговое состояние = %+v", got)
	}
}

func TestLoadNilReturnsError(t *testing.T) {
	_, s := newEnvServer(t)
	if err := s.Load(nil); err == nil {
		t.Fatal("ожидали ошибку")
	}
}

func TestControlCalls(t *testing.T) {
	e, s := newEnvServer(t)
	e.login(t)
	rec := httptest.NewRecorder()
	s.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/calls", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус %d: %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	var got map[string]int
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]int{authpb.AuthenticationService_AuthenticateEx2_FullMethodName: 1}
	if !maps.Equal(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

func TestControlCallsReset(t *testing.T) {
	e, s := newEnvServer(t)
	e.login(t)
	rec := httptest.NewRecorder()
	s.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/calls/reset", nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("статус %d: %s", rec.Code, rec.Body)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("тело ответа 204: %q", rec.Body)
	}
	if got := s.Calls(); len(got) != 0 {
		t.Fatalf("счётчики после сброса: %v", got)
	}
}

// Т10: прогрев и частичный ответ стенда — флаги управления, их видят все экземпляры бакенда
// через GET /control/state; сброс их снимает.
func TestControlWarmupAndPartial(t *testing.T) {
	s := fakengp.New(fakengp.Options{Password: "p"})
	h := s.ControlHandler()
	post := func(path, body string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
		return rec.Code
	}
	read := func() map[string]json.RawMessage {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
		var m map[string]json.RawMessage
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	if code := post("/control/warmup", `{"until":"2026-12-09T12:00:03Z"}`); code != http.StatusNoContent {
		t.Fatalf("warmup: %d", code)
	}
	list := `[{"what":"server","id":"s","reason":"Нет связи"}]`
	if code := post("/control/partial", `{"unavailable":`+list+`}`); code != http.StatusNoContent {
		t.Fatalf("partial: %d", code)
	}
	m := read()
	if string(m["warmUntil"]) != `"2026-12-09T12:00:03Z"` || string(m["unavailable"]) != list {
		t.Fatalf("state: warmUntil %s, unavailable %s", m["warmUntil"], m["unavailable"])
	}
	if code := post("/control/warmup", `{"until":"bad"}`); code != http.StatusBadRequest {
		t.Fatalf("warmup bad: %d", code)
	}
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	m = read()
	if _, ok := m["warmUntil"]; ok {
		t.Fatalf("после сброса warmUntil %s", m["warmUntil"])
	}
	if _, ok := m["unavailable"]; ok {
		t.Fatalf("после сброса unavailable %s", m["unavailable"])
	}
}

// Т13: POST /control/act-as меняет логин сессии стенда без сброса: поколение то же; неизвестный — 404.
func TestControlActAs(t *testing.T) {
	s := fakengp.New(fakengp.Options{Password: "p"})
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	state := func() (gen int, actor string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
		var m struct {
			Generation int    `json:"generation"`
			Actor      string `json:"actor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m.Generation, m.Actor
	}
	before, _ := state()
	actAs := func(body string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/act-as", bytes.NewBufferString(body)))
		return rec.Code
	}
	if code := actAs(`{"login":"admin"}`); code != http.StatusNoContent {
		t.Fatalf("act-as admin: %d", code)
	}
	if gen, actor := state(); gen != before || actor != "admin" {
		t.Fatalf("после act-as: generation %d (было %d), actor %q", gen, before, actor)
	}
	if code := actAs(`{"login":"no-such-login"}`); code != http.StatusNotFound {
		t.Fatalf("неизвестный логин: %d", code)
	}
	if _, actor := state(); actor != "admin" {
		t.Fatalf("после отказа actor %q", actor)
	}
}
