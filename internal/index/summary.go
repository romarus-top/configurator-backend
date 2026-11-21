package index

import (
	"sync"
	"time"
)

const summaryRound = 20 * time.Minute

type summaryCache struct {
	mu      sync.Mutex
	domains map[string]cachedSummary
}

type cachedSummary struct {
	round int64
	value Summary
}

func newSummaryCache() *summaryCache {
	return &summaryCache{domains: make(map[string]cachedSummary)}
}

// Summary — итог связи камер домена за один круг наблюдения.
type Summary struct {
	Total   int
	Offline int
	Silent  int
	Unread  int
	At      time.Time
}

// DomainSummary считает включённые камеры домена. Круг выровнен по часам: At — начало круга
// floor(now / 20 мин), поэтому два экземпляра на одних данных отдают один итог (план 0.3, раздел 3.6).
// Кэш живёт в Index и переходит в копии WithStatus и в индекс Rebuild.
// Состояние unknown не входит
// ни в offline, ни в online: до первого события связь ещё неизвестна
// (docs/plans/0.3-списки-и-поток.md:118-120).
func (i *Index) DomainSummary(domainID string, now time.Time) Summary {
	round := now.Unix() / int64(summaryRound/time.Second)
	cache := i.summary
	if i.visible != nil {
		cache = i.visibleSummary
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cached, ok := cache.domains[domainID]; ok && cached.round == round {
		return cached.value
	}

	summary := Summary{At: time.Unix(round*int64(summaryRound/time.Second), 0).UTC()}
	for entry := range i.kindAll("camera") {
		if entry.DomainID != domainID || !i.sees(entry.UID) {
			continue
		}
		if enabled, ok := entry.Properties["enabled"].(bool); ok && !enabled {
			continue
		}
		summary.Total++
		if entry.Status.Link == "offline" {
			summary.Offline++
		}
	}
	cache.domains[domainID] = cachedSummary{round: round, value: summary}
	return summary
}
