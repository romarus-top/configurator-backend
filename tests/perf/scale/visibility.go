package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/visibility"
)

// Учётка ограниченной роли замера видимости (ФВ-7); пароль — пароль подделки замера.
const (
	visRoleID = "bbbbbbbb-0000-4000-8000-000000000001"
	visUserID = "bbbbbbbb-0000-4000-8000-000000000002"
	visLogin  = "visibility-bench"
	// visPassword — пароль учётки замера: политика подделки не берёт короткий.
	visPassword = "visibility-bench-only"
)

// fixedSystem — системный сеанс замера: токен root подделки.
type fixedSystem ngp.Session

func (s fixedSystem) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ngp.WithToken(ctx, s.Token), ngp.Session(s))
}

// visibilityMeasurements — пороги раздела 5 плана ФВ-1: первое чтение набора ограниченной роли
// (≤ 60 с), короткий путь неограниченного набора (≤ 200 мс), второй пользователь того же набора
// и стоимость предиката при готовом наборе.
func visibilityMeasurements(fixture []byte) []measurement {
	const first = "Видимость: первое чтение набора ограниченной роли (все каналы)"
	conn, _, stop, err := serveFixtureServer(fixture)
	if err != nil {
		return []measurement{failedMeasurement(first, err, "≤ 60 с")}
	}
	defer stop()
	ctx := context.Background()
	root, err := conn.Authenticate(ctx, "root", "secret")
	if err != nil {
		return []measurement{failedMeasurement(first, err, "≤ 60 с")}
	}
	rootCtx := ngp.WithToken(ctx, root.Token)
	snapshot, err := index.Load(rootCtx, conn)
	if err != nil {
		return []measurement{failedMeasurement(first, fmt.Errorf("Load: %w", err), "≤ 60 с")}
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		return []measurement{failedMeasurement(first, fmt.Errorf("Build: %w", err), "≤ 60 с")}
	}
	user, err := restrictedUser(rootCtx, conn)
	if err != nil {
		return []measurement{failedMeasurement(first, err, "≤ 60 с")}
	}

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	store := visibility.New(ctx, conn, conn, fixedSystem(root), visibility.IndexFunc(func() *index.Index { return idx }), 64)
	elapsed, scope, err := readyScope(ctx, store, user, 5*time.Minute)
	if err != nil {
		return []measurement{failedMeasurement(first, err, "≤ 60 с")}
	}
	results := []measurement{durationMeasurement(fmt.Sprintf("%s, %d камер", first, len(snapshot.Cameras)), elapsed, "≤ 60 с", 60*time.Second)}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(store)
	setMiB := float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)) / (1024 * 1024)
	results = append(results, numberMeasurement("Видимость: память одного набора (HeapAlloc)", setMiB, "МиБ", "замер; план — около 20 МиБ", true))

	second := user
	second.UserID, second.Token = "bbbbbbbb-0000-4000-8000-000000000003", user.Token
	again, _, err := readyScope(ctx, store, second, time.Minute)
	if err != nil {
		results = append(results, failedMeasurement("Видимость: второй пользователь того же набора", err, "без нового чтения"))
	} else {
		results = append(results, msMeasurement("Видимость: второй пользователь того же набора", again, "замер; без нового чтения", 0))
	}

	unrestricted := root
	unrestricted.UserID = "root-bench"
	short, _, err := readyScope(ctx, store, unrestricted, time.Minute)
	if err != nil {
		results = append(results, failedMeasurement("Видимость: короткий путь неограниченного набора", err, "≤ 200 мс"))
	} else {
		results = append(results, msMeasurement("Видимость: короткий путь неограниченного набора", short, "≤ 200 мс", 200*time.Millisecond))
	}

	uids := make([]string, 0, 1000)
	for _, camera := range snapshot.Cameras {
		if len(uids) == cap(uids) {
			break
		}
		uids = append(uids, extid.FromNGP(camera.AccessPoint))
	}
	results = append(results, msMeasurement("Видимость: Visible 1 000 камер готового набора, медиана 20", medianDuration(20, func() time.Duration {
		start := time.Now()
		seen := 0
		for _, uid := range uids {
			if scope.Visible(uid) {
				seen++
			}
		}
		runtime.KeepAlive(seen)
		return time.Since(start)
	}), "замер", 0))
	return results
}

// restrictedUser заводит роль без неограниченного доступа, с DEVICES_SETUP и полным доступом
// к камерам по умолчанию: фильтр читает форму всех каналов домена.
func restrictedUser(ctx context.Context, conn *ngp.Conn) (ngp.Session, error) {
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{
		AddedRoles:       []ngp.Role{{ID: visRoleID, Name: visLogin}},
		AddedUsers:       []ngp.User{{ID: visUserID, Login: visLogin, Name: visLogin, Enabled: true}},
		AddedAssignments: []ngp.UserAssignment{{UserID: visUserID, RoleID: visRoleID}},
	}); err != nil {
		return ngp.Session{}, fmt.Errorf("ChangeSecurityConfig: %w", err)
	}
	if err := conn.SetPasswords(ctx, []ngp.PasswordAssignment{{UserID: visUserID, Password: visPassword}}); err != nil {
		return ngp.Session{}, fmt.Errorf("SetPasswords: %w", err)
	}
	if err := conn.SetGlobalPermissions(ctx, map[string]ngp.GlobalPermissions{visRoleID: {
		UnrestrictedAccess: ngp.UnrestrictedNo, DefaultCameraAccess: ngp.CameraFull,
		FeatureAccess: []ngp.FeatureAccess{ngp.FeatureDevicesSetup},
	}}); err != nil {
		return ngp.Session{}, fmt.Errorf("SetGlobalPermissions: %w", err)
	}
	user, err := conn.Authenticate(context.Background(), visLogin, visPassword)
	if err != nil {
		return ngp.Session{}, fmt.Errorf("вход %s: %w", visLogin, err)
	}
	return user, nil
}

// readyScope повторяет For, пока набор отвечает 503, и возвращает время до готовой области.
func readyScope(ctx context.Context, store *visibility.Store, session ngp.Session, limit time.Duration) (time.Duration, index.Scope, error) {
	start := time.Now()
	for {
		scope, err := store.For(ctx, session)
		if err == nil {
			return time.Since(start), scope, nil
		}
		var p *problem.Problem
		if !errors.As(err, &p) || p.Status != http.StatusServiceUnavailable {
			return 0, index.Scope{}, err
		}
		if time.Since(start) > limit {
			return 0, index.Scope{}, fmt.Errorf("набор не готов за %s", limit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
