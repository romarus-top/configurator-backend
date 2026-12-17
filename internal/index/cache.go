package index

import (
	"context"
	"errors"
	"sync"
	"time"

	"configurator-backend/internal/problem"
)

// Пределы — ADR-005, раздел «Устаревание до событий 0.3».
const (
	cacheSoftTTL    = 60 * time.Second
	cacheHardTTL    = 10 * time.Minute
	cacheMaxEntries = 8
)

// DefaultBuildBudget — срок одного построения индекса по умолчанию. Был 10 с (ADR-005), но домен
// 250 000 камер грузится 147 с и строится 10 с (план «Большой домен», 3.6): построение при старте
// получает минуты. Бакенд задаёт срок явно (SetBuildBudget, CONFIGURATOR_INDEX_BUILD_BUDGET).
const DefaultBuildBudget = 10 * time.Minute

// ErrGone — ключа нет в кэше: его вытеснили или сбросили. Живой индекс (B4) по нему останавливается.
var ErrGone = errors.New("индекса нет в кэше")

// ErrStaleBuild — индекс ключа сменился, пока Refresh строил новый: результат отброшен, нужна новая пересборка.
var ErrStaleBuild = errors.New("индекс сменился за время пересборки")

// Key отделяет индексы поколений стенда. Индекс один на поколение: его строит системный аккаунт,
// а видимость пользователя накладывает (*Index).For (план «Большой домен», раздел 3.5).
type Key struct {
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
	budget  time.Duration
	// changed закрывается и заменяется на каждой записи индекса любого ключа, сбросе и Close:
	// по нему просыпаются ожидающие Await (ADR-024, план С-ADR-024, раздел 2.2).
	changed chan struct{}
}

type cacheEntry struct {
	index    *Index
	builtAt  time.Time
	lastUsed uint64
	build    *cacheBuild
	// live — индекс держит подписка на события (B4): сроки ADR-005 не действуют.
	live bool
	// seq растёт с каждой записью индекса; построение по сроку, начатое при другом seq, не записывается.
	seq uint64
	// refreshing — сколько Refresh ключа идёт сейчас; пока их больше нуля, Edit пишет правки в journal.
	refreshing int
	journal    []journalEdit
}

// journalEdit — правка Edit, записанная во время Refresh: seq — номер записи индекса после неё.
type journalEdit struct {
	seq uint64
	fn  EditFunc
}

// EditFunc — точечная правка индекса для Edit: новый индекс и его изменения. Ошибка — индекс не меняется.
type EditFunc func(*Index) (*Index, []Change, error)

type cacheBuild struct {
	done  chan struct{}
	index *Index
	err   error
	seq   uint64
}

// NewCache создаёт кэш с часами now. Close обязателен для остановки построений.
func NewCache(now func() time.Time) *Cache {
	ctx, cancel := context.WithCancel(context.Background())
	return &Cache{
		now:     now,
		entries: make(map[Key]*cacheEntry),
		ctx:     ctx,
		cancel:  cancel,
		budget:  DefaultBuildBudget,
		changed: make(chan struct{}),
	}
}

// SetBuildBudget задаёт срок одного построения; budget <= 0 — DefaultBuildBudget.
// Действует на построения, запущенные после вызова.
func (c *Cache) SetBuildBudget(budget time.Duration) {
	if budget <= 0 {
		budget = DefaultBuildBudget
	}
	c.mu.Lock()
	c.budget = budget
	c.mu.Unlock()
}

// Done закрывается вместе с кэшем (Close): по нему останавливаются фоновые повторы построения.
func (c *Cache) Done() <-chan struct{} { return c.ctx.Done() }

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
	if entry.index != nil && entry.live {
		idx := entry.index
		c.mu.Unlock()
		return idx, nil
	}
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

// SetLive включает и выключает живой режим ключа (план 0.3, раздел 3.3). Пока он включён, индекс
// не устаревает по сроку: его обновляют Refresh и Update. При выключении срок считается от этого момента:
// до него индекс держала подписка. Неизвестный ключ пропускается.
func (c *Cache) SetLive(key Key, live bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || entry.live == live {
		return
	}
	entry.live = live
	if !live && entry.index != nil {
		entry.builtAt = c.now()
	}
}

// Current возвращает текущий индекс ключа без построения; nil — индекса нет.
func (c *Cache) Current(key Key) *Index {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.entries[key]; ok {
		return entry.index
	}
	return nil
}

// Latest возвращает индекс самого нового поколения стенда без построения; nil — индексов нет.
// Им пользуется фильтр видимости (ФВ-7): у его фоновых чтений и сигналов нет контекста запроса,
// а поколение растёт с каждым сбросом стенда. Вне стенда поколение одно — 0.
func (c *Cache) Latest() *Index {
	c.mu.Lock()
	defer c.mu.Unlock()
	var (
		latest *Index
		gen    uint64
	)
	for key, entry := range c.entries {
		if entry.index != nil && (latest == nil || key.Generation > gen) {
			latest, gen = entry.index, key.Generation
		}
	}
	return latest
}

// Refresh строит индекс ключа сейчас и записывает его. build получает текущий индекс (для Rebuild).
// Возвращает индекс до записи и новый — их разница уходит в поток. Ключа нет или у него ещё нет
// индекса — ErrGone: живой индекс не создаёт ключи сам.
//
// Точечные правки Edit, сделанные за время построения, Refresh применяет заново к построенному
// индексу: пересборка большого домена идёт минуты, а события и записи за это время не останавливаются
// (план «Большой домен», БД-4). Индекс сменился иначе (Update писателя, другое построение) —
// ErrStaleBuild: результат построен по старым данным и не записывается (план 1.1, раздел 3.1).
func (c *Cache) Refresh(ctx context.Context, key Key, build func(context.Context, *Index) (*Index, error)) (old, updated *Index, err error) {
	c.mu.Lock()
	entry, ok := c.entries[key]
	if !ok || entry.index == nil {
		c.mu.Unlock()
		return nil, nil, ErrGone
	}
	prev, seq := entry.index, entry.seq
	entry.refreshing++
	c.mu.Unlock()

	idx, err := build(ctx, prev)

	c.mu.Lock()
	defer c.mu.Unlock()
	edits := entry.endRefresh(seq)
	if err != nil {
		return nil, nil, err
	}
	if c.entries[key] != entry || entry.index == nil || c.closed {
		return nil, nil, ErrGone
	}
	if entry.seq != seq+uint64(len(edits)) {
		return nil, nil, ErrStaleBuild
	}
	idx = idx.Shared()
	for _, edit := range edits {
		// Правка, которая не легла на свежий индекс, пропускается: объект теперь такой, каким
		// его прочла пересборка, а расхождение поймает сверка наблюдателя.
		if next, _, err := edit.fn(idx); err == nil && next != nil {
			idx = next.Shared()
		}
	}
	old = entry.index
	entry.index = idx
	entry.builtAt = c.now()
	entry.seq++
	c.notifyLocked()
	return old, idx, nil
}

// endRefresh снимает отметку Refresh, начатого при seq, и отдаёт правки Edit после seq.
// Вызывается под c.mu.
func (e *cacheEntry) endRefresh(seq uint64) []journalEdit {
	var edits []journalEdit
	for _, edit := range e.journal {
		if edit.seq > seq {
			edits = append(edits, edit)
		}
	}
	e.refreshing--
	if e.refreshing == 0 {
		e.journal = nil
	}
	return edits
}

// Edit — точечная правка индекса ключа (Patch, ApplyStatus, WithVersions) под замком кэша.
// В отличие от Update, пока идёт Refresh этого ключа, кэш запоминает fn и применяет её заново
// к построенному индексу, поэтому правка не теряется и не делает пересборку устаревшей.
// fn — быстрая, без RPC, и годится для повторного вызова на другом индексе из другой горутины:
// она не пишет в переменные снаружи, а отдаёт изменения результатом (changes — первого вызова).
// Замену индекса целиком делай через Update: её повтор откатил бы пересборку.
func (c *Cache) Edit(key Key, fn EditFunc) (old, updated *Index, changes []Change, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || entry.index == nil || c.closed {
		return nil, nil, nil, ErrGone
	}
	old = entry.index
	next, changes, err := fn(old)
	if err != nil {
		return old, old, nil, err
	}
	if next == nil || next == old {
		return old, old, changes, nil
	}
	entry.index = next.Shared()
	entry.builtAt = c.now()
	entry.seq++
	c.notifyLocked()
	if entry.refreshing > 0 {
		entry.journal = append(entry.journal, journalEdit{seq: entry.seq, fn: fn})
	}
	return old, entry.index, changes, nil
}

// Update заменяет индекс ключа на fn(текущий) под замком кэша. fn должна быть быстрой и без RPC.
func (c *Cache) Update(key Key, fn func(*Index) *Index) (old, updated *Index, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok || entry.index == nil || c.closed {
		return nil, nil, ErrGone
	}
	old = entry.index
	updated = fn(old).Shared()
	if updated != old {
		entry.index = updated
		entry.builtAt = c.now()
		entry.seq++
		c.notifyLocked()
	}
	return old, updated, nil
}

// Invalidate удаляет один ключ. Уже запущенное построение не возвращает его в кэш.
func (c *Cache) Invalidate(key Key) {
	c.mu.Lock()
	delete(c.entries, key)
	c.notifyLocked()
	c.mu.Unlock()
}

// Reset удаляет все ключи. Уже запущенные построения не возвращают их в кэш.
func (c *Cache) Reset() {
	c.mu.Lock()
	clear(c.entries)
	c.notifyLocked()
	c.mu.Unlock()
}

// Close отменяет построения и ждёт их завершения. Повторный вызов безопасен.
func (c *Cache) Close() {
	c.mu.Lock()
	c.closed = true
	c.cancel()
	c.notifyLocked()
	c.mu.Unlock()
	c.wg.Wait()
}

// Await ждёт записи индекса ключа, пока have не скажет «есть» или не выйдет max, и возвращает
// последний индекс ключа в любом случае (nil — индекса нет). Записи не ждёт, если have уже
// согласен, max <= 0, отменён ctx или кэш закрыт. Построение Await не запускает: индекс строит Get.
//
// Ожидание идёт по кэшу, а не по наблюдателю событий: наблюдатель не знает о событиях, которых NGP
// ещё не прислал, а появление нужных объектов в индексе — ровно то, что нужно проверке записи
// (план С-ADR-024, раздел 3). have вызывается без замка кэша и должна быть быстрой.
func (c *Cache) Await(ctx context.Context, key Key, have func(*Index) bool, max time.Duration) *Index {
	idx, changed, closed := c.awaitState(key)
	if closed || max <= 0 || (idx != nil && have(idx)) {
		return idx
	}
	timer := time.NewTimer(max)
	defer timer.Stop()
	for {
		select {
		case <-changed:
		case <-timer.C:
			idx, _, _ = c.awaitState(key)
			return idx
		case <-ctx.Done():
			idx, _, _ = c.awaitState(key)
			return idx
		}
		idx, changed, closed = c.awaitState(key)
		if closed || (idx != nil && have(idx)) {
			return idx
		}
	}
}

// awaitState — текущий индекс ключа, канал следующей записи и признак закрытого кэша.
func (c *Cache) awaitState(key Key) (*Index, <-chan struct{}, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var idx *Index
	if entry, ok := c.entries[key]; ok {
		idx = entry.index
	}
	return idx, c.changed, c.closed
}

// notifyLocked будит ожидающих Await. Вызывается под c.mu.
func (c *Cache) notifyLocked() {
	close(c.changed)
	c.changed = make(chan struct{})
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
	call := &cacheBuild{done: make(chan struct{}), seq: entry.seq}
	entry.build = call
	ctx, cancel := context.WithTimeout(c.ctx, c.budget)
	c.wg.Add(1)
	go c.runBuild(ctx, cancel, key, entry, call, build)
}

func (c *Cache) runBuild(ctx context.Context, cancel context.CancelFunc, key Key, entry *cacheEntry, call *cacheBuild, build func(context.Context) (*Index, error)) {
	defer c.wg.Done()
	defer cancel()
	idx, err := build(ctx)
	idx = idx.Shared()

	c.mu.Lock()
	if c.entries[key] == entry {
		entry.build = nil
		switch {
		case err != nil && entry.index == nil:
			delete(c.entries, key)
		case err == nil && !c.closed && entry.seq == call.seq:
			entry.index = idx
			entry.builtAt = c.now()
			entry.seq++
			c.notifyLocked()
		}
	}
	call.index = idx
	call.err = err
	close(call.done)
	c.mu.Unlock()
}
