// Пакет visibility строит области видимости пользователей над общим индексом.
package visibility

import (
	"container/list"
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

const (
	defaultLimit = 64
	// defaultFirstReadWait — сколько первый запрос нового набора ждёт его чтения до 503 (П1 приёмки ФВ-1).
	// На подделке набор из 10 000 камер читается за 0,6 с, 20 000 — за 1,7 с (ADR-036, Consequences);
	// 5 с покрывают такие домены и медленную системную проверку стенда, а большой домен получает 503
	// формы прогрева, которую консоль повторяет сама.
	defaultFirstReadWait = 5 * time.Second
	// startingRetryAfter — Retry-After и params.retryAfter 503 до готовности набора, секунды.
	startingRetryAfter = 1
)

// UnitReader читает форму видеоканалов токеном из контекста.
type UnitReader interface {
	ListUnitsByAccessPointsComplete(context.Context, []string, int32) (ngp.APResult, error)
}

// GlobalReader читает глобальные права ролей токеном из контекста.
type GlobalReader interface {
	GlobalPermissions(context.Context, []string) (map[string]ngp.GlobalPermissions, error)
}

// SystemSessions выдаёт действующий системный сеанс и передаёт его токен в контексте.
type SystemSessions interface {
	Do(context.Context, func(context.Context, ngp.Session) error) error
}

// IndexSource возвращает текущий общий индекс. До построения возвращает nil.
type IndexSource interface {
	Current() *index.Index
}

// IndexFunc позволяет передать функцию чтения общего индекса.
type IndexFunc func() *index.Index

func (f IndexFunc) Current() *index.Index { return f() }

// Store хранит наборы прав по активным ролям сеанса.
type Store struct {
	ctx    context.Context
	units  UnitReader
	global GlobalReader
	system SystemSessions
	source IndexSource
	limit  int
	// firstWait задаётся до первого запроса (SetFirstReadWait) и дальше только читается.
	firstWait time.Duration

	mu   sync.RWMutex
	sets map[string]*roleSet
	lru  list.List
	arms map[string]*privateArm

	catalogMu sync.Mutex
	catalog   atomic.Pointer[cameraCatalog]
}

type roleSet struct {
	key       string
	roles     []string
	session   ngp.Session
	last      ngp.Session
	lru       *list.Element
	firstRead chan struct{}
	started   time.Time

	view     *roleView
	reload   bool
	scanned  uint64
	scan     *index.Index
	reading  *index.Index
	dirty    map[string]struct{}
	stopRead context.CancelFunc
	users    map[string]*privateUser
}

type roleView struct {
	unrestricted bool
	archives     bool
	forms        map[string]ngp.UnitForm
}

// New создаёт кэш. Отмена ctx останавливает фоновые чтения. При limit <= 0 хранятся до 64 наборов.
func New(ctx context.Context, units UnitReader, global GlobalReader, system SystemSessions, source IndexSource, limit int) *Store {
	if limit <= 0 {
		limit = defaultLimit
	}
	return &Store{
		ctx: ctx, units: units, global: global, system: system, source: source, limit: limit,
		firstWait: defaultFirstReadWait,
		sets:      make(map[string]*roleSet), arms: make(map[string]*privateArm),
	}
}

// SetFirstReadWait задаёт предел ожидания первого чтения набора. Вызывать до первого запроса.
func (s *Store) SetFirstReadWait(d time.Duration) { s.firstWait = d }

// For возвращает область текущего набора ролей. Первый запрос нового набора ждёт его чтения не дольше
// firstWait; после предела и пока набор не прочитан — 503 формы прогрева.
func (s *Store) For(ctx context.Context, session ngp.Session) (index.Scope, error) {
	key := setKey(session.RoleIDs)
	roles := strings.Split(key, ",")
	if key == "" {
		roles = nil
	}

	timer := time.NewTimer(s.firstWait)
	defer timer.Stop()
	expired := false
	for {
		s.mu.Lock()
		set := s.sets[key]
		if set == nil {
			set = s.addSet(key, roles, session)
		}
		s.lru.MoveToFront(set.lru)
		set.last = session
		if set.view != nil || set.session.UserID == session.UserID {
			set.session = session
		}
		firstRead := set.firstRead
		s.startRead(set)
		s.mu.Unlock()

		// Ждём первое чтение целиком: глобальные права и, у ограниченного набора, формы каналов. Раньше
		// ждали только системную проверку, и ограниченный набор всегда получал 503 (находки П0-1…П0-3).
		if firstRead != nil && !expired {
			select {
			case <-firstRead:
			case <-timer.C:
				expired = true
			case <-ctx.Done():
				expired = true
			}
		}

		s.mu.Lock()
		if s.sets[key] != set && !expired {
			// Набор забыт сбросом стенда (Forget) или вытеснен, пока мы ждали: ждём новый в пределах срока.
			s.mu.Unlock()
			continue
		}
		scope, err := s.scopeLocked(set, key, session)
		s.mu.Unlock()
		return scope, err
	}
}

// scopeLocked вызывается под mu после ожидания первого чтения.
func (s *Store) scopeLocked(set *roleSet, key string, session ngp.Session) (index.Scope, error) {
	if s.sets[key] != set || set.view == nil {
		return index.Scope{}, startingProblem()
	}
	if set.view.unrestricted {
		return index.Scope{}, nil
	}

	s.requestScan(set, s.source.Current())
	s.startRead(set)
	s.readPrivate(set, session)
	return index.Scope{
		Visible:  func(uid string) bool { return s.visible(key, session, uid, false) },
		ReadOnly: func(uid string) bool { return s.visible(key, session, uid, true) },
	}, nil
}

// startingProblem — 503 до готовности набора в форме прогрева (internal/httpapi/warmup.go:180): консоль
// повторяет чтение только при params.reason: starting (../consolem/api/BACKEND.md:379, находка П0-4).
func startingProblem() *problem.Problem {
	p := problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "читаются права на объекты домена")
	p.RetryAfter = startingRetryAfter
	p.Params = map[string]any{"reason": "starting", "retryAfter": startingRetryAfter}
	return p
}

// addSet вызывается под mu.
func (s *Store) addSet(key string, roles []string, session ngp.Session) *roleSet {
	if len(s.sets) == s.limit {
		old := s.lru.Back().Value.(*roleSet)
		s.lru.Remove(old.lru)
		delete(s.sets, old.key)
		if old.stopRead != nil {
			old.stopRead()
		}
		s.clearPrivate(old)
		s.finishFirstRead(old)
	}
	set := &roleSet{key: key, roles: roles, session: session, firstRead: make(chan struct{}), started: time.Now(), reload: true}
	set.lru = s.lru.PushFront(set)
	s.sets[key] = set
	return set
}

// Forget забывает все наборы и частную охрану: следующий запрос читает свой набор заново, до чтения —
// 503, как после запуска. Только для сброса стенда (новое поколение, ФВ-7): прежняя область описывает
// другой набор данных и другие права, а ResetAll отдавал бы её до перечитывания (В-180). Снимок типа 21
// приходит заново с подпиской нового поколения.
func (s *Store) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, set := range s.sets {
		if set.stopRead != nil {
			set.stopRead()
		}
		s.clearPrivate(set)
		s.finishFirstRead(set)
	}
	s.sets = make(map[string]*roleSet)
	s.lru.Init()
	s.arms = make(map[string]*privateArm)
}

// ResetAll перечитывает права и каналы в фоне. Готовые области действуют до публикации результата.
func (s *Store) ResetAll() {
	idx := s.source.Current()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, set := range s.sets {
		set.reload = true
		set.scan = idx
		if set.stopRead != nil {
			set.stopRead()
		}
		s.startRead(set)
	}
}

// ResetDevice перечитывает видеоканалы пакета устройства. AP канала тоже разрешается в его пакет.
func (s *Store) ResetDevice(ap string) {
	idx := s.source.Current()
	if idx == nil {
		return
	}
	aps := deviceAPs(idx, ap)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, channel := range aps {
		if arm := s.arms[channel]; arm != nil {
			s.arms[channel] = &privateArm{login: arm.login}
		}
	}
	for _, set := range s.sets {
		if set.view != nil && set.view.unrestricted && !set.reload && set.stopRead == nil {
			continue
		}
		s.markDirty(set, aps)
		s.startRead(set)
		s.refreshPrivate(set)
	}
}

func (s *Store) markDirty(set *roleSet, aps []string) {
	if len(aps) == 0 {
		return
	}
	if set.dirty == nil {
		set.dirty = make(map[string]struct{}, len(aps))
	}
	for _, ap := range aps {
		set.dirty[ap] = struct{}{}
	}
}
