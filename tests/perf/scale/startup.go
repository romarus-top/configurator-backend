package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/httpapi"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/live"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// serveFixture поднимает поддельный NGP с набором fixture в памяти и подключается к нему.
func serveFixture(fixture []byte) (*ngp.Conn, func(), error) {
	conn, _, stop, err := serveFixtureServer(fixture)
	return conn, stop, err
}

func serveFixtureServer(fixture []byte) (*ngp.Conn, *fakengp.Server, func(), error) {
	store, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	server := fakengp.New(fakengp.Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		return nil, nil, nil, err
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dialBuf(ctx, "bufnet") }))
	if err != nil {
		stop()
		return nil, nil, nil, err
	}
	return conn, server, func() { conn.Close(); stop() }, nil
}

type startupResult struct {
	ready time.Duration
	// notReady — время ответа чтения индекса до готовности (503), по порядку.
	notReady []time.Duration
	// events — время от правки камеры в поддельном NGP до Change в потоке (БД-4); eventsErr — сбой замера.
	events    []time.Duration
	eventsErr error
	created   time.Duration
	storage   time.Duration
	detector  time.Duration
	folder    time.Duration
}

// startupThroughNGP повторяет старт бакенда (план «Большой домен», 3.6, БД-7): системный аккаунт строит
// индекс в фоне, а чтения до готовности отвечают 503. Замер — время до готовности и время ответа 503.
func startupThroughNGP(fixture []byte) (startupResult, error) {
	conn, server, stop, err := serveFixtureServer(fixture)
	if err != nil {
		return startupResult{}, err
	}
	defer stop()
	cache := index.NewCache(time.Now)
	defer cache.Close()
	system := httpapi.NewSystemLogin(conn, "root", "secret", time.Now)
	source := httpapi.NewSystemIndexSource(cache, conn, nil, nil, httpapi.SystemIndexOptions{
		System: system, Startup: httpapi.StartupOptions{Enabled: true},
	})
	readiness := source.(httpapi.ReadinessReporter)

	start := time.Now()
	if err := httpapi.WarmIndex(context.Background(), source, system); err != nil {
		return startupResult{}, err
	}
	var result startupResult
	for !readiness.Readiness().Ready {
		if time.Since(start) > 15*time.Minute {
			return result, fmt.Errorf("индекс не готов за 15 мин: %+v", readiness.Readiness())
		}
		began := time.Now()
		_, err := source.Index(context.Background(), ngp.Session{UserID: "user"})
		elapsed := time.Since(began)
		switch {
		case errors.Is(err, httpapi.ErrIndexBuilding):
			result.notReady = append(result.notReady, elapsed)
		case err != nil:
			return result, fmt.Errorf("чтение до готовности: %w", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
	result.ready = time.Since(start)
	if _, err := source.Index(context.Background(), ngp.Session{UserID: "user"}); err != nil {
		return result, fmt.Errorf("чтение после готовности: %w", err)
	}
	measured, err := eventToChange(conn, server, cache, system, 5)
	result.events, result.eventsErr = measured.renamed, err
	result.created, result.storage = measured.created, measured.storage
	result.detector, result.folder = measured.detector, measured.folder
	return result, nil
}

// eventToChange — строка «Событие → Change на поддельном NGP, правка камеры» (план «Большой домен», 5):
// наблюдатель с точечным перечитыванием (БД-4) на готовом индексе; repeats переименований камеры,
// по каждому — время от правки до изменения камеры в потоке.
type eventMeasurements struct {
	renamed  []time.Duration
	created  time.Duration
	storage  time.Duration
	detector time.Duration
	folder   time.Duration
}

func eventToChange(conn *ngp.Conn, server *fakengp.Server, cache *index.Cache, system httpapi.Sessions, repeats int) (eventMeasurements, error) {
	var measured eventMeasurements
	key := index.Key{}
	idx := cache.Current(key)
	if idx == nil {
		return measured, errors.New("индекса поколения 0 нет в кэше")
	}
	var session ngp.Session
	if err := system.Do(context.Background(), func(_ context.Context, s ngp.Session) error { session = s; return nil }); err != nil {
		return measured, err
	}
	hub := make(chanPublisher, 1024)
	manager := live.New(live.Options{
		Instance: "bench", Source: conn, Store: cache, Publisher: hub,
		Build: httpapi.BuildIndex(conn, nil), Refresh: httpapi.RefreshCameras(conn, nil),
	})
	defer manager.Close()
	manager.Ensure(key, session)
	deadline := time.Now().Add(15 * time.Minute)
	for cache.Current(key) == idx {
		if time.Now().After(deadline) {
			return measured, errors.New("подписка не открылась за 15 мин")
		}
		time.Sleep(100 * time.Millisecond)
	}
	page, err := cache.Current(key).List(index.Filter{Kinds: []string{"camera"}}, "", 1)
	if err != nil || len(page.Items) == 0 {
		return measured, fmt.Errorf("камера для правки не найдена: %v", err)
	}
	camera := page.Items[0].Entry
	control := server.ControlHandler()
	measured.renamed = make([]time.Duration, 0, repeats)
	for n := range repeats {
		drain(hub)
		body := fmt.Sprintf(`{"op":"rename","uid":%q,"name":"Замер %d"}`, camera.NGPUID, n)
		rec := httptest.NewRecorder()
		start := time.Now()
		control.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/edit", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			return measured, fmt.Errorf("/control/edit: %d %s", rec.Code, rec.Body)
		}
		if err := hub.waitForType(camera.UID, index.ChangeChanged, 30*time.Second); err != nil {
			return measured, err
		}
		measured.renamed = append(measured.renamed, time.Since(start))
	}

	serverID, _ := camera.Properties["serverId"].(string)
	serverEntry, err := cache.Current(key).Get(serverID)
	if err != nil {
		return measured, fmt.Errorf("сервер новой камеры: %w", err)
	}
	drain(hub)
	ctx := ngp.WithToken(context.Background(), session.Token)
	start := time.Now()
	deviceUID, result, err := conn.AddDevice(ctx, serverEntry.NGPUID, map[string]any{
		"vendor": "ACME", "model": "Camera1", "display_id": "bench-event", "display_name": "Замер создания",
		"address": "192.0.2.200",
	})
	if err != nil || len(result.Failed) != 0 {
		return measured, fmt.Errorf("создание камеры: %+v, %w", result, err)
	}
	createdUID := extid.FromNGP(deviceUID + "/SourceEndpoint.video:0:0")
	if err := hub.waitForType(createdUID, index.ChangeCreated, 30*time.Second); err != nil {
		return measured, err
	}
	measured.created = time.Since(start)

	archives, err := cache.Current(key).List(index.Filter{Kinds: []string{"archive.local"}}, "", 1)
	if err != nil || len(archives.Items) == 0 {
		return measured, fmt.Errorf("хранилище для правки не найдено: %v", err)
	}
	archive := archives.Items[0].Entry
	drain(hub)
	start = time.Now()
	changed, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: archive.NGPUID, Type: "MultimediaStorage", Props: map[string]any{"day_depth": int32(45)},
	}}, nil)
	if err != nil || len(changed.Failed) != 0 {
		return measured, fmt.Errorf("правка хранилища: %+v, %w", changed, err)
	}
	if err := hub.waitForType(archive.UID, index.ChangeChanged, 30*time.Second); err != nil {
		return measured, err
	}
	measured.storage = time.Since(start)

	detectors, err := cache.Current(key).List(index.Filter{Kinds: []string{"det"}}, "", 1000)
	if err != nil || len(detectors.Items) == 0 {
		return measured, fmt.Errorf("детектор для правки не найден: %v", err)
	}
	detector := index.Entry{}
	for _, candidate := range detectors.Items {
		serverID, _ := candidate.Entry.Properties["serverId"].(string)
		server, err := cache.Current(key).Get(serverID)
		if err == nil && server.Status.Link == "online" {
			detector = candidate.Entry
			break
		}
	}
	if detector.UID == "" {
		return measured, errors.New("детектор на онлайн-узле не найден")
	}
	drain(hub)
	start = time.Now()
	changedDetector, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{
		UID: detector.NGPUID, Type: "AVDetector", Props: map[string]any{"display_name": "Замер детектора"},
	}}, nil)
	if err != nil || len(changedDetector.Failed) != 0 {
		return measured, fmt.Errorf("правка детектора: %+v, %w", changedDetector, err)
	}
	if err := hub.waitForType(detector.UID, index.ChangeChanged, 30*time.Second); err != nil {
		return measured, err
	}
	measured.detector = time.Since(start)

	folders, err := cache.Current(key).List(index.Filter{Kinds: []string{"folder"}}, "", 1000)
	if err != nil {
		return measured, err
	}
	var folder, member index.Entry
	for _, candidate := range folders.Items {
		members, err := cache.Current(key).List(index.Filter{FolderID: candidate.Entry.UID}, "", 1)
		if err != nil {
			return measured, err
		}
		if len(members.Items) > 0 {
			folder, member = candidate.Entry, members.Items[0].Entry
			break
		}
	}
	if folder.UID == "" {
		return measured, errors.New("папка с камерой для замера не найдена")
	}
	drain(hub)
	start = time.Now()
	failed, err := conn.SetMembership(ctx, member.NGPUID, nil, []string{folder.NGPUID})
	if err != nil || failed {
		return measured, fmt.Errorf("выход из папки: failed %v, %w", failed, err)
	}
	if err := hub.waitForType(member.UID, index.ChangeChanged, 30*time.Second); err != nil {
		return measured, err
	}
	measured.folder = time.Since(start)
	if manager.Stats().Refreshed < int64(repeats+4) {
		return measured, fmt.Errorf("точечных перечитываний %d из %d: события шли пересборкой", manager.Stats().Refreshed, repeats+4)
	}
	return measured, nil
}

type chanPublisher chan []index.Change

func (p chanPublisher) Publish(_ string, changes []index.Change) { p <- changes }

func (p chanPublisher) waitForType(uid, changeType string, limit time.Duration) error {
	timeout := time.After(limit)
	for {
		select {
		case changes := <-p:
			for _, c := range changes {
				if c.UID == uid && c.Type == changeType && !c.StatusOnly {
					return nil
				}
			}
		case <-timeout:
			return fmt.Errorf("изменение %s не пришло за %v", uid, limit)
		}
	}
}

func drain(p chanPublisher) {
	for {
		select {
		case <-p:
		default:
			return
		}
	}
}

func startupMeasurements(fixture []byte) []measurement {
	const readyName, notReadyName = "Время до готовности после старта (системный индекс, поддельный NGP)", "Ответ 503 до готовности, максимум"
	result, err := startupThroughNGP(fixture)
	if err != nil {
		return []measurement{failedMeasurement(readyName, err, "замер"), failedMeasurement(notReadyName, err, "≤ 50 мс")}
	}
	rows := []measurement{durationMeasurement(readyName, result.ready, "замер", 0)}
	const eventName = "Событие → Change на поддельном NGP, правка камеры"
	if result.eventsErr != nil || len(result.events) == 0 {
		rows = append(rows, failedMeasurement(eventName, result.eventsErr, "≤ 1 с"))
	} else {
		events := append([]time.Duration(nil), result.events...)
		sort.Slice(events, func(i, j int) bool { return events[i] < events[j] })
		rows = append(rows, msMeasurement(fmt.Sprintf("%s, медиана %d", eventName, len(events)), events[len(events)/2], "≤ 1 с", time.Second))
	}
	for _, row := range []struct {
		name  string
		value time.Duration
	}{
		{"Событие → Change на поддельном NGP, создание камеры", result.created},
		{"Событие → Change на поддельном NGP, правка хранилища", result.storage},
		{"Событие → Change на поддельном NGP, правка детектора", result.detector},
		{"Событие → Change на поддельном NGP, состав папки", result.folder},
	} {
		if result.eventsErr != nil || row.value <= 0 {
			rows = append(rows, failedMeasurement(row.name, result.eventsErr, "≤ 1 с"))
		} else {
			rows = append(rows, msMeasurement(row.name, row.value, "≤ 1 с", time.Second))
		}
	}
	if len(result.notReady) == 0 {
		return append(rows, failedMeasurement(notReadyName, errors.New("ни одного 503 до готовности"), "≤ 50 мс"))
	}
	sorted := append([]time.Duration(nil), result.notReady...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	worst := sorted[len(sorted)-1]
	row := msMeasurement(fmt.Sprintf("%s из %d", notReadyName, len(sorted)), worst, "≤ 50 мс", 50*time.Millisecond)
	return append(rows, row)
}
