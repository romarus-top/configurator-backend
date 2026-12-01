package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// api-devices.js:1857 — источник кассы виден в /units?kind=eventsrc (индекс из TextEventSource NGP),
// его строки читаются из журнала NGP: пример чека подделки — от старых к новым.
func TestEventsrcFromNGP(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodGet, "/units?kind=eventsrc", "")
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Items) != 1 {
		t.Fatalf("eventsrc: %d %s", rec.Code, rec.Body)
	}
	src := list.Items[0]
	props, _ := src["properties"].(map[string]any)
	if src["name"] != "Касса 1" || props["serverId"] != findServer || props["enabled"] != true {
		t.Fatalf("источник: %v", src)
	}
	rec = doReq(e.h, http.MethodGet, "/units/"+src["uid"].(string)+"/pos/raw", "")
	var raw struct {
		Items []struct {
			Text string `json:"text"`
		} `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &raw) != nil || len(raw.Items) != 3 || raw.Items[2].Text != "ИТОГО 45,00" {
		t.Fatalf("строки кассы: %d %s", rec.Code, rec.Body)
	}
}
