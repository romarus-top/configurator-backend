package unitver_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const testPassword = "test-pass-not-a-secret"

const (
	camA = "10000001-0000-4000-8000-000000000000"
	camB = "10000002-0000-4000-8000-000000000000"
)

func startFake(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: testPassword})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	c, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }),
	)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Close()
		stop()
	})
	session, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return c, s, ngp.WithToken(t.Context(), session.Token)
}

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock { return &clock{now: time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

var full = unitver.Hashes{Core: "c1", Device: "d1", Channel: "h1", Archive: "a1"}

func mustRead(t *testing.T, s *unitver.Store, kv unitver.KV, ctx context.Context) map[string]unitver.Record {
	t.Helper()
	read, err := s.Read(ctx, kv)
	if err != nil {
		t.Fatal(err)
	}
	return read
}

func mustObserve(t *testing.T, s *unitver.Store, kv unitver.KV, ctx context.Context, read map[string]unitver.Record, seen map[string]unitver.Hashes) unitver.Observed {
	t.Helper()
	got, err := s.Observe(ctx, kv, read, seen)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestObserveCreatesRecord(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: full})
	rec := got.Records[camA]
	if !regexp.MustCompile(`^[0-9a-f]{8}\.1$`).MatchString(unitver.Version(rec)) || rec.Revision == "" || len(got.Stale) != 0 {
		t.Fatalf("создано %+v, stale %v", rec, got.Stale)
	}
	again := mustRead(t, s, kv, ctx)[camA]
	if unitver.Version(again) != unitver.Version(rec) || again.Hashes != full || again.Revision != rec.Revision {
		t.Fatalf("прочитано %+v, ожидали %+v", again, rec)
	}
}

func TestObserveBumpsOnCompleteGroupChange(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	first := mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full}).Records[camA]

	same := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: full}).Records[camA]
	if same.N != 1 || same.Revision != first.Revision {
		t.Fatalf("равные хэши: %+v, ожидали без записи", same)
	}

	changed := full
	changed.Channel = "h2"
	bumped := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: changed}).Records[camA]
	if bumped.Epoch != first.Epoch || bumped.N != 2 || bumped.Hashes != changed {
		t.Fatalf("смена группы: %+v", bumped)
	}
}

func TestObserveIgnoresIncompleteGroup(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	first := mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: {Core: "c1"}}).Records[camA]

	// Пользователь без права настройки устройств: device и channel не прочитаны — не «изменились».
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: {Core: "c1", Archive: "a1"}}).Records[camA]
	if got.N != 1 || got.Hashes != (unitver.Hashes{Core: "c1", Archive: "a1"}) || got.Revision == first.Revision {
		t.Fatalf("дописанная группа: %+v, ожидали запись без роста n", got)
	}

	got = mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: full}).Records[camA]
	if got.N != 1 || got.Hashes != full {
		t.Fatalf("новые полные группы: %+v", got)
	}
	partial := unitver.Hashes{Core: "c1"}
	got = mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: partial}).Records[camA]
	if got.N != 1 || got.Hashes != full {
		t.Fatalf("неполный снимок: %+v, ожидали прежнюю запись", got)
	}
}

func TestObserveConflictDoesNotWriteStaleSnapshot(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full, camB: full})
	stale := mustRead(t, s, kv, ctx)

	// Другой экземпляр увидел правку после нашего чтения записей.
	h2 := full
	h2.Core = "c2"
	mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: h2, camB: h2})

	h3 := full
	h3.Core = "c3"
	got := mustObserve(t, s, kv, ctx, stale, map[string]unitver.Hashes{camA: h3, camB: h2})
	if len(got.Stale) != 1 || got.Stale[0] != camA {
		t.Fatalf("stale = %v, ожидали только %s", got.Stale, camA)
	}
	if got.Records[camB].N != 2 || got.Records[camB].Hashes != h2 {
		t.Fatalf("камера с равными хэшами взяла свежую запись: %+v", got.Records[camB])
	}
	now := mustRead(t, s, kv, ctx)[camA]
	if now.N != 2 || now.Hashes != h2 {
		t.Fatalf("запись после конфликта = %+v, ожидали n=2 и хэши c2", now)
	}
}

func TestObserveKeepsVersionUnderForeignPending(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	s := unitver.New(unitver.Options{Now: clk.Now})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, conflict, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "a/1")
	if err != nil || conflict {
		t.Fatalf("Acquire: %v, conflict=%v", err, conflict)
	}

	changed := full
	changed.Core = "c2"
	clk.Advance(30 * time.Second) // срок + Skew ещё не прошёл
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: changed}).Records[camA]
	if got.N != 1 || got.Revision != held[camA].Revision || got.Pending == nil {
		t.Fatalf("под чужим захватом: %+v, ожидали прежнюю запись", got)
	}
}

type staticOpLookup struct{ info unitver.OpInfo }

func (l *staticOpLookup) LookupOp(context.Context, unitver.KV, string) (unitver.OpInfo, error) {
	return l.info, nil
}

func TestObserverReleasesHeldTargetBumpsN(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	lookup := staticOpLookup{info: unitver.OpInfo{Running: true}}
	s := unitver.New(unitver.Options{Now: clk.Now, OpLookup: &lookup})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, conflict, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "op/done")
	if err != nil || conflict {
		t.Fatalf("захват операции: conflict=%v err=%v", conflict, err)
	}
	lookup.info = unitver.OpInfo{Running: false, Holds: map[string]time.Time{camA: clk.Now().Add(-time.Second)}}
	changed := full
	changed.Core = "c2"
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: changed}).Records[camA]
	if got.N != held[camA].N+1 || got.Pending != nil || got.Hashes != changed {
		t.Fatalf("наблюдатель после завершения операции: %+v", got)
	}
}

func TestObserverReleasesUnexecutedTargetKeepsN(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	lookup := staticOpLookup{info: unitver.OpInfo{Running: true}}
	s := unitver.New(unitver.Options{Now: clk.Now, OpLookup: &lookup})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, conflict, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "op/cancelled")
	if err != nil || conflict {
		t.Fatalf("захват операции: conflict=%v err=%v", conflict, err)
	}
	lookup.info = unitver.OpInfo{Running: false}
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: full}).Records[camA]
	if got.N != held[camA].N || got.Pending != nil || got.Hashes != full {
		t.Fatalf("наблюдатель невыполненной цели: %+v", got)
	}
}

func TestObserverKeepsRunningOpPending(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	s := unitver.New(unitver.Options{Now: clk.Now, OpLookup: &staticOpLookup{info: unitver.OpInfo{Running: true}}})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, conflict, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "op/running")
	if err != nil || conflict {
		t.Fatalf("захват операции: conflict=%v err=%v", conflict, err)
	}
	changed := full
	changed.Core = "c2"
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: changed}).Records[camA]
	if got.N != held[camA].N || got.Pending == nil || got.Revision != held[camA].Revision {
		t.Fatalf("наблюдатель под работающей операцией: %+v", got)
	}
}

func TestAcquireDeviceCamerasAtomic(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	s := unitver.New(unitver.Options{Now: clk.Now})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	before := mustRead(t, s, kv, ctx)

	// Одна ревизия устарела: захват не берётся ни на одну камеру устройства.
	staleRecs := map[string]unitver.Record{camA: before[camA], camB: {}}
	staleA := before[camA]
	staleA.Revision = "0000000000000000000000000000000000000000"
	staleRecs[camA] = staleA
	delete(staleRecs, camB)
	if _, conflict, err := s.Acquire(ctx, kv, staleRecs, []string{camA, camB}, "b/1"); err != nil || !conflict {
		t.Fatalf("устаревшая ревизия: err=%v conflict=%v", err, conflict)
	}
	if after := mustRead(t, s, kv, ctx); len(after) != 1 || after[camA].Pending != nil {
		t.Fatalf("после конфликта записи изменились: %+v", after)
	}

	held, conflict, err := s.Acquire(ctx, kv, before, []string{camA, camB}, "a/1")
	if err != nil || conflict {
		t.Fatalf("Acquire: %v, conflict=%v", err, conflict)
	}
	for _, uid := range []string{camA, camB} {
		rec := mustRead(t, s, kv, ctx)[uid]
		if rec.Pending == nil || rec.Pending.Owner != "a/1" || rec.Revision != held[uid].Revision ||
			!rec.Pending.Deadline.Equal(clk.Now().Add(30*time.Second)) {
			t.Fatalf("%s: захват %+v", uid, rec)
		}
	}
	if held[camB].N != 1 || held[camB].Pending.Expected != 1 {
		t.Fatalf("новая запись соседней камеры: %+v", held[camB])
	}

	// Второй писатель с теми же ревизиями — конфликт.
	if _, conflict, err := s.Acquire(ctx, kv, before, []string{camA}, "b/2"); err != nil || !conflict {
		t.Fatalf("второй захват: err=%v conflict=%v", err, conflict)
	}
}

// lyingKV фиксирует Commit, но отвечает EConflict — так ведёт себя Hg после фиксации группы
// (../ngp.axxon/IS/Domain.cpp:490-503).
type lyingKV struct {
	unitver.KV
	lies int
}

func (k *lyingKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	res, err := k.KV.KVCommit(ctx, set)
	if err != nil || res.Conflict || k.lies == 0 {
		return res, err
	}
	k.lies--
	return ngp.KVCommitResult{Conflict: true}, nil
}

func TestAcquireOwnOwnerAfterConflict(t *testing.T) {
	conn, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	mustObserve(t, s, conn, ctx, nil, map[string]unitver.Hashes{camA: full})
	kv := &lyingKV{KV: conn, lies: 1}
	held, conflict, err := s.Acquire(ctx, kv, mustRead(t, s, conn, ctx), []string{camA}, "a/1")
	if err != nil || conflict {
		t.Fatalf("свой захват при EConflict: err=%v conflict=%v", err, conflict)
	}
	if held[camA].Pending == nil || held[camA].Pending.Owner != "a/1" || held[camA].Revision == "" {
		t.Fatalf("захват = %+v", held[camA])
	}

	// Итог тоже лёг при EConflict — Finish узнаёт его и не повторяет.
	kv.lies = 1
	done, err := s.Finish(ctx, kv, held, "a/1", map[string]unitver.Update{camA: {Hashes: unitver.Hashes{Core: "c2"}, Bump: true}})
	if err != nil {
		t.Fatal(err)
	}
	if done[camA].N != 2 || done[camA].Pending != nil || done[camA].Hashes.Core != "c2" || done[camA].Hashes.Device != "d1" {
		t.Fatalf("итог = %+v", done[camA])
	}
}

func TestFinishShortOnlyAndRelease(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, _, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "a/1")
	if err != nil {
		t.Fatal(err)
	}
	done, err := s.Finish(ctx, kv, held, "a/1", map[string]unitver.Update{camA: {
		Hashes: unitver.Hashes{Core: "c2"}, Props: map[string]any{"short": "1a"}, SetProps: true, Bump: true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	rec := mustRead(t, s, kv, ctx)[camA]
	if rec.N != 2 || rec.Props["short"] != "1a" || rec.Pending != nil || rec.Revision != done[camA].Revision {
		t.Fatalf("только short: %+v", rec)
	}

	held, _, err = s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "a/2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Finish(ctx, kv, held, "a/2", nil); err != nil {
		t.Fatal(err)
	}
	rec = mustRead(t, s, kv, ctx)[camA]
	if rec.N != 2 || rec.Pending != nil || rec.Props["short"] != "1a" {
		t.Fatalf("снятие захвата без итога: %+v", rec)
	}
}

func TestExpiredPendingRecoveredBumpsN(t *testing.T) {
	kv, _, ctx := startFake(t)
	clk := newClock()
	s := unitver.New(unitver.Options{Now: clk.Now})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	held, _, err := s.Acquire(ctx, kv, mustRead(t, s, kv, ctx), []string{camA}, "a/1")
	if err != nil {
		t.Fatal(err)
	}
	if s.State(held[camA], "b/1") != unitver.PendingActive || s.State(held[camA], "a/1") != unitver.PendingOwn {
		t.Fatal("состояние захвата в сроке")
	}
	if got := s.CallBudget(held[camA].Pending); got != 25*time.Second {
		t.Fatalf("CallBudget = %v, ожидали 25s", got)
	}

	clk.Advance(35*time.Second + time.Millisecond) // deadline + Skew прошли: писатель упал
	if s.State(held[camA], "") != unitver.PendingExpired {
		t.Fatal("захват не просрочен")
	}
	got := mustObserve(t, s, kv, ctx, mustRead(t, s, kv, ctx), map[string]unitver.Hashes{camA: full}).Records[camA]
	if got.N != 2 || got.Pending != nil || got.Epoch != held[camA].Epoch {
		t.Fatalf("восстановление: %+v, ожидали n=2 без захвата", got)
	}

	// Упавший писатель вернулся: его итог уже не ляжет.
	if _, err := s.Finish(ctx, kv, held, "a/1", map[string]unitver.Update{camA: {Bump: true}}); !errors.Is(err, unitver.ErrLost) {
		t.Fatalf("Finish после восстановления: %v, ожидали ErrLost", err)
	}
}

func TestRecreatedRecordNewEpoch(t *testing.T) {
	kv, fake, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	old := mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full}).Records[camA]

	rr := httptest.NewRecorder()
	fake.ControlHandler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/control/kv/delete",
		strings.NewReader(`{"key":"`+ngp.EncodeKVKey("units/"+camA)+`"}`)))
	if rr.Code != http.StatusNoContent {
		t.Fatalf("удаление записи: %d", rr.Code)
	}

	read := mustRead(t, s, kv, ctx)
	if len(read) != 0 {
		t.Fatalf("записи после удаления: %+v", read)
	}
	got := mustObserve(t, s, kv, ctx, read, map[string]unitver.Hashes{camA: full}).Records[camA]
	if got.Epoch == old.Epoch || got.N != 1 {
		t.Fatalf("пересозданная запись %+v, прежняя epoch %s", got, old.Epoch)
	}
}

func TestUnknownFormatUntouched(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	if _, err := kv.KVCommit(ctx, []ngp.KVRecord{
		{Key: unitver.Key(camA), Value: []byte(`{"v":2,"epoch":"abcd0001","n":5,"hashes":{"core":"zz"}}`)},
		{Key: unitver.Key(camB), Value: []byte(`not json`)},
		{Key: "other/" + camA, Value: []byte(`{"v":1}`)},
	}); err != nil {
		t.Fatal(err)
	}
	read := mustRead(t, s, kv, ctx)
	if len(read) != 2 || !read[camA].Unknown || unitver.Version(read[camA]) != "abcd0001.5" ||
		!read[camB].Unknown || unitver.Version(read[camB]) != "" {
		t.Fatalf("прочитано %+v", read)
	}

	got := mustObserve(t, s, kv, ctx, read, map[string]unitver.Hashes{camA: full, camB: full})
	for _, uid := range []string{camA, camB} {
		if got.Records[uid].Revision != read[uid].Revision {
			t.Fatalf("%s: запись незнакомого формата изменена: %+v", uid, got.Records[uid])
		}
	}
	if after := mustRead(t, s, kv, ctx); after[camA].Revision != read[camA].Revision || after[camB].Revision != read[camB].Revision {
		t.Fatalf("записи изменились: %+v", after)
	}
	if _, _, err := s.Acquire(ctx, kv, read, []string{camA}, "a/1"); !errors.Is(err, unitver.ErrUnknownFormat) {
		t.Fatalf("Acquire: %v, ожидали ErrUnknownFormat", err)
	}
}

func TestReadKeysSkipsMissing(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{})
	mustObserve(t, s, kv, ctx, nil, map[string]unitver.Hashes{camA: full})
	got, err := s.ReadKeys(ctx, kv, []string{camA, camB})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[camA].N != 1 || got[camA].Hashes != full {
		t.Fatalf("ReadKeys = %+v", got)
	}
}

func TestVersionAndHash(t *testing.T) {
	if epoch, n, ok := unitver.ParseVersion("3f9a0c1e.7"); !ok || epoch != "3f9a0c1e" || n != 7 {
		t.Fatalf("ParseVersion = %q %d %v", epoch, n, ok)
	}
	for _, bad := range []string{"", "abc", ".1", "abc.0", "abc.x"} {
		if _, _, ok := unitver.ParseVersion(bad); ok {
			t.Fatalf("ParseVersion(%q) принят", bad)
		}
	}
	h1, err := unitver.HashGroup(map[string]any{"name": "Камера", "short": "1a"})
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := unitver.HashGroup(map[string]any{"short": "1a", "name": "Камера"})
	h3, _ := unitver.HashGroup(map[string]any{"name": "Камера"})
	if len(h1) != 16 || h1 != h2 || h1 == h3 {
		t.Fatalf("хэши %s %s %s", h1, h2, h3)
	}
}

// ПП-1 (приёмка 3.1): цель шага patch без записи в SharedKV получает при создании операции
// новую запись текущего формата (n=1, своя эпоха) под захватом операции.
func TestAcquireNewRecord(t *testing.T) {
	kv, _, ctx := startFake(t)
	s := unitver.New(unitver.Options{Now: newClock().Now})
	fresh, err := unitver.NewRecord()
	if err != nil {
		t.Fatal(err)
	}
	held, conflict, err := s.Acquire(ctx, kv, map[string]unitver.Record{camA: fresh}, []string{camA}, "op/1")
	if err != nil || conflict {
		t.Fatalf("Acquire: %v, conflict=%v", err, conflict)
	}
	rec := mustRead(t, s, kv, ctx)[camA]
	if rec.Unknown || rec.V != unitver.FormatV || rec.Epoch != fresh.Epoch || rec.N != 1 ||
		rec.Pending == nil || rec.Pending.Owner != "op/1" || held[camA].Revision != rec.Revision {
		t.Fatalf("запись после захвата: %+v", rec)
	}
}
