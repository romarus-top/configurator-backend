// Пакет live держит индекс домена живым по событиям NGP (B4, план 0.3, раздел 3.3; ADR-005, правка 0.3;
// ADR-012). На каждый ключ индекса — одна подписка DomainNotifier и одна горутина-наблюдатель:
//
//   - KindResync (подписка открыта или переоткрыта) — немедленная полная пересборка: события
//     за разрыв NGP не повторяет;
//   - KindConfig и KindTopology склеиваются Debounce (300 мс от первого события). С Options.Refresh
//     пачка разбирается по таблице «событие → что перечитать» (план «Большой домен», 3.3; БД-4):
//     камеры перечитываются точечно, события вне таблицы только считаются, остальное — одна пересборка;
//     три неудачи точечного перечитывания — пересборка, склеенная тем же окном. Без Refresh — пересборка;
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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
)

// Значения по умолчанию Options (план 0.3, раздел 3.3; В-28, В-39).
const (
	DefaultDebounce   = 300 * time.Millisecond
	DefaultStateBatch = 100 * time.Millisecond
	DefaultAudit      = 10 * time.Minute
	DefaultSilence    = 20 * time.Second // адаптер сам рвёт подписку после 15 с без пульса
	DefaultRetry      = 5 * time.Second
	// DefaultRebuildTimeout — срок пересборки наблюдателя, тот же, что у построения в кэше (БД-7):
	// 250 000 камер строятся минуты, и прежние 10 с обрывали каждую пересборку большого домена.
	DefaultRebuildTimeout = index.DefaultBuildBudget
)

// Причины пересборки — для журнала (ADR-012, index_rebuilds_total{reason}).
const (
	reasonEvent      = "event"
	reasonReconnect  = "reconnect"
	reasonAudit      = "audit"
	reasonRetry      = "retry"
	reasonPoll       = "poll"
	reasonFallback   = "refresh-fallback"
	reasonDomain     = "domain-membership" // событие узла сменило состав домена (Д1-1)
	reasonNodeOnline = "node-online"       // узел вернулся в сеть (Л-5)
)

// Source открывает подписку на события NGP; *ngp.Conn подходит.
type Source interface {
	Subscribe(ctx context.Context, opts ngp.SubscribeOptions) (<-chan ngp.Event, error)
}

// Store — кэш индексов; *index.Cache подходит.
type Store interface {
	Refresh(ctx context.Context, key index.Key, build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error)
	// Edit — точечная правка; правка во время Refresh повторяется на построенном индексе (БД-4).
	Edit(key index.Key, fn index.EditFunc) (old, updated *index.Index, changes []index.Change, err error)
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

	// Refresh включает точечное перечитывание камер по событиям (БД-4); nil — каждое событие
	// конфигурации и топологии ведёт к пересборке.
	Refresh RefreshFunc

	// Observe получает копию каждого события 44, 80 и 21 после разбора (фильтр видимости, ФВ-6).
	// Вызывается из горутины наблюдателя: должен вернуться быстро. При двух поколениях ключа
	// событие может прийти дважды.
	Observe func(ngp.Event)
	// OnAudit — сверка видимости раз в Audit (К-14). Свой таймер менеджера: таймер сверки
	// наблюдателя переставляет каждая пересборка, и при частых событиях он не срабатывает.
	OnAudit func()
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

	stats stats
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
	m := &Manager{o: o, ctx: ctx, cancel: cancel, watchers: make(map[index.Key]*watcher)}
	if o.OnAudit != nil {
		m.wg.Add(1)
		go m.auditLoop()
	}
	return m
}

// auditLoop вызывает OnAudit раз в Audit до Close.
func (m *Manager) auditLoop() {
	defer m.wg.Done()
	timer := m.o.Clock.NewTimer(m.o.Audit)
	defer func() { timer.Stop() }()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-timer.C():
			// Следующий срок отсчитывается от срабатывания, а не от конца долгого OnAudit.
			timer = m.o.Clock.NewTimer(m.o.Audit)
			m.o.OnAudit()
		}
	}
}

// observe передаёт фильтру видимости события, меняющие права и охрану.
func (m *Manager) observe(ev ngp.Event) {
	if m.o.Observe == nil {
		return
	}
	if ev.Kind == ngp.KindArm || (ev.Kind == ngp.KindConfig && (ev.Source == ngp.SourceConfig || ev.Source == ngp.SourceShared)) {
		m.o.Observe(ev)
	}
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

	// rebuilding — пересборка идёт: ставит и снимает run, читают тесты (Manager.rebuilding).
	rebuilding atomic.Bool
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
	// Пересборка идёт в своей горутине (БД-4): на 250 000 камер она длится минуты, и цикл
	// всё это время разбирает события, пачки связи и точечные перечитывания. Одновременно — одна
	// пересборка; запрос во время неё ставится в очередь (queued) и запускается после.
	var building sync.WaitGroup
	done := make(chan error, 1)
	inFlight := false
	queued := ""
	defer func() {
		w.cancel()
		building.Wait()
		w.setLive(false)
		w.log.Info("живой индекс: подписка закрыта")
	}()

	var debounce, stateBatch, retry, poll, refreshRetry Timer
	var stateEvents []ngp.Event
	// Точечный путь (БД-4): события пачки, общий план перечитывания, номер попытки, пересборка взамен.
	var topoEvents []ngp.Event
	var pendingRefresh index.RefreshRequest
	attempts := 0
	forceRebuild := false
	audit := o.Clock.NewTimer(o.Audit)
	silence := o.Clock.NewTimer(o.Silence)
	polling := o.Versions != nil && o.KV != nil
	if polling {
		poll = o.Clock.NewTimer(o.Versions.Options().Poll)
	}
	defer func() {
		for _, t := range []Timer{debounce, stateBatch, retry, audit, silence, poll, refreshRetry} {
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
			// Смена состава домена и возврат узла не требуют отдельной пересборки: она уже идёт.
			if _, err := w.applyState(pending); errors.Is(err, index.ErrGone) {
				w.log.Info("живой индекс: ключа больше нет в кэше")
				return false
			}
		}
		if retry != nil {
			retry.Stop()
			retry = nil
		}
		// Пересборка читает всё: накопленный точечный путь ей больше не нужен.
		if refreshRetry != nil {
			refreshRetry.Stop()
			refreshRetry = nil
		}
		topoEvents, pendingRefresh, attempts, forceRebuild = nil, index.RefreshRequest{}, 0, false
		if inFlight {
			if queued == "" {
				queued = reason
			}
			return true
		}
		inFlight = true
		w.rebuilding.Store(true)
		building.Add(1)
		go func() {
			defer building.Done()
			done <- w.rebuild(ctx, reason)
		}()
		return true
	}

	// finished — итог пересборки из горутины; false — наблюдателю выйти.
	finished := func(err error) bool {
		inFlight = false
		defer func() { w.rebuilding.Store(inFlight) }()
		switch {
		case errors.Is(err, index.ErrGone):
			w.log.Info("живой индекс: ключа больше нет в кэше")
			return false
		case err != nil:
			if ctx.Err() != nil {
				return false
			}
			w.built = false
			w.log.Warn("живой индекс: пересборка не удалась, индекс живёт по сроку", "error", err)
			if queued == "" && retry == nil {
				retry = o.Clock.NewTimer(o.Retry)
			}
		default:
			w.built = true
		}
		w.syncLive()
		audit.Stop()
		audit = o.Clock.NewTimer(o.Audit)
		if queued != "" {
			reason := queued
			queued = ""
			return rebuild(reason)
		}
		return true
	}

	// refreshOnce — одна попытка точечного перечитывания pendingRefresh; false — наблюдателю выйти.
	refreshOnce := func() bool {
		err := w.refresh(ctx, pendingRefresh)
		switch {
		case err == nil:
			pendingRefresh, attempts = index.RefreshRequest{}, 0
			return true
		case errors.Is(err, index.ErrGone):
			w.log.Info("живой индекс: ключа больше нет в кэше")
			return false
		case ctx.Err() != nil:
			return false
		}
		attempts++
		// Камеры нет в NGP или правка не легла — повтор не поможет.
		final := errors.Is(err, errRefreshPatch) || errors.Is(err, index.ErrNotFound) || attempts >= refreshAttempts
		if !final {
			w.log.Info("живой индекс: точечное перечитывание не удалось, повтор", "attempt", attempts, "error", err)
			refreshRetry = o.Clock.NewTimer(refreshBackoff << (attempts - 1))
			return true
		}
		w.m.stats.fallbacks.Add(1)
		w.log.Warn("живой индекс: точечное перечитывание не удалось, пересборка", "attempts", attempts,
			"cameras", len(pendingRefresh.Cameras)+len(pendingRefresh.AddedCameras), "error", err)
		pendingRefresh, attempts, forceRebuild = index.RefreshRequest{}, 0, true
		// Пересборка склеивается окном Debounce: шторм отказов не даёт пересборок подряд (В-39).
		if debounce == nil {
			debounce = o.Clock.NewTimer(o.Debounce)
		}
		return true
	}

	for {
		select {
		case <-ctx.Done():
			return
		case err := <-done:
			if !finished(err) {
				return
			}
		case ev, ok := <-events:
			if !ok {
				return
			}
			silence.Stop()
			silence = o.Clock.NewTimer(o.Silence)
			w.m.observe(ev)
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
				if o.Refresh != nil {
					topoEvents = append(topoEvents, ev)
				}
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
			if o.Refresh == nil || forceRebuild {
				reason := reasonEvent
				if forceRebuild {
					reason = reasonFallback
				}
				if !rebuild(reason) {
					return
				}
				continue
			}
			current := o.Store.Current(w.key)
			if current == nil {
				w.log.Info("живой индекс: ключа больше нет в кэше")
				return
			}
			events := topoEvents
			topoEvents = nil
			plan := w.classify(current, events)
			if plan.rebuild {
				if !rebuild(reasonEvent) {
					return
				}
				continue
			}
			if refreshRequestEmpty(plan.request) {
				continue
			}
			pendingRefresh = mergeRefreshRequests(pendingRefresh, plan.request)
			if refreshRetry == nil && !refreshOnce() {
				return
			}
		case <-timerC(refreshRetry):
			refreshRetry = nil
			if !refreshOnce() {
				return
			}
		case <-timerC(stateBatch):
			stateBatch = nil
			events := stateEvents
			stateEvents = nil
			reason, err := w.applyState(events)
			if errors.Is(err, index.ErrGone) {
				return
			}
			if reason != "" && !rebuild(reason) {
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

// rebuilding — идёт ли пересборка у какого-нибудь наблюдателя (для тестов).
func (m *Manager) rebuilding() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, w := range m.watchers {
		if w.rebuilding.Load() {
			return true
		}
	}
	return false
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
	if reason == reasonAudit && len(changes) > 0 {
		// Сверка ловит пропущенное событие и ошибку точечного пути (раздел 3.3, В-37в).
		w.m.stats.drift.Add(1)
		w.log.Warn("живой индекс: сверка нашла расхождение с индексом", "changes", len(changes))
	}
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
	// Отказ записи (rejected) считается на текущем индексе до правки: Edit может повторить fn
	// на индексе пересборки, и fn не пишет в переменные снаружи.
	if _, rejected := current.WithVersions(recs, current); len(rejected) > 0 {
		need = true
	}
	old, updated, _, err := o.Store.Edit(w.key, func(idx *index.Index) (*index.Index, []index.Change, error) {
		next, _ := idx.WithVersions(recs, idx)
		return next, nil, nil
	})
	if err != nil {
		return false, err
	}
	w.publish(index.Diff(old, updated))
	return need, nil
}

// applyState применяет пачку событий связи без RPC. Объект, которого нет в индексе, пропускается:
// его состояние придёт с ближайшей пересборкой. ByNGP разрешается внутри Store.Update по актуальному индексу.
// reason — причина пересборки, если она нужна: событие узла сменило состав домена (Д1-1)
// или узел вернулся в сеть (Л-5); пусто — не нужна.
func (w *watcher) applyState(events []ngp.Event) (reason string, err error) {
	skip := domainPairStops(events)
	_, _, changes, err := w.m.o.Store.Edit(w.key, func(idx *index.Index) (*index.Index, []index.Change, error) {
		reason = "" // Edit может повторить fn на индексе пересборки
		updates := make([]index.StatusUpdate, 0, len(events))
		// Связь узлов с учётом уже разобранных событий пачки: порядок событий соблюдается (Л-5).
		nodeLinks := map[string]string{}
		for n, ev := range events {
			ngpUID := ev.Name
			if ev.Source == ngp.SourceHost {
				ngpUID = "hosts/" + ev.Name // uid узла — hosts/<имя> (internal/ngp/nodes.go:44)
			}
			entry, ok := idx.ByNGP(ngpUID)
			// Главный поток делит точку доступа с камерой (И2-2): событие точки меняет обе записи.
			stream, hasStream := index.Entry{}, false
			if ev.Source != ngp.SourceHost {
				stream, hasStream = idx.StreamByAP(ngpUID)
				if !ok && hasStream {
					entry, ok, hasStream = stream, true, false
				}
			}
			if !ok {
				// Узел, которого нет в индексе, вошёл в домен или вышел из него: после AddNode
				// NGP ~3 с не перечисляет узел (Г-1), и пересборка могла его не увидеть.
				if ev.Source == ngp.SourceHost && !strings.HasSuffix(ev.Domain, ngp.TransientDomainSuffix) {
					reason = reasonDomain
				}
				continue
			}
			link := ev.Link
			if ev.Source == ngp.SourceHost {
				if skip[n] {
					continue
				}
				switch hostMembership(idx, entry, ev) {
				case membershipTransient:
					continue
				case membershipChanged:
					reason = reasonDomain
					continue
				}
				prev, seen := nodeLinks[ngpUID]
				if !seen {
					prev = entry.Status.Link
				}
				nodeLinks[ngpUID] = link
				if link == "online" && prev != "online" {
					// Узел вернулся: события камер могли прийти, пока он не был online, и дать
					// unknown, а повтора кэша после HOST_STARTED может не быть (И2, stand_i2_o1live.out.txt).
					// Связь камер берёт пересборка: снимок после возврата знает is_activated.
					if reason == "" {
						reason = reasonNodeOnline
					}
				}
				if link != "online" {
					// Узел не в сети: кэш NGP о его камерах врёт (Л-5), их связь неизвестна (В-И2).
					for _, uid := range idx.ServerEntries(entry.UID) {
						if dep, err := idx.Get(uid); err == nil {
							status := dep.Status
							status.Link = "unknown"
							updates = append(updates, index.StatusUpdate{UID: uid, Status: status})
						}
					}
				}
			} else if nodeDown(idx, entry.NGPUID, nodeLinks) {
				link = "unknown"
			}
			status := entry.Status
			status.Link = link
			updates = append(updates, index.StatusUpdate{UID: entry.UID, Status: status})
			if hasStream {
				status := stream.Status
				status.Link = link
				updates = append(updates, index.StatusUpdate{UID: stream.UID, Status: status})
			}
		}
		updated, changes := idx.ApplyStatus(updates)
		return updated, changes, nil
	})
	if err != nil {
		return "", err
	}
	w.publish(changes)
	return reason, nil
}

// nodeDown — узел объекта (hosts/<узел>/… в NGP uid) не в сети или недоступен снимку.
// Кэш состояний NGP отдаёт камеры остановленного узла как is_activated=true
// (Л-5, stand_lic_o1_cameras.out.txt:333-337), поэтому связь таких объектов — unknown (В-И2).
func nodeDown(idx *index.Index, ngpUID string, nodeLinks map[string]string) bool {
	rest, ok := strings.CutPrefix(ngpUID, "hosts/")
	if !ok {
		return false
	}
	name, _, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	nodeUID := "hosts/" + name
	if link, ok := nodeLinks[nodeUID]; ok {
		return link != "online"
	}
	node, ok := idx.ByNGP(nodeUID)
	if !ok {
		return false
	}
	return node.Unreachable || node.Status.Link != "online"
}

// domainPairStops отмечает HOST_STOPPED, за которым в той же пачке идёт событие того же узла
// с другим domain. Watchdog «останавливает» узел в прежнем домене перед «запуском» в новом
// (../ngp.axxon/BL/NativeBL/NodeStatesWatchdog.cpp:513-530); пара может разойтись по пакетам
// на 7–11 мс (Д1-1), окно StateBatch (100 мс) её склеивает.
func domainPairStops(events []ngp.Event) map[int]bool {
	var skip map[int]bool
	for n, ev := range events {
		if ev.Source != ngp.SourceHost || ev.Link != "offline" {
			continue
		}
		for _, next := range events[n+1:] {
			if next.Source == ngp.SourceHost && next.Name == ev.Name && next.Domain != ev.Domain {
				if skip == nil {
					skip = make(map[int]bool)
				}
				skip[n] = true
				break
			}
		}
	}
	return skip
}

type membership int

const (
	membershipSame      membership = iota // членство узла не изменилось: событие — связь
	membershipTransient                   // промежуточный домен: ждём окончательного события
	membershipChanged                     // узел вошёл в домен индекса или вышел из него
)

// hostMembership сверяет domain события узла с членством узла в индексе (Node.allocated).
// Членство — по domain, а не по status: после DropNode последнее событие — HOST_STARTED
// с пустым domain (Д1-1, stand_d1_domain.out.txt:335).
func hostMembership(idx *index.Index, node index.Entry, ev ngp.Event) membership {
	if strings.HasSuffix(ev.Domain, ngp.TransientDomainSuffix) {
		return membershipTransient
	}
	domain, err := idx.Get(node.DomainID)
	if err != nil {
		return membershipSame
	}
	inDomain := ev.Domain != "" && ev.Domain == ngp.DomainName(domain.NGPUID)
	allocated, _ := node.Properties["allocated"].(bool)
	if inDomain != allocated {
		return membershipChanged
	}
	return membershipSame
}

func (w *watcher) publish(changes []index.Change) {
	if len(changes) > 0 {
		// Индекс общий (план «Большой домен», 3.5): разница идёт всем потокам, видимость
		// каждого потока отсекает hub.
		w.m.o.Publisher.Publish("", changes)
	}
}

// mergeSorted объединяет два отсортированных списка uid без повторов.
func mergeSorted(a, b []string) []string {
	out := append(slices.Clone(a), b...)
	slices.Sort(out)
	return slices.Compact(out)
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
