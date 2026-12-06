package live

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// cameraSource — index.CameraSource поверх fakeNGP: точечное перечитывание читает то же, что снимок.
type cameraSource struct{ f *fakeNGP }

func (s cameraSource) BatchGetCameras(_ context.Context, aps []string) ([]ngp.Camera, []string, []string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	s.f.reads++
	snap := s.f.snapshot()
	var out []ngp.Camera
	var notFound []string
	for _, ap := range aps {
		found := false
		for _, c := range snap.Cameras {
			if c.AccessPoint == ap {
				camera := ngp.Camera{AccessPoint: c.AccessPoint, DeviceID: c.DeviceID, DisplayName: c.Name,
					Enabled: c.Enabled, Activated: c.Activated, GroupIDs: slices.Clone(c.GroupIDs), Access: ngp.CameraAccessFull}
				for _, stream := range c.Streams {
					camera.Streams = append(camera.Streams, ngp.VideoStream{AccessPoint: stream.AccessPoint, DisplayName: stream.DisplayName})
				}
				out = append(out, camera)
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
		if uid == "root" {
			out = append(out, ngp.Unit{UID: "root", Children: []ngp.Unit{{UID: domainUID, Type: "Domain",
				DisplayName: cmp.Or(s.f.domainName, "Домен"), Children: []ngp.Unit{{UID: nodeUID, Type: "Node", DisplayName: nodeName}}}}})
		}
		if uid == nodeUID {
			children := []ngp.Unit{{UID: deviceUID, Type: "DeviceIpint", Stripped: true, ConfigETag: s.f.etag}}
			if s.f.storageName != "" {
				children = append(children, ngp.Unit{UID: storageUID, Type: "MultimediaStorage", AccessPoint: storageAP})
			}
			for _, detector := range s.f.snapshot().Detectors {
				children = append(children, ngp.Unit{UID: detector.UID, Type: "AVDetector", AccessPoint: detector.AccessPoint,
					DisplayName: detector.Name, Status: "UNIT_STATUS_ACTIVE", Traits: map[string]any{"camera_ref": detector.CameraAP}})
			}
			// Ребёнок узла укорочен, как в NGP: снимок fakeNGP тоже не дочитывает устройство.
			out = append(out, ngp.Unit{UID: nodeUID, Type: "Node", Children: children})
		}
		if uid == storageUID && s.f.storageName != "" {
			out = append(out, ngp.Unit{UID: storageUID, Type: "MultimediaStorage", AccessPoint: storageAP,
				DisplayName: s.f.storageName, ConfigETag: s.f.storageETag, Properties: map[string]any{}})
		}
		if uid == detector2UID && s.f.extraDetector {
			out = append(out, ngp.Unit{UID: detector2UID, Type: "AVDetector", AccessPoint: detector2UID + "/EventSupplier",
				Traits: map[string]any{"camera_ref": cameraAP}, Properties: map[string]any{}})
		}
	}
	return out, nil, nil, nil
}

func (s cameraSource) ListGroups(context.Context) ([]ngp.Group, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	var out []ngp.Group
	for _, group := range s.f.snapshot().Groups {
		out = append(out, ngp.Group{UID: group.UID, Name: group.Name, ParentID: group.ParentID})
	}
	return out, nil
}

func (s cameraSource) ListCamerasByGroups(_ context.Context, groups []string, _ int32) ([]ngp.Camera, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	var out []ngp.Camera
	for _, camera := range s.f.snapshot().Cameras {
		for _, group := range camera.GroupIDs {
			if !slices.Contains(groups, group) {
				continue
			}
			converted := ngp.Camera{AccessPoint: camera.AccessPoint, DeviceID: camera.DeviceID, DisplayName: camera.Name,
				Enabled: camera.Enabled, Activated: camera.Activated, GroupIDs: slices.Clone(camera.GroupIDs), Access: ngp.CameraAccessFull}
			for _, stream := range camera.Streams {
				converted.Streams = append(converted.Streams, ngp.VideoStream{AccessPoint: stream.AccessPoint, DisplayName: stream.DisplayName})
			}
			out = append(out, converted)
			break
		}
	}
	return out, nil
}

func (s cameraSource) ListUnitsByAccessPointsStream(_ context.Context, accessPoints []string, _ int32) ([]ngp.Unit, []string, []string, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	snapshot := s.f.snapshot()
	var out []ngp.Unit
	for _, ap := range accessPoints {
		for _, camera := range snapshot.Cameras {
			if camera.AccessPoint != ap {
				continue
			}
			channel := ngp.Unit{UID: "channel-" + ap, AccessPoint: ap, Type: "VideoChannel", Properties: map[string]any{}}
			for _, stream := range camera.Streams {
				channel.Children = append(channel.Children, ngp.Unit{UID: stream.UID, AccessPoint: stream.AccessPoint, Type: "Streaming", Properties: map[string]any{}})
			}
			out = append(out, channel)
		}
		if ap == storageAP && s.f.storageName != "" {
			out = append(out, ngp.Unit{UID: storageUID, Type: "MultimediaStorage", AccessPoint: storageAP,
				DisplayName: s.f.storageName, ConfigETag: s.f.storageETag, Properties: map[string]any{}})
		}
	}
	return out, nil, nil, nil
}

func (cameraSource) GetCamerasByComponents(_ context.Context, accessPoints []string) ([]ngp.Camera, []string, []string, error) {
	return nil, append([]string(nil), accessPoints...), nil, nil
}

// refresher — Options.Refresh с подсчётом вызовов и отказами по заказу.
type refresher struct {
	f     *fakeNGP
	mu    sync.Mutex
	calls int
	fail  int // столько ближайших вызовов упадёт
}

func (r *refresher) refresh(ctx context.Context, _ ngp.Session, idx *index.Index, req index.RefreshRequest) (index.Refresh, error) {
	r.mu.Lock()
	r.calls++
	failing := r.fail > 0
	if failing {
		r.fail--
	}
	r.mu.Unlock()
	if failing {
		return index.Refresh{}, errors.New("NGP: unavailable")
	}
	return index.ReadRefresh(ctx, cameraSource{r.f}, nil, nil, idx, req)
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
		ngp: &fakeNGP{cameraNm: "Камера", cameraCount: 2, activated: true, etag: "e1", storageName: "Архив", storageETag: "s1", detector: true, folderName: "Папка", membership: true},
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
// Е1-4: стенд шлёт на правку пакета пару ConfigChangedEvent — с прежним etag, затем с новым
// (docs/dev-notes/работа/stand_e1_write.out.txt:9-10). Первое пропускается по известному etag,
// пачка даёт одно перечитывание.
func TestConfigPairRefreshesOnceAndSkipsPrevious(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "После пары"; f.etag = "e2" })
	pair := cameraEdit("e2")
	r.sendAll([]ngp.Event{cameraEdit("e1")[0], pair[0], pair[1]})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if rf.count() != 1 || r.ngp.rebuilds() != 2 {
		t.Fatalf("перечитываний %d, пересборок %d: пара должна давать одно перечитывание", rf.count(), r.ngp.rebuilds())
	}
	if got := r.m.Stats().Skipped; got != 1 {
		t.Fatalf("Skipped = %d, ожидали 1 (событие с прежним etag)", got)
	}
	if r.camera().Name != "После пары" {
		t.Fatalf("имя в индексе %q", r.camera().Name)
	}
}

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

// БД-4б: пачка создания камеры, её пакета и потока — одно точечное чтение без пересборки.
func TestCameraAddedBatchRefreshesWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.cameraCount = 3; f.etag = "e2" })
	addedAP := "hosts/Server1/DeviceIpint.1/SourceEndpoint.video:2:0"
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: deviceUID, Type: "DeviceIpint", Node: nodeUID, Action: ngp.ActionAdded, Etag: "e2"},
		{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: addedAP, Action: ngp.ActionAdded},
		{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: addedAP + "/stream", Action: ngp.ActionAdded},
	})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if r.ngp.rebuilds() != 2 || rf.count() != 1 {
		t.Fatalf("пересборок %d, перечитываний %d", r.ngp.rebuilds(), rf.count())
	}
	if _, ok := r.cache.Current(r.key).ByNGP(addedAP); !ok {
		t.Fatal("новая камера не вставлена")
	}
}

// БД-4б: удаление устройства поглощает события камер и компонентов, NGP не читается.
func TestCameraRemovedBatchRefreshesWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.cameraCount = -1 })
	events := []ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: deviceUID, Type: "DeviceIpint", Action: ngp.ActionRemoved},
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: detectorUID, Type: "AVDetector", Action: ngp.ActionRemoved},
	}
	for n := range 2 {
		ap := fmt.Sprintf("hosts/Server1/DeviceIpint.1/SourceEndpoint.video:%d:0", n)
		events = append(events,
			ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: ap, Action: ngp.ActionRemoved},
			ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: ap + "/stream", Action: ngp.ActionRemoved})
	}
	r.sendAll(events)
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	r.ngp.mu.Lock()
	reads := r.ngp.reads
	r.ngp.mu.Unlock()
	if r.ngp.rebuilds() != 2 || rf.count() != 1 || reads != 0 {
		t.Fatalf("пересборок %d, вызовов %d, чтений NGP %d: удаление должно обходиться без NGP", r.ngp.rebuilds(), rf.count(), reads)
	}
	for n := range 2 {
		ap := fmt.Sprintf("hosts/Server1/DeviceIpint.1/SourceEndpoint.video:%d:0", n)
		if _, ok := r.cache.Current(r.key).ByNGP(ap); ok {
			t.Fatalf("камера %s осталась после удаления", ap)
		}
	}
}

// БД-4б: пакет и топология одного хранилища читаются один раз, совпавший etag пропускается.
func TestStorageEventRefreshesWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.storageName = "Новый архив"; f.storageETag = "s2" })
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: storageUID, Type: "MultimediaStorage", Node: nodeUID, Action: ngp.ActionChanged, Etag: "s2"},
		{Kind: ngp.KindTopology, Source: ngp.SourceArchive, Name: storageAP, Action: ngp.ActionChanged},
	})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if r.ngp.rebuilds() != 2 || rf.count() != 1 {
		t.Fatalf("пересборок %d, перечитываний %d", r.ngp.rebuilds(), rf.count())
	}
	storage, ok := r.cache.Current(r.key).ByNGP(storageUID)
	if !ok || storage.Name != "Новый архив" {
		t.Fatalf("хранилище после точечного пути: %+v, ok %v", storage, ok)
	}

	r.sendAll([]ngp.Event{{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: storageUID,
		Type: "MultimediaStorage", Action: ngp.ActionChanged, Etag: "s2"}})
	r.clock.Advance(DefaultDebounce)
	r.settle()
	info, _ := r.cache.Current(r.key).StorageByUID(storageUID)
	if rf.count() != 1 || r.ngp.rebuilds() != 2 || r.m.Stats().Skipped != 1 {
		t.Fatalf("пропуск etag: чтений %d, пересборок %d, skipped %d, etag %q", rf.count(), r.ngp.rebuilds(), r.m.Stats().Skipped, info.ETag)
	}
}

// Ревью 4б: порядок Config и Archive не влияет на склейку и пропуск по etag.
func TestStorageEventsOrderIndependent(t *testing.T) {
	config := func(etag string) ngp.Event {
		return ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: storageUID,
			Type: "MultimediaStorage", Node: nodeUID, Action: ngp.ActionChanged, Etag: etag}
	}
	archive := func(action string) ngp.Event {
		return ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceArchive, Name: storageAP, Action: action}
	}
	for _, test := range []struct {
		name      string
		events    []ngp.Event
		reads     int
		refreshed int64
		skipped   bool
	}{
		{name: "Archive затем Config", events: []ngp.Event{archive(ngp.ActionChanged), config("s2")}, reads: 1, refreshed: 1},
		{name: "Config затем Archive", events: []ngp.Event{config("s2"), archive(ngp.ActionChanged)}, reads: 1, refreshed: 1},
		{name: "Archive перед пропуском Config", events: []ngp.Event{archive(ngp.ActionChanged), config("s1")}, skipped: true},
		{name: "Config пропущен перед Archive", events: []ngp.Event{config("s1"), archive(ngp.ActionChanged)}, skipped: true},
		{name: "одиночный Archive", events: []ngp.Event{archive(ngp.ActionChanged)}, reads: 1, refreshed: 1},
		{name: "Archive REMOVED не отменяется etag", events: []ngp.Event{archive(ngp.ActionRemoved), config("s1")}, reads: 1, refreshed: 1},
		{name: "Config перед REMOVED Archive", events: []ngp.Event{config("s1"), archive(ngp.ActionRemoved)}, reads: 1, refreshed: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			r, rf := newRefreshRig(t)
			r.sendAll(test.events)
			r.clock.Advance(DefaultDebounce)
			if test.refreshed > 0 {
				waitUntil(t, func() bool { return r.m.Stats().Refreshed == test.refreshed })
			}
			r.settle()
			if rf.count() != test.reads || r.ngp.rebuilds() != 2 || r.m.Stats().Refreshed != test.refreshed {
				t.Fatalf("чтений %d, пересборок %d, refreshed %d", rf.count(), r.ngp.rebuilds(), r.m.Stats().Refreshed)
			}
			if test.skipped && r.m.Stats().Skipped == 0 {
				t.Fatal("совпавший etag не засчитан как пропуск")
			}
		})
	}
}

func TestUncoveredComponentFallsBackWithoutRetry(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: "foreign-detector", Action: ngp.ActionAdded},
	})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Fallbacks == 1 })
	r.settle()
	if rf.count() != 1 {
		t.Fatalf("попыток чтения %d, ожидали одну без повторов", rf.count())
	}
	r.clock.Advance(DefaultDebounce)
	r.waitRebuilds(3)
	if r.m.Stats().Refreshed != 0 {
		t.Fatal("непокрытый компонент засчитан как точечное перечитывание")
	}
}

func TestRemovedUnknownCameraIgnored(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.sendAll([]ngp.Event{{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: "unknown-camera", Action: ngp.ActionRemoved}})
	r.clock.Advance(DefaultDebounce)
	r.settle()
	if got := r.m.Stats().Ignored; got != 1 {
		t.Fatalf("Ignored = %d, ожидали 1", got)
	}
	if rf.count() != 0 || r.ngp.rebuilds() != 2 {
		t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
	}
}

func TestDetectorConfigAndComponentRefreshTogether(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.detectorName = "Переименованный детектор" })
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: detectorUID, Type: "AVDetector", Action: ngp.ActionChanged, Etag: "d2"},
		{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: detectorUID + "/EventSupplier", Action: ngp.ActionChanged},
	})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if rf.count() != 1 || r.ngp.rebuilds() != 2 {
		t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
	}
	detector, ok := r.cache.Current(r.key).ByNGP(detectorUID)
	if !ok || detector.Name != "Переименованный детектор" {
		t.Fatalf("детектор после правки: %+v, ok %v", detector, ok)
	}
}

func TestDetectorAddedBatchRefreshesWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.extraDetector = true })
	r.sendAll([]ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: detector2UID, Type: "AVDetector", Action: ngp.ActionAdded, Etag: "d1"},
		{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: detector2UID + "/EventSupplier", Action: ngp.ActionAdded},
	})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if rf.count() != 1 || r.ngp.rebuilds() != 2 {
		t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
	}
	if _, ok := r.cache.Current(r.key).ByNGP(detector2UID); !ok {
		t.Fatal("новый детектор не вставлен")
	}
}

func TestSingleStreamComponentRefreshesCamera(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.sendAll([]ngp.Event{{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: cameraAP + "/stream", Action: ngp.ActionChanged}})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
	r.settle()
	if rf.count() != 1 || r.ngp.rebuilds() != 2 {
		t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
	}
}

func TestFolderConfigAndMembershipRefreshWithoutRebuild(t *testing.T) {
	t.Run("SharedConfig папки", func(t *testing.T) {
		r, rf := newRefreshRig(t)
		r.ngp.set(func(f *fakeNGP) { f.folderName = "Папка точечно" })
		r.sendAll([]ngp.Event{
			{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "groups/Group." + folderUID, Action: ngp.ActionChanged},
			{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "relations/Relation.root." + folderUID, Action: ngp.ActionChanged},
		})
		r.clock.Advance(DefaultDebounce)
		waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
		r.settle()
		if rf.count() != 1 || r.ngp.rebuilds() != 2 {
			t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
		}
		folder, ok := r.cache.Current(r.key).ByNGP(folderUID)
		if !ok || folder.Name != "Папка точечно" {
			t.Fatalf("папка: %+v, ok %v", folder, ok)
		}
	})
	t.Run("членство камеры", func(t *testing.T) {
		r, rf := newRefreshRig(t)
		r.ngp.set(func(f *fakeNGP) { f.membership = false })
		r.sendAll([]ngp.Event{{Kind: ngp.KindTopology, Source: ngp.SourceMembership, Name: folderUID}})
		r.clock.Advance(DefaultDebounce)
		waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 })
		r.settle()
		if rf.count() != 1 || r.ngp.rebuilds() != 2 {
			t.Fatalf("чтений %d, пересборок %d", rf.count(), r.ngp.rebuilds())
		}
		camera, ok := r.cache.Current(r.key).ByNGP(cameraAP)
		if !ok || slices.Contains(camera.Folders, extid.FromNGP(folderUID)) {
			t.Fatalf("папки камеры после выхода: %v", camera.Folders)
		}
	})
}

// ПП-3 (приёмка 3.1): имя домена сменил другой экземпляр или клиент NGP — событие SharedConfig
// DOMAIN/COMMON.CFG (стенд-3.1-пробы.md, раздел 7). Индекс перечитывает имя точечно, без пересборки.
func TestDomainNameRefreshWithoutRebuild(t *testing.T) {
	r, rf := newRefreshRig(t)
	r.ngp.set(func(f *fakeNGP) { f.domainName = "Домен точечно" })
	r.sendAll([]ngp.Event{{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "DOMAIN/COMMON.CFG", Action: ngp.ActionChanged}})
	r.clock.Advance(DefaultDebounce)
	waitUntil(t, func() bool { return r.m.Stats().Refreshed == 1 || r.m.Stats().Ignored > 0 })
	r.settle()
	if stats := r.m.Stats(); rf.count() != 1 || r.ngp.rebuilds() != 2 || stats.Ignored != 0 {
		t.Fatalf("чтений %d, пересборок %d, статистика %+v", rf.count(), r.ngp.rebuilds(), stats)
	}
	domain, ok := r.cache.Current(r.key).ByNGP(domainUID)
	if !ok || domain.Name != "Домен точечно" {
		t.Fatalf("домен: %+v, ok %v", domain, ok)
	}
}

// Е3-1 (docs/dev-notes/стенд-проверки-находки.md, «Волна Е3»): события архива и компонента по точке
// встроенного архива устройства пропускаются. GetCamerasByComponents по ней отвечает not_found и на стенде
// (docs/dev-notes/работа/stand_e3_edgecomp.out.txt:2-5), а камеру и пакет той же правки покрывают
// CameraChangedEvent и ConfigChangedEvent (Е1-7).
func TestEmbeddedArchiveEventsIgnored(t *testing.T) {
	r, rf := newRefreshRig(t)
	const ap = "hosts/Node1/DeviceIpint.1/MultimediaStorage.0"
	for _, action := range []string{ngp.ActionChanged, ngp.ActionAdded, ngp.ActionRemoved} {
		r.sendAll([]ngp.Event{
			{Kind: ngp.KindTopology, Source: ngp.SourceArchive, Name: ap, Action: action},
			{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: ap, Action: action},
		})
		r.clock.Advance(DefaultDebounce)
	}
	waitUntil(t, func() bool { return r.m.Stats().Ignored == 6 })
	r.settle()
	if stats := r.m.Stats(); stats.Fallbacks != 0 || rf.count() != 0 {
		t.Fatalf("встроенный архив: %+v, чтений %d", stats, rf.count())
	}
}
