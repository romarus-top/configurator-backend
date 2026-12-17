package index

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/problem"
)

type cacheTestClock struct {
	nanoseconds atomic.Int64
}

func newCacheTestClock() *cacheTestClock {
	c := &cacheTestClock{}
	c.nanoseconds.Store(time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC).UnixNano())
	return c
}

func (c *cacheTestClock) Now() time.Time {
	return time.Unix(0, c.nanoseconds.Load()).UTC()
}

func (c *cacheTestClock) Advance(d time.Duration) {
	c.nanoseconds.Add(int64(d))
}

type cacheTestResult struct {
	index *Index
	err   error
}

func newTestCache(t *testing.T, clock *cacheTestClock) *Cache {
	t.Helper()
	c := NewCache(clock.Now)
	t.Cleanup(c.Close)
	return c
}

func getCacheAsync(c *Cache, ctx context.Context, key Key, build func(context.Context) (*Index, error)) <-chan cacheTestResult {
	result := make(chan cacheTestResult, 1)
	go func() {
		idx, err := c.Get(ctx, key, build)
		result <- cacheTestResult{index: idx, err: err}
	}()
	return result
}

func waitCacheResult(t *testing.T, result <-chan cacheTestResult) cacheTestResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-time.After(time.Second):
		t.Fatal("запрос к кэшу не завершился за 1 с")
		return cacheTestResult{}
	}
}

func waitCacheSignal(t *testing.T, signal <-chan struct{}, message string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(time.Second):
		t.Fatal(message)
	}
}

func TestCacheConcurrentFirstRequestsBuildOnce(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	want := &Index{}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	build := func(ctx context.Context) (*Index, error) {
		if calls.Add(1) != 1 {
			return nil, errors.New("параллельные запросы запустили лишнее построение")
		}
		deadline, ok := ctx.Deadline()
		remaining := time.Until(deadline)
		if !ok || remaining > DefaultBuildBudget || remaining < DefaultBuildBudget-2*time.Second {
			return nil, fmt.Errorf("бюджет построения = %v, ожидали %v", remaining, DefaultBuildBudget)
		}
		close(started)
		select {
		case <-release:
			return want, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	const requests = 100
	start := make(chan struct{})
	results := make(chan cacheTestResult, requests)
	var ready sync.WaitGroup
	ready.Add(requests)
	for range requests {
		go func() {
			ready.Done()
			<-start
			idx, err := cache.Get(context.Background(), key, build)
			results <- cacheTestResult{index: idx, err: err}
		}()
	}
	ready.Wait()
	close(start)
	waitCacheSignal(t, started, "первое построение не началось")
	time.Sleep(20 * time.Millisecond)
	close(release)

	for range requests {
		got := waitCacheResult(t, results)
		if got.err != nil {
			t.Fatalf("Get() error = %v", got.err)
		}
		if got.index != want {
			t.Fatalf("Get() index = %p, want %p", got.index, want)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("построений = %d, ожидали 1", got)
	}
}

// БД-7: SetBuildBudget задаёт срок построения вместо прежних 10 с.
func TestCacheSetBuildBudget(t *testing.T) {
	cache := newTestCache(t, newCacheTestClock())
	cache.SetBuildBudget(3 * time.Minute)
	var remaining time.Duration
	_, err := cache.Get(context.Background(), Key{Generation: 1}, func(ctx context.Context) (*Index, error) {
		deadline, _ := ctx.Deadline()
		remaining = time.Until(deadline)
		return &Index{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if remaining > 3*time.Minute || remaining < 3*time.Minute-2*time.Second {
		t.Fatalf("срок построения = %v, ожидали 3 мин", remaining)
	}
}

func TestCacheServesStaleAndRefreshesOnce(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	first := &Index{}
	second := &Index{}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	build := func(ctx context.Context) (*Index, error) {
		switch calls.Add(1) {
		case 1:
			return first, nil
		case 2:
			close(started)
			select {
			case <-release:
				return second, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
			return nil, errors.New("запущено лишнее фоновое перестроение")
		}
	}

	got, err := cache.Get(t.Context(), key, build)
	if err != nil || got != first {
		t.Fatalf("первый Get() = (%p, %v), ожидали (%p, nil)", got, err, first)
	}
	clock.Advance(59 * time.Second)
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != first {
		t.Fatalf("Get() на 59 с = (%p, %v), ожидали (%p, nil)", got, err, first)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("построений на 59 с = %d, ожидали 1", got)
	}

	clock.Advance(2 * time.Second)
	stale := waitCacheResult(t, getCacheAsync(cache, t.Context(), key, build))
	if stale.err != nil || stale.index != first {
		t.Fatalf("Get() на 61 с = (%p, %v), ожидали старый индекс (%p, nil)", stale.index, stale.err, first)
	}
	waitCacheSignal(t, started, "фоновое перестроение не началось")
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != first {
		t.Fatalf("повторный Get() во время перестроения = (%p, %v), ожидали (%p, nil)", got, err, first)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("построений во время фонового перестроения = %d, ожидали 2", got)
	}

	close(release)
	deadline := time.Now().Add(time.Second)
	for {
		got, err = cache.Get(t.Context(), key, build)
		if err != nil {
			t.Fatalf("Get() после перестроения error = %v", err)
		}
		if got == second {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("после перестроения Get() index = %p, ожидали %p", got, second)
		}
		runtime.Gosched()
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("итого построений = %d, ожидали 2", got)
	}
}

func TestCacheHardExpiryUnavailable(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	old := &Index{}
	buildErr := errors.New("источник недоступен")
	refreshCalled := make(chan struct{})
	var calls atomic.Int32
	var once sync.Once
	build := func(context.Context) (*Index, error) {
		if calls.Add(1) == 1 {
			return old, nil
		}
		once.Do(func() { close(refreshCalled) })
		return nil, buildErr
	}

	got, err := cache.Get(t.Context(), key, build)
	if err != nil || got != old {
		t.Fatalf("первый Get() = (%p, %v), ожидали (%p, nil)", got, err, old)
	}
	clock.Advance(61 * time.Second)
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != old {
		t.Fatalf("Get() при устаревании = (%p, %v), ожидали (%p, nil)", got, err, old)
	}
	waitCacheSignal(t, refreshCalled, "перестроение с ошибкой не вызвано")

	clock.Advance(9*time.Minute - 2*time.Second)
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != old {
		t.Fatalf("Get() на 9 мин 59 с = (%p, %v), ожидали (%p, nil)", got, err, old)
	}
	clock.Advance(2 * time.Second)
	got, err = cache.Get(t.Context(), key, build)
	if got != nil {
		t.Errorf("Get() после жёсткого срока index = %p, ожидали nil", got)
	}
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("Get() после жёсткого срока error = %v, ожидали *problem.Problem", err)
	}
	if p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
		t.Errorf("Problem = (%d, %s), ожидали (503, UPSTREAM_UNAVAILABLE)", p.Status, p.Code)
	}
}

func TestCacheEvictsLeastRecent(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	indexes := make([]*Index, 9)
	keys := make([]Key, 9)
	for i := range 8 {
		indexes[i] = &Index{}
		keys[i] = Key{Generation: uint64(i + 1)}
		got, err := cache.Get(t.Context(), keys[i], func(context.Context) (*Index, error) {
			return indexes[i], nil
		})
		if err != nil || got != indexes[i] {
			t.Fatalf("Get(%v) = (%p, %v), ожидали (%p, nil)", keys[i], got, err, indexes[i])
		}
	}

	got, err := cache.Get(t.Context(), keys[0], func(context.Context) (*Index, error) {
		return nil, errors.New("свежий ключ не должен перестраиваться")
	})
	if err != nil || got != indexes[0] {
		t.Fatalf("повторный Get(keys[0]) = (%p, %v)", got, err)
	}
	indexes[8] = &Index{}
	keys[8] = Key{Generation: 9}
	got, err = cache.Get(t.Context(), keys[8], func(context.Context) (*Index, error) {
		return indexes[8], nil
	})
	if err != nil || got != indexes[8] {
		t.Fatalf("Get(user-8) = (%p, %v)", got, err)
	}

	for i := range 9 {
		if i == 1 {
			continue
		}
		got, err := cache.Get(t.Context(), keys[i], func(context.Context) (*Index, error) {
			return nil, fmt.Errorf("ключ %v не должен быть вытеснен", keys[i])
		})
		if err != nil || got != indexes[i] {
			t.Errorf("Get(%v) после вытеснения = (%p, %v), ожидали (%p, nil)", keys[i], got, err, indexes[i])
		}
	}
	replacement := &Index{}
	got, err = cache.Get(t.Context(), keys[1], func(context.Context) (*Index, error) {
		return replacement, nil
	})
	if err != nil || got != replacement {
		t.Errorf("Get() вытесненного ключа = (%p, %v), ожидали новое построение (%p, nil)", got, err, replacement)
	}
}

func TestCacheBuildErrorNotCached(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	buildErr := errors.New("временная ошибка")
	want := &Index{}
	var calls atomic.Int32
	build := func(context.Context) (*Index, error) {
		switch calls.Add(1) {
		case 1:
			return nil, buildErr
		case 2:
			return want, nil
		default:
			return nil, errors.New("успешный индекс должен был остаться в кэше")
		}
	}

	got, err := cache.Get(t.Context(), key, build)
	if got != nil || !errors.Is(err, buildErr) {
		t.Fatalf("первый Get() = (%p, %v), ожидали (nil, buildErr)", got, err)
	}
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != want {
		t.Fatalf("второй Get() = (%p, %v), ожидали (%p, nil)", got, err, want)
	}
	got, err = cache.Get(t.Context(), key, build)
	if err != nil || got != want {
		t.Fatalf("третий Get() = (%p, %v), ожидали (%p, nil)", got, err, want)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("построений = %d, ожидали 2", got)
	}
}

func TestCacheWaiterCancelDoesNotCancelBuild(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	want := &Index{}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	build := func(ctx context.Context) (*Index, error) {
		calls.Add(1)
		close(started)
		select {
		case <-release:
			return want, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	firstResult := getCacheAsync(cache, context.Background(), key, build)
	waitCacheSignal(t, started, "построение не началось")
	waiterContext, cancelWaiter := context.WithCancel(context.Background())
	secondResult := getCacheAsync(cache, waiterContext, key, build)
	cancelWaiter()
	second := waitCacheResult(t, secondResult)
	if !errors.Is(second.err, context.Canceled) {
		t.Fatalf("отменённый ожидающий Get() error = %v, ожидали context.Canceled", second.err)
	}
	close(release)
	first := waitCacheResult(t, firstResult)
	if first.err != nil || first.index != want {
		t.Fatalf("первый Get() после отмены другого ожидающего = (%p, %v), ожидали (%p, nil)", first.index, first.err, want)
	}
	got, err := cache.Get(t.Context(), key, build)
	if err != nil || got != want {
		t.Fatalf("Get() после построения = (%p, %v), ожидали (%p, nil)", got, err, want)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("построений = %d, ожидали 1", got)
	}
}

func TestCacheInvalidateAndReset(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	firstKey := Key{Generation: 1}
	secondKey := Key{Generation: 2}
	first := &Index{}
	second := &Index{}
	for key, idx := range map[Key]*Index{firstKey: first, secondKey: second} {
		got, err := cache.Get(t.Context(), key, func(context.Context) (*Index, error) { return idx, nil })
		if err != nil || got != idx {
			t.Fatalf("Get(%v) = (%p, %v), ожидали (%p, nil)", key, got, err, idx)
		}
	}

	cache.Invalidate(firstKey)
	firstReplacement := &Index{}
	got, err := cache.Get(t.Context(), firstKey, func(context.Context) (*Index, error) {
		return firstReplacement, nil
	})
	if err != nil || got != firstReplacement {
		t.Fatalf("Get() после Invalidate = (%p, %v), ожидали (%p, nil)", got, err, firstReplacement)
	}
	got, err = cache.Get(t.Context(), secondKey, func(context.Context) (*Index, error) {
		return nil, errors.New("Invalidate сбросил другой ключ")
	})
	if err != nil || got != second {
		t.Fatalf("другой ключ после Invalidate = (%p, %v), ожидали (%p, nil)", got, err, second)
	}

	cache.Reset()
	for key, old := range map[Key]*Index{firstKey: firstReplacement, secondKey: second} {
		replacement := &Index{}
		got, err := cache.Get(t.Context(), key, func(context.Context) (*Index, error) { return replacement, nil })
		if err != nil || got != replacement || got == old {
			t.Errorf("Get(%v) после Reset = (%p, %v), ожидали новый индекс %p", key, got, err, replacement)
		}
	}
}

func TestCacheCloseCancelsBuild(t *testing.T) {
	clock := newCacheTestClock()
	cache := NewCache(clock.Now)
	t.Cleanup(cache.Close)
	started := make(chan struct{})
	exited := make(chan struct{})
	build := func(ctx context.Context) (*Index, error) {
		close(started)
		<-ctx.Done()
		close(exited)
		return nil, ctx.Err()
	}
	result := getCacheAsync(cache, context.Background(), Key{}, build)
	waitCacheSignal(t, started, "построение не началось")

	cache.Close()
	waitCacheSignal(t, exited, "построение пережило Close")
	got := waitCacheResult(t, result)
	if !errors.Is(got.err, context.Canceled) {
		t.Errorf("Get() после Close error = %v, ожидали context.Canceled", got.err)
	}
	cache.Close()
}

func TestCacheResetDuringFailedFirstBuild(t *testing.T) {
	tests := []struct {
		name  string
		reset func(*Cache, Key)
	}{
		{name: "Invalidate", reset: func(c *Cache, key Key) { c.Invalidate(key) }},
		{name: "Reset", reset: func(c *Cache, key Key) { c.Reset() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clock := newCacheTestClock()
			cache := newTestCache(t, clock)
			key := Key{Generation: 1}
			oldStarted := make(chan struct{})
			oldRelease := make(chan struct{})
			newStarted := make(chan struct{})
			newRelease := make(chan struct{})
			oldErr := errors.New("старое построение не удалось")
			want := &Index{}
			var calls atomic.Int32
			build := func(ctx context.Context) (*Index, error) {
				switch calls.Add(1) {
				case 1:
					close(oldStarted)
					select {
					case <-oldRelease:
						return nil, oldErr
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				case 2:
					close(newStarted)
					select {
					case <-newRelease:
						return want, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				default:
					return nil, errors.New("индекс после сброса не сохранился в кэше")
				}
			}

			oldResult := getCacheAsync(cache, context.Background(), key, build)
			waitCacheSignal(t, oldStarted, "старое построение не началось")
			tt.reset(cache, key)
			newResult := getCacheAsync(cache, context.Background(), key, build)
			waitCacheSignal(t, newStarted, "новое построение после сброса не началось")
			close(oldRelease)
			old := waitCacheResult(t, oldResult)
			if !errors.Is(old.err, oldErr) {
				t.Fatalf("старое построение error = %v, ожидали oldErr", old.err)
			}
			close(newRelease)
			newBuilt := waitCacheResult(t, newResult)
			if newBuilt.err != nil || newBuilt.index != want {
				t.Fatalf("новое построение = (%p, %v), ожидали (%p, nil)", newBuilt.index, newBuilt.err, want)
			}

			got, err := cache.Get(t.Context(), key, build)
			if err != nil || got != want {
				t.Fatalf("Get() после завершения нового построения = (%p, %v), ожидали (%p, nil)", got, err, want)
			}
			if got := calls.Load(); got != 2 {
				t.Errorf("построений = %d, ожидали 2", got)
			}
		})
	}
}

func TestCacheHardExpiryWaitsForHealthyRebuild(t *testing.T) {
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{Generation: 1}
	first, second := &Index{}, &Index{}
	var calls atomic.Int32
	build := func(context.Context) (*Index, error) {
		if calls.Add(1) == 1 {
			return first, nil
		}
		return second, nil
	}
	if got, err := cache.Get(t.Context(), key, build); err != nil || got != first {
		t.Fatalf("первый Get() = (%p, %v), ожидали (%p, nil)", got, err, first)
	}
	// Пользователь вернулся через 11 минут простоя: NGP здоров, ответ — новый индекс, а не 503.
	clock.Advance(11 * time.Minute)
	got, err := cache.Get(t.Context(), key, build)
	if err != nil || got != second {
		t.Fatalf("Get() после простоя = (%p, %v), ожидали новый индекс (%p, nil)", got, err, second)
	}
}

// ФВ-7: фильтр видимости берёт индекс без контекста запроса — самого нового поколения стенда.
func TestCacheLatest(t *testing.T) {
	cache := NewCache(time.Now)
	defer cache.Close()
	if got := cache.Latest(); got != nil {
		t.Fatalf("пустой кэш: %p", got)
	}
	old, fresh := &Index{}, &Index{}
	for key, idx := range map[Key]*Index{{Generation: 1}: old, {Generation: 2}: fresh} {
		idx := idx
		if _, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) { return idx, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if got := cache.Latest(); got != fresh {
		t.Fatalf("Latest = %p, ожидали индекс поколения 2 %p", got, fresh)
	}
	// Запрос старого поколения после нового не делает его новейшим.
	if _, err := cache.Get(context.Background(), Key{Generation: 1}, func(context.Context) (*Index, error) { return old, nil }); err != nil {
		t.Fatal(err)
	}
	if got := cache.Latest(); got != fresh {
		t.Fatalf("после чтения поколения 1 Latest = %p", got)
	}
}
