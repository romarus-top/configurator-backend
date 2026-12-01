package httpapi

// Стражи волны Е3 после X6: EmbeddedStorage.0 попадает в GET /units как storage,
// но не меняет archiveId и extraArchives камеры и не поднимает её version. Подделка воспроизводит хранилище по
// стенду (Е1-1…Е1-7, docs/dev-notes/стенд-проверки-находки.md:403-419).

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/live"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

// edgeEnv — бакенд с живым индексом (как cmd/configurator/main.go) поверх поддельного NGP.
type edgeEnv struct {
	h       http.Handler
	st      *fakengp.Store
	conn    *ngp.Conn
	ctx     context.Context // с токеном root
	control string
	live    *live.Manager
	pubs    *recordingPublisher
}

// edgeFixturePatch задаёт всем камерам набора one-domain модель Virtual/Virtual: у неё есть
// embeddedStorageRef (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:338-359),
// и подделка заводит устройству EmbeddedStorage.0 (tests/fakengp/fixture.go, buildTree).
func edgeFixturePatch(t *testing.T) []byte {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(data.OneDomain, &document); err != nil {
		t.Fatal(err)
	}
	units := document["units"].([]any)
	for _, raw := range units {
		unit := raw.(map[string]any)
		if unit["kind"] != "camera" {
			continue
		}
		properties := unit["properties"].(map[string]any)
		properties["vendor"] = "Virtual"
		properties["model"] = "Virtual"
	}
	patch, err := json.Marshal(map[string]any{"units": units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

func newEdgeEnv(t *testing.T, fixturePatch []byte) *edgeEnv {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, fixturePatch)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: devPassword, EventHeartbeat: 200 * time.Millisecond})
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, a string) (net.Conn, error) { return dial(ctx, a) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	control := httptest.NewServer(server.ControlHandler())
	t.Cleanup(control.Close)
	session, err := conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	records := oprec.New()
	versions := unitver.New(unitver.Options{OpLookup: records})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	pubs := &recordingPublisher{}
	manager := live.New(live.Options{
		Instance: "edge", Source: conn, Store: cache, Publisher: pubs,
		Build: BuildIndex(conn, versions), Versions: versions, KV: conn,
		Refresh: RefreshCameras(conn, versions),
	})
	t.Cleanup(manager.Close)
	source := NewLiveIndexSource(cache, conn, versions, manager)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Publisher = pubs
	stepper.Source = source
	stepper.Sessions = sessions
	stepper.Records = records
	runner := &oprun.Runner{Instance: "edge", Sessions: sessions, KV: conn, Conn: conn,
		Records: records, Stepper: stepper, Publisher: pubs, OnDone: stepper.Forget}
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, IndexSource: source,
		Writer: &UnitWriter{NGP: conn, Versions: versions, Instance: "edge", Publisher: pubs, Operations: records},
		Operations: &OperationService{Records: records, Runner: runner, KV: conn, Source: source, Stepper: stepper,
			Catalog: kinds.Default()},
	})
	e := &edgeEnv{h: h, st: st, conn: conn, ctx: ngp.WithToken(t.Context(), session.Token),
		control: control.URL, live: manager, pubs: pubs}
	// Первое чтение строит индекс и открывает подписку.
	e.units(t)
	return e
}

type edgeUnit struct {
	UID        string         `json:"uid"`
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	ParentID   string         `json:"parentId"`
	Version    string         `json:"version"`
	Properties map[string]any `json:"properties"`
	Writable   []string       `json:"writable"`
	Status     map[string]any `json:"status"`
}

func (e *edgeEnv) units(t *testing.T) []edgeUnit {
	t.Helper()
	rec := doReq(e.h, http.MethodGet, "/units?limit=1000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /units: %d %s", rec.Code, rec.Body)
	}
	var page struct {
		Items []edgeUnit `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func (e *edgeEnv) unit(t *testing.T, uid string) edgeUnit {
	t.Helper()
	rec := doReq(e.h, http.MethodGet, "/units/"+uid, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /units/%s: %d %s", uid, rec.Code, rec.Body)
	}
	var unit edgeUnit
	if err := json.Unmarshal(rec.Body.Bytes(), &unit); err != nil {
		t.Fatal(err)
	}
	return unit
}

// layout — «uid kind parent» всех объектов: по нему сравниваем с набором без встроенных хранилищ.
func layout(units []edgeUnit) []string {
	out := make([]string, 0, len(units))
	for _, unit := range units {
		out = append(out, unit.UID+" "+unit.Kind+" "+unit.ParentID)
	}
	slices.Sort(out)
	return out
}

// assertArchiveLayout — archive.edge по-прежнему нет, а серверных архивов столько же, сколько без хранилищ.
func assertArchiveLayout(t *testing.T, units []edgeUnit, wantArchives int) {
	t.Helper()
	archives := 0
	for _, unit := range units {
		if unit.Kind == "archive.edge" {
			t.Errorf("server-wide хранилище в GET /units: %+v", unit)
		}
		if strings.HasPrefix(unit.Kind, "archive.") {
			archives++
		}
	}
	if archives != wantArchives {
		t.Errorf("архивов в GET /units %d, ожидали %d", archives, wantArchives)
	}
}

func layoutWithoutStorage(units []edgeUnit) []string {
	var out []edgeUnit
	for _, unit := range units {
		if unit.Kind != "storage" {
			out = append(out, unit)
		}
	}
	return layout(out)
}

func countStorage(units []edgeUnit) int {
	n := 0
	for _, unit := range units {
		if unit.Kind == "storage" {
			n++
		}
	}
	return n
}

func countArchives(units []edgeUnit) int {
	n := 0
	for _, unit := range units {
		if strings.HasPrefix(unit.Kind, "archive.") {
			n++
		}
	}
	return n
}

// cameraArchives — archiveId, extraArchives и version камеры.
func cameraArchives(unit edgeUnit) string {
	extra, _ := json.Marshal(unit.Properties["extraArchives"])
	return fmt.Sprintf("archiveId=%v extraArchives=%s version=%s", unit.Properties["archiveId"], extra, unit.Version)
}

func (e *edgeEnv) post(t *testing.T, path, body string) {
	t.Helper()
	resp, err := http.Post(e.control+path, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d", path, resp.StatusCode)
	}
}

// settle дожидается, пока наблюдатель разберёт всё, что пришло раньше: переименовывает камеру-метку
// через управление подделки и ждёт имя в GET /units/{id}. Наблюдатель разбирает события по порядку.
func (e *edgeEnv) settle(t *testing.T, markerAP string) {
	t.Helper()
	name := fmt.Sprintf("метка %d", time.Now().UnixNano())
	e.post(t, "/control/edit", `{"op":"rename","uid":"`+markerAP+`","name":"`+name+`"}`)
	deadline := time.Now().Add(5 * time.Second)
	for e.unit(t, extid.FromNGP(markerAP)).Name != name {
		if time.Now().After(deadline) {
			t.Fatal("метка не дошла до индекса за 5 с")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (e *edgeEnv) change(t *testing.T, req *configpb.ChangeConfigRequest) *configpb.ChangeConfigResponse {
	t.Helper()
	resp, err := e.conn.Config().ChangeConfig(e.ctx, req)
	if err != nil {
		t.Fatalf("ChangeConfig: %v", err)
	}
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig failed: %v", resp.GetFailed())
	}
	return resp
}

func edgeBool(id string, v bool) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueBool{ValueBool: v}}
}

func edgeInt(id string, v int32) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueInt32{ValueInt32: v}}
}

// edgeCameras — камера patchCamera (её хранилище правим) и другая камера с другим устройством (метка).
func edgeCameras(t *testing.T, st *fakengp.Store) (target, marker fakengp.Camera) {
	t.Helper()
	var found bool
	for _, camera := range st.Cameras {
		if extid.FromNGP(camera.VideoAP) == patchCamera {
			target, found = camera, true
		}
	}
	if !found {
		t.Fatalf("камеры %s нет в наборе", patchCamera)
	}
	for _, camera := range st.Cameras {
		if camera.DeviceUID != target.DeviceUID {
			return target, camera
		}
	}
	t.Fatal("нет камеры на другом устройстве")
	return
}

// Путь «снимок»: storage виден как объект X6, а остальной состав и архивы камеры не меняются.
func TestEdgeStorageSnapshotHasStorageObjects(t *testing.T) {
	plain := newEdgeEnv(t, nil)
	edge := newEdgeEnv(t, edgeFixturePatch(t))
	if len(edge.st.EmbeddedStorages) == 0 {
		t.Fatal("подделка не завела встроенных хранилищ")
	}
	want, got := plain.units(t), edge.units(t)
	if !slices.Equal(layoutWithoutStorage(got), layout(want)) {
		t.Fatalf("состав GET /units без storage с хранилищами:\n%s\nбез хранилищ:\n%s",
			strings.Join(layoutWithoutStorage(got), "\n"), strings.Join(layout(want), "\n"))
	}
	if countStorage(got) != len(edge.st.EmbeddedStorages) {
		t.Fatalf("storage в GET /units = %d, ожидали %d", countStorage(got), len(edge.st.EmbeddedStorages))
	}
	assertArchiveLayout(t, got, countArchives(want))
	for _, unit := range want {
		if unit.Kind != "camera" {
			continue
		}
		if a, b := cameraArchives(edge.unit(t, unit.UID)), cameraArchives(plain.unit(t, unit.UID)); a != b {
			// version здесь не сравниваем: эпохи версий у двух экземпляров разные.
			if strings.Split(a, " version=")[0] != strings.Split(b, " version=")[0] {
				t.Errorf("камера %s: с хранилищем %s, без %s", unit.UID, a, b)
			}
		}
	}
}

// Пути «события хранилища» и «точечное обновление устройства»: правки EmbeddedStorage.0 шлют
// ConfigChangedEvent пакета DeviceIpint, CameraChangedEvent камеры, ArchiveChangedEvent и
// ComponentChangedEvent по …/MultimediaStorage.0 (Е1-7). Storage удаляется и появляется, камера не меняется.
func TestEdgeStorageEventsKeepCamera(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	target, marker := edgeCameras(t, e.st)
	storageUID := target.DeviceUID + "/EmbeddedStorage.0"
	baseline := e.units(t)
	wantLayout, wantArchives := layout(baseline), countArchives(baseline)
	before := cameraArchives(e.unit(t, patchCamera))

	steps := []struct {
		name string
		req  *configpb.ChangeConfigRequest
	}{
		{"enabled=true", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
			Uid: storageUID, Type: "EmbeddedStorage", Properties: []*configpb.Property{edgeBool("enabled", true)}}}}},
		{"cacheDepth=30", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
			Uid: storageUID, Type: "EmbeddedStorage", Properties: []*configpb.Property{edgeInt("cacheDepth", 30)}}}}},
		{"enabled=false", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
			Uid: storageUID, Type: "EmbeddedStorage", Properties: []*configpb.Property{edgeBool("enabled", false)}}}}},
		{"removed", &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: storageUID, Type: "EmbeddedStorage"}}}},
		{"added", &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
			Uid: target.DeviceUID, Type: "DeviceIpint", Units: []*configpb.Unit{{Type: "EmbeddedStorage"}}}}}},
	}
	for _, step := range steps {
		e.change(t, step.req)
		e.settle(t, marker.VideoAP)
		units := e.units(t)
		if step.name == "removed" {
			if countStorage(units) != countStorage(baseline)-1 {
				t.Errorf("storage после removed: %d, ожидали %d", countStorage(units), countStorage(baseline)-1)
			}
		} else if got := layout(units); !slices.Equal(got, wantLayout) {
			t.Errorf("%s: состав GET /units изменился:\n%s", step.name, strings.Join(got, "\n"))
		}
		assertArchiveLayout(t, units, wantArchives)
		if after := cameraArchives(e.unit(t, patchCamera)); after != before {
			t.Errorf("%s: камера до %s, после %s", step.name, before, after)
		}
	}
	// Е3-1: события архива и компонента по точке встроенного архива не ведут к пересборке.
	if stats := e.live.Stats(); stats.Fallbacks != 0 || stats.Refreshed == 0 {
		t.Errorf("наблюдатель пересобирал индекс или не читал точечно: %+v", stats)
	}
}

// Путь «правка камеры»: PATCH пишет пакет устройства, в котором лежит хранилище.
func TestEdgeStoragePatchCamera(t *testing.T) {
	e := newEdgeEnv(t, edgeFixturePatch(t))
	target, marker := edgeCameras(t, e.st)
	baseline := e.units(t)
	before := e.unit(t, patchCamera)

	req := httptest.NewRequest(http.MethodPatch, "/units/"+patchCamera, strings.NewReader(`{"name":"Камера с хранилищем"}`))
	req.Header.Set("Content-Type", "application/merge-patch+json")
	req.Header.Set("If-Match", `"`+before.Version+`"`)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	e.settle(t, marker.VideoAP)
	units := e.units(t)
	if got := layout(units); !slices.Equal(got, layout(baseline)) {
		t.Errorf("состав GET /units после PATCH изменился:\n%s", strings.Join(got, "\n"))
	}
	assertArchiveLayout(t, units, countArchives(baseline))
	after := e.unit(t, patchCamera)
	if after.Name != "Камера с хранилищем" {
		t.Errorf("имя после PATCH %q", after.Name)
	}
	if strings.Split(cameraArchives(after), " version=")[0] != strings.Split(cameraArchives(before), " version=")[0] {
		t.Errorf("архивы камеры до %s, после %s", cameraArchives(before), cameraArchives(after))
	}
	// Хранилище не тронуто: правка камеры не пишет его свойства.
	resp, err := e.conn.Config().ListUnits(e.ctx, &configpb.ListUnitsRequest{
		UnitUids: []string{target.DeviceUID + "/EmbeddedStorage.0"}})
	if err != nil || len(resp.GetUnits()) != 1 {
		t.Fatalf("хранилище после PATCH: %v %v", resp, err)
	}
	for _, property := range resp.GetUnits()[0].GetProperties() {
		if property.GetId() == "enabled" && property.GetValueBool() {
			t.Errorf("PATCH камеры включил хранилище")
		}
	}
}

// Пути «удаление камеры» и «удаление устройства»: состав после удаления тот же, что у набора без хранилищ.
func TestEdgeStorageDeleteCameraAndDevice(t *testing.T) {
	plain := newEdgeEnv(t, nil)
	edge := newEdgeEnv(t, edgeFixturePatch(t))
	_, marker := edgeCameras(t, edge.st)
	_, plainMarker := edgeCameras(t, plain.st)
	for _, e := range []*edgeEnv{plain, edge} {
		version := e.unit(t, patchCamera).Version
		if rec := deleteWithVersion(e.h, patchCamera, version); rec.Code != http.StatusNoContent {
			t.Fatalf("DELETE камеры: %d %s", rec.Code, rec.Body)
		}
	}
	plain.settle(t, plainMarker.VideoAP)
	edge.settle(t, marker.VideoAP)
	want, got := plain.units(t), edge.units(t)
	if !slices.Equal(layoutWithoutStorage(got), layout(want)) {
		t.Fatalf("после DELETE камеры с хранилищами:\n%s\nбез:\n%s", strings.Join(layoutWithoutStorage(got), "\n"), strings.Join(layout(want), "\n"))
	}
	assertArchiveLayout(t, got, countArchives(want))

	// Устройство метки удаляем в NGP: события REMOVED пакета, архива и компонентов (Е1-7).
	var other fakengp.Camera
	for _, camera := range edge.st.Cameras {
		if camera.DeviceUID != marker.DeviceUID && extid.FromNGP(camera.VideoAP) != patchCamera {
			other = camera
			break
		}
	}
	if other.VideoAP == "" {
		t.Skip("в наборе нет третьего устройства для метки")
	}
	for _, pair := range []struct {
		e       *edgeEnv
		device  string
		settler string
	}{{plain, plainMarker.DeviceUID, other.VideoAP}, {edge, marker.DeviceUID, other.VideoAP}} {
		pair.e.change(t, &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: pair.device, Type: "DeviceIpint"}}})
		pair.e.settle(t, pair.settler)
	}
	if a, b := edge.live.Stats().Fallbacks, plain.live.Stats().Fallbacks; a != b {
		t.Errorf("пересборок с хранилищами %d, без %d (Е3-1)", a, b)
	}
	want, got = plain.units(t), edge.units(t)
	if !slices.Equal(layoutWithoutStorage(got), layout(want)) {
		t.Fatalf("после удаления устройства с хранилищами:\n%s\nбез:\n%s", strings.Join(layoutWithoutStorage(got), "\n"), strings.Join(layout(want), "\n"))
	}
	assertArchiveLayout(t, got, countArchives(want))
}
