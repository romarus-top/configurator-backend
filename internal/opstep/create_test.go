package opstep_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitid"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

type stepSessions struct{ ctx context.Context }

func (s stepSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(s.ctx, ngp.Session{Login: "root"})
}

var operationSequence atomic.Int64

func parentRef(index int) *int { return &index }

func rowNumber(index int) *int { return &index }

func createRootItem(t *testing.T, kind string, properties map[string]any) oprec.Item {
	t.Helper()
	return oprec.Item{Index: 0, TargetID: stepServer, Action: "createUnit", Req: rawStep(t, map[string]any{
		"kind": kind, "properties": properties,
	})}
}

func cameraProperties(identifier string) map[string]any {
	return map[string]any{
		"vendor": "ACME", "model": "Camera1", "identifier": identifier,
		"ip": "192.0.2.150", "port": 80, "enabled": true,
		"login": "operator", "password": "camera-secret",
	}
}

func newOperationRunner(t *testing.T, e *stepEnv, items []oprec.Item, resolve time.Duration) (oprec.Op, *oprun.Runner) {
	id := fmt.Sprintf("op-create-%d", operationSequence.Add(1))
	grouped := false
	for _, item := range items {
		grouped = grouped || item.ParentRef != nil
	}
	for i := range items {
		if grouped && items[i].Row == nil {
			items[i].Row = rowNumber(0)
		}
		items[i].Index = i
		if items[i].State == "" {
			items[i].State = "wait"
		}
	}
	op := oprec.Op{V: 1, ID: id, Actor: "root", CreatedAt: time.Now(), Items: items}
	records := oprec.New()
	_, created, err := records.Create(e.ctx, e.conn, op, oprec.Idem{Key: "idem-" + id, BodyHash: "body"}, nil, "instance-create")
	if err != nil {
		t.Fatal(err)
	}
	runner := &oprun.Runner{
		Instance: "instance-create", Sessions: stepSessions{ctx: e.ctx}, KV: e.conn, Conn: e.conn,
		Records: records, Stepper: e.stepper(resolve),
		Options: oprun.Options{Lease: 2 * time.Second, Renew: 20 * time.Millisecond, Skew: 50 * time.Millisecond, Call: 500 * time.Millisecond, Resolve: resolve},
	}
	return *created, runner
}

func runCreation(t *testing.T, e *stepEnv, items []oprec.Item) oprec.Op {
	t.Helper()
	op, runner := newOperationRunner(t, e, items, 80*time.Millisecond)
	final, err := runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Runner.Run: %v", err)
	}
	return final
}

func postStepControl(t *testing.T, e *stepEnv, path, body string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("POST %s: %d %s", path, recorder.Code, recorder.Body)
	}
}

func TestCreateCameraThreeCalls(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	root.Req = rawStep(t, map[string]any{"kind": "camera", "name": "Новая камера", "properties": cameraProperties("")})
	root.Row = rowNumber(0)
	folders := stepItem(t, "folders", []string{"40000002-0000-4000-8000-000000000000"})
	folders.TargetID = stepServer
	folders.ParentRef = parentRef(0)
	detector := createStep(t, "Дочерний детектор")
	detector.TargetID = stepServer
	detector.ParentRef = parentRef(0)
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{root, folders, detector})
	for i, item := range final.Items {
		if item.State != "ok" {
			t.Fatalf("item %d = %+v", i, item)
		}
	}
	if final.Items[0].CreatedID == nil || final.Items[2].CreatedID == nil {
		t.Fatalf("createdId missing: %+v", final.Items)
	}
	calls := e.server.Calls()
	if got := calls[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 2 {
		t.Fatalf("ChangeConfig = %d, want device and detector = 2", got)
	}
	if got := calls[groupspb.GroupManager_SetObjectsMembership_FullMethodName]; got != 1 {
		t.Fatalf("SetObjectsMembership = %d, want 1", got)
	}
}

func TestCreateCameraWithStreamAndDefaultName(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	stream := stepItem(t, "createUnit", map[string]any{"kind": "stream", "properties": map[string]any{"streaming_id": 1}})
	stream.TargetID = stepServer
	stream.ParentRef = parentRef(0)
	final := runCreation(t, e, []oprec.Item{root, stream})
	if final.Items[0].State != "ok" || final.Items[1].State != "ok" || final.Items[1].CreatedID == nil {
		t.Fatalf("stream creation = %+v", final.Items)
	}
	devices, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer}, 5)
	if err != nil || len(devices) != 1 {
		t.Fatalf("read node: units=%v err=%v", devices, err)
	}
	rawKind, ok := kinds.Default().Kind("camera")
	if !ok {
		t.Fatal("camera kind missing from catalog")
	}
	var kindDoc struct {
		Label struct {
			Text string `json:"text"`
		} `json:"label"`
	}
	if err := json.Unmarshal(rawKind, &kindDoc); err != nil {
		t.Fatal(err)
	}
	wantName := kindDoc.Label.Text + " 79"
	found := false
	for _, device := range devices[0].Children {
		if device.Properties["vendor"] == "ACME" {
			found = device.DisplayName == wantName
			full, _, _, readErr := e.conn.ListUnitsStream(e.ctx, []string{device.UID}, 5)
			if readErr != nil || len(full) != 1 || len(full[0].Children) != 1 {
				t.Fatalf("camera channel = %v, err=%v", full, readErr)
			}
			channel, _, _, readErr := e.conn.ListUnitsStream(e.ctx, []string{full[0].Children[0].UID}, 5)
			if readErr != nil || len(channel) != 1 || len(channel[0].Children) != 2 {
				t.Fatalf("camera streams = %v, err=%v", channel, readErr)
			}
		}
	}
	if !found {
		t.Fatalf("default camera name is not %q: %v", wantName, devices[0].Children)
	}
}

func TestCreateCompensateOnDetectorFail(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	detector := createStep(t, "Отказный детектор")
	detector.TargetID = stepServer
	detector.ParentRef = parentRef(0)
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":2}`)
	final := runCreation(t, e, []oprec.Item{root, detector})
	if final.Items[0].State != "ok" || final.Items[1].State != "fail" {
		t.Fatalf("group result = %+v", final.Items)
	}
	if len(final.Items) != 3 || final.Items[2].Action != "removed" || final.Items[2].State != "ok" {
		t.Fatalf("compensation = %+v", final.Items)
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 3 {
		t.Fatalf("ChangeConfig = %d, want create, failed detector, remove = 3", got)
	}
	assertDeviceDisplayIDAbsent(t, e, "79")
	assertRemovedErasing(t, e.server.Removals(), "DeviceIpint", false)
}

func TestCreateStorageCompensateOnVolumeFail(t *testing.T) {
	e := newStepEnv(t)
	storage := createRootItem(t, "archive.local", map[string]any{"color": "compensate-storage", "storage": "block", "retentionDays": 30})
	volume := stepItem(t, "createUnit", map[string]any{"kind": "volume", "properties": map[string]any{
		"disk": "/var/lib/ngp/compensate.afs", "sizeBytes": 1 << 30, "mode": "part",
	}})
	volume.TargetID = stepServer
	volume.ParentRef = parentRef(0)
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":2}`)
	final := runCreation(t, e, []oprec.Item{storage, volume})
	if final.Items[0].State != "ok" || final.Items[1].State != "fail" || len(final.Items) != 3 || final.Items[2].State != "ok" {
		t.Fatalf("storage compensation = %+v", final.Items)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer + "/MultimediaStorage.compensate-storage"}, 0)
	if err != nil || len(units) != 0 {
		t.Fatalf("compensated storage still exists: units=%v err=%v", units, err)
	}
	// Р3-2: откат созданного хранилища стирает данные томов — иначе каталог тома остаётся
	// размеченным и новый том на нём NGP не форматирует (FileStorageVolumeOps.cpp:413-414).
	assertRemovedErasing(t, e.server.Removals(), "MultimediaStorage", true)
}

// Р3-4: откат object-хранилища с двумя созданными томами — сначала тома, потом хранилище.
// Одним удалением хранилища с erase_volume_data NGP такое не удаляет (ArchiveConfigurator.cpp:1205-1210).
func TestCreateObjectStorageWithTwoVolumesCompensates(t *testing.T) {
	e := newStepEnv(t)
	storage := createRootItem(t, "archive.local", map[string]any{"color": "compensate-object", "storage": "object", "retentionDays": 30})
	items := []oprec.Item{storage}
	for _, dir := range []string{"/mnt/diskd/A", "/mnt/diske/B", "/mnt/diskf/C"} {
		volume := stepItem(t, "createUnit", map[string]any{"kind": "volume", "properties": map[string]any{
			"disk": dir, "dir": dir, "sizeBytes": 1 << 30, "mode": "dir",
		}})
		volume.TargetID = stepServer
		volume.ParentRef = parentRef(0)
		items = append(items, volume)
	}
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":4}`)
	final := runCreation(t, e, items)
	if final.Items[0].State != "ok" || final.Items[1].State != "ok" || final.Items[2].State != "ok" || final.Items[3].State != "fail" {
		t.Fatalf("creation = %+v", final.Items)
	}
	if len(final.Items) != 5 || final.Items[4].Action != "removed" || final.Items[4].State != "ok" {
		t.Fatalf("compensation = %+v", final.Items)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer + "/MultimediaStorage.compensate-object"}, 0)
	if err != nil || len(units) != 0 {
		t.Fatalf("compensated storage still exists: units=%v err=%v", units, err)
	}
	assertRemovedErasing(t, e.server.Removals(), "ArchiveVolume", true)
	assertRemovedErasing(t, e.server.Removals(), "MultimediaStorage", true)
}

// assertRemovedErasing проверяет, что каждое удаление объекта типа unitType несёт remove_file и
// erase_volume_data (want) или не несёт их (!want).
func assertRemovedErasing(t *testing.T, removals []fakengp.Removal, unitType string, want bool) {
	t.Helper()
	seen := false
	for _, removal := range removals {
		if removal.Type != unitType {
			continue
		}
		seen = true
		if removal.Props["remove_file"] != want || removal.Props["erase_volume_data"] != want {
			t.Errorf("удаление %s %s: свойства %v, стирание данных — %v", unitType, removal.UID, removal.Props, want)
		}
	}
	if !seen {
		t.Errorf("нет удаления %s: %+v", unitType, removals)
	}
}

// Сроки тестов неизвестного исхода. ChangeConfig удержан после применения и истекает по Call; Resolve
// ищет созданный объект один раз, в срок, тем же Call. При Call = 30 мс чтение узла под -race и нагрузкой
// не успевало, и поиск кончался unknownOutcome (5 из 360 прогонов на одном процессоре). Запас — в несколько раз.
const (
	unknownOutcomeCall    = 200 * time.Millisecond
	unknownOutcomeResolve = 400 * time.Millisecond
)

func TestCreateUnknownOutcomeFindsByDisplayID(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	postStepControl(t, e, "/control/hold-change", `{"on":true,"after":true}`)
	op, runner := newOperationRunner(t, e, []oprec.Item{root}, unknownOutcomeResolve)
	runner.Options.Call = unknownOutcomeCall
	result := make(chan struct {
		op  oprec.Op
		err error
	}, 1)
	go func() {
		final, err := runner.Run(context.Background(), op)
		result <- struct {
			op  oprec.Op
			err error
		}{final, err}
	}()
	e.waitHold(t)
	time.Sleep(unknownOutcomeResolve)
	postStepControl(t, e, "/control/hold-change", `{"on":false}`)
	got := <-result
	if got.err != nil || got.op.Items[0].State != "ok" || got.op.Items[0].CreatedID == nil {
		t.Fatalf("unknown outcome = op %+v, err %v", got.op, got.err)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 1 {
		t.Fatalf("added repeated after unknown outcome: %d calls", calls)
	}
}

func TestCreateStorageUnknownOutcomeFindsByColor(t *testing.T) {
	e := newStepEnv(t)
	storage := createRootItem(t, "archive.local", map[string]any{"storage": "block"})
	postStepControl(t, e, "/control/hold-change", `{"on":true,"after":true}`)
	op, runner := newOperationRunner(t, e, []oprec.Item{storage}, unknownOutcomeResolve)
	runner.Options.Call = unknownOutcomeCall
	result := make(chan struct {
		op  oprec.Op
		err error
	}, 1)
	go func() {
		final, err := runner.Run(context.Background(), op)
		result <- struct {
			op  oprec.Op
			err error
		}{final, err}
	}()
	e.waitHold(t)
	time.Sleep(unknownOutcomeResolve)
	postStepControl(t, e, "/control/hold-change", `{"on":false}`)
	got := <-result
	if got.err != nil || got.op.Items[0].State != "ok" || got.op.Items[0].CreatedID == nil {
		t.Fatalf("storage unknown outcome = op %+v, err %v", got.op, got.err)
	}
	wantID := extid.FromNGP("hosts/" + stepServer + "/MultimediaStorage.archive-" + got.op.ID + "-0")
	if *got.op.Items[0].CreatedID != wantID {
		t.Fatalf("resolved storage id = %q, want generated color id %q", *got.op.Items[0].CreatedID, wantID)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 1 {
		t.Fatalf("storage added repeated: %d calls", calls)
	}
}

// З3-2 (решение владельца 2026-11-30): выключенную камеру NGP создаёт без лицензии — её берёт запуск
// драйвера (../ngp.axxon/mmss/DeviceIpint_3/DeviceIpintApp.cpp:127-160; стенд — stand_z3_lic.out.txt:6),
// поэтому шаг её лицензию не проверяет.
func TestCreateDisabledCameraSkipsLicense(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/license-limit", `{"service":"DeviceIpint","limit":0}`)
	e.server.ResetCalls()
	props := cameraProperties("")
	props["enabled"] = false
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", props)})
	if item := final.Items[0]; item.State != "ok" || item.CreatedID == nil {
		t.Fatalf("выключенная камера при пределе 0 = %+v", item)
	}
	if got := e.server.Calls()[licensepb.LicenseService_IsPossibleToLaunch_FullMethodName]; got != 0 {
		t.Fatalf("лицензия выключенной камеры проверена: %d вызовов", got)
	}
}

// З3-2: при неработающей службе лицензий NGP отвечает is_possible=false с кодом INACTIVE
// (docs/dev-notes/работа/stand_z3_licread.out.txt:7-10). Это не исчерпание: пользователь не исправит
// его удалением камер, поэтому шаг отвечает UPSTREAM_UNAVAILABLE, а не LICENSE_EXCEEDED.
func TestCreateLicenseInactiveUpstreamUnavailable(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/license-limit", `{"inactive":true}`)
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(""))})
	item := final.Items[0]
	if item.State != "fail" || item.Code == nil || *item.Code != "UPSTREAM_UNAVAILABLE" {
		t.Fatalf("служба лицензий не работает: %+v", item)
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("камера создана при неработающей службе лицензий: %d вызовов", got)
	}
}

func TestCreateLicenseExceededNoCall(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/license-limit", `{"service":"DeviceIpint","limit":0}`)
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(""))})
	item := final.Items[0]
	if item.State != "fail" || item.Code == nil || *item.Code != "LICENSE_EXCEEDED" {
		t.Fatalf("license result = %+v", item)
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("camera created despite license limit: %d calls", got)
	}
}

func TestCreateIdentifierReserveConflictTakesNext(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := unitid.Reserve(e.ctx, e.conn, n, "op/other"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unitid.Release(e.ctx, e.conn, n, "op/other") })
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(""))})
	if final.Items[0].State != "ok" {
		t.Fatalf("create = %+v", final.Items[0])
	}
	assertDeviceDisplayIDAbsent(t, e, strconv.Itoa(n))
	if !deviceDisplayIDExists(t, e, strconv.Itoa(n+1)) {
		t.Fatalf("next free identifier %d not created", n+1)
	}
}

func TestCreateReleasesReserveAfterGroup(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	root := createRootItem(t, "camera", cameraProperties(""))
	detector := createStep(t, "После резерва")
	detector.TargetID = stepServer
	detector.ParentRef = parentRef(0)
	final := runCreation(t, e, []oprec.Item{root, detector})
	if final.Items[0].State != "ok" || final.Items[1].State != "ok" {
		t.Fatalf("group = %+v", final.Items)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Key == unitid.Key(n) && record.Revision != "" {
			t.Fatalf("reservation %s remains: %+v", unitid.Key(n), record)
		}
	}
}

func TestCreateIdentifierTakenNoCall(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := unitid.Reserve(e.ctx, e.conn, n, "op/other"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unitid.Release(e.ctx, e.conn, n, "op/other") })
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(strconv.Itoa(n)))})
	item := final.Items[0]
	if item.State != "fail" || item.Code == nil || *item.Code != "IDENTIFIER_TAKEN" || item.Params["field"] != "/properties/identifier" {
		t.Fatalf("identifier result = %+v", item)
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("taken identifier reached NGP: %d calls", got)
	}
}

func TestCreateFolderUnknownOutcomeReadsGroups(t *testing.T) {
	e := newStepEnv(t)
	folder := stepItem(t, "createUnit", map[string]any{"kind": "folder", "name": "Папка неизвестного исхода", "properties": map[string]any{}})
	folder.TargetID = stepCamera
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeGroups","n":1,"after":true}`)
	final := runCreation(t, e, []oprec.Item{folder})
	if final.Items[0].State != "ok" || final.Items[0].CreatedID == nil {
		t.Fatalf("folder unknown outcome = %+v", final.Items[0])
	}
	groups, err := e.conn.ListGroups(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, group := range groups {
		if group.UID == *final.Items[0].CreatedID && group.Name == "Папка неизвестного исхода" {
			found = true
		}
	}
	if !found {
		t.Fatalf("created folder not found: %v", groups)
	}
	if got := e.server.Calls()[groupspb.GroupManager_ChangeGroups_FullMethodName]; got != 1 {
		t.Fatalf("ChangeGroups repeated with same GUID: %d calls", got)
	}
}

func TestRevertCreatedCameraCascade(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	detector := createStep(t, "Откат вместе с камерой")
	detector.TargetID = stepServer
	detector.ParentRef = parentRef(0)
	created := runCreation(t, e, []oprec.Item{root, detector})
	if created.Items[0].State != "ok" || created.Items[1].State != "ok" {
		t.Fatalf("create = %+v", created.Items)
	}
	item := created.Items[0]
	op := stepOp(item)
	op.RevertOf = &created.ID
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, op, item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if result.Unknown {
		t.Fatal("created root revert has unknown outcome")
	}
	assertDeviceDisplayIDAbsent(t, e, "23")
}

func assertDeviceDisplayIDAbsent(t *testing.T, e *stepEnv, id string) {
	t.Helper()
	if deviceDisplayIDExists(t, e, id) {
		t.Fatalf("device with display_id %s still exists", id)
	}
}

func deviceDisplayIDExists(t *testing.T, e *stepEnv, id string) bool {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("read node: units=%v err=%v", units, err)
	}
	for _, device := range units[0].Children {
		if device.Type == "DeviceIpint" && device.Properties["display_id"] == id {
			return true
		}
	}
	return false
}

// createdId камеры — её внешний uid (от точки доступа видеоканала, как в индексе, build.go:232),
// а не uid DeviceIpint: его показывают GET /operations и ответ POST /units.
func TestCreateCameraCreatedIDIsCameraUID(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	final := runCreation(t, e, []oprec.Item{root})
	if final.Items[0].State != "ok" || final.Items[0].CreatedID == nil {
		t.Fatalf("camera creation = %+v", final.Items)
	}
	nodes, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer}, 5)
	if err != nil {
		t.Fatal(err)
	}
	cameraIDs := map[string]bool{}
	for _, node := range nodes {
		for _, device := range node.Children {
			if device.Type != "DeviceIpint" {
				continue
			}
			full, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{device.UID}, 5)
			if err != nil {
				t.Fatal(err)
			}
			for _, unit := range full {
				for _, channel := range unit.Children {
					if channel.Type == "VideoChannel" && channel.AccessPoint != "" {
						cameraIDs[extid.FromNGP(channel.AccessPoint)] = true
					}
				}
			}
		}
	}
	if !cameraIDs[*final.Items[0].CreatedID] {
		t.Fatalf("createdId %s не uid камеры; камеры узла: %v", *final.Items[0].CreatedID, cameraIDs)
	}
}

// Ф-8: на стенде uid узла NGP — «hosts/Node1», а внешний uid сервера — хэш (ADR-015).
// Шаг создания получает внешний uid сервера и должен перевести его в узел NGP через индекс.
func TestCreateRootOnServerWithHashedExternalUID(t *testing.T) {
	const nodeUID = "hosts/Node1"
	// Поддельный NGP сам добавляет к uid узла набора префикс «hosts/».
	e := newStepEnvFixture(t, bytes.ReplaceAll(data.OneDomain, []byte(stepServer), []byte("Node1")))
	server := extid.FromNGP(nodeUID)
	if server == nodeUID {
		t.Fatal("внешний uid совпал с uid узла NGP: тест ничего не проверяет")
	}
	if entry, err := e.idx.Get(server); err != nil || entry.Kind != "server" || entry.NGPUID != nodeUID {
		t.Fatalf("индекс: сервер %s = %+v, %v", server, entry, err)
	}
	for _, kind := range []string{"camera", "archive.local"} {
		properties := map[string]any{}
		if kind == "camera" {
			properties = cameraProperties("")
			properties["archiveId"] = stepArchive
		}
		root := createRootItem(t, kind, properties)
		root.TargetID = server
		final := runCreation(t, e, []oprec.Item{root})
		if final.Items[0].State != "ok" || final.Items[0].CreatedID == nil {
			t.Fatalf("%s: создание на сервере %s = %+v", kind, server, final.Items[0])
		}
	}
}

// addForeignDevice создаёт устройство прямо в NGP, мимо индекса шага: так выглядит устаревший
// индекс или камера, созданная другим клиентом (З1-1).
func addForeignDevice(t *testing.T, e *stepEnv, displayID string) string {
	t.Helper()
	server, err := e.idx.Get(stepServer)
	if err != nil {
		t.Fatal(err)
	}
	uid, result, err := e.conn.AddDevice(e.ctx, server.NGPUID, map[string]any{
		"vendor": "ACME", "model": "Camera1", "display_id": displayID, "display_name": "Чужая",
		"address": "192.0.2.151", "port": int32(80), "user": "operator", "password": "camera-secret", "enabled": true,
	})
	if err != nil || len(result.Failed) != 0 || uid == "" {
		t.Fatalf("чужое устройство: uid=%q result=%+v err=%v", uid, result, err)
	}
	return uid
}

// З1-1: номер занят в NGP, а индекс об этом не знает. NGP отклонил бы создание через ~14 с, бакенд
// по таймауту 3 с получил бы «исход неизвестен», а поиск по display_id принял бы чужое устройство
// за созданное. Шаг проверяет номер по NGP до вызова и отвечает IDENTIFIER_TAKEN.
func TestIdentifierTakenInNGPOnly(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	foreign := addForeignDevice(t, e, strconv.Itoa(n))
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(strconv.Itoa(n)))})
	if final.Items[0].Code == nil || *final.Items[0].Code != "IDENTIFIER_TAKEN" {
		t.Fatalf("номер занят в NGP: результат %+v", final.Items[0])
	}
	if final.Items[0].CreatedID != nil {
		t.Fatalf("чужое устройство %s принято за созданное: %s", foreign, *final.Items[0].CreatedID)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("создание с занятым номером ушло в NGP: %d вызовов", calls)
	}
	if records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false); err != nil {
		t.Fatal(err)
	} else if len(records) > 0 && records[0].Revision != "" {
		t.Fatalf("резерв %s остался после отказа", unitid.Key(n))
	}
}

// З1-1, номер без запроса: NextFree по индексу и резервам предлагает номер, занятый в NGP.
// Шаг его пропускает, берёт следующий и не оставляет резерва пропущенного.
func TestAutoIdentifierSkipsNGPOnlyNumber(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	addForeignDevice(t, e, strconv.Itoa(n))
	item := createRootItem(t, "camera", cameraProperties(""))
	op := oprec.Op{ID: "op-auto-skip", Items: []oprec.Item{item}}
	prepared, err := e.stepper(time.Second).Prepare(e.ctx, e.conn, op, item)
	if err != nil || prepared.Final != nil || len(prepared.Before) != 1 {
		t.Fatalf("prepare: %+v %v", prepared, err)
	}
	if prepared.Before[0] == "identifier:"+strconv.Itoa(n) {
		t.Fatalf("шаг взял номер %d, занятый в NGP", n)
	}
	if records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false); err != nil {
		t.Fatal(err)
	} else if len(records) > 0 && records[0].Revision != "" {
		t.Fatalf("резерв пропущенного номера %s остался", unitid.Key(n))
	}
}

// В-Б4: узел выпал в NGP, а индекс ещё считает его живым. На стенде ListUnits по uid такого узла
// отдаёт его в unreachable_objects (Ч2-2, docs/dev-notes/работа/stand_ch2_read.out.txt:23-24).
// Пустой список номеров молча выключил бы проверку З1-1, поэтому шаг отвечает SERVER_OFFLINE,
// как при выпавшем узле, и номер не резервирует.
func TestCreateCameraUnreachableNodeFails(t *testing.T) {
	e := newStepEnv(t)
	recorder := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/node-offline",
		bytes.NewBufferString(`{"node":"`+stepServer+`","offline":true}`)))
	if recorder.Code != http.StatusNoContent {
		t.Fatal(recorder.Body.String())
	}
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	item := createRootItem(t, "camera", cameraProperties(strconv.Itoa(n)))
	op := oprec.Op{ID: "op-unreachable", Items: []oprec.Item{item}}
	prepared, err := e.stepper(time.Second).Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if prepared.Final == nil || prepared.Final.Item.Code == nil || *prepared.Final.Item.Code != "SERVER_OFFLINE" {
		t.Fatalf("недоступный узел: %+v", prepared)
	}
	if records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false); err != nil {
		t.Fatal(err)
	} else if len(records) > 0 && records[0].Revision != "" {
		t.Fatalf("резерв %s остался при недоступном узле", unitid.Key(n))
	}
}

// З1-1: номер заняли между проверкой по NGP и AddDevice (окно гонки,
// docs/dev-notes/стенд-проверки-находки.md:282). NGP отвечает failed без кода, старое устройство цело
// (docs/dev-notes/работа/stand_z1.out.txt:668-672); шаг не повторяет added.
func TestCreateIdentifierTakenInRaceKeepsForeignDevice(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	identifier := strconv.Itoa(n)
	postStepControl(t, e, "/control/hold-change", `{"on":true}`)
	op, runner := newOperationRunner(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(identifier))}, 60*time.Millisecond)
	result := make(chan struct {
		op  oprec.Op
		err error
	}, 1)
	go func() {
		final, err := runner.Run(context.Background(), op)
		result <- struct {
			op  oprec.Op
			err error
		}{final, err}
	}()
	e.waitHold(t)
	// Второй ChangeConfig удержание не ждёт: чужой клиент создаёт устройство с тем же номером.
	foreign, added, err := e.conn.AddDevice(e.ctx, stepServer, map[string]any{
		"vendor": "ACME", "model": "Camera1", "display_id": identifier, "display_name": "Чужая камера",
	})
	if err != nil || len(added.Failed) != 0 {
		t.Fatalf("чужое устройство: uid=%q result=%+v err=%v", foreign, added, err)
	}
	postStepControl(t, e, "/control/hold-change", `{"on":false}`)
	got := <-result
	// Известный риск (docs/plans/С-кластер-В.md, раздел 13): поиск после неизвестного исхода находит
	// устройство по номеру и принимает чужое. Тест закрепляет это, чтобы правка поиска была заметна.
	if got.err != nil || got.op.Items[0].State != "ok" || got.op.Items[0].CreatedID == nil {
		t.Fatalf("итог шага = %+v, err %v", got.op.Items[0], got.err)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{foreign}, 5)
	if err != nil || len(units) != 1 || units[0].DisplayName != "Чужая камера" {
		t.Fatalf("чужое устройство перезаписано: units=%+v err=%v", units, err)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 2 {
		t.Fatalf("ChangeConfig: %d вызовов, ждали 2 (шаг и чужой клиент)", calls)
	}
}

// Р3-3: NGP ответил на создание тома отказом CONFIG_ERROR_UNKNOWN не от fanout («Operation failed» —
// отказ форматирования, ConfigurationService.cpp:2787-2791). Ответ приходит после фиксации пакета
// (:2534-2568), поэтому шаг закрывается коротким окном проверки, а не сроком Q.
func TestCreateVolumeAnsweredUnknownFailsFast(t *testing.T) {
	e := newStepEnvOptions(t, data.OneDomain, fakengp.Options{VolumeFreeBytes: 2 << 30})
	storage := createRootItem(t, "archive.local", map[string]any{"color": "answered-object", "storage": "object", "retentionDays": 30})
	volume := stepItem(t, "createUnit", map[string]any{"kind": "volume", "properties": map[string]any{
		"disk": "/mnt/diskd/Big", "dir": "/mnt/diskd/Big", "sizeBytes": 500 << 30, "mode": "dir",
	}})
	volume.TargetID = stepServer
	volume.ParentRef = parentRef(0)
	op, runner := newOperationRunner(t, e, []oprec.Item{storage, volume}, time.Minute)
	runner.Stepper = e.stepper(time.Minute).WithAnswered(300*time.Millisecond, 50*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	final, err := runner.Run(ctx, op)
	if err != nil {
		t.Fatalf("Runner.Run: %v (через %v)", err, time.Since(started))
	}
	if len(final.Items) != 3 || final.Items[0].State != "ok" || final.Items[1].State != "fail" || final.Items[2].State != "ok" {
		t.Fatalf("items = %+v", final.Items)
	}
	failed := final.Items[1]
	if failed.Code == nil || *failed.Code != "UPSTREAM_UNAVAILABLE" ||
		failed.Params["reason"] != "CONFIG_ERROR_UNKNOWN" || failed.Params["description"] != "Operation failed" {
		t.Fatalf("fail = code %v params %v", failed.Code, failed.Params)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepServer + "/MultimediaStorage.answered-object"}, 0)
	if err != nil || len(units) != 0 {
		t.Fatalf("compensated storage still exists: units=%v err=%v", units, err)
	}
}

// Вопрос В3 ADR-024 (решение владельца 2026-11-30): хранилище удалено на другом экземпляре, а индекс
// шага его ещё держит. AddDevice с archiveBinding удалённого хранилища роняет NativeBL узла
// (docs/dev-notes/работа/stalearch_stand.out.txt:33-37; ../ngp.axxon/BL/NativeBL/BatchLoader.h:185-192,
// ../ngp.axxon/BL/NativeBL/BatchLoader.cpp:527-530). Шаг проверяет хранилище по NGP до вызова
// и отвечает VALIDATION_FAILED /properties/archiveId, номер не держит.
func TestCreateCameraWithStorageRemovedInNGP(t *testing.T) {
	e := newStepEnv(t)
	archive, err := e.idx.Get(stepArchive)
	if err != nil || archive.NGPUID == "" {
		t.Fatalf("индекс: хранилище %s = %+v, %v", stepArchive, archive, err)
	}
	if res, err := e.conn.Remove(e.ctx, []ngp.UnitRemove{{UID: archive.NGPUID, Type: "MultimediaStorage"}}); err != nil || len(res.Failed) != 0 {
		t.Fatalf("удаление хранилища мимо индекса: %+v, %v", res, err)
	}
	e.server.ResetCalls()
	properties := cameraProperties("")
	properties["archiveId"] = stepArchive
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", properties)})
	item := final.Items[0]
	if item.Code == nil || *item.Code != "VALIDATION_FAILED" || item.CreatedID != nil {
		t.Fatalf("создание с удалённым хранилищем: %+v", item)
	}
	if field, _ := item.Params["field"].(string); field != "/properties/archiveId" {
		t.Fatalf("поле отказа %q, ждали /properties/archiveId: %+v", field, item.Params)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("создание с удалённым хранилищем ушло в NGP: %d вызовов", calls)
	}
}
