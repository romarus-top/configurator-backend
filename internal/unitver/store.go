package unitver

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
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

// OpInfo — часть записи операции, которая держит захват объекта (ADR-009, ADR-010).
type OpInfo struct {
	Running bool
	Holds   map[string]time.Time
}

// OpLookup читает запись операции для проверки захвата op/<id>. Отсутствующая операция — пустой OpInfo.
type OpLookup interface {
	LookupOp(ctx context.Context, kv KV, id string) (OpInfo, error)
}

// Options — сроки ADR-008. Нулевые поля получают значения по умолчанию.
type Options struct {
	Poll     time.Duration // опрос записей живым индексом, 2 с
	BusyWait time.Duration // ожидание чужого захвата до 409, 3 с
	Lease    time.Duration // срок захвата PATCH, 30 с
	Skew     time.Duration // запас на расхождение часов узлов, 5 с
	Now      func() time.Time
	OpLookup OpLookup
}

// Store — операции с записями версий объектов. Безопасен для одновременного использования.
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
	PendingActive                      // чужой захват PATCH в сроке
	PendingExpired                     // чужой захват PATCH просрочен: now > deadline + Skew
	PendingOp                          // захват операции: срок задают запись операции и holds
)

// State сообщает, кто держит запись. Пустой owner — наблюдатель: любой захват чужой.
func (s *Store) State(r Record, owner string) PendingState {
	switch {
	case r.Pending == nil:
		return PendingNone
	case owner != "" && r.Pending.Owner == owner:
		return PendingOwn
	case strings.HasPrefix(r.Pending.Owner, "op/"):
		return PendingOp
	case s.opts.Now().After(r.Pending.Deadline.Add(s.opts.Skew)):
		return PendingExpired
	default:
		return PendingActive
	}
}

// OpStatus сообщает, действует ли захват и был ли объект в holds операции, даже истёкшем.
// Без OpLookup оба признака выставляются консервативно: снимать такой захват небезопасно.
func (s *Store) OpStatus(ctx context.Context, kv KV, r Record, uid string) (busy, held bool, err error) {
	if s.State(r, "") != PendingOp {
		return false, false, nil
	}
	if s.opts.OpLookup == nil {
		return true, true, nil
	}
	id := strings.TrimPrefix(r.Pending.Owner, "op/")
	if id == "" {
		return true, true, nil
	}
	op, err := s.opts.OpLookup.LookupOp(ctx, kv, id)
	if err != nil {
		return false, false, err
	}
	until, held := op.Holds[uid]
	if op.Running {
		return true, held, nil
	}
	return held && s.opts.Now().Before(until), held, nil
}

// OpBusy проверяет, держит ли op/<id> объект: операция работает или holds[uid] ещё не истёк.
func (s *Store) OpBusy(ctx context.Context, kv KV, r Record, uid string) (bool, error) {
	busy, _, err := s.OpStatus(ctx, kv, r, uid)
	return busy, err
}

// CallBudget — срок вызова ChangeConfig под захватом: deadline − сейчас − Skew (ADR-008, шаг 7).
// Неположительное значение — срок истёк: снять захват и ответить 503.
func (s *Store) CallBudget(p *Pending) time.Duration {
	if p == nil {
		return 0
	}
	return p.Deadline.Sub(s.opts.Now()) - s.opts.Skew
}

// Read читает все записи объектов по префиксу. Наблюдатель вызывает его до снимка NGP (ADR-008).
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

// ReadKeys свежо читает записи указанных объектов. Объекты без записи в ответ не попадают.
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

// Observed — итог наблюдателя. Records — версия каждого объекта из seen, которую удалось определить.
// Stale — объекты, чья запись изменилась после чтения и не совпала со снимком: нужна пересборка.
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
		next, write, err := s.observeNext(ctx, kv, uid, r, have, seen[uid])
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

// observeNext решает, что наблюдатель пишет в запись объекта по хэшам снимка.
func (s *Store) observeNext(ctx context.Context, kv KV, uid string, r Record, have bool, seen Hashes) (Record, bool, error) {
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
	case PendingOp:
		busy, held, err := s.OpStatus(ctx, kv, r, uid)
		if err != nil {
			return Record{}, false, err
		}
		if busy {
			return r, false, nil
		}
		next.Pending = nil
		next.Writer = ""
		if held {
			// Объект был в holds: вызов с неизвестным исходом мог лечь поздно (ADR-010).
			next.N++
			return next, true, nil
		}
		// Шаг не выполнялся или завершился известным исходом: рост только по хэшам.
		if changed {
			next.N++
		}
		return next, true, nil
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

// PrepareAcquire готовит записи захвата, не отправляя Commit: вызывающий может дополнить их другими ключами.
// При чужом захвате возвращает его uid в conflictUID; пустая строка означает отсутствие конфликта.
func (s *Store) PrepareAcquire(ctx context.Context, kv KV, recs map[string]Record, uids []string, owner string) (map[string]Record, []ngp.KVRecord, string, error) {
	if owner == "" || len(uids) == 0 {
		return nil, nil, "", errors.New("unitver: Acquire без owner или объектов")
	}
	deadline := time.Time{}
	if !strings.HasPrefix(owner, "op/") {
		deadline = s.opts.Now().Add(s.opts.Lease).UTC()
	}
	next := make(map[string]Record, len(uids))
	set := make([]ngp.KVRecord, 0, len(uids))
	for _, uid := range uids {
		r, have := recs[uid]
		if have && r.Unknown {
			return nil, nil, "", fmt.Errorf("%w: %s", ErrUnknownFormat, uid)
		}
		if have {
			switch s.State(r, owner) {
			case PendingActive:
				return nil, nil, uid, nil // чужой захват в сроке: ждать на шаге 2, а не перехватывать
			case PendingOp:
				busy, err := s.OpBusy(ctx, kv, r, uid)
				if err != nil {
					return nil, nil, "", err
				}
				if busy {
					return nil, nil, uid, nil
				}
			}
		}
		if !have {
			epoch, err := newEpoch()
			if err != nil {
				return nil, nil, "", err
			}
			r = Record{V: FormatV, Epoch: epoch, N: 1}
		}
		n := r
		n.Pending = &Pending{Owner: owner, Expected: r.N, Deadline: deadline}
		value, err := encode(n)
		if err != nil {
			return nil, nil, "", err
		}
		next[uid] = n
		set = append(set, ngp.KVRecord{Key: Key(uid), Revision: r.Revision, Value: value})
	}
	return next, set, "", nil
}

// Acquire берёт захват на записи всех uids одним Commit (ADR-008, шаг 5).
// recs — свежие записи шага 2; объект без записи получает новую запись с n=1.
// conflict=true — захват не взят, вернуться к шагу 2. Свой захват, записанный при EConflict, — успех.
func (s *Store) Acquire(ctx context.Context, kv KV, recs map[string]Record, uids []string, owner string) (map[string]Record, bool, error) {
	next, set, conflictUID, err := s.PrepareAcquire(ctx, kv, recs, uids, owner)
	if err != nil || conflictUID != "" {
		return nil, conflictUID != "", err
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

// Update — итог записи одного объекта (ADR-008, шаги 6 и 8).
type Update struct {
	Hashes   Hashes         // полные группы перечитанного объекта; пустые группы остаются прежними
	Props    map[string]any // новые props, если SetProps
	SetProps bool
	Bump     bool // n+1: запись изменила камеру или исход неизвестен
}

// PrepareFinish готовит итог записей под своим захватом, не отправляя Commit.
// release=false оставляет захват операции; Bump поднимает n от последнего прочитанного значения.
func (s *Store) PrepareFinish(recs map[string]Record, owner string, upd map[string]Update, release bool) (map[string]Record, []ngp.KVRecord, error) {
	uids := slices.Sorted(maps.Keys(recs))
	next := make(map[string]Record, len(uids))
	set := make([]ngp.KVRecord, 0, len(uids))
	for _, uid := range uids {
		r := recs[uid]
		if r.Pending == nil || r.Pending.Owner != owner {
			return nil, nil, fmt.Errorf("%w: %s", ErrLost, uid)
		}
		n := r
		if release {
			n.Pending = nil
		}
		n.Writer = owner
		if u, ok := upd[uid]; ok {
			n.Hashes, _, _ = compare(r.Hashes, u.Hashes)
			if u.SetProps {
				n.Props = maps.Clone(u.Props)
			}
			if u.Bump {
				n.N = r.N + 1
			}
			if (u.SetProps || u.Bump) && n.Epoch == "" {
				// Запись без эпохи (props без версии) получает эпоху, только когда операция правда что-то
				// записала: иначе ApplyRecord не применит props (вид storage, X6). Захват без изменений эпоху
				// не выдаёт — неудачная операция не меняет видимую версию (api-storage.js:430).
				epoch, err := newEpoch()
				if err != nil {
					return nil, nil, err
				}
				n.Epoch = epoch
				n.N = max(n.N, 1)
				n.V = FormatV
			}
		}
		value, err := encode(n)
		if err != nil {
			return nil, nil, err
		}
		next[uid] = n
		set = append(set, ngp.KVRecord{Key: Key(uid), Revision: r.Revision, Value: value})
	}
	return next, set, nil
}

// Finish записывает итог и снимает свой захват со всех recs одним CAS.
// Камера без Update только освобождается. Захват снят или перехвачен — ErrLost.
func (s *Store) Finish(ctx context.Context, kv KV, recs map[string]Record, owner string, upd map[string]Update) (map[string]Record, error) {
	uids := slices.Sorted(maps.Keys(recs))
	current := recs
	for range 3 {
		next, set, err := s.PrepareFinish(current, owner, upd, true)
		if err != nil {
			return nil, err
		}
		want := make(map[string][]byte, len(set))
		for _, record := range set {
			want[strings.TrimPrefix(record.Key, KeyPrefix)] = record.Value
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
