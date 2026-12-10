package standreset

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const objectsTestPassword = "stand-reset-test-password"

type objectsEnv struct {
	conn        *ngp.Conn
	server      *fakengp.Server
	ctx         context.Context
	desiredPath string
	desired     map[string]any
	logs        *bytes.Buffer
}

func TestObjectsResetRestoresDesiredState(t *testing.T) {
	e := newObjectsBaseline(t)
	device := testDevice(t, e.desired, 0)
	renamed := testDevice(t, e.desired, 1)
	oldDetectorUID := onlyDetectorUID(t, e, device["channel"].(string))
	externalUIDs := map[string]string{}
	for _, key := range []string{"ngpUid", "channel", "accessPoint"} {
		ngpUID := device[key].(string)
		externalUIDs[ngpUID] = extid.FromNGP(ngpUID)
	}

	removeUnits(t, e, ngp.UnitRemove{UID: device["ngpUid"].(string), Type: "DeviceIpint"})
	removeUnits(t, e, ngp.UnitRemove{UID: testStorage(t, e.desired)["ngpUid"].(string), Type: "MultimediaStorage"})
	if err := e.conn.ChangeGroups(e.ctx, nil, []ngp.Group{{UID: testFolder(t, e.desired)["guid"].(string)}}); err != nil {
		t.Fatal(err)
	}
	// Переименование, как его пишет бакенд (Р-ПП-2): имя — у устройства, у канала — пустое; плюс
	// чужое имя канала у того же канала до правки бакенда.
	changeUnits(t, e, ngp.UnitChange{UID: renamed["channel"].(string), Type: "VideoChannel", Props: map[string]any{
		"display_name": "Изменённое имя", "enabled": false,
	}}, ngp.UnitChange{UID: renamed["ngpUid"].(string), Type: "DeviceIpint", Props: map[string]any{
		"display_name": "Изменённое имя устройства",
	}})
	extraDeviceUID, _, err := e.conn.AddDevice(e.ctx, device["node"].(string), deviceProps("902", "Лишняя камера"))
	if err != nil {
		t.Fatal(err)
	}
	extraStorageUID, _, err := e.conn.AddStorage(e.ctx, device["node"].(string), map[string]any{
		"color": "ExtraResetStorage", "display_name": "Лишнее хранилище",
	})
	if err != nil {
		t.Fatal(err)
	}
	const extraFolder = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if err := e.conn.ChangeGroups(e.ctx, []ngp.Group{{UID: extraFolder, Name: "Лишняя папка", ParentID: rootGroup(e.desired)}}, nil); err != nil {
		t.Fatal(err)
	}
	freeNode := freeNodeName(t, e)
	if status, err := e.conn.AddNode(e.ctx, freeNode, nil); err != nil || status != "OK" {
		t.Fatalf("AddNode = %q, %v", status, err)
	}

	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	assertDeviceRestored(t, e, device, "Камера 900", true)
	for ngpUID, want := range externalUIDs {
		if got := extid.FromNGP(ngpUID); got != want {
			t.Errorf("внешний uid %s изменился: %s → %s", ngpUID, want, got)
		}
	}
	assertDeviceRestored(t, e, renamed, "Камера 901", true)
	assertMissing(t, e, extraDeviceUID, "DeviceIpint")
	assertMissing(t, e, extraStorageUID, "MultimediaStorage")
	groups, err := e.conn.ListGroups(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(groups, func(g ngp.Group) bool { return g.UID == extraFolder }) {
		t.Fatal("лишняя папка осталась")
	}
	folder := testFolder(t, e.desired)
	if !slices.ContainsFunc(groups, func(g ngp.Group) bool {
		return g.UID == folder["guid"] && g.Name == folder["name"] && g.ParentID == folder["parent"]
	}) {
		t.Fatalf("желаемая папка не восстановлена: %+v", groups)
	}
	for _, item := range []map[string]any{device, renamed} {
		ids, err := e.conn.GroupIDs(e.ctx, item["accessPoint"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(ids, folder["guid"].(string)) {
			t.Errorf("камера %s не вернулась в папку: %v", item["displayId"], ids)
		}
	}
	newDetectorUID := onlyDetectorUID(t, e, device["channel"].(string))
	if newDetectorUID == oldDetectorUID {
		t.Fatalf("uid пересозданного AVDetector не изменился: %s", newDetectorUID)
	}
	if !strings.Contains(e.logs.String(), oldDetectorUID) || !strings.Contains(e.logs.String(), newDetectorUID) {
		t.Errorf("в Warn нет прежнего и нового uid детектора: %s", e.logs.String())
	}
	assertStorageRestored(t, e)
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(nodes, func(n ngp.NodeInfo) bool { return n.Name == freeNode && n.Allocated }) {
		t.Errorf("узел %s не исключён из домена", freeNode)
	}
}

// С-СБРОС-1: сброс возвращает свойства подключения камеры (address, port, user) и создаёт устройство с ними.
func TestObjectsResetRestoresConnectionProperties(t *testing.T) {
	e := newObjectsBaseline(t)
	recreated := testDevice(t, e.desired, 0)
	changed := testDevice(t, e.desired, 1)
	removeUnits(t, e, ngp.UnitRemove{UID: recreated["ngpUid"].(string), Type: "DeviceIpint"})
	changeUnits(t, e, ngp.UnitChange{UID: changed["ngpUid"].(string), Type: "DeviceIpint", Props: map[string]any{
		"address": "", "port": int32(8080), "user": "other",
	}})

	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	for _, device := range []map[string]any{recreated, changed} {
		units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{device["ngpUid"].(string)}, 5)
		if err != nil || len(units) != 1 {
			t.Fatalf("устройство %s: %d, %v", device["displayId"], len(units), err)
		}
		props := units[0].Properties
		if props["address"] != "127.0.0.1" || props["port"] != int32(80) || props["user"] != "root" {
			t.Errorf("устройство %s после Reset: address=%v port=%v(%T) user=%v",
				device["displayId"], props["address"], props["port"], props["port"], props["user"])
		}
	}
}

func TestObjectsResetWithoutChangesDoesNotWrite(t *testing.T) {
	e := newObjectsBaseline(t)
	e.server.ResetCalls()
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatal(err)
	}
	if calls := objectWriteCalls(e.server.Calls()); calls != 0 {
		t.Fatalf("повторный Reset сделал %d записей: %+v", calls, e.server.Calls())
	}
}

// ПО-3: после DropNode NGP 0,1–2,7 с не показывает узел в EnumerateNodes (Г-1). Сброс ждёт, пока
// узел снова виден с желаемым allocated: иначе индекс нового поколения строится без сервера.
func TestObjectsResetWaitsUntilDroppedNodeVisible(t *testing.T) {
	const transition = 300 * time.Millisecond
	e := newObjectsBaselineWith(t, fakengp.Options{NodeTransition: transition})
	freeNode := freeNodeName(t, e)
	if status, err := e.conn.AddNode(e.ctx, freeNode, nil); err != nil || status != "OK" {
		t.Fatalf("AddNode = %q, %v", status, err)
	}
	waitNode(t, e, freeNode, true)

	started := time.Now()
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(nodes, func(n ngp.NodeInfo) bool { return n.Name == freeNode && !n.Allocated }) {
		t.Fatalf("сразу после сброса (%v) узла %s нет среди свободных: %+v", time.Since(started), freeNode, nodes)
	}
}

// waitNode ждёт, пока узел появится в EnumerateNodes с allocated, — конец перехода подделки.
func waitNode(t *testing.T, e *objectsEnv, name string, allocated bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		nodes, err := e.conn.EnumerateNodes(e.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(nodes, func(n ngp.NodeInfo) bool { return n.Name == name && n.Allocated == allocated }) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("узел %s не стал allocated=%v", name, allocated)
}

func TestObjectsResetRefusesToDropLastNode(t *testing.T) {
	e := newObjectsBaseline(t)
	for _, raw := range e.desired["nodes"].([]any) {
		raw.(map[string]any)["inDomain"] = false
	}
	writeDesired(t, e.desiredPath, e.desired)
	e.server.ResetCalls()
	if _, err := e.objects().Reset(e.ctx); err == nil {
		t.Fatal("ожидали ошибку исключения последнего узла")
	}
	if got := e.server.Calls()["/axxonsoft.bl.domain.DomainManager/DropNode"]; got != 0 {
		t.Fatalf("DropNode вызван %d раз", got)
	}
}

func TestKVResetObjectFailureKeepsGeneration(t *testing.T) {
	e := newObjectsBaseline(t)
	kv := &KV{Store: e.conn, Do: systemContext(e.ctx)}
	if err := kv.Reset(e.ctx, "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	before, err := kv.State(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	device := testDevice(t, e.desired, 0)
	removeUnits(t, e, ngp.UnitRemove{UID: device["ngpUid"].(string), Type: "DeviceIpint"})
	kv.Objects = &Objects{Store: failingAddDeviceStore{ObjectStore: e.conn}, DesiredPath: e.desiredPath}
	if err := kv.Reset(e.ctx, "one-domain", nil, ""); err == nil {
		t.Fatal("ожидали ошибку создания устройства")
	}
	after, err := kv.State(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Generation != before.Generation {
		t.Fatalf("поколение изменилось после ошибки: %d → %d", before.Generation, after.Generation)
	}
}

type failingAddDeviceStore struct{ ObjectStore }

func (f failingAddDeviceStore) AddDevice(context.Context, string, map[string]any) (string, ngp.AddResult, error) {
	return "", ngp.AddResult{}, errors.New("проверочный сбой AddDevice")
}

func newObjectsBaseline(t *testing.T) *objectsEnv {
	t.Helper()
	return newObjectsBaselineWith(t, fakengp.Options{})
}

// newObjectsBaselineWith — newObjectsBaseline с опциями поддельного NGP (пароль подставляется).
func newObjectsBaselineWith(t *testing.T, opts fakengp.Options) *objectsEnv {
	t.Helper()
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	opts.Password = objectsTestPassword
	server := fakengp.New(opts)
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dialBuf(ctx, addr)
		}))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		stop()
	})
	session, err := conn.Authenticate(t.Context(), "root", objectsTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ngp.WithToken(t.Context(), session.Token)
	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	node := nodes[0].Name
	nodeUID := nodes[0].UID
	device900 := desiredTestDevice(node, nodeUID, "900")
	device901 := desiredTestDevice(node, nodeUID, "901")
	storageUID := nodeUID + "/MultimediaStorage.ResetBlue"
	const folderUID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	desired := map[string]any{
		"v":       1,
		"domain":  map[string]any{"rootGroup": "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"},
		"nodes":   desiredNodes(nodes),
		"devices": []any{device900, device901},
		"storages": []any{map[string]any{
			"ngpUid": storageUID, "node": node, "color": "ResetBlue", "name": "Архив сброса",
			"volumes": []any{map[string]any{"volumeId": "reset-volume", "path": "/tmp/reset-archive"}},
		}},
		"detectors": []any{map[string]any{
			"ngpUid": nodeUID + "/AVDetector.1", "node": node,
			"channel": device900["channel"], "detector": "MotionDetection", "name": "Детектор сброса",
		}},
		"folders": []any{map[string]any{
			"guid": folderUID, "name": "Папка сброса", "parent": "e2f20843-7ce5-d04c-8a4f-826e8b16d39c",
			"members": []any{device900["accessPoint"], device901["accessPoint"]},
		}},
	}
	path := filepath.Join(t.TempDir(), "desired.json")
	writeDesired(t, path, desired)
	e := &objectsEnv{conn: conn, server: server, ctx: ctx, desiredPath: path, desired: desired, logs: &bytes.Buffer{}}
	if _, err := e.objects().Reset(ctx); err != nil {
		t.Fatalf("начальный Reset: %v", err)
	}
	return e
}

func (e *objectsEnv) objects() *Objects {
	return &Objects{Store: e.conn, DesiredPath: e.desiredPath, Log: slog.New(slog.NewTextHandler(e.logs, nil))}
}

func systemContext(ctx context.Context) func(context.Context, func(context.Context) error) error {
	return func(_ context.Context, fn func(context.Context) error) error { return fn(ctx) }
}

func desiredTestDevice(node, nodeUID, id string) map[string]any {
	uid := nodeUID + "/DeviceIpint." + id
	return map[string]any{
		"ngpUid": uid, "node": node, "displayId": id, "name": "Камера " + id,
		"vendor": "ACME", "model": "Camera1", "enabled": true,
		"address": "127.0.0.1", "port": 80, "user": "root",
		"channel": uid + "/VideoChannel.0", "accessPoint": uid + "/SourceEndpoint.video:0:0",
	}
}

func desiredNodes(nodes []ngp.NodeInfo) []any {
	out := make([]any, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, map[string]any{"name": node.Name, "inDomain": node.Allocated})
	}
	return out
}

func writeDesired(t *testing.T, path string, desired map[string]any) {
	t.Helper()
	raw, err := json.Marshal(desired)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func testDevice(t *testing.T, desired map[string]any, index int) map[string]any {
	t.Helper()
	return desired["devices"].([]any)[index].(map[string]any)
}

func testStorage(t *testing.T, desired map[string]any) map[string]any {
	t.Helper()
	return desired["storages"].([]any)[0].(map[string]any)
}

func testFolder(t *testing.T, desired map[string]any) map[string]any {
	t.Helper()
	return desired["folders"].([]any)[0].(map[string]any)
}

func rootGroup(desired map[string]any) string {
	return desired["domain"].(map[string]any)["rootGroup"].(string)
}

func deviceProps(id, name string) map[string]any {
	return map[string]any{
		"display_id": id, "display_name": name, "vendor": "ACME", "model": "Camera1", "enabled": true,
	}
}

func removeUnits(t *testing.T, e *objectsEnv, units ...ngp.UnitRemove) {
	t.Helper()
	result, err := e.conn.Remove(e.ctx, units)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("Remove: result=%+v err=%v", result, err)
	}
}

func changeUnits(t *testing.T, e *objectsEnv, units ...ngp.UnitChange) {
	t.Helper()
	result, err := e.conn.ChangeConfig(e.ctx, nil, units, nil)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeConfig: result=%+v err=%v", result, err)
	}
}

func freeNodeName(t *testing.T, e *objectsEnv) string {
	t.Helper()
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if !node.Allocated {
			return node.Name
		}
	}
	t.Fatal("в наборе нет свободного узла")
	return ""
}

func assertDeviceRestored(t *testing.T, e *objectsEnv, desired map[string]any, name string, enabled bool) {
	t.Helper()
	uid := desired["ngpUid"].(string)
	channelUID := desired["channel"].(string)
	accessPoint := desired["accessPoint"].(string)
	units, notFound, _, err := e.conn.ListUnitsStream(e.ctx, []string{uid}, 5)
	if err != nil || len(notFound) != 0 || len(units) != 1 {
		t.Fatalf("устройство %s: units=%d notFound=%v err=%v", uid, len(units), notFound, err)
	}
	var channel *ngp.Unit
	for i := range units[0].Children {
		if units[0].Children[i].UID == channelUID {
			channel = &units[0].Children[i]
		}
	}
	// Р-ПП-2: имя камеры с одним каналом — у устройства, имя канала пустое; NGP наследует имя устройства.
	if channel == nil || channel.AccessPoint != accessPoint || channel.DisplayName != "" || unitEnabled(*channel) != enabled {
		t.Fatalf("канал после Reset = %+v", channel)
	}
	if units[0].DisplayName != name {
		t.Fatalf("имя устройства после Reset = %q, ожидали %q", units[0].DisplayName, name)
	}
}

func assertMissing(t *testing.T, e *objectsEnv, uid, unitType string) {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{uid}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(units, func(u ngp.Unit) bool { return u.UID == uid && u.Type == unitType }) {
		t.Errorf("объект %s остался", uid)
	}
}

func onlyDetectorUID(t *testing.T, e *objectsEnv, channelUID string) string {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{channelUID}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("канал детектора: %v, units=%d", err, len(units))
	}
	var found []string
	for _, child := range units[0].Children {
		if child.Type == "AVDetector" {
			found = append(found, child.UID)
		}
	}
	if len(found) != 1 {
		t.Fatalf("детекторов под каналом %d: %v", len(found), found)
	}
	return found[0]
}

func assertStorageRestored(t *testing.T, e *objectsEnv) {
	t.Helper()
	desired := testStorage(t, e.desired)
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{desired["ngpUid"].(string)}, 5)
	if err != nil || len(units) != 1 || units[0].DisplayName != desired["name"] {
		t.Fatalf("хранилище после Reset: units=%+v err=%v", units, err)
	}
	volume := desired["volumes"].([]any)[0].(map[string]any)
	for _, child := range units[0].Children {
		// NGP отдаёт путь object-тома в группе connection_params (Т1-2).
		params, _ := child.Properties[ngp.ConnectionParams].(map[string]any)
		if child.Type == "ArchiveVolume" && child.Properties["volume_id"] == volume["volumeId"] && params["path"] == volume["path"] {
			return
		}
	}
	t.Fatalf("том не восстановлен: %+v", units[0].Children)
}

func objectWriteCalls(calls map[string]int) int {
	total := 0
	for method, count := range calls {
		for _, suffix := range []string{"/ChangeConfig", "/AddNode", "/DropNode", "/SetObjectsMembership", "/ChangeGroups"} {
			if strings.HasSuffix(method, suffix) {
				total += count
			}
		}
	}
	return total
}

// В-84 (Р-1): пересозданный детектор получает новый uid NGP. Reset отдаёт псевдоним
// «новый uid → внешний uid из desired.json», и повторный Reset без изменений его сохраняет.
func TestObjectsResetReturnsDetectorAliases(t *testing.T) {
	e := newObjectsBaseline(t)
	device := testDevice(t, e.desired, 0)
	desiredUID := onlyDetectorUID(t, e, device["channel"].(string))
	aliases, err := e.objects().Reset(e.ctx)
	if err != nil || len(aliases) != 0 {
		t.Fatalf("сброс без изменений: %v, %v", aliases, err)
	}
	removeUnits(t, e, ngp.UnitRemove{UID: device["ngpUid"].(string), Type: "DeviceIpint"})
	aliases, err = e.objects().Reset(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	newUID := onlyDetectorUID(t, e, device["channel"].(string))
	want := map[string]string{newUID: extid.Hash(desiredUID)}
	if !maps.Equal(aliases, want) {
		t.Fatalf("псевдонимы %v, ждали %v", aliases, want)
	}
	again, err := e.objects().Reset(e.ctx)
	if err != nil || !maps.Equal(again, want) {
		t.Fatalf("повторный сброс: %v, %v; ждали %v", again, err, want)
	}
}

// А-24-2: сброс держит заданный список потоков устройства — лишние удаляет, у оставшихся
// возвращает resolution и fps. Без поля streams потоки устройства сброс не трогает.
func TestObjectsResetRestoresDeviceStreams(t *testing.T) {
	e := newObjectsBaseline(t)
	device := testDevice(t, e.desired, 0)
	device["streams"] = []any{map[string]any{"res": "640x480", "fps": 12}}
	writeDesired(t, e.desiredPath, e.desired)
	channel := device["channel"].(string)
	added, err := e.conn.ChangeConfig(e.ctx, []ngp.UnitAdd{{ParentUID: channel, ParentType: "VideoChannel", Type: "Streaming",
		Props: map[string]any{"streaming_id": int32(1)}}}, nil, nil)
	if err != nil || len(added.Failed) != 0 {
		t.Fatalf("добавление потока: %+v %v", added, err)
	}

	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{channel}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("канал: %d %v", len(units), err)
	}
	var streams []ngp.Unit
	for _, child := range units[0].Children {
		if child.Type == "Streaming" {
			streams = append(streams, child)
		}
	}
	if len(streams) != 1 {
		t.Fatalf("потоков после Reset: %d, ожидали 1", len(streams))
	}
	if streams[0].Properties["resolution"] != "640x480" || streams[0].Properties["fps"] != int32(12) {
		t.Fatalf("основной поток после Reset: %v", streams[0].Properties)
	}
	e.server.ResetCalls()
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatal(err)
	}
	if calls := objectWriteCalls(e.server.Calls()); calls != 0 {
		t.Fatalf("повторный Reset сделал %d записей", calls)
	}
}

// Путь к видеоролику камеры Virtual — свойство folder потока (vstream-virtual,
// /opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:316-317). Владелец задаёт его вручную,
// и он терялся при пересоздании камер; сброс возвращает его из desired.streams[].folder.
func TestObjectsResetRestoresStreamFolder(t *testing.T) {
	e := newObjectsBaseline(t)
	device := testDevice(t, e.desired, 0)
	device["streams"] = []any{map[string]any{"folder": "/opt/video/cam"}}
	writeDesired(t, e.desiredPath, e.desired)
	channel := device["channel"].(string)
	streamOf := func() ngp.Unit {
		t.Helper()
		units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{channel}, 5)
		if err != nil || len(units) != 1 {
			t.Fatalf("канал: %d %v", len(units), err)
		}
		for _, child := range units[0].Children {
			if child.Type == "Streaming" {
				return child
			}
		}
		t.Fatal("у канала нет потока")
		return ngp.Unit{}
	}
	before := streamOf()
	changed, err := e.conn.ChangeConfig(e.ctx, nil, []ngp.UnitChange{{UID: before.UID, Type: "Streaming",
		Props: map[string]any{"folder": ""}}}, nil)
	if err != nil || len(changed.Failed) != 0 {
		t.Fatalf("сброс folder: %+v %v", changed, err)
	}

	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	after := streamOf()
	if after.Properties["folder"] != "/opt/video/cam" {
		t.Fatalf("folder после Reset: %v", after.Properties["folder"])
	}
	if after.Properties["resolution"] != before.Properties["resolution"] || after.Properties["fps"] != before.Properties["fps"] {
		t.Fatalf("Reset тронул resolution или fps без желаемых значений: %v → %v", before.Properties, after.Properties)
	}
	e.server.ResetCalls()
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatal(err)
	}
	if calls := objectWriteCalls(e.server.Calls()); calls != 0 {
		t.Fatalf("повторный Reset сделал %d записей", calls)
	}
}

// Р3-2: сброс удаляет лишние хранилища и тома со стиранием данных (remove_file и
// erase_volume_data, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1194-1210, :2890-2911):
// иначе каталог тома остаётся размеченным, и следующий тест на том же месте получает
// already_formatted (FileStorageVolumeOps.cpp:413-414). Камеры удаляются без этих свойств.
// volumeSpy запоминает свойства создаваемых томов.
type volumeSpy struct {
	*ngp.Conn
	added []map[string]any
}

func (s *volumeSpy) AddVolume(ctx context.Context, storageUID string, props map[string]any) (string, ngp.AddResult, error) {
	s.added = append(s.added, props)
	return s.Conn.AddVolume(ctx, storageUID, props)
}

// ПС-2: удалённое хранилище сброс создаёт object, как и его том по умолчанию; том с sizeBytes форматируется, потому
// что данные стёрты вместе с хранилищем, без sizeBytes — подключается как есть.
func TestObjectsResetRecreatesDeletedObjectStorage(t *testing.T) {
	for _, sizeBytes := range []uint64{0, 1 << 30} {
		e := newObjectsBaseline(t)
		storage := testStorage(t, e.desired)
		volume := storage["volumes"].([]any)[0].(map[string]any)
		if sizeBytes > 0 {
			volume["sizeBytes"] = sizeBytes
			writeDesired(t, e.desiredPath, e.desired)
		}
		removeUnits(t, e, ngp.UnitRemove{UID: storage["ngpUid"].(string), Type: "MultimediaStorage"})
		store := &volumeSpy{Conn: e.conn}
		objects := e.objects()
		objects.Store = store
		if _, err := objects.Reset(e.ctx); err != nil {
			t.Fatalf("Reset: %v", err)
		}
		units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{storage["ngpUid"].(string)}, 5)
		if err != nil || len(units) != 1 {
			t.Fatalf("хранилище: %+v %v", units, err)
		}
		if got := units[0].Properties["storage_type"]; got != "object" {
			t.Errorf("storage_type = %v, нужен object", got)
		}
		assertStorageRestored(t, e)
		if len(store.added) != 1 {
			t.Fatalf("создано томов %d", len(store.added))
		}
		if got, _ := store.added[0]["volume_size"].(uint64); got != sizeBytes || (store.added[0]["format"] == true) != (sizeBytes > 0) {
			t.Errorf("том создан с %v, нужен размер %d", store.added[0], sizeBytes)
		}
	}
}

// ПС-5: отметки камер набора прошлых прогонов сброс удаляет; отметку, где есть чужая камера, — нет.
func TestObjectsResetRemovesBookmarks(t *testing.T) {
	e := newObjectsBaseline(t)
	ap := testDevice(t, e.desired, 0)["accessPoint"].(string)
	begin := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	for _, cameras := range [][]string{{ap}, {ap, "hosts/Other/DeviceIpint.9/SourceEndpoint.video:0:0"}} {
		if _, err := e.conn.CreateBookmark(e.ctx, ngp.Bookmark{
			Message: "тут", Begin: begin, End: begin.Add(time.Millisecond), CameraAccessPoints: cameras,
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Список показывает созданную отметку с задержкой.
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		seen, err := e.conn.ListBookmarks(e.ctx, begin.Add(-time.Hour), begin.Add(time.Hour), "")
		if err != nil {
			t.Fatal(err)
		}
		if len(seen) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("отметки не видны: %+v", seen)
		}
	}
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}
	left, err := e.conn.ListBookmarks(e.ctx, begin.Add(-time.Hour), begin.Add(time.Hour), "")
	if err != nil || len(left) != 1 || len(left[0].CameraAccessPoints) != 2 {
		t.Fatalf("осталось %+v, %v", left, err)
	}
}

func TestObjectsResetErasesRemovedVolumeData(t *testing.T) {
	e := newObjectsBaseline(t)
	device := testDevice(t, e.desired, 0)
	storageUID := testStorage(t, e.desired)["ngpUid"].(string)
	extraStorageUID, _, err := e.conn.AddStorage(e.ctx, device["node"].(string), map[string]any{
		"color": "EraseResetStorage", "display_name": "Лишнее хранилище", "storage_type": "object",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Два тома лишнего object-хранилища: удалить их вместе с хранилищем NGP не может (Р3-4).
	var extraStorageVolumes []string
	for _, path := range []string{"/mnt/diskd/A", "/mnt/diske/B"} {
		uid, created, err := e.conn.AddVolume(e.ctx, extraStorageUID, ngp.VolumeProps("object", path, 1<<30))
		if err != nil || len(created.Failed) != 0 {
			t.Fatalf("AddVolume %s: %+v %v", path, created, err)
		}
		extraStorageVolumes = append(extraStorageVolumes, uid)
	}
	extraVolumeUID, created, err := e.conn.AddVolume(e.ctx, storageUID, ngp.VolumeProps("object", "/mnt/diskf/C", 1<<30))
	if err != nil || len(created.Failed) != 0 {
		t.Fatalf("AddVolume: %+v %v", created, err)
	}
	extraDeviceUID, _, err := e.conn.AddDevice(e.ctx, device["node"].(string), deviceProps("903", "Лишняя камера"))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatalf("Reset: %v", err)
	}

	want := map[string]bool{extraStorageUID: true, extraVolumeUID: true, extraDeviceUID: false,
		extraStorageVolumes[0]: true, extraStorageVolumes[1]: true}
	assertMissing(t, e, extraStorageUID, "MultimediaStorage")
	seen := map[string]bool{}
	for _, removal := range e.server.Removals() {
		erase, ok := want[removal.UID]
		if !ok {
			continue
		}
		seen[removal.UID] = true
		if removal.Props["remove_file"] != erase || removal.Props["erase_volume_data"] != erase {
			t.Errorf("удаление %s %s: свойства %v, стирание данных — %v", removal.Type, removal.UID, removal.Props, erase)
		}
	}
	for uid := range want {
		if !seen[uid] {
			t.Errorf("сброс не удалил %s: %+v", uid, e.server.Removals())
		}
	}
}

func TestObjectsResetRestoresArchiveBinding(t *testing.T) {
	e := newObjectsBaseline(t)
	storage := testStorage(t, e.desired)
	devices := []map[string]any{testDevice(t, e.desired, 0), testDevice(t, e.desired, 1)}
	for _, device := range devices {
		device["archiveId"] = storage["ngpUid"]
		device["recordMode"] = "always"
	}
	writeDesired(t, e.desiredPath, e.desired)
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatal(err)
	}
	assertArchiveBinding := func(device map[string]any) {
		t.Helper()
		contexts, err := e.conn.ArchiveContexts(e.ctx, device["accessPoint"].(string))
		if err != nil {
			t.Fatal(err)
		}
		if len(contexts) != 1 || contexts[0].StorageUID != storage["ngpUid"] || !contexts[0].ConstantRecording || !contexts[0].IsDefault {
			t.Fatalf("привязка %s: %+v", device["displayId"], contexts)
		}
	}
	for _, device := range devices {
		assertArchiveBinding(device)
	}

	first, err := e.conn.ArchiveContexts(e.ctx, devices[0]["accessPoint"].(string))
	if err != nil {
		t.Fatal(err)
	}
	changeUnits(t, e, ngp.UnitChange{UID: first[0].UID, Type: "ArchiveContext", Props: map[string]any{"constant_recording": false}})
	second, err := e.conn.ArchiveContexts(e.ctx, devices[1]["accessPoint"].(string))
	if err != nil {
		t.Fatal(err)
	}
	removeUnits(t, e, ngp.UnitRemove{UID: second[0].UID, Type: "ArchiveContext"})
	if _, err := e.objects().Reset(e.ctx); err != nil {
		t.Fatal(err)
	}
	for _, device := range devices {
		assertArchiveBinding(device)
	}
}
