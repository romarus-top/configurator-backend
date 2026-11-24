package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/standreset"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// uuidRe — регулярное выражение uuid из ../consolem/api/contract.js:9.
var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// meServer поднимает бакенд с настоящим обработчиком getMe над поддельным NGP.
func meServer(t *testing.T, f *restartableFake) (http.Handler, *ngp.Conn) {
	t.Helper()
	c := f.conn(t)
	h, _ := newTestServerWith(t, Deps{Sessions: NewDevLogin(c, "root", devPassword, time.Now), Conn: c})
	return h, c
}

func (f *restartableFake) startPatched(t *testing.T, patch string) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, []byte(patch))
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: devPassword})
	s.Load(st)
	dial, stop := fakengp.ServeBufconn(s)
	f.mu.Lock()
	f.dial, f.stop = dial, stop
	f.mu.Unlock()
}

func TestMeReturnsFixtureAdmin(t *testing.T) {
	var f restartableFake
	f.start(t)
	h, _ := meServer(t, &f)
	rec := doReq(h, "GET", "/me", "")
	if rec.Code != 200 {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 5 {
		t.Errorf("ключей %d, ожидали 5: %v", len(raw), raw)
	}
	want := map[string]string{
		"userId":   "90000001-0000-4000-8000-000000000000",
		"login":    "root",
		"name":     "Администратор системы",
		"timezone": "Europe/Moscow",
	}
	for k, v := range want {
		if raw[k] != v {
			t.Errorf("%s = %v, ожидали %q", k, raw[k], v)
		}
	}
	if !uuidRe.MatchString(raw["userId"].(string)) {
		t.Errorf("userId %v не uuid", raw["userId"])
	}
	st, ok := raw["serverTime"].(string)
	if !ok {
		t.Fatalf("serverTime = %v", raw["serverTime"])
	}
	ts, err := time.Parse(time.RFC3339, st)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(ts); d > 120*time.Second || d < -120*time.Second {
		t.Errorf("serverTime %s далеко от now", st)
	}
}

func TestMeFollowsFixturePatchTimezone(t *testing.T) {
	var f restartableFake
	f.startPatched(t, `{"timezone":"UTC"}`)
	h, _ := meServer(t, &f)
	rec := doReq(h, "GET", "/me", "")
	if rec.Code != 200 {
		t.Fatalf("статус = %d, тело %s", rec.Code, rec.Body)
	}
	var me struct{ Timezone string }
	_ = json.Unmarshal(rec.Body.Bytes(), &me)
	if me.Timezone != "UTC" {
		t.Errorf("timezone = %q, ожидали UTC", me.Timezone)
	}
}

// Повторный вход в Sessions.Do срабатывает на сырой gRPC-ошибке: обработчик не должен
// превращать её в Problem внутри fn.
func TestMeAfterNGPRestartRelogsInOnce(t *testing.T) {
	var f restartableFake
	f.start(t)
	h, _ := meServer(t, &f)
	if rec := doReq(h, "GET", "/me", ""); rec.Code != 200 {
		t.Fatalf("первый запрос: %d %s", rec.Code, rec.Body)
	}
	f.start(t) // NGP перезапущен: токены пропали
	rec := doReq(h, "GET", "/me", "")
	if rec.Code != 200 {
		t.Fatalf("после перезапуска: %d %s", rec.Code, rec.Body)
	}
	if n := f.auth.Load(); n != 2 {
		t.Errorf("AuthenticateEx2 вызван %d раз, ожидали 2", n)
	}
}

func TestMeWhenSessionFnErrorIsRawGRPC(t *testing.T) {
	// Do возвращает ошибку fn как есть: конвертация в Problem — после Do.
	var f restartableFake
	f.start(t)
	c := f.conn(t)
	var got error
	_ = NewDevLogin(c, "root", devPassword, time.Now).Do(context.Background(),
		func(ctx context.Context, s ngp.Session) error {
			_, got = c.Me(ngp.WithToken(ctx, "bad"), ngp.Session{Token: "bad"})
			return got
		})
	if !ngp.IsUnauthenticated(got) {
		t.Errorf("Me вернул %v, ожидали сырую UNAUTHENTICATED", got)
	}
}

// blackhole принимает соединения TCP и молчит: рукопожатие TLS не завершается, вызов
// упирается в таймаут адаптера (3 с), а не в отказ соединения.
func blackhole(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		l.Close()
		mu.Lock()
		for _, c := range conns {
			c.Close()
		}
		mu.Unlock()
	})
	return l.Addr().String()
}

// Мьютекс devlogin держится на время входа: ответ при молчащем NGP — не позже 3,5 с
// для одного запроса; параллельные запросы не должны выстраиваться в очередь по 3 с.
func TestMeWhenNGPHangsReturns503Fast(t *testing.T) {
	c, err := ngp.Dial(ngp.Config{Addr: blackhole(t), ServerName: "localhost", CallTimeout: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h, _ := newTestServerWith(t, Deps{Sessions: NewDevLogin(c, "root", devPassword, time.Now), Conn: c})
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := doReq(h, "GET", "/me", "")
			if rec.Code != 503 {
				t.Errorf("статус = %d, тело %s", rec.Code, rec.Body)
			}
		}()
	}
	wg.Wait()
	if d := time.Since(start); d > 3500*time.Millisecond {
		t.Errorf("три параллельных запроса за %v, ожидали не больше 3,5 с", d)
	}
}

// fixedStand — StandStateReader с постоянным состоянием.
type fixedStand standreset.State

func (s fixedStand) State(context.Context) (standreset.State, error) { return standreset.State(s), nil }

// В-85: на стенде пояс /me подменяется полем timezone записи состояния, SetTimeZone не зовётся.
func TestMeTimezoneFromStandState(t *testing.T) {
	var f restartableFake
	f.start(t)
	h, _ := meServer(t, &f)
	for want, state := range map[string]standreset.State{
		"Asia/Tokyo":    {Generation: 2, Timezone: "Asia/Tokyo"},
		"Europe/Moscow": {Generation: 3},
	} {
		rec := doReq(WithStandState(h, fixedStand(state), true), "GET", "/me", "")
		var me struct{ Timezone string }
		_ = json.Unmarshal(rec.Body.Bytes(), &me)
		if rec.Code != 200 || me.Timezone != want {
			t.Errorf("состояние %+v: %d timezone = %q, ожидали %q", state, rec.Code, me.Timezone, want)
		}
	}
}

// Г-2: GetTimeZone на стенде идёт 1,8 с, GetRestrictedConfig — 2 мс (tests/stand/probe -me-timing).
// Пояс кэшируется на поколение стенда; подмена пояса стендом (В-85) GetTimeZone не зовёт.
func TestMeTimezoneCachedPerStandGeneration(t *testing.T) {
	var f restartableFake
	f.start(t)
	h, _ := meServer(t, &f)
	const method = "/axxonsoft.bl.tz.TimeZoneManager/GetTimeZone"
	get := func(state standreset.State) {
		t.Helper()
		if rec := doReq(WithStandState(h, fixedStand(state), true), "GET", "/me", ""); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	get(standreset.State{Generation: 1})
	get(standreset.State{Generation: 1})
	if n := f.server.Calls()[method]; n != 1 {
		t.Fatalf("одно поколение: GetTimeZone вызван %d раз, ожидали 1", n)
	}
	get(standreset.State{Generation: 2})
	if n := f.server.Calls()[method]; n != 2 {
		t.Fatalf("новое поколение: GetTimeZone вызван %d раз, ожидали 2", n)
	}
	get(standreset.State{Generation: 3, Timezone: "UTC"})
	if n := f.server.Calls()[method]; n != 2 {
		t.Fatalf("пояс из состояния стенда: GetTimeZone вызван %d раз, ожидали 2", n)
	}
}

func TestTimezoneCacheExpires(t *testing.T) {
	now := time.Unix(0, 0)
	c := &timezoneCache{now: func() time.Time { return now }}
	c.put(0, "Europe/Moscow")
	if tz, ok := c.get(0); !ok || tz != "Europe/Moscow" {
		t.Fatalf("%q %v", tz, ok)
	}
	now = now.Add(timezoneTTL)
	if _, ok := c.get(0); ok {
		t.Fatal("кэш пояса не истёк через timezoneTTL")
	}
}
