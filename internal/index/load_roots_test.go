package index

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type slowRoots struct {
	inFlight, peak atomic.Int32
	mu             sync.Mutex
	calls          map[string]int
}

func (s *slowRoots) CachedRoots(_ context.Context, node string) ([]ngp.Disk, error) {
	now := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		peak := s.peak.Load()
		if now <= peak || s.peak.CompareAndSwap(peak, now) {
			break
		}
	}
	s.mu.Lock()
	s.calls[node]++
	s.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	if node == "Node7" {
		return nil, errors.New("узел не ответил")
	}
	return []ngp.Disk{{Path: "/mnt/" + node, Type: DiskDirectory}}, nil
}

// ADR-005, правка Т1и: корни узлов читаются параллельно, не больше rootsParallel вызовов сразу;
// ошибка одного узла не мешает остальным, выпавший и нераспределённый узлы не читаются.
func TestLoadNodeDisksParallel(t *testing.T) {
	src := &slowRoots{calls: map[string]int{}}
	var nodes []Node
	for i := range 40 {
		nodes = append(nodes, Node{UID: "hosts/Node" + strconv.Itoa(i), Allocated: true})
	}
	nodes = append(nodes, Node{UID: "hosts/Free", Allocated: false})
	missing := map[string]bool{"hosts/Node39": true}

	start := time.Now()
	loadNodeDisks(context.Background(), src, nodes, missing)
	elapsed := time.Since(start)

	if peak := src.peak.Load(); peak > rootsParallel || peak < 2 {
		t.Fatalf("одновременно вызовов %d, ждали от 2 до %d", peak, rootsParallel)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("39 узлов по 20 мс читались %v — не параллельно", elapsed)
	}
	if len(src.calls) != 39 || src.calls["Node39"] != 0 || src.calls["Free"] != 0 {
		t.Fatalf("вызовы = %v", src.calls)
	}
	for i, node := range nodes[:39] {
		want := 1
		if i == 7 {
			want = 0
		}
		if len(node.Disks) != want {
			t.Errorf("%s: disks = %v", node.UID, node.Disks)
		}
	}
}
