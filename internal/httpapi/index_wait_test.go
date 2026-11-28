package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// replicaB — второй экземпляр со своим кэшем и своей службой операций на том же NGP (ADR-024).
// Подписки на события у него нет: индекс B меняется только через catchUp — так тест решает,
// когда «событие» дошло.
type replicaB struct {
	h     http.Handler
	cache *index.Cache
	e     *patchEnv
	miss  *MissWaiter
}

func (e *patchEnv) replica(t *testing.T, missWait time.Duration) *replicaB {
	t.Helper()
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	source := NewLiveIndexSource(cache, e.conn, e.versions, nil)
	sessions := NewDevLogin(e.conn, "root", devPassword, time.Now)
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source = source
	stepper.Sessions = sessions
	stepper.Records = e.records
	runner := &oprun.Runner{Instance: "test-b", Sessions: sessions, KV: e.conn, Conn: e.conn,
		Records: e.records, Stepper: stepper, Publisher: &recordingPublisher{}, OnDone: stepper.Forget}
	operations := &OperationService{Records: e.records, Runner: runner, KV: e.conn, Source: source,
		Stepper: stepper, Catalog: kinds.Default(),
		Miss: &MissWaiter{Wait: missWait, Records: e.records, KV: e.conn}}
	h, _ := newTestServerWith(t, Deps{
		Conn: e.conn, Sessions: sessions, IndexSource: source,
		Writer: &UnitWriter{NGP: e.conn, Versions: e.versions, Instance: "test-b", Publisher: &recordingPublisher{}, Operations: e.records,
			Miss: operations.Miss},
		Operations: operations,
	})
	b := &replicaB{h: h, cache: cache, e: e, miss: operations.Miss}
	if rec := doReq(h, http.MethodGet, "/units/"+patchCamera, ""); rec.Code != http.StatusOK {
		t.Fatalf("прогрев индекса B: %d %s", rec.Code, rec.Body)
	}
	return b
}

// catchUp перестраивает индекс B по NGP, как это сделал бы наблюдатель по событию.
func (b *replicaB) catchUp(t *testing.T) {
	t.Helper()
	session, err := b.e.conn.Authenticate(context.Background(), "root", devPassword)
	if err != nil {
		t.Errorf("catchUp: вход: %v", err)
		return
	}
	build := BuildIndex(b.e.conn, b.e.versions)
	_, _, err = b.cache.Refresh(context.Background(), index.Key{}, func(ctx context.Context, prev *index.Index) (*index.Index, error) {
		return build(ctx, session, prev)
	})
	if err != nil {
		t.Errorf("catchUp: %v", err)
	}
}

// catchUpAfter — catchUp в фоне через d.
func (b *replicaB) catchUpAfter(t *testing.T, d time.Duration) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		time.Sleep(d)
		b.catchUp(t)
	}()
	return done
}

func createdIDs(t *testing.T, body []byte) []string {
	t.Helper()
	var response struct {
		Done []struct {
			Units []struct {
				ID string `json:"uid"`
			} `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatalf("ответ создания: %v %s", err, body)
	}
	var ids []string
	for _, row := range response.Done {
		for _, unit := range row.Units {
			ids = append(ids, unit.ID)
		}
	}
	return ids
}

// failedRow — код и поле первой отклонённой строки ответа POST /units; пусто — отказа нет.
func failedRow(t *testing.T, rec *httptest.ResponseRecorder) (code, field string) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /units: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Failed []struct{ Code, Field string } `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Failed) == 0 {
		return "", ""
	}
	return response.Failed[0].Code, response.Failed[0].Field
}

func createStorageOnA(t *testing.T, e *patchEnv) string {
	t.Helper()
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"archive.local","parentId":"`+writeServer+`","name":"Свежее","properties":{"storage":"block","encrypted":false,"retentionDays":14,"provider":null}}]}`)
	if code, field := failedRow(t, rec); code != "" {
		t.Fatalf("хранилище на A: %s %s", code, field)
	}
	return createdIDs(t, rec.Body.Bytes())[0]
}

func volumeUnder(storage string) string {
	return `{"items":[{"kind":"volume","parentId":"` + storage + `","name":"E","properties":{"disk":"E:","sizeBytes":1024,"mode":"file"}}]}`
}

// Симптом 1 ADR-024 (../consolem/tests/api-storage.js:68-78): A создаёт хранилище, B сразу — том под ним.
// Без ожидания B не находит родителя: VALIDATION_FAILED /parentId вместо NOT_SUPPORTED /kind.
func TestCreateUnderFreshParentWaitsForIndex(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	storage := createStorageOnA(t, e)
	caught := b.catchUpAfter(t, 150*time.Millisecond)
	start := time.Now()
	code, field := failedRow(t, doReq(b.h, http.MethodPost, "/units", volumeUnder(storage)))
	<-caught
	if code != "NOT_SUPPORTED" || field != "/kind" {
		t.Fatalf("том на B: %s %s, ожидали NOT_SUPPORTED /kind", code, field)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond || elapsed > time.Second {
		t.Fatalf("том на B ответил за %v: ждал не событие", elapsed)
	}
}

// Событие не дошло за MissWait — прежний отказ, не раньше срока.
func TestCreateUnderFreshParentMissLongerThanWait(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, 150*time.Millisecond)
	storage := createStorageOnA(t, e)
	start := time.Now()
	code, field := failedRow(t, doReq(b.h, http.MethodPost, "/units", volumeUnder(storage)))
	if code != "VALIDATION_FAILED" || field != "/parentId" {
		t.Fatalf("том на B: %s %s, ожидали VALIDATION_FAILED /parentId", code, field)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("отказ через %v, раньше MissWait", elapsed)
	}
}

// В-Г1: записи за последние 2 с не было — промах отказывает сразу, без ожидания.
func TestMissWithoutRecentWriteFailsAtOnce(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	storage := createStorageOnA(t, e)
	b.miss.Now = func() time.Time { return time.Now().Add(3 * time.Second) }
	start := time.Now()
	code, field := failedRow(t, doReq(b.h, http.MethodPost, "/units", volumeUnder(storage)))
	if code != "VALIDATION_FAILED" || field != "/parentId" {
		t.Fatalf("том на B: %s %s, ожидали VALIDATION_FAILED /parentId", code, field)
	}
	if elapsed := time.Since(start); elapsed > 300*time.Millisecond {
		t.Fatalf("отказ через %v: ждали без недавней записи", elapsed)
	}
}

// Опечатка в ссылке сразу после записи ждёт до MissWait и получает прежний отказ (цена В-Г1).
func TestMissOnTypoAfterRecentWriteWaitsThenFails(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, 100*time.Millisecond)
	createStorageOnA(t, e)
	start := time.Now()
	code, field := failedRow(t, doReq(b.h, http.MethodPost, "/units", volumeUnder("00000000-0000-4000-8000-00000000dead")))
	if code != "VALIDATION_FAILED" || field != "/parentId" {
		t.Fatalf("том под опечаткой: %s %s", code, field)
	}
	if elapsed := time.Since(start); elapsed < 100*time.Millisecond {
		t.Fatalf("отказ через %v: ожидания не было", elapsed)
	}
}

// Симптом 3 ADR-024: повтор POST /units с тем же idempotencyKey на B сразу после записи на A — 200
// с теми же uid.
func TestRepeatCreateOnOtherInstanceWaits(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	body := cameraCreateBody("repeat-other-1", "")
	first := doReq(e.h, http.MethodPost, "/units", body)
	if code, field := failedRow(t, first); code != "" {
		t.Fatalf("создание на A: %s %s", code, field)
	}
	caught := b.catchUpAfter(t, 100*time.Millisecond)
	repeat := doReq(b.h, http.MethodPost, "/units", body)
	<-caught
	if code, field := failedRow(t, repeat); code != "" {
		t.Fatalf("повтор на B: %s %s", code, field)
	}
	want, got := createdIDs(t, first.Body.Bytes()), createdIDs(t, repeat.Body.Bytes())
	if strings.Join(got, ",") != strings.Join(want, ",") || len(want) != 2 {
		t.Fatalf("повтор на B: uid %v, ожидали %v", got, want)
	}
}

// DELETE и PATCH на B объекта, только что созданного на A: ждут индекс, а не отвечают 404.
func TestDeleteAndPatchOnOtherInstanceWait(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, time.Second)
	folder := func(name string) (string, string) {
		rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"folder","name":"`+name+`","domainId":"`+writeDomain+`","properties":{}}]}`)
		if code, field := failedRow(t, rec); code != "" {
			t.Fatalf("папка на A: %s %s", code, field)
		}
		uid := createdIDs(t, rec.Body.Bytes())[0]
		_, version := e.get(t, uid)
		return uid, version
	}
	send := func(method, uid, version, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/units/"+uid, strings.NewReader(body))
		req.Header.Set("If-Match", `"`+version+`"`)
		if method == http.MethodPatch {
			req.Header.Set("Content-Type", "application/merge-patch+json")
		}
		rec := httptest.NewRecorder()
		b.h.ServeHTTP(rec, req)
		return rec
	}

	camera := doReq(e.h, http.MethodPost, "/units", cameraCreateBody("patch-other-1", ""))
	if code, field := failedRow(t, camera); code != "" {
		t.Fatalf("камера на A: %s %s", code, field)
	}
	uid := createdIDs(t, camera.Body.Bytes())[0]
	_, version := e.get(t, uid)
	caught := b.catchUpAfter(t, 100*time.Millisecond)
	if rec := send(http.MethodPatch, uid, version, `{"name":"Правлено на B"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH на B: %d %s", rec.Code, rec.Body)
	}
	<-caught

	uid, version = folder("Удалить")
	caught = b.catchUpAfter(t, 100*time.Millisecond)
	if rec := send(http.MethodDelete, uid, version, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE на B: %d %s", rec.Code, rec.Body)
	}
	<-caught
}

// Повтор на B, который не дождался createdId за MissWait: прежний отказ, без пересборки индекса
// домена (ответ владельца 2026-11-28 на открытое «refreshCreated» плана С-ADR-024, раздел 11).
func TestRepeatCreateOnOtherInstanceNoRebuild(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	b := e.replica(t, 50*time.Millisecond)
	body := cameraCreateBody("repeat-other-2", "")
	first := doReq(e.h, http.MethodPost, "/units", body)
	if code, field := failedRow(t, first); code != "" {
		t.Fatalf("создание на A: %s %s", code, field)
	}
	repeat := doReq(b.h, http.MethodPost, "/units", body)
	if repeat.Code != http.StatusBadGateway {
		t.Fatalf("повтор на B без события: %d, ожидали прежний отказ 502, как в журнале 1.3 (пересборка индекса?) %s", repeat.Code, repeat.Body)
	}
}
