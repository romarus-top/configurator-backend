package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opplan"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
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

// TestOperationListLimit: limit вне 1…1000 — VALIDATION_FAILED, чужой курсор — INVALID_CURSOR
// (../consolem/tests/api-pages.js:29-49).
func TestOperationListLimit(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, raw := range []string{"0", "1001", "-1", "abc"} {
		rr := doReq(e.h, http.MethodGet, "/operations?limit="+raw, "")
		requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "limit")
	}
	for _, raw := range []string{"1", "1000"} {
		if rr := doReq(e.h, http.MethodGet, "/operations?limit="+raw, ""); rr.Code != http.StatusOK {
			t.Fatalf("limit=%s: %d %s", raw, rr.Code, rr.Body)
		}
	}
	rr := doReq(e.h, http.MethodGet, "/operations?limit=1&cursor=foreign", "")
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "INVALID_CURSOR", "cursor")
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
	e.operations.CancelWait = time.Millisecond // исполнителя у засеянной операции нет: ждать некого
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

func TestOperationStepperResolveUsesCurrentIndexAfterTakeover(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source = NewLiveIndexSource(cache, e.conn, e.versions, nil)
	stepper.Sessions = NewDevLogin(e.conn, "root", devPassword, time.Now)
	item := oprec.Item{
		Index: 0, TargetID: patchCamera, Action: "patch",
		Req: json.RawMessage(`{"name":"Главный вход"}`),
		Undo: oprec.Undo{
			Before: json.RawMessage(`{"name":"Прежнее имя"}`),
			After:  json.RawMessage(`{"name":"Главный вход"}`),
		},
	}
	op := oprec.Op{ID: "foreign-operation", Actor: "root", State: "running", Items: []oprec.Item{item}}
	result := stepper.Resolve(e.ctx, e.conn, op, item, oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-time.Second)}, time.Now())
	if result.Unknown || result.Item.State != "ok" {
		t.Fatalf("разбор на новом владельце без Register: %+v", result)
	}
}

type goneUpdateIndexSource struct{ IndexSource }

func (goneUpdateIndexSource) Update(context.Context, ngp.Session, func(*index.Index) *index.Index) (old, updated *index.Index, err error) {
	return nil, nil, index.ErrGone
}

func TestRefreshCreatedAllowsGoneSharedCache(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewLiveIndexSource(cache, e.conn, e.versions, nil)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	stepper := NewOperationStepper(time.Second)
	stepper.Source = goneUpdateIndexSource{IndexSource: source}
	stepper.Records = e.records
	op := oprec.Op{ID: "cache-gone", Actor: "root"}
	stepper.Register(op, idx, nil, session)
	if err := stepper.refreshCreated(e.ctx, e.conn, op); err != nil {
		t.Fatalf("обновление byOp при сброшенном общем кэше: %v", err)
	}
}

type laggingCreateKV struct {
	*ngp.Conn
	mu  sync.Mutex
	lag bool
}

func (k *laggingCreateKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	result, err := k.Conn.KVCommit(ctx, set)
	if err == nil && !result.Conflict {
		k.mu.Lock()
		k.lag = true
		k.mu.Unlock()
	}
	return result, err
}

func (k *laggingCreateKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	records, err := k.Conn.KVGet(ctx, items, stripped)
	k.mu.Lock()
	lag := k.lag
	k.mu.Unlock()
	if err != nil || !lag {
		return records, err
	}
	filtered := records[:0]
	for _, record := range records {
		if !strings.HasPrefix(record.Key, oprec.OpPrefix) {
			filtered = append(filtered, record)
		}
	}
	return filtered, nil
}

func TestCreateOperationDoesNotReadBackFromLaggingReplica(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	stepper := NewOperationStepper(time.Second)
	stepper.Source = e.source
	stepper.Sessions = e.sessions
	stepper.Records = e.records
	e.runner.Stepper = stepper
	service := &OperationService{
		Records: e.records, Runner: e.runner, KV: &laggingCreateKV{Conn: e.conn},
		Source: e.source, Catalog: kinds.Default(), Stepper: stepper,
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/operations", strings.NewReader(operationBody("lagging-create", version, false))).WithContext(e.ctx)
	_, status, err := service.create(req, session)
	if err != nil || status != http.StatusAccepted {
		t.Fatalf("создание при отставании read-your-write: status=%d err=%v", status, err)
	}
}

func TestCreateOperationWaitOnLaggingReplica(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	stepper := NewOperationStepper(time.Second)
	stepper.Source = e.source
	stepper.Sessions = e.sessions
	stepper.Records = e.records
	e.runner.Stepper = stepper
	service := &OperationService{
		Records: e.records, Runner: e.runner, KV: &laggingCreateKV{Conn: e.conn},
		Source: e.source, Catalog: kinds.Default(), Stepper: stepper,
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/operations", strings.NewReader(operationBody("lagging-wait", version, true))).WithContext(e.ctx)
	value, status, err := service.create(req, session)
	if err != nil || status != http.StatusOK {
		t.Fatalf("wait:true при отставании реплики: status=%d err=%v", status, err)
	}
	op := value.(map[string]any)
	if op["state"] != "done" {
		t.Fatalf("wait:true вернул state=%v вместо done", op["state"])
	}
}

func TestOperationStepperForgetsFinishedOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	stepper := e.runner.Stepper.(*OperationStepper)
	e.runner.OnDone = stepper.Forget
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodPost, "/operations", operationBody("forget-finished", version, true))
	if rec.Code != http.StatusOK {
		t.Fatalf("create wait: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	stepper.mu.RLock()
	defer stepper.mu.RUnlock()
	_, byOp := stepper.byOp[op["id"].(string)]
	_, byActor := stepper.byActor["root"]
	_, secrets := stepper.secrets[op["id"].(string)]
	_, sessions := stepper.sessions[op["id"].(string)]
	if byOp || byActor || secrets || sessions {
		t.Fatalf("записи завершённой операции остались: byOp=%v byActor=%v secrets=%v sessions=%v", byOp, byActor, secrets, sessions)
	}
}

// Строка POST /operations {uid, action, params} — шаг "action" с {id, params}, как у runUnitAction:
// исполнитель (opstep.execAction) и захват format (formatRunning) читают именно такую форму.
func TestBuildOperationActionItem(t *testing.T) {
	format := "format"
	plan := opplan.Plan{Items: []opplan.Item{{Request: opplan.OperationItemRequest{UID: "vol-1", Action: &format, Params: map[string]any{"quick": true}}}}}
	op, _ := buildOperation(plan, "root", time.Unix(0, 0))
	item := op.Items[0]
	if item.Action != "action" {
		t.Fatalf("Action = %q, want action", item.Action)
	}
	var req struct {
		ID     string         `json:"id"`
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(item.Req, &req); err != nil {
		t.Fatalf("Req: %v (%s)", err, item.Req)
	}
	if req.ID != "format" || req.Params["quick"] != true {
		t.Fatalf("Req = %s", item.Req)
	}
}

// Г-1, стенд: шаг move ушёл в неизвестный исход, Resolve нашёл узел в домене и закрыл шаг ok.
// Индекс после такого шага должен обновиться так же, как после Exec: иначе moveUnit отвечает
// по старому индексу allocated=false.
func TestOperationStepperResolveRefreshesIndex(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewLiveIndexSource(cache, e.conn, e.versions, nil)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	free, err := e.conn.FreeNodes(e.ctx)
	if err != nil || len(free) == 0 {
		t.Fatalf("FreeNodes = %v, %v", free, err)
	}
	node := free[0].Name
	entry, ok := idx.ByNGP("hosts/" + node)
	if !ok || entry.Kind != "server" {
		t.Fatalf("в индексе нет сервера %s: %+v", node, entry)
	}
	serverID := entry.UID
	if status, err := e.conn.AddNode(e.ctx, node, nil); err != nil || status != "OK" {
		t.Fatalf("AddNode = %q, %v", status, err)
	}

	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source = source
	stepper.Records = e.records
	item := oprec.Item{Index: 0, TargetID: node, Action: "move",
		Req: json.RawMessage(`{"parentId":"` + entry.DomainID + `"}`)}
	op := oprec.Op{ID: "resolve-move", Actor: "root", State: "running", Items: []oprec.Item{item}}
	stepper.Register(op, idx, nil, session)
	result := stepper.Resolve(e.ctx, e.conn, op, item, oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-time.Second)}, time.Now())
	if result.Unknown || result.Item.State != "ok" {
		t.Fatalf("Resolve = %+v", result)
	}
	updated, err := source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	got, err := updated.Get(serverID)
	if err != nil || got.Properties["allocated"] != true {
		t.Fatalf("после Resolve сервер в индексе: %+v, %v", got.Properties, err)
	}
}

// Р-П5-1 (приёмка этапа С): шаг подставляет пересобранный индекс в общий кэш раньше события NGP.
// Пересборка по событию потом видит ноль изменений, поэтому разницу обязан отдать в поток сам шаг.
func TestOperationStepperRefreshPublishesChanges(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewLiveIndexSource(cache, e.conn, e.versions, nil)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	free, err := e.conn.FreeNodes(e.ctx)
	if err != nil || len(free) == 0 {
		t.Fatalf("FreeNodes = %v, %v", free, err)
	}
	node := free[0].Name
	entry, ok := idx.ByNGP("hosts/" + node)
	if !ok {
		t.Fatalf("в индексе нет сервера %s", node)
	}
	if status, err := e.conn.AddNode(e.ctx, node, nil); err != nil || status != "OK" {
		t.Fatalf("AddNode = %q, %v", status, err)
	}

	publisher := &recordingPublisher{}
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source = source
	stepper.Records = e.records
	stepper.Publisher = publisher
	item := oprec.Item{Index: 0, TargetID: node, Action: "move",
		Req: json.RawMessage(`{"parentId":"` + entry.DomainID + `"}`)}
	op := oprec.Op{ID: "refresh-publish", Actor: "root", State: "running", Items: []oprec.Item{item}}
	stepper.Register(op, idx, nil, session)
	result := stepper.Resolve(e.ctx, e.conn, op, item, oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-time.Second)}, time.Now())
	if result.Unknown || result.Item.State != "ok" {
		t.Fatalf("Resolve = %+v", result)
	}
	if !publisher.changed(entry.UID) {
		t.Fatalf("разница пересборки после шага не отдана в поток: %+v", publisher.changes)
	}
}

// К3 (Р8): без возможности ruleSteps шаг createRule — отказ шага NOT_SUPPORTED, остальные шаги
// выполняются (../consolem/api/openapi.json, Capabilities.features.ruleSteps; ../consolem/tests/api-bulk.js:117).
func TestCreateRuleStepNotSupported(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	body := `{"idempotencyKey":"create-rule-step","items":[` +
		`{"uid":"` + patchCamera + `","patch":{"name":"Правка рядом с правилом"}},` +
		`{"uid":"` + patchCamera + `","createRule":{"name":"Без шагов правил","enabled":true,"steps":[]}}],` +
		`"expectedVersions":{"` + patchCamera + `":"` + version + `"},"wait":true}`
	rec := doReq(e.h, http.MethodPost, "/operations", body)
	if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
		t.Fatalf("операция: %d %s", rec.Code, rec.Body)
	}
	op := e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	items := op["items"].([]any)
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	if first["state"] != "ok" || second["state"] != "fail" || second["code"] != "NOT_SUPPORTED" {
		t.Fatalf("шаги: %+v", items)
	}
	if _, named := second["rules"]; named {
		if rules, _ := second["rules"].([]any); len(rules) > 0 {
			t.Fatalf("шаг createRule называет правила: %+v", second)
		}
	}
}

// К5 (С4): папку, в которую ещё не выполненный шаг folders кладёт объект, удалить нельзя — 409 BUSY
// с params.targetId папки; переименовать можно (../consolem/tests/api-hardware.js:375-389).
func TestDeleteFolderHeldByPendingFoldersStep(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	op := oprec.Op{V: 1, ID: "op-folder-step", Actor: "root", CreatedAt: time.Now(), State: "running", Items: []oprec.Item{
		{Index: 0, TargetID: patchCamera, Action: "folders", Req: json.RawMessage(`["` + moveFolderID + `"]`), State: "wait"},
	}}
	if created, _, err := e.records.Create(e.ctx, e.conn, op, oprec.Idem{}, nil, "test"); err != nil || !created {
		t.Fatalf("seed Create: %v %v", created, err)
	}
	_, version := e.get(t, moveFolderID)
	ifMatch := map[string]string{"If-Match": `"` + version + `"`}
	del := doReqHeader(e.h, http.MethodDelete, "/units/"+moveFolderID, "", ifMatch)
	wantProblem(t, del, http.StatusConflict, "BUSY")
	var body struct {
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(del.Body.Bytes(), &body); err != nil || body.Params["targetId"] != moveFolderID {
		t.Fatalf("params: %s", del.Body)
	}
	rename := doReqHeader(e.h, http.MethodPatch, "/units/"+moveFolderID, `{"name":"Переименована"}`,
		map[string]string{"If-Match": `"` + version + `"`, "Content-Type": "application/merge-patch+json"})
	// У папки набора patchEnv имя не пишется (422 NOT_SUPPORTED /name); захват его не меняет — не 409.
	if rename.Code == http.StatusConflict {
		t.Fatalf("переименование занято: %d %s", rename.Code, rename.Body)
	}
}
