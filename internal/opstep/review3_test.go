package opstep_test

import (
	"encoding/json"
	"github.com/romarus-top/configurator-backend/internal/opstep"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitid"
)

func TestDeleteReadErrorIsRetried(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/fail-next", `{"method":"ListUnitsStream","n":1}`)
	item := deleteItem(t, stepCamera)
	_, err := e.stepper(time.Second).Prepare(e.ctx, e.conn, stepOp(item), item)
	if err != nil {
		t.Fatalf("одиночный сбой чтения не дочитан повтором: %v", err)
	}
}

func TestCompensateReadErrorIsRetried(t *testing.T) {
	e := newStepEnv(t)
	created := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(""))})
	item := created.Items[0]
	item.Action = "removed"
	postStepControl(t, e, "/control/fail-next", `{"method":"ListUnitsStream","n":1}`)
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, created, item, oprun.Prepared{})
	if result.Unknown || result.Item.State != "ok" {
		t.Fatalf("одиночный сбой чтения не дочитан повтором: %+v", result)
	}
}

func TestFormatNotMountedAfterQNoReformat(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/format-duration", `{"ms":60000}`)
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "format", "params": map[string]any{}}), extid.FromNGP(stepBlockVolume))
	formatted, err := e.conn.FormatVolumes(e.ctx, stepBlockStorage+"/MultimediaStorage", []string{stepBlockVolume})
	if err != nil || formatted[stepBlockVolume] != "DONE" {
		t.Fatalf("start formatting: result=%v err=%v", formatted, err)
	}
	e.server.ResetCalls()
	intent := oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-2 * time.Second)}
	result := e.stepper(time.Second).Resolve(e.ctx, e.conn, stepOp(item), item, intent, time.Now())
	if result.Reexec {
		t.Fatal("not mounted after Q causes reformat")
	}
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "unknownOutcome" {
		t.Fatalf("format failure params = %v", result.Item.Params)
	}
	if got := e.server.Calls()[archiveServiceFormatVolumes]; got != 0 {
		t.Fatalf("FormatVolumes repeated: %d", got)
	}
}

func TestFormatFailureCodeContract(t *testing.T) {
	e := newStepEnv(t)
	result, err := e.conn.Remove(e.ctx, []ngp.UnitRemove{{UID: stepBlockVolume, Type: "ArchiveVolume"}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("remove volume: result=%+v err=%v", result, err)
	}
	item := withItemTarget(stepItem(t, "action", map[string]any{"id": "format", "params": map[string]any{}}), extid.FromNGP(stepBlockVolume))
	got := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, got, "fail", "UPSTREAM_UNAVAILABLE")
	if got.Item.Params["reason"] != "NOT_FOUND" {
		t.Fatalf("format failure reason = %v", got.Item.Params)
	}
}

// Д1-3: адреса, за которыми нет узла, — статус FAILED (без адресов неизвестное имя — INVALID_ARGUMENT,
// TestMoveAddNodeUnknownEndpointsFails).
func TestMoveFailureCodeContract(t *testing.T) {
	e := newStepEnv(t)
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": stepDomainID(t, e), "endpoints": []string{"192.0.2.1:20111"}}), "missing-node")
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "FAILED" {
		t.Fatalf("move failure reason = %v", result.Item.Params)
	}
}

func TestAddedFailureCodeContract(t *testing.T) {
	e := newStepEnv(t)
	properties := cameraProperties("")
	properties["archiveId"] = "missing-archive"
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", properties)})
	item := final.Items[0]
	if item.State != "fail" || item.Code == nil || *item.Code != "UPSTREAM_UNAVAILABLE" {
		t.Fatalf("added failure = %+v", item)
	}
	if item.Params["reason"] != "CONFIG_ERROR_NOT_FOUND" || item.Params["description"] == nil {
		t.Fatalf("added failure params = %v", item.Params)
	}
}

func TestCompensationIndexUniqueAcrossRows(t *testing.T) {
	e := newStepEnv(t)
	first := createRootItem(t, "camera", cameraProperties(""))
	firstDetector := createStep(t, "Отказ в первой строке")
	firstDetector.TargetID = stepServer
	firstDetector.ParentRef = parentRef(0)
	second := createRootItem(t, "camera", cameraProperties(""))
	second.Row = rowNumber(1)
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":2}`)
	final := runCreation(t, e, []oprec.Item{first, firstDetector, second})
	seen := map[int]bool{}
	for _, item := range final.Items {
		if seen[item.Index] {
			t.Fatalf("duplicate step index %d: %+v", item.Index, final.Items)
		}
		seen[item.Index] = true
	}
	if len(final.Items) != 4 || final.Items[3].Action != "removed" || final.Items[3].Index != 3 {
		t.Fatalf("compensation is not appended globally: %+v", final.Items)
	}
}

func TestIdentifierTakenKeepsForeignReserve(t *testing.T) {
	e := newStepEnv(t)
	n, err := unitid.NextFree(e.ctx, e.idx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := unitid.Reserve(e.ctx, e.conn, n, "op/foreign"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unitid.Release(e.ctx, e.conn, n, "op/foreign") })
	final := runCreation(t, e, []oprec.Item{createRootItem(t, "camera", cameraProperties(strconv.Itoa(n)))})
	if final.Items[0].Code == nil || *final.Items[0].Code != "IDENTIFIER_TAKEN" {
		t.Fatalf("identifier result = %+v", final.Items[0])
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, record := range records {
		if record.Key == unitid.Key(n) && record.Revision != "" && strings.Contains(string(record.Value), "op/foreign") {
			found = true
		}
	}
	if !found {
		t.Fatal("IDENTIFIER_TAKEN removed the foreign reservation")
	}
}

func TestLegacy12DoesNotCompensateOrDeleteReserve(t *testing.T) {
	e := newStepEnv(t)
	const key = "ids/camera/1"
	if _, err := e.conn.KVCommit(e.ctx, []ngp.KVRecord{{Key: key, Value: []byte(`{"owner":"op/foreign"}`)}}); err != nil {
		t.Fatal(err)
	}
	patch := stepItem(t, "patch", map[string]any{"name": "Правка 1.2"})
	detector := createStep(t, "Детектор 1.2")
	final := runCreation(t, e, []oprec.Item{patch, detector})
	if len(final.Items) != 2 || final.Items[0].State != "ok" || final.Items[1].State != "ok" {
		t.Fatalf("legacy operation changed: %+v", final.Items)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: key}}, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, record := range records {
		if record.Key == key && record.Revision != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("legacy operation removed a foreign key")
	}
}

const archiveServiceFormatVolumes = "/axxonsoft.bl.archive.ArchiveService/FormatVolumes"

// Резерв номера созданной камеры остаётся после строки (ADR-020, п. 5): индекс исполнителя камеру
// ещё не видит, и снятый резерв отдавал тот же номер следующей строке запроса (сценарий A4, 20 камер).
// Снимает резерв удаление камеры (ADR-021, п. 5).
func TestCreatedCameraKeepsReserve(t *testing.T) {
	e := newStepEnv(t)
	root := createRootItem(t, "camera", cameraProperties(""))
	root.Row = rowNumber(0)
	final := runCreation(t, e, []oprec.Item{root})
	if final.Items[0].State != "ok" {
		t.Fatalf("создание = %+v", final.Items)
	}
	var undo map[string]any
	if err := json.Unmarshal(final.Items[0].Undo.Before, &undo); err != nil {
		t.Fatalf("резерв строки: %v (%s)", err, final.Items[0].Undo.Before)
	}
	identifier, _ := undo["identifier"].(string)
	n, err := strconv.Atoi(identifier)
	if err != nil || n < 1 {
		t.Fatalf("номер строки = %q", identifier)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitid.Key(n)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) == 0 || records[0].Revision == "" {
		t.Fatalf("резерв %s снят после успешного создания", unitid.Key(n))
	}
}

// Две строки камеры без номера в одной операции получают разные номера, даже если NextFree
// ещё не видит резерв первой: владелец резерва — шаг, а не вся операция (сценарий A4, 20 камер).
func TestTwoCameraRowsGetDistinctReserves(t *testing.T) {
	e := newStepEnv(t)
	first := createRootItem(t, "camera", cameraProperties(""))
	first.Row = rowNumber(0)
	second := createRootItem(t, "camera", cameraProperties(""))
	second.Index = 1
	second.Row = rowNumber(1)
	op := oprec.Op{ID: "op-two-rows", Items: []oprec.Item{first, second}}
	stepper := opstep.New(e.idx, time.Second)
	numbers := map[string]bool{}
	for _, item := range op.Items {
		prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
		if err != nil || prepared.Final != nil || len(prepared.Before) != 1 {
			t.Fatalf("prepare шага %d: %+v %v", item.Index, prepared, err)
		}
		numbers[prepared.Before[0]] = true
	}
	if len(numbers) != 2 {
		t.Fatalf("строки получили один номер: %v", numbers)
	}
}
