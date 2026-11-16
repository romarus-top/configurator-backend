package httpapi

import (
	"context"
	"log/slog"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

type cachedIndexSource struct {
	cache *index.Cache
	build func(context.Context, ngp.Session, *index.Index) (*index.Index, error)
	live  LiveIndex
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
// versions — версии камер и детекторов из SharedKV (BuildIndex).
func NewLiveIndexSource(cache *index.Cache, source index.SnapshotSource, versions *unitver.Store, live LiveIndex) IndexSource {
	return &cachedIndexSource{cache: cache, build: BuildIndex(source, versions), live: live}
}

// BuildIndex читает снимок домена от имени сеанса и строит индекс, перенося из prev
// то, чего снимок не знает (index.Rebuild).
//
// versions != nil и source умеет SharedKV (unitver.KV) — версии камер и детекторов берутся из записей SharedKV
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

func (s *cachedIndexSource) Index(ctx context.Context, session ngp.Session) (*index.Index, error) {
	key := index.Key{UserID: session.UserID, Generation: standGeneration(ctx)}
	idx, err := s.cache.Get(ctx, key, func(ctx context.Context) (*index.Index, error) {
		return s.build(ctx, session, s.cache.Current(key))
	})
	if err == nil && s.live != nil {
		s.live.Ensure(key, session)
	}
	return idx, err
}

// Update подставляет итог записи в индекс пользователя (план 1.1, раздел 3.1): писатель не ждёт события
// NGP. Индекса ключа ещё нет — index.ErrGone.
func (s *cachedIndexSource) Update(ctx context.Context, session ngp.Session, fn func(*index.Index) *index.Index) (old, updated *index.Index, err error) {
	key := index.Key{UserID: session.UserID, Generation: standGeneration(ctx)}
	return s.cache.Update(key, fn)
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

// WarmIndex строит индекс учётки З-1 до первого запроса пользователя.
func WarmIndex(ctx context.Context, source IndexSource, sessions Sessions) error {
	return sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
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
