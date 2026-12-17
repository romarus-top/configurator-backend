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
	defaultLimit      = 64
	initialRightsWait = 200 * time.Millisecond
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

	mu   sync.RWMutex
	sets map[string]*roleSet
	lru  list.List
	arms map[string]*privateArm

	catalogMu sync.Mutex
	catalog   atomic.Pointer[cameraCatalog]
}

type roleSet struct {
	key        string
	roles      []string
	session    ngp.Session
	last       ngp.Session
	lru        *list.Element
	firstCheck chan struct{}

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
		sets: make(map[string]*roleSet), arms: make(map[string]*privateArm),
	}
}

// For возвращает область текущего набора ролей. Первое чтение каналов идёт в фоне.
func (s *Store) For(ctx context.Context, session ngp.Session) (index.Scope, error) {
	key := setKey(session.RoleIDs)
	roles := strings.Split(key, ",")
	if key == "" {
		roles = nil
	}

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
	firstCheck := set.firstCheck
	s.startRead(set)
	s.mu.Unlock()

	// На первом запросе ждём только системную проверку, чтобы неограниченный набор сразу получил область.
	if firstCheck != nil {
		timer := time.NewTimer(initialRightsWait)
		defer timer.Stop()
		select {
		case <-firstCheck:
		case <-timer.C:
		case <-ctx.Done():
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sets[key] != set || set.view == nil {
		p := problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "читаются права на объекты домена")
		p.RetryAfter = 1
		return index.Scope{}, p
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
	}
	set := &roleSet{key: key, roles: roles, session: session, firstCheck: make(chan struct{}), reload: true}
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
		s.finishFirstCheck(set)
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
