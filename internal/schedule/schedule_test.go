package schedule_test

import (
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"testing"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/schedule"
)

var systemZone = time.FixedZone("UTC+5", 5*60*60)

func at(s string) time.Time {
	return mustTime("2006-01-02 15:04", s, systemZone)
}

func mustTime(layout, s string, loc *time.Location) time.Time {
	t, err := time.ParseInLocation(layout, s, loc)
	if err != nil {
		panic(err)
	}
	return t
}

func checkActive(t *testing.T, s schedule.Schedule, want bool, times ...string) {
	t.Helper()
	for _, dt := range times {
		if got := s.Active(at(dt)); got != want {
			t.Errorf("Active(%s) = %v, ждём %v", dt, got, want)
		}
	}
}

func TestWeekCrossMidnight(t *testing.T) {
	s := schedule.Schedule{Kind: "week", Week: []schedule.Day{
		{{"22:00", "06:00"}}, nil, nil, nil, nil, nil, {{"18:00", "24:00"}},
	}}
	checkActive(t, s, true, "2026-12-06 23:59", "2026-12-07 22:00", "2026-12-08 05:59")
	checkActive(t, s, false, "2026-12-07 00:00", "2026-12-07 21:59", "2026-12-08 06:00", "2026-12-09 05:59")
}

func TestCycleStartAndLength(t *testing.T) {
	s := schedule.Schedule{Kind: "cycle", Cycle: &schedule.Cycle{Start: "2026-12-07", Length: 3,
		Days: []schedule.Day{{{"22:00", "06:00"}}, nil, {{"08:00", "10:00"}}},
	}}
	checkActive(t, s, true, "2026-12-06 08:00", "2026-12-07 22:00", "2026-12-08 00:00", "2026-12-10 22:00")
	checkActive(t, s, false, "2026-12-07 08:00", "2026-12-08 06:00", "2026-12-09 10:00")
	checkActive(t, schedule.Schedule{Kind: "cycle"}, false, "2026-12-07 22:00")
	s.Cycle.Start = "2026-02-30"
	checkActive(t, s, false, "2026-12-07 22:00")
}

func TestDatesIntervals(t *testing.T) {
	s := schedule.Schedule{Kind: "dates", Dates: []schedule.Date{
		{Date: "2026-12-07", Intervals: schedule.Day{{"09:00", "10:00"}, {"22:00", "06:00"}}},
		{Date: "2026-12-09", Intervals: schedule.Day{{"22:00", "24:00"}}},
	}}
	checkActive(t, s, true, "2026-12-07 09:00", "2026-12-08 05:59", "2026-12-09 23:59")
	checkActive(t, s, false, "2026-12-07 10:00", "2026-12-08 06:00", "2026-12-10 00:00")
}

func TestActiveModeManualWins(t *testing.T) {
	in := schedule.Inputs{
		Schedules: map[string]schedule.Schedule{"all": {Kind: "always"}},
		Modes:     schedule.Modes{Items: []schedule.ObjectMode{{ID: "auto", ScheduleID: new("all")}, {ID: "service"}}},
		Current:   &schedule.ManualMode{ModeID: new("service"), Until: at("2026-12-07 09:10"), By: "operator"},
	}
	got := in.ActiveMode(at("2026-12-07 09:09"))
	if got.ModeID != "service" || got.Source != schedule.SourceManual || got.By != "operator" || !got.Until.Equal(in.Current.Until) {
		t.Fatalf("ручной режим: %+v", got)
	}
	for _, id := range []*string{nil, new("")} {
		in.Current.ModeID = id
		if got := in.ActiveMode(at("2026-12-07 09:09")); got.ModeID != "" || got.Source != schedule.SourceManual {
			t.Errorf("обычная работа вручную: %+v", got)
		}
	}
	if got := in.ActiveMode(in.Current.Until); got.ModeID != "auto" || got.Source != schedule.SourceSchedule {
		t.Errorf("после ручного режима: %+v", got)
	}
}

func TestActiveModeFirstInItems(t *testing.T) {
	in := schedule.Inputs{
		Schedules: map[string]schedule.Schedule{"all": {Kind: "always"}},
		Modes:     schedule.Modes{Items: []schedule.ObjectMode{{ID: "empty"}, {ID: "first", ScheduleID: new("all")}, {ID: "second", ScheduleID: new("all")}}, Otherwise: new("empty")},
	}
	now := at("2026-12-07 09:00")
	for _, want := range []string{"first", "empty", ""} {
		if got := in.ActiveMode(now); got.ModeID != want || got.Source != schedule.SourceSchedule {
			t.Errorf("ActiveMode = %+v, ждём %q", got, want)
		}
		delete(in.Schedules, "all")
		if want == "empty" {
			in.Modes.Otherwise = nil
		}
	}
}

func TestOverlap14Days(t *testing.T) {
	now := at("2026-12-07 00:00")
	in := schedule.Inputs{
		Schedules: map[string]schedule.Schedule{
			"a": {Kind: "dates", Dates: []schedule.Date{
				{Date: "2026-12-20", Intervals: schedule.Day{{"12:00", "12:02"}, {"13:00", "13:02"}}},
				{Date: "2026-12-21", Intervals: schedule.Day{{"00:00", "00:03"}}},
			}},
			"b":       {Kind: "always"},
			"outside": {Kind: "dates", Dates: []schedule.Date{{Date: "2026-12-21", Intervals: schedule.Day{{"00:00", "00:02"}}}}},
		},
		Modes: schedule.Modes{Items: []schedule.ObjectMode{{ID: "first", ScheduleID: new("a")}, {ID: "second", ScheduleID: new("b")}, {ID: "third"}}},
	}
	want := schedule.Conflict{ModeID: "first", OtherModeID: "second", From: at("2026-12-20 12:00"), To: at("2026-12-20 12:02")}
	if got := in.Overlap(now); got == nil || *got != want {
		t.Fatalf("Overlap = %+v, ждём %+v", got, want)
	}
	if got := in.OverlapChanges(now, in.Modes); got != nil {
		t.Errorf("прежнее пересечение: %+v", got)
	}
	old := schedule.Modes{Items: in.Modes.Items[:1]}
	want.ModeID, want.OtherModeID = "second", "first"
	if got := in.OverlapChanges(now, old); got == nil || *got != want {
		t.Errorf("новый режим: %+v, ждём %+v", got, want)
	}
	in.Modes.Items[0].ScheduleID = new("outside")
	if got := in.Overlap(now); got != nil {
		t.Errorf("пересечение за горизонтом: %+v", got)
	}
	in.Modes.Items[0].ScheduleID = new("b")
	if got := in.Overlap(now); got == nil || !got.From.Equal(now) || !got.To.Equal(now.Add(14*24*time.Hour)) {
		t.Errorf("пересечение на всём горизонте: %+v", got)
	}
}

func interval(from, to time.Time) schedule.Interval {
	return schedule.Interval{From: from, To: to}
}

func requireGate(t *testing.T, in schedule.Inputs, id string, from, to time.Time, want ...schedule.Interval) {
	t.Helper()
	if got := in.Gate(id, from, to); !reflect.DeepEqual(got, want) {
		t.Fatalf("Gate = %+v, ждём %+v", got, want)
	}
}

func TestGateOffAllAndRuleIds(t *testing.T) {
	from, to := at("2026-12-07 09:00"), at("2026-12-07 10:00")
	until := from.Add(35*time.Minute + 17*time.Second)
	in := schedule.Inputs{
		Rules:   map[string]schedule.Rule{"r": {}, "other": {}},
		Modes:   schedule.Modes{Items: []schedule.ObjectMode{{ID: "service", Off: schedule.ModeOff{All: true}}}},
		Current: &schedule.ManualMode{ModeID: new("service"), Until: until},
	}
	requireGate(t, in, "r", from, to, interval(until, to))
	in.Modes.Items[0].Off = schedule.ModeOff{RuleIDs: []string{"r"}}
	requireGate(t, in, "r", from, to, interval(until, to))
	requireGate(t, in, "other", from, to, interval(from, to))
	requireGate(t, in, "missing", from, to)
	requireGate(t, in, "r", to, from)
}

func TestGateTimeCondition(t *testing.T) {
	in := schedule.Inputs{
		Schedules: map[string]schedule.Schedule{"time": {Kind: "dates", Dates: []schedule.Date{{Date: "2026-12-07", Intervals: schedule.Day{{"09:01", "09:02"}, {"09:03", "09:05"}}}}}},
		Rules:     map[string]schedule.Rule{"r": {Conditions: []schedule.Condition{{Kind: "time", ScheduleID: "time"}, {Kind: "online"}}}},
	}
	from := at("2026-12-07 09:00").Add(20 * time.Second)
	to := at("2026-12-07 09:04").Add(20 * time.Second)
	requireGate(t, in, "r", from, to, interval(at("2026-12-07 09:01"), at("2026-12-07 09:02")), interval(at("2026-12-07 09:03"), to))
	delete(in.Schedules, "time")
	requireGate(t, in, "r", from, to)
}

func TestGateModeCondition(t *testing.T) {
	var content rulecomp.Content
	if err := json.Unmarshal([]byte(`{"conditions":[{"kind":"mode","modeIds":["selected"]},{"kind":"time","scheduleId":"a"}]}`), &content); err != nil {
		t.Fatal(err)
	}
	from, to := at("2026-12-07 09:00"), at("2026-12-07 10:00")
	until := from.Add(time.Minute)
	in := schedule.Inputs{
		Schedules: map[string]schedule.Schedule{"a": {Kind: "always"}},
		Rules:     map[string]schedule.Rule{"r": schedule.RuleFromContent(content)},
		Modes:     schedule.Modes{Items: []schedule.ObjectMode{{ID: "selected", ScheduleID: new("a")}}},
		Current:   &schedule.ManualMode{Until: until},
	}
	requireGate(t, in, "r", from, to, interval(until, to))
	in.Modes.Items[0].Off.All = true
	requireGate(t, in, "r", from, to)
}

func TestLeavesMergedAndValid(t *testing.T) {
	a, b, c, d := at("2026-12-07 09:00"), at("2026-12-07 10:00"), at("2026-12-07 11:00"), at("2026-12-07 12:00")
	intervals := []schedule.Interval{interval(c, d), interval(a, b), interval(b, c), interval(a.Add(time.Minute), b)}
	before := append([]schedule.Interval(nil), intervals...)
	got, err := schedule.Leaves(schedule.GateZoneID("r"), intervals, schedule.TailClosed)
	if err != nil || len(got) != 1 {
		t.Fatalf("Leaves = %v, %v", got, err)
	}
	p := got[0].Start
	if got[0].LengthSeconds != 10800 || got[0].PeriodSeconds != 0 || p.Year != 2026 || p.Month != 12 || p.DayOfMonth != 7 ||
		p.DayOfWeek != -1 || p.Hour != 9 || p.Minute != 0 || p.Second != 0 || p.Millisecond != 0 {
		t.Errorf("объединённый лист: %v", got[0])
	}
	if err := schedule.ValidateLeaf(got[0]); err != nil {
		t.Error(err)
	}
	if !reflect.DeepEqual(before, intervals) {
		t.Errorf("изменились входные интервалы: %v", intervals)
	}
}

func TestLeafIDsDeterministic(t *testing.T) {
	start := at("2026-12-07 09:00")
	gate, run, pulse := schedule.GateZoneID("r"), schedule.RunZoneID("r"), schedule.PulseZoneID()
	leaf := schedule.LeafID(gate, start, 60)
	ids := []string{gate, run, pulse, leaf, schedule.GateZoneID("other"), schedule.LeafID(run, start, 60), schedule.LeafID(gate, start, 61), schedule.LeafID(gate, start.Add(time.Second), 60)}
	pattern := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || !pattern.MatchString(id) {
			t.Errorf("неуникальный или некорректный UUID v5 %q", id)
		}
		seen[id] = true
	}
	if leaf != schedule.LeafID(schedule.GateZoneID("r"), start, 60) || pulse != schedule.PulseZoneID() || run != schedule.RunZoneID("r") {
		t.Fatal("изменился UUID")
	}
	if schedule.GateZoneName("r") != "configurator gate r" || schedule.RunZoneName("r") != "configurator run r" || schedule.PulseZoneName() != "configurator pulse" {
		t.Fatal("неверные имена зон")
	}
}

func TestTailOpenClosed(t *testing.T) {
	from, to := at("2026-12-07 09:00"), at("2026-12-07 10:00")
	window := []schedule.Interval{interval(from, to.Add(-time.Minute))}
	got, err := schedule.LeavesThrough("zone", window, schedule.TailOpen, to)
	if err != nil || len(got) != 2 || got[1].LengthSeconds != 1 || got[1].PeriodSeconds != 1 ||
		got[1].Id != schedule.LeafID("zone", to, 1) || got[1].Start.Hour != 10 || got[1].Start.Minute != 0 {
		t.Fatalf("Г2: %v, %v", got, err)
	}
	got, err = schedule.LeavesThrough("zone", nil, schedule.TailOpen, to)
	if err != nil || len(got) != 1 || got[0].Id != schedule.LeafID("zone", to, 1) {
		t.Fatalf("Г2 с пустым окном: %v, %v", got, err)
	}
	got, err = schedule.Leaves("zone", window, schedule.TailOpen)
	if err != nil || len(got) != 2 || got[1].Id != schedule.LeafID("zone", window[0].To, 1) {
		t.Fatalf("Г2 от последней границы: %v, %v", got, err)
	}
	got, err = schedule.Leaves("zone", window, schedule.TailClosed)
	if err != nil || len(got) != 1 || got[0].PeriodSeconds != 0 {
		t.Fatalf("Г1: %v, %v", got, err)
	}
}

func TestRejectAstroOverridesValid(t *testing.T) {
	for _, tc := range []struct {
		s     schedule.Schedule
		field string
	}{
		{schedule.Schedule{Kind: "astro"}, "kind"},
		{schedule.Schedule{Kind: "week", Overrides: []schedule.Override{{DayGroupID: "special"}}}, "overrides"},
		{schedule.Schedule{Kind: "always", Valid: &schedule.Validity{From: "2026-12-07"}}, "valid"},
		{schedule.Schedule{Kind: "always", Valid: &schedule.Validity{To: "2026-12-07"}}, "valid"},
	} {
		p := schedule.ValidateSchedule(tc.s)
		if p == nil || p.Code != "NOT_SUPPORTED" || p.Status != 422 || p.Field != tc.field {
			t.Errorf("schedule.ValidateSchedule(%+v) = %+v", tc.s, p)
		}
	}
	if err := schedule.ValidateSchedule(schedule.Schedule{Kind: "always", Valid: &schedule.Validity{}}); err != nil {
		t.Fatal(err)
	}
}

func TestReadLegacySchedules(t *testing.T) {
	checkActive(t, schedule.Schedule{Kind: "astro"}, false, "2026-12-07 12:00")
	s := schedule.Schedule{Kind: "cycle", Cycle: &schedule.Cycle{Start: "2026-12-07", Length: 1, Days: []schedule.Day{{{"22:00", "06:00"}}}},
		Overrides: []schedule.Override{{Mode: "none"}}, Valid: &schedule.Validity{From: "2026-12-07", To: "2026-12-07"}}
	checkActive(t, s, true, "2026-12-07 22:00", "2026-12-08 05:59")
	checkActive(t, s, false, "2026-12-07 05:59", "2026-12-08 22:00")
}

func TestValidateLeaf(t *testing.T) {
	base := func() *tzpb.TZInterval {
		return &tzpb.TZInterval{Start: &tzpb.TZStartPoint{Year: 2028, Month: 2, DayOfMonth: 29, DayOfWeek: -1}, LengthSeconds: 1}
	}
	if err := schedule.ValidateLeaf(base()); err != nil {
		t.Fatal(err)
	}
	if schedule.ValidateLeaf(nil) == nil || schedule.ValidateLeaf(&tzpb.TZInterval{}) == nil {
		t.Fatal("принят пустой лист")
	}
	for name, change := range map[string]func(*tzpb.TZInterval){
		"length":      func(x *tzpb.TZInterval) { x.LengthSeconds = 0 },
		"year":        func(x *tzpb.TZInterval) { x.Start.Year = 2101 },
		"date":        func(x *tzpb.TZInterval) { x.Start.DayOfMonth = 31 },
		"non-leap":    func(x *tzpb.TZInterval) { x.Start.Year = 2100 },
		"two days":    func(x *tzpb.TZInterval) { x.Start.DayOfWeek = 2 },
		"month":       func(x *tzpb.TZInterval) { x.Start.Month = 0 },
		"hour":        func(x *tzpb.TZInterval) { x.Start.Hour = 24 },
		"minute":      func(x *tzpb.TZInterval) { x.Start.Minute = 60 },
		"second":      func(x *tzpb.TZInterval) { x.Start.Second = -2 },
		"millisecond": func(x *tzpb.TZInterval) { x.Start.Millisecond = 1000 },
		"empty start": func(x *tzpb.TZInterval) {
			x.Start = &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: -1, Hour: -1, Minute: -1, Second: -1, Millisecond: -1}
		},
	} {
		x := base()
		change(x)
		if schedule.ValidateLeaf(x) == nil {
			t.Errorf("%s: принят плохой лист %v", name, x)
		}
	}
}

func TestLeavesRejectInvalidWindow(t *testing.T) {
	from := at("2026-12-07 09:00")
	for _, iv := range []schedule.Interval{
		interval(from, from), interval(from, from.Add(-time.Second)),
		interval(from, from.Add((math.MaxUint32+1)*time.Second)),
		interval(from.AddDate(-27, 0, 0), from.AddDate(-26, 0, 0)),
	} {
		if _, err := schedule.Leaves("zone", []schedule.Interval{iv}, schedule.TailClosed); err == nil {
			t.Errorf("принят плохой интервал %+v", iv)
		}
	}
	if _, err := schedule.Leaves("zone", nil, schedule.TailOpen); err == nil {
		t.Error("Г2 принят без горизонта")
	}
	if _, err := schedule.LeavesThrough("zone", []schedule.Interval{interval(from, from.Add(time.Minute))}, schedule.TailOpen, from); err == nil {
		t.Error("интервал заканчивается за горизонтом")
	}
}

func TestLeavesSecondResolution(t *testing.T) {
	from := at("2026-12-07 09:00")
	output, err := schedule.Leaves("zone", []schedule.Interval{
		interval(from.Add(200*time.Millisecond), from.Add(1200*time.Millisecond)),
		interval(from.Add(1800*time.Millisecond), from.Add(3*time.Second)),
	}, schedule.TailClosed)
	if err != nil || len(output) != 1 || output[0].Start.Second != 1 || output[0].LengthSeconds != 2 {
		t.Fatalf("листья после округления: %v, %v", output, err)
	}
	output, err = schedule.Leaves("zone", []schedule.Interval{
		interval(from.Add(200*time.Millisecond), from.Add(500*time.Millisecond)),
	}, schedule.TailOpen)
	if err != nil || len(output) != 1 || output[0].Start.Second != 1 || output[0].PeriodSeconds != 1 {
		t.Fatalf("хвост после округления: %v, %v", output, err)
	}
}

func TestRunLeaves(t *testing.T) {
	got, err := schedule.RunLeaves("r", schedule.RunAt{Days: []int{7, 1, 1}, Time: "08:26"})
	if err != nil || len(got) != 2 {
		t.Fatalf("RunLeaves = %v, %v", got, err)
	}
	for i, day := range []int32{1, 7} {
		x := got[i]
		if x.Start.Year != -1 || x.Start.Month != -1 || x.Start.DayOfMonth != -1 || x.Start.DayOfWeek != day ||
			x.Start.Hour != 8 || x.Start.Minute != 26 || x.LengthSeconds != 60 || x.PeriodSeconds != 0 || schedule.ValidateLeaf(x) != nil {
			t.Errorf("недельный лист: %v", x)
		}
	}
	next, err := schedule.RunLeaves("r", schedule.RunAt{Days: []int{7}, Time: "24:00"})
	if err != nil || len(next) != 1 || next[0].Start.DayOfWeek != 1 || next[0].Start.Hour != 0 {
		t.Fatalf("старт в 24:00: %v, %v", next, err)
	}
	for _, v := range []schedule.RunAt{
		{Days: []int{0}, Time: "10:00"},
		{Days: []int{1}, Time: "24:01"},
		{Days: []int{1}, Time: "10:00", EveryMin: new(1)},
		{Days: []int{1}, Time: "10:00", RandomShift: true},
	} {
		if _, err := schedule.RunLeaves("r", v); err == nil {
			t.Errorf("принят плохой runAt: %+v", v)
		}
	}
}
