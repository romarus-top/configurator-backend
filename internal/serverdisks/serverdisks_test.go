package serverdisks

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFreeBytesWithinDisk(t *testing.T) {
	disk := Disk{SizeBytes: 900}
	volumes := []VolumeQuota{{SizeBytes: 200, UsedBytes: 50}, {SizeBytes: 100, UsedBytes: 100}}
	if got := Free(disk, 1000, volumes); got != 850 {
		t.Fatalf("Free = %d, ожидали 850", got)
	}
	if got := Free(Disk{SizeBytes: 100}, 1000, nil); got != 100 {
		t.Fatalf("верхняя граница = %d, ожидали 100", got)
	}
	if got := Free(Disk{SizeBytes: 100}, 10, []VolumeQuota{{SizeBytes: 50}}); got != 0 {
		t.Fatalf("нижняя граница = %d, ожидали 0", got)
	}
}

func TestFreeBytesPartitionZero(t *testing.T) {
	if got := Free(Disk{SizeBytes: 1000, Partition: true}, 900, nil); got != 0 {
		t.Fatalf("раздел целиком = %d, ожидали 0", got)
	}
}

func TestFreeBytesSparseBlockQuota(t *testing.T) {
	const gib = 1 << 30
	got := Free(Disk{SizeBytes: 2 * gib}, gib, []VolumeQuota{{SizeBytes: 512 << 20, UsedBytes: 4 << 20}})
	if want := uint64(gib - 508<<20); got != want {
		t.Fatalf("Free = %d, ожидали %d", got, want)
	}
}

func TestFreeBytesStorageUnavailableFullQuota(t *testing.T) {
	got := Free(Disk{SizeBytes: 1000}, 800, []VolumeQuota{{SizeBytes: 300, UsedBytes: 0}})
	if got != 500 {
		t.Fatalf("Free = %d, ожидали вычет полной квоты: 500", got)
	}
}

type fakeSpace struct {
	calls int
	free  uint64
	total uint64
	err   error
}

func (f *fakeSpace) GetSpace(context.Context, string, string) (uint64, uint64, error) {
	f.calls++
	return f.free, f.total, f.err
}

func TestFreeBytesNoSpaceSourceOmitted(t *testing.T) {
	source := &fakeSpace{err: errors.New("GetSpace недоступен")}
	cache := NewCache(source)
	if _, _, err := cache.Get(context.Background(), "Node1", "/mnt/disk"); err == nil {
		t.Fatal("ошибка GetSpace потеряна: HTTP не сможет опустить freeBytes")
	}
}

func TestSpaceCacheTTLAndInvalidate(t *testing.T) {
	source := &fakeSpace{free: 700, total: 1000}
	cache := NewCache(source)
	now := time.Unix(100, 0)
	cache.now = func() time.Time { return now }
	ctx := context.Background()
	for range 2 {
		free, total, err := cache.Get(ctx, "Node1", "/mnt/disk")
		if err != nil || free != 700 || total != 1000 {
			t.Fatalf("Get = %d/%d, %v", free, total, err)
		}
	}
	if source.calls != 1 {
		t.Fatalf("до TTL вызовов %d, ожидали 1", source.calls)
	}
	now = now.Add(5 * time.Second)
	_, _, _ = cache.Get(ctx, "Node1", "/mnt/disk")
	if source.calls != 2 {
		t.Fatalf("после TTL вызовов %d, ожидали 2", source.calls)
	}
	cache.Invalidate("Node1")
	_, _, _ = cache.Get(ctx, "Node1", "/mnt/disk")
	if source.calls != 3 {
		t.Fatalf("после Invalidate вызовов %d, ожидали 3", source.calls)
	}
}

func TestSpaceCacheErrorNotCached(t *testing.T) {
	source := &fakeSpace{err: errors.New("временная ошибка")}
	cache := NewCache(source)
	ctx := context.Background()
	_, _, _ = cache.Get(ctx, "Node1", "/mnt/disk")
	source.err = nil
	source.free = 42
	free, _, err := cache.Get(ctx, "Node1", "/mnt/disk")
	if err != nil || free != 42 || source.calls != 2 {
		t.Fatalf("повтор после ошибки: free=%d calls=%d err=%v", free, source.calls, err)
	}
}
