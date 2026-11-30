package httpapi

import (
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"encoding/json"
	"net/http"
	"testing"
)

const writeVolumeID = "60000026-0000-4000-8000-000000000000"

func volumeProperties(body map[string]any) map[string]any {
	properties, _ := body["properties"].(map[string]any)
	return properties
}

func TestPatchVolumeWriteStoppedKeepsState(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	before, version := e.get(t, writeVolumeID)
	if volumeProperties(before)["state"] != "ready" {
		t.Fatalf("исходное состояние: %v", before)
	}
	rec := e.patch(writeVolumeID, version, `{"properties":{"writeStopped":true}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	var changed map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &changed); err != nil {
		t.Fatal(err)
	}
	properties := volumeProperties(changed)
	if properties["writeStopped"] != true || properties["state"] != "ready" {
		t.Fatalf("ответ PATCH: %s", rec.Body)
	}
	if enabled, ok := properties["enabled"]; ok && enabled != true {
		t.Fatalf("enabled после PATCH: %v", enabled)
	}
	got, _ := e.get(t, writeVolumeID)
	if volumeProperties(got)["writeStopped"] != true || volumeProperties(got)["state"] != "ready" {
		t.Fatalf("GET после PATCH: %v", got)
	}
	history, err := e.records.ReadHistory(e.ctx, e.conn)
	if err != nil || len(history.Top) == 0 {
		t.Fatalf("история: %+v, %v", history, err)
	}
	revert := doReq(e.h, http.MethodPost, "/operations/"+history.Top[len(history.Top)-1]+"/revert", "")
	if revert.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", revert.Code, revert.Body)
	}
	done := e.waitOperation(t, decodeOperation(t, revert.Body.String())["id"].(string))
	if done["state"] != "done" {
		t.Fatalf("откат: %v", done)
	}
	back, _ := e.get(t, writeVolumeID)
	if stopped, _ := volumeProperties(back)["writeStopped"].(bool); stopped {
		t.Fatalf("writeStopped после отката: %v", back)
	}
}

func TestGetVolumeWriteStopped(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	result, err := e.conn.SetVolumeReadonly(e.ctx, writeVolumeID, true)
	if err != nil || len(result.Failed) > 0 {
		t.Fatalf("SetVolumeReadonly: %+v, %v", result, err)
	}
	got, _ := e.get(t, writeVolumeID)
	if volumeProperties(got)["writeStopped"] != true {
		t.Fatalf("GET: %v", got)
	}
}
