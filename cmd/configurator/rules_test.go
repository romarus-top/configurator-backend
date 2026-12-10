package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// П0-1 (0.11.2): после /test/reset цикл pollRules должен немедленно перегрунтоваться по сигналу
// trigger, не дожидаясь следующего 2-секундного тика. Иначе первый Poll после сброса может
// совпасть с правкой правила и молча проглотить entity.changed из-за смены ResetMarkKey.
func TestPollRulesLoopWakesImmediatelyOnTrigger(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var calls atomic.Int32
	polled := make(chan int32, 4)
	trigger := make(chan struct{}, 1)
	done := make(chan struct{})

	go func() {
		defer close(done)
		pollRulesLoop(ctx, func(context.Context) error {
			polled <- calls.Add(1)
			return nil
		}, time.Hour, trigger)
	}()

	select {
	case n := <-polled:
		if n != 1 {
			t.Fatalf("первый опрос = %d, want 1", n)
		}
	case <-time.After(time.Second):
		t.Fatal("первый опрос не выполнился")
	}

	trigger <- struct{}{}
	select {
	case n := <-polled:
		if n != 2 {
			t.Fatalf("второй опрос после trigger = %d, want 2", n)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("pollRulesLoop не проснулся по trigger до истечения интервала")
	}

	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("pollRulesLoop не остановился после cancel")
	}
}
