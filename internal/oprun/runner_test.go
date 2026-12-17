package oprun

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/sse"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const testPassword = "test-pass-not-a-secret"
const testUID = "10000001-0000-4000-8000-000000000000"

type testClock struct {
	mu           sync.Mutex
	now          time.Time
	timers       []*testTimer
	nowHook      func()
	nowHookAfter int
}

type testTimer struct {
	clock *testClock
	ch    chan time.Time
	at    time.Time
}

func (t *testTimer) C() <-chan time.Time { return t.ch }
func (t *testTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.at.IsZero() {
		return false
	}
	t.at = time.Time{}
	return true
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	if c.nowHook != nil {
		if c.nowHookAfter == 0 {
			hook := c.nowHook
			c.nowHook = nil
			c.mu.Unlock()
			hook()
			return c.Now()
		}
		c.nowHookAfter--
	}
	now := c.now
	c.mu.Unlock()
	return now
}

func (c *testClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &testTimer{clock: c, ch: make(chan time.Time, 1), at: c.now.Add(d)}
	// Как time.Timer: срок уже прошёл — срабатывает сразу. Иначе таймер, созданный после
	// Advance с отрицательной задержкой, ждал бы следующего Advance, и тест висел до таймаута.
	if d <= 0 {
		timer.at = time.Time{}
		timer.ch <- c.now
		return timer
	}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *testClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, timer := range c.timers {
		if !timer.at.IsZero() {
			n++
		}
	}
	return n
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	for _, timer := range c.timers {
		if !timer.at.IsZero() && !timer.at.After(c.now) {
			timer.at = time.Time{}
			timer.ch <- c.now
		}
	}
	c.mu.Unlock()
}

type testSessions struct{ session ngp.Session }

func (s testSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ngp.WithToken(ctx, s.session.Token), s.session)
}

type countingSessions struct {
	conn   *ngp.Conn
	mu     sync.Mutex
	calls  int
	tokens []string
}

func (s *countingSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	session, err := s.conn.Authenticate(ctx, "root", testPassword)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.calls++
	s.tokens = append(s.tokens, session.Token)
	s.mu.Unlock()
	return fn(ngp.WithToken(ctx, session.Token), session)
}

func (s *countingSessions) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type testStepper struct {
	mu        sync.Mutex
	prepareFn func(context.Context, oprec.Op, oprec.Item) (Prepared, error)
	execFn    func(context.Context, oprec.Op, oprec.Item, Prepared) StepResult
	resolveFn func(context.Context, oprec.Op, oprec.Item, oprec.Intent, time.Time) StepResult
	execs     []oprec.Item
	resolves  []oprec.Item
	deadlines []time.Time
}

func (s *testStepper) Prepare(ctx context.Context, _ *ngp.Conn, op oprec.Op, item oprec.Item) (Prepared, error) {
	if s.prepareFn != nil {
		return s.prepareFn(ctx, op, item)
	}
	return Prepared{Before: []string{"child-before"}}, nil
}

func (s *testStepper) Exec(ctx context.Context, _ *ngp.Conn, op oprec.Op, item oprec.Item, prepared Prepared) StepResult {
	s.mu.Lock()
	s.execs = append(s.execs, item)
	if deadline, ok := ctx.Deadline(); ok {
		s.deadlines = append(s.deadlines, deadline)
	}
	s.mu.Unlock()
	if s.execFn != nil {
		return s.execFn(ctx, op, item, prepared)
	}
	item.State = "ok"
	return StepResult{Item: item}
}

func (s *testStepper) Resolve(ctx context.Context, _ *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time) StepResult {
	s.mu.Lock()
	s.resolves = append(s.resolves, item)
	s.mu.Unlock()
	if s.resolveFn != nil {
		return s.resolveFn(ctx, op, item, intent, now)
	}
	item.State = "ok"
	return StepResult{Item: item}
}

func (s *testStepper) counts() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.execs), len(s.resolves)
}

type testPublisher struct {
	mu       sync.Mutex
	messages []sse.Message
}

func (p *testPublisher) PublishAll(message sse.Message) {
	p.mu.Lock()
	p.messages = append(p.messages, message)
	p.mu.Unlock()
}

func (p *testPublisher) all() []sse.Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]sse.Message(nil), p.messages...)
}

type runnerEnv struct {
	conn      *ngp.Conn
	ctx       context.Context
	records   *oprec.Store
	clock     *testClock
	stepper   *testStepper
	publisher *testPublisher
	runner    *Runner
}

func newRunnerEnv(t *testing.T) *runnerEnv {
	t.Helper()
	return newRunnerEnvWith(t, fakengp.Options{})
}

func newRunnerEnvWith(t *testing.T, opts fakengp.Options) *runnerEnv {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	opts.Password = testPassword
	server := fakengp.New(opts)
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
	clock := newTestClock()
	stepper := &testStepper{}
	publisher := &testPublisher{}
	records := oprec.New()
	runner := &Runner{
		Instance: "instance-a", Sessions: testSessions{session: session}, KV: conn, Conn: conn, Clock: clock,
		Records: records, Stepper: stepper, Publisher: publisher,
		Options: Options{Lease: 15 * time.Second, Renew: 5 * time.Second, Skew: 5 * time.Second,
			Call: 8 * time.Second, Poll: 2 * time.Second, Resolve: 120 * time.Second},
	}
	return &runnerEnv{conn: conn, ctx: ngp.WithToken(t.Context(), session.Token), records: records,
		clock: clock, stepper: stepper, publisher: publisher, runner: runner}
}

func (e *runnerEnv) create(t *testing.T, id string, items int) oprec.Op {
	t.Helper()
	op := oprec.Op{V: 1, ID: id, Actor: "root", CreatedAt: e.clock.Now(), State: "running"}
	for i := 0; i < items; i++ {
		op.Items = append(op.Items, oprec.Item{Index: i, TargetID: testUID, Action: "patch"})
	}
	idem := oprec.Idem{Key: oprec.IdemKey(op.Actor, id), BodyHash: oprec.BodyHash(id), At: op.CreatedAt}
	created, _, err := e.records.Create(e.ctx, e.conn, op, idem, nil, "instance-a")
	if err != nil || !created {
		t.Fatalf("Create: created=%v err=%v", created, err)
	}
	stored, err := e.records.Read(e.ctx, e.conn, id)
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

func (e *runnerEnv) read(t *testing.T, id string) oprec.Op {
	t.Helper()
	op, err := e.records.Read(e.ctx, e.conn, id)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func (e *runnerEnv) writeOp(t *testing.T, op oprec.Op) oprec.Op {
	t.Helper()
	if _, _, err := e.records.Renew(e.ctx, e.conn, op, op.Revision, *op.Lease); err != nil {
		t.Fatal(err)
	}
	return e.read(t, op.ID)
}

func (e *runnerEnv) readUnit(t *testing.T) unitver.Record {
	t.Helper()
	versions := unitver.New(unitver.Options{OpLookup: e.records, Now: e.clock.Now})
	records, err := versions.ReadKeys(e.ctx, e.conn, []string{testUID})
	if err != nil {
		t.Fatal(err)
	}
	return records[testUID]
}

func await(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		if condition() {
			return
		}
		select {
		case <-deadline:
			t.Fatal("условие не наступило")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestNoTakeoverBeforeDeadlinePlusSkew(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-no-takeover", 1)
	op.Lease.Owner = "instance-b"
	if _, _, err := e.records.Renew(e.ctx, e.conn, op, op.Revision, *op.Lease); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(19 * time.Second)
	if err := e.runner.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if execs, _ := e.stepper.counts(); execs != 0 {
		t.Fatal("перехват раньше deadline+skew")
	}
	e.clock.Advance(2 * time.Second)
	if err := e.runner.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { return e.read(t, op.ID).State == "done" })
	got := e.read(t, op.ID)
	if got.Lease != nil || got.Items[0].State != "ok" {
		t.Fatalf("после перехвата: %+v", got)
	}
}

func TestCallDeadlineInsideLease(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-call-deadline", 1)
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatalf("Run: %v; op=%+v; events=%+v", err, e.read(t, op.ID), e.publisher.all())
	}
	e.stepper.mu.Lock()
	defer e.stepper.mu.Unlock()
	if len(e.stepper.deadlines) != 1 || !e.stepper.deadlines[0].Equal(e.clock.Now().Add(8*time.Second)) {
		t.Fatalf("срок вызова: %v", e.stepper.deadlines)
	}
}

func TestStopsOnForeignGen(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-foreign-gen", 1)
	e.stepper.execFn = func(context.Context, oprec.Op, oprec.Item, Prepared) StepResult {
		t.Fatal("Exec после чужого gen")
		return StepResult{}
	}
	e.clock.Advance(21 * time.Second)
	_, taken, err := e.records.TakeOver(e.ctx, e.conn, op, op.Revision, oprec.Lease{Owner: "instance-b", Deadline: e.clock.Now().Add(15 * time.Second)}, e.clock.Now(), 5*time.Second)
	if err != nil || !taken {
		t.Fatalf("TakeOver: taken=%v err=%v", taken, err)
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if execs, _ := e.stepper.counts(); execs != 0 {
		t.Fatal("вызов NGP после чужого gen")
	}
}

func TestCancelLeavesCurrentStep(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-cancel", 2)
	e.stepper.execFn = func(context.Context, oprec.Op, oprec.Item, Prepared) StepResult {
		current := e.read(t, op.ID)
		if _, err := e.records.Cancel(e.ctx, e.conn, current, current.Revision); err != nil {
			t.Fatal(err)
		}
		current.Items[0].State = "ok"
		return StepResult{Item: current.Items[0]}
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	got := e.read(t, op.ID)
	if got.State != "done" || got.Items[0].State != "ok" || got.Items[1].State != "cancel" || !got.CancelRequested {
		t.Fatalf("после отмены: %+v", got)
	}
	if execs, _ := e.stepper.counts(); execs != 1 {
		t.Fatalf("Exec = %d, ожидали только текущий шаг", execs)
	}
}

// ПЗ-1 приёмки ФВ-1 (docs/dev-notes/приёмка-ФВ-1-находки.md, раздел 3д): на стенде отмена легла,
// пока шёл шаг, и снимок NGP держал эхо — новое значение операции с ревизией запроса отмены.
// Итог шага с этой же ревизией конфликтовал, перечитывание без паузы отдавало её же, три
// попытки уходили за миллисекунды, и исполнитель бросал операцию «running»: cancel по пределу
// ожидания отвечал done, а следующая операция получала 409 BUSY. Отмена доводится до done.
func TestCancelDuringStepSurvivesSharedKVEcho(t *testing.T) {
	e := newRunnerEnvWith(t, fakengp.Options{KVEchoLag: 300 * time.Millisecond})
	op := e.create(t, "op-cancel-echo", 2)
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		current := e.read(t, op.ID)
		// Отмена — другой писатель: её Commit ждёт настоящую ревизию, а шаг кончается раньше.
		go func() { _, _ = e.records.Cancel(e.ctx, e.conn, current, current.Revision) }()
		await(t, func() bool { return e.read(t, op.ID).CancelRequested })
		item.State = "ok"
		return StepResult{Item: item}
	}
	final, err := e.runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Run после отмены при эхе SharedKV: %v", err)
	}
	if final.State != "done" || final.Items[0].State != "ok" || final.Items[1].State != "cancel" {
		t.Fatalf("после отмены: %+v", final)
	}
	if got := e.read(t, op.ID); got.State != "done" {
		t.Fatalf("запись операции: state=%q", got.State)
	}
}

func TestResumeFromNext(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-resume-next", 2)
	op.Next = 1
	op.Items[0].State = "ok"
	if _, _, err := e.records.Renew(e.ctx, e.conn, op, op.Revision, *op.Lease); err != nil {
		t.Fatal(err)
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if execs, _ := e.stepper.counts(); execs != 1 || e.stepper.execs[0].Index != 1 {
		t.Fatalf("Exec после восстановления: %+v", e.stepper.execs)
	}
}

func TestWaitsResolveKeepsLeaseAndCapture(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-wait-resolve", 2)
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		if item.Index == 0 {
			return StepResult{Item: item, Unknown: true, WaitUntil: e.clock.Now().Add(120 * time.Second)}
		}
		item.State = "ok"
		return StepResult{Item: item}
	}
	done := make(chan error, 1)
	go func() { _, err := e.runner.Run(context.Background(), op); done <- err }()
	await(t, func() bool {
		current := e.read(t, op.ID)
		return current.Intent != nil && current.Holds[testUID].Equal(e.clock.Now().Add(120*time.Second))
	})
	e.clock.Advance(6 * time.Second)
	await(t, func() bool { return e.read(t, op.ID).Lease.Deadline.After(e.clock.Now()) })
	current := e.read(t, op.ID)
	if current.Intent.Before[0] != "child-before" || e.stepper.execs[0].Index != 0 {
		t.Fatalf("intent: %+v", current.Intent)
	}
	if execs, _ := e.stepper.counts(); execs != 1 {
		t.Fatal("следующий шаг начат до Resolve")
	}
	e.clock.Advance(115 * time.Second)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got := e.read(t, op.ID)
	if execs, resolves := e.stepper.counts(); execs != 2 || resolves != 1 {
		t.Fatalf("Exec/Resolve = %d/%d, ожидали 2/1; op=%+v lease=%+v intent=%+v", execs, resolves, got, *got.Lease, *got.Intent)
	}
	if got.State != "done" || len(got.Holds) != 0 || got.Items[0].State != "ok" || got.Items[1].State != "ok" {
		t.Fatalf("после Resolve: %+v", got)
	}
}

func TestWallClockJumpStopsBeforeSend(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-wall-jump", 1)
	e.stepper.prepareFn = func(context.Context, oprec.Op, oprec.Item) (Prepared, error) {
		e.clock.nowHookAfter = 1
		e.clock.nowHook = func() { e.clock.Advance(11 * time.Second) }
		return Prepared{}, nil
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if execs, _ := e.stepper.counts(); execs != 0 {
		t.Fatal("вызов отправлен после deadline-skew")
	}
	if got := e.read(t, op.ID); got.State != "running" || got.Intent == nil || len(got.Holds) != 1 {
		t.Fatalf("запись после остановки: %+v", got)
	}
}

func TestTakeoverResolvesForeignIntent(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-takeover-resolve", 1)
	op.Lease.Owner = "instance-b"
	op.Intent = &oprec.Intent{Index: 0, Gen: op.Lease.Gen, At: e.clock.Now().Add(-120 * time.Second), Before: []string{"foreign-before"}}
	op.Holds = map[string]time.Time{testUID: e.clock.Now().Add(120 * time.Second)}
	if _, _, err := e.records.Renew(e.ctx, e.conn, op, op.Revision, *op.Lease); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(21 * time.Second)
	if err := e.runner.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { return e.read(t, op.ID).State == "done" })
	if execs, resolves := e.stepper.counts(); execs != 0 || resolves != 1 {
		t.Fatalf("Exec/Resolve = %d/%d, ожидали 0/1", execs, resolves)
	}
}

func TestOperationEventsPublished(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-events", 1)
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	messages := e.publisher.all()
	if len(messages) != 2 || messages[0]["type"] != "operation.progress" || messages[1]["type"] != "operation.finished" {
		t.Fatalf("события: %+v", messages)
	}
	if messages[0]["kind"] != "operation" || messages[0]["entityId"] != op.ID {
		t.Fatalf("конверт progress: %+v", messages[0])
	}
	progress := messages[0]["payload"].(map[string]any)
	if progress["done"] != 1 || progress["total"] != 1 || progress["item"].(oprec.Item).State != "ok" {
		t.Fatalf("payload progress: %+v", progress)
	}
	finished := messages[1]["payload"].(map[string]any)
	if finished["state"] != "done" || finished["ok"] != 1 || finished["failed"] != 0 || finished["cancelled"] != 0 {
		t.Fatalf("payload finished: %+v", finished)
	}
}

func TestHoldKeptWhenResolvedNotAfter(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-hold-not-after", 1)
	op.Intent = &oprec.Intent{Index: 0, Gen: op.Lease.Gen, At: e.clock.Now().Add(-120 * time.Second)}
	op.Holds = map[string]time.Time{testUID: e.clock.Now().Add(120 * time.Second)}
	op = e.writeOp(t, op)
	e.stepper.resolveFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ oprec.Intent, _ time.Time) StepResult {
		item.State = "fail"
		return StepResult{Item: item, Hold: true}
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	got := e.read(t, op.ID)
	if !got.Holds[testUID].Equal(op.Holds[testUID]) {
		t.Fatalf("holds после итога не «после»: %+v", got.Holds)
	}
}

func TestCancelKeepsExistingHold(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-cancel-hold", 1)
	op.Holds = map[string]time.Time{testUID: e.clock.Now().Add(120 * time.Second)}
	op = e.writeOp(t, op)
	if _, err := e.records.Cancel(e.ctx, e.conn, op, op.Revision); err != nil {
		t.Fatal(err)
	}
	op = e.read(t, op.ID)
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, op.ID); !got.Holds[testUID].Equal(op.Holds[testUID]) {
		t.Fatalf("holds после отмены: %+v", got.Holds)
	}
}

func TestReleaseOnlyAfterLastStepOfTarget(t *testing.T) {
	e := newRunnerEnv(t)
	at := e.clock.Now()
	op := oprec.Op{V: 1, ID: "op-release-last-target", Actor: "root", CreatedAt: at, State: "running", Items: []oprec.Item{
		{Index: 0, TargetID: testUID, Action: "patch"},
		{Index: 1, TargetID: testUID, Action: "patch"},
	}}
	idem := oprec.Idem{Key: oprec.IdemKey(op.Actor, op.ID), BodyHash: oprec.BodyHash(op.ID), At: at}
	created, _, err := e.records.Create(e.ctx, e.conn, op, idem,
		map[string]unitver.Record{testUID: {V: 1, Epoch: "abcd0001", N: 1}}, "instance-a")
	if err != nil || !created {
		t.Fatalf("Create: created=%v err=%v", created, err)
	}
	op = e.read(t, op.ID)
	secondStarted := make(chan struct{})
	finishSecond := make(chan struct{})
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		if item.Index == 1 {
			close(secondStarted)
			<-finishSecond
		}
		unit := e.readUnit(t)
		item.State = "ok"
		return StepResult{Item: item, Unit: map[string]oprec.UnitUpdate{testUID: {
			Record: unit, Update: unitver.Update{Bump: true},
		}}}
	}
	done := make(chan error, 1)
	go func() { _, err := e.runner.Run(context.Background(), op); done <- err }()
	await(t, func() bool { return e.read(t, op.ID).Next == 1 })
	if pending := e.readUnit(t).Pending; pending == nil || pending.Owner != "op/"+op.ID {
		t.Fatalf("захват снят между шагами одной цели: %+v", pending)
	}
	close(finishSecond)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if pending := e.readUnit(t).Pending; pending != nil {
		t.Fatalf("захват после последнего шага цели: %+v", pending)
	}
	<-secondStarted
}

// ПЗ-К3, Р8: последний шаг цели без записи объекта (шаг createRule отказал NOT_SUPPORTED) снимает захват,
// оставленный прежним шагом той же цели. Иначе операция done, а запись камеры ещё pending: чтение через другой
// экземпляр отдаёт прежнюю версию (catchUp пропускает pending), и следующая операция получает 412.
func TestLastStepWithoutUnitReleasesHold(t *testing.T) {
	e := newRunnerEnv(t)
	at := e.clock.Now()
	op := oprec.Op{V: 1, ID: "op-release-no-unit", Actor: "root", CreatedAt: at, State: "running", Items: []oprec.Item{
		{Index: 0, TargetID: testUID, Action: "patch"},
		{Index: 1, TargetID: testUID, Action: "createRule"},
	}}
	idem := oprec.Idem{Key: oprec.IdemKey(op.Actor, op.ID), BodyHash: oprec.BodyHash(op.ID), At: at}
	created, _, err := e.records.Create(e.ctx, e.conn, op, idem,
		map[string]unitver.Record{testUID: {V: 1, Epoch: "abcd0001", N: 1}}, "instance-a")
	if err != nil || !created {
		t.Fatalf("Create: created=%v err=%v", created, err)
	}
	op = e.read(t, op.ID)
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		if item.Index == 1 {
			code := "NOT_SUPPORTED"
			item.State, item.Code = "fail", &code
			return StepResult{Item: item}
		}
		item.State = "ok"
		return StepResult{Item: item, Unit: map[string]oprec.UnitUpdate{testUID: {
			Record: e.readUnit(t), Update: unitver.Update{Bump: true},
		}}}
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, op.ID); got.State != "done" {
		t.Fatalf("операция %s, ожидали done", got.State)
	}
	unit := e.readUnit(t)
	if unit.Pending != nil {
		t.Fatalf("захват после последнего шага цели без записи объекта: %+v", unit.Pending)
	}
	if unit.N != 2 {
		t.Fatalf("n = %d, ожидали 2: снятие захвата не меняет версию правки", unit.N)
	}
}

// Шаг удаления сам убирает запись объекта (Remove): снятие захвата её не пишет, иначе Set и Remove одного
// ключа в одном Commit — конфликт CAS на каждой попытке, и операция не завершается.
func TestLastStepRemovingUnitKeepsCleanup(t *testing.T) {
	e := newRunnerEnv(t)
	at := e.clock.Now()
	op := oprec.Op{V: 1, ID: "op-delete-cleanup", Actor: "root", CreatedAt: at, State: "running", Items: []oprec.Item{
		{Index: 0, TargetID: testUID, Action: "patch"},
		{Index: 1, TargetID: testUID, Action: "delete"},
	}}
	idem := oprec.Idem{Key: oprec.IdemKey(op.Actor, op.ID), BodyHash: oprec.BodyHash(op.ID), At: at}
	created, _, err := e.records.Create(e.ctx, e.conn, op, idem,
		map[string]unitver.Record{testUID: {V: 1, Epoch: "abcd0001", N: 1}}, "instance-a")
	if err != nil || !created {
		t.Fatalf("Create: created=%v err=%v", created, err)
	}
	op = e.read(t, op.ID)
	e.stepper.execFn = func(_ context.Context, op oprec.Op, item oprec.Item, _ Prepared) StepResult {
		item.State = "ok"
		unit := e.readUnit(t)
		if item.Index == 0 {
			return StepResult{Item: item, Unit: map[string]oprec.UnitUpdate{testUID: {
				Record: unit, Update: unitver.Update{Bump: true},
			}}}
		}
		if unit.Pending == nil || unit.Pending.Owner != "op/"+op.ID || unit.N != 2 {
			t.Fatalf("перед удалением ожидали захват операции и версию 2 после patch, получили pending=%+v n=%d", unit.Pending, unit.N)
		}
		return StepResult{Item: item, Remove: []string{unitver.Key(testUID)}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := e.runner.Run(ctx, op); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, op.ID); got.State != "done" {
		t.Fatalf("операция %s, ожидали done", got.State)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: unitver.Key(testUID)}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(records, func(rec ngp.KVRecord) bool { return len(rec.Value) > 0 }) {
		t.Fatalf("запись объекта осталась после чистки шага: %+v", records)
	}
}

func TestReexecWritesNewIntentBeforeCall(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-reexec", 1)
	op.Intent = &oprec.Intent{Index: 0, Gen: op.Lease.Gen, At: e.clock.Now().Add(-120 * time.Second)}
	op.Holds = map[string]time.Time{testUID: e.clock.Now()}
	op = e.writeOp(t, op)
	e.stepper.resolveFn = func(context.Context, oprec.Op, oprec.Item, oprec.Intent, time.Time) StepResult {
		return StepResult{Reexec: true}
	}
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		stored := e.read(t, op.ID)
		if stored.Intent == nil || !stored.Intent.At.Equal(e.clock.Now()) {
			t.Fatalf("новый intent не записан до Exec: %+v", stored.Intent)
		}
		if until := stored.Holds[testUID]; until.Before(e.clock.Now().Add(120 * time.Second)) {
			t.Fatalf("holds до нового at+Q: %v", until)
		}
		item.State = "ok"
		return StepResult{Item: item}
	}
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if execs, resolves := e.stepper.counts(); execs != 1 || resolves != 1 {
		t.Fatalf("Exec/Resolve = %d/%d, ожидали 1/1", execs, resolves)
	}
}

func TestSessionPerStep(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-session-per-step", 3)
	sessions := &countingSessions{conn: e.conn}
	e.runner.Sessions = sessions
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if calls := sessions.count(); calls < 3 {
		t.Fatalf("Sessions.Do = %d для трёх шагов, ожидали не меньше трёх", calls)
	}
	if got := e.read(t, op.ID); got.State != "done" {
		t.Fatalf("операция не завершена: %+v", got)
	}
}

func TestRunnerRequiresStepper(t *testing.T) {
	e := newRunnerEnv(t)
	e.runner.Stepper = nil
	op := e.create(t, "op-no-stepper", 1)
	if _, err := e.runner.Run(context.Background(), op); !errors.Is(err, ErrStepperRequired) {
		t.Fatalf("Run без Stepper: %v", err)
	}
}

func TestShortLeaseDefaultsRenewInsideCallWindow(t *testing.T) {
	opts := (Options{Lease: 3 * time.Second, Skew: time.Second}).withDefaults()
	if opts.Renew > opts.Lease-opts.Skew {
		t.Fatalf("Renew=%s позже окна вызова Lease-Skew=%s", opts.Renew, opts.Lease-opts.Skew)
	}
}

// Синхронный Run (POST /units ждёт итог) и Poll того же экземпляра не исполняют операцию дважды:
// пока Run ждёт разбора intent, Poll видит свою running-операцию и не должен запускать второй цикл.
func TestDirectRunExcludesPollOnSameInstance(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-direct-poll", 1)
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		return StepResult{Item: item, Unknown: true, WaitUntil: e.clock.Now().Add(120 * time.Second)}
	}
	done := make(chan oprec.Op, 1)
	go func() {
		final, err := e.runner.Run(context.Background(), op)
		if err != nil {
			t.Error(err)
		}
		done <- final
	}()
	await(t, func() bool { return e.read(t, op.ID).Intent != nil })
	await(t, func() bool { return e.clock.pending() == 1 })
	if err := e.runner.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Второй цикл, если Poll его запустил, успевает поставить свой таймер ожидания разбора.
	time.Sleep(50 * time.Millisecond)
	e.clock.Advance(121 * time.Second)
	final := <-done
	await(t, func() bool { return !e.runner.isActive(op.ID) })
	if execs, resolves := e.stepper.counts(); execs != 1 || resolves != 1 {
		t.Fatalf("Exec/Resolve = %d/%d, ожидали 1/1", execs, resolves)
	}
	if final.State != "done" {
		t.Fatalf("итог синхронного Run: %+v", final)
	}
}

// Если Poll успел запустить операцию раньше синхронного Run, Run не исполняет её второй раз,
// а дожидается фонового исполнения и возвращает его итог.
func TestDirectRunWaitsForActiveRun(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-direct-after-poll", 1)
	release := make(chan struct{})
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		<-release
		item.State = "ok"
		return StepResult{Item: item}
	}
	if err := e.runner.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	await(t, func() bool { execs, _ := e.stepper.counts(); return execs == 1 })
	done := make(chan oprec.Op, 1)
	go func() {
		final, err := e.runner.Run(context.Background(), op)
		if err != nil {
			t.Error(err)
		}
		done <- final
	}()
	close(release)
	final := <-done
	if execs, _ := e.stepper.counts(); execs != 1 {
		t.Fatalf("Exec = %d, ожидали 1", execs)
	}
	if final.State != "done" {
		t.Fatalf("итог синхронного Run: %+v", final)
	}
}

// Отказ корня строки с детьми: дети отменены (applyGroupOutcome), и исполнитель их не готовит.
// Иначе Prepare ребёнка искал несозданного родителя, Run возвращал ошибку, POST /units отвечал 503,
// а операция оставалась running (находка D3 1.3: мастер «Добавить устройства», модель не из каталога NGP).
func TestRootFailureSkipsCancelledChildren(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-root-fail", 2)
	row, parent := 0, 0
	op.Items[0].Row, op.Items[0].Action, op.Items[0].State = &row, "createUnit", "wait"
	op.Items[1].Row, op.Items[1].Action, op.Items[1].State, op.Items[1].ParentRef = &row, "createUnit", "wait", &parent
	op = e.writeOp(t, op)
	prepared := 0
	e.stepper.prepareFn = func(_ context.Context, _ oprec.Op, item oprec.Item) (Prepared, error) {
		prepared++
		if item.Index != 0 {
			return Prepared{}, errors.New("родитель не создан")
		}
		return Prepared{}, nil
	}
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		item.State = "fail"
		code := "UPSTREAM_UNAVAILABLE"
		item.Code = &code
		return StepResult{Item: item}
	}
	final, err := e.runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if final.State != "done" || final.Items[0].State != "fail" || final.Items[1].State != "cancel" {
		t.Fatalf("итог: state=%s items=%+v", final.State, final.Items)
	}
	if execs, _ := e.stepper.counts(); execs != 1 || prepared != 1 {
		t.Fatalf("Exec=%d Prepare=%d, ожидали 1/1", execs, prepared)
	}
}

// Г-1: Exec вернул неизвестный исход с ранним WaitUntil (узел NGP ещё в переходе). Runner зовёт
// Resolve в этот момент, а не через всё окно intent.at + Q.
func TestExecWaitUntilHintsFirstResolve(t *testing.T) {
	e := newRunnerEnv(t)
	op := e.create(t, "op-exec-hint", 1)
	e.stepper.execFn = func(_ context.Context, _ oprec.Op, item oprec.Item, _ Prepared) StepResult {
		item.State = "wait"
		return StepResult{Item: item, Unknown: true, WaitUntil: e.clock.Now().Add(2 * time.Second)}
	}
	done := make(chan oprec.Op, 1)
	go func() {
		final, err := e.runner.Run(context.Background(), op)
		if err != nil {
			t.Error(err)
		}
		done <- final
	}()
	await(t, func() bool { return e.read(t, op.ID).Intent != nil })
	await(t, func() bool { return e.clock.pending() == 1 })
	e.clock.Advance(3 * time.Second)
	select {
	case final := <-done:
		if final.State != "done" {
			t.Fatalf("итог: %+v", final)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Resolve не вызван по подсказке WaitUntil из Exec: Runner ждёт всё окно Resolve")
	}
	if _, resolves := e.stepper.counts(); resolves != 1 {
		t.Fatalf("Resolve = %d, ожидали 1", resolves)
	}
}

// Стенд на Consul (волна С2, часть 4): после перезаписи Updated и снимок держат ревизию запроса,
// и три немедленных повтора CAS упирались в «конфликт CAS». Операция из нескольких шагов проходит.
func TestRunCompletesWhenSharedKVEchoesRevision(t *testing.T) {
	e := newRunnerEnvWith(t, fakengp.Options{KVEchoLag: 50 * time.Millisecond})
	op := e.create(t, "op-consul-echo", 3)
	final, err := e.runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if final.State != "done" {
		t.Fatalf("состояние = %q", final.State)
	}
	if execs, _ := e.stepper.counts(); execs != 3 {
		t.Fatalf("шагов выполнено %d", execs)
	}
}

// Г-7 (волна С2, часть 5): при гонке создания Updated и снимок держат 0.0.0.0.0, и первая же
// запись намерения исполнителя упиралась в три EConflict. Операция из нескольких шагов проходит.
func TestRunCompletesWhenCreateEchoesZeroRevision(t *testing.T) {
	e := newRunnerEnvWith(t, fakengp.Options{KVEchoLag: 300 * time.Millisecond, KVCreateEchoesZero: true})
	op := e.create(t, "op-create-echo", 3)
	if op.Revision == "" || op.Revision == "0.0.0.0.0" {
		t.Fatalf("ревизия после Create = %q", op.Revision)
	}
	final, err := e.runner.Run(context.Background(), op)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if final.State != "done" {
		t.Fatalf("состояние = %q", final.State)
	}
}

// actAsSessions — сеансы стенда после testActAs: Do отдаёт пользователя стенда, DoAs — названного.
type actAsSessions struct {
	stand  ngp.Session
	author ngp.Session
}

func (s actAsSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ngp.WithToken(ctx, s.stand.Token), s.stand)
}

func (s actAsSessions) DoAs(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
	if login != s.author.Login {
		return fmt.Errorf("нет сеанса %s", login)
	}
	return fn(ngp.WithToken(ctx, s.author.Token), s.author)
}

// Т13, Р5: пользователь стенда сменился (testActAs), а операция прежнего автора доходит до конца —
// исполнитель входит как её автор, а не как пользователь стенда.
func TestRunnerUsesAuthorSessionAfterActAs(t *testing.T) {
	e := newRunnerEnv(t)
	root := e.runner.Sessions.(testSessions).session
	e.runner.Sessions = actAsSessions{stand: ngp.Session{Login: "admin", Token: root.Token}, author: root}
	op := e.create(t, "op-act-as", 2)
	if _, err := e.runner.Run(context.Background(), op); err != nil {
		t.Fatal(err)
	}
	if got := e.read(t, op.ID); got.State != "done" {
		t.Fatalf("операция автора после смены пользователя стенда: %+v", got)
	}
}
