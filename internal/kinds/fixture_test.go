package kinds

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"sort"
	"testing"
)

var fixtureKindOrder = []string{
	"domain",
	"server",
	"folder",
	"camera",
	"stream",
	"det",
	"storage",
	"archive.local",
	"volume",
	"eventsrc",
}

// План 1.3, раздел 2.3 (scripts/kinds-extract.py): вид объявляет только реализованное.
// Сняты команды runUnitAction без реализации; действия ruleOnly — шаги правил, они остаются.
var droppedActions = map[string][]string{
	// План 3.1, раздел 2.3: probe сервера объявлен; webcert — нет
	"server": {"webcert.set", "webcert.remove"},
	"camera": {"defaults", "readConfig"},
}

var droppedCapabilities = map[string][]string{
	"server": {"create"},
	// План 2.1, X9: источник кассы бакенд только читает
	"eventsrc": {"rename", "enable", "delete", "folders", "bulkSet"},
}

var fixtureUnsourcedProperties = map[string][]string{
	"camera": {
		"alarmKinds",
		"audioDeviceId",
		"configMode",
		"detectorOptions",
		"labels",
		"minDepthDays",
		"presetMax",
		"presets",
		"recordDetectorIds",
		"recordScheduleId",
		"rtspUrl",
		"templateId",
		"unitOptions",
	},
	"server": {
		"ip",
		"port",
		"role",
		"netmask",
		"gateway",
		"dns",
		"labels",
		"webServer",
	},
	"det": {
		"alarmKinds",
		"builtin",
		"labels",
		"params",
		"sensitivity",
		"stream",
		"template",
		"zone",
	},
	"storage": {
		"recordMode", "sizeBytes", "confirmShrinkBytes",
	},
	"archive.local": {
		"admits",
		"encrypted",
		"provider",
		"recordMode",
	},
	"volume": {
		"account",
		"bucket",
		"confirmShrinkBytes",
		"dir",
		"disk",
		"enabled",
		"endpoint",
		"file",
		"host",
		"keyId",
		"login",
		"mode",
		"path",
		"port",
		"proto",
		"region",
		"sizeBytes",
		"state",
		"style",
	},
	"stream": {
		"width",
		"height",
		"resOptions",
	},
}

type fixtureCatalog struct {
	Items    []fixtureKind    `json:"items"`
	Profiles []map[string]any `json:"profiles"`
}

type fixtureDocument struct {
	Kinds    []fixtureKind    `json:"kinds"`
	Profiles []map[string]any `json:"profiles"`
}

type fixtureKind struct {
	Kind          string          `json:"kind"`
	Label         map[string]any  `json:"label"`
	Implements    []string        `json:"implements"`
	Parents       []any           `json:"parents"`
	Children      []any           `json:"children"`
	CreateParents []any           `json:"createParents"`
	DynamicCreate json.RawMessage `json:"dynamicCreate"`
	Schema        struct {
		Properties map[string]json.RawMessage `json:"properties"`
	} `json:"schema"`
	Events       []fixtureID `json:"events"`
	Actions      []fixtureID `json:"actions"`
	Capabilities []string    `json:"capabilities"`
}

type fixtureID struct {
	ID string `json:"id"`
}

// newEvents — NEW_EVENTS генератора scripts/kinds-extract.py (план 3.3, X23).
var newEvents = map[string]bool{
	"camera/face.detected": true, "camera/plate.recognized": true, "server/license.ok": true, "det/det.triggered": true,
}

func TestKindsMatchFixture(t *testing.T) {
	catalog, fixture, _ := readKindsFixture(t)

	gotOrder := make([]string, 0, len(catalog.Items))
	for _, kind := range catalog.Items {
		gotOrder = append(gotOrder, kind.Kind)
	}
	if !slices.Equal(gotOrder, fixtureKindOrder) {
		t.Fatalf("порядок видов = %v; ожидалось %v", gotOrder, fixtureKindOrder)
	}

	fixtureByCode := make(map[string]fixtureKind, len(fixture.Kinds))
	for _, kind := range fixture.Kinds {
		fixtureByCode[kind.Kind] = kind
	}
	// storage отсутствует в one-domain: X5/X6 берут его описание из demo.json.
	demoData, err := os.ReadFile("../../../consolem/api/fixtures/demo.json")
	if err != nil {
		t.Fatal(err)
	}
	var demo fixtureDocument
	if err := json.Unmarshal(demoData, &demo); err != nil {
		t.Fatal(err)
	}
	for _, kind := range demo.Kinds {
		if kind.Kind == "storage" {
			fixtureByCode[kind.Kind] = kind
		}
	}
	gotByCode := make(map[string]fixtureKind, len(catalog.Items))
	for _, kind := range catalog.Items {
		gotByCode[kind.Kind] = kind
	}

	for _, code := range fixtureKindOrder {
		t.Run(code, func(t *testing.T) {
			got := gotByCode[code]
			want := fixtureByCode[code]

			if !reflect.DeepEqual(got.Label, want.Label) {
				t.Errorf("label = %v; ожидалось %v", got.Label, want.Label)
			}

			wantImplements := slices.Clone(want.Implements)
			implementsName := "implements"
			if code == "server" {
				implementsName = "правка ADR-006: у server нет vms.webserver/1"
				wantImplements = slices.DeleteFunc(wantImplements, func(profile string) bool {
					return profile == "vms.webserver/1"
				})
			}
			if code == "domain" {
				implementsName = "у domain нет vms.scenarios/1 и vms.relays/1: их путей бакенд не делает; план 3.1 — vms.discovery/1"
				wantImplements = slices.DeleteFunc(wantImplements, notOwnDomainProfile)
				wantImplements = slices.Insert(wantImplements, slices.Index(wantImplements, "core.domain/1")+1, "vms.discovery/1")
			}
			t.Run(implementsName, func(t *testing.T) {
				if !slices.Equal(got.Implements, wantImplements) {
					t.Errorf("implements = %v; ожидалось %v", got.Implements, wantImplements)
				}
			})

			propertiesName := "имена свойств"
			wantProperties := want.Schema.Properties
			if code == "archive.local" {
				propertiesName = "В-17: recordMode из профиля vms.archive/1 добавлен в archive.local"
				wantProperties = cloneProperties(wantProperties)
				for _, donor := range fixture.Kinds {
					if donor.Kind != "archive.edge" {
						continue
					}
					wantProperties["recordMode"] = donor.Schema.Properties["recordMode"]
				}
			}
			if code == "volume" {
				propertiesName = "план 1.3б и 2.1: writeStopped, attachExisting и шифрование тома из набора пина (NEW_PROPERTIES)"
				wantProperties = cloneProperties(wantProperties)
				for _, name := range []string{"writeStopped", "attachExisting", "encrypted", "encryptionKey"} {
					wantProperties[name] = got.Schema.Properties[name]
				}
			}
			if code == "camera" {
				propertiesName = "план 2.1: decimation и строки записи 1.3 из набора пина"
				wantProperties = cloneProperties(wantProperties)
				wantProperties["decimation"] = got.Schema.Properties["decimation"]
				wantProperties["extraArchives"] = got.Schema.Properties["extraArchives"]
			}
			if code == "server" {
				propertiesName = "план 3.1: свойства сервера 1.4 из набора пина (NEW_PROPERTIES)"
				wantProperties = cloneProperties(wantProperties)
				for _, name := range server14Properties {
					wantProperties[name] = got.Schema.Properties[name]
				}
			}
			t.Run(propertiesName, func(t *testing.T) {
				gotNames := propertyNames(got.Schema.Properties)
				wantNames := propertyNames(wantProperties)
				if !slices.Equal(gotNames, wantNames) {
					t.Errorf("свойства = %v; ожидалось %v", gotNames, wantNames)
				}
			})

			// План 3.3, X23: события справочника правил из набора пина (NEW_EVENTS) — сверяет TestNewFieldsFromPinFixture.
			gotEvents := slices.DeleteFunc(fixtureIDs(got.Events), func(id string) bool { return newEvents[code+"/"+id] })
			if !slices.Equal(gotEvents, fixtureIDs(want.Events)) {
				t.Errorf("events[].id = %v; ожидалось %v", gotEvents, fixtureIDs(want.Events))
			}
			t.Run("план 1.3, раздел 2.3: только реализованные команды и capabilities", func(t *testing.T) {
				wantActions := fixtureIDs(want.Actions)
				// План 2.1, X4: команды тома 1.6 и findVolumes хранилища — из набора пина (NEW_FIELDS)
				switch code {
				case "volume":
					wantActions = []string{"format", "generateKey"}
				case "archive.local":
					wantActions = []string{"findVolumes"}
				case "server":
					// План 3.1, раздел 2.3: команды сервера 1.4 из набора пина (NEW_FIELDS), clearLogs — В-119
					wantActions = []string{"probe", "program", "service", "setLogLevel"}
				}
				wantActions = slices.DeleteFunc(wantActions, func(id string) bool {
					return slices.Contains(droppedActions[code], id)
				})
				if gotActions := fixtureIDs(got.Actions); !slices.Equal(gotActions, wantActions) {
					t.Errorf("actions[].id = %v; ожидалось %v", gotActions, wantActions)
				}
				wantCaps := slices.DeleteFunc(slices.Clone(want.Capabilities), func(c string) bool {
					return slices.Contains(droppedCapabilities[code], c)
				})
				if code == "folder" {
					// План 1.3б: capabilities папки — из набора пина, с move (NEW_FIELDS)
					wantCaps = []string{"create", "rename", "move", "delete"}
				}
				if code == "volume" {
					// План 2.1, X4: удаление тома объявляет система (CAPABILITIES_ADD)
					wantCaps = append(wantCaps, "delete")
				}
				if !slices.Equal(got.Capabilities, wantCaps) {
					t.Errorf("capabilities = %v; ожидалось %v", got.Capabilities, wantCaps)
				}
			})

			t.Run("правка ADR-006: parents, children и createParents только видов 0.2", func(t *testing.T) {
				for _, relation := range []struct {
					name string
					got  []any
					want []any
				}{
					{name: "parents", got: got.Parents, want: want.Parents},
					{name: "children", got: got.Children, want: want.Children},
					{name: "createParents", got: got.CreateParents, want: want.CreateParents},
				} {
					wantRelations := onlyFixtureKinds(relation.want)
					if !reflect.DeepEqual(relation.got, wantRelations) {
						t.Errorf("%s = %v; ожидалось %v", relation.name, relation.got, wantRelations)
					}
				}
			})
		})
	}

	t.Run("правка ADR-006: у camera нет dynamicCreate", func(t *testing.T) {
		if gotByCode["camera"].DynamicCreate != nil {
			t.Errorf("dynamicCreate = %s; поле должно отсутствовать", gotByCode["camera"].DynamicCreate)
		}
	})

	t.Run("profiles: 19 профилей набора; план 1.3б, 2.1 и 3.1 — сервер 1.4, том 1.6, архив 1.2, камера 1.3, edge 1.3 (PROFILE_VERSIONS)", func(t *testing.T) {
		if len(catalog.Profiles) != 19 {
			t.Errorf("профилей = %d; ожидалось 19", len(catalog.Profiles))
		}
		raw, err := json.Marshal(fixture.Profiles)
		if err != nil {
			t.Fatal(err)
		}
		var want []map[string]any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		for _, profile := range want {
			switch profile["id"] {
			case "vms.server/1":
				// План 3.1, раздел 2.3: сервер 1.4 без os, журнальной статистики и сети 1.4
				profile["version"] = "1.4"
				props := profile["properties"].([]any)
				for _, name := range server14Properties {
					props = append(props, name)
				}
				profile["properties"] = props
				profile["status"] = []any{"class", "disks", "fingerprint", "gpu", "ownConfig", "telemetry"}
			case "vms.volume/1":
				// План 2.1, X4: том 1.6 без recordsFrom и recordsTo (В-104)
				profile["version"] = "1.6"
				profile["properties"] = []any{"account", "attachExisting", "bucket", "confirmShrinkBytes", "dir", "disk", "enabled",
					"encrypted", "encryptionKey", "endpoint", "file", "host", "keyId", "login", "mode", "password", "path", "port",
					"proto", "region", "secret", "sizeBytes", "state", "style", "writeStopped"}
				profile["status"] = []any{"incidentsAtRisk", "incidentsLost", "keyRequired", "shrinkPendingBytes", "usedPercent"}
			case "vms.archive/1":
				profile["version"] = "1.2"
			case "vms.camera/1":
				profile["version"] = "1.3"
				profile["properties"] = slices.Insert(profile["properties"].([]any), 6, "decimation")
				profile["status"] = slices.Insert(profile["status"].([]any), 2, "depthDays")
			case "vms.edge/1":
				profile["version"] = "1.3"
			case "vms.discovery/1":
				// Пин c7fa9de, П0-6: тело startDiscovery с serverId и category — профиль 1.1 (реализовано с 3.1)
				profile["version"] = "1.1"
			}
		}
		if !reflect.DeepEqual(catalog.Profiles, want) {
			t.Errorf("profiles отличаются от набора с правками PROFILE_VERSIONS")
		}
	})

	for _, code := range fixtureKindOrder {
		properties := fixtureUnsourcedProperties[code]
		if len(properties) == 0 {
			continue
		}
		t.Run("правка ADR-006: свойства без источника readOnly/"+code, func(t *testing.T) {
			kind := gotByCode[code]
			for _, name := range properties {
				if code == "camera" && name == "recordDetectorIds" {
					continue // План 1.2: свойство стало записываемым и хранится в SharedKV (В-48).
				}
				raw, ok := kind.Schema.Properties[name]
				if !ok {
					t.Errorf("свойства %q нет в схеме", name)
					continue
				}
				property := decodeFixtureProperty(t, raw)
				if !property.ReadOnly {
					t.Errorf("%s.readOnly = false; ожидалось true", name)
				}
			}
		})
	}

	t.Run("секреты writeOnly не изменены", func(t *testing.T) {
		for _, item := range []struct {
			kind string
			name string
		}{
			{kind: "camera", name: "password"},
			{kind: "volume", name: "password"},
			{kind: "volume", name: "secret"},
		} {
			property := decodeFixtureProperty(t, gotByCode[item.kind].Schema.Properties[item.name])
			if !property.WriteOnly || property.ReadOnly {
				t.Errorf("%s.%s: writeOnly = %v, readOnly = %v; ожидалось true, false", item.kind, item.name, property.WriteOnly, property.ReadOnly)
			}
		}
	})
}

func TestProfilePropertiesInSchema(t *testing.T) {
	catalog, _, _ := readKindsFixture(t)
	for _, profile := range catalog.Profiles {
		id, ok := profile["id"].(string)
		if !ok {
			t.Fatalf("профиль без строкового id: %v", profile)
		}
		var own []fixtureKind
		for _, kind := range catalog.Items {
			if slices.Contains(kind.Implements, id) {
				own = append(own, kind)
			}
		}
		if len(own) == 0 {
			continue
		}
		for _, name := range fixtureProfileProperties(t, profile) {
			found := false
			for _, kind := range own {
				if _, ok := kind.Schema.Properties[name]; ok {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("%s: свойства %q нет ни у одного реализующего вида", id, name)
			}
		}
	}
}

func TestKindRangesAsADR006(t *testing.T) {
	catalog, _, _ := readKindsFixture(t)
	byCode := make(map[string]fixtureKind, len(catalog.Items))
	for _, kind := range catalog.Items {
		byCode[kind.Kind] = kind
	}

	for _, tt := range []struct {
		kind string
		name string
		min  float64
		max  float64
	}{
		{kind: "camera", name: "port", min: 0, max: 65535},
		{kind: "camera", name: "retentionDays", min: 0, max: 10000},
		{kind: "camera", name: "preRecordSec", min: 0, max: 30},
		{kind: "camera", name: "lat", min: -90, max: 90},
		{kind: "camera", name: "lon", min: -180, max: 180},
		{kind: "camera", name: "azimuth", min: 0, max: 360},
	} {
		t.Run(tt.kind+"."+tt.name, func(t *testing.T) {
			raw, ok := byCode[tt.kind].Schema.Properties[tt.name]
			if !ok {
				t.Fatalf("свойства нет в схеме")
			}
			property := decodeFixtureProperty(t, raw)
			if property.Minimum == nil || *property.Minimum != tt.min {
				t.Errorf("minimum = %v; ожидалось %v", property.Minimum, tt.min)
			}
			if property.Maximum == nil || *property.Maximum != tt.max {
				t.Errorf("maximum = %v; ожидалось %v", property.Maximum, tt.max)
			}
		})
	}
}

type fixtureProperty struct {
	ReadOnly  bool     `json:"readOnly"`
	WriteOnly bool     `json:"writeOnly"`
	Minimum   *float64 `json:"minimum"`
	Maximum   *float64 `json:"maximum"`
}

func readKindsFixture(t *testing.T) (fixtureCatalog, fixtureDocument, int) {
	t.Helper()
	fixtureData := baseFixtureData(t)
	var fixture fixtureDocument
	if err := json.Unmarshal(fixtureData, &fixture); err != nil {
		t.Fatalf("разобрать набор consolem: %v", err)
	}

	data, err := os.ReadFile("data/kinds.json")
	if err != nil {
		t.Fatalf("прочитать kinds.json: %v", err)
	}
	var catalog fixtureCatalog
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatalf("разобрать kinds.json: %v", err)
	}
	return catalog, fixture, len(data)
}

func decodeFixtureProperty(t *testing.T, raw json.RawMessage) fixtureProperty {
	t.Helper()
	var property fixtureProperty
	if err := json.Unmarshal(raw, &property); err != nil {
		t.Fatalf("разобрать свойство: %v", err)
	}
	return property
}

func fixtureProfileProperties(t *testing.T, profile map[string]any) []string {
	t.Helper()
	raw, ok := profile["properties"].([]any)
	if !ok {
		t.Fatalf("у профиля %v нет массива properties", profile["id"])
	}
	properties := make([]string, 0, len(raw))
	for _, value := range raw {
		name, ok := value.(string)
		if !ok {
			t.Fatalf("у профиля %v свойство не строка: %v", profile["id"], value)
		}
		properties = append(properties, name)
	}
	return properties
}

func propertyNames(properties map[string]json.RawMessage) []string {
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func cloneProperties(properties map[string]json.RawMessage) map[string]json.RawMessage {
	clone := make(map[string]json.RawMessage, len(properties)+1)
	for name, property := range properties {
		clone[name] = property
	}
	return clone
}

func onlyFixtureKinds(relations []any) []any {
	if relations == nil {
		return nil
	}
	filtered := make([]any, 0, len(relations))
	for _, relation := range relations {
		if code, ok := relation.(string); ok && !slices.Contains(fixtureKindOrder, code) {
			continue
		}
		filtered = append(filtered, relation)
	}
	return filtered
}

func fixtureIDs(items []fixtureID) []string {
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

// server14Properties — свойства vms.server/1 1.4, которые объявляет 3.1 (план 3.1, раздел 2.3; В-118, В-119).
var server14Properties = []string{"version", "clientVersion", "driversPackVersion", "detectorPackVersion",
	"hostname", "state", "stateText", "logLevel"}

// notOwnDomainProfile — профили вида domain набора, пути которых бакенд не делает (контракт 0.29.0).
func notOwnDomainProfile(profile string) bool {
	return profile == "vms.scenarios/1" || profile == "vms.relays/1"
}
