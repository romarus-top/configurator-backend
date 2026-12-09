package httpapi

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// Т13, ответ владельца контракта 105437Z: стопка отмены своя у каждого пользователя,
// список — все операции с автором; чужие cancel и retry-failed — по праву на объекты.

// seedForeign — завершённая (или идущая) операция другого пользователя.
func (e *patchEnv) seedForeign(t *testing.T, id, actor, state string, states []string) oprec.Op {
	t.Helper()
	now := time.Now()
	op := oprec.Op{V: 1, ID: id, Actor: actor, CreatedAt: now, State: "running"}
	for i, s := range states {
		op.Items = append(op.Items, oprec.Item{Index: i, TargetID: patchCamera, Action: "patch", State: s, Version: "version-1"})
	}
	created, _, err := e.records.Create(e.ctx, e.conn, op, oprec.Idem{Key: oprec.IdemKey(actor, id), BodyHash: oprec.BodyHash(id), At: now}, nil, "test")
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

func TestForeignRevertRedoNotOwn(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	op := e.seedForeign(t, "foreign-revert", "alice", "done", []string{"ok"})
	got := decodeOperation(t, doReq(e.h, http.MethodGet, "/operations/"+op.ID, "").Body.String())
	if got["actor"] != "alice" || got["revertible"] != false {
		t.Fatalf("чужая операция в ответе: actor=%v revertible=%v", got["actor"], got["revertible"])
	}
	for _, action := range []string{"revert", "redo"} {
		rec := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/"+action, "")
		wantProblem(t, rec, http.StatusConflict, "NOT_REVERTIBLE")
		if params := decodeOperation(t, rec.Body.String())["params"].(map[string]any); params["reason"] != "notOwn" {
			t.Fatalf("%s чужой: причина %v", action, params["reason"])
		}
	}
	// Своя операция поверх чужой — верхняя в своей стопке.
	own := e.seedOperation(t, "own-after-foreign", "done", []string{"ok"})
	if got := decodeOperation(t, doReq(e.h, http.MethodGet, "/operations/"+own.ID, "").Body.String()); got["actor"] != "root" || got["revertible"] != true {
		t.Fatalf("своя операция: actor=%v revertible=%v", got["actor"], got["revertible"])
	}
}

func TestForeignRetryIsOperationOfRetrier(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	op := e.seedForeign(t, "foreign-retry", "alice", "done", []string{"ok", "fail"})
	rec := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/retry-failed", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry чужой с правом: %d %s", rec.Code, rec.Body)
	}
	if got := decodeOperation(t, rec.Body.String()); got["retryOf"] != op.ID || got["actor"] != "root" {
		t.Fatalf("повтор — операция того, кто повторил: %+v", got)
	}
}

type noSetupRights struct{}

func (noSetupRights) CanSetupDevices(context.Context) (bool, error) { return false, nil }

func TestForeignCancelRetryWithoutRightsDenied(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	e.runner.Stepper = nil
	e.operations.Rights = noSetupRights{}
	e.operations.CancelWait = time.Millisecond
	running := e.seedForeign(t, "foreign-cancel", "alice", "running", []string{"wait"})
	wantProblem(t, doReq(e.h, http.MethodPost, "/operations/"+running.ID+"/cancel", ""), http.StatusForbidden, "PERMISSION_DENIED")
	failed := e.seedForeign(t, "foreign-retry-denied", "alice", "done", []string{"fail"})
	wantProblem(t, doReq(e.h, http.MethodPost, "/operations/"+failed.ID+"/retry-failed", ""), http.StatusForbidden, "PERMISSION_DENIED")
	// Свою операцию отменяют без проверки права.
	own := e.seedOperation(t, "own-cancel", "running", []string{"wait"})
	if rec := doReq(e.h, http.MethodPost, "/operations/"+own.ID+"/cancel", ""); rec.Code != http.StatusOK {
		t.Fatalf("cancel своей: %d %s", rec.Code, rec.Body)
	}
}

// gatedStepper держит первый шаг, пока не откроют gate: операция идёт, когда приходит cancel.
type gatedStepper struct {
	oprun.Stepper
	gate    chan struct{}
	entered chan struct{}
	once    sync.Once
}

func (g *gatedStepper) Prepare(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	g.once.Do(func() { close(g.entered); <-g.gate })
	return g.Stepper.Prepare(ctx, conn, op, item)
}

// Р5 (api-hardware.js:691-704): после ответа cancel объекты отменённой операции свободны —
// следующая операция над ними не получает 409 BUSY.
func TestCancelReleasesTargetsBeforeAnswer(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	gated := &gatedStepper{Stepper: e.runner.Stepper, gate: make(chan struct{}), entered: make(chan struct{})}
	e.runner.Stepper = gated
	_, version := e.get(t, patchCamera)
	body := `{"idempotencyKey":"request-cancel-release","items":[{"uid":"` + patchCamera + `","patch":{"name":"Шаг 1"}},{"uid":"` + patchCamera + `","patch":{"name":"Шаг 2"}}],"expectedVersions":{"` + patchCamera + `":"` + version + `"}}`
	rec := doReq(e.h, http.MethodPost, "/operations", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	id := decodeOperation(t, rec.Body.String())["id"].(string)
	<-gated.entered
	go func() { time.Sleep(200 * time.Millisecond); close(gated.gate) }()
	rec = doReq(e.h, http.MethodPost, "/operations/"+id+"/cancel", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	cancelled := decodeOperation(t, rec.Body.String())
	first := cancelled["items"].([]any)[0].(map[string]any)
	if cancelled["state"] != "done" || first["state"] != "ok" {
		t.Fatalf("после cancel: %+v", cancelled)
	}
	version = first["version"].(string)
	next := `{"idempotencyKey":"request-after-cancel","items":[{"uid":"` + patchCamera + `","patch":{"name":"После отмены"}}],"expectedVersions":{"` + patchCamera + `":"` + version + `"}}`
	if rec := doReq(e.h, http.MethodPost, "/operations", next); rec.Code != http.StatusAccepted {
		t.Fatalf("операция после cancel: %d %s", rec.Code, rec.Body)
	}
}

// standActAs — сеансы стенда после testActAs: Do — пользователь стенда, DoAs — названный.
type standActAs struct {
	stand, author Sessions
}

func (s standActAs) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return s.stand.Do(ctx, fn)
}

func (s standActAs) DoAs(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
	return s.author.Do(ctx, fn)
}

// Р5: перехваченная операция прежнего автора получает индекс под его сеансом, а не под пользователем стенда.
func TestOperationStepperUsesAuthorAfterActAs(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	stepper := NewOperationStepper(time.Second)
	stepper.Source = e.source
	stepper.Sessions = standActAs{stand: NewDevLogin(e.conn, "admin", devPassword, time.Now), author: e.sessions}
	if _, err := stepper.stepper(e.ctx, oprec.Op{ID: "taken-over", Actor: "root"}); err != nil {
		t.Fatalf("индекс автора после смены пользователя стенда: %v", err)
	}
}
