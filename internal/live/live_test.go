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

const (
	domainUID    = "10000000-0000-4000-8000-000000000000"
	nodeName     = "Server1"
	nodeUID      = "hosts/" + nodeName
	deviceUID    = "hosts/Server1/DeviceIpint.1"
	cameraAP     = "hosts/Server1/DeviceIpint.1/SourceEndpoint.video:0:0"
	storageUID   = "hosts/Server1/MultimediaStorage.1"
	storageAP    = storageUID + "/MultimediaStorage"
	detectorUID  = "hosts/Server1/AVDetector.1"
	detector2UID = "hosts/Server1/AVDetector.2"
	folderUID    = "folder-1"
)

// --- ручные часы ---

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	clock   *fakeClock
	c       chan time.Time
	at      time.Time
	stopped bool
	fired   bool
}

func (t *fakeTimer) C() <-chan time.Time { return t.c }

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	was := !t.stopped && !t.fired
	t.stopped = true
	return was
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{clock: c, c: make(chan time.Time, 1), at: c.now.Add(d)}
	c.timers = append(c.timers, t)
	return t
}

// Advance двигает часы и срабатывает таймеры, срок которых наступил.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	for _, t := range c.timers {
		if !t.stopped && !t.fired && !t.at.After(c.now) {
			t.fired = true
			t.c <- c.now
		}
	}
	c.mu.Unlock()
}

// --- поддельный NGP ---

type fakeSource struct {
	mu    sync.Mutex
	opens []ngp.SubscribeOptions
	chans []chan ngp.Event
}

func (s *fakeSource) Subscribe(ctx context.Context, opts ngp.SubscribeOptions) (<-chan ngp.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan ngp.Event) // небуферизованный: отправка возвращается, когда наблюдатель принял событие
	s.opens = append(s.opens, opts)
	s.chans = append(s.chans, ch)
	return ch, nil
}

func (s *fakeSource) last(t *testing.T) chan ngp.Event {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.chans) == 0 {
		t.Fatal("подписка не открыта")
	}
	return s.chans[len(s.chans)-1]
}

func (s *fakeSource) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.opens)
}

type fakeNGP struct {
	mu            sync.Mutex
	builds        int
	reads         int
	cameraNm      string
	cameraCount   int
	activated     bool
	fail          bool
	etag          string // ревизия пакета устройства
	storageName   string
	storageETag   string
	detector      bool
	detectorName  string
	extraDetector bool
	folderName    string
	membership    bool
	domainName    string // пусто — «Домен»
	// sharedStreamAP — точка доступа главного потока равна точке камеры, как в NGP (И2-2).
	sharedStreamAP bool
	// gate — пока не закрыт, build держит прочитанный снимок и не возвращается (долгая пересборка).
	gate chan struct{}
}

func (f *fakeNGP) snapshot() index.Snapshot {
	cameraCount := f.cameraCount
	if cameraCount == 0 {
		cameraCount = 1
	}
	if cameraCount < 0 {
		cameraCount = 0
	}
	cameras := make([]index.Camera, cameraCount)
	for n := range cameras {
		ap := fmt.Sprintf("hosts/Server1/DeviceIpint.1/SourceEndpoint.video:%d:0", n)
		var groupIDs []string
		if f.membership {
			groupIDs = []string{folderUID}
		}
		streamAP := ap + "/stream"
		if f.sharedStreamAP {
			streamAP = ap
		}
		cameras[n] = index.Camera{
			AccessPoint: ap, DeviceID: deviceUID, Name: f.cameraNm, Enabled: true, Activated: f.activated, GroupIDs: groupIDs,
			ChannelLoaded: true, ChannelUID: "channel-" + ap, ChannelProperties: map[string]any{},
			Streams: []index.Stream{{UID: fmt.Sprintf("stream-%d", n), AccessPoint: streamAP, DisplayName: "Основной", Number: 1}},
		}
	}
	snapshot := index.Snapshot{
		Domain:  index.Domain{UID: domainUID, Name: cmp.Or(f.domainName, "Домен")},
		Nodes:   []index.Node{{UID: nodeUID, Name: nodeName, Allocated: true, State: "STARTED"}},
		Devices: []index.Device{{UID: deviceUID, NodeUID: nodeUID, ETag: f.etag}},
		Cameras: cameras,
	}
	if f.storageName != "" {
		snapshot.Storages = []index.Storage{{UID: storageUID, NodeUID: nodeUID, Name: f.storageName, AccessPoint: storageAP, ETag: f.storageETag}}
	}
	if f.folderName != "" {
		snapshot.Groups = []index.Group{{UID: folderUID, Name: f.folderName}}
	}
	if f.detector && len(cameras) > 0 {
		name := f.detectorName
		if name == "" {
			name = "Детектор"
		}
		snapshot.Detectors = []index.Detector{{UID: detectorUID, AccessPoint: detectorUID + "/EventSupplier", CameraAP: cameras[0].AccessPoint, Name: name, Enabled: true}}
		if f.extraDetector {
			snapshot.Detectors = append(snapshot.Detectors, index.Detector{UID: detector2UID, AccessPoint: detector2UID + "/EventSupplier", CameraAP: cameras[0].AccessPoint, Name: "Второй детектор", Enabled: true})
		}
	}
	return snapshot
}

func (f *fakeNGP) build(ctx context.Context, _ ngp.Session, prev *index.Index) (*index.Index, error) {
	f.mu.Lock()
	f.builds++
	if f.fail {
		f.mu.Unlock()
		return nil, errors.New("NGP недоступен")
	}
	snapshot, gate := f.snapshot(), f.gate
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return index.Rebuild(snapshot, prev)
}

func (f *fakeNGP) rebuilds() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.builds
}

func (f *fakeNGP) set(fn func(*fakeNGP)) {
	f.mu.Lock()
	fn(f)
	f.mu.Unlock()
}

type fakeHub struct {
	mu           sync.Mutex
	changes      []index.Change
	publications int
}

func (h *fakeHub) Publish(user string, changes []index.Change) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.publications++
	h.changes = append(h.changes, changes...)
}

func (h *fakeHub) take() []index.Change {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := h.changes
	h.changes = nil
	h.publications = 0
	return out
}

func (h *fakeHub) publicationCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.publications
}

// recStore — кэш, который запоминает переключения живого режима.
type recStore struct {
	*index.Cache
	mu      sync.Mutex
	live    []bool
	updates int
	commits int // удачные Refresh
}

func (s *recStore) SetLive(key index.Key, live bool) {
	s.Cache.SetLive(key, live)
	s.mu.Lock()
	s.live = append(s.live, live)
	s.mu.Unlock()
}

func (s *recStore) Refresh(ctx context.Context, key index.Key, build func(context.Context, *index.Index) (*index.Index, error)) (old, updated *index.Index, err error) {
	old, updated, err = s.Cache.Refresh(ctx, key, build)
	if err == nil {
		s.mu.Lock()
		s.commits++
		s.mu.Unlock()
	}
	return old, updated, err
}

func (s *recStore) committed() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commits
}

func (s *recStore) Edit(key index.Key, fn index.EditFunc) (old, updated *index.Index, changes []index.Change, err error) {
	s.mu.Lock()
	s.updates++
	s.mu.Unlock()
	return s.Cache.Edit(key, fn)
}

func (s *recStore) takeUpdates() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	updates := s.updates
	s.updates = 0
	return updates
}

func (s *recStore) lastLive() (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.live) == 0 {
		return false, false
	}
	return s.live[len(s.live)-1], true
}

// --- стенд теста ---

type rig struct {
	t     *testing.T
	clock *fakeClock
	src   *fakeSource
	ngp   *fakeNGP
	hub   *fakeHub
	cache *index.Cache
	store *recStore
	m     *Manager
	key   index.Key
}

func newRig(t *testing.T) *rig {
	return newRigWithCameras(t, 1)
}

func newRigWithCameras(t *testing.T, cameraCount int) *rig {
	t.Helper()
	return newRigWith(t, cameraCount, nil)
}

// newRigWith — стенд с правкой Options до New (сигналы видимости ФВ-6).
func newRigWith(t *testing.T, cameraCount int, edit func(*Options)) *rig {
	t.Helper()
	r := &rig{
		t:     t,
		clock: newFakeClock(),
		src:   &fakeSource{},
		ngp:   &fakeNGP{cameraNm: "Камера", cameraCount: cameraCount, activated: true},
		hub:   &fakeHub{},
		key:   index.Key{Generation: 1},
	}
	r.cache = index.NewCache(r.clock.Now)
	t.Cleanup(r.cache.Close)
	r.store = &recStore{Cache: r.cache}
	o := Options{
		Instance: "i1", Source: r.src, Store: r.store, Publisher: r.hub, Build: r.ngp.build, Clock: r.clock,
	}
	if edit != nil {
		edit(&o)
	}
	r.m = New(o)
	t.Cleanup(r.m.Close)
	// Первое построение — по запросу, как в httpapi.cachedIndexSource.
	if _, err := r.cache.Get(context.Background(), r.key, func(ctx context.Context) (*index.Index, error) {
		return r.ngp.build(ctx, ngp.Session{}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	r.m.Ensure(r.key, ngp.Session{UserID: "u1", Token: "t1"})
	return r
}

func (r *rig) send(ev ngp.Event) {
	r.t.Helper()
	select {
	case r.src.last(r.t) <- ev:
	case <-time.After(time.Second):
		r.t.Fatalf("наблюдатель не принял событие %+v", ev)
	}
}

// settle ждёт, пока наблюдатель обработает всё отправленное: второй пульс принят, только когда
// run обработал первый и вернулся к select.
func (r *rig) settle() {
	r.t.Helper()
	r.send(ngp.Event{Kind: ngp.KindHeartbeat})
	r.send(ngp.Event{Kind: ngp.KindHeartbeat})
}

func (r *rig) waitRebuilds(want int) {
	r.t.Helper()
	deadline := time.Now().Add(time.Second)
	for r.ngp.rebuilds() < want {
		if time.Now().After(deadline) {
			r.t.Fatalf("пересборок %d, ожидали %d", r.ngp.rebuilds(), want)
		}
		time.Sleep(time.Millisecond)
	}
	// Пересборка идёт в своей горутине: ждём, пока её итог записан и разобран.
	for r.m.rebuilding() {
		if time.Now().After(deadline) {
			r.t.Fatal("пересборка не закончилась за 1 с")
		}
		time.Sleep(time.Millisecond)
	}
	r.settle()
	if got := r.ngp.rebuilds(); got != want {
		r.t.Fatalf("пересборок %d, ожидали %d", got, want)
	}
}

func (r *rig) camera() index.Entry {
	r.t.Helper()
	entry, ok := r.cache.Current(r.key).ByNGP(cameraAP)
	if !ok {
		r.t.Fatal("камеры нет в индексе")
	}
	return entry
}

// --- тесты карточки B4 ---

func TestSubscriptionID(t *testing.T) {
	r := newRig(t)
	opts := r.src.opens[0]
	if opts.ID != ngp.SubscriptionID("i1", "system/1") || opts.Session.Token != "t1" || opts.OnSession == nil {
		t.Errorf("подписка открыта с %+v", opts)
	}
}

func TestResyncRebuildsAndGoesLive(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2) // первое построение + сверка после открытия

	// Живой индекс не устаревает по сроку.
	r.clock.Advance(15 * time.Minute)
	if _, err := r.cache.Get(context.Background(), r.key, func(context.Context) (*index.Index, error) {
		t.Error("живой индекс перестроен по сроку")
		return nil, errors.New("не ждали")
	}); err != nil {
		t.Fatal(err)
	}
}

// Красный тест карточки: десять событий за 100 мс — одна пересборка.
func TestTenEventsOneRebuild(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "Переименована" })
	for range 10 {
		r.send(ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Action: ngp.ActionChanged})
		r.settle()
		r.clock.Advance(10 * time.Millisecond)
	}
	r.settle()
	if got := r.ngp.rebuilds(); got != 2 {
		t.Fatalf("пересборка до конца склейки: %d", got)
	}
	r.clock.Advance(200 * time.Millisecond) // 300 мс от первого события
	r.waitRebuilds(3)
	r.clock.Advance(time.Second)
	r.waitRebuilds(3)

	if r.camera().Name != "Переименована" {
		t.Error("индекс не обновился")
	}
	changes := entityChanges(r.hub.take())
	if len(changes) != 1 || changes[0].Type != index.ChangeChanged || changes[0].StatusOnly {
		t.Errorf("в поток ушло %+v, ожидали одно entity.changed", changes)
	}
}

// Красный тест карточки: потерянное событие ловит страховочная сверка.
func TestAuditCatchesLostEvent(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "Без события" })
	for range 59 {
		r.clock.Advance(10 * time.Second)
		r.settle() // пульс держит подписку
	}
	if got := r.ngp.rebuilds(); got != 2 {
		t.Fatalf("сверка раньше 10 мин: пересборок %d", got)
	}
	r.clock.Advance(10 * time.Second)
	r.waitRebuilds(3)
	if r.camera().Name != "Без события" {
		t.Error("сверка не подтянула правку")
	}
	if changes := entityChanges(r.hub.take()); len(changes) != 1 || changes[0].Type != index.ChangeChanged {
		t.Errorf("в поток ушло %+v", changes)
	}
}

// Красный тест карточки: разрыв — пересборка после переоткрытия; правка за разрыв видна.
func TestReconnectRebuilds(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	r.ngp.set(func(f *fakeNGP) { f.cameraNm = "За разрыв" })
	r.send(ngp.Event{Kind: ngp.KindResync}) // адаптер переоткрыл подписку
	r.waitRebuilds(3)
	if r.camera().Name != "За разрыв" {
		t.Error("правка за разрыв не видна")
	}
	if changes := entityChanges(r.hub.take()); len(changes) != 1 {
		t.Errorf("в поток ушло %+v", changes)
	}
}

// entityChanges отбрасывает tree.changed: переименование трогает ветки дерева (index.Diff).
func entityChanges(changes []index.Change) []index.Change {
	var out []index.Change
	for _, c := range changes {
		if c.Type != index.ChangeTreeChanged {
			out = append(out, c)
		}
	}
	return out
}

func TestStateEventWithoutRPC(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()
	version := r.camera().Version

	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: cameraAP, Link: "offline"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	if got := r.ngp.rebuilds(); got != 2 {
		t.Errorf("событие связи вызвало пересборку: %d", got)
	}
	camera := r.camera()
	if camera.Status.Link != "offline" || camera.Version != version {
		t.Errorf("камера после события: link=%q version=%q (было %q)", camera.Status.Link, camera.Version, version)
	}
	changes := r.hub.take()
	if len(changes) != 1 || !changes[0].StatusOnly || changes[0].UID != extid.FromNGP(cameraAP) {
		t.Errorf("в поток ушло %+v, ожидали entity.changed со status", changes)
	}

	// Пересборка не теряет связь, которую NGP в снимке не знает (is_activated=false).
	r.ngp.set(func(f *fakeNGP) { f.activated = false })
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(3)
	if got := r.camera().Status.Link; got != "offline" {
		t.Errorf("связь после пересборки = %q, ожидали offline", got)
	}

	// Узел по имени из HostStatus.
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID, Link: "offline"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	node, _ := r.cache.Current(r.key).ByNGP(nodeUID)
	if node.Status.Link != "offline" {
		t.Errorf("узел после HostStatus: %q", node.Status.Link)
	}
	// Камера узла не в сети — unknown (Л-5, В-И2).
	if got := r.camera().Status.Link; got != "unknown" {
		t.Errorf("камера после отказа узла: %q, ожидали unknown", got)
	}
}

// И2-2: у камеры и главного потока одна точка доступа (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:604-605,
// :712-714). Событие связи по ней меняет обе записи, а не ту, что первой легла в карту byNGP.
func TestStateEventChangesCameraAndPrimaryStream(t *testing.T) {
	r := newRig(t)
	r.ngp.set(func(f *fakeNGP) { f.sharedStreamAP = true })
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	for _, link := range []string{"offline", "online"} {
		r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: cameraAP, Link: link})
		r.settle()
		r.clock.Advance(100 * time.Millisecond)
		r.settle()
		idx := r.cache.Current(r.key)
		stream, ok := idx.StreamByAP(cameraAP)
		if !ok {
			t.Fatal("главного потока нет в индексе")
		}
		if got := r.camera().Status.Link; got != link {
			t.Errorf("камера после события %s: %q", link, got)
		}
		if stream.Status.Link != link {
			t.Errorf("главный поток после события %s: %q", link, stream.Status.Link)
		}
		changed := map[string]bool{}
		for _, change := range r.hub.take() {
			changed[change.UID] = change.StatusOnly
		}
		if !changed[r.camera().UID] || !changed[stream.UID] {
			t.Errorf("событие %s: в поток ушло %v, ждали камеру и поток", link, changed)
		}
	}
	if got := r.ngp.rebuilds(); got != 2 {
		t.Errorf("событие связи вызвало пересборку: %d", got)
	}
}

// Д1-1: при смене домена watchdog шлёт парой прежний domain с HOST_STOPPED и новый domain
// (../ngp.axxon/BL/NativeBL/NodeStatesWatchdog.cpp:513-530). Пара — не отказ узла, а смена
// состава домена: связь не меняется, индекс пересобирается.
func TestHostDomainChangeIsNotOutage(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	// DropNode на втором узле домена: прежний домен STOPPED, -TRANSIENT STOPPED, затем пустой domain.
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID, Link: "offline"})
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID + "-TRANSIENT", Link: "offline"})
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: "", Link: "online"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.waitRebuilds(3)
	node, _ := r.cache.Current(r.key).ByNGP(nodeUID)
	if node.Status.Link != "online" {
		t.Errorf("узел после смены домена: link=%q, ожидали прежнее online", node.Status.Link)
	}
	for _, change := range r.hub.take() {
		if change.StatusOnly && change.UID == node.UID {
			t.Errorf("смена домена ушла в поток как смена связи: %+v", change)
		}
	}
}

// Окончательное событие о узле, которого нет в индексе (пересборка шла, пока NGP прятал узел), — пересборка.
func TestHostUnknownNodeRebuilds(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)

	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: "Server9", Domain: domainUID + "-TRANSIENT", Link: "offline"})
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: "Server9", Domain: domainUID, Link: "online"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.waitRebuilds(3)
}

// -TRANSIENT — промежуточный домен при приёме и исключении: связь по нему не меняется,
// пересборки нет (окончательное событие придёт следом).
func TestHostTransientDomainIgnored(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()

	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID + "-TRANSIENT", Link: "offline"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	if got := r.ngp.rebuilds(); got != 2 {
		t.Errorf("пересборок: %d, ожидали 2", got)
	}
	if node, _ := r.cache.Current(r.key).ByNGP(nodeUID); node.Status.Link != "online" {
		t.Errorf("узел после -TRANSIENT: link=%q, ожидали online", node.Status.Link)
	}
}

// Отказ узла в домене (О1): HOST_STOPPED с доменом индекса без следующего события другого домена — offline.
func TestHostStoppedInDomainIsOutage(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)

	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID, Link: "offline"})
	r.settle()
	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	if got := r.ngp.rebuilds(); got != 2 {
		t.Errorf("пересборок: %d, ожидали 2", got)
	}
	if node, _ := r.cache.Current(r.key).ByNGP(nodeUID); node.Status.Link != "offline" {
		t.Errorf("узел после отказа: link=%q, ожидали offline", node.Status.Link)
	}
}

// Л-5, В-И2: кэш состояний NGP отдаёт камеры остановленного узла как is_activated=true
// (stand_lic_o1_cameras.out.txt:333-337). Пока узел не online, камера узла — unknown.
func TestNodeOutageMakesCamerasUnknown(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	if got := r.camera().Status.Link; got != "online" {
		t.Fatalf("до отказа: link=%q, ожидали online", got)
	}
	step := func(events ...ngp.Event) {
		t.Helper()
		for _, ev := range events {
			r.send(ev)
		}
		r.settle()
		r.clock.Advance(100 * time.Millisecond)
		r.settle()
	}
	host := func(link string) ngp.Event {
		return ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: nodeName, Domain: domainUID, Link: link}
	}
	cameraEv := func(link string) ngp.Event {
		return ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: cameraAP, Node: nodeName, Link: link}
	}

	step(host("offline"))
	if got := r.camera().Status.Link; got != "unknown" {
		t.Errorf("после отказа узла: link=%q, ожидали unknown", got)
	}
	idx := r.cache.Current(r.key)
	node, _ := idx.ByNGP(nodeUID)
	deps := idx.ServerEntries(node.UID)
	if len(deps) != 2 || !slices.Contains(deps, r.camera().UID) { // камера и её поток
		t.Errorf("записи узла %v, ожидали камеру %s и её поток", deps, r.camera().UID)
	}
	for _, uid := range deps {
		if e, _ := idx.Get(uid); e.Status.Link != "unknown" {
			t.Errorf("%s (%s) после отказа узла: link=%q, ожидали unknown", uid, e.Kind, e.Status.Link)
		}
	}
	// Новый поток во время отказа получает из кэша is_activated=true.
	step(cameraEv("online"))
	if got := r.camera().Status.Link; got != "unknown" {
		t.Errorf("кэш при остановленном узле: link=%q, ожидали unknown", got)
	}
	// Узел вернулся: связь камеры даёт пересборка (снимок is_activated=true), а не повтор кэша.
	step(host("online"))
	r.waitRebuilds(3)
	if got := r.camera().Status.Link; got != "online" {
		t.Errorf("после возврата узла: link=%q, ожидали online из снимка", got)
	}
	// Узел, который и так online, пересборку не запускает.
	step(host("online"))
	if got := r.ngp.rebuilds(); got != 3 {
		t.Errorf("пересборок после повторного online: %d, ожидали 3", got)
	}
	// Отказ и кэш камеры в одной пачке: порядок событий в пачке соблюдается.
	step(host("offline"), cameraEv("online"))
	if got := r.camera().Status.Link; got != "unknown" {
		t.Errorf("отказ и кэш в одной пачке: link=%q, ожидали unknown", got)
	}
}

func TestStateEventsBatchOneUpdateAndPublish(t *testing.T) {
	r := newRigWithCameras(t, 100)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.hub.take()
	r.store.takeUpdates()

	for n := range 100 {
		r.send(ngp.Event{
			Kind: ngp.KindState, Source: ngp.SourceActivated, Link: "offline",
			Name: fmt.Sprintf("hosts/Server1/DeviceIpint.1/SourceEndpoint.video:%d:0", n),
		})
	}
	r.settle()
	if got := r.store.takeUpdates(); got != 0 {
		t.Fatalf("правок Store.Update до конца окна: %d, ожидали 0", got)
	}
	if got := r.hub.publicationCount(); got != 0 {
		t.Fatalf("публикаций до конца окна: %d, ожидали 0", got)
	}

	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	if got := r.store.takeUpdates(); got != 1 {
		t.Errorf("правок Store.Update: %d, ожидали 1", got)
	}
	if got := r.hub.publicationCount(); got != 1 {
		t.Errorf("публикаций: %d, ожидали 1", got)
	}
	changes := r.hub.take()
	if len(changes) != 100 {
		t.Fatalf("изменений: %d, ожидали 100", len(changes))
	}
	for _, change := range changes {
		if !change.StatusOnly {
			t.Errorf("изменение без StatusOnly: %+v", change)
		}
	}
}

// Пересборка внутри окна склейки сначала применяет накопленные события связи: снимок не знает
// потерю связи камеры (неактивная камера — unknown, internal/index/build.go, cameraLink), и Rebuild
// берёт связь из прежнего индекса. Сброшенный буфер потерял бы offline до следующего события.
func TestStateBatchAppliedBeforeRebuild(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	if got := r.camera().Status.Link; got != "online" {
		t.Fatalf("до события: link=%q, ожидали online", got)
	}
	r.hub.take()
	r.store.takeUpdates()

	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: cameraAP, Link: "offline"})
	r.settle()
	if got := r.store.takeUpdates(); got != 0 {
		t.Fatalf("правок Store.Update до окна: %d, ожидали 0", got)
	}
	r.ngp.set(func(f *fakeNGP) { f.activated = false })
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(3)
	if got := r.camera().Status.Link; got != "offline" {
		t.Fatalf("после пересборки: link=%q, ожидали offline из накопленного события", got)
	}
	r.hub.take()
	r.store.takeUpdates()

	r.clock.Advance(100 * time.Millisecond)
	r.settle()
	if got := r.store.takeUpdates(); got != 0 {
		t.Errorf("применённая пачка вызвала Store.Update повторно: %d", got)
	}
	if got := r.hub.publicationCount(); got != 0 {
		t.Errorf("применённая пачка опубликована повторно: %d", got)
	}
}

func TestStoppedFallsBackToTTLAndRestarts(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.send(ngp.Event{Kind: ngp.KindStopped, Err: ngp.ErrLoginRequired})
	waitFor(t, func() bool { r.m.mu.Lock(); defer r.m.mu.Unlock(); return len(r.m.watchers) == 0 })

	// Режим 0.1: после мягкого срока Get запускает построение.
	r.clock.Advance(61 * time.Second)
	built := make(chan struct{})
	if _, err := r.cache.Get(context.Background(), r.key, func(context.Context) (*index.Index, error) {
		close(built)
		return nil, errors.New("достаточно")
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-built:
	case <-time.After(time.Second):
		t.Fatal("после stopped индекс не перестраивается по сроку")
	}

	// Следующий запрос снова открывает подписку.
	r.m.Ensure(r.key, ngp.Session{UserID: "u1", Token: "t2"})
	if r.src.count() != 2 {
		t.Errorf("подписок открыто %d, ожидали 2", r.src.count())
	}
}

func TestSilenceFallsBackToTTL(t *testing.T) {
	r := newRig(t)
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	if live, _ := r.store.lastLive(); !live {
		t.Fatal("после resync индекс не живой")
	}
	// Таймер тишины пересоздаётся после приёма пульса, поэтому часы идут шагами по 1 с.
	quiet := func() bool { live, ok := r.store.lastLive(); return ok && !live }
	for step := 0; !quiet(); step++ {
		if step == 2*int(DefaultSilence/time.Second) {
			t.Fatal("тишина не выключила живой режим")
		}
		r.clock.Advance(time.Second)
		time.Sleep(2 * time.Millisecond)
	}
	r.clock.Advance(61 * time.Second)
	built := make(chan struct{}, 1)
	_, _ = r.cache.Get(context.Background(), r.key, func(context.Context) (*index.Index, error) {
		built <- struct{}{}
		return nil, errors.New("достаточно")
	})
	select {
	case <-built:
	case <-time.After(time.Second):
		t.Fatal("после тишины индекс не перестраивается по сроку")
	}
	r.send(ngp.Event{Kind: ngp.KindHeartbeat})
	r.waitRebuilds(3)
}

func TestFailedRebuildRetries(t *testing.T) {
	r := newRig(t)
	r.ngp.set(func(f *fakeNGP) { f.fail = true })
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	r.ngp.set(func(f *fakeNGP) { f.fail = false; f.cameraNm = "После сбоя" })
	r.clock.Advance(DefaultRetry)
	r.waitRebuilds(3)
	if r.camera().Name != "После сбоя" {
		t.Error("повтор не обновил индекс")
	}
}

func TestNewGenerationStopsOld(t *testing.T) {
	r := newRig(t)
	next := index.Key{Generation: 2}
	if _, err := r.cache.Get(context.Background(), next, func(ctx context.Context) (*index.Index, error) {
		return r.ngp.build(ctx, ngp.Session{}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	r.m.Ensure(next, ngp.Session{UserID: "u1", Token: "t1"})
	waitFor(t, func() bool {
		r.m.mu.Lock()
		defer r.m.mu.Unlock()
		_, old := r.m.watchers[r.key]
		_, cur := r.m.watchers[next]
		return !old && cur
	})
}

func TestEvictedKeyStopsWatcher(t *testing.T) {
	r := newRig(t)
	r.cache.Reset()
	r.send(ngp.Event{Kind: ngp.KindResync})
	waitFor(t, func() bool { r.m.mu.Lock(); defer r.m.mu.Unlock(); return len(r.m.watchers) == 0 })
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("условие не выполнилось за 1 с")
		}
		time.Sleep(time.Millisecond)
	}
}

// Retire останавливает наблюдателей старших поколений стенда (test.reset, план 0.3, раздел 3.7).
func TestRetireStopsOlderGenerations(t *testing.T) {
	r := newRig(t)
	r.m.Retire(2)
	waitFor(t, func() bool { r.m.mu.Lock(); defer r.m.mu.Unlock(); return len(r.m.watchers) == 0 })
	r.m.Retire(2) // повтор безопасен
}
