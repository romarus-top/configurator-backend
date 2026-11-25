package opstep_test

import (
	"context"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"

	"strings"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

const (
	stepDetPackage   = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1"
	stepBlockVolume  = "60000026-0000-4000-8000-000000000000" // block-том на сервере не offline: шаг format отвергает выключенный сервер
	stepBlockStorage = "50000012-0000-4000-8000-000000000000"
	otherStepCamera  = "30000038-0000-4000-8000-000000000000"
)

func deleteItem(t *testing.T, target string) oprec.Item {
	t.Helper()
	return withItemTarget(stepItem(t, "delete", map[string]any{}), target)
}

func withItemTarget(item oprec.Item, target string) oprec.Item {
	item.TargetID = target
	return item
}

func TestDeleteCascadeSingleRemoved(t *testing.T) {
	e := newStepEnv(t)
	detector := e.createDirect(t, "Каскадное удаление")
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{deleteItem(t, stepCamera)})
	if final.Items[0].State != "ok" {
		t.Fatalf("delete = %+v", final.Items[0])
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 1 {
		t.Fatalf("ChangeConfig = %d, want one root removed", got)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepDetPackage, detector}, 0)
	if err != nil || len(units) != 0 {
		t.Fatalf("camera or detector survived: units=%v err=%v", units, err)
	}
}

func TestDeleteAlreadyGoneNoCall(t *testing.T) {
	e := newStepEnv(t)
	result, err := e.conn.Remove(e.ctx, []ngp.UnitRemove{{UID: stepDetPackage, Type: "DeviceIpint"}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("direct remove: result=%+v err=%v", result, err)
	}
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{deleteItem(t, stepCamera)})
	if final.Items[0].State != "ok" {
		t.Fatalf("delete gone = %+v", final.Items[0])
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("removed sent for missing root: %d", got)
	}
}

func TestDeleteBusyDescendant(t *testing.T) {
	e := newStepEnv(t)
	detector := e.createDirect(t, "Занятый потомок")
	createdID := extid.FromNGP(detector)
	other := oprec.Op{V: 1, ID: "op-busy-descendant", Actor: "root", CreatedAt: time.Now(), Items: []oprec.Item{{Index: 0, TargetID: createdID, Action: "patch", State: "wait"}}}
	records := oprec.New()
	_, _, err := records.Create(e.ctx, e.conn, other, oprec.Idem{Key: "idem-busy-descendant", BodyHash: "body"}, map[string]unitver.Record{
		createdID: {V: 1, Epoch: "busy0001", N: 1},
	}, "other-instance")
	if err != nil {
		t.Fatal(err)
	}
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{deleteItem(t, stepCamera)})
	item := final.Items[0]
	if item.State != "fail" || item.Code == nil || *item.Code != "BUSY" || item.Params["targetId"] != createdID {
		t.Fatalf("busy descendant = %+v", item)
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("busy delete reached NGP: %d", got)
	}
}

func TestRevertDeleteNotSupported(t *testing.T) {
	e := newStepEnv(t)
	item := deleteItem(t, stepCamera)
	op := stepOp(item)
	revertOf := "op-delete-original"
	op.RevertOf = &revertOf
	e.server.ResetCalls()
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, op, item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "NOT_SUPPORTED")
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 0 {
		t.Fatalf("delete revert called NGP: %d", got)
	}
}

func TestDeleteCleanupSameCommit(t *testing.T) {
	e := newStepEnv(t)
	detector := e.createDirect(t, "Чистка ссылок")
	detectorID := extid.FromNGP(detector)
	streamID := extid.FromNGP(stepChannel + "/Streaming.0")
	seed := []ngp.KVRecord{}
	for _, uid := range []string{stepCamera, streamID, detectorID} {
		seed = append(seed, ngp.KVRecord{Key: unitver.Key(uid), Value: rawStep(t, map[string]any{
			"v": 1, "epoch": "clean001", "n": 1, "hashes": map[string]any{},
		})})
	}
	seed = append(seed, ngp.KVRecord{Key: unitver.Key(otherStepCamera), Value: rawStep(t, map[string]any{
		"v": 1, "epoch": "clean002", "n": 4, "hashes": map[string]any{},
		"props": map[string]any{"recordDetectorIds": []string{detectorID}},
	})})
	if _, err := e.conn.KVCommit(e.ctx, seed); err != nil {
		t.Fatal(err)
	}
	final := runCreation(t, e, []oprec.Item{deleteItem(t, stepCamera)})
	if final.Items[0].State != "ok" {
		t.Fatalf("delete cleanup = %+v", final.Items[0])
	}
	found := false
	for _, commit := range e.commits {
		removed := map[string]bool{}
		for _, record := range commit.GetRemoved() {
			removed[record.GetKey()] = true // ключи в форме NGP: ngp.EncodeKVKey
		}
		if !removed[ngp.EncodeKVKey(unitver.Key(stepCamera))] || !removed[ngp.EncodeKVKey(unitver.Key(streamID))] || !removed[ngp.EncodeKVKey(unitver.Key(detectorID))] {
			continue
		}
		set := map[string]bool{}
		for _, record := range commit.GetSet() {
			set[record.GetKey()] = true
			if record.GetKey() == ngp.EncodeKVKey(unitver.Key(otherStepCamera)) && strings.Contains(string(record.GetValue()), detectorID) {
				t.Fatalf("other camera still references deleted detector: %s", record.GetValue())
			}
		}
		if !set[ngp.EncodeKVKey(oprec.OpKey(final.ID))] || !set[ngp.EncodeKVKey(unitver.Key(otherStepCamera))] {
			t.Fatalf("cleanup and step result are not in one Commit: %v", commit)
		}
		found = true
	}
	if !found {
		t.Fatal("no single Commit with operation result, subtree removal and recordDetectorIds update")
	}
	records, err := unitver.New(unitver.Options{}).ReadKeys(e.ctx, e.conn, []string{otherStepCamera})
	if err != nil {
		t.Fatal(err)
	}
	if got := records[otherStepCamera].N; got != 5 {
		t.Fatalf("other camera version n = %d, want 5", got)
	}
}

func TestMoveServerAcceptExclude(t *testing.T) {
	e := newStepEnv(t)
	nodes, err := e.conn.FreeNodes(e.ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("FreeNodes = %v, err=%v", nodes, err)
	}
	name := nodes[0].Name
	domainID := stepDomainID(t, e)
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": domainID}), name)
	final := runCreation(t, e, []oprec.Item{item})
	if final.Items[0].State != "ok" {
		t.Fatalf("move accept = %+v", final.Items[0])
	}
	revertOp := stepOp(item)
	revertOp.RevertOf = &final.ID
	reverted := e.stepper(time.Second).Exec(e.ctx, e.conn, revertOp, item, oprun.Prepared{})
	assertStepCode(t, reverted, "ok", "")
	free, err := e.conn.FreeNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, node := range free {
		if node.Name == name {
			found = true
		}
	}
	if !found {
		t.Fatalf("node %s was not excluded on revert", name)
	}
}

// Г-1, стенд: после AddNode узел ~3 с не виден ни в EnumerateNodes, ни в корне ListUnits, после
// DropNode — ~0,1 с. Шаг move считается выполненным, только когда узел снова виден с нужным
// allocated: иначе пересборка индекса после шага теряет сервер и moveUnit отвечает 503.
func TestMoveWaitsUntilNodeVisible(t *testing.T) {
	e := newStepEnvOptions(t, data.OneDomain, fakengp.Options{NodeTransition: 300 * time.Millisecond})
	nodes, err := e.conn.FreeNodes(e.ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("FreeNodes = %v, err=%v", nodes, err)
	}
	name := nodes[0].Name
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": stepDomainID(t, e)}), name)
	accepted := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, accepted, "ok", "")
	assertNodeVisible(t, e, name, true)

	revertOp := stepOp(item)
	revertOp.RevertOf = &revertOp.ID
	item.Undo = accepted.Item.Undo
	dropped := e.stepper(time.Second).Exec(e.ctx, e.conn, revertOp, item, oprun.Prepared{})
	assertStepCode(t, dropped, "ok", "")
	assertNodeVisible(t, e, name, false)
}

// Г-1, стенд: узел бывает невидим после AddNode дольше срока вызова (8 с). Шаг тогда уходит в
// неизвестный исход, но разбор не должен ждать всё окно Resolve (120 с): проверка через moveRecheck.
func TestMoveLongTransitionRechecksSoon(t *testing.T) {
	e := newStepEnvOptions(t, data.OneDomain, fakengp.Options{NodeTransition: 700 * time.Millisecond})
	nodes, err := e.conn.FreeNodes(e.ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("FreeNodes = %v, err=%v", nodes, err)
	}
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": stepDomainID(t, e)}), nodes[0].Name)
	op := stepOp(item)
	stepper := e.stepper(120 * time.Second)
	callCtx, cancel := context.WithTimeout(e.ctx, 200*time.Millisecond)
	started := time.Now()
	result := stepper.Exec(callCtx, e.conn, op, item, oprun.Prepared{})
	cancel()
	if !result.Unknown || result.WaitUntil.IsZero() || result.WaitUntil.After(started.Add(5*time.Second)) {
		t.Fatalf("Exec при долгом переходе = Unknown %v, WaitUntil через %v", result.Unknown, time.Until(result.WaitUntil))
	}
	intent := oprec.Intent{Index: 0, Gen: 1, At: started}
	during := stepper.Resolve(e.ctx, e.conn, op, item, intent, time.Now())
	if !during.Unknown || during.WaitUntil.IsZero() || during.WaitUntil.After(time.Now().Add(5*time.Second)) {
		t.Fatalf("Resolve во время перехода = Unknown %v, WaitUntil через %v", during.Unknown, time.Until(during.WaitUntil))
	}
	time.Sleep(800 * time.Millisecond)
	after := stepper.Resolve(e.ctx, e.conn, op, item, intent, time.Now())
	assertStepCode(t, after, "ok", "")
}

func assertNodeVisible(t *testing.T, e *stepEnv, name string, allocated bool) {
	t.Helper()
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if node.Name == name {
			if node.Allocated != allocated {
				t.Fatalf("узел %s: allocated=%v, ждали %v", name, node.Allocated, allocated)
			}
			return
		}
	}
	t.Fatalf("узел %s не виден в EnumerateNodes сразу после шага move", name)
}

func TestFormatLongRunning(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/format-duration", `{"ms":120}`)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "format", "params": map[string]any{}}), extid.FromNGP(stepBlockVolume))
	started := time.Now()
	final := runCreation(t, e, []oprec.Item{item})
	if final.Items[0].State != "ok" || time.Since(started) < 80*time.Millisecond {
		t.Fatalf("format finished before MOUNTED: %+v, elapsed %v", final.Items[0], time.Since(started))
	}
	if !final.NoUndo {
		t.Fatal("format operation must be revertible:false")
	}
}

func TestFormatDoneIsNotFinished(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/format-duration", `{"ms":150}`)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "format", "params": map[string]any{}}), extid.FromNGP(stepBlockVolume))
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	states, err := e.conn.VolumesState(e.ctx, stepBlockStorage+"/MultimediaStorage", []string{stepBlockVolume})
	if err != nil || states[stepBlockVolume].State != "MOUNTED" {
		t.Fatalf("DONE treated as finished: states=%+v err=%v", states, err)
	}
}

func TestProbeInstant(t *testing.T) {
	e := newStepEnv(t)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "probe", "params": map[string]any{
		"connectionInfo": "192.0.2.190:80:u:p|UnknownVendor",
	}}), stepCamera)
	final := runCreation(t, e, []oprec.Item{item})
	if final.Items[0].State != "ok" || final.Items[0].Params["result"] == nil {
		t.Fatalf("probe = %+v", final.Items[0])
	}
}

// Г-4 (С-ЧТЕН, волна С2): Probe только читает, поэтому сбой или срок вызова — отказ шага, а не
// неизвестный исход. Иначе шаг ждал 120 с и перезапускался без конца: на стенде Probe недоступной
// камеры отвечает Internal через 10 с, дольше срока вызова 8 с.
func TestProbeFailureIsNotUnknown(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/fail-next", `{"method":"Probe","n":1}`)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "probe", "params": map[string]any{
		"connectionInfo": "10.1.2.3:80", "brand": "Axis",
	}}), stepCamera)
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	if result.Unknown || result.Reexec {
		t.Fatalf("probe failure left unknown: %+v", result)
	}
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
}

// Намерение probe без исхода (экземпляр упал во время вызова) перезапускается сразу: повтор чтения безопасен.
func TestProbeResolveReexecsWithoutWait(t *testing.T) {
	e := newStepEnv(t)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "probe", "params": map[string]any{
		"connectionInfo": "10.1.2.3:80", "brand": "Axis",
	}}), stepCamera)
	now := time.Now()
	result := e.stepper(time.Second).Resolve(e.ctx, e.conn, stepOp(item), item, oprec.Intent{At: now}, now)
	if !result.Reexec {
		t.Fatalf("probe resolve = %+v, want immediate reexec", result)
	}
}

func stepDomainID(t *testing.T, e *stepEnv) string {
	t.Helper()
	page, err := e.idx.List(index.Filter{Kinds: []string{"domain"}}, "", 10)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("domain = %v, err=%v", page.Items, err)
	}
	return page.Items[0].Entry.UID
}

// Т1-4: NGP удалил хранилище, но ответил ошибкой (на стенде — failed «fanout request has failed»,
// stand_t1_volumes.out.txt:112-113). Перечитывание показывает, что объекта нет: шаг выполнен.
func TestDeleteFailedButGoneIsOK(t *testing.T) {
	e := newStepEnv(t)
	entry, err := e.idx.Get(stepBlockStorage)
	if err != nil {
		t.Fatal(err)
	}
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":1,"after":true}`)
	e.server.ResetCalls()
	final := runCreation(t, e, []oprec.Item{deleteItem(t, stepBlockStorage)})
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 1 {
		t.Fatalf("ChangeConfig = %d, ожидали одно удаление", got)
	}
	if final.Items[0].State != "ok" {
		t.Fatalf("delete = %+v", final.Items[0])
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{entry.NGPUID}, 0)
	if err != nil || len(units) != 0 {
		t.Fatalf("хранилище осталось: %v %v", units, err)
	}
}
