package oprec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
)

var (
	ErrConflict  = errors.New("oprec: конфликт CAS")
	ErrLostLease = errors.New("oprec: аренда перехвачена")
)

// KV — вызовы SharedKV с токеном пользователя в контексте.
type KV interface {
	unitver.KV
	KVRemove(ctx context.Context, keys []string) (ngp.KVCommitResult, error)
}

// Store — функции записей операций. Состояния в памяти нет.
type Store struct{}

// New возвращает Store без состояния.
func New() *Store { return &Store{} }

// Read читает операцию по id.
func (s *Store) Read(ctx context.Context, kv KV, id string) (Op, error) {
	op, found, err := readOp(ctx, kv, id)
	if err != nil {
		return Op{}, err
	}
	if !found {
		return Op{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "Операция не найдена")
	}
	return op, nil
}

func readOp(ctx context.Context, kv KV, id string) (Op, bool, error) {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: OpKey(id)}}, false)
	if err != nil {
		return Op{}, false, err
	}
	for _, record := range records {
		if record.Key == OpKey(id) && record.Revision != "" {
			op, err := decodeOp(record.Value, record.Revision)
			return op, true, err
		}
	}
	return Op{}, false, nil
}

// LookupOp реализует unitver.OpLookup. Отсутствующая операция не держит объект.
func (s *Store) LookupOp(ctx context.Context, kv unitver.KV, id string) (unitver.OpInfo, error) {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: OpKey(id)}}, false)
	if err != nil {
		return unitver.OpInfo{}, err
	}
	for _, record := range records {
		if record.Key != OpKey(id) || record.Revision == "" {
			continue
		}
		op, err := decodeOp(record.Value, record.Revision)
		if err != nil {
			return unitver.OpInfo{}, err
		}
		return unitver.OpInfo{Running: op.State == "running", Holds: maps.Clone(op.Holds)}, nil
	}
	return unitver.OpInfo{}, nil
}

type idemRecord struct {
	Idem
	Revision string
}

func readIdem(ctx context.Context, kv KV, key string) (idemRecord, bool, error) {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: IdemPrefix + key}}, false)
	if err != nil {
		return idemRecord{}, false, err
	}
	for _, record := range records {
		if record.Key != IdemPrefix+key || record.Revision == "" {
			continue
		}
		var idem Idem
		if err := json.Unmarshal(record.Value, &idem); err != nil {
			return idemRecord{}, false, fmt.Errorf("oprec: ключ идемпотентности: %w", err)
		}
		if idem.V != FormatV {
			return idemRecord{}, false, fmt.Errorf("oprec: ключ идемпотентности незнакомого формата")
		}
		idem.Key = key
		return idemRecord{Idem: idem, Revision: record.Revision}, true, nil
	}
	return idemRecord{}, false, nil
}

// LookupIdem возвращает существующую операцию повтора до проверки нового плана (ADR-011, правило 3).
// wait повторяет исходный флаг запроса; nil означает, что ключ свободен или уже истёк.
func (s *Store) LookupIdem(ctx context.Context, kv KV, key, bodyHash string, now time.Time) (*Op, bool, error) {
	previous, found, err := readIdem(ctx, kv, key)
	if err != nil {
		return nil, false, err
	}
	if !found || !now.Before(previous.At.Add(10*time.Minute)) {
		return nil, false, nil
	}
	if previous.BodyHash != bodyHash {
		return nil, false, problem.IdempotencyKeyReused()
	}
	op, err := s.Read(ctx, kv, previous.OpID)
	if err != nil {
		return nil, false, err
	}
	return &op, previous.Wait, nil
}

// Create атомарно создаёт операцию, ключ идемпотентности и захваты целей одним Commit.
// Возвращает записанную или уже существующую операцию; ревизия новой — из Updated ответа Commit.
// op.CreatedAt — время запроса; оно же проверяет десятиминутный срок idem.At.
func (s *Store) Create(ctx context.Context, kv KV, op Op, idem Idem, unitRecs map[string]unitver.Record, owner string) (bool, *Op, error) {
	if op.ID == "" || op.Actor == "" || idem.Key != "" && idem.BodyHash == "" {
		return false, nil, errors.New("oprec: Create без id, actor или хэша тела с ключом")
	}
	for range 3 {
		var previous idemRecord
		found := false
		if idem.Key != "" {
			var err error
			previous, found, err = readIdem(ctx, kv, idem.Key)
			if err != nil {
				return false, nil, err
			}
		}
		if found && op.CreatedAt.Before(previous.At.Add(10*time.Minute)) {
			if previous.BodyHash != idem.BodyHash {
				return false, nil, problem.IdempotencyKeyReused()
			}
			existing, err := s.Read(ctx, kv, previous.OpID)
			if err != nil {
				return false, nil, err
			}
			return false, &existing, nil
		}

		op.V = FormatV
		op.State = "running"
		op.FinishedAt = nil
		if op.Origin == "" {
			op.Origin = ngp.Origin(ctx)
		}
		if op.Lease == nil {
			op.Lease = &Lease{Gen: 1, Deadline: op.CreatedAt.Add(15 * time.Second)}
		}
		lease := *op.Lease
		lease.Owner = owner
		if lease.Gen == 0 {
			lease.Gen = 1
		}
		if lease.Deadline.IsZero() {
			lease.Deadline = op.CreatedAt.Add(15 * time.Second)
		}
		op.Lease = &lease
		opValue, err := json.Marshal(op)
		if err != nil {
			return false, nil, err
		}
		set := []ngp.KVRecord{{Key: OpKey(op.ID), Value: opValue}}
		if idem.Key != "" {
			idem.V = FormatV
			idem.OpID = op.ID
			idem.Actor = op.Actor
			idemValue, err := json.Marshal(idem)
			if err != nil {
				return false, nil, err
			}
			idemRevision := ""
			if found {
				idemRevision = previous.Revision
			}
			set = append(set, ngp.KVRecord{Key: IdemPrefix + idem.Key, Revision: idemRevision, Value: idemValue})
		}
		if len(unitRecs) > 0 {
			versions := unitver.New(unitver.Options{OpLookup: s, Now: func() time.Time { return op.CreatedAt }})
			uids := slices.Sorted(maps.Keys(unitRecs))
			_, unitSet, conflictUID, err := versions.PrepareAcquire(ctx, kv, unitRecs, uids, "op/"+op.ID)
			if err != nil {
				return false, nil, err
			}
			if conflictUID != "" {
				return false, nil, busy(conflictUID)
			}
			set = append(set, unitSet...)
		}
		result, err := kv.KVCommit(ctx, set)
		if err != nil {
			return false, nil, err
		}
		if !result.Conflict {
			op.Revision = revision(result, OpKey(op.ID), "")
			return true, &op, nil
		}
		if landed, found, readErr := readOp(ctx, kv, op.ID); readErr == nil && found && landed.State == op.State {
			return true, &landed, nil
		}
		if len(unitRecs) > 0 {
			versions := unitver.New(unitver.Options{OpLookup: s, Now: func() time.Time { return op.CreatedAt }})
			uids := slices.Sorted(maps.Keys(unitRecs))
			fresh, err := versions.ReadKeys(ctx, kv, uids)
			if err != nil {
				return false, nil, err
			}
			for _, uid := range uids {
				before := unitRecs[uid]
				after, exists := fresh[uid]
				if before.Revision == "" && !exists {
					continue // новая запись цели без записи в SharedKV (unitver.NewRecord): ключа всё ещё нет
				}
				if before.Revision != "" && before.Epoch != "" && before.N > 0 && unitver.Version(before) != unitver.Version(after) {
					p := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился перед захватом операции")
					p.Params = map[string]any{"targetId": uid}
					return false, nil, p
				}
				unitRecs[uid] = after
			}
		}
	}
	// ADR-009, жизненный цикл, п. 2: после трёх EConflict — 409 BUSY; чужой pending выше возвращает targetId.
	return false, nil, busy("")
}

func busy(uid string) *problem.Problem {
	p := problem.New(http.StatusConflict, problem.CodeBusy, "Объект правит другая операция")
	if uid != "" {
		p.Params = map[string]any{"targetId": uid}
	}
	return p
}

// Step записывает итог шага и объекта одним Commit. При конфликте перечитывает аренду, но не повторяет запись вслепую.
// ErrConflict с сохранённой арендой (например, после Cancel) требует от вызывающего перечитать операцию
// и повторить Step с новой ревизией, чтобы сохранить чужие изменения записи.
func (s *Store) Step(ctx context.Context, kv KV, op Op, rev string, item Item, unitUpd map[string]UnitUpdate) (string, bool, error) {
	return s.StepWithCleanup(ctx, kv, op, rev, item, unitUpd, nil, nil)
}

// StepWithCleanup дополнительно пишет Set и удаляет Remove тем же Commit, что итог шага.
func (s *Store) StepWithCleanup(ctx context.Context, kv KV, op Op, rev string, item Item, unitUpd map[string]UnitUpdate, extraSet []ngp.KVRecord, remove []string) (string, bool, error) {
	found := false
	for i := range op.Items {
		if op.Items[i].Index == item.Index {
			op.Items[i] = item
			found = true
			break
		}
	}
	if !found {
		return rev, false, fmt.Errorf("oprec: шаг %d вне операции", item.Index)
	}
	if item.Index >= op.Next {
		op.Next = item.Index + 1
	}
	op.Intent = nil
	opValue, err := json.Marshal(op)
	if err != nil {
		return rev, false, err
	}
	set := []ngp.KVRecord{{Key: OpKey(op.ID), Revision: rev, Value: opValue}}
	if len(unitUpd) > 1 {
		return rev, false, errors.New("oprec: шаг изменяет больше одного объекта")
	}
	for uid, update := range unitUpd {
		versions := unitver.New(unitver.Options{})
		_, unitSet, err := versions.PrepareFinish(
			map[string]unitver.Record{uid: update.Record}, "op/"+op.ID,
			map[string]unitver.Update{uid: update.Update}, update.Release,
		)
		if err != nil {
			return rev, false, err
		}
		set = append(set, unitSet...)
	}
	set = append(set, extraSet...)
	var result ngp.KVCommitResult
	if len(remove) > 0 {
		batch, ok := kv.(interface {
			KVCommitBatch(context.Context, []ngp.KVRecord, []string) (ngp.KVCommitResult, error)
		})
		if !ok {
			return rev, false, errors.New("oprec: SharedKV не поддерживает Commit с Set и Removed")
		}
		result, err = batch.KVCommitBatch(ctx, set, remove)
	} else {
		result, err = kv.KVCommit(ctx, set)
	}
	if err != nil {
		return rev, false, err
	}
	if !result.Conflict {
		return revision(result, OpKey(op.ID), rev), false, nil
	}
	fresh, found, err := readOp(ctx, kv, op.ID)
	if err != nil {
		return rev, false, err
	}
	if found && !sameLease(op.Lease, fresh.Lease) {
		return fresh.Revision, true, nil
	}
	return rev, false, ErrConflict
}

func sameLease(a, b *Lease) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Owner == b.Owner && a.Gen == b.Gen
}

// Renew продлевает аренду с теми же owner и gen одним CAS.
func (s *Store) Renew(ctx context.Context, kv KV, op Op, rev string, lease Lease) (string, bool, error) {
	if op.Lease == nil || op.Lease.Owner != lease.Owner || op.Lease.Gen != lease.Gen {
		return rev, true, nil
	}
	op.Lease = &lease
	return s.writeLease(ctx, kv, op, rev)
}

// TakeOver перехватывает аренду после deadline+skew и увеличивает gen.
func (s *Store) TakeOver(ctx context.Context, kv KV, op Op, rev string, lease Lease, now time.Time, skew time.Duration) (string, bool, error) {
	if op.State != "running" {
		return rev, false, nil
	}
	if op.Lease != nil && !now.After(op.Lease.Deadline.Add(skew)) {
		return rev, false, nil
	}
	gen := int64(1)
	if op.Lease != nil {
		gen = op.Lease.Gen + 1
	}
	lease.Gen = gen
	op.Lease = &lease
	newRev, lost, err := s.writeLease(ctx, kv, op, rev)
	return newRev, !lost && err == nil, err
}

func (s *Store) writeLease(ctx context.Context, kv KV, op Op, rev string) (string, bool, error) {
	value, err := json.Marshal(op)
	if err != nil {
		return rev, false, err
	}
	result, err := kv.KVCommit(ctx, []ngp.KVRecord{{Key: OpKey(op.ID), Revision: rev, Value: value}})
	if err != nil {
		return rev, false, err
	}
	if !result.Conflict {
		return revision(result, OpKey(op.ID), rev), false, nil
	}
	fresh, found, readErr := readOp(ctx, kv, op.ID)
	if readErr == nil && found {
		if !sameLease(op.Lease, fresh.Lease) {
			return fresh.Revision, true, nil
		}
		return fresh.Revision, false, ErrConflict
	}
	return rev, true, readErr
}

// Cancel ставит cancelRequested без проверки владельца аренды: отменять может любой экземпляр.
func (s *Store) Cancel(ctx context.Context, kv KV, op Op, rev string) (string, error) {
	for range 3 {
		op.CancelRequested = true
		value, err := json.Marshal(op)
		if err != nil {
			return rev, err
		}
		result, err := kv.KVCommit(ctx, []ngp.KVRecord{{Key: OpKey(op.ID), Revision: rev, Value: value}})
		if err != nil {
			return rev, err
		}
		if !result.Conflict {
			return revision(result, OpKey(op.ID), rev), nil
		}
		// Исполнитель пишет операцию на каждом шаге: эхо его Commit отдаёт прежнюю ревизию (ПЗ-1 ФВ-1).
		var fresh Op
		found := false
		err = rereadUntilChanged(ctx, kv, rev, func() (string, error) {
			var readErr error
			fresh, found, readErr = readOp(ctx, kv, op.ID)
			if !found {
				return "", readErr
			}
			return fresh.Revision, readErr
		}, "oprec: операция после конфликта CAS отмены держит прежнюю ревизию")
		if err != nil {
			return rev, err
		}
		if !found {
			return rev, problem.New(http.StatusNotFound, problem.CodeNotFound, "Операция не найдена")
		}
		op, rev = fresh, fresh.Revision
	}
	return rev, ErrConflict
}

func revision(result ngp.KVCommitResult, key, fallback string) string {
	for _, record := range result.Updated {
		if record.Key == key {
			return record.Revision
		}
	}
	return fallback
}

// PendingFolderTarget возвращает первую из uids папку, в которую невыполненный шаг работающей
// операции кладёт объект (шаг folders или patch с полем folders), либо пустую строку. Такую папку
// нельзя удалить — 409 BUSY, а переименовать можно, поэтому захват — не запись версии папки, а
// поиск по операциям (К5, ../consolem/tests/api-hardware.js:375). Проверка не атомарна с удалением:
// операция, созданная между проверкой и удалением, получит отказ своего шага по ссылке на папку.
func (s *Store) PendingFolderTarget(ctx context.Context, kv KV, uids []string) (string, error) {
	if len(uids) == 0 {
		return "", nil
	}
	records, err := kv.KVGet(ctx, nil, false)
	if err != nil {
		return "", err
	}
	held := map[string]bool{}
	for _, record := range records {
		if !strings.HasPrefix(record.Key, OpPrefix) {
			continue
		}
		op, err := decodeOp(record.Value, record.Revision)
		if err != nil || op.State == "done" {
			continue
		}
		for _, item := range op.Items {
			if item.State != "wait" {
				continue
			}
			for _, uid := range stepFolders(item) {
				held[uid] = true
			}
		}
	}
	for _, uid := range uids {
		if held[uid] {
			return uid, nil
		}
	}
	return "", nil
}

func stepFolders(item Item) []string {
	var folders []string
	switch item.Action {
	case "folders":
		_ = json.Unmarshal(item.Req, &folders)
	case "patch":
		var patch struct {
			Folders []string `json:"folders"`
		}
		_ = json.Unmarshal(item.Req, &patch)
		folders = patch.Folders
	}
	return folders
}
