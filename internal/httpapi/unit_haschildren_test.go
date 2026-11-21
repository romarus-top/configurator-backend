package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Unit.hasChildren — есть ли видимый ребёнок хоть в одной объявленной раскладке; потоки
// скрыты раскладкой и детьми не считаются (../consolem/api/BACKEND.md:345, :379-382 на 564ba43;
// docs/dev-notes/контракт-1.3а.md, раздел 2). Строка api-units.js:1089 на срезе SKIP,
// поэтому случаи проверяет этот тест (план 1.3а, Р-1).
const (
	hcFreeNodeUID     = "21000000-0000-4000-8000-000000000000"
	hcStreamsCamUID   = "31000000-0000-4000-8000-000000000000"
	hcNoServerCamUID  = "32000000-0000-4000-8000-000000000000"
	hcStreamsDevUID   = "hosts/server/DeviceIpint.2"
	hcStreamsCamAP    = "hosts/server/DeviceIpint.2/SourceEndpoint.video:0:0"
	hcNoServerDevUID  = "hosts/gone/DeviceIpint.3"
	hcStreamsStreamID = "hosts/server/DeviceIpint.2/VideoChannel.0/Streaming.0"
)

func hasChildrenTestIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: renderDomainUID, Name: "Домен"},
		Nodes: []index.Node{
			{UID: renderNodeUID, Name: "Сервер", Allocated: true},
			{UID: hcFreeNodeUID, Name: "Свободный сервер"},
		},
		Devices: []index.Device{
			{UID: renderDeviceUID, NodeUID: renderNodeUID},
			{UID: hcStreamsDevUID, NodeUID: renderNodeUID},
		},
		Cameras: []index.Camera{
			{
				AccessPoint: renderCameraUID, DeviceID: renderDeviceUID, Name: "С детектором",
				GroupIDs: []string{renderFolderUID}, Enabled: true,
			},
			{
				AccessPoint: hcStreamsCamUID, DeviceID: hcStreamsDevUID, Name: "Только потоки", Enabled: true,
				Streams: []index.Stream{{AccessPoint: hcStreamsCamAP, DisplayName: "Основной", Number: 1}},
			},
			// Камера без узла: так поддельный NGP строит камеру после fixturePatch без serverId
			// (tests/fakengp/fixture.go:357-360), строка api-pages.js:211.
			{AccessPoint: hcNoServerCamUID, DeviceID: hcNoServerDevUID, Name: "Без сервера", Enabled: true},
		},
		Groups: []index.Group{
			{UID: renderFolderUID, Name: "Папка"},
			{UID: emptyFolderUID, Name: "Пустая папка"},
		},
		Storages: []index.Storage{{UID: renderStorageUID, NodeUID: renderNodeUID, Name: "Архив", Storage: "local"}},
		Volumes:  []index.Volume{{UID: renderVolumeUID, StorageUID: renderStorageUID, Name: "Том"}},
		Detectors: []index.Detector{{
			UID: renderDetectorUID, Name: "Движение", CameraAP: renderCameraUID, Enabled: true,
		}},
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	return idx
}

var hasChildrenWant = map[string]bool{
	renderDomainUID:                  true,  // область: всегда (server.js:2840 на 564ba43, isArea)
	renderNodeUID:                    true,  // камеры в servers
	hcFreeNodeUID:                    false, // свободный сервер без камер: правило TreeNode в Unit не переносится
	renderFolderUID:                  true,  // член папки
	emptyFolderUID:                   false,
	renderCameraUID:                  true,  // детектор в detectors и folders
	hcStreamsCamUID:                  false, // только потоки — скрыты раскладкой
	hcNoServerCamUID:                 false,
	renderDetectorUID:                false,
	renderStorageUID:                 true, // том в archives
	renderVolumeUID:                  false,
	extid.FromNGP(hcStreamsStreamID): false,
}

func TestListUnitsHasChildren(t *testing.T) {
	h := listUnits(staticIndexSource{idx: hasChildrenTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/units?limit=1000")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "listUnits")
	items, _ := body["items"].([]any)
	seen := map[string]bool{}
	for _, raw := range items {
		unit := raw.(map[string]any)
		uid, _ := unit["uid"].(string)
		want, known := hasChildrenWant[uid]
		if !known {
			continue
		}
		seen[uid] = true
		got, ok := unit["hasChildren"].(bool)
		if !ok || got != want {
			t.Errorf("%s (%v): hasChildren = %#v, ожидали %v", unit["name"], unit["kind"], unit["hasChildren"], want)
		}
	}
	for uid := range hasChildrenWant {
		if !seen[uid] {
			t.Errorf("%s нет в GET /units", uid)
		}
	}
}

func TestGetUnitHasChildren(t *testing.T) {
	idx := hasChildrenTestIndex(t)
	h := getUnit(staticIndexSource{idx: idx}, stubSessions{}, nil, nil)
	for uid, want := range hasChildrenWant {
		req := httptest.NewRequest(http.MethodGet, "/units/"+uid, nil)
		req.SetPathValue("uid", uid)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", uid, rr.Code, rr.Body.String())
		}
		unit := decodeHandlerResponse(t, rr, "getUnit")
		if got, ok := unit["hasChildren"].(bool); !ok || got != want {
			t.Errorf("%s: hasChildren = %#v, ожидали %v", uid, unit["hasChildren"], want)
		}
	}
}

// Камера без узла не получает properties.serverId: строка api-pages.js:211 после fixturePatch
// ждёт, что serverId пропадёт, и hasChildren: false.
func TestGetUnitCameraWithoutServer(t *testing.T) {
	h := getUnit(staticIndexSource{idx: hasChildrenTestIndex(t)}, stubSessions{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/units/"+hcNoServerCamUID, nil)
	req.SetPathValue("uid", hcNoServerCamUID)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	unit := decodeHandlerResponse(t, rr, "getUnit")
	props, _ := unit["properties"].(map[string]any)
	if v, ok := props["serverId"]; ok {
		t.Errorf("properties.serverId = %#v, ожидали отсутствие поля", v)
	}
	if unit["hasChildren"] != false {
		t.Errorf("hasChildren = %#v, ожидали false", unit["hasChildren"])
	}
}

func TestPatchResponseHasChildren(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	got, version := e.get(t, patchCamera)
	want, ok := got["hasChildren"].(bool)
	if !ok {
		t.Fatalf("GET: hasChildren = %#v, ожидали boolean", got["hasChildren"])
	}
	rec := e.patch(patchCamera, version, `{"name":"Новое имя"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	var unit map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &unit)
	if unit["hasChildren"] != want {
		t.Errorf("PATCH: hasChildren = %#v, ожидали %v как у GET", unit["hasChildren"], want)
	}
}
