package httpapi

import (
	"context"
	"log/slog"

	"google.golang.org/grpc/metadata"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
)

type cachedIndexSource struct {
	cache *index.Cache
	build func(context.Context, ngp.Session, *index.Index) (*index.Index, error)
	live  LiveIndex
	// system строит общий индекс и держит его подписку (план «Большой домен», 3.5); nil — сеанс запроса.
	system Sessions
	// visibility отсекает недоступное пользователю при чтении; nil — видно всё.
	visibility Visibility
	// startup — построение при старте (БД-7); nil — чтение ждёт первое построение, как до БД-7.
	startup *startup
}

// Visibility даёт фильтр видимости пользователя для общего индекса (план «Большой домен», 3.5).
// Индекс строит системный аккаунт, поэтому NGP больше не отсекает недоступное токеном пользователя:
// это делает фильтр на каждом чтении индекса и в потоке SSE.
type Visibility interface {
	// For возвращает область сеанса: фильтр и признак «только чтение»; пустая область — видно и правится всё.
	// Ошибка — *problem.Problem (например, 503 с Retry-After, пока набор ролей не прочитан).
	For(ctx context.Context, session ngp.Session) (index.Scope, error)
}

// AllVisible — заглушка К-32 «все видят всё» (docs/dev-notes/компромиссы.md): включается флагом
// CONFIGURATOR_VISIBILITY_ALL=1 до фильтра по правам NGP (вопрос В-44).
type AllVisible struct{}

func (AllVisible) For(context.Context, ngp.Session) (index.Scope, error) { return index.Scope{}, nil }

// SystemIndexOptions — системный аккаунт и видимость общего индекса.
type SystemIndexOptions struct {
	// System — сеанс системного аккаунта NGP (NewSystemLogin). nil — индекс строит сеанс запроса.
	System Sessions
	// Visibility — фильтр пользователя; nil — видно всё.
	Visibility Visibility
	// Startup — построение при старте и 503 до готовности (план «Большой домен», 3.6).
	Startup StartupOptions
}

// LiveIndex держит индекс ключа живым по событиям NGP; *live.Manager подходит.
type LiveIndex interface {
	Ensure(key index.Key, session ngp.Session)
}

// NewIndexSource связывает кэш индексов с загрузчиком снимков NGP.
func NewIndexSource(cache *index.Cache, source index.SnapshotSource) IndexSource {
	return NewLiveIndexSource(cache, source, nil, nil)
}

// NewLiveIndexSource — как NewIndexSource, и после каждого чтения индекса просит live держать
// его ключ живым (B4, план 0.3, раздел 3.3). live == nil — индекс живёт по сроку (ADR-005).
// versions — версии камер, детекторов и серверов из SharedKV (BuildIndex).
func NewLiveIndexSource(cache *index.Cache, source index.SnapshotSource, versions *unitver.Store, live LiveIndex) IndexSource {
	return NewSystemIndexSource(cache, source, versions, live, SystemIndexOptions{})
}

// NewSystemIndexSource — как NewLiveIndexSource, но общий индекс строит и держит живым системный
// аккаунт o.System, а чтение пользователя проходит через o.Visibility (план «Большой домен», 3.5).
// Запись по-прежнему идёт токеном пользователя: Update подставляет её итог в общий индекс.
func NewSystemIndexSource(cache *index.Cache, source index.SnapshotSource, versions *unitver.Store, live LiveIndex, o SystemIndexOptions) IndexSource {
	return &cachedIndexSource{
		cache: cache, build: BuildIndex(source, versions), live: live,
		system: o.System, visibility: o.Visibility, startup: newStartup(o.Startup),
	}
}

// BuildIndex читает снимок домена от имени сеанса и строит индекс, перенося из prev
// то, чего снимок не знает (index.Rebuild).
//
// versions != nil и source умеет SharedKV (unitver.KV) — версии камер, детекторов и серверов берутся из записей SharedKV
// (план 1.1, раздел 3.5): записи читаются до снимка, затем index.Load, index.Rebuild,
// unitver.Observe и (*index.Index).WithVersions. Иначе версии — хэши записей (ADR-005).
func BuildIndex(source index.SnapshotSource, versions *unitver.Store) func(context.Context, ngp.Session, *index.Index) (*index.Index, error) {
	kv, _ := source.(unitver.KV)
	if versions == nil {
		kv = nil
	}
	return func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error) {
		ctx = ngp.WithToken(ctx, session.Token)
		idx, err := index.BuildVersioned(ctx, source, kv, versions, prev)
		if err != nil {
			slog.Warn("не удалось построить индекс домена", "user_id", session.UserID, "error", err)
			return nil, err
		}
		warnDangling(idx)
		return idx, nil
	}
}

// RefreshCameras — точечное перечитывание пачки камер и хранилищ для live.Options.Refresh
// (план «Большой домен», 3.3; БД-4): записи SharedKV, свежие объекты и сверка наблюдателя тем же
// порядком, что BuildIndex, поэтому версия точечного пути совпадает с версией пересборки.
// Сеанс — системный аккаунт наблюдателя.
func RefreshCameras(source index.CameraSource, versions *unitver.Store) func(context.Context, ngp.Session, *index.Index, index.RefreshRequest) (index.Refresh, error) {
	kv, _ := source.(unitver.KV)
	if versions == nil {
		kv = nil
	}
	return func(ctx context.Context, session ngp.Session, idx *index.Index, req index.RefreshRequest) (index.Refresh, error) {
		return index.ReadRefresh(ngp.WithToken(ctx, session.Token), source, kv, versions, idx, req)
	}
}

// Index возвращает общий индекс поколения стенда, суженный фильтром видимости сеанса.
func (s *cachedIndexSource) Index(ctx context.Context, session ngp.Session) (*index.Index, error) {
	key := index.Key{Generation: standGeneration(ctx)}
	if s.startup != nil && !s.startup.isReady() && s.cache.Current(key) == nil {
		// До первой готовности запрос индекс не строит и не ждёт (план «Большой домен», 3.6).
		s.warm(key, session)
		return nil, s.startup.notReady()
	}
	var idx *index.Index
	err := s.asSystem(ctx, session, func(ctx context.Context, builder ngp.Session) error {
		var err error
		idx, err = s.cache.Get(ctx, key, func(ctx context.Context) (*index.Index, error) {
			return s.build(ctx, builder, s.cache.Current(key))
		})
		if err == nil && s.live != nil {
			s.live.Ensure(key, builder)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if s.visibility == nil {
		return idx, nil
	}
	scope, err := s.visibility.For(ctx, session)
	if err != nil {
		return nil, err
	}
	return idx.ForScope(scope), nil
}

// asSystem вызывает fn с сеансом системного аккаунта, а без него — с сеансом запроса.
func (s *cachedIndexSource) asSystem(ctx context.Context, session ngp.Session, fn func(context.Context, ngp.Session) error) error {
	if s.system == nil {
		return fn(ctx, session)
	}
	// Контекст запроса уже несёт токен пользователя; системный Do добавил бы второй, и NGP отклонил бы
	// вызов (UNAUTHORIZED). Метаданные сбрасываются, адрес клиента (G1) возвращается, как в DoAs.
	ctx = ngp.WithOrigin(metadata.NewOutgoingContext(ctx, metadata.MD{}), ngp.Origin(ctx))
	return s.system.Do(ctx, fn)
}

// Rebuild перестраивает общий индекс поколения запроса системным сеансом и подставляет итог в кэш
// (ФВ-7). build получает общий индекс ключа, а не суженный previous. Сеанс запроса индекс не строит:
// его токен видит не весь домен, и общий кэш сузился бы до прав пользователя для всех. Ключа нет
// в кэше — итог пересборки и index.ErrGone.
func (s *cachedIndexSource) Rebuild(ctx context.Context, session ngp.Session, previous *index.Index,
	build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error) {
	key := index.Key{Generation: standGeneration(ctx)}
	shared := s.cache.Current(key)
	if shared == nil {
		shared = previous.Shared()
	}
	var built *index.Index
	if err := s.asSystem(ctx, session, func(ctx context.Context, _ ngp.Session) error {
		var err error
		built, err = build(ctx, shared)
		return err
	}); err != nil {
		return nil, nil, err
	}
	old, updated, err = s.cache.Update(key, func(*index.Index) *index.Index { return built })
	if err != nil {
		return shared, built, err
	}
	return old, updated, nil
}

// Update подставляет итог записи пользователя в общий индекс (план 1.1, раздел 3.1): писатель не ждёт
// события NGP. Индекса ключа ещё нет — index.ErrGone.
func (s *cachedIndexSource) Update(ctx context.Context, session ngp.Session, fn func(*index.Index) *index.Index) (old, updated *index.Index, err error) {
	key := index.Key{Generation: standGeneration(ctx)}
	return s.cache.Update(key, fn)
}

// Edit — точечная правка общего индекса (index.Cache.Edit): правка во время пересборки наблюдателя
// повторяется на построенном индексе и не делает пересборку устаревшей (план «Большой домен», БД-4).
func (s *cachedIndexSource) Edit(ctx context.Context, fn index.EditFunc) (old, updated *index.Index, err error) {
	key := index.Key{Generation: standGeneration(ctx)}
	old, updated, _, err = s.cache.Edit(key, fn)
	return old, updated, err
}

func warnDangling(idx *index.Index) {
	dangling := idx.Dangling()
	if len(dangling) == 0 {
		return
	}
	count := min(len(dangling), 5)
	uids := make([]string, 0, count)
	for _, item := range dangling[:count] {
		uids = append(uids, item.NGPUID+" -> "+item.Target)
	}
	slog.Warn("в индексе домена есть оборванные ссылки", "count", len(dangling), "uids", uids)
}

// WarmIndex строит индекс до первого запроса пользователя. Источник с построением при старте
// (StartupOptions) только запускает фоновое построение и не ждёт его.
func WarmIndex(ctx context.Context, source IndexSource, sessions Sessions) error {
	return sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
		if w, ok := source.(interface {
			Warm(context.Context, ngp.Session) error
		}); ok {
			return w.Warm(ctx, session)
		}
		_, err := source.Index(ctx, session)
		return err
	})
}

type unavailableIndexSource struct{}

func (unavailableIndexSource) Index(context.Context, ngp.Session) (*index.Index, error) {
	return nil, problem.New(503, problem.CodeUpstreamUnavailable, "источник индекса не настроен")
}

func indexSourceOrUnavailable(source IndexSource) IndexSource {
	if source == nil {
		return unavailableIndexSource{}
	}
	return source
}

// sharedStream — адресат разницы общего индекса: все потоки SSE, каждый со своим фильтром
// видимости (sse.HubOptions.VisibleOf). Индекс один на поколение стенда, поэтому итог записи
// пользователя видят и другие пользователи (план «Большой домен», 3.5).
const sharedStream = ""
