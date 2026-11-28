package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Ожидание ADR-024 на путях, которых не было в таблице 2.2 плана С-ADR-024: POST /operations,
// retry-failed, revert, redo и POST /units/validate (план С-ADR-024, раздел 11). Объект создан на A
// мгновение назад, B о нём ещё не знает; B должен дождаться события, а не отказать.

// cameraOnA создаёт камеру на A и возвращает её uid и версию.
func cameraOnA(t *testing.T, e *patchEnv, key string) (string, string) {
	t.Helper()
	rec := doReq(e.h, http.MethodPost, "/units", cameraCreateBody(key, ""))
	if code, field := failedRow(t, rec); code != "" {
		t.Fatalf("камера на A: %s %s", code, field)
	}
	uid := createdIDs(t, rec.Body.Bytes())[0]
	_, version := e.get(t, uid)
	return uid, version
}

func renameOperation(key, uid, version, name string) string {
	return `{"idempotencyKey":"` + key + `","items":[{"uid":"` + uid + `","patch":{"name":"` + name + `"}}],` +
		`"expectedVersions":{"` + uid + `":"` + version + `"},"wait":true}`
}

// finishedOperation ждёт конца операции из ответа rec на экземпляре h.
func finishedOperation(t *testing.T, e *patchEnv, h http.Handler, label string, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
		t.Fatalf("%s: %d %s", label, rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	deadline := time.Now().Add(5 * time.Second)
	for op["state"] != "done" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		op = decodeOperation(t, doReq(h, http.MethodGet, "/operations/"+op["id"].(string), "").Body.String())
	}
	if op["state"] != "done" {
		t.Fatalf("%s: операция не кончилась: %+v", label, op)
	}
	return op
}

func wantStepsOK(t *testing.T, label string, op map[string]any) {
	t.Helper()
	for _, raw := range op["items"].([]any) {
		item := raw.(map[string]any)
		if item["state"] != "ok" {
			t.Fatalf("%s: шаг %+v, ждали ok", label, item)
		}
	}
}

// POST /operations на B правит камеру, созданную на A: без ожидания — синхронный
// 422 VALIDATION_FAILED /items/0/uid (opplan.Validate не находит цель).
func TestOperationOnOtherInstanceWaitsForIndex(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	uid, version := cameraOnA(t, e, "ops-wait-1")
	caught := b.catchUpAfter(t, 100*time.Millisecond)
	t.Cleanup(func() { <-caught })
	op := finishedOperation(t, e, b.h, "POST /operations на B",
		doReq(b.h, http.MethodPost, "/operations", renameOperation("ops-wait-1-op", uid, version, "Правлено операцией на B")))
	<-caught
	wantStepsOK(t, "POST /operations на B", op)
}

// retry-failed на B: неудачный шаг правит камеру, созданную на A. Без ожидания шаг повтора
// не находит цель в индексе B.
func TestRetryFailedOnOtherInstanceWaitsForIndex(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	uid, version := cameraOnA(t, e, "retry-wait-1")
	now := time.Now()
	seeded := oprec.Op{V: 1, ID: "retry-wait-op", Actor: "root", CreatedAt: now, State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: uid, Action: "patch", Req: json.RawMessage(`{"name":"Повтор на B"}`), State: "fail", Version: version,
	}}}
	if created, _, err := e.records.Create(e.ctx, e.conn, seeded, oprec.Idem{Key: oprec.IdemKey("root", seeded.ID), BodyHash: oprec.BodyHash(seeded.ID), At: now}, nil, "test"); err != nil || !created {
		t.Fatalf("seed: %v %v", created, err)
	}
	e.finishOperation(t, seeded.ID)
	caught := b.catchUpAfter(t, 100*time.Millisecond)
	t.Cleanup(func() { <-caught })
	op := finishedOperation(t, e, b.h, "retry-failed на B", doReq(b.h, http.MethodPost, "/operations/"+seeded.ID+"/retry-failed", ""))
	<-caught
	wantStepsOK(t, "retry-failed на B", op)
}

// revert и redo на B операции, которую A выполнил над камерой, только что созданной на A.
func TestRevertRedoOnOtherInstanceWaitsForIndex(t *testing.T) {
	for _, redo := range []bool{false, true} {
		label := "revert на B"
		if redo {
			label = "redo на B"
		}
		t.Run(label, func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			b := e.replica(t, time.Second)
			uid, version := cameraOnA(t, e, "history-wait-1")
			done := finishedOperation(t, e, e.h, "правка на A",
				doReq(e.h, http.MethodPost, "/operations", renameOperation("history-wait-op", uid, version, "Правлено на A")))
			id := done["id"].(string)
			if redo {
				finishedOperation(t, e, e.h, "revert на A", doReq(e.h, http.MethodPost, "/operations/"+id+"/revert", ""))
			}
			path := "/operations/" + id + "/revert"
			if redo {
				path = "/operations/" + id + "/redo"
			}
			caught := b.catchUpAfter(t, 100*time.Millisecond)
			t.Cleanup(func() { <-caught })
			op := finishedOperation(t, e, b.h, label, doReq(b.h, http.MethodPost, path, ""))
			<-caught
			wantStepsOK(t, label, op)
		})
	}
}

// POST /units/validate на B: создание тома под хранилищем A и правка камеры A. Без ожидания —
// VALIDATION_FAILED /parentId и NOT_FOUND.
func TestValidateOnOtherInstanceWaitsForIndex(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	storage := createStorageOnA(t, e)
	uid, _ := cameraOnA(t, e, "validate-wait-1")
	body := `{"items":[{"create":{"kind":"volume","parentId":"` + storage + `","name":"E","properties":{"disk":"E:","sizeBytes":1024,"mode":"file"}}},` +
		`{"uid":"` + uid + `","patch":{"name":"Проверка на B"}}]}`
	caught := b.catchUpAfter(t, 100*time.Millisecond)
	t.Cleanup(func() { <-caught })
	rec := doReq(b.h, http.MethodPost, "/units/validate", body)
	<-caught
	if rec.Code != http.StatusOK {
		t.Fatalf("validate на B: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Items []validateRowResult `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Items) != 2 {
		t.Fatalf("validate на B: %v %s", err, rec.Body)
	}
	volume := response.Items[0]
	if volume.OK || len(volume.Errors) == 0 || volume.Errors[0].Code != "NOT_SUPPORTED" || volume.Errors[0].Field != "/kind" {
		t.Fatalf("строка тома: %+v, ждали NOT_SUPPORTED /kind, как у POST /units после ожидания", volume)
	}
	if patch := response.Items[1]; !patch.OK {
		t.Fatalf("строка правки: %+v, ждали ok", patch)
	}
}
