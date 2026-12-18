package schedexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
)

// Executor — ведущий исполнитель расписаний и режимов (ADR-032).
type Executor struct {
	Instance string
	KV       KV
	TZ       TZ
	Do       Do
	Clock    Clock
	Location func(context.Context) (*time.Location, error)
	Log      *slog.Logger
	Options  Options

	// Hooks для детерминированного тестирования гонок и сроков (nil в бою).
	beforeIntentCommit func()
	afterIntentCommit  func()

	wakeCh chan struct{}

	mu              sync.Mutex
	lastReconcileAt time.Time
	lastInputRevs   map[string]string

	// Метрики (ADR-032, «Наблюдаемость»).
	RightsErrors     atomic.Int64
	UnresolvedPasses atomic.Int64
}

// New создаёт исполнитель с системным токеном do.
func New(instance string, kv KV, tz TZ, do Do, opts Options) *Executor {
	return &Executor{
		Instance: instance,
		KV:       kv,
		TZ:       tz,
		Do:       do,
		Clock:    realClock{},
		Log:      slog.Default(),
		Options:  opts.withDefaults(),
		wakeCh:   make(chan struct{}, 1),
	}
}

func (e *Executor) opts() Options {
	return e.Options.withDefaults()
}

func (e *Executor) now() time.Time {
	if e.Clock != nil {
		return e.Clock.Now()
	}
	return time.Now()
}

func (e *Executor) log() *slog.Logger {
	if e.Log != nil {
		return e.Log
	}
	return slog.Default()
}

func (e *Executor) withSystem(ctx context.Context, fn func(context.Context) error) error {
	if e.Do == nil {
		return fn(ctx)
	}
	return e.Do(ctx, fn)
}

func (e *Executor) location(ctx context.Context) (*time.Location, error) {
	if e.Location == nil {
		return time.Local, nil
	}
	loc, err := e.Location(ctx)
	if err != nil {
		return nil, err
	}
	if loc == nil {
		return time.Local, nil
	}
	return loc, nil
}

// Notify будит цикл исполнителя для внеочередной сверки (если этот экземпляр — ведущий).
func (e *Executor) Notify() {
	if e == nil || e.wakeCh == nil {
		return
	}
	select {
	case e.wakeCh <- struct{}{}:
	default:
	}
}

// Applied возвращает appliedAt ведущего из SharedKV (контракт 6.2 плана 3.4).
func (e *Executor) Applied(ctx context.Context) (time.Time, error) {
	var applied time.Time
	err := e.withSystem(ctx, func(sysCtx context.Context) error {
		rec, found, err := e.readLeader(sysCtx)
		if err != nil || !found {
			return err
		}
		applied = rec.AppliedAt
		return nil
	})
	return applied, err
}

// ActiveMode возвращает режим, действующий в момент now по входам последней применённой
// сверки ведущего, или nil: режим ещё не применён или обычная работа (../consolem/api/BACKEND.md:567).
func (e *Executor) ActiveMode(ctx context.Context, now time.Time) (*schedule.ObjectMode, error) {
	var mode *schedule.ObjectMode
	err := e.withSystem(ctx, func(sysCtx context.Context) error {
		rec, found, err := e.readLeader(sysCtx)
		if err != nil || !found || rec.Modes == nil {
			return err
		}
		mode = rec.Modes.Mode(now)
		return nil
	})
	return mode, err
}

// WaitApplied будит локального исполнителя и ждёт, пока appliedAt ведущего догонит writtenAt
// (ADR-032, пп. 14–15): не дольше W от вызова, срока ctx и срока запроса WithWaitDeadline (ПП-1).
func (e *Executor) WaitApplied(ctx context.Context, writtenAt time.Time) error {
	e.Notify()
	opts := e.opts()
	target := writtenAt.UTC().Add(opts.WaitSkew)
	deadline := time.Now().Add(opts.Wait)
	if request, ok := waitDeadline(ctx); ok && request.Before(deadline) {
		deadline = request
	}
	waitCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	for {
		applied, err := e.Applied(waitCtx)
		if err == nil && !applied.IsZero() && !applied.Before(target) {
			return nil
		}
		timer := time.NewTimer(opts.WaitPoll)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			return waitCtx.Err()
		case <-timer.C:
		}
	}
}

// Run запускает фоновый цикл исполнителя до отмены ctx.
func (e *Executor) Run(ctx context.Context) {
	if e.wakeCh == nil {
		e.wakeCh = make(chan struct{}, 1)
	}
	opts := e.opts()
	if err := e.Step(ctx, true); err != nil && ctx.Err() == nil {
		e.log().Warn("исполнитель расписаний: первый проход", "error", err)
	}
	ticker := time.NewTicker(opts.Poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.wakeCh:
			if err := e.Step(ctx, true); err != nil && ctx.Err() == nil {
				e.log().Warn("исполнитель расписаний: проход по сигналу", "error", err)
			}
		case <-ticker.C:
			if err := e.Step(ctx, false); err != nil && ctx.Err() == nil {
				e.log().Warn("исполнитель расписаний: периодический проход", "error", err)
			}
		}
	}
}

// Step выполняет один шаг цикла исполнителя: проверка/захват аренды, удержание Q,
// проверка изменений SharedKV и при необходимости полный проход сверки.
func (e *Executor) Step(ctx context.Context, force bool) error {
	return e.withSystem(ctx, func(sysCtx context.Context) error {
		return e.stepSystem(sysCtx, force)
	})
}

func (e *Executor) stepSystem(ctx context.Context, force bool) error {
	opts := e.opts()
	now := e.now().UTC()

	rec, found, err := e.readLeader(ctx)
	if err != nil {
		return err
	}

	tookOver := false
	if !found {
		rec = LeaderRecord{
			V:        recordVersion,
			Owner:    e.Instance,
			Gen:      1,
			Deadline: now.Add(opts.Lease),
		}
		committed, ok, err := e.commitLeader(ctx, rec)
		if err != nil || !ok {
			return err
		}
		rec = committed
		tookOver = true
	} else if rec.Owner != e.Instance {
		// Перехват только после deadline + S (ADR-032, п. 8).
		if now.Before(rec.Deadline.Add(opts.Skew)) {
			return nil
		}
		next := rec
		next.V = recordVersion
		next.Owner = e.Instance
		next.Gen = rec.Gen + 1
		next.Deadline = now.Add(opts.Lease)
		committed, ok, err := e.commitLeader(ctx, next)
		if err != nil || !ok {
			return err
		}
		rec = committed
		tookOver = true
	}

	// Удержание после перехвата (ADR-032, п. 11): чужой неразобранный intent запрещает запись до intent.at + Q.
	if rec.Intent != nil && rec.Intent.Gen != rec.Gen {
		e.UnresolvedPasses.Add(1)
		if now.Before(rec.Intent.At.Add(opts.Hold)) {
			return e.renewIfNeeded(ctx, rec, now, opts)
		}
		force = true
	}

	pulseDue := !rec.PulseAt.IsZero() && !now.Before(rec.PulseAt.Add(opts.Pulse))
	needReconcile := force || tookOver || rec.Intent != nil || pulseDue

	e.mu.Lock()
	lastReconcile := e.lastReconcileAt
	lastRevs := e.lastInputRevs
	e.mu.Unlock()

	if !needReconcile && (lastReconcile.IsZero() || !now.Before(lastReconcile.Add(opts.Reconcile))) {
		needReconcile = true
	}
	if !needReconcile {
		changed, err := inputsChanged(ctx, e.KV, lastRevs)
		if err != nil {
			return err
		}
		needReconcile = changed
	}
	if !needReconcile {
		return e.renewIfNeeded(ctx, rec, now, opts)
	}

	return e.reconcile(ctx, rec, pulseDue, opts)
}

func (e *Executor) renewIfNeeded(ctx context.Context, rec LeaderRecord, now time.Time, opts Options) error {
	if rec.Deadline.Sub(now) > opts.Lease-opts.Renew {
		return nil
	}
	next := rec
	next.Deadline = now.Add(opts.Lease)
	_, _, err := e.commitLeader(ctx, next)
	return err
}

func (e *Executor) reconcile(ctx context.Context, rec LeaderRecord, pulseDue bool, opts Options) error {
	// 1. Свежо читаем входы и запоминаем snapshotAt.
	snapshotAt := e.now().UTC()
	loaded, err := readInputs(ctx, e.KV)
	if err != nil {
		return err
	}

	// 2. Считаем желаемые зоны.
	loc, err := e.location(ctx)
	if err != nil {
		return err
	}
	from, horizon := computeHorizon(e.now().In(loc), rec.Horizon, opts.HorizonDays)
	nextPulseSeq := rec.PulseSeq
	if pulseDue {
		nextPulseSeq++
	}
	desired, err := buildDesiredZones(loaded, from, horizon, nextPulseSeq)
	if err != nil {
		return err
	}

	// 3. Читаем фактические зоны бакенда BatchGetZones на своём узле.
	actual, err := e.readManagedZones(ctx, desired)
	if err != nil {
		return err
	}

	// 4. Строим дельту.
	delta, hasChanges := buildDelta(actual, desired)

	// 5. Пустая дельта — обновляем appliedAt и выходим.
	if !hasChanges {
		now := e.now().UTC()
		next := rec
		next.Intent = nil
		next.AppliedAt = maxTime(rec.AppliedAt, snapshotAt)
		next.Modes = schedule.ModeInputs(loaded.inputs)
		next.Horizon = horizon.UTC()
		if next.PulseAt.IsZero() {
			next.PulseAt = snapshotAt
		}
		next.Deadline = now.Add(opts.Lease)
		_, ok, err := e.commitLeader(ctx, next)
		if err != nil || !ok {
			return err
		}
		e.markReconciled(now, loaded.revs)
		return nil
	}

	// 6. Намерение: CAS intent с продлением deadline; конфликт — остановиться, ничего не вызывать.
	if e.beforeIntentCommit != nil {
		e.beforeIntentCommit()
	}
	now := e.now().UTC()
	withIntent := rec
	withIntent.Intent = &Intent{
		Gen:  rec.Gen,
		At:   now,
		Hash: hashDelta(delta),
	}
	withIntent.Deadline = now.Add(opts.Lease)
	committed, ok, err := e.commitLeader(ctx, withIntent)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	rec = committed
	if e.afterIntentCommit != nil {
		e.afterIntentCommit()
	}

	// 7. Вызов ChangeTimeZones (с батчингом под предел Consul и проверкой срока deadline - S).
	batches := splitDelta(delta, actual, opts.MaxBatchOps)
	for _, batch := range batches {
		callNow := e.now().UTC()
		limit := rec.Deadline.Add(-opts.Skew)
		if !limit.After(callNow) {
			// Срок аренды с запасом S прошёл — вызов запрещён (ADR-032, п. 9.7; ADR-010, п. 2).
			return nil
		}
		callBudget := opts.Call
		if rem := limit.Sub(callNow); rem < callBudget {
			callBudget = rem
		}
		callCtx, cancel := context.WithTimeout(ctx, callBudget)
		err := e.TZ.ChangeTimeZones(callCtx, batch)
		cancel()
		if err != nil {
			if isPermissionDenied(err) {
				e.RightsErrors.Add(1)
				e.log().Error("исполнитель расписаний: нет права SETTINGS_SETUP на ChangeTimeZones", "error", err)
			}
			// Intent остаётся в записи; следующий проход начнётся заново с п. 1.
			return err
		}
	}

	// 8. Итог: перечитываем зоны; совпали — снимаем intent и ставим appliedAt = snapshotAt.
	verified, err := e.readManagedZones(ctx, desired)
	if err != nil {
		return err
	}
	if _, stillDiff := buildDelta(verified, desired); stillDiff {
		e.UnresolvedPasses.Add(1)
		return nil
	}
	doneNow := e.now().UTC()
	done := rec
	done.Intent = nil
	done.AppliedAt = maxTime(rec.AppliedAt, snapshotAt)
	done.Modes = schedule.ModeInputs(loaded.inputs)
	done.Horizon = horizon.UTC()
	done.PulseSeq = nextPulseSeq
	if pulseDue || done.PulseAt.IsZero() {
		done.PulseAt = doneNow
	}
	done.Deadline = doneNow.Add(opts.Lease)
	_, ok, err = e.commitLeader(ctx, done)
	if err != nil || !ok {
		return err
	}
	e.markReconciled(doneNow, loaded.revs)
	return nil
}

func (e *Executor) markReconciled(at time.Time, revs map[string]string) {
	e.mu.Lock()
	e.lastReconcileAt = at
	e.lastInputRevs = revs
	e.mu.Unlock()
}

func (e *Executor) readManagedZones(ctx context.Context, desired map[string]*tzpb.TimeZone) (map[string]*tzpb.TimeZone, error) {
	stripped, err := e.TZ.ListTimeZones(ctx, true)
	if err != nil {
		return nil, err
	}
	var ids []string
	seen := make(map[string]bool, len(desired))
	for _, z := range stripped {
		if isManagedZone(z, desired) && !seen[z.GetId()] {
			seen[z.GetId()] = true
			ids = append(ids, z.GetId())
		}
	}
	if len(ids) == 0 {
		return map[string]*tzpb.TimeZone{}, nil
	}
	found, _, err := e.TZ.BatchGetZones(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[string]*tzpb.TimeZone, len(found))
	for _, z := range found {
		result[z.GetId()] = z
	}
	return result, nil
}

func (e *Executor) readLeader(ctx context.Context) (LeaderRecord, bool, error) {
	rows, err := e.KV.KVGet(ctx, []ngp.KVRecord{{Key: LeaderKey}}, false)
	if err != nil {
		return LeaderRecord{}, false, err
	}
	if len(rows) == 0 || rows[0].Revision == "" {
		return LeaderRecord{}, false, nil
	}
	var rec LeaderRecord
	if err := json.Unmarshal(rows[0].Value, &rec); err != nil {
		return LeaderRecord{}, false, fmt.Errorf("schedexec: разбор %s: %w", LeaderKey, err)
	}
	rec.Revision = rows[0].Revision
	return rec, true, nil
}

func (e *Executor) commitLeader(ctx context.Context, rec LeaderRecord) (LeaderRecord, bool, error) {
	raw, err := json.Marshal(rec)
	if err != nil {
		return LeaderRecord{}, false, err
	}
	res, err := e.KV.KVCommit(ctx, []ngp.KVRecord{{
		Key:      LeaderKey,
		Revision: rec.Revision,
		Value:    raw,
	}})
	if err != nil {
		return LeaderRecord{}, false, err
	}
	if res.Conflict {
		return LeaderRecord{}, false, nil
	}
	for _, upd := range res.Updated {
		if upd.Key == LeaderKey {
			rec.Revision = upd.Revision
			break
		}
	}
	return rec, true, nil
}

func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func isPermissionDenied(err error) bool {
	var p *problem.Problem
	return errors.As(err, &p) && p.Status == http.StatusForbidden
}
