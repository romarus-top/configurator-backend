package oprec_test

import (
	"testing"
	"time"

	"configurator-backend/internal/oprec"
)

// Т13, ответ владельца контракта 105437Z: стопка отмены и повтора — своя у каждого пользователя.
func doneOp(id, actor string, at time.Time) oprec.Op {
	op := testOp(id, at)
	op.Actor = actor
	op.State = "done"
	op.FinishedAt = &at
	op.Items[0].State = "ok"
	return op
}

func TestOwnStackRevert(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	opA := doneOp("op-a", "alice", at)
	opB := doneOp("op-b", "bob", at.Add(time.Second))
	history := oprec.History{V: 1, Top: []string{}, Redo: []string{}}
	var err error
	for _, op := range []oprec.Op{opA, opB} {
		if history, err = oprec.FinishHistory(history, op); err != nil {
			t.Fatal(err)
		}
	}
	now := at.Add(time.Minute)
	if got := oprec.RevertReason(opA, history, now, "alice"); got != "" {
		t.Fatalf("A отменяет свою последнюю после правки B: причина %q", got)
	}
	if got := oprec.RevertReason(opA, history, now, "bob"); got != "notOwn" {
		t.Fatalf("B отменяет операцию A: причина %q вместо notOwn", got)
	}
	if got := oprec.RevertReason(opB, history, now, "bob"); got != "" {
		t.Fatalf("B отменяет свою: причина %q", got)
	}
	older := doneOp("op-a0", "alice", at.Add(-time.Second))
	history.Top = append([]string{older.ID}, history.Top...)
	history.Actors[older.ID] = "alice"
	if got := oprec.RevertReason(older, history, now, "alice"); got != "notLast" {
		t.Fatalf("не последняя своя: причина %q вместо notLast", got)
	}
}

func TestOwnStackRedo(t *testing.T) {
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	opA := doneOp("op-a", "alice", at)
	history := oprec.History{V: 1, Top: []string{}, Redo: []string{}}
	history, err := oprec.FinishHistory(history, opA)
	if err != nil {
		t.Fatal(err)
	}
	revert := doneOp("rev-a", "alice", at.Add(time.Second))
	revert.RevertOf = &opA.ID
	history.Running = revert.ID
	if history, err = oprec.FinishHistory(history, revert); err != nil {
		t.Fatal(err)
	}
	now := at.Add(time.Minute)
	if got := oprec.RedoReason(opA, history, now, "alice"); got != "" {
		t.Fatalf("A повторяет свою: причина %q", got)
	}
	if got := oprec.RedoReason(opA, history, now, "bob"); got != "notOwn" {
		t.Fatalf("B повторяет операцию A: причина %q вместо notOwn", got)
	}
	// Новая правка B очищает только его повтор.
	opB := doneOp("op-b", "bob", at.Add(2*time.Second))
	if history, err = oprec.FinishHistory(history, opB); err != nil {
		t.Fatal(err)
	}
	if got := oprec.RedoReason(opA, history, now, "alice"); got != "" {
		t.Fatalf("после правки B повтор A: причина %q", got)
	}
	// Новая правка A очищает его повтор.
	opA2 := doneOp("op-a2", "alice", at.Add(3*time.Second))
	if history, err = oprec.FinishHistory(history, opA2); err != nil {
		t.Fatal(err)
	}
	if got := oprec.RedoReason(opA, history, now, "alice"); got != "stale" {
		t.Fatalf("после своей правки повтор A: причина %q вместо stale", got)
	}
}
