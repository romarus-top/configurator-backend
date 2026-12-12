package schedules

import (
	"context"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/schedule"
)

// ПП-1 приёмки 3.4: writtenAt для WaitApplied — момент до Commit. Ведущий будится событием
// о записи и ставит appliedAt = начало своей сверки; если writtenAt взят после ожидания ревизии
// в KVCommit (до 2 с), appliedAt его не догоняет и запрос ждёт до срока.
func TestWrittenAtIsBeforeCommit(t *testing.T) {
	service, kv := testService(t, schedule.ObjectMode{ID: modeID, Name: "Режим", Off: schedule.ModeOff{All: true}})
	var mu sync.Mutex
	clock := time.Date(2026, 12, 7, 12, 0, 0, 0, time.FixedZone("Система", 5*3600))
	service.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	}
	var beforeCommit time.Time
	kv.afterCommit = func() {
		mu.Lock()
		clock = clock.Add(2 * time.Second)
		mu.Unlock()
	}
	var written []time.Time
	service.WaitApplied = func(_ context.Context, at time.Time) error {
		written = append(written, at)
		return nil
	}
	check := func(what string) {
		t.Helper()
		if len(written) == 0 {
			t.Fatalf("%s: WaitApplied не вызван", what)
		}
		if got := written[len(written)-1]; got.After(beforeCommit) {
			t.Fatalf("%s: writtenAt %v позже начала Commit %v", what, got, beforeCommit)
		}
		written = nil
	}
	ctx := t.Context()

	beforeCommit = service.Now()
	created, err := service.CreateSchedule(ctx, fixtureSchedule("always"))
	if err != nil {
		t.Fatal(err)
	}
	check("CreateSchedule")

	beforeCommit = service.Now()
	_, err = service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{fixtureMode(modeID, &created.ID)}})
	if err != nil {
		t.Fatal(err)
	}
	check("PutModes")

	beforeCommit = service.Now()
	if _, err := service.SetModeCurrent(ctx, "root", ptr(modeID), nil); err != nil {
		t.Fatal(err)
	}
	check("SetModeCurrent")

	beforeCommit = service.Now()
	again, err := service.GetSchedule(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteSchedule(ctx, created.ID, again.Version); err != nil {
		t.Fatal(err)
	}
	check("DeleteSchedule")
}

// Н-185: строка modes, переписанная теми же байтами ради CAS, помечена Unchanged — адаптер SharedKV
// не ждёт её новую ревизию (на Hg и на подделке она не сменится). Изменённая строка — без пометки.
func TestModesRowUnchangedOnlyForSameBytes(t *testing.T) {
	service, kv := testService(t, schedule.ObjectMode{ID: modeID, Name: "Режим", Off: schedule.ModeOff{All: true}})
	ctx := t.Context()
	modesRow := func(what string) ngp.KVRecord {
		t.Helper()
		for _, row := range kv.lastSet {
			if row.Key == ModesKey {
				return row
			}
		}
		t.Fatalf("%s: строки modes в Commit нет: %+v", what, kv.lastSet)
		return ngp.KVRecord{}
	}
	if _, err := service.SetModeCurrent(ctx, "root", ptr(modeID), nil); err != nil {
		t.Fatal(err)
	}
	if row := modesRow("SetModeCurrent"); !row.Unchanged {
		t.Fatal("SetModeCurrent: строка modes тех же байтов без Unchanged")
	}
	if _, err := service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{{ID: modeID, Name: "Другое имя"}}}); err != nil {
		t.Fatal(err)
	}
	if row := modesRow("PutModes"); row.Unchanged {
		t.Fatal("PutModes: изменённая строка modes помечена Unchanged")
	}
}
