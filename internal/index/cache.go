package index

import (
	"context"
	"sync"
	"time"

	"github.com/romarus-top/configurator-backend/internal/problem"
)

// Пределы — ADR-005, раздел «Устаревание до событий 0.3».
const (
	cacheSoftTTL     = 60 * time.Second
	cacheHardTTL     = 10 * time.Minute
	cacheBuildBudget = 10 * time.Second
	cacheMaxEntries  = 8
)

// Key отделяет индексы пользователей и поколений стенда.
type Key struct {
	UserID     string
	Generation uint64
}

// Cache хранит неизменяемые индексы и объединяет их построение по ключу.
type Cache struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[Key]*cacheEntry
	used    uint64
	ctx     context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	closed  bool
}

type cacheEntry struct {
	index    *Index
	builtAt  time.Time
	lastUsed uint64
	build    *cacheBuild
}

type cacheBuild struct {
	done  chan struct{}
	index *Index
	err   error
}

// NewCache создаёт кэш с часами now. Close обязателен для остановки построений.
func NewCache(now func() time.Time) *Cache {
	ctx, cancel := context.WithCancel(context.Background())
	return &Cache{
		now:     now,
		entries: make(map[Key]*cacheEntry),
		ctx:     ctx,
		cancel:  cancel,
	}
}

// Get возвращает индекс из кэша или ждёт одно общее первое построение.
// После мягкого срока старый индекс возвращается сразу, а build запускается в фоне.
// После жёсткого срока Get ждёт перестроения и возвращает 503 UPSTREAM_UNAVAILABLE,
// только если оно не удалось.
// У закрытого кэша Get возвращает context.Canceled.
func (c *Cache) Get(ctx context.Context, key Key, build func(context.Context) (*Index, error)) (*Index, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, context.Canceled
	}
	now := c.now()
	entry, ok := c.entries[key]
	if !ok {
		entry = &cacheEntry{}
		c.entries[key] = entry
		c.touchLocked(entry)
		c.evictLocked()
	} else {
		c.touchLocked(entry)
	}

	stale := false
	if entry.index != nil {
		age := now.Sub(entry.builtAt)
		if age >= cacheSoftTTL && entry.build == nil {
			c.startBuildLocked(key, entry, build)
		}
		if age < cacheHardTTL {
			idx := entry.index
			c.mu.Unlock()
			return idx, nil
		}
		// Старше жёсткого срока индекс не отдаётся: запрос ждёт перестроения, как первый.
		// 503 — только если и оно не удалось (ADR-005, «Устаревание»).
		stale = true
	}

	if entry.build == nil {
		c.startBuildLocked(key, entry, build)
	}
	call := entry.build
	c.mu.Unlock()

	select {
	case <-call.done:
		if call.err != nil {
			if stale {
				return nil, problem.New(503, problem.CodeUpstreamUnavailable, "индекс устарел, а NGP не дал построить новый")
			}
			return nil, call.err
		}
		return call.index, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Invalidate удаляет один ключ. Уже запущенное построение не возвращает его в кэш.
func (c *Cache) Invalidate(key Key) {
	c.mu.Lock()
	delete(c.entries, key)
	c.mu.Unlock()
}

// Reset удаляет все ключи. Уже запущенные построения не возвращают их в кэш.
func (c *Cache) Reset() {
	c.mu.Lock()
	clear(c.entries)
	c.mu.Unlock()
}

// Close отменяет построения и ждёт их завершения. Повторный вызов безопасен.
func (c *Cache) Close() {
	c.mu.Lock()
	c.closed = true
	c.cancel()
	c.mu.Unlock()
	c.wg.Wait()
}

func (c *Cache) touchLocked(entry *cacheEntry) {
	c.used++
	entry.lastUsed = c.used
}

func (c *Cache) evictLocked() {
	if len(c.entries) <= cacheMaxEntries {
		return
	}
	var oldestKey Key
	oldestUse := ^uint64(0)
	for key, entry := range c.entries {
		if entry.lastUsed < oldestUse {
			oldestKey = key
			oldestUse = entry.lastUsed
		}
	}
	delete(c.entries, oldestKey)
}

func (c *Cache) startBuildLocked(key Key, entry *cacheEntry, build func(context.Context) (*Index, error)) {
	call := &cacheBuild{done: make(chan struct{})}
	entry.build = call
	ctx, cancel := context.WithTimeout(c.ctx, cacheBuildBudget)
	c.wg.Add(1)
	go c.runBuild(ctx, cancel, key, entry, call, build)
}

func (c *Cache) runBuild(ctx context.Context, cancel context.CancelFunc, key Key, entry *cacheEntry, call *cacheBuild, build func(context.Context) (*Index, error)) {
	defer c.wg.Done()
	defer cancel()
	idx, err := build(ctx)

	c.mu.Lock()
	if c.entries[key] == entry {
		entry.build = nil
		switch {
		case err != nil && entry.index == nil:
			delete(c.entries, key)
		case err == nil && !c.closed:
			entry.index = idx
			entry.builtAt = c.now()
		}
	}
	call.index = idx
	call.err = err
	close(call.done)
	c.mu.Unlock()
}
