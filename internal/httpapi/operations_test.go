package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func operationBody(id, version string, wait bool) string {
	return `{"idempotencyKey":"request-` + id + `","items":[{"uid":"` + patchCamera + `","patch":{"name":"Операция ` + id + `"}}],"expectedVersions":{"` + patchCamera + `":"` + version + `"},"wait":` + map[bool]string{true: "true", false: "false"}[wait] + `}`
}

func decodeOperation(t *testing.T, body string) map[string]any {
	t.Helper()
	var operation map[string]any
	if err := json.Unmarshal([]byte(body), &operation); err != nil {
		t.Fatal(err)
	}
	return operation
}

func TestOperationCreateWaitAndList(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodPost, "/operations", operationBody("wait", version, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("create wait: %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	op := decodeOperation(t, rec.Body.String())
	if op["state"] != "done" || op["ok"] != float64(1) || op["done"] != float64(1) || op["total"] != float64(1) ||
		op["single"] != false || op["finishedAt"] == nil || op["revertOf"] != nil || op["retryOf"] != nil || op["redoOf"] != nil {
		t.Fatalf("операция: %+v", op)
	}
	items := op["items"].([]any)
	item := items[0].(map[string]any)
	if item["targetId"] != patchCamera || item["state"] != "ok" || item["code"] != nil || item["version"] == "" {
		t.Fatalf("шаг: %+v", item)
	}
	list := doReq(e.h, http.MethodGet, "/operations?limit=1", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 || page.Items[0]["id"] != op["id"] {
		t.Fatalf("список: %s", list.Body)
	}
}

func TestOperationValidationVersionAndIdempotency(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"12345678","items":[],"expectedVersions":{}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	rec = doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"12345678","items":[{"uid":"`+patchCamera+`","patch":{"name":"x"}}],"expectedVersions":{}}`)
	wantProblem(t, rec, http.StatusPreconditionRequired, "PRECONDITION_REQUIRED")
	rec = doReq(e.h, http.MethodPost, "/operations", operationBody("stale", "stale-version", false))
	wantProblem(t, rec, http.StatusPreconditionFailed, "VERSION_MISMATCH")

	body := operationBody("idem", version, false)
	first := doReq(e.h, http.MethodPost, "/operations", body)
	if first.Code != http.StatusAccepted {
		t.Fatalf("первый запрос: %d %s", first.Code, first.Body)
	}
	id := decodeOperation(t, first.Body.String())["id"]
	calls := e.changeCalls()
	second := doReq(e.h, http.MethodPost, "/operations", body)
	if second.Code != http.StatusAccepted || decodeOperation(t, second.Body.String())["id"] != id || e.changeCalls() != calls {
		t.Fatalf("повтор: %d %s; ChangeConfig %d → %d", second.Code, second.Body, calls, e.changeCalls())
	}
}

func TestCancelOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	op := e.seedOperation(t, "cancel", "running", []string{"wait", "wait"})
	rec := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/cancel", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	got := decodeOperation(t, rec.Body.String())
	if got["state"] != "done" || got["finishedAt"] == nil || got["cancelled"] != float64(2) || got["done"] != float64(2) {
		t.Fatalf("после отмены: %+v", got)
	}
	wantProblem(t, doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/cancel", ""), http.StatusConflict, "BUSY")
	wantProblem(t, doReq(e.h, http.MethodPost, "/operations/missing/cancel", ""), http.StatusNotFound, "NOT_FOUND")
}

func TestRetryFailedOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	op := e.seedOperation(t, "retry", "done", []string{"ok", "fail", "wait"})
	rec := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/retry-failed", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	got := decodeOperation(t, rec.Body.String())
	if got["retryOf"] != op.ID || got["state"] != "running" || got["total"] != float64(1) {
		t.Fatalf("повтор: %+v", got)
	}
	wantProblem(t, doReq(e.h, http.MethodPost, "/operations/missing/retry-failed", ""), http.StatusNotFound, "NOT_FOUND")
}

func TestRevertAndRedoOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	op := e.seedOperation(t, "revert", "done", []string{"ok"})
	revert := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/revert", "")
	if revert.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", revert.Code, revert.Body)
	}
	revertOp := decodeOperation(t, revert.Body.String())
	if revertOp["revertOf"] != op.ID {
		t.Fatalf("revertOf: %+v", revertOp)
	}
	e.finishOperation(t, revertOp["id"].(string))
	redo := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/redo", "")
	if redo.Code != http.StatusAccepted {
		t.Fatalf("redo: %d %s", redo.Code, redo.Body)
	}
	if got := decodeOperation(t, redo.Body.String()); got["redoOf"] != op.ID {
		t.Fatalf("redoOf: %+v", got)
	}
}

func TestConcurrentRevertOneWins(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	op := e.seedOperation(t, "revert-race", "done", []string{"ok"})
	start := make(chan struct{})
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			codes <- doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/revert", "").Code
		}()
	}
	close(start)
	first, second := <-codes, <-codes
	if !((first == http.StatusAccepted && second == http.StatusConflict) || (first == http.StatusConflict && second == http.StatusAccepted)) {
		t.Fatalf("коды гонки: %d, %d", first, second)
	}
}

func TestPatchWritesSingleOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	e.ngp.resetKVCommits()
	rec := e.patch(patchCamera, version, `{"name":"Одиночная"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	if got := e.ngp.kvCommitCount(); got != 1 {
		t.Fatalf("Commit итога одиночной правки = %d, ожидали один", got)
	}
	list := doReq(e.h, http.MethodGet, "/operations", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 {
		t.Fatalf("список: %s", list.Body)
	}
	op := page.Items[0]
	if op["single"] != true || op["state"] != "done" || op["total"] != float64(1) {
		t.Fatalf("single: %+v", op)
	}
}

func TestRevertRedoRestoresValues(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	res := doReq(e.h, http.MethodPost, "/operations", operationBody("before-after", version, true))
	if res.Code != http.StatusOK {
		t.Fatalf("create: %d %s", res.Code, res.Body)
	}
	id := decodeOperation(t, res.Body.String())["id"].(string)
	revert := doReq(e.h, http.MethodPost, "/operations/"+id+"/revert", "")
	if revert.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", revert.Code, revert.Body)
	}
	revertID := decodeOperation(t, revert.Body.String())["id"].(string)
	e.waitOperation(t, revertID)
	got, _ := e.get(t, patchCamera)
	if got["name"] != "Главный вход" {
		t.Fatalf("после отката: %v", got["name"])
	}
	redo := doReq(e.h, http.MethodPost, "/operations/"+id+"/redo", "")
	if redo.Code != http.StatusAccepted {
		t.Fatalf("redo: %d %s", redo.Code, redo.Body)
	}
	redoID := decodeOperation(t, redo.Body.String())["id"].(string)
	e.waitOperation(t, redoID)
	got, _ = e.get(t, patchCamera)
	if got["name"] != "Операция before-after" {
		t.Fatalf("после повтора: %v", got["name"])
	}
	back := doReq(e.h, http.MethodPost, "/operations/"+redoID+"/revert", "")
	if back.Code != http.StatusAccepted {
		t.Fatalf("откат повтора: %d %s", back.Code, back.Body)
	}
	e.waitOperation(t, decodeOperation(t, back.Body.String())["id"].(string))
	got, _ = e.get(t, patchCamera)
	if got["name"] != "Главный вход" {
		t.Fatalf("после отката повтора: %v", got["name"])
	}
}

func TestSinglePatchRevertRedoRestoresValues(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	if rec := e.patch(patchCamera, version, `{"name":"Первое"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	operations := doReq(e.h, http.MethodGet, "/operations", "")
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(operations.Body.Bytes(), &page); err != nil || len(page.Items) == 0 {
		t.Fatalf("список: %s", operations.Body)
	}
	id := page.Items[0]["id"].(string)
	revert := doReq(e.h, http.MethodPost, "/operations/"+id+"/revert", "")
	if revert.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", revert.Code, revert.Body)
	}
	e.waitOperation(t, decodeOperation(t, revert.Body.String())["id"].(string))
	got, _ := e.get(t, patchCamera)
	if got["name"] != "Главный вход" {
		t.Fatalf("после отката single: %v", got["name"])
	}
	redo := doReq(e.h, http.MethodPost, "/operations/"+id+"/redo", "")
	if redo.Code != http.StatusAccepted {
		t.Fatalf("redo: %d %s", redo.Code, redo.Body)
	}
	e.waitOperation(t, decodeOperation(t, redo.Body.String())["id"].(string))
	got, _ = e.get(t, patchCamera)
	if got["name"] != "Первое" {
		t.Fatalf("после redo single: %v", got["name"])
	}
}

func TestCreateUnitMotionFactory(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"idempotencyKey":"create-motion","items":[{"uid":"` + patchCamera + `","createUnit":{"kind":"det","name":"Новый","properties":{"detectorKind":"motion","sensitivity":5}}}],"expectedVersions":{}}`
	res := doReq(e.h, http.MethodPost, "/operations", body)
	if res.Code != http.StatusAccepted {
		t.Fatalf("createUnit: %d %s", res.Code, res.Body)
	}
	op := decodeOperation(t, res.Body.String())
	id := op["id"].(string)
	done := e.waitOperation(t, id)
	items := done["items"].([]any)
	created := items[0].(map[string]any)["createdId"]
	if created == nil {
		t.Fatalf("нет createdId: %+v", done)
	}
	unit := doReq(e.h, http.MethodGet, "/units/"+created.(string), "")
	if unit.Code != http.StatusOK {
		t.Fatalf("созданный детектор: %d %s", unit.Code, unit.Body)
	}
}

func (e *patchEnv) waitOperation(t *testing.T, id string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := doReq(e.h, http.MethodGet, "/operations/"+id, "")
		if rec.Code == http.StatusOK {
			op := decodeOperation(t, rec.Body.String())
			if op["state"] == "done" {
				return op
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("операция %s не завершилась: %s", id, rec.Body)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestCreatedUnitVisibleOnOtherInstance(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	other := e.secondInstance(t)
	if rec := doReq(other, http.MethodGet, "/units/"+patchCamera, ""); rec.Code != http.StatusOK {
		t.Fatalf("прогрев индекса другого экземпляра: %d %s", rec.Code, rec.Body)
	}
	body := `{"idempotencyKey":"create-other-instance","items":[{"uid":"` + patchCamera + `","createUnit":{"kind":"det","name":"Другой","properties":{"detectorKind":"motion","sensitivity":5}}}],"expectedVersions":{}}`
	res := doReq(e.h, http.MethodPost, "/operations", body)
	if res.Code != http.StatusAccepted {
		t.Fatalf("createUnit: %d %s", res.Code, res.Body)
	}
	id := decodeOperation(t, res.Body.String())["id"].(string)
	done := e.waitOperation(t, id)
	created := done["items"].([]any)[0].(map[string]any)["createdId"].(string)
	got := doReq(other, http.MethodGet, "/units/"+created, "")
	if got.Code != http.StatusOK {
		t.Fatalf("createdId на другом экземпляре: %d %s", got.Code, got.Body)
	}
	var unit map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &unit); err != nil || unit["parentId"] != patchCamera {
		t.Fatalf("созданный детектор: %s", got.Body)
	}
}

func TestOperationRoutesKeepPauseResumeOut(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, suffix := range []string{"pause", "resume"} {
		rec := doReq(e.h, http.MethodPost, "/operations/some-id/"+suffix, "")
		wantProblem(t, rec, http.StatusNotFound, "NO_ROUTE")
	}
}

func (e *patchEnv) seedOperation(t *testing.T, id, state string, states []string) oprec.Op {
	t.Helper()
	now := time.Now()
	op := oprec.Op{V: 1, ID: id, Actor: "root", CreatedAt: now, State: "running"}
	for i, state := range states {
		op.Items = append(op.Items, oprec.Item{Index: i, TargetID: patchCamera, Action: "patch", State: state, Version: "version-1"})
	}
	created, _, err := e.records.Create(e.ctx, e.conn, op, oprec.Idem{Key: oprec.IdemKey("root", id), BodyHash: oprec.BodyHash(id), At: now}, nil, "test")
	if err != nil || !created {
		t.Fatalf("seed Create: %v %v", created, err)
	}
	if state == "done" {
		e.finishOperation(t, id)
	}
	stored, err := e.records.Read(e.ctx, e.conn, id)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func (e *patchEnv) finishOperation(t *testing.T, id string) {
	t.Helper()
	op, err := e.records.Read(e.ctx, e.conn, id)
	if err != nil {
		t.Fatal(err)
	}
	history, err := e.records.ReadHistory(e.ctx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.records.Finish(e.ctx, e.conn, op, op.Revision, history, time.Now()); err != nil {
		t.Fatal(err)
	}
}
