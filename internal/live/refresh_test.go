package live

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// cameraSource — index.CameraSource поверх fakeNGP: точечное перечитывание читает то же, что снимок.
type cameraSource struct{ f *fakeNGP }

func (s cameraSource) BatchGetCameras(_ context.Context, aps []string) ([]ngp.Camera, []string, []string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	snap := s.f.snapshot()
	var out []ngp.Camera
	var notFound []string
	for _, ap := range aps {
		found := false
		for _, c := range snap.Cameras {
			if c.AccessPoint == ap {
				out = append(out, ngp.Camera{AccessPoint: c.AccessPoint, DeviceID: c.DeviceID, DisplayName: c.Name,
					Enabled: c.Enabled, Activated: c.Activated, Access: ngp.CameraAccessFull})
				found = true
			}
		}
		if !found {
			notFound = append(notFound, ap)
		}
	}
	return out, notFound, nil, nil
}

func (s cameraSource) ListUnitsStream(_ context.Context, uids []string, _ int32) ([]ngp.Unit, []string, []string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	var out []ngp.Unit
	for _, uid := range uids {
		if uid == nodeUID {
			// Ребёнок узла укорочен, как в NGP: снимок fakeNGP тоже не дочитывает устройство.
			out = append(out, ngp.Unit{UID: nodeUID, Type: "Node", Children: []ngp.Unit{
				{UID: deviceUID, Type: "DeviceIpint", Stripped: true, ConfigETag: s.f.etag},
			}})
		}
	}
	return out, nil, nil, nil
}

func (cameraSource) ListGroups(context.Context) ([]ngp.Group, error) { return nil, nil }

func (cameraSource) ListUnitsByAccessPointsStream(context.Context, []string, int32) ([]ngp.Unit, []string, []string, error) {
	return nil, nil, nil, nil
}

// refresher — Options.Refresh с подсчётом вызовов и отказами по заказу.
type refresher struct {
	f     *fakeNGP
	mu    sync.Mutex
	calls int
	fail  int // столько ближайших вызовов упадёт
}

func (r *refresher) refresh(ctx context.Context, _ ngp.Session, idx *index.Index, uids []string) (index.CameraRefresh, error) {
	r.mu.Lock()
	r.calls++
	failing := r.fail > 0
	if failing {
		r.fail--
	}
	r.mu.Unlock()
	if failing {
		return index.CameraRefresh{}, errors.New("NGP: unavailable")
	}
	return index.ReadCameraRefresh(ctx, cameraSource{r.f}, nil, nil, idx, uids)
}

func (r *refresher) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func newRefreshRig(t *testing.T) (*rig, *refresher) {
	t.Helper()
	r := &rig{
		t: t, clock: newFakeClock(), src: &fakeSource{},
		ngp: &fakeNGP{cameraNm: "Камера", cameraCount: 2, activated: true, etag: "e1"},
		hub: &fakeHub{}, key: index.Key{Generation: 1},
	}
	rf := &refresher{f: r.ngp}
	r.cache = index.NewCache(r.clock.Now)
	t.Cleanup(r.cache.Close)
	r.store = &recStore{Cache: r.cache}
	r.m = New(Options{
		Instance: "i1", Source: r.src, Store: r.store, Publisher: r.hub, Build: r.ngp.build, Clock: r.clock,
		Refresh: rf.refresh,
	})
	t.Cleanup(r.m.Close)
	if _, err := r.cache.Get(context.Background(), r.key, func(ctx context.Context) (*index.Index, error) {
		return r.ngp.build(ctx, ngp.Session{}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	r.m.Ensure(r.key, ngp.Session{UserID: "system", Token: "t1"})
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()
	return r, rf
}

// cameraEdit — события NGP правки камеры: пакет устройства и видеоканал (tests/fakengp/change.go:476-490).
func cameraEdit(etag string) []ngp.Event {
	return []ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: deviceUID, Type: "DeviceIpint", Action: ngp.ActionChanged, Etag: etag},
		{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: cameraAP, Action: ngp.ActionChanged},
	}
}

func (r *rig) sendAll(events []ngp.Event) {
	r.t.Helper()
	for _, ev := range events {
		r.send(ev)
	}
	r.settle()
}

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("условие не выполнилось за 1 с")
		}
		time.Sleep(time.Millisecond)
	}
}

// Красный тест БД-4: правка камеры перечитывается точечно — без пересборки, одной правкой индекса,
// и в поток уходит entity.changed камеры с той же версией, что дала бы пересборка.
func TestCameraEventRefreshesWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "Точечная"; f.etag = "e2" })
	r.sendAll(cameraEdit("e2"))
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()

	if got := r.ngp.rebuilds(); got != 2 {
		t.Fatalf("пересборок %d, ожидали 2: правка камеры должна идти точечно", got)
	}
	if rf.count() != 1 {
		t.Fatalf("перечитываний %d, ожидали одно на пачку", rf.count())
	}
	if r.camera().Name != "Точечная" {
		t.Fatalf("имя в индексе %q", r.camera().Name)
	}
	// Обе камеры устройства переименованы (fakeNGP.snapshot): пакет устройства перечитывает обе.
	changes := entityChanges(r.hub.take())
	if len(changes) != 2 || changes[0].StatusOnly || changes[1].StatusOnly {
		t.Fatalf("в поток ушло %+v", changes)
	}
	want, err := index.Rebuild(r.ngp.snapshot(), r.cache.Current(r.key))
	if err != nil {
		t.Fatal(err)
	}
	if diff := index.Diff(r.cache.Current(r.key), want); len(diff) != 0 {
		t.Fatalf("точечный путь расходится с Rebuild: %+v", diff)
	}
	// Сверка раз в 10 мин расхождения не находит.
	r.advanceAudit()
	r.waitRebuilds(3)
	if r.m.Stats().Drift != 0 {
		t.Fatal("сверка нашла расхождение после точечного пути")
	}
}

// Красный тест БД-4: событие вне таблицы не перечитывается, не вызывает пересборку и попадает в метрику.
func TestEventOutsideTableIgnored(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "hosts/Server1/LayoutManager.0", Type: "LayoutManager", Action: ngp.ActionChanged},
		{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "layouts/Layout.1", Action: ngp.ActionChanged},
	})
	r.clock.Advance(DefaultDebounce)
	r.settle()
	r.clock.Advance(time.Second)
	r.settle()
	if got := r.ngp.rebuilds(); got != 2 {
		t.Fatalf("пересборок %d, ожидали 2", got)
	}
	if rf.count() != 0 {
		t.Fatalf("перечитываний %d, ожидали 0", rf.count())
	}
	if got := r.m.Stats().Ignored; got != 2 {
		t.Fatalf("Ignored = %d, ожидали 2", got)
	}
}

// Красный тест БД-4: перечитывание, упавшее три раза, ведёт к одной пересборке, склеенной окном.
func TestRefreshFailsThriceOneRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	rf.mu.Lock()
	rf.fail = 3
	rf.mu.Unlock()
	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "После отказов"; f.etag = "e2" })
	r.sendAll(cameraEdit("e2"))
	r.clock.Advance(DefaultDebounce) // попытка 1
	waitUntil(t, func() bool { return rf.count() == 1 })
	r.settle()
	r.clock.Advance(refreshBackoff) // попытка 2
	waitUntil(t, func() bool { return rf.count() == 2 })
	r.settle()
	r.clock.Advance(2 * refreshBackoff) // попытка 3 — последняя
	waitUntil(t, func() bool { return r.m.Stats().Fallbacks == 1 })
	r.settle()
	// Второе событие в окне склейки не даёт второй пересборки.
	r.sendAll([]ngp.Event{{Kind: ngp.KindConfig, Source: ngp.SourceArchive, Name: "x", Action: ngp.ActionChanged}})
	if got := r.ngp.rebuilds(); got != 2 {
		t.Fatalf("пересборка до конца окна: %d", got)
	}
	r.clock.Advance(DefaultDebounce)
	r.waitRebuilds(3)
	r.clock.Advance(time.Second)
	r.waitRebuilds(3)
	if r.camera().Name != "После отказов" {
		t.Fatalf("имя в индексе %q", r.camera().Name)
	}
	if rf.count() != 3 {
		t.Fatalf("перечитываний %d, ожидали 3", rf.count())
	}
}

// Красный тест БД-4: совпавший etag пакета устройства пропускает перечитывание (отклик на свою запись).
func TestMatchingETagSkipsRefresh(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.sendAll(cameraEdit("e1"))
	r.clock.Advance(DefaultDebounce)
	r.settle()
	if rf.count() != 0 || r.ngp.rebuilds() != 2 {
		t.Fatalf("перечитываний %d, пересборок %d: совпавший etag должен пропускаться", rf.count(), r.ngp.rebuilds())
	}
	if got := r.m.Stats().Skipped; got != 2 {
		t.Fatalf("Skipped = %d, ожидали 2 (пакет и камера устройства)", got)
	}
	// Другой etag — перечитывание.
	r.ngp.set(func(f *fakeNGP) { f.etag = "e3" })
	r.sendAll(cameraEdit("e3"))
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return rf.count() == 1 })
}

// Сверка раз в 10 мин пишет расхождение, которое пропустил точечный путь.
func TestAuditCountsDrift(t *testing.T) {
	r, _ := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "Без события" })
	r.advanceAudit()
	r.waitRebuilds(3)
	if got := r.m.Stats().Drift; got != 1 {
		t.Fatalf("Drift = %d, ожидали 1", got)
	}
}

// advanceAudit доводит часы до сверки, держа подписку пульсом (как TestAuditCatchesLostEvent).
func (r *rig) advanceAudit() {
	r.t.Helper()
	for range int(DefaultAudit / (10 * time.Second)) {
		r.clock.Advance(10 * time.Second)
		r.settle()
	}
}

// БД-4, 250 000 камер: пересборка идёт минуты. Пока она идёт, наблюдатель разбирает события —
// правка камеры уходит в поток точечно, — а пересборка потом ложится и не стирает эту правку.
func TestRefreshDuringLongRebuild(t *testing.T) {
	r, _ := newRefreshRig(t)
	gate := make(chan struct{})
	// Пересборка прочтёт старое имя, а затем зависнет до закрытия gate.
	r.ngp.set(func(f *fakeNGP) { f.gate = gate })
	commits := r.store.committed()
	r.advanceAudit()
	waitUntil(t, func() bool { return r.ngp.rebuilds() == 3 })

	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "Во время пересборки"; f.etag = "e3" })
	r.sendAll(cameraEdit("e3"))
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if changes := entityChanges(r.hub.take()); len(changes) != 2 {
		t.Fatalf("во время пересборки в поток ушло %+v, ожидали правку двух камер", changes)
	}

	close(gate)
	r.waitRebuilds(3)
	if r.store.committed() != commits+1 {
		t.Fatal("пересборка не легла: точечная правка сделала её устаревшей")
	}
	if got := r.camera().Name; got != "Во время пересборки" {
		t.Fatalf("имя камеры после пересборки %q: пересборка стёрла точечную правку", got)
	}
	r.ngp.set(func(f *fakeNGP) { f.gate = nil })
	r.advanceAudit()
	r.waitRebuilds(4)
	if r.m.Stats().Drift != 0 {
		t.Fatal("сверка нашла расхождение после пересборки с точечной правкой")
	}
}
