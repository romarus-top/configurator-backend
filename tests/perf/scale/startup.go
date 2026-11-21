package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"time"

	"github.com/romarus-top/configurator-backend/internal/httpapi"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// serveFixture поднимает поддельный NGP с набором fixture в памяти и подключается к нему.
func serveFixture(fixture []byte) (*ngp.Conn, func(), error) {
	store, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		return nil, nil, err
	}
	server := fakengp.New(fakengp.Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		return nil, nil, err
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dialBuf(ctx, "bufnet") }))
	if err != nil {
		stop()
		return nil, nil, err
	}
	return conn, func() { conn.Close(); stop() }, nil
}

type startupResult struct {
	ready time.Duration
	// notReady — время ответа чтения индекса до готовности (503), по порядку.
	notReady []time.Duration
}

// startupThroughNGP повторяет старт бакенда (план «Большой домен», 3.6, БД-7): системный аккаунт строит
// индекс в фоне, а чтения до готовности отвечают 503. Замер — время до готовности и время ответа 503.
func startupThroughNGP(fixture []byte) (startupResult, error) {
	conn, stop, err := serveFixture(fixture)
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
	return result, nil
}

func startupMeasurements(fixture []byte) []measurement {
	const readyName, notReadyName = "Время до готовности после старта (системный индекс, поддельный NGP)", "Ответ 503 до готовности, максимум"
	result, err := startupThroughNGP(fixture)
	if err != nil {
		return []measurement{failedMeasurement(readyName, err, "замер"), failedMeasurement(notReadyName, err, "≤ 50 мс")}
	}
	rows := []measurement{durationMeasurement(readyName, result.ready, "замер", 0)}
	if len(result.notReady) == 0 {
		return append(rows, failedMeasurement(notReadyName, errors.New("ни одного 503 до готовности"), "≤ 50 мс"))
	}
	sorted := append([]time.Duration(nil), result.notReady...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	worst := sorted[len(sorted)-1]
	row := msMeasurement(fmt.Sprintf("%s из %d", notReadyName, len(sorted)), worst, "≤ 50 мс", 50*time.Millisecond)
	return append(rows, row)
}
