package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// Хранилище-источник реплики снято: строка остаётся, запись ждёт и говорит причину
// (../consolem/tests/api-archive.js:317-333).
func TestReplicaWaitsWhenSourceGone(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	unit, version := e.get(t, patchCamera)
	main := unit["properties"].(map[string]any)["archiveId"].(string)
	body := `{"properties":{"extraArchives":[{"archiveId":"50000009-0000-4000-8000-000000000000","recordMode":"replica","stream":"main","replicaFrom":"` + main + `"}]}}`
	if rec := e.patch(patchCamera, version, body); rec.Code != http.StatusOK {
		t.Fatalf("PATCH реплики: %d %s", rec.Code, rec.Body)
	}
	_, before := e.get(t, patchCamera)
	_, archVersion := e.get(t, main)
	if rec := deleteWithVersion(e.h, main, archVersion); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE хранилища: %d %s", rec.Code, rec.Body)
	}
	got, after := e.get(t, patchCamera)
	// NGP переносит основной архив на оставшуюся привязку (tests/fakengp/create_delete_test.go:445): строка стала основной.
	properties := got["properties"].(map[string]any)
	observed, _ := got["status"].(map[string]any)["observed"].(map[string]any)
	if observed["recordState"] != "waiting" || observed["recordReason"] != "Источник снят: запись ждёт" || properties["replicaFrom"] != main {
		t.Fatalf("камера: %#v %#v", properties, observed)
	}
	if properties["recordState"] != nil {
		t.Fatalf("recordState в properties: %#v", properties)
	}
	if before == after {
		t.Fatal("версия камеры не изменилась")
	}
}

// Дни записи считает сервер по истории архива: у основной записи — status.observed, у строки — сама строка;
// клиентское значение не берётся, прежнее при правке сохраняется (../consolem/tests/api-archive.js:475-501).
func TestDepthDaysFromHistory(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	const camera = "30000043-0000-4000-8000-000000000000"
	depths := func(unit map[string]any) (main, row any) {
		observed, _ := unit["status"].(map[string]any)["observed"].(map[string]any)
		main = observed["depthDays"]
		for _, raw := range unit["properties"].(map[string]any)["extraArchives"].([]any) {
			item := raw.(map[string]any)
			if item["archiveId"] == "50000009-0000-4000-8000-000000000000" {
				row = item["depthDays"]
			}
		}
		return main, row
	}
	unit, version := e.get(t, camera)
	if main, row := depths(unit); main != 30.0 || row != 15.0 {
		t.Fatalf("depthDays: основная %v, строка %v; ожидали 30 и 15", main, row)
	}
	rec := e.patch(camera, version, `{"properties":{"decimation":"keyframes"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	var patched map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if main, row := depths(patched); main != 30.0 || row != 15.0 {
		t.Fatalf("depthDays после PATCH: основная %v, строка %v", main, row)
	}
}
