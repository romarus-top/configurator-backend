package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/standreset"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const devPassword = "test-pass-not-a-secret"

// stubSessions — тестовая реализация Sessions: вход «уже выполнен», NGP не нужен.
type stubSessions struct{}

func (stubSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ctx, ngp.Session{Token: "test-token", Login: "root"})
}

// restartableFake — поддельный NGP в памяти, который можно «перезапустить»
// с пустым хранилищем токенов; Authenticate считает счётчик вызовов AuthenticateEx2.
type restartableFake struct {
	mu   sync.Mutex
	dial func(context.Context, string) (net.Conn, error)
	stop func()
	auth atomic.Int32
	// authHook, если задан, вызывается перед каждым AuthenticateEx2; ошибка срывает вход.
	authHook func(ctx context.Context, n int32) error
	// conns — соединения клиента с «NGP», открытые через dial (под mu).
	conns []*trackedConn
	// ttl — срок токена поддельного NGP; 0 — значение по умолчанию (300 с).
	ttl time.Duration
	now func() time.Time
	// passwords — свои пароли отдельных логинов (fakengp.Options.Passwords).
	passwords map[string]string
	server    *fakengp.Server
	// renewHook, если задан, вызывается перед RenewSession2; ошибка срывает продление.
	renewHook func(ctx context.Context) error
	// tzHook, если задан, вызывается перед GetTimeZone; ошибка срывает вызов.
	tzHook func(ctx context.Context) error
}

// trackedConn запоминает, что клиент закрыл соединение (то есть заметил обрыв).
type trackedConn struct {
	net.Conn
	closed chan struct{}
	once   sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// start поднимает (или перезапускает) поддельный NGP и, если старый работал, ждёт, пока
// клиент заметит обрыв старого соединения. Без ожидания запрос сразу после перезапуска
// мог уйти в мёртвое соединение и получить Unavailable (флак TestMeAfterNGPRestartRelogsInOnce).
func (f *restartableFake) start(t *testing.T) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: devPassword, Passwords: f.passwords, TokenTTL: f.ttl, Now: f.now})
	s.Load(st)
	dial, stop := fakengp.ServeBufconn(s)
	f.mu.Lock()
	old := f.stop
	oldConns := append([]*trackedConn(nil), f.conns...)
	f.dial, f.stop = dial, stop
	f.server = s
	f.mu.Unlock()
	if old == nil {
		return
	}
	old()
	for _, c := range oldConns {
		select {
		case <-c.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("клиент не заметил остановку старого поддельного NGP за 5 с")
		}
	}
}

func (f *restartableFake) conn(t *testing.T) *ngp.Conn {
	t.Helper()
	counter := func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if method == authpb.AuthenticationService_AuthenticateEx2_FullMethodName {
			n := f.auth.Add(1)
			if f.authHook != nil {
				if err := f.authHook(ctx, n); err != nil {
					return err
				}
			}
		}
		if method == tzpb.TimeZoneManager_GetTimeZone_FullMethodName && f.tzHook != nil {
			if err := f.tzHook(ctx); err != nil {
				return err
			}
		}
		if method == authpb.AuthenticationService_RenewSession2_FullMethodName && f.renewHook != nil {
			if err := f.renewHook(ctx); err != nil {
				return err
			}
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
	c, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, a string) (net.Conn, error) {
			f.mu.Lock()
			d := f.dial
			f.mu.Unlock()
			nc, err := d(ctx, a)
			if err != nil {
				return nil, err
			}
			tc := &trackedConn{Conn: nc, closed: make(chan struct{})}
			f.mu.Lock()
			f.conns = append(f.conns, tc)
			f.mu.Unlock()
			return tc, nil
		}),
		grpc.WithChainUnaryInterceptor(counter))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestDevLoginOffByDefaultReturns401(t *testing.T) {
	h, _ := newTestServerWith(t, Deps{})
	for _, p := range []string{"/me", "/reference", "/stream"} {
		wantProblem(t, doReq(h, "GET", p, ""), http.StatusUnauthorized, "UNAUTHORIZED")
	}
}

func TestDevLoginUndeclaredStaysNoRoute(t *testing.T) {
	h, _ := newTestServerWith(t, Deps{})
	wantProblem(t, doReq(h, "POST", "/domains/x/discovery", ""), 404, "NO_ROUTE")
}

func TestDevLoginOnUsesEnvCredentials(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now)
	for i := 0; i < 2; i++ {
		err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
			if s.Login != "root" {
				t.Errorf("Login = %q, ожидали root", s.Login)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
}

func TestDevLoginRenewsBeforeExpiry(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 5 * time.Minute, now: func() time.Time { return now }}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now })
	var old ngp.Session
	if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
		old = s
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Minute) // ровно 60 с до ExpiresAt

	var renewed ngp.Session
	if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
		renewed = s
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if renewed.Token == "" || renewed.Token == old.Token {
		t.Error("запрос не получил новый токен")
	}
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
	if n := f.server.Calls()[authpb.AuthenticationService_RenewSession2_FullMethodName]; n != 1 {
		t.Errorf("RenewSession2 вызван %d раз, ожидали 1", n)
	}
}

func TestDevLoginReauthenticatesOnce(t *testing.T) {
	var f restartableFake
	f.start(t)
	c := f.conn(t)
	d := NewDevLogin(c, "root", devPassword, time.Now)
	// fn ходит в NGP по-настоящему: ListUnits требует токен.
	use := func(ctx context.Context, _ ngp.Session) error {
		_, err := c.Config().ListUnits(ctx, &configpb.ListUnitsRequest{})
		return err
	}
	if err := d.Do(t.Context(), use); err != nil {
		t.Fatal(err)
	}
	f.start(t) // новый поддельный NGP без токенов
	if err := d.Do(t.Context(), use); err != nil {
		t.Fatalf("после перезапуска NGP: %v", err)
	}
	if n := f.auth.Load(); n != 2 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 2", n)
	}

	// Постоянный UNAUTHENTICATED: ровно две попытки fn и ошибка.
	var tries int
	err := d.Do(t.Context(), func(context.Context, ngp.Session) error {
		tries++
		return status.Error(codes.Unauthenticated, "всегда")
	})
	if !ngp.IsUnauthenticated(err) {
		t.Errorf("err = %v, ожидали UNAUTHENTICATED", err)
	}
	if tries != 2 {
		t.Errorf("fn вызвана %d раз, ожидали 2", tries)
	}
}

func TestDevLoginPropagatesOtherErrors(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now)
	boom := errors.New("boom")
	var tries int
	err := d.Do(t.Context(), func(context.Context, ngp.Session) error { tries++; return boom })
	if !errors.Is(err, boom) || tries != 1 {
		t.Errorf("err = %v, tries = %d", err, tries)
	}
}

func TestDevLoginWrongPasswordReturnsProblem(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", "wrong", time.Now)
	err := d.Do(t.Context(), func(context.Context, ngp.Session) error { return nil })
	p := ngp.ToProblem(err)
	if p == nil || p.Status != 401 || p.Code != "UNAUTHORIZED" {
		t.Fatalf("err = %v", err)
	}
}

func TestDevLoginSingleLoginForParallelCalls(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = d.Do(context.Background(), func(context.Context, ngp.Session) error { return nil })
		}()
	}
	wg.Wait()
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
}

func TestMeWhenNGPDownReturns503Fast(t *testing.T) {
	c, err := ngp.Dial(ngp.Config{Addr: "127.0.0.1:1", ServerName: "localhost", CallTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h, _ := newTestServerWith(t, Deps{Sessions: NewDevLogin(c, "root", devPassword, time.Now), Conn: c})
	start := time.Now()
	rec := doReq(h, "GET", "/me", "")
	wantProblem(t, rec, 503, "UPSTREAM_UNAVAILABLE")
	if d := time.Since(start); d > 3500*time.Millisecond {
		t.Errorf("ответ за %v, ожидали не больше 3,5 с", d)
	}
}

func okFn(context.Context, ngp.Session) error { return nil }

// Ждавший берёт годный токен, выданный соседом, а не чужую ошибку.
func TestDevLoginWaiterPrefersCachedTokenOverOldFailure(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now).(*devLogin)
	d.sem <- struct{}{} // «вход» идёт
	res := make(chan error, 1)
	go func() { res <- d.Do(context.Background(), okFn) }()
	time.Sleep(50 * time.Millisecond)
	d.mu.Lock()
	d.lastErr = errors.New("чужая ошибка")
	d.failures.Add(1)
	d.cached = &ngp.Session{Token: "t", ExpiresAt: time.Now().Add(time.Hour)}
	d.mu.Unlock()
	<-d.sem
	if err := <-res; err != nil {
		t.Fatalf("err = %v, ожидали успех по токену соседа", err)
	}
}

// Отмена запроса клиентом во время входа не раздаётся ждавшим.
func TestDevLoginCancelledLoginIsNotSharedWithWaiters(t *testing.T) {
	var f restartableFake
	f.start(t)
	entered := make(chan struct{})
	f.authHook = func(ctx context.Context, n int32) error {
		if n == 1 {
			close(entered)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now)
	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() { errA <- d.Do(ctxA, okFn) }()
	<-entered
	errB := make(chan error, 1)
	go func() { errB <- d.Do(context.Background(), okFn) }()
	time.Sleep(50 * time.Millisecond)
	cancelA()
	if err := <-errA; err == nil {
		t.Error("A: ожидали ошибку отмены")
	}
	if err := <-errB; err != nil {
		t.Fatalf("B: %v, ожидали успех от исправного NGP", err)
	}
}

// Ожидание очереди на вход ограничено контекстом клиента.
func TestDevLoginWaitHonoursContext(t *testing.T) {
	var f restartableFake
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now).(*devLogin)
	d.sem <- struct{}{}
	defer func() { <-d.sem }()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := d.Do(ctx, okFn); err == nil || time.Since(start) > time.Second {
		t.Fatalf("err = %v за %v", err, time.Since(start))
	}
}

// Срок токена 0 (expires_in 0, expires_at не в будущем): вход не повторяется на
// каждый запрос, токен живёт до первого UNAUTHENTICATED.
func TestDevLoginZeroTTLLogsInOnce(t *testing.T) {
	f := restartableFake{ttl: time.Nanosecond}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, time.Now)
	noop := func(context.Context, ngp.Session) error { return nil }
	for i := 0; i < 2; i++ {
		if err := d.Do(t.Context(), noop); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.auth.Load(); n != 1 {
		t.Fatalf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
	// Отказ NGP по-прежнему ведёт к одному повторному входу.
	calls := 0
	err := d.Do(t.Context(), func(context.Context, ngp.Session) error {
		calls++
		if calls == 1 {
			return status.Error(codes.Unauthenticated, "expired auth token")
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("err = %v, вызовов %d", err, calls)
	}
	if n := f.auth.Load(); n != 2 {
		t.Fatalf("после UNAUTHENTICATED AuthenticateEx2 вызван %d раз, ожидали 2", n)
	}
}

// Срок короче запаса 60 с: токен используется до ExpiresAt, затем продление
// получает UNAUTHENTICATED, и З-1 входит паролем.
func TestDevLoginFallsBackToLoginWhenExpired(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 10 * time.Second, now: func() time.Time { return now }}
	f.start(t)
	renewCalls := 0
	f.renewHook = func(context.Context) error {
		renewCalls++
		return nil
	}
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now })
	noop := func(context.Context, ngp.Session) error { return nil }
	for i := 0; i < 2; i++ {
		if err := d.Do(t.Context(), noop); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.auth.Load(); n != 1 {
		t.Fatalf("до ExpiresAt AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
	now = now.Add(11 * time.Second)
	if err := d.Do(t.Context(), noop); err != nil {
		t.Fatal(err)
	}
	if n := f.auth.Load(); n != 2 {
		t.Fatalf("после ExpiresAt AuthenticateEx2 вызван %d раз, ожидали 2", n)
	}
	if renewCalls != 1 {
		t.Fatalf("RenewSession2 вызван %d раз, ожидали 1", renewCalls)
	}
}

func TestDevLoginSingleRenewForParallelCalls(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 5 * time.Minute, now: func() time.Time { return now }}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now })
	if err := d.Do(t.Context(), okFn); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Minute)

	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- d.Do(context.Background(), okFn)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("запрос на границе срока: %v", err)
		}
	}
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
	if n := f.server.Calls()[authpb.AuthenticationService_RenewSession2_FullMethodName]; n != 1 {
		t.Errorf("RenewSession2 вызван %d раз, ожидали 1", n)
	}
}

func TestDevLoginRenewUserLockedReturns403AndRelogins(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 5 * time.Minute, now: func() time.Time { return now }}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now })
	var old ngp.Session
	if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
		old = s
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.server.Load(&fakengp.Store{Users: []fakengp.User{
		{ID: old.UserID, Login: old.Login, Enabled: false},
	}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Minute)

	calls := 0
	err := d.Do(t.Context(), func(context.Context, ngp.Session) error {
		calls++
		return nil
	})
	if p := ngp.ToProblem(err); p == nil || p.Status != 403 || p.Code != "PERMISSION_DENIED" {
		t.Fatalf("err = %v, ожидали 403 PERMISSION_DENIED", err)
	}
	if calls != 0 {
		t.Errorf("запрос выполнен с токеном заблокированной учётки %d раз", calls)
	}
	if n := f.auth.Load(); n != 1 {
		t.Fatalf("до повторного входа AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}

	if err := f.server.Load(&fakengp.Store{Users: []fakengp.User{
		{ID: old.UserID, Login: old.Login, Enabled: true},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Do(t.Context(), okFn); err != nil {
		t.Fatalf("следующий запрос после разблокировки: %v", err)
	}
	if n := f.auth.Load(); n != 2 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 2", n)
	}
}

func TestDevLoginRenewUnavailableKeepsToken(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 5 * time.Minute, now: func() time.Time { return now }}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now }).(*devLogin)
	var logs bytes.Buffer
	oldLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(oldLogger) })
	var old ngp.Session
	if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
		old = s
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(4 * time.Minute)
	renewCalls := 0
	f.renewHook = func(context.Context) error {
		renewCalls++
		return status.Error(codes.Unavailable, "NGP недоступен")
	}

	var used ngp.Session
	if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
		used = s
		return nil
	}); err != nil {
		t.Fatalf("запрос с живым токеном после сбоя продления: %v", err)
	}
	if used.Token != old.Token {
		t.Error("после сбоя продления запрос не использовал текущий токен")
	}
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
	if n := d.failures.Load(); n != 0 {
		t.Errorf("счётчик неудач = %d, ожидали 0", n)
	}
	if renewCalls != 1 {
		t.Fatalf("попыток продления = %d, ожидали 1", renewCalls)
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("WARN записей = %d, ожидали 1; журнал: %s", n, logs.String())
	}
	if !strings.Contains(logs.String(), "продление не удалось, используется текущий токен до "+old.ExpiresAt.Format(time.RFC3339)) {
		t.Errorf("нет WARN о текущем токене и сроке; журнал: %s", logs.String())
	}
	if strings.Contains(logs.String(), old.Token) || strings.Contains(logs.String(), devPassword) {
		t.Error("токен или пароль попал в журнал")
	}

	if err := d.Do(t.Context(), okFn); err != nil {
		t.Fatalf("запрос во время паузы повтора: %v", err)
	}
	if renewCalls != 1 {
		t.Fatalf("во время паузы попыток продления = %d, ожидали 1", renewCalls)
	}
	now = now.Add(5 * time.Second)
	f.renewHook = func(context.Context) error {
		renewCalls++
		return nil
	}
	if err := d.Do(t.Context(), okFn); err != nil {
		t.Fatalf("повтор продления после паузы: %v", err)
	}
	if renewCalls != 2 {
		t.Errorf("после паузы попыток продления = %d, ожидали 2", renewCalls)
	}
	if n := f.server.Calls()[authpb.AuthenticationService_RenewSession2_FullMethodName]; n != 1 {
		t.Errorf("после восстановления NGP RenewSession2 вызван %d раз, ожидали 1", n)
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("после успешного повтора WARN записей = %d, ожидали 1", n)
	}
}

type stubStandState struct {
	calls      int
	generation uint64
	actor      string
	unread     int
	summaryOff bool
	err        error
}

func (s *stubStandState) State(context.Context) (standreset.State, error) {
	s.calls++
	return standreset.State{
		Generation: s.generation, Actor: s.actor, Unread: s.unread, SummaryOff: s.summaryOff,
	}, s.err
}

func TestDevLoginUsesStandActor(t *testing.T) {
	var f restartableFake
	f.start(t)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	d := NewStandDevLogin(f.conn(t), "root", devPassword, ActAsPasswords{}, time.Now, stand)

	assertLogin := func(want string) {
		t.Helper()
		if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
			if s.Login != want {
				t.Errorf("Login = %q, ожидали %q", s.Login, want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	reset := func(actor string) {
		t.Helper()
		if err := stand.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
	}
	reset("admin")
	assertLogin("admin")
	assertLogin("admin")
	reset("root")
	assertLogin("root")
	reset("admin")
	assertLogin("admin")
	if n := f.auth.Load(); n != 2 {
		t.Fatalf("AuthenticateEx2 вызван %d раз, ожидали 2: токен каждого логина кэшируется отдельно", n)
	}
}

// ПЗ-К1: исполнитель операции входит как автор (DoAs) вне HTTP-запроса. Контекст fn несёт поколение стенда,
// как у Do: иначе индекс шагов берётся по ключу поколения 0 (cachedIndexSource.Index) — устаревший.
// Логин остаётся автором, а не пользователем стенда.
func TestDevLoginDoAsCarriesStandGeneration(t *testing.T) {
	var f restartableFake
	f.start(t)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	if err := stand.Reset(t.Context(), "one-domain", nil, "admin"); err != nil {
		t.Fatal(err)
	}
	state, err := stand.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if state.Generation == 0 {
		t.Fatal("сброс стенда не поднял поколение")
	}
	d := NewStandDevLogin(f.conn(t), "root", devPassword, ActAsPasswords{}, time.Now, stand).(*devLogin)
	if err := d.DoAs(t.Context(), "root", func(ctx context.Context, s ngp.Session) error {
		if s.Login != "root" {
			t.Errorf("Login = %q, ожидали автора root", s.Login)
		}
		if got := standGeneration(ctx); got != state.Generation {
			t.Errorf("поколение в контексте DoAs = %d, ожидали %d", got, state.Generation)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// На стенде у второго администратора свой пароль (В-82): actAs входит с ним, учётка З-1 — со своим.
func TestDevLoginActAsOwnPassword(t *testing.T) {
	const actAsPassword = "actas-pass-not-a-secret"
	f := restartableFake{passwords: map[string]string{"admin": actAsPassword}}
	f.start(t)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	d := NewStandDevLogin(f.conn(t), "root", devPassword, ActAsPasswords{Default: actAsPassword}, time.Now, stand)
	for _, actor := range []string{"admin", "root"} {
		if err := stand.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
		if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
			if s.Login != actor {
				t.Errorf("Login = %q, ожидали %q", s.Login, actor)
			}
			return nil
		}); err != nil {
			t.Fatalf("вход %s: %v", actor, err)
		}
	}
}

// Б-3 (решение владельца 2026-11-30): пароль на каждый логин стенда. actAs входит с паролем своего
// логина; логин без своего пароля — с общим паролем actAs (В-82), без него — с паролем З-1.
func TestDevLoginActAsPasswordPerLogin(t *testing.T) {
	f := restartableFake{passwords: map[string]string{"admin": "admin-pass-not-a-secret", "ivan": "ivan-pass-not-a-secret"}}
	f.start(t)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	d := NewStandDevLogin(f.conn(t), "root", devPassword, ActAsPasswords{
		ByLogin: map[string]string{"admin": "admin-pass-not-a-secret", "ivan": "ivan-pass-not-a-secret"},
	}, time.Now, stand)
	for _, actor := range []string{"admin", "ivan", "olga", "root"} {
		if err := stand.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
		if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
			if s.Login != actor {
				t.Errorf("Login = %q, ожидали %q", s.Login, actor)
			}
			return nil
		}); err != nil {
			t.Fatalf("вход %s: %v", actor, err)
		}
	}
}

// С-Н5 доводки 0.11.1: набор заводит пользователей без пароля (В-140). Вход actAs под пользователем
// набора (olga), который не удался, задаёт ему пароль набора учёткой З-1 и повторяется; общий пароль
// actAs (Default) — у учёток desired.json (admin), их пароли вход не трогает.
func TestDevLoginActAsFixtureUserPassword(t *testing.T) {
	const fixturePassword = "Fixture-pass-not-a-secret-1"
	logins, err := standreset.FixtureLogins(data.OneDomain, nil, []string{"root", "admin"})
	if err != nil {
		t.Fatal(err)
	}
	f := restartableFake{passwords: map[string]string{"olga": "Changed-by-test-2", "admin": "admin-pass-not-a-secret"}}
	f.start(t)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	d := NewStandDevLogin(f.conn(t), "root", devPassword, ActAsPasswords{
		Default: "admin-pass-not-a-secret", Fixture: fixturePassword, FixtureLogins: logins,
	}, time.Now, stand)
	for i, actor := range []string{"olga", "admin", "root", "olga"} {
		if err := stand.Reset(t.Context(), "one-domain", nil, actor); err != nil {
			t.Fatal(err)
		}
		if err := d.Do(t.Context(), func(_ context.Context, s ngp.Session) error {
			if s.Login != actor {
				t.Errorf("Login = %q, ожидали %q", s.Login, actor)
			}
			return nil
		}); err != nil {
			t.Fatalf("вход %s: %v", actor, err)
		}
		// Сброс подделки возвращает olga прежний пароль, а второй заход идёт по живому токену,
		// поэтому проверка — сразу после первого входа.
		if actor == "olga" && i == 0 {
			if _, err := f.conn(t).Authenticate(t.Context(), "olga", fixturePassword); err != nil {
				t.Fatalf("olga не входит с паролем набора: %v", err)
			}
		}
	}
	if _, err := f.conn(t).Authenticate(t.Context(), "admin", "admin-pass-not-a-secret"); err != nil {
		t.Fatalf("пароль admin тронут: %v", err)
	}
}

func TestNoStandCallWithoutTestSupport(t *testing.T) {
	var f restartableFake
	f.start(t)
	c := f.conn(t)
	stand := &stubStandState{actor: "admin"}
	h, _ := newTestServerWith(t, Deps{Sessions: NewDevLogin(c, "root", devPassword, time.Now), Conn: c})
	rec := doReq(WithStandState(h, stand, false), http.MethodGet, "/me", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if stand.calls != 0 {
		t.Fatalf("State вызван %d раз без ключа служебных операций", stand.calls)
	}
}

func TestStandStateReadOnceForProductRequest(t *testing.T) {
	var f restartableFake
	f.start(t)
	c := f.conn(t)
	stand := &stubStandState{actor: "root"}
	h, _ := newTestServerWith(t, Deps{Sessions: NewDevLogin(c, "root", devPassword, time.Now), Conn: c})
	rec := doReq(WithStandState(h, stand, true), http.MethodGet, "/me", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if stand.calls != 1 {
		t.Fatalf("State вызван %d раз на продуктовый запрос, ожидали 1", stand.calls)
	}
}

func TestStandStateFailureIs503WithoutSecrets(t *testing.T) {
	stand := &stubStandState{err: errors.New("secret-token secret-password")}
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}})
	logs := captureIndexLogs(t)
	rec := doReq(WithStandState(h, stand, true), http.MethodGet, "/me", "")
	wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
	for _, out := range []string{rec.Body.String(), logs.String()} {
		if strings.Contains(out, "secret-token") || strings.Contains(out, "secret-password") {
			t.Fatalf("в ответе или журнале есть секрет: %q", out)
		}
	}
}

func TestDevLoginRenewUnavailableAfterExpiryReturns503(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	f := restartableFake{ttl: 5 * time.Minute, now: func() time.Time { return now }}
	f.start(t)
	d := NewDevLogin(f.conn(t), "root", devPassword, func() time.Time { return now })
	if err := d.Do(t.Context(), okFn); err != nil {
		t.Fatal(err)
	}
	now = now.Add(6 * time.Minute)
	f.renewHook = func(context.Context) error {
		return status.Error(codes.Unavailable, "NGP недоступен")
	}

	err := d.Do(t.Context(), okFn)
	if p := ngp.ToProblem(err); p == nil || p.Status != 503 || p.Code != "UPSTREAM_UNAVAILABLE" {
		t.Fatalf("err = %v, ожидали прежний 503 UPSTREAM_UNAVAILABLE", err)
	}
	if n := f.auth.Load(); n != 1 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 1", n)
	}
}
