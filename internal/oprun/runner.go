package oprun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/sse"
	"configurator-backend/internal/unitid"
	"configurator-backend/internal/unitver"
)

var (
	ErrStepperRequired = errors.New("oprun: не настроен Stepper")
	errRunStopped      = errors.New("oprun: аренда потеряна")
)

// Timer — таймер Clock.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Clock — часы исполнителя; в тестах подменяются ручными.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

type realClock struct{}

func (realClock) Now() time.Time                 { return time.Now() }
func (realClock) NewTimer(d time.Duration) Timer { return realTimer{timer: time.NewTimer(d)} }

type realTimer struct{ timer *time.Timer }

func (t realTimer) C() <-chan time.Time { return t.timer.C }
func (t realTimer) Stop() bool          { return t.timer.Stop() }

// Sessions — тот же контракт, что httpapi.Sessions; *httpapi.devLogin подходит без адаптера.
type Sessions interface {
	Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error
}

// ChangePublisher — поток операций; *sse.Hub подходит через PublishAll.
type ChangePublisher interface {
	PublishAll(message sse.Message)
}

// Options — сроки ADR-010. Нулевые поля получают значения по умолчанию.
type Options struct {
	Lease   time.Duration
	Renew   time.Duration
	Skew    time.Duration
	Call    time.Duration
	Poll    time.Duration
	Resolve time.Duration
}

func (o Options) withDefaults() Options {
	if o.Lease <= 0 {
		o.Lease = 15 * time.Second
	}
	if o.Renew <= 0 {
		o.Renew = 5 * time.Second
	}
	if o.Skew <= 0 {
		o.Skew = 5 * time.Second
	}
	if window := o.Lease - o.Skew; window > 0 && o.Renew > window {
		o.Renew = window
	}
	if o.Call <= 0 {
		o.Call = 8 * time.Second
	}
	if o.Poll <= 0 {
		o.Poll = 2 * time.Second
	}
	if o.Resolve <= 0 {
		o.Resolve = 120 * time.Second
	}
	return o
}

// Runner исполняет операции токеном actor. Start запускает фоном, Run — синхронно (для wait:true).
type Runner struct {
	Instance  string
	Sessions  Sessions
	KV        oprec.KV
	Conn      *ngp.Conn
	Clock     Clock
	Records   *oprec.Store
	Stepper   Stepper
	Publisher ChangePublisher
	OnDone    func(opID string)
	Options   Options

	mu     sync.Mutex
	active map[string]chan struct{}
}

// Start запускает операцию фоном; повторный запуск той же операции на экземпляре игнорируется.
func (r *Runner) Start(op oprec.Op) {
	if _, claimed := r.claim(op.ID); !claimed {
		return
	}
	go func() {
		defer r.markDone(op.ID)
		if _, err := r.runClaimed(context.Background(), op); err != nil && !errors.Is(err, errRunStopped) {
			slog.Warn("исполнение операции остановлено", "operation_id", op.ID, "error", err)
		}
	}()
}

// Run исполняет операцию от next и разбирает intent. Сессия выдаётся заново на каждый шаг и Resolve.
// Операцию на экземпляре исполняет один цикл: синхронный Run (HTTP ждёт итог) и Start из Poll
// берут один захват. Иначе Poll, увидев свою running-операцию во время ожидания разбора intent,
// запускал второй цикл, и оба выполняли шаг или компенсацию: renew при конфликте CAS перечитывает
// запись, видит свою аренду и продолжает. Run без захвата ждёт чужой цикл и продолжает по записи.
func (r *Runner) Run(ctx context.Context, op oprec.Op) (oprec.Op, error) {
	for {
		busy, claimed := r.claim(op.ID)
		if claimed {
			defer r.markDone(op.ID)
			return r.runClaimed(ctx, op)
		}
		select {
		case <-ctx.Done():
			return op, ctx.Err()
		case <-busy:
		}
		// Запись могла уйти вперёд: run перечитает её, если ревизии нет.
		op.Revision = ""
	}
}

func (r *Runner) runClaimed(ctx context.Context, op oprec.Op) (oprec.Op, error) {
	if r.Stepper == nil {
		return op, ErrStepperRequired
	}
	if r.Sessions == nil {
		return op, errors.New("oprun: не настроены Sessions")
	}
	final, err := r.run(ctx, op)
	// Ошибка — не конец операции: Poll запустит её снова на этом экземпляре, и OperationStepper
	// должен сохранить секреты шага (пароль есть только в памяти). Без ошибки run возвращается,
	// когда операция закончена или аренда ушла другому экземпляру.
	if r.OnDone != nil && err == nil {
		r.OnDone(op.ID)
	}
	return final, err
}

// actorSessions — сеансы, которые умеют войти от имени названного пользователя (httpapi.devLogin).
type actorSessions interface {
	DoAs(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error
}

// withSession вызывает fn под сеансом автора операции. Сеансы с DoAs входят как автор: на стенде
// пользователь запросов меняется (actAs, testActAs), а операция прежнего автора должна дойти до
// конца (Т13, строка «Чужая операция: cancel …», ../consolem/tests/api-hardware.js:691).
func (r *Runner) withSession(ctx context.Context, actor string, fn func(context.Context) error) error {
	if as, ok := r.Sessions.(actorSessions); ok && actor != "" {
		return as.DoAs(ctx, actor, func(ctx context.Context, _ ngp.Session) error { return fn(ctx) })
	}
	return r.Sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
		if session.Login != "" && actor != "" && session.Login != actor {
			return fmt.Errorf("oprun: нет сессии actor %q", actor)
		}
		return fn(ctx)
	})
}

func (r *Runner) run(ctx context.Context, operation oprec.Op) (oprec.Op, error) {
	op := operation
	if op.Revision == "" {
		err := r.withSession(ctx, operation.Actor, func(ctx context.Context) error {
			var err error
			op, err = r.records().Read(ctx, r.KV, operation.ID)
			return err
		})
		if err != nil {
			return op, err
		}
	}
	// hint — WaitUntil из Exec с неизвестным исходом: первый Resolve не позже него (Г-1).
	var hint time.Time
	for op.State == "running" {
		if !r.owned(op) {
			return op, nil
		}
		if op.Intent != nil {
			stopped, err := r.resolveLoop(ctx, &op, hint)
			hint = time.Time{}
			if err != nil {
				return op, err
			}
			if stopped {
				return op, nil
			}
			continue
		}
		_, found := nextItem(op)
		if !found {
			return op, r.finish(ctx, &op)
		}
		stopped, err := r.runStep(ctx, &op, &hint)
		if err != nil {
			return op, err
		}
		if stopped {
			return op, nil
		}
	}
	return op, nil
}

func (r *Runner) runStep(ctx context.Context, op *oprec.Op, hint *time.Time) (bool, error) {
	ctx = ngp.WithOrigin(ctx, op.Origin)
	var stopped bool
	err := r.withSession(ctx, op.Actor, func(ctx context.Context) error {
		item, _ := nextItem(*op)
		item = substituteCreatedParent(*op, item)
		if op.CancelRequested {
			item.State = "cancel"
			var err error
			stopped, err = r.commitCancellation(ctx, op, item)
			return err
		}
		prepared, err := r.Stepper.Prepare(ctx, r.Conn, *op, item)
		if err != nil {
			return err
		}
		if prepared.Final != nil {
			stopped, err = r.commitResult(ctx, op, *prepared.Final)
			return err
		}
		stopped, err = r.writeIntent(ctx, op, item, prepared)
		if err != nil || stopped {
			return err
		}
		result, sent := r.exec(ctx, *op, item, prepared)
		if !sent {
			stopped = true
			return nil
		}
		if result.Unknown {
			*hint = result.WaitUntil
			return nil
		}
		stopped, err = r.commitResult(ctx, op, result)
		return err
	})
	return stopped, err
}

func (r *Runner) records() *oprec.Store {
	if r.Records != nil {
		return r.Records
	}
	return oprec.New()
}

func (r *Runner) clock() Clock {
	if r.Clock != nil {
		return r.Clock
	}
	return realClock{}
}

func (r *Runner) options() Options { return r.Options.withDefaults() }

func (r *Runner) owned(op oprec.Op) bool {
	return op.Lease != nil && op.Lease.Owner == r.Instance
}

// nextItem — первый шаг от next, ещё не получивший итога. Шаг с итогом пропускается: отказ корня
// строки отменяет её детей (applyGroupOutcome) раньше, чем next до них дойдёт, а Prepare
// отменённого ребёнка искал бы несозданного родителя.
func nextItem(op oprec.Op) (oprec.Item, bool) {
	var next oprec.Item
	found := false
	for _, item := range op.Items {
		if item.Index < op.Next || item.State == "ok" || item.State == "fail" || item.State == "cancel" {
			continue
		}
		if !found || item.Index < next.Index {
			next, found = item, true
		}
	}
	return next, found
}

func (r *Runner) writeIntent(ctx context.Context, op *oprec.Op, item oprec.Item, prepared Prepared) (bool, error) {
	for range 3 {
		if !r.owned(*op) {
			return true, nil
		}
		now := r.clock().Now()
		op.Intent = &oprec.Intent{Index: item.Index, Gen: op.Lease.Gen, At: now, Before: append([]string(nil), prepared.Before...)}
		op.Holds = maps.Clone(op.Holds)
		if op.Holds == nil {
			op.Holds = map[string]time.Time{}
		}
		until := now.Add(r.options().Resolve)
		if previous := op.Holds[item.TargetID]; previous.After(until) {
			until = previous
		}
		op.Holds[item.TargetID] = until
		op.Lease.Deadline = now.Add(r.options().Lease)
		rev, lost, err := r.records().Renew(ctx, r.KV, *op, op.Revision, *op.Lease)
		if lost {
			return true, nil
		}
		if errors.Is(err, oprec.ErrConflict) {
			fresh, readErr := r.records().ReadAfterConflict(ctx, r.KV, op.ID, op.Revision)
			if readErr != nil {
				return false, readErr
			}
			*op = fresh
			continue
		}
		if err != nil {
			return false, err
		}
		op.Revision = rev
		return false, nil
	}
	return false, oprec.ErrConflict
}

func (r *Runner) exec(ctx context.Context, op oprec.Op, item oprec.Item, prepared Prepared) (StepResult, bool) {
	callCtx, cancel, ok := r.callContext(ctx, op)
	if !ok {
		return StepResult{}, false
	}
	defer cancel()
	return r.Stepper.Exec(callCtx, r.Conn, op, item, prepared), true
}

func (r *Runner) callContext(ctx context.Context, op oprec.Op) (context.Context, context.CancelFunc, bool) {
	if op.Lease == nil {
		return ctx, func() {}, false
	}
	now := r.clock().Now()
	limit := op.Lease.Deadline.Add(-r.options().Skew)
	if !now.Before(limit) {
		return ctx, func() {}, false
	}
	deadline := now.Add(r.options().Call)
	if limit.Before(deadline) {
		deadline = limit
	}
	callCtx, cancel := context.WithDeadline(ctx, deadline)
	return callCtx, cancel, true
}

func (r *Runner) waitResolve(ctx context.Context, op *oprec.Op, result StepResult) (bool, error) {
	waitUntil := result.WaitUntil
	if waitUntil.IsZero() {
		waitUntil = op.Intent.At.Add(r.options().Resolve)
	}
	for {
		if !r.owned(*op) {
			return true, nil
		}
		now := r.clock().Now()
		if now.Before(waitUntil) {
			var stopped bool
			err := r.withSession(ctx, op.Actor, func(ctx context.Context) error {
				var err error
				stopped, err = r.renewIfDue(ctx, op)
				return err
			})
			if err != nil || stopped {
				return stopped, err
			}
			delay := r.options().Renew
			if remaining := waitUntil.Sub(r.clock().Now()); remaining < delay {
				delay = remaining
			}
			timer := r.clock().NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false, ctx.Err()
			case <-timer.C():
			}
			continue
		}
		var stopped bool
		err := r.withSession(ctx, op.Actor, func(ctx context.Context) error {
			var err error
			stopped, err = r.renewBeforeCall(ctx, op)
			if err != nil || stopped {
				return err
			}
			callCtx, cancel, ok := r.callContext(ctx, *op)
			if !ok {
				stopped = true
				return nil
			}
			result = r.Stepper.Resolve(callCtx, r.Conn, *op, op.Items[op.Intent.Index], *op.Intent, r.clock().Now())
			cancel()
			if result.Reexec || result.Unknown {
				return nil
			}
			stopped, err = r.commitResult(ctx, op, result)
			return err
		})
		if err != nil || stopped {
			return stopped, err
		}
		if result.Reexec {
			err := r.withSession(ctx, op.Actor, func(ctx context.Context) error {
				item := op.Items[op.Intent.Index]
				prepared := Prepared{Before: append([]string(nil), op.Intent.Before...)}
				var err error
				stopped, err = r.writeIntent(ctx, op, item, prepared)
				if err != nil || stopped {
					return err
				}
				result, sent := r.exec(ctx, *op, item, prepared)
				if !sent {
					stopped = true
					return nil
				}
				if !result.Unknown {
					stopped, err = r.commitResult(ctx, op, result)
				}
				return err
			})
			if err != nil || stopped {
				return stopped, err
			}
		}
		if !result.Unknown {
			return false, nil
		}
		waitUntil = result.WaitUntil
		if !waitUntil.After(r.clock().Now()) {
			waitUntil = r.clock().Now().Add(r.options().Resolve)
		}
	}
}

// resolveLoop разбирает intent. Без подсказки первый Resolve — в intent.at + Q (ADR-010 п. 5);
// подсказка hint из Exec (шаг знает, что итог скоро виден) переносит его раньше, но не позже окна.
func (r *Runner) resolveLoop(ctx context.Context, op *oprec.Op, hint time.Time) (bool, error) {
	at := op.Intent.At.Add(r.options().Resolve)
	if !hint.IsZero() && hint.Before(at) {
		at = hint
	}
	return r.waitResolve(ctx, op, StepResult{Unknown: true, WaitUntil: at})
}

func (r *Runner) renewIfDue(ctx context.Context, op *oprec.Op) (bool, error) {
	if op.Lease == nil {
		return true, nil
	}
	if r.clock().Now().Before(op.Lease.Deadline.Add(-r.options().Lease + r.options().Renew)) {
		return false, nil
	}
	return r.renew(ctx, op)
}

// renewBeforeCall продлевает аренду перед вызовом NGP из Resolve, если до deadline−S осталось
// меньше полного срока вызова min(C, L−S) (ADR-010, протокол шага, п. 2). Иначе Resolve,
// пришедшийся перед точкой продления, получает срок в миллисекунды, чтение объекта истекает
// и шаг завершается unknownOutcome вместо повтора (находка T-06б).
func (r *Runner) renewBeforeCall(ctx context.Context, op *oprec.Op) (bool, error) {
	if op.Lease == nil {
		return true, nil
	}
	if op.Lease.Deadline.Add(-r.options().Skew).Sub(r.clock().Now()) >= r.callBudget() {
		return r.renewIfDue(ctx, op)
	}
	return r.renew(ctx, op)
}

// callBudget — полный срок вызова NGP при свежей аренде: min(C, L−S).
func (r *Runner) callBudget() time.Duration {
	o := r.options()
	return min(o.Call, o.Lease-o.Skew)
}

func (r *Runner) renew(ctx context.Context, op *oprec.Op) (bool, error) {
	for range 3 {
		op.Lease.Deadline = r.clock().Now().Add(r.options().Lease)
		rev, lost, err := r.records().Renew(ctx, r.KV, *op, op.Revision, *op.Lease)
		if lost {
			return true, nil
		}
		if errors.Is(err, oprec.ErrConflict) {
			fresh, readErr := r.records().ReadAfterConflict(ctx, r.KV, op.ID, op.Revision)
			if readErr != nil {
				return false, readErr
			}
			if !r.owned(fresh) {
				return true, nil
			}
			*op = fresh
			continue
		}
		if err != nil {
			return false, err
		}
		op.Revision = rev
		return false, nil
	}
	return false, oprec.ErrConflict
}

func (r *Runner) commitCancellation(ctx context.Context, op *oprec.Op, item oprec.Item) (bool, error) {
	return r.commit(ctx, op, StepResult{Item: item}, true)
}

func (r *Runner) commitResult(ctx context.Context, op *oprec.Op, result StepResult) (bool, error) {
	return r.commit(ctx, op, result, false)
}

func (r *Runner) commit(ctx context.Context, op *oprec.Op, base StepResult, cancellation bool) (bool, error) {
	for attempt := range 3 {
		if !r.owned(*op) {
			return true, nil
		}
		if attempt > 0 && base.Refresh != nil {
			set, remove, err := base.Refresh(ctx)
			if err != nil {
				return false, err
			}
			base.Set, base.Remove = set, remove
		}
		// Каждая попытка собирает итог заново от base: иначе ключи резерва копятся в Remove.
		result := base
		result.Set = slices.Clone(base.Set)
		result.Remove = slices.Clone(base.Remove)
		if !cancellation {
			var action struct {
				ID string `json:"id"`
			}
			if result.Item.Action == "action" && json.Unmarshal(result.Item.Req, &action) == nil && action.ID == "format" {
				op.NoUndo = true
			}
			applyGroupOutcome(op, &result)
			result.Remove = append(result.Remove, finishedReservationKeys(*op, result.Item)...)
		}
		if !cancellation && !result.Hold {
			op.Holds = maps.Clone(op.Holds)
			delete(op.Holds, result.Item.TargetID)
		}
		release := !result.Hold && lastTargetStep(*op, result.Item)
		for uid, update := range result.Unit {
			update.Release = release
			result.Unit[uid] = update
		}
		if release && len(result.Unit) == 0 && result.Item.TargetID != "" && !cleansUnit(result, result.Item.TargetID) {
			// Последний шаг цели без записи объекта (отказ, шаг правила) снимает захват прежнего шага той же
			// цели: иначе операция done, а запись ещё pending, и чтение через другой экземпляр отдаёт
			// прежнюю версию (ПЗ-К3, Р8).
			held, err := r.heldUnit(ctx, op.ID, result.Item.TargetID)
			if err != nil {
				return false, err
			}
			if held != nil {
				result.Unit = map[string]oprec.UnitUpdate{result.Item.TargetID: {Record: *held, Release: true}}
			}
		}
		rev, lost, err := r.records().StepWithCleanup(ctx, r.KV, *op, op.Revision, result.Item, result.Unit, result.Set, result.Remove)
		if lost {
			return true, nil
		}
		if errors.Is(err, oprec.ErrConflict) {
			fresh, readErr := r.records().ReadAfterConflict(ctx, r.KV, op.ID, op.Revision)
			if readErr != nil {
				return false, readErr
			}
			if !r.owned(fresh) {
				return true, nil
			}
			*op = fresh
			continue
		}
		if err != nil {
			return false, err
		}
		op.Revision = rev
		op.Intent = nil
		previousState := ""
		for i := range op.Items {
			if op.Items[i].Index == result.Item.Index {
				previousState = op.Items[i].State
				op.Items[i] = result.Item
			}
		}
		if result.Item.Index >= op.Next {
			op.Next = result.Item.Index + 1
		}
		if !cancellation || (previousState != "" && previousState != "wait") {
			r.publishProgress(*op, result.Item)
		}
		return false, nil
	}
	return false, oprec.ErrConflict
}

// cleansUnit — шаг сам пишет или удаляет запись объекта uid (чистка шага удаления): захват снимает она.
func cleansUnit(result StepResult, uid string) bool {
	key := unitver.Key(uid)
	if slices.Contains(result.Remove, key) {
		return true
	}
	return slices.ContainsFunc(result.Set, func(rec ngp.KVRecord) bool { return rec.Key == key })
}

// heldUnit — запись объекта uid, если её держит захват этой операции; иначе nil.
func (r *Runner) heldUnit(ctx context.Context, opID, uid string) (*unitver.Record, error) {
	recs, err := unitver.New(unitver.Options{}).ReadKeys(ctx, r.KV, []string{uid})
	if err != nil {
		return nil, err
	}
	rec, ok := recs[uid]
	if !ok || rec.Pending == nil || rec.Pending.Owner != "op/"+opID {
		return nil, nil
	}
	return &rec, nil
}

func lastTargetStep(op oprec.Op, current oprec.Item) bool {
	for _, item := range op.Items {
		if item.Index > current.Index && item.TargetID == current.TargetID {
			return false
		}
	}
	return true
}

func substituteCreatedParent(op oprec.Op, item oprec.Item) oprec.Item {
	if item.ParentRef == nil {
		return item
	}
	for _, parent := range op.Items {
		if parent.Index == *item.ParentRef && parent.CreatedID != nil {
			item.TargetID = *parent.CreatedID
			break
		}
	}
	return item
}

func sameRow(a, b *int) bool {
	return a != nil && b != nil && *a == *b
}

func applyGroupOutcome(op *oprec.Op, result *StepResult) {
	if result.Item.State != "fail" || result.Item.Action == "removed" || !hasGroupChildren(*op, result.Item.Row) {
		return
	}
	var root *oprec.Item
	maxIndex := result.Item.Index
	for i := range op.Items {
		item := &op.Items[i]
		if item.Index > maxIndex {
			maxIndex = item.Index
		}
		if !sameRow(item.Row, result.Item.Row) {
			continue
		}
		if root == nil {
			root = item
		}
		if item.Index > result.Item.Index && item.State != "ok" && item.State != "fail" {
			item.State = "cancel"
		}
	}
	if root == nil || root.CreatedID == nil || root.Action == "removed" {
		return
	}
	for _, item := range op.Items {
		if sameRow(item.Row, root.Row) && item.Action == "removed" {
			return
		}
	}
	// ADR-020, п. 3: после отказа группы корень снимается отдельным шагом после чтения.
	op.Items = append(op.Items, oprec.Item{
		Index: maxIndex + 1, TargetID: *root.CreatedID, Action: "removed", Req: root.Req,
		Row: root.Row, State: "wait", Undo: root.Undo,
	})
}

func hasGroupChildren(op oprec.Op, row *int) bool {
	for _, item := range op.Items {
		if sameRow(item.Row, row) && item.ParentRef != nil {
			return true
		}
	}
	return false
}

func finishedReservationKeys(op oprec.Op, current oprec.Item) []string {
	if current.Row == nil {
		return nil
	}
	for _, item := range op.Items {
		if sameRow(item.Row, current.Row) && item.Index > current.Index && item.State != "ok" && item.State != "fail" && item.State != "cancel" {
			return nil
		}
	}
	for _, item := range op.Items {
		if !sameRow(item.Row, current.Row) {
			continue
		}
		var body struct {
			Kind       string         `json:"kind"`
			Properties map[string]any `json:"properties"`
		}
		if json.Unmarshal(item.Req, &body) != nil || body.Kind != "camera" {
			continue
		}
		var undo map[string]any
		identifier := ""
		if json.Unmarshal(item.Undo.Before, &undo) == nil {
			identifier, _ = undo["identifier"].(string)
		}
		n, err := strconv.Atoi(identifier)
		if err == nil && n > 0 {
			return []string{unitid.Key(n)}
		}
	}
	return nil
}

func (r *Runner) finish(ctx context.Context, op *oprec.Op) error {
	return r.withSession(ctx, op.Actor, func(ctx context.Context) error {
		history, err := r.records().ReadHistory(ctx, r.KV)
		if err != nil {
			return err
		}
		finished, _, err := r.records().Finish(ctx, r.KV, *op, op.Revision, history, r.clock().Now())
		if errors.Is(err, oprec.ErrLostLease) {
			return nil
		}
		if err != nil {
			return err
		}
		*op = finished
		r.publishFinished(finished)
		return r.records().Cleanup(ctx, r.KV, r.clock().Now())
	})
}

// Poll находит running-операции, возобновляет свои и перехватывает чужие после deadline+skew.
func (r *Runner) Poll(ctx context.Context) error {
	var records []ngp.KVRecord
	err := r.Sessions.Do(ctx, func(ctx context.Context, _ ngp.Session) error {
		var err error
		records, err = r.KV.KVGet(ctx, nil, false)
		return err
	})
	if err != nil {
		return err
	}
	for _, record := range records {
		if !strings.HasPrefix(record.Key, oprec.OpPrefix) || record.Revision == "" {
			continue
		}
		var op oprec.Op
		if err := json.Unmarshal(record.Value, &op); err != nil {
			return fmt.Errorf("oprun: запись %s: %w", record.Key, err)
		}
		op.Revision = record.Revision
		if op.State != "running" || r.isActive(op.ID) {
			continue
		}
		if r.owned(op) {
			r.Start(op)
			continue
		}
		err := r.Sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
			if session.Login != "" && op.Actor != "" && session.Login != op.Actor {
				return nil
			}
			lease := oprec.Lease{Owner: r.Instance, Deadline: r.clock().Now().Add(r.options().Lease)}
			rev, taken, err := r.records().TakeOver(ctx, r.KV, op, op.Revision, lease, r.clock().Now(), r.options().Skew)
			if errors.Is(err, oprec.ErrConflict) {
				return nil
			}
			if err != nil || !taken {
				return err
			}
			fresh, err := r.records().Read(ctx, r.KV, op.ID)
			if err != nil {
				return err
			}
			fresh.Revision = rev
			r.Start(fresh)
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// claim захватывает операцию для цикла исполнения на экземпляре. Если она уже исполняется,
// возвращает канал, который закроется по окончании того цикла.
func (r *Runner) claim(id string) (<-chan struct{}, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.active == nil {
		r.active = map[string]chan struct{}{}
	}
	if busy, ok := r.active[id]; ok {
		return busy, false
	}
	r.active[id] = make(chan struct{})
	return nil, true
}

func (r *Runner) markDone(id string) {
	r.mu.Lock()
	if busy, ok := r.active[id]; ok {
		close(busy)
		delete(r.active, id)
	}
	r.mu.Unlock()
}

func (r *Runner) isActive(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.active[id]
	return ok
}

func (r *Runner) publishProgress(op oprec.Op, item oprec.Item) {
	if r.Publisher == nil {
		return
	}
	r.Publisher.PublishAll(sse.Message{
		"type": "operation.progress", "kind": "operation", "entityId": op.ID,
		"payload": map[string]any{"item": item, "done": countItems(op.Items, "ok", "fail", "cancel"), "total": len(op.Items)},
	})
}

func (r *Runner) publishFinished(op oprec.Op) {
	if r.Publisher == nil {
		return
	}
	r.Publisher.PublishAll(sse.Message{
		"type": "operation.finished", "kind": "operation", "entityId": op.ID,
		"payload": map[string]any{
			"state": op.State, "ok": countItems(op.Items, "ok"),
			"failed": countItems(op.Items, "fail"), "cancelled": countItems(op.Items, "cancel"),
		},
	})
}

func countItems(items []oprec.Item, states ...string) int {
	count := 0
	for _, item := range items {
		for _, state := range states {
			if item.State == state {
				count++
				break
			}
		}
	}
	return count
}
