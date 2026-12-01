package ptz_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	ptzpb "configurator-backend/gen/ngp/axxonsoft/bl/ptz"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/ptz"
	"configurator-backend/tests/fakengp"
)

const (
	testPassword = "ptz-test-pass-not-a-secret"
	testCamera   = "30000013-0000-4000-8000-000000000000"
	telemetryAP  = "hosts/Node1/DeviceIpint.6/TelemetryControl.0"
)

type clock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*timer
}

type timer struct {
	clock *clock
	ch    chan time.Time
	at    time.Time
}

func newClock() *clock {
	return &clock{now: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) NewTimer(d time.Duration) ptz.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &timer{clock: c, ch: make(chan time.Time, 1), at: c.now.Add(d)}
	if d <= 0 {
		t.at = time.Time{}
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (t *timer) C() <-chan time.Time { return t.ch }

func (t *timer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.at.IsZero() {
		return false
	}
	t.at = time.Time{}
	return true
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	for _, timer := range c.timers {
		if !timer.at.IsZero() && !timer.at.After(c.now) {
			timer.at = time.Time{}
			timer.ch <- c.now
		}
	}
}

type leaseEnv struct {
	service *ptz.Service
	conn    *ngp.Conn
	clock   *clock
	server  *fakengp.Server
	calls   chan string
}

func newLeaseEnv(t *testing.T) *leaseEnv {
	t.Helper()
	clock := newClock()
	server := fakengp.New(fakengp.Options{
		Password: testPassword,
		Now:      clock.Now,
		Users: []fakengp.User{
			{ID: "root-id", Login: "root", Enabled: true},
			{ID: "other-id", Login: "other", Enabled: true},
		},
	})
	calls := make(chan string, 32)
	dial, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) { return dial(ctx, address) }),
		grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if method == ptzpb.TelemetryService_ReleaseSessionId_FullMethodName || method == ptzpb.TelemetryService_KeepAlive_FullMethodName {
				calls <- method
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	service := ptz.New(conn, conn, clock)
	env := &leaseEnv{service: service, conn: conn, clock: clock, server: server, calls: calls}
	t.Cleanup(func() {
		service.Close()
		conn.Close()
		stop()
	})
	return env
}

func (e *leaseEnv) login(t *testing.T, login string) (context.Context, ngp.Session) {
	t.Helper()
	session, err := e.conn.Authenticate(t.Context(), login, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return ngp.WithToken(t.Context(), session.Token), session
}

func (e *leaseEnv) waitTimer(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		e.clock.mu.Lock()
		count := len(e.clock.timers)
		e.clock.mu.Unlock()
		if count > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("цикл аренды не создал таймер")
		}
		time.Sleep(time.Millisecond)
	}
}

func (e *leaseEnv) waitCall(t *testing.T, method string) {
	t.Helper()
	deadline := time.NewTimer(time.Second)
	defer deadline.Stop()
	for {
		select {
		case got := <-e.calls:
			if got == method {
				return
			}
		case <-deadline.C:
			t.Fatalf("вызов %s не выполнен", method)
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		}
	}
}

func TestPtzLeaseTTL(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, session := env.login(t, "root")
	lease, err := env.service.Lease(ctx, session, ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}, ptz.Speeds{Pan: 0.5, Tilt: -0.5}, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if want := env.clock.Now().Add(3 * time.Second); !lease.ExpiresAt.Equal(want) {
		t.Fatalf("expiresAt = %s, want %s", lease.ExpiresAt, want)
	}
}

func TestPtzLeaseExpiryReleases(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, session := env.login(t, "root")
	if _, err := env.service.Lease(ctx, session, ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}, ptz.Speeds{Pan: 1}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	env.clock.Advance(2 * time.Second)
	env.waitCall(t, ptzpb.TelemetryService_ReleaseSessionId_FullMethodName)
}

func TestPtzSpeedRange(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, session := env.login(t, "root")
	for _, speeds := range []ptz.Speeds{{Pan: 2}, {Tilt: -1.1}, {Zoom: 1.01}, {Focus: -2}, {Iris: 2}} {
		_, err := env.service.Lease(ctx, session, ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}, speeds, time.Second)
		if !errors.Is(err, ptz.ErrSpeedRange) {
			t.Errorf("Lease(%+v): %v, want ErrSpeedRange", speeds, err)
		}
	}
	if got := env.server.Calls()[ptzpb.TelemetryService_AcquireSessionId_FullMethodName]; got != 0 {
		t.Fatalf("AcquireSessionId при неверной скорости: %d", got)
	}
}

func TestPtzLeaseOtherUserRefused(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, session := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if _, err := env.service.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	otherCtx, other := env.login(t, "other")
	_, err := env.service.Lease(otherCtx, other, camera, ptz.Speeds{Tilt: 1}, time.Second)
	if !errors.Is(err, ptz.ErrSessionUnavailable) {
		t.Fatalf("вторая аренда: %v, want ErrSessionUnavailable", err)
	}
}

func TestPtzLeaseKeepAlive(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, session := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if _, err := env.service.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	env.clock.Advance(6 * time.Second)
	if _, err := env.service.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	env.clock.Advance(3 * time.Second)
	env.waitCall(t, ptzpb.TelemetryService_KeepAlive_FullMethodName)
}

func TestPtzLeaseRenewedByOtherInstance(t *testing.T) {
	env := newLeaseEnv(t)
	serviceB := ptz.New(env.conn, env.conn, env.clock)
	t.Cleanup(serviceB.Close)
	ctx, session := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if _, err := env.service.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := serviceB.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 4*time.Second); err != nil {
		t.Fatal(err)
	}

	env.clock.Advance(2 * time.Second)
	env.waitCall(t, ptzpb.TelemetryService_KeepAlive_FullMethodName)
	if got := env.server.Calls()[ptzpb.TelemetryService_ReleaseSessionId_FullMethodName]; got != 0 {
		t.Fatalf("Release после продления другим экземпляром = %d, want 0", got)
	}

	env.clock.Advance(2 * time.Second)
	env.waitCall(t, ptzpb.TelemetryService_ReleaseSessionId_FullMethodName)
	select {
	case method := <-env.calls:
		if method == ptzpb.TelemetryService_ReleaseSessionId_FullMethodName {
			t.Fatal("два экземпляра освободили одну аренду")
		}
	case <-time.After(50 * time.Millisecond):
	}
	if got := env.server.Calls()[ptzpb.TelemetryService_ReleaseSessionId_FullMethodName]; got != 1 {
		t.Fatalf("Release по сроку последнего продления = %d, want 1", got)
	}
}

type keepAliveBlocker struct {
	*ngp.Conn
	accessPoint string
	started     chan struct{}
	unblock     chan struct{}
}

func (b *keepAliveBlocker) TelemetryKeepAlive(ctx context.Context, accessPoint string, sessionID int32) (bool, time.Time, error) {
	if accessPoint == b.accessPoint {
		b.started <- struct{}{}
		<-b.unblock
	}
	return b.Conn.TelemetryKeepAlive(ctx, accessPoint, sessionID)
}

func TestPtzCamerasIndependent(t *testing.T) {
	env := newLeaseEnv(t)
	blocker := &keepAliveBlocker{Conn: env.conn, accessPoint: telemetryAP, started: make(chan struct{}, 1), unblock: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(blocker.unblock) }) }
	t.Cleanup(release)
	service := ptz.New(blocker, env.conn, env.clock)
	t.Cleanup(service.Close)
	ctx, session := env.login(t, "root")
	first := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if _, err := service.Lease(ctx, session, first, ptz.Speeds{Pan: 1}, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	env.waitTimer(t)
	env.clock.Advance(4 * time.Second)
	select {
	case <-blocker.started:
	case <-time.After(time.Second):
		t.Fatal("KeepAlive первой камеры не начался")
	}

	second := ptz.Camera{UID: "30000014-0000-4000-8000-000000000000", AccessPoint: "hosts/Node1/DeviceIpint.7/TelemetryControl.0"}
	done := make(chan error, 1)
	go func() {
		_, err := service.Lease(ctx, session, second, ptz.Speeds{Tilt: 1}, 2*time.Second)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(200 * time.Millisecond):
		release()
		<-done
		t.Fatal("Lease второй камеры ждёт KeepAlive первой")
	}
}

type renewingKV struct {
	*ngp.Conn
	mu    sync.Mutex
	armed bool
	reads int
	renew func()
}

func (k *renewingKV) KVGet(ctx context.Context, records []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	k.mu.Lock()
	k.reads++
	renew := k.armed && k.reads == 2
	k.mu.Unlock()
	if renew {
		k.renew()
	}
	return k.Conn.KVGet(ctx, records, stripped)
}

func TestPtzLeaseRenewedBetweenStopReadAndCAS(t *testing.T) {
	env := newLeaseEnv(t)
	kv := &renewingKV{Conn: env.conn}
	serviceA := ptz.New(env.conn, kv, env.clock)
	serviceB := ptz.New(env.conn, env.conn, env.clock)
	t.Cleanup(serviceA.Close)
	t.Cleanup(serviceB.Close)
	ctx, session := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if _, err := serviceA.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	env.waitTimer(t)
	renewed := make(chan error, 1)
	kv.mu.Lock()
	kv.armed = true
	kv.reads = 0
	kv.renew = func() {
		_, err := serviceB.Lease(ctx, session, camera, ptz.Speeds{Pan: 1}, 5*time.Second)
		renewed <- err
	}
	kv.mu.Unlock()

	env.clock.Advance(4 * time.Second)
	if err := <-renewed; err != nil {
		t.Fatal(err)
	}
	select {
	case method := <-env.calls:
		if method == ptzpb.TelemetryService_ReleaseSessionId_FullMethodName {
			t.Fatal("экземпляр A завершил аренду, продлённую перед его CAS")
		}
	case <-time.After(50 * time.Millisecond):
	}
	env.clock.Advance(5 * time.Second)
	env.waitCall(t, ptzpb.TelemetryService_ReleaseSessionId_FullMethodName)
}
