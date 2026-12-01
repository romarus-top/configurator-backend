package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

func TestPatchRecordPlanHTTP(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"properties":{"preRecordSec":7,"retentionDays":10,"decimation":"keyframes"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH записи: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Properties["preRecordSec"] != float64(7) || body.Properties["retentionDays"] != float64(10) || body.Properties["decimation"] != "keyframes" {
		t.Fatalf("ответ PATCH: %#v", body.Properties)
	}
	contexts, err := e.conn.ArchiveContexts(e.ctx, patchCamera)
	if err != nil {
		t.Fatal(err)
	}
	var main *ngp.ArchiveContext
	for i := range contexts {
		if contexts[i].IsDefault {
			main = &contexts[i]
		}
	}
	if main == nil || main.PrerecordSec != 7 || main.DayDepth != 10 || main.SpecificFPS != -1 {
		t.Fatalf("ArchiveContext после PATCH: %+v", main)
	}
	got, _ := e.get(t, patchCamera)
	properties, _ := got["properties"].(map[string]any)
	if properties["preRecordSec"] != float64(7) || properties["decimation"] != "keyframes" {
		t.Fatalf("GET после PATCH: %#v", properties)
	}
}
