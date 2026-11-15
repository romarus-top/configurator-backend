package httpapi

import (
	"context"
	"log/slog"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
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
	return NewLiveIndexSource(cache, source, nil)
}

// NewLiveIndexSource — как NewIndexSource, и после каждого чтения индекса просит live держать
// его ключ живым (B4, план 0.3, раздел 3.3). live == nil — индекс живёт по сроку (ADR-005).
func NewLiveIndexSource(cache *index.Cache, source index.SnapshotSource, live LiveIndex) IndexSource {
	return &cachedIndexSource{cache: cache, build: BuildIndex(source), live: live}
}

// BuildIndex читает снимок домена от имени сеанса и строит индекс, перенося из prev
// то, чего снимок не знает (index.Rebuild).
func BuildIndex(source index.SnapshotSource) func(context.Context, ngp.Session, *index.Index) (*index.Index, error) {
	return func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error) {
		snapshot, err := index.Load(ngp.WithToken(ctx, session.Token), source)
		if err == nil {
			var idx *index.Index
			idx, err = index.Rebuild(snapshot, prev)
			if err == nil {
				warnDangling(idx)
				return idx, nil
			}
		}
		slog.Warn("не удалось построить индекс домена", "user_id", session.UserID, "error", err)
		return nil, err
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
