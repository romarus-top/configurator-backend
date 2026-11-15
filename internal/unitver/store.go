package unitver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// KV — часть ngp.Conn, которой пользуется unitver. Токен пользователя — в ctx (ngp.WithToken).
type KV interface {
	KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error)
	KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error)
}

var (
	// ErrUnknownFormat — запись с незнакомой v: захватывать и переписывать её нельзя (ADR-007).
	ErrUnknownFormat = errors.New("unitver: запись незнакомого формата")
	// ErrLost — свой захват снят или перехвачен до записи итога (ADR-008, шаг 8: 502).
	ErrLost = errors.New("unitver: захват перехвачен")
)

// Options — сроки ADR-008. Нулевые поля получают значения по умолчанию.
type Options struct {
	Poll     time.Duration // опрос записей живым индексом, 2 с
	BusyWait time.Duration // ожидание чужого захвата до 409, 3 с
	Lease    time.Duration // срок захвата, 30 с
	Skew     time.Duration // запас на расхождение часов узлов, 5 с
	Now      func() time.Time
}

// Store — операции с записями версий камер. Безопасен для одновременного использования.
type Store struct{ opts Options }

// New возвращает Store с заполненными сроками.
func New(opts Options) *Store {
	if opts.Poll <= 0 {
		opts.Poll = 2 * time.Second
	}
	if opts.BusyWait <= 0 {
		opts.BusyWait = 3 * time.Second
	}
	if opts.Lease <= 0 {
		opts.Lease = 30 * time.Second
	}
	if opts.Skew <= 0 {
		opts.Skew = 5 * time.Second
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Store{opts: opts}
}

// Options возвращает сроки после подстановки значений по умолчанию.
func (s *Store) Options() Options { return s.opts }

// PendingState — состояние захвата записи с точки зрения owner.
type PendingState int

const (
	PendingNone    PendingState = iota // захвата нет
	PendingOwn                         // захват этого owner
	PendingActive                      // чужой захват в сроке
	PendingExpired                     // чужой захват просрочен: now > deadline + Skew
)

// State сообщает, кто держит запись. Пустой owner — наблюдатель: любой захват чужой.
func (s *Store) State(r Record, owner string) PendingState {
	switch {
	case r.Pending == nil:
		return PendingNone
	case owner != "" && r.Pending.Owner == owner:
		return PendingOwn
	case s.opts.Now().After(r.Pending.Deadline.Add(s.opts.Skew)):
		return PendingExpired
	default:
		return PendingActive
	}
}

// CallBudget — срок вызова ChangeConfig под захватом: deadline − сейчас − Skew (ADR-008, шаг 7).
// Неположительное значение — срок истёк: снять захват и ответить 503.
func (s *Store) CallBudget(p *Pending) time.Duration {
	if p == nil {
		return 0
	}
	return p.Deadline.Sub(s.opts.Now()) - s.opts.Skew
}

// Read читает все записи камер по префиксу. Наблюдатель вызывает его до снимка NGP (ADR-008).
func (s *Store) Read(ctx context.Context, kv KV) (map[string]Record, error) {
	records, err := kv.KVGet(ctx, nil, false)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Record, len(records))
	for _, rec := range records {
		uid, ok := strings.CutPrefix(rec.Key, KeyPrefix)
		if !ok || uid == "" {
			continue
		}
		out[uid] = decode(rec.Value, rec.Revision)
	}
	return out, nil
}

// ReadKeys свежо читает записи указанных камер. Камеры без записи в ответ не попадают.
func (s *Store) ReadKeys(ctx context.Context, kv KV, uids []string) (map[string]Record, error) {
	items := make([]ngp.KVRecord, 0, len(uids))
	for _, uid := range uids {
		items = append(items, ngp.KVRecord{Key: Key(uid)})
	}
	records, err := kv.KVGet(ctx, items, false)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Record, len(records))
	for _, rec := range records {
		uid, ok := strings.CutPrefix(rec.Key, KeyPrefix)
		if !ok || rec.Revision == "" {
			continue // NGP возвращает отсутствующий ключ без ревизии
		}
		out[uid] = decode(rec.Value, rec.Revision)
	}
	return out, nil
}

// Observed — итог наблюдателя. Records — версия каждой камеры из seen, которую удалось определить.
// Stale — камеры, чья запись изменилась после чтения и не совпала со снимком: нужна пересборка.
type Observed struct {
	Records map[string]Record
	Stale   []string
}

// Observe сверяет хэши снимка seen с записями read, прочитанными до снимка (ADR-008, «Кто поднимает n», п. 2).
// CAS идёт только по ревизиям из read; при EConflict по этому снимку ничего не пишется.
func (s *Store) Observe(ctx context.Context, kv KV, read map[string]Record, seen map[string]Hashes) (Observed, error) {
	out := Observed{Records: make(map[string]Record, len(seen))}
	for _, uid := range slices.Sorted(maps.Keys(seen)) {
		r, have := read[uid]
		if have && r.Unknown {
			out.Records[uid] = r
			continue
		}
		next, write, err := s.observeNext(r, have, seen[uid])
		if err != nil {
			return out, err
		}
		if !write {
			out.Records[uid] = r
			continue
		}
		value, err := encode(next)
		if err != nil {
			return out, err
		}
		res, err := kv.KVCommit(ctx, []ngp.KVRecord{{Key: Key(uid), Revision: r.Revision, Value: value}})
		if err != nil {
			return out, err
		}
		if !res.Conflict {
			next.Revision = revisionOf(res, uid, r.Revision)
			out.Records[uid] = next
			continue
		}
		// На Hg EConflict после фиксации группы не доказывает, что записи нет (ADR-007, правило 2): перечитать.
		fresh, err := s.ReadKeys(ctx, kv, []string{uid})
		if err != nil {
			return out, err
		}
		if f, ok := fresh[uid]; ok {
			if _, changed, _ := compare(f.Hashes, seen[uid]); f.Unknown || !changed {
				out.Records[uid] = f
				continue
			}
		}
		out.Stale = append(out.Stale, uid)
		if have {
			out.Records[uid] = r
		}
	}
	return out, nil
}

// observeNext решает, что наблюдатель пишет в запись камеры по хэшам снимка.
func (s *Store) observeNext(r Record, have bool, seen Hashes) (Record, bool, error) {
	if !have {
		epoch, err := newEpoch()
		if err != nil {
			return Record{}, false, err
		}
		return Record{V: FormatV, Epoch: epoch, N: 1, Hashes: seen}, true, nil
	}
	merged, changed, filled := compare(r.Hashes, seen)
	next := r
	next.Hashes = merged
	switch s.State(r, "") {
	case PendingActive:
		// Писатель держит запись: любая запись наблюдателя сломала бы CAS писателя. Ждём опроса.
		return r, false, nil
	case PendingExpired:
		// Восстановление: исход чужой записи неизвестен, n растёт даже при равных хэшах.
		next.Pending = nil
		next.Writer = ""
		next.N++
		return next, true, nil
	}
	switch {
	case changed:
		next.N++
		return next, true, nil
	case filled:
		return next, true, nil
	default:
		return r, false, nil
	}
}

// Acquire берёт захват на записи всех uids одним Commit (ADR-008, шаг 5).
// recs — свежие записи шага 2; камера без записи получает новую запись с n=1.
// conflict=true — захват не взят, вернуться к шагу 2. Свой захват, записанный при EConflict, — успех.
func (s *Store) Acquire(ctx context.Context, kv KV, recs map[string]Record, uids []string, owner string) (map[string]Record, bool, error) {
	if owner == "" || len(uids) == 0 {
		return nil, false, errors.New("unitver: Acquire без owner или камер")
	}
	deadline := s.opts.Now().Add(s.opts.Lease).UTC()
	next := make(map[string]Record, len(uids))
	set := make([]ngp.KVRecord, 0, len(uids))
	for _, uid := range uids {
		r, have := recs[uid]
		if have && r.Unknown {
			return nil, false, fmt.Errorf("%w: %s", ErrUnknownFormat, uid)
		}
		if have && s.State(r, owner) == PendingActive {
			return nil, true, nil // чужой захват в сроке: ждать на шаге 2, а не перехватывать
		}
		if !have {
			epoch, err := newEpoch()
			if err != nil {
				return nil, false, err
			}
			r = Record{V: FormatV, Epoch: epoch, N: 1}
		}
		n := r
		n.Pending = &Pending{Owner: owner, Expected: r.N, Deadline: deadline}
		value, err := encode(n)
		if err != nil {
			return nil, false, err
		}
		next[uid] = n
		set = append(set, ngp.KVRecord{Key: Key(uid), Revision: r.Revision, Value: value})
	}
	res, err := kv.KVCommit(ctx, set)
	if err != nil {
		return nil, false, err
	}
	if !res.Conflict {
		for uid, n := range next {
			n.Revision = revisionOf(res, uid, n.Revision)
			next[uid] = n
		}
		return next, false, nil
	}
	fresh, err := s.ReadKeys(ctx, kv, uids)
	if err != nil {
		return nil, false, err
	}
	for _, uid := range uids {
		if f, ok := fresh[uid]; !ok || f.Pending == nil || f.Pending.Owner != owner {
			return nil, true, nil
		}
	}
	return fresh, false, nil
}

// Update — итог записи одной камеры (ADR-008, шаги 6 и 8).
type Update struct {
	Hashes   Hashes         // полные группы перечитанной камеры; пустые группы остаются прежними
	Props    map[string]any // новые props, если SetProps
	SetProps bool
	Bump     bool // n+1: запись изменила камеру или исход неизвестен
}

// Finish записывает итог и снимает свой захват со всех recs одним CAS.
// Камера без Update только освобождается. Захват снят или перехвачен — ErrLost.
func (s *Store) Finish(ctx context.Context, kv KV, recs map[string]Record, owner string, upd map[string]Update) (map[string]Record, error) {
	uids := slices.Sorted(maps.Keys(recs))
	current := recs
	for range 3 {
		next := make(map[string]Record, len(uids))
		want := make(map[string][]byte, len(uids))
		set := make([]ngp.KVRecord, 0, len(uids))
		for _, uid := range uids {
			r := current[uid]
			if r.Pending == nil || r.Pending.Owner != owner {
				return nil, fmt.Errorf("%w: %s", ErrLost, uid)
			}
			n := r
			n.Pending = nil
			n.Writer = owner
			if u, ok := upd[uid]; ok {
				n.Hashes, _, _ = compare(r.Hashes, u.Hashes)
				if u.SetProps {
					n.Props = maps.Clone(u.Props)
				}
				if u.Bump {
					n.N = r.Pending.Expected + 1
				}
			}
			value, err := encode(n)
			if err != nil {
				return nil, err
			}
			next[uid] = n
			want[uid] = value
			set = append(set, ngp.KVRecord{Key: Key(uid), Revision: r.Revision, Value: value})
		}
		res, err := kv.KVCommit(ctx, set)
		if err != nil {
			return nil, err
		}
		if !res.Conflict {
			for uid, n := range next {
				n.Revision = revisionOf(res, uid, n.Revision)
				next[uid] = n
			}
			return next, nil
		}
		fresh, err := s.ReadKeys(ctx, kv, uids)
		if err != nil {
			return nil, err
		}
		if landed(fresh, want) {
			return fresh, nil
		}
		current = fresh
	}
	return nil, fmt.Errorf("%w: CAS итога не прошёл за три попытки", ErrLost)
}

// landed — итог уже лёг (Hg вернул EConflict после фиксации группы).
func landed(fresh map[string]Record, want map[string][]byte) bool {
	for uid, value := range want {
		f, ok := fresh[uid]
		if !ok || f.Unknown {
			return false
		}
		got, err := encode(f)
		if err != nil || string(got) != string(value) {
			return false
		}
	}
	return true
}

func revisionOf(res ngp.KVCommitResult, uid, fallback string) string {
	for _, rec := range res.Updated {
		if rec.Key == Key(uid) {
			return rec.Revision
		}
	}
	return fallback
}
