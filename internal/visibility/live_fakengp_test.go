package visibility_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/live"
	"configurator-backend/internal/ngp"
)

// manualClock — часы live, которые двигает тест; срабатывают таймеры со сроком не позже now.
type manualClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*manualTimer
}

type manualTimer struct {
	clock   *manualClock
	at      time.Time
	c       chan time.Time
	stopped bool
	fired   bool
}

func (t *manualTimer) C() <-chan time.Time { return t.c }
func (t *manualTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.stopped = true
	return !t.fired
}

func (c *manualClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }

func (c *manualClock) NewTimer(d time.Duration) live.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &manualTimer{clock: c, at: c.now.Add(d), c: make(chan time.Time, 1)}
	c.timers = append(c.timers, t)
	return t
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for _, t := range c.timers {
		if !t.stopped && !t.fired && !t.at.After(c.now) {
			t.fired = true
			t.c <- c.now
		}
	}
}

func controlPost(t *testing.T, h http.Handler, path, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
	if rec.Code/100 != 2 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
	}
}

// ФВ-6, проверки 4.3 (строки 4, 5): ACL камеры меняется в подделке — событие 44 через живую подписку
// сбрасывает набор; потерянное 44 ловит сверка раз в 10 мин (К-14).
func TestLiveEventsResetScopeWithFakeNGP(t *testing.T) {
	env := newFakeEnv(t)
	env.setDefaultAccess(t, ngp.CameraFull)
	store := env.store(t)
	uid := extid.FromNGP(env.camera.VideoAP)
	scope := ready(t, store, env.user)
	waitFor(t, func() bool { return scope.Visible(uid) })

	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	key := index.Key{Generation: 1}
	build := func(context.Context, ngp.Session, *index.Index) (*index.Index, error) { return env.idx, nil }
	if _, err := cache.Get(t.Context(), key, func(ctx context.Context) (*index.Index, error) { return build(ctx, env.system, nil) }); err != nil {
		t.Fatal(err)
	}
	var arms atomic.Int32
	clock := &manualClock{now: time.Now()}
	m := live.New(live.Options{
		Instance: "vis", Source: env.conn, Store: cache, Build: build, Clock: clock, Silence: time.Hour,
		Observe: func(ev ngp.Event) {
			if ev.Kind == ngp.KindArm {
				arms.Add(1)
			}
			store.Observe(ev)
		},
		OnAudit: store.Audit,
	})
	t.Cleanup(m.Close)
	m.Ensure(key, env.system)
	// Снимок типа 21 при открытии PullEvents — признак, что подписка принимает события.
	waitFor(t, func() bool { return arms.Load() > 0 })

	setCamera := func(access ngp.CameraAccess) {
		t.Helper()
		failed, err := env.conn.SetObjectPermissions(env.ctx, "", map[string]ngp.ObjectsPermissions{
			fakeRoleID: {CameraAccess: map[string]ngp.CameraAccess{env.camera.VideoAP: access}},
		})
		if err != nil || len(failed) != 0 {
			t.Fatalf("SetObjectPermissions: %v, %v", failed, err)
		}
	}

	setCamera(ngp.CameraForbid)
	waitFor(t, func() bool { return !scope.Visible(uid) })

	controlPost(t, env.server.ControlHandler(), "/control/events/drop-next", `{"type":44}`)
	setCamera(ngp.CameraFull)
	time.Sleep(200 * time.Millisecond)
	if scope.Visible(uid) {
		t.Fatal("событие 44 потеряно, а набор всё равно перечитан: проверка сверки ничего не доказывает")
	}
	clock.Advance(live.DefaultAudit)
	waitFor(t, func() bool { return scope.Visible(uid) })
}
