package visibility_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/metadata"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/visibility"
)

const (
	apA = "cam-a"
	apB = "cam-b"
	apC = "cam-c"
	apD = "cam-d"
)

type readers struct {
	global func(context.Context, []string) (map[string]ngp.GlobalPermissions, error)
	units  func(context.Context, []string, int32) (ngp.APResult, error)
}

func (r readers) GlobalPermissions(ctx context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
	return r.global(ctx, roles)
}

func (r readers) ListUnitsByAccessPointsComplete(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
	return r.units(ctx, aps, mask)
}

type systemSession struct{}

func (systemSession) Do(ctx context.Context, f func(context.Context, ngp.Session) error) error {
	return f(ngp.WithToken(ctx, "system"), session("system", "admin"))
}

func session(user string, roles ...string) ngp.Session {
	return ngp.Session{UserID: user, Token: user, Login: user, RoleIDs: roles}
}

func token(ctx context.Context) string {
	md, _ := metadata.FromOutgoingContext(ctx)
	values := md.Get("auth_token")
	if len(values) == 1 {
		return values[0]
	}
	return ""
}

func testIndex(t *testing.T, extra ...index.Camera) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "domain", Name: "Домен"},
		Nodes:  []index.Node{{UID: "node", Name: "Узел", Allocated: true}},
		Devices: []index.Device{
			{UID: "device-a", NodeUID: "node"},
			{UID: "device-b", NodeUID: "node"},
		},
		Cameras: append([]index.Camera{
			{AccessPoint: apA, DeviceID: "device-a", Streams: []index.Stream{{UID: "stream-a", AccessPoint: apA}}},
			{AccessPoint: apB, DeviceID: "device-b", Streams: []index.Stream{{UID: "stream-b", AccessPoint: apB}}},
			{AccessPoint: apC, DeviceID: "device-b"},
		}, extra...),
		Detectors: []index.Detector{{UID: "det-a", CameraAP: apA}, {UID: "det-b", CameraAP: apB}},
		Groups:    []index.Group{{UID: "group", Name: "Папка"}},
		Storages:  []index.Storage{{UID: "archive", NodeUID: "node"}},
		Volumes:   []index.Volume{{UID: "volume", StorageUID: "archive"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func newStore(t *testing.T, r readers, idx *index.Index, limit int) *visibility.Store {
	t.Helper()
	return visibility.New(t.Context(), r, r, systemSession{}, visibility.IndexFunc(func() *index.Index { return idx }), limit)
}

func restricted(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
	return nil, nil
}

func result(aps []string, form func(string) ngp.UnitForm) ngp.APResult {
	var result ngp.APResult
	for _, ap := range aps {
		result.Units = append(result.Units, ngp.Unit{Type: "VideoChannel", AccessPoint: ap, Form: form(ap)})
	}
	return result
}

func full(_ context.Context, aps []string, _ int32) (ngp.APResult, error) {
	return result(aps, func(string) ngp.UnitForm { return ngp.FormFull }), nil
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for !condition() {
		select {
		case <-timer.C:
			t.Fatal("не дождались результата")
		case <-tick.C:
		}
	}
}

func ready(t *testing.T, store *visibility.Store, user ngp.Session) index.Scope {
	t.Helper()
	var scope index.Scope
	waitFor(t, func() bool {
		var err error
		scope, err = store.For(t.Context(), user)
		if err != nil {
			checkUnavailable(t, err)
		}
		return err == nil
	})
	return scope
}

func checkUnavailable(t *testing.T, err error) {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != http.StatusServiceUnavailable || p.Code != problem.CodeUpstreamUnavailable || p.RetryAfter <= 0 {
		t.Fatalf("ожидали Problem 503 с Retry-After, получили %v", err)
	}
	// Консоль повторяет чтение после 503 только с reason: starting (../consolem/api/BACKEND.md:379).
	if p.Params["reason"] != "starting" || p.Params["retryAfter"] != p.RetryAfter {
		t.Fatalf("ожидали params.reason: starting и params.retryAfter, получили %v", p.Params)
	}
}

func receive[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case value := <-c:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("не дождались вызова")
		var zero T
		return zero
	}
}

func TestScopesForTwoRoleSets(t *testing.T) {
	store := newStore(t, readers{
		global: func(ctx context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
			if token(ctx) != "system" {
				return nil, fmt.Errorf("глобальные права прочитаны без системного сеанса")
			}
			if slices.Contains(roles, "archives") {
				return map[string]ngp.GlobalPermissions{"archives": {FeatureAccess: []ngp.FeatureAccess{ngp.FeatureArchivesSetup}}}, nil
			}
			return nil, nil
		},
		units: func(ctx context.Context, aps []string, _ int32) (ngp.APResult, error) {
			if token(ctx) == "a" {
				return result(aps, func(ap string) ngp.UnitForm {
					switch ap {
					case apA:
						return ngp.FormOpaque
					case apB:
						return ngp.FormReadOnly
					default:
						return ngp.FormFull
					}
				}), nil
			}
			return full(ctx, aps, 5)
		},
	}, testIndex(t), 64)

	narrow := ready(t, store, session("a", "operator"))
	broad := ready(t, store, session("b", "archives"))
	for _, tc := range []struct {
		raw           string
		visible, read bool
	}{
		{apA, false, false}, {"stream-a", false, false}, {"det-a", false, false}, {"device-a", false, false},
		{apB, true, true}, {"stream-b", true, true}, {"det-b", true, true},
		{apC, true, false}, {"device-b", true, false},
		{"node", true, false}, {"domain", true, false}, {"group", true, false},
		{"archive", false, false}, {"volume", false, false},
	} {
		uid := extid.FromNGP(tc.raw)
		if visible, read := narrow.Visible(uid), narrow.ReadOnly(uid); visible != tc.visible || read != tc.read {
			t.Errorf("%s: Visible=%v ReadOnly=%v, ожидали %v %v", tc.raw, visible, read, tc.visible, tc.read)
		}
		if !broad.Visible(uid) || broad.ReadOnly(uid) {
			t.Errorf("%s: второй набор должен видеть объект с записью", tc.raw)
		}
	}
}

func TestInitialReadSharesFlightAndRetriesOnlyUnresolved(t *testing.T) {
	type request struct {
		user string
		aps  []string
		mask int32
	}
	calls := make(chan request, 10)
	release := make(chan struct{})
	var count atomic.Int32
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		n := count.Add(1)
		calls <- request{token(ctx), slices.Clone(aps), mask}
		if n == 1 {
			select {
			case <-release:
			case <-ctx.Done():
				return ngp.APResult{}, ctx.Err()
			}
			return ngp.APResult{
				Units:    []ngp.Unit{{Type: "VideoChannel", AccessPoint: apA, Form: ngp.FormReadOnly, Children: []ngp.Unit{{Type: "Streaming", AccessPoint: apA, Form: ngp.FormOpaque}}}},
				NotFound: []string{apB}, Unresolved: []string{apC},
			}, nil
		}
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	store.SetFirstReadWait(20 * time.Millisecond)
	first, second := session("first", "b", "a"), session("second", "a", "b")
	_, err := store.For(t.Context(), first)
	checkUnavailable(t, err)
	call := receive(t, calls)
	if call.user != "first" || call.mask != 5 || len(call.aps) != 3 {
		t.Fatalf("первое чтение: %+v", call)
	}
	_, err = store.For(t.Context(), second)
	checkUnavailable(t, err)
	if count.Load() != 1 {
		t.Fatalf("вызовов до завершения первого чтения: %d", count.Load())
	}
	close(release)
	call = receive(t, calls)
	if call.user != "first" || !slices.Equal(call.aps, []string{apC}) {
		t.Fatalf("повторное чтение: %+v", call)
	}
	scope := ready(t, store, second)
	if !scope.ReadOnly(extid.FromNGP(apA)) || scope.Visible(extid.FromNGP(apB)) || !scope.Visible(extid.FromNGP(apC)) {
		t.Fatal("результаты первого чтения и повтора должны объединяться")
	}
}

// П1 приёмки ФВ-1: первый запрос нового ограниченного набора ждёт чтения каналов и получает область,
// а не 503 (находки П0-1, П0-2).
func TestFirstRequestWaitsForRestrictedRead(t *testing.T) {
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		if !pause(ctx, 300*time.Millisecond) {
			return ngp.APResult{}, ctx.Err()
		}
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	scope, err := store.For(t.Context(), session("a", "operator"))
	if err != nil {
		t.Fatalf("первый запрос ограниченного набора: %v", err)
	}
	if scope.Visible == nil || !scope.Visible(extid.FromNGP(apA)) {
		t.Fatal("ожидали готовую область ограниченного набора")
	}
}

// П1: чтение дольше предела — 503 формы прогрева, консоль повторит чтение (находка П0-4).
func TestFirstRequestAfterWaitIsStarting(t *testing.T) {
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, _ []string, _ int32) (ngp.APResult, error) {
		<-ctx.Done()
		return ngp.APResult{}, ctx.Err()
	}}, testIndex(t), 64)
	store.SetFirstReadWait(50 * time.Millisecond)
	start := time.Now()
	_, err := store.For(t.Context(), session("a", "operator"))
	checkUnavailable(t, err)
	if elapsed := time.Since(start); elapsed < 50*time.Millisecond || elapsed > time.Second {
		t.Fatalf("503 пришёл через %v, ожидали после предела 50 мс", elapsed)
	}
}

// П1: системная проверка дольше прежних 200 мс не даёт 503 неограниченному набору (находка П0-3, root на стенде).
func TestUnrestrictedWaitsSlowGlobalCheck(t *testing.T) {
	store := newStore(t, readers{
		global: func(ctx context.Context, _ []string) (map[string]ngp.GlobalPermissions, error) {
			if !pause(ctx, 400*time.Millisecond) {
				return nil, ctx.Err()
			}
			return map[string]ngp.GlobalPermissions{"admin": {UnrestrictedAccess: ngp.UnrestrictedYes}}, nil
		},
		units: full,
	}, nil, 64)
	scope, err := store.For(t.Context(), session("root", "admin"))
	if err != nil || scope.Visible != nil {
		t.Fatalf("ожидали неограниченную область, ошибка %v", err)
	}
}

// П1: сброс стенда во время ожидания первого чтения не даёт 503 — запрос ждёт набор нового поколения.
func TestFirstRequestSurvivesForget(t *testing.T) {
	started := make(chan struct{}, 4)
	var calls atomic.Int32
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		started <- struct{}{}
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return ngp.APResult{}, ctx.Err()
		}
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	done := make(chan error, 1)
	go func() {
		_, err := store.For(t.Context(), session("a", "operator"))
		done <- err
	}()
	receive(t, started)
	store.Forget()
	if err := receive(t, done); err != nil {
		t.Fatalf("первый запрос после Forget во время ожидания: %v", err)
	}
}

func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

func TestUnrestrictedScopeFirstRequest(t *testing.T) {
	var calls atomic.Int32
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			return map[string]ngp.GlobalPermissions{
				"operator": {UnrestrictedAccess: ngp.UnrestrictedNo},
				"admin":    {UnrestrictedAccess: ngp.UnrestrictedYes},
			}, nil
		},
		units: func(context.Context, []string, int32) (ngp.APResult, error) {
			calls.Add(1)
			return ngp.APResult{}, nil
		},
	}, nil, 64)

	start := time.Now()
	scope, err := store.For(t.Context(), session("a", "operator", "admin"))
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Errorf("короткий путь занял %v", elapsed)
	}
	if err != nil || scope.Visible != nil || scope.ReadOnly != nil || calls.Load() != 0 {
		t.Fatalf("ожидали пустую область без чтения AP, ошибка %v, вызовов %d", err, calls.Load())
	}
}

func TestNewCameraHiddenUntilRead(t *testing.T) {
	var current atomic.Pointer[index.Index]
	current.Store(testIndex(t))
	calls := make(chan []string, 4)
	reply := make(chan struct{})
	r := readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		calls <- slices.Clone(aps)
		if slices.Contains(aps, apD) {
			select {
			case <-reply:
			case <-ctx.Done():
				return ngp.APResult{}, ctx.Err()
			}
		}
		return full(ctx, aps, mask)
	}}
	store := visibility.New(t.Context(), r, r, systemSession{}, visibility.IndexFunc(current.Load), 64)
	scope := ready(t, store, session("a", "operator"))
	receive(t, calls)
	current.Store(testIndex(t, index.Camera{AccessPoint: apD, DeviceID: "device-a"}))
	uid := extid.FromNGP(apD)
	if scope.Visible(uid) {
		t.Fatal("новая камера видна до чтения")
	}
	if aps := receive(t, calls); !slices.Equal(aps, []string{apD}) {
		t.Fatalf("чтение новой камеры: %v", aps)
	}
	close(reply)
	waitFor(t, func() bool { return scope.Visible(uid) })
}

func TestResetAllKeepsOldScopeUntilRefresh(t *testing.T) {
	started := make(chan struct{}, 1)
	reply := make(chan struct{})
	var globals atomic.Int32
	var reads atomic.Int32
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			globals.Add(1)
			return nil, nil
		},
		units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
			if reads.Add(1) == 1 {
				return full(ctx, aps, mask)
			}
			started <- struct{}{}
			select {
			case <-reply:
			case <-ctx.Done():
				return ngp.APResult{}, ctx.Err()
			}
			return result(aps, func(string) ngp.UnitForm { return ngp.FormOpaque }), nil
		},
	}, testIndex(t), 64)
	user := session("a", "operator")
	old := ready(t, store, user)
	camera := extid.FromNGP(apA)
	store.ResetAll()
	receive(t, started)
	stale, err := store.For(t.Context(), user)
	if err != nil || !stale.Visible(camera) || !old.Visible(camera) {
		t.Fatalf("во время перечитывания ожидали прежнюю область, ошибка %v", err)
	}
	close(reply)
	waitFor(t, func() bool { return !old.Visible(camera) })
	refreshed := ready(t, store, user)
	if refreshed.Visible(camera) || globals.Load() != 2 {
		t.Fatalf("после сброса ожидали новую область и 2 чтения прав, получили %d", globals.Load())
	}
}

func TestResetDeviceReadsOnlyItsChannels(t *testing.T) {
	calls := make(chan []string, 8)
	var reads atomic.Int32
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		n := reads.Add(1)
		calls <- slices.Clone(aps)
		if n <= 2 {
			return full(ctx, aps, mask)
		}
		return result(aps, func(string) ngp.UnitForm { return ngp.FormOpaque }), nil
	}}, testIndex(t), 64)
	for _, user := range []ngp.Session{session("a", "role-a"), session("b", "role-b")} {
		ready(t, store, user)
		receive(t, calls)
	}
	store.ResetDevice("device-b")
	for range 2 {
		aps := receive(t, calls)
		slices.Sort(aps)
		if !slices.Equal(aps, []string{apB, apC}) {
			t.Fatalf("перечитаны AP %v", aps)
		}
	}
}

func TestPrivateCameraReadsAsEachUser(t *testing.T) {
	privateCalls := make(chan string, 10)
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		if slices.Contains(aps, apA) {
			privateCalls <- token(ctx)
		}
		return result(aps, func(ap string) ngp.UnitForm {
			if ap == apA && token(ctx) != "owner" {
				return ngp.FormOpaque
			}
			return ngp.FormFull
		}), nil
	}}, testIndex(t), 64)
	store.ArmChanged(apA, ngp.ArmPrivate, "owner")
	store.ArmChanged(apB, ngp.ArmPrivate, "other")
	owner := ready(t, store, session("owner", "operator"))
	other := ready(t, store, session("other", "operator"))
	users := []string{receive(t, privateCalls), receive(t, privateCalls)}
	slices.Sort(users)
	if !slices.Equal(users, []string{"other", "owner"}) {
		t.Fatalf("частную AP читали пользователи %v", users)
	}
	camera := extid.FromNGP(apA)
	waitFor(t, func() bool { return owner.Visible(camera) && other.Visible(extid.FromNGP(apB)) })
	if other.Visible(camera) || other.Visible(extid.FromNGP("stream-a")) {
		t.Fatal("частная камера и её поток видны второму пользователю")
	}
}

func TestLimitEvictsLeastRecentlyRequested(t *testing.T) {
	var globals atomic.Int32
	store := newStore(t, readers{
		global: func(_ context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
			globals.Add(1)
			return map[string]ngp.GlobalPermissions{roles[0]: {UnrestrictedAccess: ngp.UnrestrictedYes}}, nil
		},
	}, nil, 64)
	user := func(n int) ngp.Session { return session("user", fmt.Sprintf("role-%d", n)) }
	for n := range 64 {
		ready(t, store, user(n))
	}
	ready(t, store, user(0))
	ready(t, store, user(64))
	ready(t, store, user(0))
	if globals.Load() != 65 {
		t.Fatalf("недавний набор вытеснен, чтений прав %d", globals.Load())
	}
	ready(t, store, user(1))
	if globals.Load() != 66 {
		t.Fatalf("самый давний набор остался в кэше, чтений прав %d", globals.Load())
	}
}

func TestUnrestrictedRevocationWaitsForLimitedScope(t *testing.T) {
	var unrestricted atomic.Bool
	unrestricted.Store(true)
	started := make(chan struct{}, 1)
	reply := make(chan struct{})
	store := newStore(t, readers{
		global: func(_ context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
			if unrestricted.Load() {
				return map[string]ngp.GlobalPermissions{roles[0]: {UnrestrictedAccess: ngp.UnrestrictedYes}}, nil
			}
			return nil, nil
		},
		units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
			started <- struct{}{}
			select {
			case <-reply:
			case <-ctx.Done():
				return ngp.APResult{}, ctx.Err()
			}
			return full(ctx, aps, mask)
		},
	}, testIndex(t), 64)
	user := session("a", "role")
	_, err := store.For(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	unrestricted.Store(false)
	store.ResetAll()
	receive(t, started)
	_, err = store.For(t.Context(), user)
	checkUnavailable(t, err)
	close(reply)
	if ready(t, store, user).Visible == nil {
		t.Fatal("после отзыва неограниченного доступа ожидали ограниченную область")
	}
}

func TestUnresolvedSharedCameraStopsBlockingAfterPrivateArm(t *testing.T) {
	initial := make(chan struct{}, 1)
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		if slices.Contains(aps, apA) && len(aps) > 1 {
			select {
			case initial <- struct{}{}:
			default:
			}
			return ngp.APResult{Unresolved: aps}, nil
		}
		if slices.Equal(aps, []string{apA}) && token(ctx) != "owner" {
			return ngp.APResult{Unresolved: aps}, nil
		}
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	store.SetFirstReadWait(20 * time.Millisecond)
	_, err := store.For(t.Context(), session("first", "operator"))
	checkUnavailable(t, err)
	receive(t, initial)
	store.ArmChanged(apA, ngp.ArmPrivate, "owner")
	scope := ready(t, store, session("owner", "operator"))
	waitFor(t, func() bool { return scope.Visible(extid.FromNGP(apA)) })
}

func TestReadsChannelsInBatchesOfTwoThousand(t *testing.T) {
	cameras := make([]index.Camera, 2001)
	for i := range cameras {
		cameras[i] = index.Camera{AccessPoint: fmt.Sprintf("batch-camera-%04d", i), DeviceID: "device-a"}
	}
	batches := make(chan int, 4)
	store := newStore(t, readers{global: restricted, units: func(_ context.Context, aps []string, mask int32) (ngp.APResult, error) {
		if mask != 5 {
			return ngp.APResult{}, fmt.Errorf("неверная маска %d", mask)
		}
		batches <- len(aps)
		return ngp.APResult{NotFound: aps}, nil
	}}, testIndex(t, cameras...), 64)
	scope := ready(t, store, session("a", "role"))
	first, last := receive(t, batches), receive(t, batches)
	if first != 2000 || last != 4 {
		t.Fatalf("размеры пачек %d и %d, ожидали 2000 и 4", first, last)
	}
	if scope.Visible(extid.FromNGP(cameras[len(cameras)-1].AccessPoint)) {
		t.Fatal("камера из NotFound видна")
	}
}

func TestReadOnlyOnEmbeddedStorageOfReadOnlyCamera(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "domain"},
		Nodes:   []index.Node{{UID: "node", Allocated: true}},
		Devices: []index.Device{{UID: "device-a", NodeUID: "node", Embedded: []index.EmbeddedStorage{{UID: "embedded-a"}}}},
		Cameras: []index.Camera{{AccessPoint: apA, DeviceID: "device-a"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			return map[string]ngp.GlobalPermissions{"role": {FeatureAccess: []ngp.FeatureAccess{ngp.FeatureArchivesSetup}}}, nil
		},
		units: func(_ context.Context, aps []string, _ int32) (ngp.APResult, error) {
			return result(aps, func(string) ngp.UnitForm { return ngp.FormReadOnly }), nil
		},
	}, idx, 64)
	scope := ready(t, store, session("a", "role"))
	uid := extid.FromNGP("embedded-a")
	if !scope.Visible(uid) || !scope.ReadOnly(uid) {
		t.Fatal("встроенное хранилище доступно только для чтения")
	}
}

// Н-77 (docs/dev-notes/ngp-ответы-бд-5.md:36): устройство, все видимые каналы которого R, — тоже R;
// с хотя бы одним W-каналом устройство правится (смешанный случай — device-b в TestScopesForTwoRoleSets).
func TestDeviceReadOnlyWhenAllChannelsReadOnly(t *testing.T) {
	store := newStore(t, readers{global: restricted, units: func(_ context.Context, aps []string, _ int32) (ngp.APResult, error) {
		return result(aps, func(ap string) ngp.UnitForm {
			if ap == apA {
				return ngp.FormFull
			}
			return ngp.FormReadOnly
		}), nil
	}}, testIndex(t), 64)
	scope := ready(t, store, session("a", "operator"))
	device := extid.FromNGP("device-b")
	waitFor(t, func() bool { return scope.Visible(device) })
	if !scope.ReadOnly(device) || scope.ReadOnly(extid.FromNGP("device-a")) {
		t.Fatalf("device-b ReadOnly=%v, device-a ReadOnly=%v; ожидали true, false",
			scope.ReadOnly(device), scope.ReadOnly(extid.FromNGP("device-a")))
	}
}

// ФВ-7: сброс стенда (новое поколение) забывает наборы — первый запрос после сброса читает права
// заново и не видит прежнюю область, в отличие от ResetAll (В-180).
func TestForgetDropsSetsUntilReread(t *testing.T) {
	var forbid atomic.Bool
	var globals atomic.Int32
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			globals.Add(1)
			return nil, nil
		},
		units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
			if forbid.Load() {
				return result(aps, func(string) ngp.UnitForm { return ngp.FormOpaque }), nil
			}
			return full(ctx, aps, mask)
		},
	}, testIndex(t), 64)
	user := session("a", "operator")
	camera := extid.FromNGP(apA)
	if old := ready(t, store, user); !old.Visible(camera) {
		t.Fatal("до сброса камера должна быть видна")
	}
	forbid.Store(true)
	store.Forget()
	refreshed := ready(t, store, user)
	if refreshed.Visible(camera) || globals.Load() != 2 {
		t.Fatalf("после Forget ожидали новое чтение без прежней области: видна=%v, чтений прав %d", refreshed.Visible(camera), globals.Load())
	}
}

// Событие 80 (ResetAll) во время первого чтения прав отменяет чтение. Отмена — не ошибка NGP:
// запрос ждёт перечитывание, а не получает 503 (приёмка ФВ-1, П3: 503 сброса стенда на событиях SharedKV).
func TestFirstRequestSurvivesResetAll(t *testing.T) {
	started := make(chan struct{}, 4)
	var calls atomic.Int32
	store := newStore(t, readers{global: func(ctx context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
		started <- struct{}{}
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return restricted(ctx, roles)
	}, units: full}, testIndex(t), 64)
	done := make(chan error, 1)
	go func() {
		_, err := store.For(t.Context(), session("a", "operator"))
		done <- err
	}()
	receive(t, started)
	store.ResetAll()
	if err := receive(t, done); err != nil {
		t.Fatalf("первый запрос после ResetAll во время чтения прав: %v", err)
	}
}

// ResetAll во время чтения форм каналов: отменённое чтение не публикуется и ожидание не снимает.
func TestFirstRequestSurvivesResetAllDuringForms(t *testing.T) {
	started := make(chan struct{}, 4)
	var calls atomic.Int32
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		started <- struct{}{}
		if calls.Add(1) == 1 {
			<-ctx.Done()
			return ngp.APResult{}, ctx.Err()
		}
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	done := make(chan error, 1)
	go func() {
		_, err := store.For(t.Context(), session("a", "operator"))
		done <- err
	}()
	receive(t, started)
	store.ResetAll()
	if err := receive(t, done); err != nil {
		t.Fatalf("первый запрос после ResetAll во время чтения форм: %v", err)
	}
}
