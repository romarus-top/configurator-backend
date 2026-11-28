package index

import (
	"context"
	"sync"
	"testing"
	"time"
)

// seedCache кладёт в кэш первый индекс ключа и возвращает его.
func seedCache(t *testing.T, cache *Cache, key Key) *Index {
	t.Helper()
	first := &Index{}
	got, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) { return first, nil })
	if err != nil || got != first {
		t.Fatalf("Get = %p, %v; want %p", got, err, first)
	}
	return first
}

type awaitResult struct {
	index   *Index
	elapsed time.Duration
}

func awaitAsync(cache *Cache, ctx context.Context, key Key, have func(*Index) bool, max time.Duration) <-chan awaitResult {
	result := make(chan awaitResult, 1)
	go func() {
		start := time.Now()
		idx := cache.Await(ctx, key, have, max)
		result <- awaitResult{index: idx, elapsed: time.Since(start)}
	}()
	return result
}

func waitAwait(t *testing.T, result <-chan awaitResult) awaitResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("Await не вернулся за 2 с")
		return awaitResult{}
	}
}

func TestCacheAwaitReturnsAtOnceWhenHave(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	first := seedCache(t, cache, key)
	got := waitAwait(t, awaitAsync(cache, context.Background(), key, func(*Index) bool { return true }, time.Minute))
	if got.index != first {
		t.Fatalf("Await = %p, want %p", got.index, first)
	}
}

func TestCacheAwaitWakesOnEveryWrite(t *testing.T) {
	writes := map[string]func(*Cache, Key, *Index){
		"Update": func(c *Cache, key Key, next *Index) {
			if _, _, err := c.Update(key, func(*Index) *Index { return next }); err != nil {
				panic(err)
			}
		},
		"Edit": func(c *Cache, key Key, next *Index) {
			if _, _, _, err := c.Edit(key, func(*Index) (*Index, []Change, error) { return next, nil, nil }); err != nil {
				panic(err)
			}
		},
		"Refresh": func(c *Cache, key Key, next *Index) {
			if _, _, err := c.Refresh(context.Background(), key, func(context.Context, *Index) (*Index, error) { return next, nil }); err != nil {
				panic(err)
			}
		},
	}
	for name, write := range writes {
		t.Run(name, func(t *testing.T) {
			cache := newTestCache(t, newCacheTestClock())
			key := Key{Generation: 1}
			seedCache(t, cache, key)
			want := &Index{}
			var mu sync.Mutex
			var seen *Index
			// Ожидающий узнаёт свой индекс по признаку, а не по указателю: кэш хранит Shared-копию.
			marker := map[*Index]bool{}
			have := func(idx *Index) bool {
				mu.Lock()
				defer mu.Unlock()
				seen = idx
				return marker[idx]
			}
			result := awaitAsync(cache, context.Background(), key, have, time.Minute)
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			marker[want] = true
			mu.Unlock()
			write(cache, key, want)
			got := waitAwait(t, result)
			if got.index != want {
				t.Fatalf("Await = %p, want %p (последний виденный %p)", got.index, want, seen)
			}
		})
	}
}

func TestCacheAwaitKeepsWaitingUntilHave(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	seedCache(t, cache, key)
	second, third := &Index{}, &Index{}
	result := awaitAsync(cache, context.Background(), key, func(idx *Index) bool { return idx == third }, time.Minute)
	time.Sleep(20 * time.Millisecond)
	cache.Update(key, func(*Index) *Index { return second })
	select {
	case got := <-result:
		t.Fatalf("Await вернулся на чужой записи: %p", got.index)
	case <-time.After(30 * time.Millisecond):
	}
	cache.Update(key, func(*Index) *Index { return third })
	if got := waitAwait(t, result); got.index != third {
		t.Fatalf("Await = %p, want %p", got.index, third)
	}
}

func TestCacheAwaitTimesOutWithLastIndex(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	seedCache(t, cache, key)
	second := &Index{}
	result := awaitAsync(cache, context.Background(), key, func(*Index) bool { return false }, 100*time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	cache.Update(key, func(*Index) *Index { return second })
	got := waitAwait(t, result)
	if got.index != second {
		t.Fatalf("Await = %p, want последний индекс %p", got.index, second)
	}
	if got.elapsed < 100*time.Millisecond {
		t.Fatalf("Await вернулся через %v, раньше срока 100 мс", got.elapsed)
	}
}

func TestCacheAwaitZeroMaxDoesNotWait(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	first := seedCache(t, cache, key)
	got := waitAwait(t, awaitAsync(cache, context.Background(), key, func(*Index) bool { return false }, 0))
	if got.index != first || got.elapsed > 50*time.Millisecond {
		t.Fatalf("Await = %p за %v, want %p сразу", got.index, got.elapsed, first)
	}
}

func TestCacheAwaitStopsOnContext(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	first := seedCache(t, cache, key)
	ctx, cancel := context.WithCancel(context.Background())
	result := awaitAsync(cache, ctx, key, func(*Index) bool { return false }, time.Minute)
	time.Sleep(20 * time.Millisecond)
	cancel()
	if got := waitAwait(t, result); got.index != first {
		t.Fatalf("Await = %p, want %p", got.index, first)
	}
}

func TestCacheAwaitStopsOnClose(t *testing.T) {
	cache := NewCache(newCacheTestClock().Now)
	key := Key{Generation: 1}
	seedCache(t, cache, key)
	result := awaitAsync(cache, context.Background(), key, func(*Index) bool { return false }, time.Minute)
	time.Sleep(20 * time.Millisecond)
	cache.Close()
	waitAwait(t, result)
}

func TestCacheAwaitUnknownKeyReturnsNil(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	got := waitAwait(t, awaitAsync(cache, context.Background(), Key{Generation: 7}, func(*Index) bool { return false }, 30*time.Millisecond))
	if got.index != nil {
		t.Fatalf("Await = %p, want nil", got.index)
	}
}

func TestCacheAwaitConcurrent(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	key := Key{Generation: 1}
	seedCache(t, cache, key)
	target := &Index{}
	var wg sync.WaitGroup
	results := make([]<-chan awaitResult, 16)
	for n := range results {
		results[n] = awaitAsync(cache, context.Background(), key, func(idx *Index) bool { return idx == target }, time.Minute)
	}
	wg.Add(4)
	for range 4 {
		go func() {
			defer wg.Done()
			for range 50 {
				cache.Edit(key, func(*Index) (*Index, []Change, error) { return &Index{}, nil, nil })
			}
		}()
	}
	wg.Wait()
	cache.Update(key, func(*Index) *Index { return target })
	for _, result := range results {
		if got := waitAwait(t, result); got.index != target {
			t.Fatalf("Await = %p, want %p", got.index, target)
		}
	}
}
