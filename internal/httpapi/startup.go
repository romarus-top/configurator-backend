package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// StartupOptions — построение общего индекса при старте процесса (план «Большой домен», 3.6, БД-7).
//
// Включённый режим: до первой готовности чтение индекса не строит его и не ждёт, а сразу отвечает
// 503 UPSTREAM_UNAVAILABLE с Retry-After. Построение идёт в фоне со сроком кэша
// (index.Cache.SetBuildBudget) и повторяется с нарастающей паузой. После первой готовности 503
// из-за построения нет: пересборку отвечает старый индекс, а индекс нового поколения стенда
// (/test/reset) запрос ждёт, как до БД-7.
type StartupOptions struct {
	Enabled bool
	// RetryAfter — значение заголовка Retry-After; 0 — 5 с.
	RetryAfter time.Duration
	// MinBackoff и MaxBackoff — пауза перед повтором упавшего построения; 0 — 1 с и 30 с.
	MinBackoff, MaxBackoff time.Duration
	// Log — журнал прогресса; nil — slog.Default().
	Log *slog.Logger
}

func (o StartupOptions) withDefaults() StartupOptions {
	if o.RetryAfter <= 0 {
		o.RetryAfter = 5 * time.Second
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff < o.MinBackoff {
		o.MaxBackoff = max(30*time.Second, o.MinBackoff)
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return o
}

// ErrIndexBuilding — индекса ещё нет: он строится при старте. Ответ — 503 с Retry-After.
var ErrIndexBuilding = errors.New("индекс домена строится")

type indexBuildingError struct{ p *problem.Problem }

func (e indexBuildingError) Error() string        { return e.p.Error() }
func (e indexBuildingError) Unwrap() error        { return e.p }
func (e indexBuildingError) Is(target error) bool { return target == ErrIndexBuilding }

// Readiness — состояние готовности общего индекса для пробы /ready.
type Readiness struct {
	Ready bool `json:"ready"`
	// Attempts — сколько построений начато; Failures — сколько из них упало.
	Attempts  int    `json:"attempts"`
	Failures  int    `json:"failures"`
	LastError string `json:"lastError,omitempty"`
	// SinceStartMs — от первого запуска построения до готовности (или до сейчас).
	SinceStartMs int64 `json:"sinceStartMs"`
}

// ReadinessReporter отдаёт состояние готовности; *cachedIndexSource с StartupOptions.Enabled подходит.
type ReadinessReporter interface {
	Readiness() Readiness
}

// startup — состояние фонового построения одного источника.
type startup struct {
	opts StartupOptions

	mu        sync.Mutex
	running   map[index.Key]bool
	latest    index.Key
	ready     bool
	startedAt time.Time
	readyAt   time.Time
	attempts  int
	failures  int
	lastErr   error
}

func newStartup(o StartupOptions) *startup {
	if !o.Enabled {
		return nil
	}
	return &startup{opts: o.withDefaults(), running: map[index.Key]bool{}}
}

func (st *startup) isReady() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.ready
}

func (st *startup) notReady() error {
	p := problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable,
		"индекс домена строится, повторите позже")
	p.RetryAfter = max(1, int(st.opts.RetryAfter/time.Second))
	return indexBuildingError{p: p}
}

// Readiness — для пробы /ready.
func (s *cachedIndexSource) Readiness() Readiness {
	st := s.startup
	if st == nil {
		return Readiness{Ready: true}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	r := Readiness{Ready: st.ready, Attempts: st.attempts, Failures: st.failures}
	if st.lastErr != nil {
		r.LastError = st.lastErr.Error()
	}
	switch {
	case st.startedAt.IsZero():
	case st.ready:
		r.SinceStartMs = st.readyAt.Sub(st.startedAt).Milliseconds()
	default:
		r.SinceStartMs = time.Since(st.startedAt).Milliseconds()
	}
	return r
}

// Warm запускает фоновое построение индекса поколения из ctx и сразу возвращается.
// Без режима старта — то же, что Index: построение ждёт вызывающий.
func (s *cachedIndexSource) Warm(ctx context.Context, session ngp.Session) error {
	if s.startup == nil {
		_, err := s.Index(ctx, session)
		return err
	}
	s.warm(index.Key{Generation: standGeneration(ctx)}, session)
	return nil
}

// warm запускает цикл построения ключа, если его ещё нет. Новый ключ становится последним:
// цикл старого поколения после очередной неудачи останавливается.
func (s *cachedIndexSource) warm(key index.Key, session ngp.Session) {
	st := s.startup
	st.mu.Lock()
	st.latest = key
	if st.running[key] {
		st.mu.Unlock()
		return
	}
	st.running[key] = true
	if st.startedAt.IsZero() {
		st.startedAt = time.Now()
	}
	st.mu.Unlock()
	go s.warmLoop(key, session)
}

func (s *cachedIndexSource) warmLoop(key index.Key, session ngp.Session) {
	st := s.startup
	log := st.opts.Log
	defer func() {
		st.mu.Lock()
		delete(st.running, key)
		st.mu.Unlock()
	}()
	backoff := st.opts.MinBackoff
	for {
		st.mu.Lock()
		st.attempts++
		attempt := st.attempts
		st.mu.Unlock()
		started := time.Now()
		log.Info("строю индекс домена", "generation", key.Generation, "attempt", attempt)

		err := s.asSystem(context.Background(), session, func(ctx context.Context, builder ngp.Session) error {
			_, err := s.cache.Get(ctx, key, func(ctx context.Context) (*index.Index, error) {
				return s.build(ctx, builder, s.cache.Current(key))
			})
			if err == nil && s.live != nil {
				s.live.Ensure(key, builder)
			}
			return err
		})
		if err == nil {
			st.mu.Lock()
			first := !st.ready
			if first {
				st.ready = true
				st.readyAt = time.Now()
			}
			st.lastErr = nil
			total := st.readyAt.Sub(st.startedAt)
			st.mu.Unlock()
			log.Info("индекс домена готов", "generation", key.Generation, "attempt", attempt,
				"build_ms", time.Since(started).Milliseconds(), "since_start_ms", total.Milliseconds(), "first", first)
			return
		}
		select {
		case <-s.cache.Done():
			return
		default:
		}
		st.mu.Lock()
		st.failures++
		st.lastErr = err
		failures := st.failures
		stale := st.latest != key
		st.mu.Unlock()
		log.Warn("построение индекса домена не удалось", "generation", key.Generation, "attempt", attempt,
			"failures", failures, "build_ms", time.Since(started).Milliseconds(), "retry_in_ms", backoff.Milliseconds(),
			"error", err)
		if stale {
			return
		}
		select {
		case <-time.After(backoff):
		case <-s.cache.Done():
			return
		}
		backoff = min(2*backoff, st.opts.MaxBackoff)
	}
}

// ready отвечает пробе готовности: 200 после первого построения индекса, иначе 503 с Retry-After.
// Проба жизни — /health — отвечает 200 всегда.
func ready(source IndexSource) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		state := Readiness{Ready: true}
		retryAfter := 0
		if r, ok := source.(ReadinessReporter); ok {
			state = r.Readiness()
		}
		if s, ok := source.(*cachedIndexSource); ok && s.startup != nil {
			retryAfter = max(1, int(s.startup.opts.RetryAfter/time.Second))
		}
		body, _ := json.Marshal(state)
		w.Header().Set("Content-Type", "application/json")
		status := http.StatusOK
		if !state.Ready {
			status = http.StatusServiceUnavailable
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}
}
