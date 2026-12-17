package oprec

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
)

const historyLifetime = 7 * 24 * time.Hour

// ReadHistory читает стопку; отсутствующая запись означает пустую историю.
func (s *Store) ReadHistory(ctx context.Context, kv KV) (History, error) {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: HistoryKey}}, false)
	if err != nil {
		return History{}, err
	}
	for _, record := range records {
		if record.Key == HistoryKey && record.Revision != "" {
			return decodeHistory(record.Value, record.Revision)
		}
	}
	return History{V: FormatV, Top: []string{}, Redo: []string{}}, nil
}

// RecentWrite — завершил ли какой-то экземпляр операцию за window до now (В-Г1). Время конца
// пишет экземпляр-писатель своими часами; экземпляры одного стенда живут на одном сервере.
func (s *Store) RecentWrite(ctx context.Context, kv KV, now time.Time, window time.Duration) (bool, error) {
	history, err := s.ReadHistory(ctx, kv)
	if err != nil {
		return false, err
	}
	return history.LastFinishedAt != nil && now.Sub(*history.LastFinishedAt) < window, nil
}

// RevertReason возвращает params.reason для 409 NOT_REVERTIBLE либо пустую строку. actor — логин
// того, кто откатывает: стопка у каждого пользователя своя, «последняя» — последняя своя (Т13).
func RevertReason(op Op, history History, now time.Time, actor string) string {
	switch {
	case op.RevertOf != nil:
		return "isRevert"
	case op.Actor != actor:
		return "notOwn"
	case op.State != "done":
		return "running"
	case op.FinishedAt == nil || now.After(op.FinishedAt.Add(historyLifetime)):
		return "expired"
	case history.Reverted[op.ID]:
		return "reverted"
	case op.NoUndo || !hasSuccessfulItem(op):
		return "empty"
	case history.Running != "":
		return "notLast"
	case lastOwn(history.Top, history, actor) != op.ID:
		return "notLast"
	default:
		return ""
	}
}

// RedoReason возвращает params.reason для 409 NOT_REVERTIBLE либо пустую строку; actor — как в RevertReason.
func RedoReason(op Op, history History, now time.Time, actor string) string {
	if op.Actor != actor {
		return "notOwn"
	}
	if history.Running != "" {
		return "notLast"
	}
	last := lastOwn(history.Redo, history, actor)
	if last == "" {
		return "stale"
	}
	if last != op.ID {
		return "notLast"
	}
	if op.State != "done" || op.FinishedAt == nil || now.After(op.FinishedAt.Add(historyLifetime)) || !history.Reverted[op.ID] {
		return "stale"
	}
	return ""
}

// lastOwn — самая свежая операция actor в стопке ids; пусто — своих нет.
func lastOwn(ids []string, history History, actor string) string {
	for i := len(ids) - 1; i >= 0; i-- {
		if history.Actors[ids[i]] == actor {
			return ids[i]
		}
	}
	return ""
}

func hasSuccessfulItem(op Op) bool {
	return slices.ContainsFunc(op.Items, func(item Item) bool { return item.State == "ok" })
}

// StartRevert атомарно проверяет вершину стопки и отмечает идущий откат.
func (s *Store) StartRevert(ctx context.Context, kv KV, op Op, history History, newID string, now time.Time, actor string) (History, error) {
	for range 3 {
		if reason := RevertReason(op, history, now, actor); reason != "" {
			return history, notRevertible(reason)
		}
		next := history
		next.Running = newID
		updated, err := s.writeHistory(ctx, kv, next)
		if err == nil {
			return updated, nil
		}
		if !errors.Is(err, ErrConflict) {
			return history, err
		}
		history, err = s.rereadHistory(ctx, kv, history.Revision)
		if err != nil {
			return history, err
		}
	}
	return history, ErrConflict
}

// StartRedo атомарно проверяет стопку повтора и отмечает идущий повтор.
func (s *Store) StartRedo(ctx context.Context, kv KV, op Op, history History, newID string, now time.Time, actor string) (History, error) {
	for range 3 {
		if reason := RedoReason(op, history, now, actor); reason != "" {
			return history, notRevertible(reason)
		}
		next := history
		next.Running = newID
		updated, err := s.writeHistory(ctx, kv, next)
		if err == nil {
			return updated, nil
		}
		if !errors.Is(err, ErrConflict) {
			return history, err
		}
		history, err = s.rereadHistory(ctx, kv, history.Revision)
		if err != nil {
			return history, err
		}
	}
	return history, ErrConflict
}

// historyRereadPauses — паузы перед чтениями history после EConflict, пока ревизия не сменится.
// На Consul снимок NGP держит эхо ревизии из запроса чужого Commit, обычно до 150 мс, а иногда
// до следующего изменения Consul (docs/dev-notes/С-ЧТЕН-находки.md, Г-6). Commit с этой ревизией
// конфликтует, и перечитывание без паузы отдаёт её же: три попытки уходили за миллисекунды, откат
// получал 502 (Р-К1-1). Схема — как у адаптера ngp.settleRevisions: после ~0,4 с толчок watch.
var historyRereadPauses = []time.Duration{0, 10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond,
	100 * time.Millisecond, 200 * time.Millisecond,
	10 * time.Millisecond, 20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond,
	200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond}

// historyPokeAfter — после стольких чтений с прежней ревизией толкаем watch NGP.
const historyPokeAfter = 6

// watchPoker — KV, который умеет сдвинуть индекс Consul и разбудить watch NGP (ngp.Conn).
type watchPoker interface {
	KVPokeWatch(ctx context.Context)
}

// rereadHistory перечитывает history после EConflict записи с ревизией conflicted. Если чтение
// отдаёт ту же ревизию, снимок NGP отстал: ждём с паузами, пока она не сменится. Единственный
// ключ записи — history, поэтому прежняя ревизия после конфликта означает именно отставание.
func (s *Store) rereadHistory(ctx context.Context, kv KV, conflicted string) (History, error) {
	var history History
	err := rereadUntilChanged(ctx, kv, conflicted, func() (string, error) {
		var err error
		history, err = s.ReadHistory(ctx, kv)
		return history.Revision, err
	}, "oprec: history после конфликта CAS держит прежнюю ревизию")
	return history, err
}

// ReadAfterConflict перечитывает операцию после EConflict записи с её ревизией conflicted. Чужой
// Commit (отмена, перехват аренды) оставляет в снимке NGP эхо: новое значение с ревизией его
// запроса, то есть с той же conflicted. Перечитывание без паузы отдаёт её же, и три попытки CAS
// уходили за миллисекунды: исполнитель бросал отменённую операцию «running» (ПЗ-1 приёмки ФВ-1,
// docs/dev-notes/приёмка-ФВ-1-находки.md, раздел 3д). Ждём, как rereadHistory. Если конфликт дал
// другой ключ записи, ревизия операции не сменится, и чтение вернёт её после всех пауз.
func (s *Store) ReadAfterConflict(ctx context.Context, kv KV, id, conflicted string) (Op, error) {
	var op Op
	err := rereadUntilChanged(ctx, kv, conflicted, func() (string, error) {
		var err error
		op, err = s.Read(ctx, kv, id)
		return op.Revision, err
	}, "oprec: операция после конфликта CAS держит прежнюю ревизию")
	return op, err
}

// rereadUntilChanged вызывает read с паузами historyRereadPauses, пока ревизия не отличится от
// conflicted, ошибки или конца пауз; после historyPokeAfter чтений толкает watch NGP.
func rereadUntilChanged(ctx context.Context, kv KV, conflicted string, read func() (string, error), stale string) error {
	start := time.Now()
	for i, pause := range historyRereadPauses {
		if i == historyPokeAfter {
			if poker, ok := kv.(watchPoker); ok {
				poker.KVPokeWatch(ctx)
			}
		}
		if pause > 0 {
			timer := time.NewTimer(pause)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
		revision, err := read()
		if err != nil || revision != conflicted {
			return err
		}
	}
	slog.Warn(stale, "revision", conflicted, "wait_ms", time.Since(start).Milliseconds())
	return nil
}

func (s *Store) writeHistory(ctx context.Context, kv KV, history History) (History, error) {
	history.V = FormatV
	value, err := json.Marshal(history)
	if err != nil {
		return history, err
	}
	result, err := kv.KVCommit(ctx, []ngp.KVRecord{{Key: HistoryKey, Revision: history.Revision, Value: value}})
	if err != nil {
		return history, err
	}
	if result.Conflict {
		return history, ErrConflict
	}
	history.Revision = revision(result, HistoryKey, history.Revision)
	return history, nil
}

// finishRetryPauses — паузы перед попытками итога (Finish, FinishSingle) после EConflict.
// Конфликт итога — обычно настоящая запись history другим экземпляром, который правит другую
// камеру: на стенде 12–20 % попыток при двух экземплярах, и три попытки подряд без паузы
// проигрывали все (К1-3, docs/dev-notes/стенд-проверки-находки.md). 8 попыток за ~1–1,5 с;
// разброс паузы ±50 % разводит два экземпляра, которые конфликтуют в такт.
var finishRetryPauses = []time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond,
	120 * time.Millisecond, 160 * time.Millisecond, 240 * time.Millisecond, 320 * time.Millisecond}

// finishPause ждёт паузу перед перечитыванием для попытки attempt итога; ctx отменён — его ошибка.
// Пауза стоит до чтения, а не между чтением и Commit: иначе она расширяет окно гонки
// (первый прогон К1-3 на стенде: доля конфликтов выросла с 12–20 % до 37–47 %).
func finishPause(ctx context.Context, attempt int) error {
	pause := finishRetryPauses[attempt]
	if pause <= 0 {
		return nil
	}
	pause = pause/2 + rand.N(pause)
	timer := time.NewTimer(pause)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		if pauseObserver != nil {
			pauseObserver()
		}
		return nil
	}
}

// pauseObserver — только для тестов (export_test.go): отмечает конец паузы итога, чтобы тест
// проверял порядок «пауза → чтение history → Commit» без замера времени.
var pauseObserver func()

// Finish завершает операцию и меняет историю тем же атомарным Commit.
func (s *Store) Finish(ctx context.Context, kv KV, op Op, rev string, history History, at time.Time) (Op, History, error) {
	for attempt := range finishRetryPauses {
		nextOp := op
		nextOp.State = "done"
		nextOp.FinishedAt = &at
		nextOp.Lease = nil
		nextOp.Intent = nil
		nextHistory, err := finishHistory(history, nextOp)
		if err != nil {
			return op, history, err
		}
		opValue, err := json.Marshal(nextOp)
		if err != nil {
			return op, history, err
		}
		historyValue, err := json.Marshal(nextHistory)
		if err != nil {
			return op, history, err
		}
		result, err := kv.KVCommit(ctx, []ngp.KVRecord{
			{Key: OpKey(op.ID), Revision: rev, Value: opValue},
			{Key: HistoryKey, Revision: history.Revision, Value: historyValue},
		})
		if err != nil {
			return op, history, err
		}
		if !result.Conflict {
			nextOp.Revision = revision(result, OpKey(op.ID), rev)
			nextHistory.Revision = revision(result, HistoryKey, history.Revision)
			return nextOp, nextHistory, nil
		}
		if attempt == len(finishRetryPauses)-1 {
			break
		}
		// Пауза — до перечитывания: между чтением history и Commit окно гонки должно быть коротким.
		if err := finishPause(ctx, attempt+1); err != nil {
			return op, history, err
		}
		fresh, found, err := readOp(ctx, kv, op.ID)
		if err != nil {
			return op, history, err
		}
		if !found || !sameLease(op.Lease, fresh.Lease) {
			return op, history, ErrLostLease
		}
		history, err = s.ReadHistory(ctx, kv)
		if err != nil {
			return op, history, err
		}
		op, rev = fresh, fresh.Revision
	}
	return op, history, ErrConflict
}

// FinishSingle записывает итог одиночного PATCH, его операцию и историю одним Commit (ADR-009).
func (s *Store) FinishSingle(ctx context.Context, kv KV, op Op, history History, at time.Time,
	unitRecs map[string]unitver.Record, owner string, updates map[string]unitver.Update) (map[string]unitver.Record, error) {
	if !op.Single || len(op.Items) != 1 {
		return nil, errors.New("oprec: одиночная операция должна содержать один шаг")
	}
	for attempt := range finishRetryPauses {
		nextOp := op
		nextOp.State = "done"
		nextOp.FinishedAt = &at
		nextOp.Lease = nil
		nextOp.Intent = nil
		nextOp.V = FormatV
		nextHistory, err := finishHistory(history, nextOp)
		if err != nil {
			return nil, err
		}
		versions := unitver.New(unitver.Options{})
		nextRecords, unitSet, err := versions.PrepareFinish(unitRecs, owner, updates, true)
		if err != nil {
			return nil, err
		}
		nextOp.Items[0].State = "ok"
		nextOp.Items[0].Code = nil
		nextOp.Items[0].Version = unitver.Version(nextRecords[nextOp.Items[0].TargetID])
		opValue, err := json.Marshal(nextOp)
		if err != nil {
			return nil, err
		}
		historyValue, err := json.Marshal(nextHistory)
		if err != nil {
			return nil, err
		}
		set := []ngp.KVRecord{
			{Key: OpKey(op.ID), Value: opValue},
			{Key: HistoryKey, Revision: history.Revision, Value: historyValue},
		}
		set = append(set, unitSet...)
		result, err := kv.KVCommit(ctx, set)
		if err != nil {
			return nil, err
		}
		if !result.Conflict {
			for uid, record := range nextRecords {
				record.Revision = revision(result, unitver.Key(uid), record.Revision)
				nextRecords[uid] = record
			}
			return nextRecords, nil
		}
		if attempt == len(finishRetryPauses)-1 {
			break
		}
		if err := finishPause(ctx, attempt+1); err != nil {
			return nil, err
		}
		history, err = s.ReadHistory(ctx, kv)
		if err != nil {
			return nil, err
		}
		uids := slices.Sorted(maps.Keys(unitRecs))
		unitRecs, err = versions.ReadKeys(ctx, kv, uids)
		if err != nil {
			return nil, err
		}
	}
	return nil, ErrConflict
}

func finishHistory(history History, op Op) (History, error) {
	next := history
	next.V = FormatV
	next.Top = slices.Clone(history.Top)
	next.Redo = slices.Clone(history.Redo)
	next.Reverted = maps.Clone(history.Reverted)
	next.Actors = maps.Clone(history.Actors)
	if next.Actors == nil {
		next.Actors = map[string]string{}
	}
	next.LastFinishedAt = op.FinishedAt
	switch {
	case op.RevertOf != nil:
		if history.Running != op.ID {
			return history, ErrConflict
		}
		id := *op.RevertOf
		next.Running = ""
		next.Top = removeID(next.Top, id)
		next.Redo = appendID(next.Redo, id)
		if next.Reverted == nil {
			next.Reverted = map[string]bool{}
		}
		next.Reverted[id] = true
	case op.RedoOf != nil:
		if history.Running != op.ID {
			return history, ErrConflict
		}
		id := *op.RedoOf
		next.Running = ""
		next.Redo = removeID(next.Redo, id)
		next.Top = appendID(next.Top, op.ID)
		next.Actors[op.ID] = op.Actor
		delete(next.Reverted, id)
	default:
		next.Top = appendID(next.Top, op.ID)
		next.Actors[op.ID] = op.Actor
		// Новая правка очищает повтор только своего автора (Т13).
		next.Redo = slices.DeleteFunc(next.Redo, func(id string) bool { return next.Actors[id] == op.Actor })
	}
	pruneActors(&next)
	return next, nil
}

// pruneActors оставляет в Actors только операции стопок Top и Redo.
func pruneActors(history *History) {
	keep := map[string]bool{}
	for _, id := range history.Top {
		keep[id] = true
	}
	for _, id := range history.Redo {
		keep[id] = true
	}
	maps.DeleteFunc(history.Actors, func(id, _ string) bool { return !keep[id] })
}

func appendID(ids []string, id string) []string {
	ids = removeID(ids, id)
	return append(ids, id)
}

func removeID(ids []string, id string) []string {
	return slices.DeleteFunc(slices.Clone(ids), func(current string) bool { return current == id })
}

// Cleanup удаляет завершённые операции старше семи суток и выпавшие из последних 50 вместе с idem.
// Действующий holds сохраняет запись независимо от возраста и места в истории.
func (s *Store) Cleanup(ctx context.Context, kv KV, now time.Time) error {
	records, err := kv.KVGet(ctx, nil, false)
	if err != nil {
		return err
	}
	var ops []Op
	var idems []Idem
	for _, record := range records {
		switch {
		case strings.HasPrefix(record.Key, OpPrefix):
			op, err := decodeOp(record.Value, record.Revision)
			if err != nil {
				return err
			}
			ops = append(ops, op)
		case strings.HasPrefix(record.Key, IdemPrefix):
			var idem Idem
			if err := json.Unmarshal(record.Value, &idem); err != nil {
				return err
			}
			idem.Key = strings.TrimPrefix(record.Key, IdemPrefix)
			idems = append(idems, idem)
		}
	}
	slices.SortFunc(ops, func(a, b Op) int {
		if a.FinishedAt == nil || b.FinishedAt == nil {
			if a.FinishedAt == nil && b.FinishedAt != nil {
				return 1
			}
			if a.FinishedAt != nil && b.FinishedAt == nil {
				return -1
			}
			return strings.Compare(a.ID, b.ID)
		}
		if a.FinishedAt.Equal(*b.FinishedAt) {
			return strings.Compare(a.ID, b.ID)
		}
		if a.FinishedAt.After(*b.FinishedAt) {
			return -1
		}
		return 1
	})
	remove := map[string]bool{}
	finished := 0
	for _, op := range ops {
		if op.State != "done" || op.FinishedAt == nil {
			continue
		}
		finished++
		if (finished > 50 || now.After(op.FinishedAt.Add(historyLifetime))) && !activeHolds(op, now) {
			remove[op.ID] = true
		}
	}
	if len(remove) == 0 {
		return nil
	}
	keys := make([]string, 0, len(remove)+len(idems))
	for id := range remove {
		keys = append(keys, OpKey(id))
	}
	for _, idem := range idems {
		if remove[idem.OpID] {
			keys = append(keys, IdemPrefix+idem.Key)
		}
	}
	slices.Sort(keys)
	result, err := kv.KVRemove(ctx, keys)
	if err != nil {
		return err
	}
	if result.Conflict {
		return ErrConflict
	}
	return nil
}

func activeHolds(op Op, now time.Time) bool {
	for _, until := range op.Holds {
		if now.Before(until) {
			return true
		}
	}
	return false
}
