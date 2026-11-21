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

const slowPathLimit = 30 * time.Second

type measurement struct {
	name   string
	value  string
	unit   string
	target string
	result string
}

type scaleOptions struct {
	load  bool
	users int
}

type limitedResult struct {
	value     string
	elapsed   time.Duration
	completed int
	total     int
}

func main() {
	cameras := flag.Int("cameras", 250000, "число камер")
	nodes := flag.Int("nodes", 2500, "число узлов")
	load := flag.Bool("load", false, "загружать снимок через поддельный NGP")
	users := flag.Int("users", 2, "число пользователей в замере кэша")
	flag.Parse()
	if *cameras <= 0 || *nodes <= 0 || *nodes > *cameras || *users <= 0 {
		fmt.Fprintln(os.Stderr, "нужны положительные числа камер, узлов и пользователей, узлов не больше камер")
		os.Exit(2)
	}
	if err := runScale(*cameras, *nodes, scaleOptions{load: *load, users: *users}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runScale(cameras, nodes int, options scaleOptions) error {
	fmt.Printf("Форма: %d камер, %d узлов, 250 папок, 2 потока на камеру, 1 хранилище и том на узел, детектор у каждой десятой камеры; без связи 10%% камер и 1%% узлов.\n\n", cameras, nodes)
	fixture, snapshot := generateDataset(cameras, nodes)
	results := make([]measurement, 0, 16)
	if options.load {
		start := time.Now()
		loaded, loadErr := loadThroughNGP(fixture)
		if loadErr != nil {
			results = append(results,
				failedMeasurement("Загрузка снимка через поддельный NGP с пределом 4 МиБ", loadErr, "проходит; время — замер"),
				failedMeasurement("Время до готовности после старта", loadErr, "замер; 503 за ≤ 50 мс — БД-7"))
		} else {
			snapshot = loaded.snapshot
			results = append(results, durationMeasurement("Загрузка снимка через поддельный NGP с пределом 4 МиБ", loaded.elapsed, "проходит; время — замер", 0))
			base, err := index.Build(snapshot)
			if err != nil {
				return fmt.Errorf("Build после Load: %w", err)
			}
			runtime.KeepAlive(base)
			results = append(results, durationMeasurement("Время до готовности после старта", time.Since(start), "замер; 503 за ≤ 50 мс — БД-7", 0))
		}
		printMeasurements(results)
		return nil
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
	heapMiB := float64(heapDelta) / (1024 * 1024)
	results = append(results, numberMeasurement("Память одного индекса (HeapAlloc)", heapMiB, "МиБ", "≤ 1 500 МиБ", heapMiB <= 1500))

	results = append(results, durationMeasurement("Build, медиана 5", medianDuration(5, func() time.Duration {
		start := time.Now()
		idx, err := index.Build(snapshot)
		if err != nil {
			panic(err)
		}
		elapsed := time.Since(start)
		runtime.KeepAlive(idx)
		return elapsed
	}), "замер", 0))
	results = append(results, durationMeasurement("Rebuild, медиана 5", medianDuration(5, func() time.Duration {
		start := time.Now()
		idx, err := index.Rebuild(snapshot, base)
		if err != nil {
			panic(err)
		}
		elapsed := time.Since(start)
		runtime.KeepAlive(idx)
		return elapsed
	}), "≤ 10 с", 10*time.Second))

	changed := snapshot
	changed.Cameras = append([]index.Camera(nil), snapshot.Cameras...)
	changed.Cameras[0].Name += " (изменена)"
	changedIndex, err := index.Rebuild(changed, base)
	if err != nil {
		return fmt.Errorf("Rebuild с правкой: %w", err)
	}
	results = append(results, durationMeasurement("Diff двух индексов с одной правкой, медиана 5", medianDuration(5, func() time.Duration {
		start := time.Now()
		changes := index.Diff(base, changedIndex)
		elapsed := time.Since(start)
		if len(changes) == 0 {
			panic("Diff не нашёл правку")
		}
		return elapsed
	}), "замер", 0))

	rng := rand.New(rand.NewSource(1))
	results = append(results, limitedDurationMeasurement("Событие связи: ApplyStatus, медиана 100", limitedMedian(100, slowPathLimit, func() time.Duration {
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
		updated, changes := base.ApplyStatus([]index.StatusUpdate{{UID: uid, Status: index.Status{Link: link}}})
		elapsed := time.Since(start)
		if len(changes) == 0 {
			panic("событие связи не породило изменение")
		}
		runtime.KeepAlive(updated)
		return elapsed
	}), "≤ 5 мс", 5*time.Millisecond))

	results = append(results, limitedDurationMeasurement("Пачка 2 500 событий связи (узлы 1 % без связи)", measureLinkBatch(base, snapshot), "≤ 300 мс", 300*time.Millisecond))
	results = append(results, limitedDurationMeasurement("Точечная правка камеры (Patch), медиана 100", measureCameraPatch(snapshot, base), "≤ 20 мс", 20*time.Millisecond))
	results = append(results, limitedDurationMeasurement("Точечная правка хранилища со 100 привязками (Patch), медиана 100", measureStoragePatch(snapshot, base), "≤ 100 мс", 100*time.Millisecond))
	results = append(results, measurement{name: "Событие → Change на поддельном NGP, правка камеры", value: "— (БД-4)", target: "≤ 1 с", result: "—"})
	results = append(results, measureCacheUsers(snapshot, base, heapMiB, options.users))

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
		results = append(results, msMeasurement(page.name, medianDuration(20, func() time.Duration {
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
		}), "замер", 0))
	}

	printMeasurements(results)
	return nil
}

func measureLinkBatch(base *index.Index, snapshot index.Snapshot) limitedResult {
	selected := make(map[string]bool)
	for _, node := range snapshot.Nodes {
		if node.State == "STARTED" && len(selected) < (len(snapshot.Nodes)+99)/100 {
			selected[node.UID] = true
		}
	}
	uids := make([]string, 0)
	for _, camera := range snapshot.Cameras {
		if selected[camera.ChannelProperties["serverId"].(string)] {
			uids = append(uids, extid.FromNGP(camera.AccessPoint))
		}
	}
	updates := make([]index.StatusUpdate, 0, len(uids))
	for _, uid := range uids {
		entry, err := base.Get(uid)
		if err != nil {
			panic(err)
		}
		link := "offline"
		if entry.Status.Link == "offline" {
			link = "online"
		}
		updates = append(updates, index.StatusUpdate{UID: uid, Status: index.Status{Link: link}})
	}
	return limitedMedian(1, slowPathLimit, func() time.Duration {
		start := time.Now()
		final, changes := base.ApplyStatus(updates)
		if len(changes) != len(uids) {
			panic(fmt.Sprintf("пачка связи: ApplyStatus нашёл %d вместо %d", len(changes), len(uids)))
		}
		runtime.KeepAlive(final)
		return time.Since(start)
	})
}

func measureCameraPatch(snapshot index.Snapshot, base *index.Index) limitedResult {
	changed := snapshot
	changed.Cameras = append([]index.Camera(nil), snapshot.Cameras...)
	changed.Cameras[0].Name += " (Patch)"
	return measureSingleEntryPatch(changed, base, extid.FromNGP(snapshot.Cameras[0].AccessPoint))
}

func measureStoragePatch(snapshot index.Snapshot, base *index.Index) limitedResult {
	changed := snapshot
	changed.Storages = append([]index.Storage(nil), snapshot.Storages...)
	changed.Storages[0].Name += " (Patch)"
	return measureSingleEntryPatch(changed, base, extid.FromNGP(snapshot.Storages[0].UID))
}

func measureSingleEntryPatch(changed index.Snapshot, base *index.Index, uid string) limitedResult {
	rebuilt, err := index.Rebuild(changed, base)
	if err != nil {
		panic(err)
	}
	entry, err := rebuilt.Get(uid)
	if err != nil {
		panic(err)
	}
	delta := index.Delta{Entries: []index.Entry{entry}}
	return limitedMedian(100, slowPathLimit, func() time.Duration {
		start := time.Now()
		updated, changes, err := index.Patch(base, delta)
		if err != nil {
			panic(err)
		}
		if len(changes) == 0 {
			panic("Patch не нашёл правку")
		}
		runtime.KeepAlive(updated)
		return time.Since(start)
	})
}

func measureCacheUsers(snapshot index.Snapshot, base *index.Index, oneIndexMiB float64, users int) measurement {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	cache := index.NewCache(time.Now)
	defer cache.Close()
	// БД-6: ключ кэша — поколение стенда без пользователя; пользователи читают общий индекс через For.
	scoped := make([]*index.Index, 0, users)
	for n := 0; n < users; n++ {
		idx, err := cache.Get(context.Background(), index.Key{}, func(context.Context) (*index.Index, error) {
			return index.Build(snapshot)
		})
		if err != nil {
			panic(err)
		}
		scoped = append(scoped, idx.For(func(string) bool { return true }))
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(base)
	runtime.KeepAlive(scoped)
	memoryMiB := float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)) / (1024 * 1024)
	limit := oneIndexMiB * 1.1
	return numberMeasurement(fmt.Sprintf("Память %d пользователей через Cache", users), memoryMiB, "МиБ", "≈ один индекс (≤ 1,1× строки памяти)", memoryMiB <= limit)
}

func limitedMedian(repeats int, limit time.Duration, measure func() time.Duration) limitedResult {
	values := make([]time.Duration, 0, repeats)
	start := time.Now()
	for n := 0; n < repeats; n++ {
		if time.Since(start) >= limit {
			formatted := fmt.Sprintf("> %.0f с", limit.Seconds())
			if limit < time.Second {
				formatted = "> " + formatMilliseconds(limit) + " мс"
			}
			return limitedResult{value: fmt.Sprintf("%s (%d из %d)", formatted, len(values), repeats), completed: len(values), total: repeats}
		}
		values = append(values, measure())
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	return limitedResult{value: formatMilliseconds(values[len(values)/2]), elapsed: values[len(values)/2], completed: len(values), total: repeats}
}

func limitedDurationMeasurement(name string, result limitedResult, target string, threshold time.Duration) measurement {
	if result.completed != result.total {
		return measurement{name: name, value: result.value, unit: "мс", target: target, result: "❌"}
	}
	return durationMeasurement(name, result.elapsed, target, threshold)
}

// msMeasurement — строка без порога в миллисекундах.
func msMeasurement(name string, value time.Duration, target string, threshold time.Duration) measurement {
	result := durationMeasurement(name, value, target, threshold)
	result.value, result.unit = formatMilliseconds(value), "мс"
	return result
}

func durationMeasurement(name string, value time.Duration, target string, threshold time.Duration) measurement {
	unit := "с"
	formatted := formatDuration(value)
	if target == "≤ 5 мс" || target == "≤ 20 мс" || target == "≤ 100 мс" || target == "≤ 300 мс" {
		unit = "мс"
		formatted = formatMilliseconds(value)
	}
	result := "—"
	if threshold > 0 {
		result = "✅"
		if value > threshold {
			result = "❌"
		}
	}
	return measurement{name: name, value: formatted, unit: unit, target: target, result: result}
}

func numberMeasurement(name string, value float64, unit, target string, passed bool) measurement {
	result := "❌"
	if passed {
		result = "✅"
	}
	return measurement{name: name, value: fmt.Sprintf("%.1f", value), unit: unit, target: target, result: result}
}

func failedMeasurement(name string, err error, target string) measurement {
	return measurement{name: name, value: fmt.Sprintf("ошибка: %v", err), target: target, result: "❌"}
}

func printMeasurements(results []measurement) {
	fmt.Println("| Замер | Значение | Единицы | Цель | Итог |")
	fmt.Println("| --- | ---: | --- | --- | --- |")
	for _, result := range results {
		fmt.Printf("| %s | %s | %s | %s | %s |\n", result.name, result.value, result.unit, result.target, result.result)
	}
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
