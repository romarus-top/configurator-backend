package schedexec

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
)

type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func newManualClock(t time.Time) *manualClock { return &manualClock{now: t} }

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type memKV struct {
	mu   sync.Mutex
	rows map[string]ngp.KVRecord
	rev  int
}

func newMemKV() *memKV { return &memKV{rows: map[string]ngp.KVRecord{}} }

func (m *memKV) KVGet(_ context.Context, keys []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(keys) == 0 {
		out := make([]ngp.KVRecord, 0, len(m.rows))
		for _, r := range m.rows {
			if stripped {
				// NGP: ../ngp.axxon/BL/NativeBL/SharedKVStorageService.cpp:208-216 — по префиксу только имена.
				r = ngp.KVRecord{Key: r.Key}
			}
			out = append(out, r)
		}
		return out, nil
	}
	out := make([]ngp.KVRecord, 0, len(keys))
	for _, k := range keys {
		r, ok := m.rows[k.Key]
		if !ok {
			out = append(out, ngp.KVRecord{Key: k.Key})
			continue
		}
		// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:271-279 — совпавшая ревизия исключает запись.
		if k.Revision != "" && k.Revision == r.Revision {
			continue
		}
		if stripped {
			r.Value = nil
		}
		out = append(out, r)
	}
	return out, nil
}

func (m *memKV) KVCommit(_ context.Context, records []ngp.KVRecord) (ngp.KVCommitResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range records {
		cur, exists := m.rows[r.Key]
		if !exists && r.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
		if exists && cur.Revision != r.Revision {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	var updated []ngp.KVRecord
	for _, r := range records {
		m.rev++
		rev := strconv.Itoa(m.rev)
		m.rows[r.Key] = ngp.KVRecord{Key: r.Key, Revision: rev, Value: slices.Clone(r.Value)}
		updated = append(updated, ngp.KVRecord{Key: r.Key, Revision: rev})
	}
	return ngp.KVCommitResult{Updated: updated}, nil
}

func (m *memKV) putJSON(t *testing.T, key string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rev++
	m.rows[key] = ngp.KVRecord{Key: key, Revision: strconv.Itoa(m.rev), Value: raw}
}

type memTZ struct {
	mu       sync.Mutex
	zones    map[string]*tzpb.TimeZone
	calls    []*tzpb.ChangeTimeZonesRequest
	failNext error
	onChange func(req *tzpb.ChangeTimeZonesRequest) error
}

func newMemTZ() *memTZ { return &memTZ{zones: map[string]*tzpb.TimeZone{}} }

func (m *memTZ) ListTimeZones(_ context.Context, stripped bool) ([]*tzpb.TimeZone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*tzpb.TimeZone, 0, len(m.zones))
	for _, z := range m.zones {
		if stripped {
			out = append(out, &tzpb.TimeZone{Id: z.GetId(), Name: z.GetName()})
		} else {
			out = append(out, proto.CloneOf(z))
		}
	}
	return out, nil
}

func (m *memTZ) BatchGetZones(_ context.Context, ids []string) ([]*tzpb.TimeZone, []string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var found []*tzpb.TimeZone
	var notFound []string
	for _, id := range ids {
		if z := m.zones[id]; z != nil {
			found = append(found, proto.CloneOf(z))
		} else {
			notFound = append(notFound, id)
		}
	}
	return found, notFound, nil
}

func (m *memTZ) ChangeTimeZones(_ context.Context, req *tzpb.ChangeTimeZonesRequest) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, proto.CloneOf(req))
	if m.onChange != nil {
		if err := m.onChange(req); err != nil {
			return err
		}
	}
	if m.failNext != nil {
		err := m.failNext
		m.failNext = nil
		return err
	}
	for _, id := range req.GetRemovedZones() {
		delete(m.zones, id)
	}
	for _, leafID := range req.GetRemovedIntervals() {
		for _, z := range m.zones {
			z.Intervals = slices.DeleteFunc(z.Intervals, func(l *tzpb.TZInterval) bool { return l.GetId() == leafID })
		}
	}
	for _, mz := range req.GetModifiedZones() {
		if z := m.zones[mz.GetId()]; z != nil {
			z.Name = mz.GetName()
		}
	}
	for _, ml := range req.GetModifiedIntervals() {
		for _, z := range m.zones {
			for i, l := range z.Intervals {
				if l.GetId() == ml.GetId() {
					z.Intervals[i] = proto.CloneOf(ml)
				}
			}
		}
	}
	for _, az := range req.GetAddedZones() {
		m.zones[az.GetId()] = proto.CloneOf(az)
	}
	for _, ai := range req.GetAddedIntervals() {
		if z := m.zones[ai.GetTimezoneId()]; z != nil {
			z.Intervals = append(z.Intervals, proto.CloneOf(ai.GetValue()))
		}
	}
	return nil
}

func (m *memTZ) callCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.calls)
}

func seedAutoRule(t *testing.T, kv *memKV, ruleID string) {
	t.Helper()
	kv.putJSON(t, rules.RecordKey(ruleID), rules.Record{
		V:       rules.RecordVersion,
		Epoch:   "e1",
		N:       1,
		Enabled: true,
		Content: rulecomp.Content{
			"name":    "Rule " + ruleID,
			"enabled": true,
			"start":   "event",
			"runMode": "auto",
		},
	})
}

func utcLoc(context.Context) (*time.Location, error) { return time.UTC, nil }

func TestLeaderTakeoverWaitsQ(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	seedAutoRule(t, kv, "70000000-0000-4000-8000-000000000001")

	execA := New("inst-A", kv, tz, nil, Options{})
	execA.Clock = clock
	execA.Location = utcLoc

	// Ведущий A ставит intent, но вызов ChangeTimeZones падает — intent остаётся неразобранным.
	tz.failNext = errors.New("network timeout")
	if err := execA.Step(context.Background(), true); err == nil {
		t.Fatal("ожидали ошибку ChangeTimeZones")
	}
	callsBefore := tz.callCount()

	execB := New("inst-B", kv, tz, nil, Options{})
	execB.Clock = clock
	execB.Location = utcLoc

	// До истечения deadline + S перехвата нет.
	clock.Advance(DefaultLease + DefaultSkew - time.Second)
	if err := execB.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	rec, ok, _ := execB.readLeader(context.Background())
	if !ok || rec.Owner != "inst-A" {
		t.Fatalf("ранний перехват: owner=%q", rec.Owner)
	}

	// После deadline + S ведущий B перехватывает аренду (gen=2), но держит чужой intent и НЕ пишет зоны до intent.At + Q.
	clock.Advance(2 * time.Second)
	if err := execB.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	rec, _, _ = execB.readLeader(context.Background())
	if rec.Owner != "inst-B" || rec.Gen != 2 || rec.Intent == nil || rec.Intent.Gen != 1 {
		t.Fatalf("ожидали перехват с сохранением чужого intent: %+v", rec)
	}
	if tz.callCount() != callsBefore {
		t.Fatalf("запись зон во время удержания Q: было %d, стало %d", callsBefore, tz.callCount())
	}

	// За секунду до окончания Q записи всё ещё нет.
	clock.Advance(DefaultHold - (DefaultLease + DefaultSkew + 2*time.Second))
	if err := execB.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if tz.callCount() != callsBefore {
		t.Fatalf("запись зон до окончания Q: было %d, стало %d", callsBefore, tz.callCount())
	}

	// После окончания Q ведущий B проводит сверку, записывает зоны и снимает intent.
	clock.Advance(2 * time.Second)
	if err := execB.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if tz.callCount() != callsBefore+1 {
		t.Fatalf("ожидали запись зон после Q: было %d, стало %d", callsBefore, tz.callCount())
	}
	rec, _, _ = execB.readLeader(context.Background())
	if rec.Intent != nil {
		t.Fatalf("intent должен быть снят после сверки: %+v", rec.Intent)
	}
	if rec.AppliedAt.IsZero() {
		t.Fatal("appliedAt не установлен после сверки")
	}
}

func TestIntentConflictStops(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	seedAutoRule(t, kv, "70000000-0000-4000-8000-000000000002")

	execA := New("inst-A", kv, tz, nil, Options{})
	execA.Clock = clock
	execA.Location = utcLoc

	// Перед CAS намерения другой экземпляр перехватывает запись sched/leader.
	execA.beforeIntentCommit = func() {
		kv.putJSON(t, LeaderKey, LeaderRecord{
			V:        recordVersion,
			Owner:    "inst-B",
			Gen:      2,
			Deadline: base.Add(DefaultLease),
		})
	}

	if err := execA.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if tz.callCount() != 0 {
		t.Fatalf("при конфликте intent нельзя вызывать ChangeTimeZones, вызовов: %d", tz.callCount())
	}
}

func TestReconcileFixesLateWrite(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	ruleID := "70000000-0000-4000-8000-000000000003"
	seedAutoRule(t, kv, ruleID)

	exec := New("inst-A", kv, tz, nil, Options{})
	exec.Clock = clock
	exec.Location = utcLoc

	if err := exec.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	gateID := schedule.GateZoneID(ruleID)
	if tz.zones[gateID] == nil || len(tz.zones[gateID].Intervals) == 0 {
		t.Fatal("зона затвора не создана")
	}
	wantIntervals := slices.Clone(tz.zones[gateID].Intervals)

	// Поздняя запись старого ведущего портит зону затвора (стирает интервалы).
	tz.mu.Lock()
	tz.zones[gateID].Intervals = nil
	tz.mu.Unlock()

	// Через R = 60 с периодическая сверка восстанавливает зону.
	clock.Advance(DefaultReconcile)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	got := tz.zones[gateID].Intervals
	if len(got) != len(wantIntervals) {
		t.Fatalf("после сверки интервалов %d, ожидали %d", len(got), len(wantIntervals))
	}
	gotByID := map[string]*tzpb.TZInterval{}
	for _, leaf := range got {
		gotByID[leaf.GetId()] = leaf
	}
	for _, want := range wantIntervals {
		if !proto.Equal(gotByID[want.GetId()], want) {
			t.Fatalf("интервал %s не восстановлен: got=%v want=%v", want.GetId(), gotByID[want.GetId()], want)
		}
	}
}

func TestPulseEveryP(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()

	exec := New("inst-A", kv, tz, nil, Options{})
	exec.Clock = clock
	exec.Location = utcLoc

	// Первый проход создаёт зону pulse.
	if err := exec.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	pulseID := schedule.PulseZoneID()
	if tz.zones[pulseID].GetName() != schedule.PulseZoneName() {
		t.Fatalf("имя pulse=%q, ожидали %q", tz.zones[pulseID].GetName(), schedule.PulseZoneName())
	}
	callsAfterInit := tz.callCount()

	// До P = 5 мин зона pulse не переименовывается.
	clock.Advance(DefaultPulse - time.Second)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if tz.callCount() != callsAfterInit {
		t.Fatalf("импульс раньше P: вызовов %d вместо %d", tz.callCount(), callsAfterInit)
	}

	// В момент P зона pulse переименовывается через ModifiedZones (#1).
	clock.Advance(time.Second)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if tz.zones[pulseID].GetName() != "configurator pulse #1" {
		t.Fatalf("имя pulse=%q, ожидали configurator pulse #1", tz.zones[pulseID].GetName())
	}
	lastReq := tz.calls[len(tz.calls)-1]
	if len(lastReq.GetModifiedZones()) != 1 || lastReq.GetModifiedZones()[0].GetId() != pulseID {
		t.Fatalf("ожидали ModifiedZones для pulse, получили %+v", lastReq)
	}

	// Ещё через P — #2.
	clock.Advance(DefaultPulse)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if tz.zones[pulseID].GetName() != "configurator pulse #2" {
		t.Fatalf("имя pulse=%q, ожидали configurator pulse #2", tz.zones[pulseID].GetName())
	}
}

func TestAppliedAtAfterWrite(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	seedAutoRule(t, kv, "70000000-0000-4000-8000-000000000004")

	exec := New("inst-A", kv, tz, nil, Options{})
	exec.Clock = clock
	exec.Location = utcLoc

	var appliedDuringWrite time.Time
	tz.onChange = func(_ *tzpb.ChangeTimeZonesRequest) error {
		appliedDuringWrite, _ = exec.Applied(context.Background())
		return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "нет SETTINGS_SETUP")
	}
	if err := exec.Step(context.Background(), true); err == nil {
		t.Fatal("ожидали ошибку прав")
	}
	if !appliedDuringWrite.IsZero() {
		t.Fatalf("appliedAt не должен обновляться до записи: %v", appliedDuringWrite)
	}
	if exec.RightsErrors.Load() != 1 {
		t.Fatalf("счётчик ошибок прав=%d, ожидали 1", exec.RightsErrors.Load())
	}
	afterFail, _ := exec.Applied(context.Background())
	if !afterFail.IsZero() {
		t.Fatalf("appliedAt не должен обновляться после отказа записи: %v", afterFail)
	}

	// Успешный проход: appliedAt обновляется только после записи и перечитывания.
	clock.Advance(time.Second)
	tz.onChange = func(_ *tzpb.ChangeTimeZonesRequest) error {
		appliedDuringWrite, _ = exec.Applied(context.Background())
		return nil
	}
	if err := exec.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !appliedDuringWrite.IsZero() {
		t.Fatalf("appliedAt обновился во время ChangeTimeZones: %v", appliedDuringWrite)
	}
	afterOK, _ := exec.Applied(context.Background())
	if !afterOK.Equal(base.Add(time.Second)) {
		t.Fatalf("appliedAt=%v, ожидали %v", afterOK, base.Add(time.Second))
	}
}

func TestNoWriteAfterDeadline(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	seedAutoRule(t, kv, "70000000-0000-4000-8000-000000000005")

	exec := New("inst-A", kv, tz, nil, Options{})
	exec.Clock = clock
	exec.Location = utcLoc

	// После фиксации intent часы уходят за deadline - S: отправка ChangeTimeZones запрещена.
	exec.afterIntentCommit = func() {
		clock.Advance(DefaultLease - DefaultSkew)
	}

	if err := exec.Step(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if tz.callCount() != 0 {
		t.Fatalf("вызов ChangeTimeZones после deadline - S запрещён, вызовов: %d", tz.callCount())
	}
}

func TestModifiedIntervalsUsedForSameID(t *testing.T) {
	leafA := &tzpb.TZInterval{
		Id:            "leaf-1",
		Start:         &tzpb.TZStartPoint{Year: 2026, Month: 12, DayOfMonth: 12, DayOfWeek: -1, Hour: 8},
		LengthSeconds: 3600,
	}
	leafB := proto.CloneOf(leafA)
	leafB.PeriodSeconds = 60

	actual := map[string]*tzpb.TimeZone{"z1": {Id: "z1", Name: "z1", Intervals: []*tzpb.TZInterval{leafA}}}
	desired := map[string]*tzpb.TimeZone{"z1": {Id: "z1", Name: "z1", Intervals: []*tzpb.TZInterval{leafB}}}

	delta, changed := buildDelta(actual, desired)
	if !changed {
		t.Fatal("ожидали дельту")
	}
	if len(delta.ModifiedIntervals) != 1 || len(delta.RemovedIntervals) != 0 || len(delta.AddedIntervals) != 0 {
		t.Fatalf("ожидали modified_intervals (Н-183), получили mod=%d rem=%d add=%d",
			len(delta.ModifiedIntervals), len(delta.RemovedIntervals), len(delta.AddedIntervals))
	}
}

func TestHorizonExtendsOncePerDay(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	from1, hor1 := computeHorizon(base, time.Time{}, 7)
	if !hor1.Equal(time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("hor1=%v", hor1)
	}
	if !from1.Equal(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("from1=%v", from1)
	}
	// Через 13 часов (23:00 того же дня) до T остаётся 6 сут 1 ч >= 6 сут: окно не сдвигается.
	from2, hor2 := computeHorizon(base.Add(13*time.Hour), hor1, 7)
	if !hor2.Equal(hor1) || !from2.Equal(from1) {
		t.Fatalf("окно сдвинулось раньше срока: from=%v hor=%v", from2, hor2)
	}
	// В 00:01 следующего дня остаётся 5 сут 23 ч 59 м < 6 сут: окно продлевается на сутки.
	from3, hor3 := computeHorizon(time.Date(2026, 12, 13, 0, 1, 0, 0, time.UTC), hor1, 7)
	if !hor3.Equal(time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)) || !from3.Equal(time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("окно не продлилось: from=%v hor=%v", from3, hor3)
	}
}

func TestFakeNGPConvergenceAndBatching(t *testing.T) {
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := fakengp.New(fakengp.Options{
		Password:               "secret",
		TimezoneOperationLimit: 50,
	})
	if err := srv.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(srv)
	t.Cleanup(stop)

	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufconn"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dialBuf(ctx, addr)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	sess, err := conn.Authenticate(context.Background(), "root", "secret")
	if err != nil {
		t.Fatal(err)
	}
	authDo := func(ctx context.Context, fn func(context.Context) error) error {
		return fn(ngp.WithToken(ctx, sess.Token))
	}
	sysCtx := ngp.WithToken(context.Background(), sess.Token)

	// Чужая зона NGP не должна быть затронута, а осиротевшая зона удалённого правила — должна быть удалена.
	orphanRuleID := "70000000-0000-4000-8000-000000000099"
	foreignZoneID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	if err := conn.ChangeTimeZones(sysCtx, &tzpb.ChangeTimeZonesRequest{
		AddedZones: []*tzpb.TimeZone{
			{Id: foreignZoneID, Name: "Foreign NGP Zone"},
			{Id: schedule.GateZoneID(orphanRuleID), Name: schedule.GateZoneName(orphanRuleID)},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Записываем расписание (каждый день с шагом, дающим >30 листьев за 7 суток для проверки батчинга!),
	// правило с условием time и правило со стартом schedule (runAt).
	schedID := "f0000000-0000-4000-8000-000000000001"
	day := schedule.Day{{"01:00", "02:00"}, {"04:00", "05:00"}, {"08:00", "09:00"}, {"12:00", "13:00"}, {"16:00", "17:00"}, {"20:00", "21:00"}}
	sched := schedule.Schedule{ID: schedID, Name: "Много окон", Kind: "week", Week: []schedule.Day{day, day, day, day, day, day, day}}
	seedRows, err := schedules.SeedRecords([]schedule.Schedule{sched}, schedule.Modes{})
	if err != nil {
		t.Fatal(err)
	}

	eventRuleID := "70000000-0000-4000-8000-000000000010"
	schedRuleID := "70000000-0000-4000-8000-000000000011"
	manualRuleID := "70000000-0000-4000-8000-000000000012"
	mkRuleRow := func(id string, content rulecomp.Content) ngp.KVRecord {
		raw, err := json.Marshal(rules.Record{V: 1, Epoch: "e", N: 1, Enabled: true, Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return ngp.KVRecord{Key: rules.RecordKey(id), Value: raw}
	}
	rows := append(seedRows,
		mkRuleRow(eventRuleID, rulecomp.Content{
			"name": "Event", "enabled": true, "start": "event", "runMode": "auto",
			"conditions": []any{map[string]any{"kind": "time", "scheduleId": schedID}},
		}),
		mkRuleRow(schedRuleID, rulecomp.Content{
			"name": "Sched", "enabled": true, "start": "schedule", "runMode": "auto",
			"runAt": map[string]any{"days": []int{1, 3, 5}, "time": "09:30"},
		}),
		mkRuleRow(manualRuleID, rulecomp.Content{
			"name": "Manual", "enabled": true, "start": "event", "runMode": "manual",
		}),
	)
	if res, err := conn.KVCommit(sysCtx, rows); err != nil || res.Conflict {
		t.Fatalf("KVCommit seed: %v, conflict=%v", err, res.Conflict)
	}

	clock := newManualClock(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC))
	exec := New("inst-1", conn, conn, authDo, Options{MaxBatchOps: 40})
	exec.Clock = clock
	exec.Location = utcLoc

	// Один проход сходится к желаемым зонам, соблюдая TimezoneOperationLimit = 50 (42 листа у eventRuleID!).
	if err := exec.Step(context.Background(), true); err != nil {
		t.Fatalf("Step 1: %v", err)
	}

	zones, err := conn.ListTimeZones(sysCtx, false)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*tzpb.TimeZone{}
	for _, z := range zones {
		byID[z.GetId()] = z
	}
	if byID[foreignZoneID] == nil {
		t.Fatal("чужая зона NGP была удалена")
	}
	if byID[schedule.GateZoneID(orphanRuleID)] != nil {
		t.Fatal("осиротевшая зона удалённого правила не удалена")
	}
	if byID[schedule.GateZoneID(manualRuleID)] != nil {
		t.Fatal("для ручного правила не должно быть зоны затвора")
	}
	if got := len(byID[schedule.GateZoneID(eventRuleID)].GetIntervals()); got != 42 {
		t.Fatalf("листьев у eventRuleID=%d, ожидали 42 (6 окон * 7 суток, хвост Г1)", got)
	}
	if got := len(byID[schedule.GateZoneID(schedRuleID)].GetIntervals()); got != 2 {
		t.Fatalf("листьев у schedRuleID=%d, ожидали 2 (полное окно + хвост Г2)", got)
	}
	if got := len(byID[schedule.RunZoneID(schedRuleID)].GetIntervals()); got != 3 {
		t.Fatalf("листьев у run(schedRuleID)=%d, ожидали 3 (дни 1, 3, 5)", got)
	}
	if byID[schedule.PulseZoneID()] == nil {
		t.Fatal("зона pulse не создана")
	}

	// WaitApplied сразу возвращает nil, так как appliedAt >= base.
	if err := exec.WaitApplied(context.Background(), clock.Now()); err != nil {
		t.Fatalf("WaitApplied: %v", err)
	}

	// Без изменений входов периодический шаг не повторяет сверку до R (находка T-13 на make run2:
	// BatchGetZones и Commit записи ведущего на каждом опросе).
	srv.ResetCalls()
	for range 3 {
		clock.Advance(time.Second)
		if err := exec.Step(context.Background(), false); err != nil {
			t.Fatalf("периодический шаг: %v", err)
		}
	}
	if n := srv.Calls()["/axxonsoft.bl.tz.TimeZoneManager/BatchGetZones"]; n != 0 {
		t.Fatalf("периодический шаг без изменений входов читал зоны %d раз: %v", n, srv.Calls())
	}
	// Изменённый вход (ручной режим) — сверка на ближайшем шаге, не дожидаясь R.
	modeRows, err := schedules.SeedRecords(nil, schedule.Modes{Items: []schedule.ObjectMode{{ID: "f0000000-0000-4000-8000-0000000000aa", Name: "Обслуживание", Off: schedule.ModeOff{All: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	current, err := conn.KVGet(sysCtx, []ngp.KVRecord{{Key: schedules.ModesKey}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for i := range modeRows {
		if modeRows[i].Key == schedules.ModesKey && len(current) > 0 {
			modeRows[i].Revision = current[0].Revision
		}
	}
	if res, err := conn.KVCommit(sysCtx, modeRows); err != nil || res.Conflict {
		t.Fatalf("KVCommit режимов: %v, conflict=%v", err, res.Conflict)
	}
	clock.Advance(time.Second)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatalf("шаг после изменения входа: %v", err)
	}
	if n := srv.Calls()["/axxonsoft.bl.tz.TimeZoneManager/BatchGetZones"]; n == 0 {
		t.Fatal("изменение входа не вызвало сверку до R")
	}
	srv.ResetCalls()
	clock.Advance(DefaultReconcile)
	if err := exec.Step(context.Background(), false); err != nil {
		t.Fatalf("шаг после R: %v", err)
	}
	if n := srv.Calls()["/axxonsoft.bl.tz.TimeZoneManager/BatchGetZones"]; n == 0 {
		t.Fatal("после R сверка не прошла")
	}
}

// Контракт: пока режим не применён к правилу, RuleStatus.state: off не отдают (../consolem/api/BACKEND.md:567).
// ActiveMode исполнителя считает режим по входам, которые ведущий уже записал в зоны NGP.
func TestActiveModeOnlyAfterApplied(t *testing.T) {
	base := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	clock := newManualClock(base)
	kv := newMemKV()
	tz := newMemTZ()
	ruleID := "70000000-0000-4000-8000-000000000005"
	modeID := "f0000000-0000-4000-8000-0000000000ab"
	seedAutoRule(t, kv, ruleID)
	kv.putJSON(t, schedules.ModesKey, schedule.Modes{Items: []schedule.ObjectMode{{
		ID: modeID, Name: "Обслуживание", Off: schedule.ModeOff{RuleIDs: []string{ruleID}},
	}}})

	exec := New("inst-A", kv, tz, nil, Options{})
	exec.Clock = clock
	exec.Location = utcLoc
	ctx := context.Background()

	if mode, err := exec.ActiveMode(ctx, clock.Now()); err != nil || mode != nil {
		t.Fatalf("до первой сверки: режим %v, ошибка %v; ожидали nil", mode, err)
	}
	if err := exec.Step(ctx, true); err != nil {
		t.Fatal(err)
	}
	if mode, err := exec.ActiveMode(ctx, clock.Now()); err != nil || mode != nil {
		t.Fatalf("после сверки без режима: %v, %v", mode, err)
	}

	// Ручной режим записан, NGP отказал в записи зон: режим не применён.
	clock.Advance(time.Second)
	kv.putJSON(t, schedules.CurrentKey, schedule.ManualMode{ModeID: &modeID, Until: base.Add(time.Hour), By: "root"})
	tz.failNext = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "NGP недоступен")
	if err := exec.Step(ctx, true); err == nil {
		t.Fatal("ожидали ошибку записи зон")
	}
	if mode, err := exec.ActiveMode(ctx, clock.Now()); err != nil || mode != nil {
		t.Fatalf("режим не применён, а ActiveMode=%v (ошибка %v)", mode, err)
	}

	// Повтор записи прошёл: режим применён.
	clock.Advance(time.Second)
	if err := exec.Step(ctx, true); err != nil {
		t.Fatal(err)
	}
	mode, err := exec.ActiveMode(ctx, clock.Now())
	if err != nil || mode == nil || mode.ID != modeID || !slices.Contains(mode.Off.RuleIDs, ruleID) {
		t.Fatalf("после применения ActiveMode=%+v, ошибка %v; ожидали режим %s", mode, err, modeID)
	}

	// Ручной режим истёк: применённые входы дают обычную работу без новой сверки.
	clock.Advance(2 * time.Hour)
	if mode, err := exec.ActiveMode(ctx, clock.Now()); err != nil || mode != nil {
		t.Fatalf("после срока ручного режима: %v, %v", mode, err)
	}
}
