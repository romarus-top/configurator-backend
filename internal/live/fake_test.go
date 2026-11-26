package live

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// chanHub пересылает разницу в канал.
type chanHub chan []index.Change

func (h chanHub) Publish(_ string, changes []index.Change) { h <- changes }

func (h chanHub) wait(t *testing.T, match func(index.Change) bool) index.Change {
	t.Helper()
	deadline := time.After(3 * time.Second) // порог T-09 (В-30)
	for {
		select {
		case changes := <-h:
			for _, c := range changes {
				if match(c) {
					return c
				}
			}
		case <-deadline:
			t.Fatal("изменение не дошло до потока за 3 с")
			return index.Change{}
		}
	}
}

// Живой индекс против поддельного NGP с настоящей подпиской: правка, связь и разрыв.
func TestLiveAgainstFakeNGP(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: "secret", EventHeartbeat: 200 * time.Millisecond})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	control := httptest.NewServer(s.ControlHandler())
	t.Cleanup(control.Close)
	post := func(path, body string) {
		t.Helper()
		resp, err := http.Post(control.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}

	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	store := &recStore{Cache: cache}
	hub := make(chanHub, 64)
	m := New(Options{Instance: "t", Source: conn, Store: store, Publisher: hub, Build: buildFromNGP(conn)})
	t.Cleanup(m.Close)

	key := index.Key{Generation: 1}
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) {
		return buildFromNGP(conn)(ctx, session, nil)
	}); err != nil {
		t.Fatal(err)
	}
	m.Ensure(key, session)
	waitFor3s(t, func() bool { live, _ := store.lastLive(); return live })

	camera := st.Cameras[0].VideoAP
	cameraUID := extid.FromNGP(camera)

	post("/control/edit", `{"op":"rename","uid":"`+camera+`","name":"Живая"}`)
	got := hub.wait(t, func(c index.Change) bool { return c.UID == cameraUID && c.Type == index.ChangeChanged })
	if got.StatusOnly {
		t.Error("переименование пришло как смена состояния")
	}
	if entry, _ := cache.Current(key).Get(cameraUID); entry.Name != "Живая" {
		t.Errorf("имя в индексе %q", entry.Name)
	}

	post("/control/events", `{"type":"device.signal","deviceId":"`+camera+`","online":false}`)
	got = hub.wait(t, func(c index.Change) bool { return c.UID == cameraUID && c.StatusOnly })
	if entry, _ := cache.Current(key).Get(cameraUID); entry.Status.Link != "offline" {
		t.Errorf("связь в индексе %q", entry.Status.Link)
	}

	// Разрыв: правка, сделанная, пока подписки нет, видна после переоткрытия.
	s.DisconnectEventChannels()
	post("/control/edit", `{"op":"rename","uid":"`+camera+`","name":"За разрывом"}`)
	hub.wait(t, func(c index.Change) bool { return c.UID == cameraUID && c.Type == index.ChangeChanged && !c.StatusOnly })
	if entry, _ := cache.Current(key).Get(cameraUID); entry.Name != "За разрывом" || entry.Status.Link != "offline" {
		t.Errorf("после разрыва: имя %q, связь %q", entry.Name, entry.Status.Link)
	}
}

func buildFromNGP(conn *ngp.Conn) BuildFunc {
	return func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error) {
		snapshot, err := index.Load(ngp.WithToken(ctx, session.Token), conn)
		if err != nil {
			return nil, err
		}
		return index.Rebuild(snapshot, prev)
	}
}

func waitFor3s(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("условие не выполнилось за 3 с")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// TestPollPublishesShortChange — правка только short на другом экземпляре не даёт события NGP;
// опрос записей SharedKV доставляет её в поток за 3 с (ADR-008, «Опрос записей»).
func TestPollPublishesShortChange(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: "secret", EventHeartbeat: 200 * time.Millisecond})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	ctx := ngp.WithToken(t.Context(), session.Token)

	versions := unitver.New(unitver.Options{Poll: 100 * time.Millisecond})
	build := func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error) {
		return index.BuildVersioned(ngp.WithToken(ctx, session.Token), conn, conn, versions, prev)
	}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	store := &recStore{Cache: cache}
	hub := make(chanHub, 64)
	m := New(Options{Instance: "t", Source: conn, Store: store, Publisher: hub, Build: build, Versions: versions, KV: conn})
	t.Cleanup(m.Close)
	key := index.Key{Generation: 1}
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) {
		return build(ctx, session, nil)
	}); err != nil {
		t.Fatal(err)
	}
	m.Ensure(key, session)
	waitFor3s(t, func() bool { live, _ := store.lastLive(); return live })

	// Другой экземпляр правит только short: захват и итог в SharedKV, без ChangeConfig.
	cameraUID := extid.FromNGP(st.Cameras[0].VideoAP)
	before, _ := cache.Current(key).Get(cameraUID)
	recs, err := versions.ReadKeys(ctx, conn, []string{cameraUID})
	if err != nil {
		t.Fatal(err)
	}
	held, conflict, err := versions.Acquire(ctx, conn, recs, []string{cameraUID}, "other/1")
	if err != nil || conflict {
		t.Fatalf("Acquire: %v %v", err, conflict)
	}
	hashes, err := cache.Current(key).HashGroups(map[string]map[string]any{cameraUID: {"short": "9z"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := versions.Finish(ctx, conn, held, "other/1", map[string]unitver.Update{cameraUID: {
		Hashes: hashes[cameraUID], Props: map[string]any{"short": "9z"}, SetProps: true, Bump: true,
	}}); err != nil {
		t.Fatal(err)
	}

	got := hub.wait(t, func(c index.Change) bool { return c.UID == cameraUID && c.Type == index.ChangeChanged })
	if got.StatusOnly {
		t.Error("правка short пришла как смена состояния")
	}
	after, _ := cache.Current(key).Get(cameraUID)
	if after.Properties["short"] != "9z" || after.Version == before.Version {
		t.Fatalf("индекс после опроса: short %v, версия %q → %q", after.Properties["short"], before.Version, after.Version)
	}
	if _, n, _ := unitver.ParseVersion(after.Version); n != 2 {
		t.Fatalf("версия %q, ожидали n=2", after.Version)
	}
}

// БД-4 против поддельного NGP с SharedKV: переименование приходит в поток точечным путём,
// без пересборки, а версия совпадает с той, что даёт BuildVersioned.
func TestLiveRefreshAgainstFakeNGP(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: "secret", EventHeartbeat: 200 * time.Millisecond})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	control := httptest.NewServer(s.ControlHandler())
	t.Cleanup(control.Close)
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	versions := unitver.New(unitver.Options{Poll: time.Hour})
	var builds atomicCounter
	build := func(ctx context.Context, session ngp.Session, prev *index.Index) (*index.Index, error) {
		builds.add()
		return index.BuildVersioned(ngp.WithToken(ctx, session.Token), conn, conn, versions, prev)
	}
	refresh := func(ctx context.Context, session ngp.Session, idx *index.Index, req index.RefreshRequest) (index.Refresh, error) {
		return index.ReadRefresh(ngp.WithToken(ctx, session.Token), conn, conn, versions, idx, req)
	}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	store := &recStore{Cache: cache}
	hub := make(chanHub, 64)
	m := New(Options{Instance: "t", Source: conn, Store: store, Publisher: hub, Build: build, Refresh: refresh})
	t.Cleanup(m.Close)
	key := index.Key{Generation: 1}
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) {
		return build(ctx, session, nil)
	}); err != nil {
		t.Fatal(err)
	}
	m.Ensure(key, session)
	waitFor3s(t, func() bool { live, _ := store.lastLive(); return live })
	before := builds.get()

	camera := st.Cameras[0].VideoAP
	cameraUID := extid.FromNGP(camera)
	started := time.Now()
	resp, err := http.Post(control.URL+"/control/edit", "application/json",
		strings.NewReader(`{"op":"rename","uid":"`+camera+`","name":"Точечно"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	got := hub.wait(t, func(c index.Change) bool { return c.UID == cameraUID && c.Type == index.ChangeChanged })
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Errorf("событие → Change за %v, цель ≤ 1 с", elapsed)
	}
	if builds.get() != before || m.Stats().Refreshed == 0 {
		t.Fatalf("пересборок после правки %d, точечных %d: ожидали точечный путь", builds.get()-before, m.Stats().Refreshed)
	}
	entry, _ := cache.Current(key).Get(cameraUID)
	if entry.Name != "Точечно" || got.Version != entry.Version {
		t.Fatalf("индекс: имя %q, версия %q, в потоке %q", entry.Name, entry.Version, got.Version)
	}
	if _, n, ok := unitver.ParseVersion(entry.Version); !ok || n != 2 {
		t.Fatalf("версия %q, ожидали n=2 (правка мимо бакенда)", entry.Version)
	}
	rebuilt, err := build(t.Context(), session, cache.Current(key))
	if err != nil {
		t.Fatal(err)
	}
	if diff := index.Diff(cache.Current(key), rebuilt); len(diff) != 0 {
		t.Fatalf("точечный путь расходится с BuildVersioned: %+v", diff)
	}
}

type atomicCounter struct {
	mu sync.Mutex
	n  int
}

func (c *atomicCounter) add() { c.mu.Lock(); c.n++; c.mu.Unlock() }
func (c *atomicCounter) get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// Д1-1 сквозь поддельный NGP: AddNode и DropNode шлют пары типа 18. Живой индекс не показывает
// отказ узла и пересобирается: узел меняет членство (allocated), связь не уходит в offline.
func TestLiveDomainMembershipAgainstFakeNGP(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.FreeNodes) == 0 {
		t.Fatal("в наборе нет свободного узла")
	}
	free := st.FreeNodes[0].UID
	s := fakengp.New(fakengp.Options{Password: "secret", EventHeartbeat: 200 * time.Millisecond, NodeTransition: 300 * time.Millisecond})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	store := &recStore{Cache: cache}
	hub := make(chanHub, 256)
	m := New(Options{Instance: "t", Source: conn, Store: store, Publisher: hub, Build: buildFromNGP(conn)})
	t.Cleanup(m.Close)
	key := index.Key{Generation: 1}
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) {
		return buildFromNGP(conn)(ctx, session, nil)
	}); err != nil {
		t.Fatal(err)
	}
	m.Ensure(key, session)
	waitFor3s(t, func() bool { live, _ := store.lastLive(); return live })

	node := func() (index.Entry, bool) { return cache.Current(key).ByNGP("hosts/" + free) }
	allocated := func() bool {
		entry, ok := node()
		a, _ := entry.Properties["allocated"].(bool)
		return ok && a
	}
	before, ok := node()
	if !ok || allocated() {
		t.Fatalf("свободный узел %q до приёма: ok=%v allocated=%v", free, ok, allocated())
	}
	ctx := ngp.WithToken(t.Context(), session.Token)

	if status, err := conn.AddNode(ctx, free, nil); err != nil || status != "OK" {
		t.Fatalf("AddNode: %q %v", status, err)
	}
	waitFor3s(t, allocated)
	if status, err := conn.DropNode(ctx, free); err != nil || status != "OK" {
		t.Fatalf("DropNode: %q %v", status, err)
	}
	waitFor3s(t, func() bool { _, ok := node(); return ok && !allocated() })

	after, _ := node()
	if after.Status.Link != before.Status.Link {
		t.Errorf("связь узла после приёма и исключения: %q, было %q", after.Status.Link, before.Status.Link)
	}
	for {
		select {
		case changes := <-hub:
			for _, c := range changes {
				if c.StatusOnly && c.UID == after.UID {
					t.Errorf("смена членства ушла в поток как смена связи: %+v", c)
				}
			}
			continue
		default:
		}
		break
	}
}

// TestLiveNodeOfflineAgainstFakeNGP — отказ и возврат узла (О1-1, В-А1): по HOST_STOPPED узел offline,
// его камеры unknown (В-И2); HOST_FORBIDDEN держит узел не online; по событию без status (HOST_STARTED)
// узел online, а связь камер возвращает пересборка (Л-5).
func TestLiveNodeOfflineAgainstFakeNGP(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: "secret", EventHeartbeat: 200 * time.Millisecond, NodeReturnForbidden: 300 * time.Millisecond})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	control := httptest.NewServer(s.ControlHandler())
	t.Cleanup(control.Close)
	session, err := conn.Authenticate(t.Context(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	store := &recStore{Cache: cache}
	hub := make(chanHub, 256)
	m := New(Options{Instance: "t", Source: conn, Store: store, Publisher: hub, Build: buildFromNGP(conn)})
	t.Cleanup(m.Close)
	key := index.Key{Generation: 1}
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) {
		return buildFromNGP(conn)(ctx, session, nil)
	}); err != nil {
		t.Fatal(err)
	}
	m.Ensure(key, session)
	waitFor3s(t, func() bool { live, _ := store.lastLive(); return live })

	nodeOffline := func(offline bool) {
		t.Helper()
		body := `{"node":"` + st.Cameras[0].NodeUID + `","offline":false}`
		if offline {
			body = `{"node":"` + st.Cameras[0].NodeUID + `","offline":true}`
		}
		resp, err := http.Post(control.URL+"/control/node-offline", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("node-offline: %d", resp.StatusCode)
		}
	}
	link := func(ngpUID string) string {
		t.Helper()
		entry, ok := cache.Current(key).ByNGP(ngpUID)
		if !ok {
			t.Fatalf("%s нет в индексе", ngpUID)
		}
		return entry.Status.Link
	}
	nodeUID := "hosts/" + st.Cameras[0].NodeUID
	camera := st.Cameras[0].VideoAP
	cameraBefore := link(camera)
	if got := link(nodeUID); got != "online" || cameraBefore == "unknown" {
		t.Fatalf("до отказа: узел %q, камера %q", got, cameraBefore)
	}

	nodeOffline(true)
	waitFor3s(t, func() bool { return link(nodeUID) == "offline" && link(camera) == "unknown" })

	nodeOffline(false)
	waitFor3s(t, func() bool { return link(nodeUID) == "unknown" }) // HOST_FORBIDDEN
	if got := link(camera); got != "unknown" {
		t.Errorf("камера в окне FORBIDDEN: %q, ждали unknown", got)
	}
	waitFor3s(t, func() bool { return link(nodeUID) == "online" && link(camera) == cameraBefore })
}
