package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

// testDeviceFixturePatch делает первую камеру набора one-domain моделью Virtual/TestDevice: у неё параметры
// драйвера есть у устройства, канала, потока, микрофона, динамика, PTZ и входов (tests/fakengp/driver_params.go).
func testDeviceFixturePatch(t *testing.T) ([]byte, string) {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(data.OneDomain, &document); err != nil {
		t.Fatal(err)
	}
	units := document["units"].([]any)
	uid := ""
	for _, raw := range units {
		unit := raw.(map[string]any)
		if unit["kind"] != "camera" || uid != "" {
			continue
		}
		uid = unit["uid"].(string)
		properties := unit["properties"].(map[string]any)
		properties["vendor"] = "Virtual"
		properties["model"] = "TestDevice"
	}
	patch, err := json.Marshal(map[string]any{"units": units})
	if err != nil {
		t.Fatal(err)
	}
	return patch, uid
}

func decodeBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("тело %s: %v", body, err)
	}
	return out
}

func TestCameraDriverSchema(t *testing.T) {
	patch, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, patch)

	rec := doReq(env.h, http.MethodGet, "/units/"+uid+"/schema", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("схема: %d %s", rec.Code, rec.Body)
	}
	schema := decodeBody(t, rec.Body.Bytes())
	if schema["if"] != nil || schema["allOf"] != nil {
		t.Fatal("в схеме объекта есть if или allOf")
	}
	properties := schema["properties"].(map[string]any)
	field := func(name string) map[string]any {
		t.Helper()
		p, ok := properties[name].(map[string]any)
		if !ok {
			names := []string{}
			for n := range properties {
				if strings.HasPrefix(n, "drv.") {
					names = append(names, n)
				}
			}
			slices.Sort(names)
			t.Fatalf("нет поля %s; поля драйвера: %v", name, names)
		}
		return p
	}
	tab := func(p map[string]any) string { return p["x-ui-tab"].(map[string]any)["key"].(string) }
	group := func(p map[string]any) string { return p["x-ui-group"].(map[string]any)["text"].(string) }

	play := field("drv.dev.playFileOnce")
	if play["type"] != "boolean" || tab(play) != "tab.camera.gen" || play["x-dev"] != true || group(play) != "Устройство" {
		t.Errorf("drv.dev.playFileOnce = %v", play)
	}
	timeout := field("drv.s0.parseFolderTimeout")
	if timeout["type"] != "integer" || timeout["minimum"] != float64(60) || timeout["maximum"] != float64(3600) ||
		timeout["default"] != float64(60) || tab(timeout) != "tab.camera.vid" || group(timeout) != "Поток 1" {
		t.Errorf("drv.s0.parseFolderTimeout = %v", timeout)
	}
	if iris := field("drv.ptz.autoIris"); iris["type"] != "boolean" || tab(iris) != "tab.camera.ptz" {
		t.Errorf("drv.ptz.autoIris = %v", iris)
	}
	if ray := field("drv.io.rayTimeout"); ray["maximum"] != float64(100000) || tab(ray) != "tab.camera.io" || group(ray) != "Входы и выходы" {
		t.Errorf("drv.io.rayTimeout = %v", ray)
	}
	gain := field("drv.mic.micGain")
	if enum, _ := gain["enum"].([]any); len(enum) != 2 || gain["x-enum-labels"] == nil || group(gain) != "Микрофон" {
		t.Errorf("drv.mic.micGain = %v", gain)
	}
	if rate := field("drv.spk.samplerate"); rate["type"] != "integer" {
		t.Errorf("drv.spk.samplerate = %v", rate)
	}
	for name := range properties {
		if strings.HasPrefix(name, "drv.") && (strings.Contains(name, "password") || strings.HasSuffix(name, ".user")) {
			t.Errorf("секрет в схеме: %s", name)
		}
	}
	if _, ok := properties["enabled"]; !ok {
		t.Error("поля схемы вида пропали")
	}

	etag := rec.Header().Get("ETag")
	again := serveWithHeader(env.h, "/units/"+uid+"/schema", "If-None-Match", etag)
	if again.Code != http.StatusNotModified {
		t.Errorf("If-None-Match: %d, ожидали 304", again.Code)
	}
	if rec := doReq(env.h, http.MethodGet, "/units/no-such-unit/schema", ""); rec.Code != http.StatusNotFound {
		t.Errorf("нет объекта: %d, ожидали 404", rec.Code)
	}

	unit, _ := env.get(t, uid)
	props := unit["properties"].(map[string]any)
	if props["drv.s0.parseFolderTimeout"] != float64(60) || props["drv.dev.playFileOnce"] != false {
		t.Errorf("значения drv.* в GET: %v %v", props["drv.s0.parseFolderTimeout"], props["drv.dev.playFileOnce"])
	}
	writable, _ := unit["writable"].([]any)
	if !slices.Contains(writable, any("drv.s0.parseFolderTimeout")) {
		t.Errorf("writable без drv.s0.parseFolderTimeout: %v", writable)
	}
}

func TestCameraDriverPatch(t *testing.T) {
	patch, uid := testDeviceFixturePatch(t)
	env := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, patch)

	_, version := env.get(t, uid)
	calls := env.changeCalls()
	rec := env.patch(uid, version, `{"properties":{"drv.s0.parseFolderTimeout":61}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH 61: %d %s", rec.Code, rec.Body)
	}
	if env.changeCalls() != calls+1 {
		t.Fatalf("ChangeConfig: %d вызовов, ожидали 1", env.changeCalls()-calls)
	}
	_, changed, _ := env.ngp.lastChange()
	if len(changed) != 1 || !strings.HasSuffix(changed[0].UID, "/VideoChannel.0/Streaming.0") || changed[0].Type != "Streaming" ||
		changed[0].Props["parseFolderTimeout"] != int32(61) {
		t.Fatalf("changed = %+v", changed)
	}
	body := decodeBody(t, rec.Body.Bytes())
	if body["properties"].(map[string]any)["drv.s0.parseFolderTimeout"] != float64(61) {
		t.Errorf("ответ PATCH: %v", body["properties"].(map[string]any)["drv.s0.parseFolderTimeout"])
	}
	unit, version := env.get(t, uid)
	if unit["properties"].(map[string]any)["drv.s0.parseFolderTimeout"] != float64(61) {
		t.Errorf("GET после PATCH: %v", unit["properties"].(map[string]any)["drv.s0.parseFolderTimeout"])
	}

	calls = env.changeCalls()
	refusals := []struct {
		body, field, reason string
		limit               any
	}{
		{`{"properties":{"drv.s0.parseFolderTimeout":5000}}`, "/properties/drv.s0.parseFolderTimeout", "maximum", float64(3600)},
		{`{"properties":{"drv.s0.parseFolderTimeout":10}}`, "/properties/drv.s0.parseFolderTimeout", "minimum", float64(60)},
		{`{"properties":{"drv.s0.parseFolderTimeout":"61"}}`, "/properties/drv.s0.parseFolderTimeout", "type", nil},
		{`{"properties":{"drv.mic.micGain":"mid"}}`, "/properties/drv.mic.micGain", "enum", nil},
		{`{"properties":{"drv.x.y":1}}`, "/properties/drv.x.y", "unknown", nil},
	}
	for _, refusal := range refusals {
		rec := env.patch(uid, version, refusal.body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", refusal.body, rec.Code, rec.Body)
			continue
		}
		pr := decodeBody(t, rec.Body.Bytes())
		params, _ := pr["params"].(map[string]any)
		if pr["code"] != "VALIDATION_FAILED" || pr["field"] != refusal.field || params["reason"] != refusal.reason || params["limit"] != refusal.limit {
			t.Errorf("%s: %s", refusal.body, rec.Body)
		}
	}
	if env.changeCalls() != calls {
		t.Errorf("отказы дошли до NGP: %d вызовов ChangeConfig", env.changeCalls()-calls)
	}

	// Обычное поле камеры и параметры драйвера — одна запись, один объект NGP — один элемент changed.
	rec = env.patch(uid, version, `{"name":"Камера драйвера","properties":{"fps":20,"drv.s0.compression":0,"drv.ch.timeOffset":"5","drv.ptz.autoIris":false}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("общая правка: %d %s", rec.Code, rec.Body)
	}
	if env.changeCalls() != calls+1 {
		t.Fatalf("общая правка: %d вызовов ChangeConfig, ожидали 1", env.changeCalls()-calls)
	}
	_, changed, _ = env.ngp.lastChange()
	byType := map[string]ngp.UnitChange{}
	for _, change := range changed {
		if _, twice := byType[change.UID]; twice {
			t.Errorf("объект %s дважды в changed", change.UID)
		}
		byType[change.Type] = change
	}
	if s := byType["Streaming"]; s.Props["compression"] != int32(0) || s.Props["fps"] == nil {
		t.Errorf("поток: %+v", s)
	}
	if ch := byType["VideoChannel"]; ch.Props["timeOffset"] != "5" || ch.Props["display_name"] == nil {
		t.Errorf("канал: %+v", ch)
	}
	if ptz := byType["Telemetry"]; ptz.Props["autoIris"] != false {
		t.Errorf("PTZ: %+v", ptz)
	}
	body = decodeBody(t, rec.Body.Bytes())
	props := body["properties"].(map[string]any)
	if props["drv.s0.compression"] != float64(0) || props["drv.ch.timeOffset"] != "5" || props["drv.ptz.autoIris"] != false || body["name"] != "Камера драйвера" {
		t.Errorf("ответ общей правки: name=%v %v %v %v", body["name"], props["drv.s0.compression"], props["drv.ch.timeOffset"], props["drv.ptz.autoIris"])
	}

	// То же значение — без записи.
	_, version = env.get(t, uid)
	calls = env.changeCalls()
	if rec := env.patch(uid, version, `{"properties":{"drv.s0.compression":0}}`); rec.Code != http.StatusOK || env.changeCalls() != calls {
		t.Errorf("то же значение: %d, вызовов ChangeConfig %d", rec.Code, env.changeCalls()-calls)
	}
}
