package rulecomp_test

import (
	"testing"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/schedule"
)

func TestCompileGateAndScheduleStart(t *testing.T) {
	idx := newFakeIndex()

	// Старт event → режим time_zone{gate(ruleID)}.
	ev := eventContent("motion", target(cameraID))
	evMacro := compile(t, ev, idx)
	if got := evMacro.Mode.GetTimeZone().GetTimezoneId(); got != schedule.GateZoneID(ruleID) {
		t.Fatalf("event gate = %q, want %q", got, schedule.GateZoneID(ruleID))
	}

	// Старт schedule с runAt → режим time_zone{gate(ruleID)} и TimeZoneMacroCondition{run(ruleID), BEGINNING}.
	sch := content()
	sch["start"] = "schedule"
	sch["runMode"] = "always"
	sch["runAt"] = map[string]any{"days": []any{1, 3, 5}, "time": "08:30"}
	schMacro := compile(t, sch, idx)
	if got := schMacro.Mode.GetTimeZone().GetTimezoneId(); got != schedule.GateZoneID(ruleID) {
		t.Fatalf("schedule gate = %q, want %q", got, schedule.GateZoneID(ruleID))
	}
	tzCond := schMacro.Conditions[0].GetTimezone()
	if tzCond == nil || tzCond.GetTimezoneId() != schedule.RunZoneID(ruleID) || tzCond.GetBoundaryCase() != logic.TimeZoneMacroCondition_TB_BEGINING {
		t.Fatalf("schedule condition = %+v", schMacro.Conditions)
	}

	// Старт manual и runMode: manual остаются в common.
	manual := compile(t, content(), idx)
	if manual.Mode.GetCommon() == nil {
		t.Fatalf("manual mode = %+v, want common", manual.Mode)
	}
	manualEv := eventContent("motion", target(cameraID))
	manualEv["runMode"] = "manual"
	manualEvMacro := compile(t, manualEv, idx)
	if manualEvMacro.Mode.GetCommon() == nil || len(manualEvMacro.Conditions) != 0 {
		t.Fatalf("runMode=manual macro = %+v / %+v", manualEvMacro.Mode, manualEvMacro.Conditions)
	}
}

func TestCompileGateConditionsOmittedFromMacro(t *testing.T) {
	idx := newFakeIndex()
	c := eventContent("motion", target(cameraID))
	c["conditions"] = []any{
		map[string]any{"kind": "time", "scheduleId": "f0000001-0000-4000-8000-000000000000"},
		map[string]any{"kind": "mode", "modeIds": []any{"f0000002-0000-4000-8000-000000000000"}},
		map[string]any{"kind": "armed", "target": target(cameraID), "value": true},
	}
	m := compile(t, c, idx)
	// В макрос попадает только armed; time и mode несёт зона-затвор.
	if len(m.Rules) != 1 || m.Rules[0].GetCheck().GetArming() == nil {
		t.Fatalf("rules = %+v, want single arming check", m.Rules)
	}

	// Только time и mode → действия на верхнем уровне без MacroCheckRule.
	c2 := eventContent("motion", target(cameraID))
	c2["conditions"] = []any{
		map[string]any{"kind": "time", "scheduleId": "f0000001-0000-4000-8000-000000000000"},
		map[string]any{"kind": "mode", "modeIds": []any{"f0000002-0000-4000-8000-000000000000"}},
	}
	m2 := compile(t, c2, idx)
	if len(m2.Rules) != 1 || m2.Rules[0].GetCheck() != nil {
		t.Fatalf("rules = %+v, want direct action without check", m2.Rules)
	}
}

func TestCheckScheduleAndGateConditionsValidation(t *testing.T) {
	idx := newFakeIndex()

	noRunAt := content()
	noRunAt["start"] = "schedule"
	requireIssue(t, rulecomp.Check(noRunAt, true, idx), "RULE_INVALID", "start", "rule.noRunAt")

	badTime := content()
	badTime["start"] = "schedule"
	badTime["runAt"] = map[string]any{"days": []any{1}, "time": "25:00"}
	requireIssue(t, rulecomp.Check(badTime, true, idx), "RULE_INVALID", "start", "rule.noRunAt")

	emptyDays := content()
	emptyDays["start"] = "schedule"
	emptyDays["runAt"] = map[string]any{"days": []any{}, "time": "08:00"}
	requireIssue(t, rulecomp.Check(emptyDays, true, idx), "RULE_INVALID", "start", "rule.noRunAt")

	noSchedule := eventContent("motion", target(cameraID))
	noSchedule["conditions"] = []any{map[string]any{"kind": "time", "scheduleId": ""}}
	requireIssue(t, rulecomp.Check(noSchedule, true, idx), "RULE_INVALID", "conditions", "cond.scheduleGone")

	noMode := eventContent("motion", target(cameraID))
	noMode["conditions"] = []any{map[string]any{"kind": "mode", "modeIds": []any{}}}
	requireIssue(t, rulecomp.Check(noMode, true, idx), "RULE_INVALID", "conditions", "cond.noMode")
}
