package oprec

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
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

// RevertReason возвращает params.reason для 409 NOT_REVERTIBLE либо пустую строку.
func RevertReason(op Op, history History, now time.Time) string {
	switch {
	case op.RevertOf != nil:
		return "isRevert"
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
	case len(history.Top) == 0 || history.Top[len(history.Top)-1] != op.ID:
		return "notLast"
	default:
		return ""
	}
}

// RedoReason возвращает params.reason для 409 NOT_REVERTIBLE либо пустую строку.
func RedoReason(op Op, history History, now time.Time) string {
	if history.Running != "" {
		return "notLast"
	}
	if len(history.Redo) == 0 {
		return "stale"
	}
	if history.Redo[len(history.Redo)-1] != op.ID {
		return "notLast"
	}
	if op.State != "done" || op.FinishedAt == nil || now.After(op.FinishedAt.Add(historyLifetime)) || !history.Reverted[op.ID] {
		return "stale"
	}
	return ""
}

func hasSuccessfulItem(op Op) bool {
	return slices.ContainsFunc(op.Items, func(item Item) bool { return item.State == "ok" })
}

// StartRevert атомарно проверяет вершину стопки и отмечает идущий откат.
func (s *Store) StartRevert(ctx context.Context, kv KV, op Op, history History, newID string, now time.Time) (History, error) {
	for range 3 {
		if reason := RevertReason(op, history, now); reason != "" {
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
		history, err = s.ReadHistory(ctx, kv)
		if err != nil {
			return history, err
		}
	}
	return history, ErrConflict
}

// StartRedo атомарно проверяет стопку повтора и отмечает идущий повтор.
func (s *Store) StartRedo(ctx context.Context, kv KV, op Op, history History, newID string, now time.Time) (History, error) {
	for range 3 {
		if reason := RedoReason(op, history, now); reason != "" {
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
		history, err = s.ReadHistory(ctx, kv)
		if err != nil {
			return history, err
		}
	}
	return history, ErrConflict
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

// Finish завершает операцию и меняет историю тем же атомарным Commit.
func (s *Store) Finish(ctx context.Context, kv KV, op Op, rev string, history History, at time.Time) (Op, History, error) {
	for range 3 {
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
	for range 3 {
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
		delete(next.Reverted, id)
	default:
		next.Top = appendID(next.Top, op.ID)
		next.Redo = []string{}
	}
	return next, nil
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
