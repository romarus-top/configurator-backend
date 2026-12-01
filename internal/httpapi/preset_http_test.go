package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/extid"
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

func TestPresetHTTPSetRenameRemove(t *testing.T) {
	h, _, _ := newPTZHTTP(t, true)
	uid := extid.FromNGP("camera-ap")
	path := "/units/" + uid + "/presets/9"
	unit := presetResponse(t, h, http.MethodPut, path, `{}`)
	presets := responsePresets(t, unit)
	if len(presets) != 1 || presets[0].(map[string]any)["n"] != float64(9) || presets[0].(map[string]any)["name"] != "" {
		t.Fatalf("пресеты после сохранения = %#v", presets)
	}
	unit = presetResponse(t, h, http.MethodPut, path, `{"name":"Ворота"}`)
	presets = responsePresets(t, unit)
	if presets[0].(map[string]any)["name"] != "Ворота" {
		t.Fatalf("пресет после переименования = %#v", presets[0])
	}
	unit = presetResponse(t, h, http.MethodPut, path, `{}`)
	if got := responsePresets(t, unit)[0].(map[string]any)["name"]; got != "Ворота" {
		t.Fatalf("имя после повторного сохранения = %q", got)
	}
	unit = presetResponse(t, h, http.MethodDelete, path, "")
	if got := responsePresets(t, unit); len(got) != 0 {
		t.Fatalf("пресеты после DELETE = %#v", got)
	}
	unit = presetResponse(t, h, http.MethodDelete, path, "")
	if got := responsePresets(t, unit); len(got) != 0 {
		t.Fatalf("повторный DELETE = %#v", got)
	}
	wantProblem(t, doReq(h, http.MethodPut, "/units/"+uid+"/presets/11", `{}`), 404, "NOT_FOUND")
}

func TestPresetHTTPNameDoesNotRequirePTZ(t *testing.T) {
	h, telemetry, _ := newPTZHTTP(t, false)
	uid := extid.FromNGP("camera-ap")
	path := "/units/" + uid + "/presets/1"
	wantProblem(t, doReq(h, http.MethodPut, path, `{}`), 422, "NOT_SUPPORTED")
	unit := presetResponse(t, h, http.MethodPut, path, `{"name":"Подпись"}`)
	if got := responsePresets(t, unit)[0].(map[string]any)["name"]; got != "Подпись" {
		t.Fatalf("name = %q", got)
	}
	telemetry.mu.Lock()
	defer telemetry.mu.Unlock()
	if telemetry.acquires != 0 {
		t.Fatal("для подписи пресета захвачена сессия движения")
	}
}
