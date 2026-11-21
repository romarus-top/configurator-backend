// Пакет live держит индекс домена живым по событиям NGP (B4, план 0.3, раздел 3.3; ADR-005, правка 0.3;
// ADR-012). На каждый ключ индекса — одна подписка DomainNotifier и одна горутина-наблюдатель:
//
//   - KindResync (подписка открыта или переоткрыта) — немедленная полная пересборка: события
//     за разрыв NGP не повторяет;
//   - KindConfig и KindTopology склеиваются Debounce (300 мс от первого события) в одну пересборку;
//   - KindState склеивается StateBatch (100 мс от первого события) в одну пакетную правку связи
//     без RPC и без смены version; пересборка сначала применяет накопленную пачку;
//   - раз в Poll (2 с, 1.1) — опрос записей версий камер в SharedKV двумя вызовами ESHKV_STRIPPED
//     (ADR-008, «Опрос записей»): правка только short события NGP не даёт, а событие SharedKV другим узлам не приходит;
//   - раз в Audit (10 мин) — страховочная пересборка: ловит события, потерянные очередью NGP, и смену прав;
//   - тишина дольше Silence, KindStopped или неудачная пересборка выключают живой режим ключа:
//     индекс снова живёт по сроку 60 с (index.Cache).
//
// Разница пересборки и опроса (index.Diff) и пачка изменений связи уходят в поток пользователя (Publisher).
package live

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

// Значения по умолчанию Options (план 0.3, раздел 3.3; В-28, В-39).
const (
	DefaultDebounce       = 300 * time.Millisecond
	DefaultStateBatch     = 100 * time.Millisecond
	DefaultAudit          = 10 * time.Minute
	DefaultSilence        = 20 * time.Second // адаптер сам рвёт подписку после 15 с без пульса
	DefaultRetry          = 5 * time.Second
	DefaultRebuildTimeout = 10 * time.Second
)

// Причины пересборки — для журнала (ADR-012, index_rebuilds_total{reason}).
const (
	reasonEvent     = "event"
	reasonReconnect = "reconnect"
	reasonAudit     = "audit"
	reasonRetry     = "retry"
	reasonPoll      = "poll"
)

// Source открывает подписку на события NGP; *ngp.Conn подходит.
type Source interface {
	Subscribe(ctx context.Context, opts ngp.SubscribeOptions) (<-chan ngp.Event, error)
}

// Store — кэш индексов; *index.Cache подходит.
type Store interface {
	Refresh(ctx context.Context, key index.Key, build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error)
	Update(key index.Key, fn func(*index.Index) *index.Index) (old, updated *index.Index, err error)
	SetLive(key index.Key, live bool)
	Current(key index.Key) *index.Index
}

// Publisher отдаёт разницу индекса потокам пользователя; *sse.Hub подходит.
type Publisher interface {
	Publish(user string, changes []index.Change)
}

// BuildFunc строит индекс заново от имени сеанса; prev — текущий индекс для index.Rebuild.
type BuildFunc func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error)

// Timer — таймер Clock.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Clock — часы наблюдателя; в тестах — ручные.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

// Options — настройки Manager. Source, Store, Build обязательны.
type Options struct {
	// Instance — часть subscription_id (ngp.SubscriptionID).
	Instance  string
	Source    Source
	Store     Store
	Publisher Publisher
	Build     BuildFunc
	Clock     Clock
	Log       *slog.Logger

	Debounce, StateBatch, Audit, Silence, Retry, RebuildTimeout time.Duration
	// Subscribe — настройки подписки сверх ID, Session и OnSession (задержки, пульс); для тестов.
	Subscribe ngp.SubscribeOptions

	// Versions и KV включают опрос записей версий камер раз в Versions.Options().Poll (1.1).
	// Build при этом должен строить индекс с версиями (index.BuildVersioned).
	Versions *unitver.Store
	KV       unitver.KV
}

// Manager держит наблюдателей ключей индекса.
type Manager struct {
	o      Options
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	watchers map[index.Key]*watcher
	closed   bool
	wg       sync.WaitGroup
}

// New создаёт Manager. Close обязателен.
func New(o Options) *Manager {
	if o.Clock == nil {
		o.Clock = realClock{}
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Publisher == nil {
		o.Publisher = nopPublisher{}
	}
	if o.Debounce <= 0 {
		o.Debounce = DefaultDebounce
	}
	if o.StateBatch <= 0 {
		o.StateBatch = DefaultStateBatch
	}
	if o.Audit <= 0 {
		o.Audit = DefaultAudit
	}
	if o.Silence <= 0 {
		o.Silence = DefaultSilence
	}
	if o.Retry <= 0 {
		o.Retry = DefaultRetry
	}
	if o.RebuildTimeout <= 0 {
		o.RebuildTimeout = DefaultRebuildTimeout
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{o: o, ctx: ctx, cancel: cancel, watchers: make(map[index.Key]*watcher)}
}

// Ensure запускает наблюдателя ключа, если его нет, и обновляет сеанс, если есть.
// Наблюдатели старших поколений стенда останавливаются: их индексы больше не читаются (З-2). Вызывается на каждый запрос индекса — быстрый.
func (m *Manager) Ensure(key index.Key, session ngp.Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	if w, ok := m.watchers[key]; ok {
		w.offerSession(session)
		return
	}
	for other, w := range m.watchers {
		if other.Generation < key.Generation {
			w.stop()
			delete(m.watchers, other)
		}
	}
	ctx, cancel := context.WithCancel(m.ctx)
	w := &watcher{m: m, key: key, session: session, cancel: cancel, log: m.o.Log.With("key", keyHash(key))}
	opts := m.o.Subscribe
	opts.ID = ngp.SubscriptionID(m.o.Instance, keyString(key))
	opts.Session = session
	opts.OnSession = w.setSession
	events, err := m.o.Source.Subscribe(ctx, opts)
	if err != nil {
		cancel()
		w.log.Warn("подписка на события NGP не открыта: индекс живёт по сроку", "error", err)
		return
	}
	m.watchers[key] = w
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		w.run(ctx, events)
		m.forget(key, w)
	}()
}

// Retire останавливает наблюдателей поколений стенда младше generation: после /test/reset их индексы
// больше не читаются, а переоткрытая подписка иначе слала бы в поток разницу со старым ключом (З-2).
func (m *Manager) Retire(generation uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, w := range m.watchers {
		if key.Generation < generation {
			w.stop()
			delete(m.watchers, key)
		}
	}
}

// Close останавливает всех наблюдателей и ждёт их.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.cancel()
	m.mu.Unlock()
	m.wg.Wait()
}

func (m *Manager) forget(key index.Key, w *watcher) {
	m.mu.Lock()
	if m.watchers[key] == w {
		delete(m.watchers, key)
	}
	m.mu.Unlock()
}

type watcher struct {
	m      *Manager
	key    index.Key
	cancel context.CancelFunc
	log    *slog.Logger

	mu      sync.Mutex
	session ngp.Session

	// Только горутина run.
	subscribed bool // подписка открыта (был resync, нет тишины)
	built      bool // последняя пересборка удалась
	live       bool // значение, переданное Store.SetLive
}

func (w *watcher) stop() { w.cancel() }

func (w *watcher) setSession(s ngp.Session) {
	w.mu.Lock()
	w.session = s
	w.mu.Unlock()
}

// offerSession берёт сеанс запроса, если он новее: З-1 перевходит сам, а продлённый токен подписки
// приходит в setSession.
func (w *watcher) offerSession(s ngp.Session) {
	w.mu.Lock()
	if s.Token != "" && s.ExpiresAt.After(w.session.ExpiresAt) {
		w.session = s
	}
	w.mu.Unlock()
}

func (w *watcher) currentSession() ngp.Session {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.session
}

func (w *watcher) run(ctx context.Context, events <-chan ngp.Event) {
	o := w.m.o
	w.log.Info("живой индекс: подписка запущена")
	defer func() {
		w.cancel()
		w.setLive(false)
		w.log.Info("живой индекс: подписка закрыта")
	}()

	var debounce, stateBatch, retry, poll Timer
	var stateEvents []ngp.Event
	audit := o.Clock.NewTimer(o.Audit)
	silence := o.Clock.NewTimer(o.Silence)
	polling := o.Versions != nil && o.KV != nil
	if polling {
		poll = o.Clock.NewTimer(o.Versions.Options().Poll)
	}
	defer func() {
		for _, t := range []Timer{debounce, stateBatch, retry, audit, silence, poll} {
			if t != nil {
				t.Stop()
			}
		}
	}()

	rebuild := func(reason string) bool {
		if debounce != nil {
			debounce.Stop()
			debounce = nil
		}
		// Накопленная связь применяется до пересборки: снимок не знает потерю связи камеры
		// (неактивная камера — unknown), и Rebuild берёт связь из прежнего индекса.
		if stateBatch != nil {
			stateBatch.Stop()
			stateBatch = nil
		}
		if len(stateEvents) > 0 {
			pending := stateEvents
			stateEvents = nil
			if err := w.applyState(pending); errors.Is(err, index.ErrGone) {
				w.log.Info("живой индекс: ключа больше нет в кэше")
				return false
			}
		}
		if retry != nil {
			retry.Stop()
			retry = nil
		}
		err := w.rebuild(ctx, reason)
		switch {
		case errors.Is(err, index.ErrGone):
			w.log.Info("живой индекс: ключа больше нет в кэше")
			return false
		case err != nil:
			if ctx.Err() != nil {
				return false
			}
			w.built = false
			w.log.Warn("живой индекс: пересборка не удалась, индекс живёт по сроку", "reason", reason, "error", err)
			retry = o.Clock.NewTimer(o.Retry)
		default:
			w.built = true
		}
		w.syncLive()
		audit.Stop()
		audit = o.Clock.NewTimer(o.Audit)
		return true
	}

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			silence.Stop()
			silence = o.Clock.NewTimer(o.Silence)
			switch ev.Kind {
			case ngp.KindResync:
				w.subscribed = true
				if !rebuild(reasonReconnect) {
					return
				}
			case ngp.KindHeartbeat:
				if !w.subscribed {
					// Пульс после тишины без resync: события могли потеряться.
					w.subscribed = true
					if !rebuild(reasonReconnect) {
						return
					}
				}
			case ngp.KindConfig, ngp.KindTopology:
				if debounce == nil {
					debounce = o.Clock.NewTimer(o.Debounce)
				}
			case ngp.KindState:
				stateEvents = append(stateEvents, ev)
				if stateBatch == nil {
					stateBatch = o.Clock.NewTimer(o.StateBatch)
				}
			case ngp.KindStopped:
				w.log.Warn("живой индекс: подписка остановлена, индекс живёт по сроку", "error", ev.Err)
				return
			}
		case <-timerC(debounce):
			debounce = nil
			if !rebuild(reasonEvent) {
				return
			}
		case <-timerC(stateBatch):
			stateBatch = nil
			events := stateEvents
			stateEvents = nil
			if err := w.applyState(events); errors.Is(err, index.ErrGone) {
				return
			}
		case <-timerC(retry):
			retry = nil
			if !rebuild(reasonRetry) {
				return
			}
		case <-timerC(poll):
			poll = o.Clock.NewTimer(o.Versions.Options().Poll)
			need, err := w.poll(ctx)
			switch {
			case errors.Is(err, index.ErrGone):
				return
			case err != nil:
				if ctx.Err() != nil {
					return
				}
				w.log.Warn("живой индекс: опрос записей SharedKV не удался", "error", err)
			case need:
				if !rebuild(reasonPoll) {
					return
				}
			}
		case <-audit.C():
			audit = o.Clock.NewTimer(o.Audit)
			if !rebuild(reasonAudit) {
				return
			}
		case <-silence.C():
			silence = o.Clock.NewTimer(o.Silence)
			if w.subscribed {
				w.subscribed = false
				w.log.Warn("живой индекс: нет событий и пульса, индекс живёт по сроку", "silence", o.Silence)
				w.syncLive()
			}
		}
	}
}

func (w *watcher) syncLive() { w.setLive(w.subscribed && w.built) }

func (w *watcher) setLive(live bool) {
	if w.live == live {
		return
	}
	w.live = live
	w.m.o.Store.SetLive(w.key, live)
}

func (w *watcher) rebuild(ctx context.Context, reason string) error {
	o := w.m.o
	started := o.Clock.Now()
	ctx, cancel := context.WithTimeout(ctx, o.RebuildTimeout)
	defer cancel()
	session := w.currentSession()
	var old, updated *index.Index
	var err error
	// Индекс сменился за время пересборки (Update писателя или опроса) — построить заново по свежим данным.
	for range 3 {
		old, updated, err = o.Store.Refresh(ctx, w.key, func(ctx context.Context, prev *index.Index) (*index.Index, error) {
			return o.Build(ctx, session, prev)
		})
		if !errors.Is(err, index.ErrStaleBuild) {
			break
		}
	}
	if err != nil {
		return err
	}
	changes := index.Diff(old, updated)
	w.log.Info("живой индекс: пересборка", "reason", reason, "duration", o.Clock.Now().Sub(started), "changes", len(changes))
	w.publish(changes)
	return nil
}

// poll сверяет записи версий объектов в SharedKV с индексом (ADR-008, «Опрос записей»). Первый вызов
// ESHKV_STRIPPED с пустым items даёт ключи, второй с прежними ревизиями — только изменённые ключи;
// их значения дочитываются целиком. Хэши записей совпали с индексом — версия и props подставляются
// в индекс без пересборки; иначе, а также при удалении ключа, need = true.
func (w *watcher) poll(ctx context.Context) (need bool, err error) {
	o := w.m.o
	current := o.Store.Current(w.key)
	if current == nil {
		return false, index.ErrGone
	}
	ctx, cancel := context.WithTimeout(ctx, o.RebuildTimeout)
	defer cancel()
	ctx = ngp.WithToken(ctx, w.currentSession().Token)

	names, err := o.KV.KVGet(ctx, nil, true)
	if err != nil {
		return false, err
	}
	known := current.KVRevisions()
	present := make(map[string]bool, len(names))
	items := make([]ngp.KVRecord, 0, len(names))
	for _, rec := range names {
		uid, ok := strings.CutPrefix(rec.Key, unitver.KeyPrefix)
		if !ok {
			continue
		}
		present[uid] = true
		items = append(items, ngp.KVRecord{Key: rec.Key, Revision: known[uid]})
	}
	for uid := range known {
		if !present[uid] {
			return true, nil // запись удалена: наблюдатель пересоздаст её с новой epoch
		}
	}
	if len(items) == 0 {
		return false, nil
	}
	changed, err := o.KV.KVGet(ctx, items, true)
	if err != nil {
		return false, err
	}
	uids := make([]string, 0, len(changed))
	for _, rec := range changed {
		uid, ok := strings.CutPrefix(rec.Key, unitver.KeyPrefix)
		if !ok {
			continue
		}
		if rec.Revision == "" {
			return true, nil
		}
		uids = append(uids, uid)
	}
	if len(uids) == 0 {
		return false, nil
	}
	recs, err := o.Versions.ReadKeys(ctx, o.KV, uids)
	if err != nil {
		return false, err
	}
	if len(recs) != len(uids) {
		return true, nil
	}
	props := make(map[string]map[string]any, len(recs))
	for uid, rec := range recs {
		props[uid] = rec.Props
	}
	seen, err := current.HashGroups(props)
	if err != nil {
		return false, err
	}
	for uid, rec := range recs {
		if h, object := seen[uid]; object && !rec.Unknown && rec.Hashes.Differs(h) {
			return true, nil // запись описывает другое содержимое объекта: индекс устарел
		}
	}
	old, updated, err := o.Store.Update(w.key, func(idx *index.Index) *index.Index {
		next, rejected := idx.WithVersions(recs, idx)
		if len(rejected) > 0 {
			need = true
		}
		return next
	})
	if err != nil {
		return false, err
	}
	w.publish(index.Diff(old, updated))
	return need, nil
}

// applyState применяет пачку событий связи без RPC. Объект, которого нет в индексе, пропускается:
// его состояние придёт с ближайшей пересборкой. ByNGP разрешается внутри Store.Update по актуальному индексу.
func (w *watcher) applyState(events []ngp.Event) error {
	var changes []index.Change
	_, _, err := w.m.o.Store.Update(w.key, func(idx *index.Index) *index.Index {
		updates := make([]index.StatusUpdate, 0, len(events))
		for _, ev := range events {
			ngpUID := ev.Name
			if ev.Source == ngp.SourceHost {
				ngpUID = "hosts/" + ev.Name // uid узла — hosts/<имя> (internal/ngp/nodes.go:44)
			}
			entry, ok := idx.ByNGP(ngpUID)
			if !ok {
				continue
			}
			status := entry.Status
			status.Link = ev.Link
			updates = append(updates, index.StatusUpdate{UID: entry.UID, Status: status})
		}
		var updated *index.Index
		updated, changes = idx.ApplyStatus(updates)
		return updated
	})
	if err != nil {
		return err
	}
	w.publish(changes)
	return nil
}

func (w *watcher) publish(changes []index.Change) {
	if len(changes) > 0 {
		// Индекс общий (план «Большой домен», 3.5): разница идёт всем потокам, видимость
		// каждого потока отсекает hub.
		w.m.o.Publisher.Publish("", changes)
	}
}

func keyString(key index.Key) string { return fmt.Sprintf("system/%d", key.Generation) }

// keyHash — короткий ключ наблюдателя в журнале (ADR-012, «Журнал»).
func keyHash(key index.Key) string { return ngp.SubscriptionID("", keyString(key))[len("cfg--"):] }

func timerC(t Timer) <-chan time.Time {
	if t == nil {
		return nil
	}
	return t.C()
}

type nopPublisher struct{}

func (nopPublisher) Publish(string, []index.Change) {}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTimer(d time.Duration) Timer { return realTimer{time.NewTimer(d)} }

type realTimer struct{ t *time.Timer }

func (t realTimer) C() <-chan time.Time { return t.t.C }
func (t realTimer) Stop() bool          { return t.t.Stop() }
