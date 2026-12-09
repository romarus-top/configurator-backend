package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// gatedBuild — построение, которое ждёт release и падает первые fail раз.
type gatedBuild struct {
	release chan struct{}
	fail    int32
	calls   atomic.Int32
}

func (g *gatedBuild) build(ctx context.Context, _ ngp.Session, _ *index.Index) (*index.Index, error) {
	n := g.calls.Add(1)
	if g.release != nil {
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if n <= g.fail {
		return nil, errors.New("NGP недоступен")
	}
	return index.Build(index.Snapshot{Domain: index.Domain{UID: renderDomainUID, Name: "Домен"}})
}

func newStartupSource(t *testing.T, g *gatedBuild, live LiveIndex) *cachedIndexSource {
	t.Helper()
	cache := index.NewCache(time.Now)
	t.Cleanup(cache.Close)
	return &cachedIndexSource{
		cache: cache, build: g.build, live: live,
		system: fixedSessions{ngp.Session{UserID: "system", Token: "system-token"}},
		startup: newStartup(StartupOptions{
			Enabled: true, RetryAfter: 7 * time.Second,
			MinBackoff: time.Millisecond, MaxBackoff: 4 * time.Millisecond,
		}),
	}
}

func waitReady(t *testing.T, s *cachedIndexSource) Readiness {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if r := s.Readiness(); r.Ready {
			return r
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("индекс не стал готов: %+v", s.Readiness())
	return Readiness{}
}

// БД-7: до готовности чтение сразу отвечает 503 UPSTREAM_UNAVAILABLE с Retry-After и не ждёт построения;
// построение одно на все запросы; после готовности — индекс.
func TestStartupReadsBeforeReadyAre503Fast(t *testing.T) {
	g := &gatedBuild{release: make(chan struct{})}
	live := &recordingLive{}
	s := newStartupSource(t, g, live)
	user := ngp.Session{UserID: "alice", Token: "alice-token"}

	for range 10 {
		start := time.Now()
		_, err := s.Index(context.Background(), user)
		if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
			t.Fatalf("ответ до готовности за %v, нужно ≤ 50 мс", elapsed)
		}
		if !errors.Is(err, ErrIndexBuilding) {
			t.Fatalf("Index до готовности: %v, ожидали ErrIndexBuilding", err)
		}
		p := ngp.ToProblem(err)
		if p.Status != http.StatusServiceUnavailable || p.Code != problem.CodeUpstreamUnavailable || p.RetryAfter != 7 {
			t.Fatalf("Problem = %+v", p)
		}
	}
	if r := s.Readiness(); r.Ready {
		t.Fatalf("до готовности: %+v", r)
	}
	close(g.release)
	waitReady(t, s)
	if g.calls.Load() != 1 {
		t.Fatalf("построений %d, ожидали одно общее", g.calls.Load())
	}
	idx, err := s.Index(context.Background(), user)
	if err != nil || idx == nil {
		t.Fatalf("после готовности: %v", err)
	}
	if len(live.sessions) == 0 || live.sessions[0].UserID != "system" {
		t.Fatalf("подписку держит %+v, ожидали системный аккаунт", live.sessions)
	}
}

// БД-7: упавшее построение повторяется с паузой; Readiness считает попытки и неудачи.
func TestStartupRetriesFailedBuild(t *testing.T) {
	g := &gatedBuild{fail: 2}
	s := newStartupSource(t, g, nil)
	if _, err := s.Index(context.Background(), ngp.Session{}); !errors.Is(err, ErrIndexBuilding) {
		t.Fatalf("первый запрос: %v", err)
	}
	r := waitReady(t, s)
	if r.Attempts != 3 || r.Failures != 2 || r.LastError != "" {
		t.Fatalf("Readiness = %+v, ожидали 3 попытки, 2 неудачи", r)
	}
}

// БД-7: после первой готовности 503 из-за построения нет — индекс нового поколения стенда запрос ждёт.
func TestStartupAfterReadyNewGenerationWaits(t *testing.T) {
	g := &gatedBuild{}
	s := newStartupSource(t, g, nil)
	if err := s.Warm(context.Background(), ngp.Session{}); err != nil {
		t.Fatal(err)
	}
	waitReady(t, s)
	ctx := context.WithValue(context.Background(), standRequestKey{}, standRequest{generation: 2})
	idx, err := s.Index(ctx, ngp.Session{})
	if err != nil || idx == nil {
		t.Fatalf("новое поколение после готовности: %v", err)
	}
	if g.calls.Load() != 2 {
		t.Fatalf("построений %d, ожидали 2", g.calls.Load())
	}
}

// БД-7: HTTP — чтение индекса 503 с Retry-After и Problem, /ready меняет состояние, /health и вход работают.
func TestStartupHTTP(t *testing.T) {
	var f restartableFake
	f.start(t)
	t.Cleanup(func() { stopTreeFake(t, &f) })
	conn := f.conn(t)
	g := &gatedBuild{release: make(chan struct{})}
	s := newStartupSource(t, g, nil)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	h, _ := newTestServerWith(t, Deps{Conn: conn, Sessions: sessions, IndexSource: s})

	start := time.Now()
	rec := doReq(h, http.MethodGet, "/units?limit=10", "")
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Errorf("GET /units до готовности за %v, нужно ≤ 50 мс", elapsed)
	}
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("GET /units = %d, Retry-After %q: %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	var p problem.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("тело %s: %v", rec.Body, err)
	}
	// Запрос 174500Z (контракт 0.51.0): params.reason: starting и params.retryAfter = Retry-After.
	if p.Params["reason"] != "starting" || p.Params["retryAfter"] != float64(7) {
		t.Fatalf("params = %v", p.Params)
	}
	if rec := doReq(h, http.MethodGet, "/ready", ""); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "7" {
		t.Fatalf("/ready до готовности = %d %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	if rec := doReq(h, http.MethodGet, "/health", ""); rec.Code != http.StatusOK {
		t.Fatalf("/health = %d", rec.Code)
	}
	if rec := doReq(h, http.MethodGet, "/me", ""); rec.Code != http.StatusOK {
		t.Fatalf("/me до готовности = %d %s", rec.Code, rec.Body)
	}

	close(g.release)
	waitReady(t, s)
	if rec := doReq(h, http.MethodGet, "/ready", ""); rec.Code != http.StatusOK {
		t.Fatalf("/ready после готовности = %d %s", rec.Code, rec.Body)
	}
	if rec := doReq(h, http.MethodGet, "/units?limit=10", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET /units после готовности = %d %s", rec.Code, rec.Body)
	}
}
