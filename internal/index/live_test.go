package index

import (
	"context"
	"errors"
	"testing"
	"time"
)

// B4: пересборка переносит из прежнего индекса состояние, которого снимок не знает,
// и кэш итога домена (docs/plans/0.3-передача.md, находки волны 2).
func TestRebuildCarriesUnknownStatusAndSummary(t *testing.T) {
	first := testSnapshot()
	first.Cameras[0].Activated = true
	prev := buildTestIndex(t, first)
	prev = prev.WithStatus(testCameraUID, Status{Link: "offline"})
	now := time.Date(2026, 11, 15, 12, 5, 0, 0, time.UTC)
	before := prev.DomainSummary(testDomainUID, now)

	next := testSnapshot()
	next.Cameras[0].Activated = false // NGP: «состояния ещё нет»
	idx, err := Rebuild(next, prev)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTestEntry(t, idx, testCameraUID).Status.Link; got != "offline" {
		t.Errorf("связь камеры после пересборки = %q, ожидали offline из прежнего индекса", got)
	}
	if got := idx.DomainSummary(testDomainUID, now.Add(time.Minute)); got != before {
		t.Errorf("итог домена в том же круге = %+v, ожидали прежний %+v", got, before)
	}

	// Известное снимку состояние побеждает прежнее.
	next.Cameras[0].Activated = true
	idx, err = Rebuild(next, prev)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTestEntry(t, idx, testCameraUID).Status.Link; got != "online" {
		t.Errorf("связь камеры = %q, ожидали online из снимка", got)
	}

	// Без прежнего индекса Rebuild — то же, что Build.
	idx, err = Rebuild(next, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTestEntry(t, idx, testCameraUID).Status.Link; got != "online" {
		t.Errorf("связь камеры без прежнего индекса = %q", got)
	}
}

func TestByNGP(t *testing.T) {
	idx := buildTestIndex(t, testSnapshot())
	entry, ok := idx.ByNGP(testCameraUID)
	if !ok || entry.Kind != "camera" {
		t.Fatalf("ByNGP(камера) = %+v, %v", entry, ok)
	}
	updated := idx.WithStatus(entry.UID, Status{Link: "offline"})
	if got, _ := updated.ByNGP(testCameraUID); got.Status.Link != "offline" {
		t.Errorf("ByNGP после WithStatus: link = %q", got.Status.Link)
	}
	if _, ok := idx.ByNGP("нет-такого"); ok {
		t.Error("ByNGP нашёл несуществующий uid")
	}
}

func liveTestCache(t *testing.T) (*Cache, *cacheTestClock, Key, *Index) {
	t.Helper()
	clock := newCacheTestClock()
	cache := newTestCache(t, clock)
	key := Key{UserID: "user", Generation: 1}
	idx := buildTestIndex(t, testSnapshot())
	got, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) { return idx, nil })
	if err != nil || got != idx {
		t.Fatalf("первое построение: %v", err)
	}
	return cache, clock, key, idx
}

// Пока подписка здорова, индекс не устаревает по сроку (план 0.3, раздел 3.3).
func TestCacheLiveSkipsTTL(t *testing.T) {
	cache, clock, key, idx := liveTestCache(t)
	cache.SetLive(key, true)
	clock.Advance(cacheHardTTL + time.Minute)
	got, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) {
		t.Error("живой индекс перестраивается по сроку")
		return nil, errors.New("не ждали")
	})
	if err != nil || got != idx {
		t.Fatalf("Get живого индекса = %p, %v", got, err)
	}

	// Подписка упала: срок считается от момента падения, а не от последней пересборки.
	cache.SetLive(key, false)
	got, err = cache.Get(context.Background(), key, func(context.Context) (*Index, error) {
		t.Error("индекс перестроен сразу после выхода из живого режима")
		return nil, errors.New("не ждали")
	})
	if err != nil || got != idx {
		t.Fatalf("Get после выхода из живого режима = %p, %v", got, err)
	}
}

func TestCacheRefreshAndUpdate(t *testing.T) {
	cache, _, key, idx := liveTestCache(t)
	if cache.Current(key) != idx {
		t.Fatal("Current не вернул индекс ключа")
	}

	next := buildTestIndex(t, testSnapshot())
	old, got, err := cache.Refresh(context.Background(), key, func(_ context.Context, prev *Index) (*Index, error) {
		if prev != idx {
			t.Error("Refresh передал не текущий индекс")
		}
		return next, nil
	})
	if err != nil || old != idx || got != next || cache.Current(key) != next {
		t.Fatalf("Refresh = %p, %p, %v", old, got, err)
	}

	old, got, err = cache.Update(key, func(i *Index) *Index { return i.WithStatus(testCameraUID, Status{Link: "offline"}) })
	if err != nil || old != next || got == next || cache.Current(key) != got {
		t.Fatalf("Update = %p, %p, %v", old, got, err)
	}

	cache.Reset()
	if _, _, err := cache.Refresh(context.Background(), key, func(context.Context, *Index) (*Index, error) { return next, nil }); !errors.Is(err, ErrGone) {
		t.Errorf("Refresh удалённого ключа: %v, ожидали ErrGone", err)
	}
	if _, _, err := cache.Update(key, func(i *Index) *Index { return i }); !errors.Is(err, ErrGone) {
		t.Errorf("Update удалённого ключа: %v, ожидали ErrGone", err)
	}
	if cache.Current(key) != nil {
		t.Error("Current удалённого ключа не nil")
	}
}

// Построение по сроку, начатое до Refresh, не затирает более новый индекс.
func TestCacheStaleBuildDoesNotOverwriteRefresh(t *testing.T) {
	cache, clock, key, _ := liveTestCache(t)
	clock.Advance(cacheSoftTTL + time.Second)
	release := make(chan struct{})
	started := make(chan struct{})
	stale := &Index{}
	if _, err := cache.Get(context.Background(), key, func(context.Context) (*Index, error) {
		close(started)
		<-release
		return stale, nil
	}); err != nil {
		t.Fatal(err)
	}
	waitCacheSignal(t, started, "построение по сроку не началось")

	fresh := buildTestIndex(t, testSnapshot())
	if _, _, err := cache.Refresh(context.Background(), key, func(context.Context, *Index) (*Index, error) { return fresh, nil }); err != nil {
		t.Fatal(err)
	}
	close(release)
	deadline := time.Now().Add(time.Second)
	for {
		cache.mu.Lock()
		done := cache.entries[key].build == nil
		cache.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("построение по сроку не завершилось")
		}
		time.Sleep(time.Millisecond)
	}
	if cache.Current(key) != fresh {
		t.Error("устаревшее построение затёрло индекс Refresh")
	}
}
