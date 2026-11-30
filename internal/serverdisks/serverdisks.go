// Пакет serverdisks вычисляет свободное место дисков сервера по ADR-025.
package serverdisks

import (
	"context"
	"sync"
	"time"
)

// Disk — ограничения ответа для одного диска. Partition означает том на всём блочном устройстве.
type Disk struct {
	SizeBytes uint64
	Partition bool
}

// VolumeQuota — логическая квота тома и физически занятое место из GetVolumesState.
type VolumeQuota struct {
	SizeBytes uint64
	UsedBytes uint64
}

// Free вычитает из физического остатка ещё не занятую часть каждой квоты.
func Free(disk Disk, physical uint64, volumes []VolumeQuota) uint64 {
	if disk.Partition {
		return 0
	}
	free := physical
	for _, volume := range volumes {
		unallocated := uint64(0)
		if volume.SizeBytes > volume.UsedBytes {
			unallocated = volume.SizeBytes - volume.UsedBytes
		}
		if unallocated >= free {
			return 0
		}
		free -= unallocated
	}
	if free > disk.SizeBytes {
		return disk.SizeBytes
	}
	return free
}

// SpaceSource — источник физического места; *ngp.Conn подходит.
type SpaceSource interface {
	GetSpace(ctx context.Context, node, path string) (free, total uint64, err error)
}

const spaceTTL = 5 * time.Second

type spaceKey struct {
	node, path string
}

type spaceValue struct {
	free, total uint64
	at          time.Time
}

// Cache кэширует успешный GetSpace на пару «узел, путь» на 5 секунд.
type Cache struct {
	source SpaceSource
	now    func() time.Time
	mu     sync.Mutex
	items  map[spaceKey]spaceValue
}

func NewCache(source SpaceSource) *Cache {
	return &Cache{source: source, now: time.Now, items: map[spaceKey]spaceValue{}}
}

func (c *Cache) Get(ctx context.Context, node, path string) (free, total uint64, err error) {
	key := spaceKey{node: node, path: path}
	now := c.now()
	c.mu.Lock()
	item, ok := c.items[key]
	c.mu.Unlock()
	if ok && now.Sub(item.at) < spaceTTL {
		return item.free, item.total, nil
	}
	free, total, err = c.source.GetSpace(ctx, node, path)
	if err != nil {
		return 0, 0, err
	}
	c.mu.Lock()
	c.items[key] = spaceValue{free: free, total: total, at: now}
	c.mu.Unlock()
	return free, total, nil
}

// Invalidate сбрасывает все пути узла после собственной записи тома.
func (c *Cache) Invalidate(node string) {
	c.mu.Lock()
	for key := range c.items {
		if key.node == node {
			delete(c.items, key)
		}
	}
	c.mu.Unlock()
}
