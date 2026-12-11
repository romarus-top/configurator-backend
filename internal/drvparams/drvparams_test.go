package drvparams

import (
	"encoding/json"
	"reflect"
	"testing"

	"configurator-backend/internal/ngp"
)

func ptr(v float64) *float64 { return &v }

func testUnits() []ngp.Unit {
	return []ngp.Unit{
		{UID: "hosts/N/DeviceIpint.6", Type: "DeviceIpint", Driver: []ngp.DriverParam{
			{ID: "playFileOnce", Name: "Play the file once", Type: "bool", Value: false},
			{ID: "grouped", Name: "G", Type: "int64", Category: "&2. Сеть ", Value: int64(5)},
			{ID: "odd", Type: "Circles"},
		}, Children: []ngp.Unit{
			{UID: "hosts/N/DeviceIpint.6/VideoChannel.0", Type: "VideoChannel", Stripped: true, Driver: []ngp.DriverParam{{ID: "skip", Type: "bool"}}},
			{UID: "hosts/N/DeviceIpint.6/IO.0/Relay.2", Type: "Relay", Driver: []ngp.DriverParam{{ID: "pulse", Type: "int32", Value: int32(1)}}},
		}},
		{UID: "hosts/N/DeviceIpint.6/VideoChannel.0", Type: "VideoChannel", Children: []ngp.Unit{
			{UID: "hosts/N/DeviceIpint.6/VideoChannel.0/Streaming.1", Type: "Streaming", Driver: []ngp.DriverParam{
				{ID: "parseFolderTimeout", Type: "int32", HasRange: true, Min: ptr(60), Max: ptr(3600), Default: float64(60), Value: int32(60)},
				{ID: "ro", Type: "string", ReadOnly: true, Internal: true, Value: "x"},
			}},
			{UID: "hosts/N/DeviceIpint.6/Microphone.0", Type: "Microphone", Driver: []ngp.DriverParam{
				{ID: "micGain", Type: "string", Value: "high", Default: "high",
					Enum: []ngp.DriverEnumItem{{Value: "low", Name: "Тихо"}, {Value: "high", Name: "Громко"}}},
				{ID: "codecs", Type: "string", Multiple: true, Value: ngp.StringList{"a"},
					Enum: []ngp.DriverEnumItem{{Value: "a"}, {Value: "b"}}},
			}},
		}},
	}
}

func TestCollectNamesTabsGroups(t *testing.T) {
	fields := Collect(testUnits())
	got := map[string]Field{}
	for _, f := range fields {
		got[f.Name] = f
	}
	want := map[string][2]string{
		"drv.dev.playFileOnce":      {"tab.camera.gen", "Устройство"},
		"drv.dev.grouped":           {"tab.camera.gen", "Сеть"},
		"drv.relay2.pulse":          {"tab.camera.io", "Реле 3"},
		"drv.s1.parseFolderTimeout": {"tab.camera.vid", "Поток 2"},
		"drv.s1.ro":                 {"tab.camera.vid", "Поток 2"},
		"drv.mic.micGain":           {"tab.camera.gen", "Микрофон"},
		"drv.mic.codecs":            {"tab.camera.gen", "Микрофон"},
	}
	for name, tg := range want {
		f, ok := got[name]
		if !ok || f.Schema == nil {
			t.Errorf("нет поля %s", name)
			continue
		}
		tab := f.Schema["x-ui-tab"].(map[string]any)["key"]
		group := f.Schema["x-ui-group"].(map[string]any)["text"]
		if tab != tg[0] || group != tg[1] || f.Schema["x-dev"] != true {
			t.Errorf("%s: вкладка %v, группа %v", name, tab, group)
		}
	}
	if _, ok := got["drv.ch.skip"]; ok {
		t.Error("укороченный объект дал поле")
	}
	if f := got["drv.dev.odd"]; f.Schema != nil {
		t.Error("тип Circles попал в схему")
	}
	ro := got["drv.s1.ro"].Schema
	if ro["readOnly"] != true || ro["x-hidden"] != true {
		t.Errorf("drv.s1.ro = %v", ro)
	}
	codecs := got["drv.mic.codecs"].Schema
	if codecs["type"] != "array" || codecs["items"].(map[string]any)["enum"] == nil {
		t.Errorf("drv.mic.codecs = %v", codecs)
	}
	labels := got["drv.mic.micGain"].Schema["x-enum-labels"].(map[string]any)
	if labels["low"].(map[string]any)["text"] != "Тихо" {
		t.Errorf("x-enum-labels = %v", labels)
	}
	if Writable(fields)[0] == "" || contains(Writable(fields), "drv.s1.ro") || contains(Writable(fields), "drv.dev.odd") {
		t.Errorf("writable = %v", Writable(fields))
	}
	values := Values(fields)
	if values["drv.mic.codecs"] == nil || values["drv.dev.grouped"] != int64(5) {
		t.Errorf("values = %v", values)
	}
}

func contains(list []string, name string) bool {
	for _, item := range list {
		if item == name {
			return true
		}
	}
	return false
}

func TestCheck(t *testing.T) {
	fields := Collect(testUnits())
	changes, pr := Check(fields, map[string]any{
		"drv.s1.parseFolderTimeout": float64(61), "drv.dev.grouped": float64(7),
		"drv.mic.codecs": []any{"a", "b"}, "drv.dev.playFileOnce": false,
	})
	if pr != nil {
		t.Fatal(pr)
	}
	got := map[string]any{}
	for _, c := range changes {
		got[c.Field] = c.Value
	}
	want := map[string]any{"drv.s1.parseFolderTimeout": int32(61), "drv.dev.grouped": int64(7), "drv.mic.codecs": ngp.StringList{"a", "b"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("изменения %v, ожидали %v (то же значение playFileOnce не пишется)", got, want)
	}
	units := UnitChanges(changes)
	if len(units) != 3 {
		t.Errorf("UnitChanges = %+v", units)
	}
	for body, reason := range map[string]string{
		`{"drv.s1.parseFolderTimeout": 3601}`: "maximum",
		`{"drv.s1.parseFolderTimeout": 59}`:   "minimum",
		`{"drv.s1.parseFolderTimeout": 60.5}`: "type",
		`{"drv.mic.micGain": "mid"}`:          "enum",
		`{"drv.mic.codecs": ["c"]}`:           "enum",
		`{"drv.s1.ro": "y"}`:                  "readOnly",
		`{"drv.dev.odd": 1}`:                  "unknown",
		`{"drv.dev.playFileOnce": null}`:      "type",
	} {
		var props map[string]any
		if err := json.Unmarshal([]byte(body), &props); err != nil {
			t.Fatal(err)
		}
		_, pr := Check(fields, props)
		if pr == nil || pr.Params["reason"] != reason || pr.Status != 422 {
			t.Errorf("%s: %+v, ожидали %s", body, pr, reason)
		}
	}
}

func TestSolve(t *testing.T) {
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"model": map[string]any{"type": "string"}},
		"allOf": []any{
			map[string]any{
				"if":   map[string]any{"properties": map[string]any{"vendor": map[string]any{"const": "Virtual"}}, "required": []any{"vendor"}},
				"then": map[string]any{"properties": map[string]any{"model": map[string]any{"examples": []any{"TestDevice"}}}},
			},
			map[string]any{
				"if":   map[string]any{"properties": map[string]any{"vendor": map[string]any{"const": "Axis"}}, "required": []any{"vendor"}},
				"then": map[string]any{"properties": map[string]any{"model": map[string]any{"examples": []any{"P3245-LV"}}}},
			},
		},
	}
	solved := Solve(schema, map[string]any{"vendor": "Virtual"})
	if solved["allOf"] != nil {
		t.Fatal("allOf остался")
	}
	model := solved["properties"].(map[string]any)["model"].(map[string]any)
	if model["type"] != "string" || !reflect.DeepEqual(model["examples"], []any{"TestDevice"}) {
		t.Errorf("model = %v", model)
	}
	plain := Solve(schema, map[string]any{})["properties"].(map[string]any)["model"].(map[string]any)
	if plain["examples"] != nil {
		t.Errorf("без vendor ветка открылась: %v", plain)
	}
	if schema["allOf"] == nil {
		t.Error("Solve изменил исходную схему")
	}
}
