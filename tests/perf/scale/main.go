package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"net"
	"os"
	"runtime"
	"sort"
	"time"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

type measurement struct {
	name  string
	value string
	unit  string
}

func main() {
	cameras := flag.Int("cameras", 250000, "число камер")
	nodes := flag.Int("nodes", 2500, "число узлов")
	flag.Parse()
	if *cameras <= 0 || *nodes <= 0 || *nodes > *cameras {
		fmt.Fprintln(os.Stderr, "нужны положительные числа камер и узлов, узлов не больше камер")
		os.Exit(2)
	}
	if err := runScale(*cameras, *nodes); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runScale(cameras, nodes int) error {
	fmt.Printf("Форма: %d камер, %d узлов, 250 папок, 2 потока на камеру, 1 хранилище и том на узел, детектор у каждой десятой камеры; без связи 10%% камер и 1%% узлов.\n\n", cameras, nodes)
	fixture, direct := generateDataset(cameras, nodes)
	snapshot := direct
	loadTime, loadErr := loadThroughNGP(fixture)
	results := make([]measurement, 0, 7)
	if loadErr != nil {
		fmt.Printf("загрузка через NGP: %v\n\n", loadErr)
	} else {
		snapshot = loadTime.snapshot
		results = append(results, measurement{"Загрузка снимка через поддельный NGP", formatDuration(loadTime.elapsed), "с"})
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	base, err := index.Build(snapshot)
	if err != nil {
		return fmt.Errorf("Build: %w", err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(base)
	heapDelta := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	results = append(results, measurement{"Память одного индекса (HeapAlloc)", fmt.Sprintf("%.1f", float64(heapDelta)/(1024*1024)), "МиБ"})

	results = append(results, measurement{"Build, медиана 5", formatDuration(medianDuration(5, func() time.Duration {
		start := time.Now()
		idx, err := index.Build(snapshot)
		if err != nil {
			panic(err)
		}
		elapsed := time.Since(start)
		runtime.KeepAlive(idx)
		return elapsed
	})), "с"})
	results = append(results, measurement{"Rebuild, медиана 5", formatDuration(medianDuration(5, func() time.Duration {
		start := time.Now()
		idx, err := index.Rebuild(snapshot, base)
		if err != nil {
			panic(err)
		}
		elapsed := time.Since(start)
		runtime.KeepAlive(idx)
		return elapsed
	})), "с"})

	changed := snapshot
	changed.Cameras = append([]index.Camera(nil), snapshot.Cameras...)
	changed.Cameras[0].Name += " (изменена)"
	changedIndex, err := index.Rebuild(changed, base)
	if err != nil {
		return fmt.Errorf("Rebuild с правкой: %w", err)
	}
	results = append(results, measurement{"Diff двух индексов с одной правкой, медиана 5", formatDuration(medianDuration(5, func() time.Duration {
		start := time.Now()
		changes := index.Diff(base, changedIndex)
		elapsed := time.Since(start)
		if len(changes) == 0 {
			panic("Diff не нашёл правку")
		}
		return elapsed
	})), "с"})

	rng := rand.New(rand.NewSource(1))
	results = append(results, measurement{"Событие связи: WithStatus + Diff, медиана 100", formatMilliseconds(medianDuration(100, func() time.Duration {
		camera := snapshot.Cameras[rng.Intn(len(snapshot.Cameras))]
		uid := extid.FromNGP(camera.AccessPoint)
		entry, err := base.Get(uid)
		if err != nil {
			panic(err)
		}
		link := "offline"
		if entry.Status.Link == "offline" {
			link = "online"
		}
		start := time.Now()
		updated := base.WithStatus(uid, index.Status{Link: link})
		changes := index.Diff(base, updated)
		elapsed := time.Since(start)
		if len(changes) == 0 {
			panic("событие связи не породило Diff")
		}
		runtime.KeepAlive(updated)
		return elapsed
	})), "мс"})

	// Unit.hasChildren страницы GET /units: до первого видимого ребёнка в каждой из четырёх
	// раскладок (план 1.3а, Р-1). Страница серверов — худший случай: у узла тысячи камер.
	for _, page := range []struct {
		name   string
		filter index.Filter
	}{
		{"Unit.hasChildren страницы GET /units (1000 объектов), медиана 20", index.Filter{}},
		{"Unit.hasChildren страницы GET /units?kind=camera (1000), медиана 20", index.Filter{Kinds: []string{"camera"}}},
		{"Unit.hasChildren страницы GET /units?kind=server (все узлы), медиана 20", index.Filter{Kinds: []string{"server"}}},
	} {
		listed, err := base.List(page.filter, "", 1000)
		if err != nil {
			return fmt.Errorf("List: %w", err)
		}
		results = append(results, measurement{page.name, formatMilliseconds(medianDuration(20, func() time.Duration {
			start := time.Now()
			found := 0
			for _, item := range listed.Items {
				for _, layout := range kinds.Default().Layouts() {
					if base.HasVisibleChild(layout, item.Entry.UID) {
						found++
						break
					}
				}
			}
			elapsed := time.Since(start)
			runtime.KeepAlive(found)
			return elapsed
		})), "мс"})
	}

	fmt.Println("| Замер | Значение | Единицы |")
	fmt.Println("| --- | ---: | --- |")
	for _, result := range results {
		fmt.Printf("| %s | %s | %s |\n", result.name, result.value, result.unit)
	}
	return nil
}

type loadResult struct {
	snapshot index.Snapshot
	elapsed  time.Duration
}

func loadThroughNGP(fixture []byte) (loadResult, error) {
	store, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		return loadResult{}, err
	}
	server := fakengp.New(fakengp.Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		return loadResult{}, err
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	defer stop()
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dialBuf(ctx, "bufnet") }))
	if err != nil {
		return loadResult{}, err
	}
	defer conn.Close()
	session, err := conn.Authenticate(context.Background(), "root", "secret")
	if err != nil {
		return loadResult{}, err
	}
	start := time.Now()
	snapshot, err := index.Load(ngp.WithToken(context.Background(), session.Token), conn)
	return loadResult{snapshot: snapshot, elapsed: time.Since(start)}, err
}

func medianDuration(repeats int, measure func() time.Duration) time.Duration {
	values := make([]time.Duration, repeats)
	for n := range values {
		values[n] = measure()
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return values[len(values)/2]
}

func formatDuration(value time.Duration) string {
	return fmt.Sprintf("%.3f", value.Seconds())
}

func formatMilliseconds(value time.Duration) string {
	return fmt.Sprintf("%.3f", float64(value)/float64(time.Millisecond))
}
