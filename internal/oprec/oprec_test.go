package oprec_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const testPassword = "test-pass-not-a-secret"
const testUID = "10000001-0000-4000-8000-000000000000"

func startFake(t *testing.T) (*ngp.Conn, context.Context) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: testPassword})
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dial(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return conn, ngp.WithToken(t.Context(), session.Token)
}

func testOp(id string, at time.Time) oprec.Op {
	return oprec.Op{
		V: 1, ID: id, Actor: "root", CreatedAt: at, State: "running", Next: 0,
		Items: []oprec.Item{{
			Index: 0, TargetID: testUID, Action: "patch", Req: json.RawMessage(`{"name":"Новое"}`),
			Undo: oprec.Undo{Before: json.RawMessage(`{"name":"Старое"}`), After: json.RawMessage(`{"name":"Новое"}`)},
		}},
	}
}

func testIdem(op oprec.Op, key string, body any) oprec.Idem {
	return oprec.Idem{Key: oprec.IdemKey(op.Actor, key), BodyHash: oprec.BodyHash(body), At: op.CreatedAt}
}

func create(t *testing.T, s *oprec.Store, kv oprec.KV, ctx context.Context, op oprec.Op, idem oprec.Idem, units map[string]unitver.Record) {
	t.Helper()
	created, existing, err := s.Create(ctx, kv, op, idem, units, "instance-a")
	if err != nil || !created || existing == nil || existing.Revision == "" {
		t.Fatalf("Create: created=%v existing=%+v err=%v", created, existing, err)
	}
}

func readOp(t *testing.T, s *oprec.Store, kv oprec.KV, ctx context.Context, id string) oprec.Op {
	t.Helper()
	op, err := s.Read(ctx, kv, id)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func finish(t *testing.T, s *oprec.Store, kv oprec.KV, ctx context.Context, id string, at time.Time) oprec.History {
	t.Helper()
	op := readOp(t, s, kv, ctx, id)
	for i := range op.Items {
		op.Items[i].State = "ok"
	}
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	_, history, err = s.Finish(ctx, kv, op, op.Revision, history, at)
	if err != nil {
		t.Fatal(err)
	}
	return history
}

type countingKV struct {
	*ngp.Conn
	mu      sync.Mutex
	commits int
}

func (k *countingKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	k.mu.Lock()
	k.commits++
	k.mu.Unlock()
	return k.Conn.KVCommit(ctx, set)
}

func TestCreateAtomicWithIdemAndPending(t *testing.T) {
	conn, ctx := startFake(t)
	kv := &countingKV{Conn: conn}
	s := oprec.New()
	op := testOp("op-atomic", time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC))
	idem := testIdem(op, "request-1", map[string]any{"items": []any{map[string]any{"name": "Новое"}}, "wait": true})
	create(t, s, kv, ctx, op, idem, map[string]unitver.Record{
		testUID: {V: 1, Epoch: "abcd0001", N: 1},
	})
	if kv.commits != 1 {
		t.Fatalf("Commit при создании = %d, ожидали один", kv.commits)
	}
	stored := readOp(t, s, kv, ctx, op.ID)
	if stored.State != "running" || stored.Lease == nil || stored.Lease.Owner != "instance-a" || stored.Lease.Gen != 1 {
		t.Fatalf("запись операции: %+v", stored)
	}
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: "idem/" + idem.Key}, {Key: "units/" + testUID}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("записи idem/units: %+v", records)
	}
	for _, record := range records {
		switch record.Key {
		case "idem/" + idem.Key:
			var value oprec.Idem
			if err := json.Unmarshal(record.Value, &value); err != nil {
				t.Fatal(err)
			}
			if value.OpID != op.ID || value.Actor != op.Actor || value.BodyHash != idem.BodyHash {
				t.Fatalf("idem: %+v", value)
			}
		case "units/" + testUID:
			var value struct {
				Pending *unitver.Pending `json:"pending"`
			}
			if err := json.Unmarshal(record.Value, &value); err != nil {
				t.Fatal(err)
			}
			if value.Pending == nil || value.Pending.Owner != "op/"+op.ID || !value.Pending.Deadline.IsZero() {
				t.Fatalf("pending: %+v", value.Pending)
			}
		}
	}
}

func TestCreateBusyTargetID(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	uids := []string{
		"10000001-0000-4000-8000-000000000000",
		"10000002-0000-4000-8000-000000000000",
		"10000003-0000-4000-8000-000000000000",
	}
	units := map[string]unitver.Record{}
	for _, uid := range uids {
		units[uid] = unitver.Record{V: 1, Epoch: "abcd0001", N: 1}
	}
	versions := unitver.New(unitver.Options{})
	held, conflict, err := versions.Acquire(ctx, conn, units, []string{uids[1]}, "other/writer")
	if err != nil || conflict {
		t.Fatalf("чужой захват: conflict=%v err=%v", conflict, err)
	}
	units[uids[1]] = held[uids[1]]
	op := testOp("op-busy-target", at)
	created, _, err := s.Create(ctx, conn, op, testIdem(op, "busy-target", nil), units, "instance-a")
	var p *problem.Problem
	if created || !errors.As(err, &p) || p.Status != http.StatusConflict || p.Params["targetId"] != uids[1] {
		t.Fatalf("BUSY второго объекта: created=%v err=%#v", created, err)
	}
}

func TestCreateConflictReturnsExisting(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	first := testOp("op-first", at)
	idem := testIdem(first, "same", map[string]any{"items": []any{1}})
	create(t, s, conn, ctx, first, idem, nil)
	second := testOp("op-second", at.Add(time.Second))
	secondIdem := testIdem(second, "same", map[string]any{"items": []any{1}})
	created, existing, err := s.Create(ctx, conn, second, secondIdem, nil, "instance-b")
	if err != nil || created || existing == nil || existing.ID != first.ID {
		t.Fatalf("повтор: created=%v existing=%+v err=%v", created, existing, err)
	}
}

func TestIdemOtherBody422(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	first := testOp("op-body-1", at)
	create(t, s, conn, ctx, first, testIdem(first, "body", map[string]any{"items": []any{1}}), nil)
	second := testOp("op-body-2", at.Add(time.Second))
	created, _, err := s.Create(ctx, conn, second, testIdem(second, "body", map[string]any{"items": []any{2}}), nil, "instance-b")
	var p *problem.Problem
	if created || !errors.As(err, &p) || p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed {
		t.Fatalf("другое тело: created=%v err=%#v", created, err)
	}
	// Ответ владельца контракта 105437Z, п. 1: отказ называет поле ключа (../consolem/tests/api-hardware.js:331).
	if p.Field != "/idempotencyKey" {
		t.Fatalf("поле отказа = %q; ожидалось /idempotencyKey", p.Field)
	}
	if _, readErr := s.Read(ctx, conn, second.ID); readErr == nil {
		t.Fatal("операция с другим телом создана")
	}
}

// TestIdemWaitIsPartOfBody: с 0.51.0 тело сравнивается целиком, wait тоже (../consolem/api/BACKEND.md:121,
// ../consolem/tests/api-hardware.js:333-334 «лишнее поле тела — тоже другое тело»).
func TestIdemWaitIsPartOfBody(t *testing.T) {
	body := map[string]any{"idempotencyKey": "key-wait-1", "items": []any{1}}
	withWait := map[string]any{"idempotencyKey": "key-wait-1", "items": []any{1}, "wait": false}
	if oprec.BodyHash(body) == oprec.BodyHash(withWait) {
		t.Fatal("wait не входит в хэш тела")
	}
	reordered := json.RawMessage(`{"items":[1],"idempotencyKey":"key-wait-1"}`)
	if oprec.BodyHash(body) != oprec.BodyHash(reordered) {
		t.Fatal("порядок ключей меняет хэш тела")
	}
}

func TestIdemExpiredReused(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	first := testOp("op-expired-1", at)
	idem := testIdem(first, "expired", map[string]any{"items": []any{1}})
	create(t, s, conn, ctx, first, idem, map[string]unitver.Record{testUID: {V: 1, Epoch: "abcd0001", N: 1}})
	finish(t, s, conn, ctx, first.ID, at.Add(time.Second))
	unit := readUnit(t, conn, ctx, testUID)

	second := testOp("op-expired-2", at.Add(11*time.Minute))
	secondIdem := testIdem(second, "expired", map[string]any{"items": []any{1}})
	created, existing, err := s.Create(ctx, conn, second, secondIdem, map[string]unitver.Record{testUID: unit}, "instance-b")
	if err != nil || !created || existing == nil || existing.Revision == "" {
		t.Fatalf("повтор после срока: created=%v existing=%+v err=%v", created, existing, err)
	}
	if got := readOp(t, s, conn, ctx, second.ID); got.ID != second.ID {
		t.Fatalf("новая операция: %+v", got)
	}
}

func TestStepCASLostLease(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	op := testOp("op-step", at)
	create(t, s, conn, ctx, op, testIdem(op, "step", nil), nil)
	current := readOp(t, s, conn, ctx, op.ID)
	_, taken, err := s.TakeOver(ctx, conn, current, current.Revision, oprec.Lease{
		Owner: "instance-b", Deadline: at.Add(time.Minute),
	}, at.Add(21*time.Second), 5*time.Second)
	if err != nil || !taken {
		t.Fatalf("TakeOver: taken=%v err=%v", taken, err)
	}
	item := current.Items[0]
	item.State = "ok"
	_, lost, err := s.Step(ctx, conn, current, current.Revision, item, nil)
	if err != nil || !lost {
		t.Fatalf("Step после перехвата: lost=%v err=%v", lost, err)
	}
	if got := readOp(t, s, conn, ctx, op.ID); got.Items[0].State != "" || got.Lease.Owner != "instance-b" || got.Lease.Gen != 2 {
		t.Fatalf("запись после потери аренды: %+v", got)
	}
}

func TestStepAfterForeignCancelRetries(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	op := testOp("op-step-cancel", at)
	create(t, s, conn, ctx, op, testIdem(op, "step-cancel", nil), nil)
	current := readOp(t, s, conn, ctx, op.ID)
	if _, err := s.Cancel(ctx, conn, current, current.Revision); err != nil {
		t.Fatal(err)
	}
	item := current.Items[0]
	item.State = "ok"
	_, lost, err := s.Step(ctx, conn, current, current.Revision, item, nil)
	if lost || !errors.Is(err, oprec.ErrConflict) {
		t.Fatalf("Step со старой ревизией после Cancel: lost=%v err=%v", lost, err)
	}
	fresh := readOp(t, s, conn, ctx, op.ID)
	newRev, lost, err := s.Step(ctx, conn, fresh, fresh.Revision, item, nil)
	if err != nil || lost || newRev == "" {
		t.Fatalf("повтор Step: rev=%q lost=%v err=%v", newRev, lost, err)
	}
	stored := readOp(t, s, conn, ctx, op.ID)
	if !stored.CancelRequested || stored.Items[0].State != "ok" {
		t.Fatalf("после повтора: cancel=%v item=%+v", stored.CancelRequested, stored.Items[0])
	}
}

func TestHistoryTopAndRedoClear(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	first := testOp("op-history-1", at)
	create(t, s, conn, ctx, first, testIdem(first, "history-1", 1), nil)
	finish(t, s, conn, ctx, first.ID, at.Add(time.Second))
	first = readOp(t, s, conn, ctx, first.ID)
	history, err := s.ReadHistory(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	revertID := "op-history-revert"
	if _, err := s.StartRevert(ctx, conn, first, history, revertID, at.Add(2*time.Second), "root"); err != nil {
		t.Fatal(err)
	}
	revert := testOp(revertID, at.Add(2*time.Second))
	revert.RevertOf = &first.ID
	create(t, s, conn, ctx, revert, testIdem(revert, "history-revert", 2), nil)
	history = finish(t, s, conn, ctx, revertID, at.Add(3*time.Second))
	if len(history.Top) != 0 || len(history.Redo) != 1 || history.Redo[0] != first.ID || !history.Reverted[first.ID] {
		t.Fatalf("история после отката: %+v", history)
	}

	second := testOp("op-history-2", at.Add(4*time.Second))
	create(t, s, conn, ctx, second, testIdem(second, "history-2", 3), nil)
	history = finish(t, s, conn, ctx, second.ID, at.Add(5*time.Second))
	if len(history.Top) != 1 || history.Top[0] != second.ID || len(history.Redo) != 0 {
		t.Fatalf("история после новой правки: %+v", history)
	}
}

func TestConcurrentRevertOneWins(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	op := testOp("op-race", at)
	create(t, s, conn, ctx, op, testIdem(op, "race", 1), nil)
	finish(t, s, conn, ctx, op.ID, at.Add(time.Second))
	op = readOp(t, s, conn, ctx, op.ID)
	history, err := s.ReadHistory(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, id := range []string{"revert-a", "revert-b"} {
		go func() {
			<-start
			_, err := s.StartRevert(ctx, conn, op, history, id, at.Add(2*time.Second), "root")
			results <- err
		}()
	}
	close(start)
	var success, conflict int
	for range 2 {
		err := <-results
		if err == nil {
			success++
			continue
		}
		var p *problem.Problem
		if errors.As(err, &p) && p.Status == http.StatusConflict && p.Params["reason"] == "notLast" {
			conflict++
		} else {
			t.Fatalf("неожиданная ошибка гонки: %#v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("гонка отката: success=%d conflict=%d", success, conflict)
	}
}

func TestCleanup50And7Days(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	idemKeys := map[string]string{}
	for i := 0; i < 52; i++ {
		at := now.Add(time.Duration(i) * time.Second)
		op := testOp(fmt.Sprintf("op-recent-%02d", i), at)
		idem := testIdem(op, "recent-"+op.ID, i)
		create(t, s, conn, ctx, op, idem, nil)
		finish(t, s, conn, ctx, op.ID, at)
		idemKeys[op.ID] = idem.Key
	}
	old := testOp("op-old", now.Add(-8*24*time.Hour))
	oldIdem := testIdem(old, "old", "old")
	create(t, s, conn, ctx, old, oldIdem, nil)
	finish(t, s, conn, ctx, old.ID, old.CreatedAt)
	held := testOp("op-held", now.Add(-9*24*time.Hour))
	held.Holds = map[string]time.Time{testUID: now.Add(time.Hour)}
	heldIdem := testIdem(held, "held", "held")
	create(t, s, conn, ctx, held, heldIdem, nil)
	finish(t, s, conn, ctx, held.ID, held.CreatedAt)

	if err := s.Cleanup(ctx, conn, now); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"op-recent-00", "op-recent-01", old.ID} {
		if _, err := s.Read(ctx, conn, id); err == nil {
			t.Fatalf("%s не удалён", id)
		}
	}
	for _, id := range []string{"op-recent-02", "op-recent-51", held.ID} {
		if _, err := s.Read(ctx, conn, id); err != nil {
			t.Fatalf("%s удалён: %v", id, err)
		}
	}
	checks := []struct {
		key    string
		exists bool
	}{
		{idemKeys["op-recent-00"], false},
		{oldIdem.Key, false},
		{idemKeys["op-recent-02"], true},
		{idemKeys["op-recent-51"], true},
		{heldIdem.Key, true},
	}
	for _, check := range checks {
		records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: "idem/" + check.key}}, false)
		if err != nil {
			t.Fatal(err)
		}
		exists := len(records) == 1 && records[0].Revision != ""
		if exists != check.exists {
			t.Fatalf("idem/%s: exists=%v, ожидали %v", check.key, exists, check.exists)
		}
	}
}

func TestOpLookupRunningAndHolds(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	op := testOp("op-lookup", at)
	op.Holds = map[string]time.Time{testUID: at.Add(2 * time.Minute)}
	create(t, s, conn, ctx, op, testIdem(op, "lookup", nil), nil)
	info, err := s.LookupOp(ctx, conn, op.ID)
	if err != nil || !info.Running || !info.Holds[testUID].Equal(op.Holds[testUID]) {
		t.Fatalf("LookupOp: %+v, err=%v", info, err)
	}
	versions := unitver.New(unitver.Options{OpLookup: s, Now: func() time.Time { return at }})
	pending := unitver.Record{Pending: &unitver.Pending{Owner: "op/" + op.ID}}
	busy, err := versions.OpBusy(ctx, conn, pending, testUID)
	if err != nil || !busy {
		t.Fatalf("unitver через oprec: busy=%v err=%v", busy, err)
	}
	missing, err := s.LookupOp(ctx, conn, "missing")
	if err != nil || missing.Running || len(missing.Holds) != 0 {
		t.Fatalf("отсутствующая операция: %+v, err=%v", missing, err)
	}
}

func readUnit(t *testing.T, kv unitver.KV, ctx context.Context, uid string) unitver.Record {
	t.Helper()
	records, err := unitver.New(unitver.Options{}).ReadKeys(ctx, kv, []string{uid})
	if err != nil {
		t.Fatal(err)
	}
	return records[uid]
}

func TestCreateReturnsStoredOperationAndRevision(t *testing.T) {
	conn, ctx := startFake(t)
	store := oprec.New()
	op := testOp("create-returned", time.Now())
	created, stored, err := store.Create(ctx, conn, op, testIdem(op, "create-returned", op.ID), nil, "instance-a")
	if err != nil || !created {
		t.Fatalf("Create: created=%v err=%v", created, err)
	}
	if stored == nil || stored.Revision == "" {
		t.Fatalf("созданная операция без ревизии: %+v", stored)
	}
	if stored.Lease == nil || stored.Lease.Owner != "instance-a" || stored.Lease.Gen != 1 ||
		!stored.Lease.Deadline.Equal(op.CreatedAt.Add(15*time.Second)) {
		t.Fatalf("аренда созданной операции: %+v", stored.Lease)
	}
}

// staleHistoryKV отдаёт при чтении history прежнюю запись до staleUntil — как снимок NGP на
// Consul, который держит эхо ревизии после чужого Commit (Р-К1-1, приёмка этапа С).
type staleHistoryKV struct {
	*ngp.Conn
	stale      ngp.KVRecord
	staleUntil time.Time
	staleReads int
}

func (k *staleHistoryKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	if len(items) == 1 && items[0].Key == oprec.HistoryKey && time.Now().Before(k.staleUntil) {
		k.staleReads++
		return []ngp.KVRecord{k.stale}, nil
	}
	return k.Conn.KVGet(ctx, items, stripped)
}

func TestStartRevertWaitsForStaleHistorySnapshot(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	op := testOp("op-stale", at)
	create(t, s, conn, ctx, op, testIdem(op, "stale", 1), nil)
	finish(t, s, conn, ctx, op.ID, at.Add(time.Second))
	op = readOp(t, s, conn, ctx, op.ID)
	records, err := conn.KVGet(ctx, []ngp.KVRecord{{Key: oprec.HistoryKey}}, false)
	if err != nil || len(records) != 1 {
		t.Fatalf("history: %+v %v", records, err)
	}
	old := records[0]
	// Чужая запись history: смысл стопки тот же, ревизия новая.
	var changed oprec.History
	if err := json.Unmarshal(old.Value, &changed); err != nil {
		t.Fatal(err)
	}
	changed.Reverted = map[string]bool{"other-op": true}
	value, _ := json.Marshal(changed)
	if res, err := conn.KVCommit(ctx, []ngp.KVRecord{{Key: oprec.HistoryKey, Revision: old.Revision, Value: value}}); err != nil || res.Conflict {
		t.Fatalf("чужая запись: %+v %v", res, err)
	}
	kv := &staleHistoryKV{Conn: conn, stale: old, staleUntil: time.Now().Add(300 * time.Millisecond)}
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRevert(ctx, kv, op, history, "revert-stale", at.Add(2*time.Second), "root"); err != nil {
		t.Fatalf("StartRevert при отставшем снимке: %v (чтений эха %d)", err, kv.staleReads)
	}
}

// rivalHistoryKV перед каждым из первых rivals Commit с history делает чужую запись history —
// как второй экземпляр, который правит другую камеру (К1-3, волна К1 проверок на стенде).
type rivalHistoryKV struct {
	*ngp.Conn
	rivals   int
	attempts int
	times    []time.Time
	events   []string // "read" — чтение history, "commit" — Commit с history, "pause" — пауза итога
}

// watch подписывает KV на паузы итога; наблюдатель снимается в конце теста.
func (k *rivalHistoryKV) watch(t *testing.T) *rivalHistoryKV {
	t.Cleanup(oprec.SetPauseObserver(func() { k.events = append(k.events, "pause") }))
	return k
}

// pauseBetweenReadAndCommit — пауза после чтения history и до Commit: она расширяет окно гонки
// (первый прогон К1-3 на стенде). Порядок событий, а не время: замер по часам под -race и
// нагрузкой ложно падал (8–15 мс на чтении history и версий).
func (k *rivalHistoryKV) pauseBetweenReadAndCommit() bool {
	for i := 1; i < len(k.events); i++ {
		if k.events[i-1] == "read" && k.events[i] == "pause" {
			return true
		}
	}
	return false
}

func (k *rivalHistoryKV) pauses() int {
	return strings.Count(strings.Join(k.events, " "), "pause")
}

func (k *rivalHistoryKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	if len(items) == 1 && items[0].Key == oprec.HistoryKey {
		k.events = append(k.events, "read")
	}
	return k.Conn.KVGet(ctx, items, stripped)
}

func (k *rivalHistoryKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	for _, record := range set {
		if record.Key != oprec.HistoryKey {
			continue
		}
		k.attempts++
		k.times = append(k.times, time.Now())
		k.events = append(k.events, "commit")
		if k.rivals > 0 {
			k.rivals--
			records, err := k.Conn.KVGet(ctx, []ngp.KVRecord{{Key: oprec.HistoryKey}}, false)
			if err != nil {
				return ngp.KVCommitResult{}, err
			}
			var rival oprec.History
			rev := ""
			if len(records) == 1 {
				rev = records[0].Revision
				_ = json.Unmarshal(records[0].Value, &rival)
			}
			rival.V = oprec.FormatV
			rival.Reverted = map[string]bool{fmt.Sprintf("rival-%d", k.attempts): true}
			value, _ := json.Marshal(rival)
			if res, err := k.Conn.KVCommit(ctx, []ngp.KVRecord{{Key: oprec.HistoryKey, Revision: rev, Value: value}}); err != nil || res.Conflict {
				return ngp.KVCommitResult{}, fmt.Errorf("чужая запись history: %+v %v", res, err)
			}
		}
		break
	}
	return k.Conn.KVCommit(ctx, set)
}

// spread — время от первой до последней попытки.
func (k *rivalHistoryKV) spread() time.Duration {
	if len(k.times) < 2 {
		return 0
	}
	return k.times[len(k.times)-1].Sub(k.times[0])
}

func TestFinishSingleOutlastsRivalHistoryWrites(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	op := testOp("op-single-rival", at)
	op.Single, op.State = true, "done"
	kv := (&rivalHistoryKV{Conn: conn, rivals: 5}).watch(t)
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.FinishSingle(ctx, kv, op, history, at, nil, "instance-a", nil); err != nil {
		t.Fatalf("FinishSingle после 5 чужих записей history: %v (попыток %d)", err, kv.attempts)
	}
	if kv.attempts != 6 {
		t.Fatalf("попыток %d, want 6", kv.attempts)
	}
	if kv.spread() < 50*time.Millisecond {
		t.Fatalf("повторы без пауз: %v за %d попыток", kv.spread(), kv.attempts)
	}
	// Пауза — до перечитывания, не между чтением и Commit (первый прогон К1-3 на стенде).
	if kv.pauses() != 5 || kv.pauseBetweenReadAndCommit() {
		t.Fatalf("события %v: want 5 пауз, каждая до чтения history", kv.events)
	}
	got, err := s.ReadHistory(ctx, conn)
	if err != nil || len(got.Top) == 0 || got.Top[len(got.Top)-1] != op.ID {
		t.Fatalf("history.top: %+v %v", got.Top, err)
	}
}

func TestFinishSingleGivesUpWithinTwoSeconds(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	op := testOp("op-single-lost", at)
	op.Single, op.State = true, "done"
	kv := &rivalHistoryKV{Conn: conn, rivals: 1000}
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = s.FinishSingle(ctx, kv, op, history, at, nil, "instance-a", nil)
	if !errors.Is(err, oprec.ErrConflict) {
		t.Fatalf("FinishSingle: %v, want ErrConflict", err)
	}
	if kv.attempts < 8 || time.Since(start) > 2500*time.Millisecond {
		t.Fatalf("попыток %d за %v, want ≥8 не дольше ~2 с", kv.attempts, time.Since(start))
	}
}

func TestFinishOutlastsRivalHistoryWrites(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	op := testOp("op-finish-rival", at)
	create(t, s, conn, ctx, op, testIdem(op, "finish-rival", 1), nil)
	op = readOp(t, s, conn, ctx, op.ID)
	op.Items[0].State = "ok"
	kv := (&rivalHistoryKV{Conn: conn, rivals: 5}).watch(t)
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Finish(ctx, kv, op, op.Revision, history, at.Add(time.Second)); err != nil {
		t.Fatalf("Finish после 5 чужих записей history: %v (попыток %d)", err, kv.attempts)
	}
	if kv.attempts != 6 || kv.spread() < 50*time.Millisecond || kv.pauses() != 5 || kv.pauseBetweenReadAndCommit() {
		t.Fatalf("попыток %d за %v, события %v: want 6 с паузами до чтения", kv.attempts, kv.spread(), kv.events)
	}
}

// В-Г1: конец операции пишет LastFinishedAt в history тем же Commit; RecentWrite сверяет его с окном.
func TestRecentWriteFollowsLastFinish(t *testing.T) {
	kv, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	if recent, err := s.RecentWrite(ctx, kv, at, 2*time.Second); err != nil || recent {
		t.Fatalf("пустая история: recent=%v err=%v", recent, err)
	}
	op := testOp("recent-1", at)
	create(t, s, kv, ctx, op, oprec.Idem{}, nil)
	history := finish(t, s, kv, ctx, op.ID, at)
	if history.LastFinishedAt == nil || !history.LastFinishedAt.Equal(at) {
		t.Fatalf("LastFinishedAt = %v, want %v", history.LastFinishedAt, at)
	}
	for _, c := range []struct {
		now  time.Time
		want bool
	}{{at.Add(time.Second), true}, {at.Add(2 * time.Second), false}, {at.Add(time.Minute), false}} {
		recent, err := s.RecentWrite(ctx, kv, c.now, 2*time.Second)
		if err != nil || recent != c.want {
			t.Fatalf("RecentWrite через %v: %v %v, want %v", c.now.Sub(at), recent, err, c.want)
		}
	}
}

// conflictOnceKV отвечает EConflict на первый Commit, ничего не записав: так выглядит гонка
// с чужим Commit (ADR-009, жизненный цикл, п. 2).
type conflictOnceKV struct {
	*ngp.Conn
	done bool
}

func (k *conflictOnceKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	if !k.done {
		k.done = true
		return ngp.KVCommitResult{Conflict: true}, nil
	}
	return k.Conn.KVCommit(ctx, set)
}

// ПП-1 (приёмка 3.1): новая запись цели без записи в SharedKV (unitver.NewRecord) после EConflict
// не даёт 412 и захватывается повтором.
func TestCreateNewRecordAfterConflict(t *testing.T) {
	conn, ctx := startFake(t)
	kv := &conflictOnceKV{Conn: conn}
	s := oprec.New()
	fresh, err := unitver.NewRecord()
	if err != nil {
		t.Fatal(err)
	}
	op := testOp("op-new-record", time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC))
	create(t, s, kv, ctx, op, testIdem(op, "new-record", nil), map[string]unitver.Record{testUID: fresh})
	recs, err := unitver.New(unitver.Options{}).ReadKeys(ctx, conn, []string{testUID})
	if err != nil {
		t.Fatal(err)
	}
	if rec := recs[testUID]; rec.Epoch != fresh.Epoch || rec.N != 1 || rec.Pending == nil || rec.Pending.Owner != "op/"+op.ID {
		t.Fatalf("запись после повтора: %+v", rec)
	}
}

// К5 (С4): папка назначения невыполненного шага folders занята операцией для удаления;
// выполненный шаг и законченная операция её не держат (../consolem/tests/api-hardware.js:375).
func TestFolderTargetOfPendingStep(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	const folderA, folderB, folderC = "folder-a", "folder-b", "folder-c"
	op := testOp("op-folders", at)
	op.Items = append(op.Items,
		oprec.Item{Index: 1, TargetID: testUID, Action: "folders", Req: json.RawMessage(`["` + folderA + `"]`), State: "wait"},
		oprec.Item{Index: 2, TargetID: testUID, Action: "patch", Req: json.RawMessage(`{"folders":["` + folderB + `"]}`), State: "wait"},
		oprec.Item{Index: 3, TargetID: testUID, Action: "folders", Req: json.RawMessage(`["` + folderC + `"]`), State: "ok"},
	)
	create(t, s, conn, ctx, op, testIdem(op, "folders", nil), nil)
	for uid, want := range map[string]string{folderA: folderA, folderB: folderB, folderC: "", "other": ""} {
		got, err := s.PendingFolderTarget(ctx, conn, []string{"other", uid})
		if err != nil || got != want {
			t.Fatalf("PendingFolderTarget(%s) = %q, %v; want %q", uid, got, err, want)
		}
	}
	finish(t, s, conn, ctx, op.ID, at.Add(time.Second))
	if got, err := s.PendingFolderTarget(ctx, conn, []string{folderA}); err != nil || got != "" {
		t.Fatalf("после конца операции: %q, %v", got, err)
	}
}

// staleOpKV отдаёт при чтении записи операции прежнюю ревизию с новым значением до staleUntil —
// эхо чужого Commit в снимке NGP на Consul (ПЗ-1 приёмки ФВ-1).
type staleOpKV struct {
	*ngp.Conn
	key        string
	echo       string
	staleUntil time.Time
	staleReads int
}

func (k *staleOpKV) KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	records, err := k.Conn.KVGet(ctx, items, stripped)
	if err != nil || len(items) != 1 || items[0].Key != k.key || !time.Now().Before(k.staleUntil) {
		return records, err
	}
	k.staleReads++
	for i := range records {
		records[i].Revision = k.echo
	}
	return records, nil
}

// ПЗ-1 приёмки ФВ-1: исполнитель записал операцию, пока снимок держал эхо его Commit; отмена с
// прежней ревизией конфликтует, и перечитывание без паузы отдаёт её же — три попытки за
// миллисекунды, cancel отвечал 502. Отмена дожидается настоящей ревизии.
func TestCancelWaitsForStaleOpSnapshot(t *testing.T) {
	conn, ctx := startFake(t)
	s := oprec.New()
	at := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	op := testOp("op-cancel-stale", at)
	create(t, s, conn, ctx, op, testIdem(op, "cancel-stale", 1), nil)
	op = readOp(t, s, conn, ctx, op.ID)
	// Чужая запись операции (продление аренды исполнителем): ревизия новая.
	lease := *op.Lease
	lease.Deadline = lease.Deadline.Add(time.Second)
	if _, _, err := s.Renew(ctx, conn, op, op.Revision, lease); err != nil {
		t.Fatal(err)
	}
	kv := &staleOpKV{Conn: conn, key: oprec.OpKey(op.ID), echo: op.Revision, staleUntil: time.Now().Add(300 * time.Millisecond)}
	if _, err := s.Cancel(ctx, kv, op, op.Revision); err != nil {
		t.Fatalf("Cancel при отставшем снимке: %v (чтений эха %d)", err, kv.staleReads)
	}
	if got := readOp(t, s, conn, ctx, op.ID); !got.CancelRequested {
		t.Fatalf("отмена не записана: %+v", got)
	}
}
