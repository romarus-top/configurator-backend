package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	ptzpb "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func presetResponse(t *testing.T, h http.Handler, method, path, body string) map[string]any {
	t.Helper()
	rec := doReq(h, method, path, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if want := `"` + response["version"].(string) + `"`; rec.Header().Get("ETag") != want {
		t.Fatalf("ETag %s, want %s", rec.Header().Get("ETag"), want)
	}
	return response
}

func responsePresets(t *testing.T, unit map[string]any) []any {
	t.Helper()
	properties, _ := unit["properties"].(map[string]any)
	presets, ok := properties["presets"].([]any)
	if !ok {
		t.Fatalf("properties.presets = %#v", properties["presets"])
	}
	return presets
}

const presetPath = "/units/" + patchCamera + "/presets/9"

func presetLabel(t *testing.T, unit map[string]any) any {
	t.Helper()
	presets := responsePresets(t, unit)
	if len(presets) != 1 || presets[0].(map[string]any)["n"] != float64(9) {
		t.Fatalf("пресеты = %#v", presets)
	}
	return presets[0].(map[string]any)["name"]
}

// Пресет — правка камеры: карточка отдаёт presets, версия растёт, операция — в стопке отката (П0-1).
func TestPresetHTTPVersionReadAndOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	unit, version := e.get(t, patchCamera)
	if got := responsePresets(t, unit); len(got) != 0 {
		t.Fatalf("пресеты новой камеры = %#v", got)
	}
	step := func(method, body string, written bool) map[string]any {
		t.Helper()
		answer := presetResponse(t, e.h, method, presetPath, body)
		next := answer["version"].(string)
		if (next != version) != written {
			t.Fatalf("%s %s: версия %s → %s, запись ожидалась: %v", method, body, version, next, written)
		}
		version = next
		card, cardVersion := e.get(t, patchCamera)
		if cardVersion != version {
			t.Fatalf("версия карточки %s, ответа %s", cardVersion, version)
		}
		if got, want := mustJSON(t, responsePresets(t, card)), mustJSON(t, responsePresets(t, answer)); got != want {
			t.Fatalf("пресеты карточки %s, ответа %s", got, want)
		}
		return answer
	}
	if got := presetLabel(t, step(http.MethodPut, `{}`, true)); got != "" {
		t.Fatalf("имя нового пресета %q", got)
	}
	if got := presetLabel(t, step(http.MethodPut, `{"name":"Ворота"}`, true)); got != "Ворота" {
		t.Fatalf("имя %q", got)
	}
	step(http.MethodPut, `{"name":"Ворота"}`, false)
	if got := presetLabel(t, step(http.MethodPut, `{}`, true)); got != "Ворота" {
		t.Fatalf("имя после записи положения %q", got)
	}
	if got := responsePresets(t, step(http.MethodDelete, "", true)); len(got) != 0 {
		t.Fatalf("после DELETE %#v", got)
	}
	op := e.topOperation(t)
	if op["single"] != true || op["items"].([]any)[0].(map[string]any)["targetId"] != patchCamera {
		t.Fatalf("операция пресета = %v", op)
	}
	step(http.MethodDelete, "", false)
	if got := e.topOperation(t)["id"]; got != op["id"] {
		t.Fatalf("пустой DELETE записал операцию %v", got)
	}
	if !e.pubs.changed(patchCamera) {
		t.Fatal("правка пресета не опубликована")
	}
	if rec := e.record(t, patchCamera); rec.Pending != nil {
		t.Fatalf("захват не снят: %+v", rec.Pending)
	}
	wantProblem(t, doReq(e.h, http.MethodPut, "/units/"+patchCamera+"/presets/1000000", `{}`), 404, "NOT_FOUND")
}

// Подпись пишется как в AxxonNext: SetPreset2 с новой подписью и текущим положением (В-112). ConfigurePreset
// стёр бы положение (П3-1). Пустое имя снимает подпись.
func TestPresetHTTPNameUsesSetPreset(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, name := range []string{"Ворота", "Склад", ""} {
		if got := presetLabel(t, presetResponse(t, e.h, http.MethodPut, presetPath, mustJSON(t, map[string]string{"name": name}))); got != name {
			t.Fatalf("имя %q, want %q", got, name)
		}
	}
	calls := e.server.Calls()
	if calls[ptzpb.TelemetryService_SetPreset2_FullMethodName] != 3 || calls[ptzpb.TelemetryService_ConfigurePreset_FullMethodName] != 0 {
		t.Fatalf("SetPreset2 %d, ConfigurePreset %d", calls[ptzpb.TelemetryService_SetPreset2_FullMethodName], calls[ptzpb.TelemetryService_ConfigurePreset_FullMethodName])
	}
}

func TestPresetHTTPRevertRedo(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	run := func(id any, kind, code string) map[string]any {
		t.Helper()
		rec := doReq(e.h, http.MethodPost, "/operations/"+id.(string)+"/"+kind, "")
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s: %d %s", kind, rec.Code, rec.Body)
		}
		op := e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
		got, _ := op["items"].([]any)[0].(map[string]any)["code"].(string)
		if got != code {
			t.Fatalf("%s: код %q, want %q: %v", kind, got, code, op)
		}
		if rec := e.record(t, patchCamera); rec.Pending != nil {
			t.Fatalf("%s: захват не снят: %+v", kind, rec.Pending)
		}
		return op
	}
	names := func() string {
		t.Helper()
		card, _ := e.get(t, patchCamera)
		return mustJSON(t, responsePresets(t, card))
	}
	// Создание откатывается удалением; повтор записал бы другое положение — NOT_SUPPORTED.
	for _, body := range []string{`{"name":"Ворота"}`, `{}`} {
		presetResponse(t, e.h, http.MethodPut, presetPath, body)
		id := e.topOperation(t)["id"]
		_, before := e.get(t, patchCamera)
		run(id, "revert", "")
		if got := names(); got != `[]` {
			t.Fatalf("после отката создания %s", got)
		}
		if _, after := e.get(t, patchCamera); after == before {
			t.Fatal("откат не поднял версию")
		}
		run(id, "redo", "NOT_SUPPORTED")
		if got := names(); got != `[]` {
			t.Fatalf("отказ повтора изменил пресеты: %s", got)
		}
	}
	// Прежнее положение потеряно: подпись, перезапись и удаление не откатываются.
	presetResponse(t, e.h, http.MethodPut, presetPath, `{"name":"Ворота"}`)
	for _, step := range []struct{ method, body string }{
		{http.MethodPut, `{"name":"Склад"}`}, {http.MethodPut, `{}`}, {http.MethodDelete, ""},
	} {
		presetResponse(t, e.h, step.method, presetPath, step.body)
		want := names()
		run(e.topOperation(t)["id"], "revert", "NOT_SUPPORTED")
		if got := names(); got != want {
			t.Fatalf("%s %s: отказ отката изменил пресеты: %s → %s", step.method, step.body, want, got)
		}
	}
}

// Откат не затирает чужую правку пресетов.
func TestPresetHTTPRevertVersionMismatch(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	presetResponse(t, e.h, http.MethodPut, presetPath, `{"name":"Ворота"}`)
	id := e.topOperation(t)["id"].(string)
	idx, err := e.source.Index(e.ctx, ngp.Session{Login: "root"})
	if err != nil {
		t.Fatal(err)
	}
	camera, err := idx.Get(patchCamera)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.conn.TelemetrySetPreset(e.ctx, camera.TelemetryAccessPoint, 0, 9, "Чужое"); err != nil {
		t.Fatal(err)
	}
	rec := doReq(e.h, http.MethodPost, "/operations/"+id+"/revert", "")
	op := e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	if code := op["items"].([]any)[0].(map[string]any)["code"]; code != "VERSION_MISMATCH" {
		t.Fatalf("откат поверх чужой правки: %v", op)
	}
}

// Подпись пресета — правка: выключенный PTZ её не судит, положение судит.
func TestPresetHTTPNameDoesNotRequirePTZ(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	service := ptz.New(e.conn, e.conn, nil)
	t.Cleanup(service.Close)
	mux := http.NewServeMux()
	mux.Handle("PUT /units/{uid}/presets/{n}", putUnitPreset(service, e.sessions, ptzDisabledSource{e.source}, e.writer, nil))
	rec := doReq(mux, http.MethodPut, presetPath, `{}`)
	wantProblem(t, rec, 422, "NOT_SUPPORTED")
	assertField(t, rec, "/properties/ptzEnabled")
	if got := presetLabel(t, presetResponse(t, mux, http.MethodPut, presetPath, `{"name":"Подпись"}`)); got != "Подпись" {
		t.Fatalf("name = %q", got)
	}
}

// ptzDisabledSource — тот же индекс, но PTZ камеры patchCamera выключен.
type ptzDisabledSource struct{ IndexSource }

func (s ptzDisabledSource) Index(ctx context.Context, session ngp.Session) (*index.Index, error) {
	idx, err := s.IndexSource.Index(ctx, session)
	if err != nil {
		return nil, err
	}
	entry, err := idx.Get(patchCamera)
	if err != nil {
		return nil, err
	}
	entry.Properties["ptzEnabled"] = false
	patched, _, err := index.Patch(idx, index.Delta{Entries: []index.Entry{entry}})
	return patched, err
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (e *patchEnv) topOperation(t *testing.T) map[string]any {
	t.Helper()
	var page struct {
		Items []map[string]any `json:"items"`
	}
	rec := doReq(e.h, http.MethodGet, "/operations", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) == 0 {
		t.Fatalf("операции: %s", rec.Body)
	}
	return page.Items[0]
}
