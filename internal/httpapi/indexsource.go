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
	ngp   index.SnapshotSource
}

// NewIndexSource связывает кэш индексов с загрузчиком снимков NGP.
func NewIndexSource(cache *index.Cache, source index.SnapshotSource) IndexSource {
	return &cachedIndexSource{cache: cache, ngp: source}
}

func (s *cachedIndexSource) Index(ctx context.Context, session ngp.Session) (*index.Index, error) {
	return s.cache.Get(ctx, index.Key{UserID: session.UserID, Generation: standGeneration(ctx)}, func(ctx context.Context) (*index.Index, error) {
		snapshot, err := index.Load(ngp.WithToken(ctx, session.Token), s.ngp)
		if err == nil {
			var idx *index.Index
			idx, err = index.Build(snapshot)
			if err == nil {
				warnDangling(idx)
				return idx, nil
			}
		}
		slog.Warn("не удалось построить индекс домена", "user_id", session.UserID, "error", err)
		return nil, err
	})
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
