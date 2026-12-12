package schedexec

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
)

// ПП-1 приёмки 3.4: ведущий будится событием SharedKV о входной записи, а не только опросом Poll.
func TestWatchWakesOnInputEvents(t *testing.T) {
	exec := New("inst-A", newMemKV(), newMemTZ(), nil, Options{})
	events := make(chan ngp.Event, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opened := make(chan struct{}, 1)
	go exec.Watch(ctx, func(context.Context) (<-chan ngp.Event, error) {
		select {
		case opened <- struct{}{}:
			return events, nil
		default:
			<-ctx.Done()
			return nil, ctx.Err()
		}
	})
	<-opened

	cases := []struct {
		name string
		ev   ngp.Event
		wake bool
	}{
		{"режимы", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "roles/configurator/" + ngp.EncodeKVKey("modes")}, true},
		{"ручной режим", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "roles/configurator/" + ngp.EncodeKVKey("modes/current")}, true},
		{"расписание", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "roles/configurator/" + ngp.EncodeKVKey("schedules/f0000001-0001-4000-8000-000000000000")}, true},
		{"аренда исполнителя", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "roles/configurator/" + ngp.EncodeKVKey("sched/leader")}, false},
		{"чужой ключ", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "AXXONSMARTIP/NvrLogic.0"}, false},
		{"не SharedKV", ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "roles/configurator/" + ngp.EncodeKVKey("modes")}, false},
		{"переоткрытие подписки", ngp.Event{Kind: ngp.KindResync}, true},
	}
	for _, tc := range cases {
		drainWake(exec)
		events <- tc.ev
		got := waitWake(exec, 300*time.Millisecond)
		if got != tc.wake {
			t.Errorf("%s: разбудил=%v, ожидали %v", tc.name, got, tc.wake)
		}
	}
}

// Подписка закрылась (разрыв, KindStopped) — Watch открывает её заново, пока жив ctx.
func TestWatchReopensSubscription(t *testing.T) {
	exec := New("inst-A", newMemKV(), newMemTZ(), nil, Options{Poll: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var opens atomic.Int32
	done := make(chan struct{})
	go func() {
		exec.Watch(ctx, func(context.Context) (<-chan ngp.Event, error) {
			n := opens.Add(1)
			if n == 2 {
				return nil, errors.New("NGP недоступен")
			}
			if n >= 4 {
				cancel()
			}
			ch := make(chan ngp.Event)
			close(ch)
			return ch, nil
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Watch не вышел после отмены ctx")
	}
	if got := opens.Load(); got < 4 {
		t.Fatalf("подписка открыта %d раз, ожидали переоткрытия после закрытия и ошибки", got)
	}
}

// ПП-1: ожидание appliedAt не выходит за срок запроса из контекста, даже если W больше.
func TestWaitAppliedStopsAtRequestDeadline(t *testing.T) {
	exec := New("inst-A", newMemKV(), newMemTZ(), nil, Options{Wait: 5 * time.Second, WaitPoll: 10 * time.Millisecond})
	ctx := WithWaitDeadline(context.Background(), time.Now().Add(150*time.Millisecond))
	started := time.Now()
	err := exec.WaitApplied(ctx, time.Now())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitApplied: %v, ожидали DeadlineExceeded", err)
	}
	if took := time.Since(started); took > time.Second {
		t.Fatalf("WaitApplied ждал %v при сроке запроса 150 мс", took)
	}
}

// Без срока запроса ждём не дольше W от writtenAt, даже если у ctx срок дальше.
func TestWaitAppliedBoundedByW(t *testing.T) {
	exec := New("inst-A", newMemKV(), newMemTZ(), nil, Options{Wait: 150 * time.Millisecond, WaitPoll: 10 * time.Millisecond})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	started := time.Now()
	err := exec.WaitApplied(ctx, time.Now())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("WaitApplied: %v, ожидали DeadlineExceeded", err)
	}
	if took := time.Since(started); took > time.Second {
		t.Fatalf("WaitApplied ждал %v при W = 150 мс", took)
	}
}

func drainWake(e *Executor) {
	for {
		select {
		case <-e.wakeCh:
		default:
			return
		}
	}
}

func waitWake(e *Executor, d time.Duration) bool {
	select {
	case <-e.wakeCh:
		return true
	case <-time.After(d):
		return false
	}
}
