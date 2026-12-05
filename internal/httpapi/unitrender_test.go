package httpapi

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
)

const (
	renderDomainUID   = "10000000-0000-4000-8000-000000000000"
	renderNodeUID     = "20000000-0000-4000-8000-000000000000"
	renderCameraUID   = "30000000-0000-4000-8000-000000000000"
	renderFolderUID   = "40000000-0000-4000-8000-000000000000"
	renderStorageUID  = "50000000-0000-4000-8000-000000000000"
	renderVolumeUID   = "60000000-0000-4000-8000-000000000000"
	renderDetectorUID = "70000000-0000-4000-8000-000000000000"
	renderDeviceUID   = "hosts/server/DeviceIpint.1"
	renderStreamAP    = "hosts/server/DeviceIpint.1/SourceEndpoint.video:0:0"
	// renderStreamUID — uid Streaming, выведенный из renderStreamAP без прочитанного канала (index, streamUIDFromAccessPoint).
	renderStreamUID = "hosts/server/DeviceIpint.1/VideoChannel.0/Streaming.0"
)

func renderTestEntries(t *testing.T) []index.Entry {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: renderDomainUID, Name: "Домен"},
		Nodes:   []index.Node{{UID: renderNodeUID, Name: "Сервер", Allocated: true}},
		Devices: []index.Device{{UID: renderDeviceUID, NodeUID: renderNodeUID, SecretsSet: map[string]bool{"password": true}}},
		Cameras: []index.Camera{{
			AccessPoint: renderCameraUID, DeviceID: renderDeviceUID, Name: "Камера",
			DisplayID: "1", IPAddress: "192.0.2.1", Port: 554, Vendor: "Axis", Model: "P3245",
			GroupIDs: []string{renderFolderUID}, Enabled: true,
			Streams: []index.Stream{{
				AccessPoint: renderStreamAP, DisplayName: "Основной", DisplayID: "main", FPS: 25, Number: 1,
				Properties: map[string]any{"resolution": "1920x1080", "videoCodec": "H.264"},
			}},
		}},
		Groups: []index.Group{{UID: renderFolderUID, Name: "Папка"}},
		Storages: []index.Storage{{
			UID: renderStorageUID, NodeUID: renderNodeUID, Name: "Архив", RetentionDays: 30, Storage: "local",
		}},
		Volumes:  []index.Volume{{UID: renderVolumeUID, StorageUID: renderStorageUID, Name: "Том"}},
		Bindings: []index.Binding{{StorageUID: renderStorageUID, CameraRef: renderCameraUID}},
		Detectors: []index.Detector{{
			UID: renderDetectorUID, Name: "Движение", CameraAP: renderCameraUID, Enabled: true,
		}},
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	entries := make([]index.Entry, 0, 7)
	for _, uid := range []string{
		renderDomainUID, renderNodeUID, renderFolderUID, renderCameraUID,
		renderDetectorUID, renderStorageUID, renderVolumeUID, extid.FromNGP(renderStreamUID),
	} {
		entry, err := idx.Get(uid)
		if err != nil {
			t.Fatalf("Get(%q) error = %v", uid, err)
		}
		entry.Properties["password"] = "не отдавать"
		entries = append(entries, entry)
	}
	return entries
}

func TestRenderKeysWithinSchema(t *testing.T) {
	data, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatalf("прочитать снимок OpenAPI: %v", err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string                   `json:"required"`
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("разобрать снимок OpenAPI: %v", err)
	}

	for _, entry := range renderTestEntries(t) {
		t.Run(entry.Kind, func(t *testing.T) {
			records := []struct {
				schema string
				body   map[string]any
			}{
				{schema: "Unit", body: renderUnit(entry)},
				{schema: "UnitBrief", body: renderBrief(entry)},
				{schema: "TreeNode", body: renderNode(entry, entry.ParentID, true)},
				{schema: "TreePathStep", body: renderStep(entry)},
			}
			for _, record := range records {
				schema := doc.Components.Schemas[record.schema]
				if len(schema.Properties) == 0 {
					t.Fatalf("в снимке нет схемы %s", record.schema)
				}
				for key := range record.body {
					if _, ok := schema.Properties[key]; !ok {
						t.Errorf("%s: лишний ключ %q", record.schema, key)
					}
				}
				for _, key := range schema.Required {
					if _, ok := record.body[key]; !ok {
						t.Errorf("%s: нет обязательного ключа %q", record.schema, key)
					}
				}
			}
		})
	}
}

func TestRenderUnitFiltersProperties(t *testing.T) {
	for _, entry := range renderTestEntries(t) {
		properties := renderUnit(entry)["properties"].(map[string]any)
		if _, ok := properties["password"]; ok {
			t.Errorf("%s: секретное свойство попало в Unit", entry.Kind)
		}
		for key := range entry.Properties {
			if key != "password" {
				if _, ok := properties[key]; !ok {
					t.Errorf("%s: разрешённое свойство %q потеряно", entry.Kind, key)
				}
			}
		}
	}
}

func TestRenderUnitSecrets(t *testing.T) {
	for _, entry := range renderTestEntries(t) {
		unit := renderUnit(entry)
		secrets, hasSecrets := unit["secrets"].(map[string]bool)
		if entry.Kind == "camera" {
			if !hasSecrets || !secrets["password"] || len(secrets) != 1 {
				t.Errorf("camera secrets = %#v, ожидали password", unit["secrets"])
			}
			continue
		}
		if _, ok := unit["secrets"]; ok {
			t.Errorf("%s: неожиданные secrets = %#v", entry.Kind, unit["secrets"])
		}
	}
}

func TestRenderBriefFieldsByKind(t *testing.T) {
	for _, entry := range renderTestEntries(t) {
		brief, hasBrief := renderBrief(entry)["brief"].(map[string]any)
		switch entry.Kind {
		case "camera", "det":
			if !hasBrief || brief["enabled"] != true {
				t.Errorf("%s: brief.enabled = %#v, ожидали true", entry.Kind, brief["enabled"])
			}
		default:
			if hasBrief {
				t.Errorf("%s: brief = %#v, ожидали отсутствие brief", entry.Kind, brief)
			}
		}
		if entry.Kind == "camera" || entry.Kind == "det" {
			if brief["serverId"] != renderNodeUID {
				t.Errorf("%s: brief.serverId = %#v, ожидали %q", entry.Kind, brief["serverId"], renderNodeUID)
			}
		} else if hasBrief {
			if _, ok := brief["serverId"]; ok {
				t.Errorf("%s: serverId не разрешён для этого вида", entry.Kind)
			}
		}
	}
}

func TestRenderBriefEnabledDefaultsTrue(t *testing.T) {
	entry := index.Entry{UID: "camera-1", Kind: "camera", Name: "Камера", Properties: map[string]any{}}
	brief := renderBrief(entry)["brief"].(map[string]any)
	if brief["enabled"] != true {
		t.Fatalf("brief.enabled = %#v, ожидали true", brief["enabled"])
	}
}

func TestRenderNullParentAndNodeDetails(t *testing.T) {
	entry := index.Entry{UID: "domain-1", Kind: "domain", Name: "Домен", Version: "v1", Properties: map[string]any{}}
	for name, body := range map[string]map[string]any{
		"Unit": renderUnit(entry), "UnitBrief": renderBrief(entry), "TreeNode": renderNode(entry, "", false),
	} {
		if parent, ok := body["parentId"]; !ok || parent != nil {
			t.Errorf("%s.parentId = %#v, %v; ожидали null", name, parent, ok)
		}
	}
	node := renderNode(entry, "", false)
	if node["hasChildren"] != false || !reflect.DeepEqual(node["implements"], []string{"core.domain/1", "vms.discovery/1"}) {
		t.Fatalf("TreeNode = %#v", node)
	}
	if !reflect.DeepEqual(node["unit"], renderBrief(entry)) {
		t.Errorf("TreeNode.unit отличается от UnitBrief")
	}
}

func TestRenderBriefCarriesSearchableProperties(t *testing.T) {
	entry := index.Entry{UID: "u1", Kind: "camera", Name: "Камера", Properties: map[string]any{"vendor": "Hikvision", "enabled": false}}
	brief, _ := renderBrief(entry)["brief"].(map[string]any)
	if brief["vendor"] != "Hikvision" || brief["enabled"] != false {
		t.Errorf("brief = %v, ожидали vendor и enabled=false", brief)
	}
}

func TestRenderServerHasEmptyDisks(t *testing.T) {
	unit := renderUnit(index.Entry{UID: "s1", Kind: "server", Name: "Сервер", Properties: map[string]any{"allocated": true}})
	status, _ := unit["status"].(map[string]any)
	observed, _ := status["observed"].(map[string]any)
	disks, ok := observed["disks"].([]any)
	if !ok || disks == nil {
		t.Fatalf("status.observed.disks = %#v, ожидали пустой массив: WebUI читает r.disks.map", observed["disks"])
	}
}

// Т1-2: диски сервера — корни узла из индекса; в properties они не попадают.
func TestRenderServerDisksFromRoots(t *testing.T) {
	snapshot := index.Snapshot{
		Domain: index.Domain{UID: "domain"},
		Nodes: []index.Node{{UID: "hosts/Node1", Name: "Node1", Allocated: true, Disks: []index.Disk{
			{Path: "/", Type: index.DiskDirectory},
			{Path: "/mnt/diskd", Type: index.DiskDirectory, SizeBytes: 2 << 30},
		}}},
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	var server index.Entry
	page, _ := idx.List(index.Filter{Kinds: []string{"server"}}, "", 10)
	for _, item := range page.Items {
		server = item.Entry
	}
	unit := renderUnit(server)
	observed := unit["status"].(map[string]any)["observed"].(map[string]any)
	want := []any{
		map[string]any{"disk": "/", "sizeBytes": uint64(0), "system": true},
		map[string]any{"disk": "/mnt/diskd", "sizeBytes": uint64(2 << 30), "system": false},
	}
	if !reflect.DeepEqual(observed["disks"], want) {
		t.Fatalf("disks = %#v", observed["disks"])
	}
	if _, leaked := unit["properties"].(map[string]any)["disks"]; leaked {
		t.Fatal("disks попали в properties")
	}
}

func TestRenderStatusLinkByKind(t *testing.T) {
	for _, test := range []struct {
		name       string
		kind       string
		link       string
		wantStatus bool
	}{
		{name: "камера online", kind: "camera", link: "online", wantStatus: true},
		{name: "камера unknown", kind: "camera", link: "unknown", wantStatus: true},
		{name: "сервер offline", kind: "server", link: "offline", wantStatus: true},
		{name: "папка без собственной связи", kind: "folder", link: "online"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := index.Entry{
				UID: "u1", Kind: test.kind, Name: "Объект", Status: index.Status{Link: test.link},
				Properties: map[string]any{"allocated": true},
			}
			for _, rendered := range []struct {
				name string
				body map[string]any
			}{
				{name: "Unit", body: renderUnit(entry)},
				{name: "UnitBrief", body: renderBrief(entry)},
			} {
				status, hasStatus := rendered.body["status"].(map[string]any)
				if hasStatus != test.wantStatus {
					t.Errorf("%s.status = %#v, присутствие %v; ожидали %v", rendered.name, rendered.body["status"], hasStatus, test.wantStatus)
					continue
				}
				if !test.wantStatus {
					continue
				}
				if status["link"] != test.link {
					t.Errorf("%s.status.link = %#v, ожидали %q", rendered.name, status["link"], test.link)
				}
				observed, _ := status["observed"].(map[string]any)
				for _, name := range []string{"fault", "licenseExceeded"} {
					if _, ok := observed[name]; ok {
						t.Errorf("%s.status.observed.%s не должен заполняться", rendered.name, name)
					}
				}
				if test.kind == "server" && rendered.name == "Unit" {
					if _, ok := observed["disks"].([]any); !ok {
						t.Errorf("Unit сервера потерял status.observed.disks: %#v", observed["disks"])
					}
				}
			}
		})
	}
}

// Unit.writable — поля камеры 1.1–1.3а, имя детектора, name/res/fps потока и writeStopped тома.
func TestRenderUnitWritable(t *testing.T) {
	for _, entry := range renderTestEntries(t) {
		got, ok := renderUnit(entry)["writable"].([]string)
		if !ok {
			t.Errorf("%s: writable = %#v, ожидали []string", entry.Kind, renderUnit(entry)["writable"])
			continue
		}
		want := []string{}
		if entry.Kind == "camera" {
			want = []string{"name", "short", "identifier", "login", "password", "recordDetectorIds", "res", "fps", "stream", "privacyMasks", "archiveId", "recordMode", "replicaFrom", "extraArchives", "preRecordSec", "retentionDays", "decimation"}
		}
		if entry.Kind == "stream" {
			want = []string{"name", "res", "fps"}
		}
		if entry.Kind == "det" || entry.Kind == "domain" {
			want = []string{"name"}
		}
		if entry.Kind == "volume" {
			want = []string{"writeStopped", "encrypted", "encryptionKey"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: writable = %v, ожидали %v", entry.Kind, got, want)
		}
	}
}
