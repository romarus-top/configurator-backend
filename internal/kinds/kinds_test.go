package kinds

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestOfMappings(t *testing.T) {
	tests := []struct {
		ngpType string
		want    string
	}{
		{ngpType: "Domain", want: "domain"},
		{ngpType: "Node", want: "server"},
		{ngpType: "Group", want: "folder"},
		{ngpType: "domain.Camera", want: "camera"},
		{ngpType: "AVDetector", want: "det"},
		{ngpType: "MultimediaStorage", want: "archive.local"},
		{ngpType: "ArchiveVolume", want: "volume"},
	}

	for _, tt := range tests {
		t.Run(tt.ngpType, func(t *testing.T) {
			got, ok := Of(tt.ngpType)
			if !ok || got != tt.want {
				t.Fatalf("Of(%q) = %q, %v; ожидалось %q, true", tt.ngpType, got, ok, tt.want)
			}
		})
	}
}

func TestOfUnknownType(t *testing.T) {
	for _, ngpType := range []string{"ArchiveContext", "DeviceIpint", "Unknown"} {
		t.Run(ngpType, func(t *testing.T) {
			got, ok := Of(ngpType)
			if ok || got != "" {
				t.Fatalf("Of(%q) = %q, %v; ожидалось пустой вид, false", ngpType, got, ok)
			}
		})
	}
}

func TestImplementsMatchFixtureKinds(t *testing.T) {
	data := baseFixtureData(t)
	var fixture struct {
		Kinds []struct {
			Kind       string   `json:"kind"`
			Implements []string `json:"implements"`
		} `json:"kinds"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("разобрать набор: %v", err)
	}
	fixtureImplements := make(map[string][]string, len(fixture.Kinds))
	for _, kind := range fixture.Kinds {
		fixtureImplements[kind.Kind] = kind.Implements
	}

	for _, kind := range []string{"domain", "server", "folder", "camera", "det", "archive.local", "volume"} {
		t.Run(kind, func(t *testing.T) {
			want, ok := fixtureImplements[kind]
			if !ok {
				t.Fatalf("вида %q нет в наборе", kind)
			}
			if kind == "server" {
				want = slices.DeleteFunc(slices.Clone(want), func(profile string) bool {
					return profile == "vms.webserver/1"
				})
			}
			if kind == "domain" {
				want = slices.DeleteFunc(slices.Clone(want), notOwnDomainProfile)
				// План 3.1, раздел 2.3: поиск устройств у домена
				want = slices.Insert(want, slices.Index(want, "core.domain/1")+1, "vms.discovery/1")
			}
			if got := Implements(kind); !slices.Equal(got, want) {
				t.Fatalf("Implements(%q) = %v; ожидалось %v", kind, got, want)
			}
		})
	}
}

func TestOnlyAllowlistedPropertiesPass(t *testing.T) {
	tests := []struct {
		kind string
		prop string
		want bool
	}{
		{kind: "camera", prop: "identifier", want: true},
		{kind: "camera", prop: "ip", want: true},
		{kind: "camera", prop: "port", want: true},
		{kind: "camera", prop: "vendor", want: true},
		{kind: "camera", prop: "model", want: true},
		{kind: "camera", prop: "enabled", want: true},
		{kind: "camera", prop: "serverId", want: true},
		{kind: "camera", prop: "archiveId", want: true},
		{kind: "camera", prop: "extraArchives", want: true},
		{kind: "server", prop: "allocated", want: true},
		{kind: "archive.local", prop: "retentionDays", want: true},
		{kind: "archive.local", prop: "storage", want: true},
		{kind: "det", prop: "enabled", want: true},
		{kind: "camera", prop: "password", want: false},
		{kind: "camera", prop: "user", want: false},
		{kind: "camera", prop: "short", want: true}, // ADR-007: значение из записи SharedKV
		{kind: "camera", prop: "login", want: true}, // ADR-018, правка 1.1
		{kind: "volume", prop: "password", want: false},
		{kind: "volume", prop: "user", want: false},
		{kind: "volume", prop: "secret", want: false},
		{kind: "unknown", prop: "enabled", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.kind+"/"+tt.prop, func(t *testing.T) {
			if got := Allowed(tt.kind, tt.prop); got != tt.want {
				t.Fatalf("Allowed(%q, %q) = %v; ожидалось %v", tt.kind, tt.prop, got, tt.want)
			}
		})
	}
}

func TestSearchableCamera(t *testing.T) {
	want := []string{"identifier", "ip", "vendor", "model", "short"}
	if got := Searchable("camera"); !slices.Equal(got, want) {
		t.Fatalf("Searchable(camera) = %v; ожидалось %v", got, want)
	}
}

func TestReturnedSlicesDoNotChangeTables(t *testing.T) {
	profiles := Implements("camera")
	profiles[0] = "испорчено"
	if got := Implements("camera")[0]; got != "vms.camera/1" {
		t.Fatalf("изменение результата Implements изменило таблицу: %q", got)
	}

	searchable := Searchable("camera")
	searchable[0] = "испорчено"
	if got := Searchable("camera")[0]; got != "identifier" {
		t.Fatalf("изменение результата Searchable изменило таблицу: %q", got)
	}
}

// Узел unalloc и другие виды без профилей: implements — пустой массив, а не null (схема TreeNode).
func TestImplementsWithoutProfilesIsEmptyArray(t *testing.T) {
	for _, kind := range []string{"unalloc", "нет такого"} {
		got, err := json.Marshal(Implements(kind))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "[]" {
			t.Errorf("Implements(%q) в JSON = %s, ожидали []", kind, got)
		}
	}
}

// TestSchemaPerUnitOnlyCamera — схему объекта объявляет только камера: параметры драйвера NGP (drv.*)
// пропускает patternProperties схемы вида; остальные виды своей схемы объекта не имеют.
func TestSchemaPerUnitOnlyCamera(t *testing.T) {
	var document struct {
		Items []struct {
			Kind          string `json:"kind"`
			SchemaPerUnit bool   `json:"schemaPerUnit"`
			Schema        struct {
				AdditionalProperties *bool                     `json:"additionalProperties"`
				PatternProperties    map[string]map[string]any `json:"patternProperties"`
			} `json:"schema"`
		} `json:"items"`
	}
	if err := json.Unmarshal(embeddedKinds, &document); err != nil {
		t.Fatal(err)
	}
	for _, item := range document.Items {
		if item.Kind == "camera" {
			if !item.SchemaPerUnit {
				t.Error("camera: нет schemaPerUnit")
			}
			if _, ok := item.Schema.PatternProperties[`^drv\.`]; !ok || item.Schema.AdditionalProperties == nil || *item.Schema.AdditionalProperties {
				t.Errorf("camera: patternProperties %v, additionalProperties %v", item.Schema.PatternProperties, item.Schema.AdditionalProperties)
			}
			continue
		}
		if item.SchemaPerUnit || item.Schema.PatternProperties != nil {
			t.Errorf("%s: schemaPerUnit %v, patternProperties %v", item.Kind, item.SchemaPerUnit, item.Schema.PatternProperties)
		}
	}
}
