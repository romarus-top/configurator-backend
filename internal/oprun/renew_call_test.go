package oprun

import (
	"testing"
	"time"
)

// T-06б: Resolve перед точкой продления получал срок вызова в миллисекунды (Lease=3 с, Skew=1 с,
// Renew=2 с: продление и отсечка вызова совпадают в deadline−1 с). Перед вызовом аренда продлевается,
// если до deadline−S меньше полного срока min(C, L−S).
func TestRenewBeforeCallGivesFullBudget(t *testing.T) {
	e := newRunnerEnv(t)
	e.runner.Options = Options{Lease: 3 * time.Second, Renew: 2 * time.Second, Skew: time.Second,
		Call: 8 * time.Second, Poll: 2 * time.Second, Resolve: 4 * time.Second}
	op := e.create(t, "op-renew-call", 1)

	// Срок почти у отсечки: обычный renewIfDue ещё не наступил (renewAt = deadline−1 с).
	op.Lease.Deadline = e.clock.Now().Add(time.Second + 10*time.Millisecond)
	if stopped, err := e.runner.renewIfDue(e.ctx, &op); err != nil || stopped {
		t.Fatalf("renewIfDue: stopped=%v err=%v", stopped, err)
	}
	if got := op.Lease.Deadline.Sub(e.clock.Now()); got != time.Second+10*time.Millisecond {
		t.Fatalf("renewIfDue продлил аренду раньше срока: %s", got)
	}
	if stopped, err := e.runner.renewBeforeCall(e.ctx, &op); err != nil || stopped {
		t.Fatalf("renewBeforeCall: stopped=%v err=%v", stopped, err)
	}
	if got := op.Lease.Deadline.Sub(e.clock.Now()); got != 3*time.Second {
		t.Fatalf("после продления до срока %s, want 3s", got)
	}
	if stored := e.read(t, op.ID); !stored.Lease.Deadline.Equal(op.Lease.Deadline) {
		t.Fatalf("продление не записано: %v != %v", stored.Lease.Deadline, op.Lease.Deadline)
	}

	// Свежая аренда: полный срок есть, лишнего CAS нет.
	revision := op.Revision
	if stopped, err := e.runner.renewBeforeCall(e.ctx, &op); err != nil || stopped {
		t.Fatalf("renewBeforeCall на свежей аренде: stopped=%v err=%v", stopped, err)
	}
	if op.Revision != revision {
		t.Fatal("свежая аренда продлена повторно")
	}
}
