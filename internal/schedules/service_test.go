package schedules

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/sse"
)

const (
	neverID = "f0000001-0001-4000-8000-000000000000"
	modeID  = "f0000001-0003-4000-8000-000000000000"
	mode2ID = "f0000002-0003-4000-8000-000000000000"
	ruleID  = "70000001-0000-4000-8000-000000000000"
)

type memoryKV struct {
	mu           sync.Mutex
	rows         map[string]ngp.KVRecord
	next         int
	beforeCommit func()
	afterCommit  func() // ПП-1: ожидание ревизии после Commit (до 2 с) двигает часы
	lastSet      []ngp.KVRecord
}

func (kv *memoryKV) KVGet(_ context.Context, keys []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	kv.mu.Lock()
	defer kv.mu.Unlock()
	var result []ngp.KVRecord
	for key, row := range kv.rows {
		if len(keys) == 0 || slices.ContainsFunc(keys, func(k ngp.KVRecord) bool { return k.Key == key }) {
			result = append(result, row)
		}
	}
	return result, nil
}

func (kv *memoryKV) KVCommitBatch(_ context.Context, set []ngp.KVRecord, remove []string) (ngp.KVCommitResult, error) {
	if hook := kv.beforeCommit; hook != nil {
		kv.beforeCommit = nil
		hook()
	}
	kv.mu.Lock()
	defer kv.mu.Unlock()
	kv.lastSet = slices.Clone(set)
	for _, row := range set {
		if kv.rows[row.Key].Revision != row.Revision {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	for _, row := range set {
		kv.next++
		row.Revision = fmt.Sprint(kv.next)
		kv.rows[row.Key] = row
	}
	for _, key := range remove {
		delete(kv.rows, key)
	}
	if hook := kv.afterCommit; hook != nil {
		hook()
	}
	return ngp.KVCommitResult{}, nil
}

func ptr[T any](value T) *T { return &value }

func fixtureSchedule(kind string) schedule.Schedule {
	return schedule.Schedule{
		Name: "Смена", Kind: kind,
		Week: []schedule.Day{{}, {}, {}, {}, {}, {}, {}}, Overrides: []schedule.Override{},
		Valid: &schedule.Validity{}, Cycle: &schedule.Cycle{Length: 4, Start: "2026-12-07", Days: []schedule.Day{}},
		Dates: []schedule.Date{}, Astro: &schedule.Astro{Window: "night"},
	}
}

func fixtureMode(id string, scheduleID *string) ModeInput {
	return ModeInput{ID: id, Name: "Режим", ScheduleID: scheduleID}
}

func testService(t *testing.T, items ...schedule.ObjectMode) (*Service, *memoryKV) {
	t.Helper()
	kv := &memoryKV{rows: map[string]ngp.KVRecord{}}
	never := fixtureSchedule("never")
	never.ID, never.Builtin, never.Version = neverID, true, "1"
	rows, err := SeedRecords([]schedule.Schedule{never}, schedule.Modes{Items: items, Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := kv.KVCommitBatch(t.Context(), rows, nil); err != nil {
		t.Fatal(err)
	}
	service := New(kv, nil)
	service.Now = func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.FixedZone("Система", 5*3600)) }
	return service, kv
}

func checkProblem(t *testing.T, err error, status int, code, field string) *problem.Problem {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != status || p.Code != code || p.Field != field {
		t.Fatalf("ошибка = %v, ожидали %d %s %q", err, status, code, field)
	}
	return p
}

func TestScheduleCRUD(t *testing.T) {
	service, kv := testService(t)
	ctx := t.Context()
	service.RuleExists = func(_ context.Context, id string) (bool, error) { return id == ruleID, nil }
	var written []time.Time
	service.WaitApplied = func(_ context.Context, at time.Time) error {
		written = append(written, at)
		return context.DeadlineExceeded
	}
	input := fixtureSchedule("always")
	input.Owner = &schedule.Owner{Kind: "rule", ID: modeID}
	_, err := service.CreateSchedule(ctx, input)
	checkProblem(t, err, 422, "VALIDATION_FAILED", "owner")
	input.Owner.ID = ruleID
	created, err := service.CreateSchedule(ctx, input)
	if err != nil || created.ID[0] != 'f' || created.Builtin || created.Version == "" {
		t.Fatalf("создание: %+v %v", created, err)
	}
	second := New(kv, nil)
	found, err := second.GetSchedule(ctx, created.ID)
	if err != nil || !reflect.DeepEqual(found, created) {
		t.Fatalf("чтение: %+v %v", found, err)
	}
	list, err := second.ListSchedules(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("список: %+v %v", list, err)
	}
	_, err = service.PutSchedule(ctx, created.ID, "", input)
	checkProblem(t, err, 428, "PRECONDITION_REQUIRED", "")
	_, err = service.PutSchedule(ctx, created.ID, "старая", input)
	if p := checkProblem(t, err, 412, "VERSION_MISMATCH", ""); !reflect.DeepEqual(p.Current, created) {
		t.Fatalf("current: %+v", p.Current)
	}
	input.Name = "Новая смена"
	updated, err := service.PutSchedule(ctx, created.ID, created.Version, input)
	if err != nil || updated.Version == created.Version {
		t.Fatalf("запись: %+v %v", updated, err)
	}
	unchanged, err := service.PutSchedule(ctx, created.ID, updated.Version, input)
	if err != nil || unchanged.Version != updated.Version {
		t.Fatalf("повтор: %+v %v", unchanged, err)
	}
	checkProblem(t, service.DeleteSchedule(ctx, neverID, "1"), 409, "BUILTIN", "")
	checkProblem(t, service.DeleteSchedule(ctx, created.ID, created.Version), 412, "VERSION_MISMATCH", "")
	modes, err := service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{fixtureMode(modeID, &created.ID)}})
	if err != nil {
		t.Fatal(err)
	}
	service.OnScheduleDeleted = func(_ context.Context, id, never string) error {
		if id != created.ID || never != neverID {
			t.Fatalf("каскад: %s %s", id, never)
		}
		return nil
	}
	if err := service.DeleteSchedule(ctx, created.ID, updated.Version); err != nil {
		t.Fatal(err)
	}
	_, err = second.GetSchedule(ctx, created.ID)
	checkProblem(t, err, 404, "NOT_FOUND", "")
	after, err := second.GetModes(ctx)
	if err != nil || after.Items[0].ScheduleID != nil || after.Version == modes.Version || len(written) != 4 {
		t.Fatalf("после каскада: %+v %v, записи %v", after, err, written)
	}
}

func TestScheduleUnsupported(t *testing.T) {
	service, _ := testService(t)
	for _, field := range []string{"kind", "overrides", "valid"} {
		t.Run(field, func(t *testing.T) {
			input := fixtureSchedule("never")
			switch field {
			case "kind":
				input.Kind = "astro"
			case "overrides":
				input.Overrides = []schedule.Override{{}}
			case "valid":
				input.Valid.From = "2026-12-01"
			}
			_, err := service.CreateSchedule(t.Context(), input)
			checkProblem(t, err, 422, "NOT_SUPPORTED", field)
			_, err = service.PutSchedule(t.Context(), neverID, "1", input)
			checkProblem(t, err, 422, "NOT_SUPPORTED", field)
		})
	}
}

func TestModesVersionNormalizationAndOverlap(t *testing.T) {
	service, _ := testService(t, schedule.ObjectMode{ID: modeID, Name: "Обслуживание", Builtin: true, Off: schedule.ModeOff{All: true}})
	ctx := t.Context()
	service.RuleExists = func(_ context.Context, id string) (bool, error) { return id == ruleID, nil }
	wide := fixtureSchedule("always")
	long, err := service.CreateSchedule(ctx, wide)
	if err != nil {
		t.Fatal(err)
	}
	narrow := fixtureSchedule("week")
	narrow.Week[0] = schedule.Day{{"12:01", "12:04"}}
	short, err := service.CreateSchedule(ctx, narrow)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.PutModes(ctx, "", ModesInput{})
	checkProblem(t, err, 428, "PRECONDITION_REQUIRED", "")
	_, err = service.PutModes(ctx, "старая", ModesInput{})
	checkProblem(t, err, 412, "VERSION_MISMATCH", "")
	_, err = service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{}})
	checkProblem(t, err, 409, "BUILTIN", "")
	builtin := fixtureMode(modeID, &long.ID)
	added := fixtureMode(mode2ID, &short.ID)
	_, err = service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{builtin, added}})
	p := checkProblem(t, err, 409, "SCHEDULE_OVERLAP", "")
	from := service.Now().Add(time.Minute).UTC()
	if p.Params["modeId"] != mode2ID || !reflect.DeepEqual(p.Params["from"], from) || !reflect.DeepEqual(p.Params["to"], from.Add(3*time.Minute)) {
		t.Fatalf("пересечение: %+v", p.Params)
	}
	added.ScheduleID, added.Builtin = nil, ptr(true)
	modes, err := service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{builtin, added}})
	if err != nil || modes.Version == "1" || !modes.Items[0].Off.All || !modes.Items[0].Builtin ||
		modes.Items[1].Builtin || modes.Items[1].Off.RuleIDs == nil {
		t.Fatalf("режимы: %+v %v", modes, err)
	}
	if _, err := service.SetModeCurrent(ctx, "оператор", ptr(mode2ID), nil); err != nil {
		t.Fatal(err)
	}
	service.OnModesRemoved = func(_ context.Context, ids []string) error {
		if !slices.Equal(ids, []string{mode2ID}) {
			t.Fatalf("каскад: %v", ids)
		}
		return nil
	}
	if _, err := service.PutModes(ctx, modes.Version, ModesInput{Items: []ModeInput{builtin}}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := service.Snapshot(ctx)
	if err != nil || snapshot.Current != nil {
		t.Fatalf("ручной режим не снят: %+v %v", snapshot.Current, err)
	}
}

type modePublisher chan sse.Message

func (p modePublisher) PublishAll(event sse.Message) { p <- event }

func TestModeCurrentAndWatcher(t *testing.T) {
	service, _ := testService(t, schedule.ObjectMode{ID: modeID, Name: "Обслуживание"})
	ctx := t.Context()
	events := make(modePublisher, 5)
	service.Publisher = events
	var clock atomic.Int64
	base := service.Now()
	service.Now = func() time.Time { return base.Add(time.Duration(clock.Load())) }
	service.WatchInterval = time.Millisecond
	_, err := service.SetModeCurrent(ctx, "оператор", ptr(mode2ID), nil)
	checkProblem(t, err, 404, "NOT_FOUND", "")
	for _, at := range []time.Time{base, base.Add(8*time.Hour + time.Nanosecond)} {
		_, err := service.SetModeCurrent(ctx, "оператор", ptr(modeID), &at)
		checkProblem(t, err, 422, "VALIDATION_FAILED", "until")
	}
	active, err := service.SetModeCurrent(ctx, "оператор", ptr(modeID), nil)
	if err != nil || active.ModeID == nil || *active.ModeID != modeID || active.By != "оператор" ||
		active.Manual == nil || !active.Until.Equal(base.Add(8*time.Hour)) {
		t.Fatalf("ручной режим: %+v %v", active, err)
	}
	assertEvent := func(id, source string) {
		t.Helper()
		select {
		case event := <-events:
			if event["type"] != "entity.changed" || event["kind"] != "objectMode" || event["entityId"] != id ||
				event["payload"].(ModePayload).Source != source {
				t.Fatalf("событие: %+v", event)
			}
		case <-time.After(time.Second):
			t.Fatal("нет события")
		}
	}
	assertEvent(modeID, "manual")
	go service.WatchMode(ctx)
	clock.Store(int64(8 * time.Hour))
	assertEvent("", "schedule")
	until := service.Now().Add(time.Minute)
	active, err = service.SetModeCurrent(ctx, "дежурный", nil, &until)
	if err != nil || active.ModeID != nil || active.Source != "manual" || active.By != "дежурный" || active.Manual == nil {
		t.Fatalf("обычная работа вручную: %+v %v", active, err)
	}
	assertEvent("", "manual")
	active, err = service.SetModeCurrent(ctx, "дежурный", nil, nil)
	if err != nil || active.Source != "schedule" || active.Manual != nil || active.Until != nil || active.By != "" {
		t.Fatalf("отмена: %+v %v", active, err)
	}
	assertEvent("", "schedule")
}

func TestScheduleDeleteRereadsAfterConcurrentPut(t *testing.T) {
	service, kv := testService(t)
	ctx := t.Context()
	input := fixtureSchedule("always")
	created, err := service.CreateSchedule(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	other := New(kv, nil)
	kv.beforeCommit = func() {
		input.Name = "Из другого экземпляра"
		if _, err := other.PutSchedule(ctx, created.ID, created.Version, input); err != nil {
			t.Fatal(err)
		}
	}
	err = service.DeleteSchedule(ctx, created.ID, created.Version)
	p := checkProblem(t, err, 412, "VERSION_MISMATCH", "")
	if p.Current.(schedule.Schedule).Name != input.Name {
		t.Fatalf("актуальное расписание: %+v", p.Current)
	}
}

func TestOnRuleDeletedKeepsReferencedSchedules(t *testing.T) {
	svc, _ := testService(t)
	ctx := t.Context()
	input := fixtureSchedule("never")
	input.Owner = &schedule.Owner{Kind: "rule", ID: ruleID}
	var ids []string
	for _, name := range []string{"Без ссылок", "Ссылка из режима", "Ссылка из правила"} {
		input.Name = name
		item, err := svc.CreateSchedule(ctx, input)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	mode := fixtureMode(modeID, &ids[1])
	mode.Off = &schedule.ModeOff{RuleIDs: []string{ruleID}}
	modes, err := svc.PutModes(ctx, "1", ModesInput{Items: []ModeInput{mode}})
	if err != nil {
		t.Fatal(err)
	}
	svc.ScheduleUsed = func(_ context.Context, id string) (bool, error) { return id == ids[2], nil }
	for range 2 {
		if err := svc.OnRuleDeleted(ctx, ruleID); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := svc.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := snapshot.Schedules[ids[0]]; found || len(snapshot.Schedules) != 3 {
		t.Fatalf("расписания после удаления: %+v", snapshot.Schedules)
	}
	if off := snapshot.Modes.Items[0].Off; off.RuleIDs == nil || len(off.RuleIDs) != 0 || snapshot.Modes.Version == modes.Version {
		t.Fatalf("режимы после удаления: %+v", snapshot.Modes)
	}
}

func TestScheduleClockEventsUseSystemTimezone(t *testing.T) {
	service, kv := testService(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC)
	loc := time.FixedZone("Система", 5*3600)
	service.Now = func() time.Time { return now }
	service.Location = func(context.Context) (*time.Location, error) { return loc, nil }
	input := fixtureSchedule("week")
	input.Week[0] = schedule.Day{{"12:01", "12:04"}}
	created, err := service.CreateSchedule(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.PutModes(ctx, "1", ModesInput{Items: []ModeInput{fixtureMode(modeID, &created.ID)}}); err != nil {
		t.Fatal(err)
	}
	view, err := service.GetModeCurrent(ctx)
	if err != nil || view.ModeID != nil || view.Until == nil || !view.Until.Equal(now.Add(time.Minute)) {
		t.Fatalf("следующая смена: %+v %v", view, err)
	}
	events := make(modePublisher, 4)
	other := New(kv, nil)
	other.Publisher, other.Location = events, service.Location
	other.Now = func() time.Time { return now }
	read := func() {
		t.Helper()
		if err := other.pollMode(ctx); err != nil {
			t.Fatal(err)
		}
	}
	read()
	now = now.Add(time.Minute)
	read()
	state, mode, err := other.ActiveMode(ctx, now.In(loc))
	if err != nil || mode == nil || mode.ID != modeID || state.Source != "schedule" {
		t.Fatalf("активный режим: %+v %+v %v", state, mode, err)
	}
	read()
	now = now.Add(3 * time.Minute)
	read()
	if len(events) != 2 {
		t.Fatalf("число событий: %d", len(events))
	}
	enter, exit := <-events, <-events
	if enter["entityId"] != modeID || enter["payload"].(ModePayload).Until == nil ||
		!enter["payload"].(ModePayload).Until.Equal(now) || exit["entityId"] != "" {
		t.Fatalf("события по часам: %+v %+v", enter, exit)
	}
}
