package rulecomp_test

import (
	"testing"

	"configurator-backend/internal/rulecomp"
)

func TestUnsupportedCatalogElements(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(rulecomp.Content)
		field  string
		code   string
	}{
		{name: "schedule", change: func(c rulecomp.Content) { c["start"] = "schedule" }, field: "start", code: "rule.startNotDeclared"},
		{name: "condAny", change: func(c rulecomp.Content) { c["condLogic"] = "any" }, field: "conditions", code: "rule.featureNotDeclared"},
		{name: "every", change: func(c rulecomp.Content) {
			c["runAt"] = map[string]any{"days": []any{1}, "time": "10:00", "everyMin": 60}
		}, field: "start", code: "rule.featureNotDeclared"},
		{name: "when all with window", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("motion", target(cameraID)), trigger("linecross", target(cameraID))}
			c["whenLogic"] = "all"
			c["windowSec"] = 30
		}, field: "triggers", code: "rule.featureNotDeclared"},
		{name: "condition time", change: func(c rulecomp.Content) { c["conditions"] = []any{map[string]any{"kind": "time"}} }, field: "conditions", code: "cond.notDeclared"},
		{name: "condition mode", change: func(c rulecomp.Content) { c["conditions"] = []any{map[string]any{"kind": "mode"}} }, field: "conditions", code: "cond.notDeclared"},
		{name: "condition online", change: func(c rulecomp.Content) {
			c["conditions"] = []any{map[string]any{"kind": "online", "target": target(cameraID)}}
		}, field: "conditions", code: "cond.notDeclared"},
		{name: "ask", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"control": "ask", "sec": 1}} }, field: "steps", code: "control.notDeclared"},
		{name: "escalate", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"control": "escalate", "levels": []any{}}} }, field: "steps", code: "control.notDeclared"},
		{name: "check safe", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "check", "what": "safe", "target": target(cameraID), "depthSec": 1, "yes": []any{}, "no": []any{}}}
		}, field: "steps", code: "control.notDeclared"},
		{name: "check online", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "check", "what": "online", "target": target(cameraID), "yes": []any{}, "no": []any{}}}
		}, field: "steps", code: "control.notDeclared"},
		{name: "server area", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("motion", area("server", serverID))}
		}, field: "triggers", code: "target.notDeclared"},
		{name: "exclude", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			tr := trigger("motion", area("folder", folderID))
			tr["target"].(map[string]any)["exclude"] = []any{camera2ID}
			c["triggers"] = []any{tr}
		}, field: "triggers", code: "target.notDeclared"},
		{name: "unknown event", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("silent", target(cameraID))}
		}, field: "triggers", code: "trigger.notDeclared"},
		{name: "replication event", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("replication.started", target("archive"))}
		}, field: "triggers", code: "trigger.notDeclared"},
		{name: "volume event", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("volume.error", target("archive"))}
		}, field: "triggers", code: "trigger.notDeclared"},
		{name: "email", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"source": "ntf", "action": "email", "to": "a@b.c"}}
		}, field: "steps", code: "action.notDeclared"},
		{name: "push", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"source": "ntf", "action": "push"}} }, field: "steps", code: "action.notDeclared"},
		{name: "http", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"source": "net", "action": "http", "url": "http://localhost"}}
		}, field: "steps", code: "action.notDeclared"},
		{name: "telegram", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"source": "ntf", "action": "tg"}} }, field: "steps", code: "action.notDeclared"},
		{name: "client", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"source": "client", "action": "layout"}} }, field: "steps", code: "action.notDeclared"},
		{name: "disable", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("disable", target(cameraID), map[string]any{"minutes": 1})}
		}, field: "steps", code: "action.notDeclared"},
		{name: "enable", change: func(c rulecomp.Content) { c["steps"] = []any{action("enable", target(cameraID), nil)} }, field: "steps", code: "action.notDeclared"},
		{name: "detect", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("detect", target(cameraID), map[string]any{"detectorKind": "motion", "minutes": 1})}
		}, field: "steps", code: "action.notDeclared"},
		{name: "scan", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("scan", target(cameraID), map[string]any{"detectorKind": "motion"})}
		}, field: "steps", code: "action.notDeclared"},
		{name: "export stop", change: func(c rulecomp.Content) { c["steps"] = []any{action("export.stop", target(cameraID), nil)} }, field: "steps", code: "action.notDeclared"},
		{name: "program", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("program", target(serverID), map[string]any{"path": "probe"})}
		}, field: "steps", code: "action.notDeclared"},
		{name: "validForSec", change: func(c rulecomp.Content) { c["validForSec"] = 31 }, field: "validForSec", code: "rule.featureNotDeclared"},
		{name: "logOnly", change: func(c rulecomp.Content) { c["logOnly"] = true }, field: "logOnly", code: "rule.featureNotDeclared"},
		{name: "mute", change: func(c rulecomp.Content) { c["mute"] = map[string]any{"since": "2026-12-08T00:00:00Z"} }, field: "mute", code: "rule.featureNotDeclared"},
		{name: "runAsRoleId", change: func(c rulecomp.Content) { c["runAsRoleId"] = "80000001-0000-4000-8000-000000000000" }, field: "runAsRoleId", code: "rule.featureNotDeclared"},
		{name: "group preset", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("preset", area("folder", folderID), map[string]any{"preset": 1})}
		}, field: "steps", code: "target.notDeclared"},
		{name: "fromEvent preset", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("preset", fromEvent(), map[string]any{"preset": 1})}
		}, field: "steps", code: "target.notDeclared"},
		{name: "group record fps is not read", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("record", area("folder", folderID), map[string]any{"fps": 20})}
		}, field: "steps", code: "action.fieldNotDeclared"},
		{name: "record unknown field", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("record", target(cameraID), map[string]any{"unknown": 1})}
		}, field: "steps", code: "action.fieldNotDeclared"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			test.change(c)
			requireIssue(t, rulecomp.Check(c, true, newFakeIndex()), "NOT_SUPPORTED", test.field, test.code)
		})
	}
}

func TestRuleInvalidCodes(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(rulecomp.Content)
		field  string
		code   string
	}{
		{name: "rule.noAction", change: func(c rulecomp.Content) { c["steps"] = []any{} }, field: "steps", code: "rule.noAction"},
		{name: "rule.noAction abort only", change: func(c rulecomp.Content) { c["steps"] = []any{map[string]any{"control": "abort"}} }, field: "steps", code: "rule.noAction"},
		{name: "trigger.noTarget", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("motion", nil)}
		}, field: "triggers", code: "trigger.noTarget"},
		{name: "rule.targetGone", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			tr := trigger("motion", target(cameraID))
			tr["target"].(map[string]any)["gone"] = []any{"Камера"}
			c["triggers"] = []any{tr}
		}, field: "triggers", code: "rule.targetGone"},
		{name: "action.field", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("record", target(cameraID), map[string]any{"minutes": -1})}
		}, field: "steps", code: "action.field"},
		{name: "action.portMismatch", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("output", target("relay"), map[string]any{"state": true, "port": 3})}
		}, field: "steps", code: "action.portMismatch"},
		{name: "control.sec", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "wait", "sec": 0}, content()["steps"].([]any)[0]}
		}, field: "steps", code: "control.sec"},
		{name: "control.noTarget", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "check", "what": "record", "target": nil, "depthSec": 1, "yes": []any{}, "no": []any{}}}
		}, field: "steps", code: "control.noTarget"},
		{name: "control.depth", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "check", "what": "record", "target": target(cameraID), "depthSec": 0, "yes": []any{}, "no": []any{}}}
		}, field: "steps", code: "control.depth"},
		{name: "control.noEventDevice", change: func(c rulecomp.Content) {
			c["steps"] = []any{map[string]any{"control": "check", "what": "armed", "target": fromEvent(), "yes": []any{}, "no": []any{}}}
		}, field: "steps", code: "control.noEventDevice"},
		{name: "rule.noWindow", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["triggers"] = []any{trigger("motion", target(cameraID)), trigger("linecross", target(cameraID))}
		}, field: "triggers", code: "rule.noWindow"},
		{name: "rule.extraWindow", change: func(c rulecomp.Content) {
			c["start"] = "event"
			c["runMode"] = "always"
			c["whenLogic"] = "any"
			c["windowSec"] = 30
			c["triggers"] = []any{trigger("motion", target(cameraID))}
		}, field: "triggers", code: "rule.extraWindow"},
		{name: "rule.noEvery", change: func(c rulecomp.Content) {
			c["runAt"] = map[string]any{"days": []any{1}, "time": "10:00", "randomShift": true}
		}, field: "start", code: "rule.noEvery"},
		{name: "action.unknownVar", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("alarm", target(cameraID), map[string]any{"text": "Привет, {несуществует}"})}
		}, field: "steps", code: "action.unknownVar"},
		{name: "action.unknownVar additional catalog", change: func(c rulecomp.Content) {
			c["steps"] = []any{action("alarm", target(cameraID), map[string]any{"text": "Возраст: {age}"})}
		}, field: "steps", code: "action.unknownVar"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			test.change(c)
			requireIssue(t, rulecomp.Check(c, true, newFakeIndex()), "RULE_INVALID", test.field, test.code)
		})
	}
}

func TestInvalidCodesOfUndeclaredElementsStayUnsupported(t *testing.T) {
	for _, test := range []struct {
		name string
		step map[string]any
	}{
		{name: "action.scanWindow", step: action("scan", target(cameraID), map[string]any{"detectorKind": "motion", "beforeSec": 0, "afterSec": 0})},
		{name: "action.noNotifier", step: map[string]any{"source": "ntf", "action": "email", "notifier": "missing"}},
		{name: "escalate.tooMany", step: map[string]any{"control": "escalate", "levels": []any{1, 2, 3, 4, 5, 6}}},
		{name: "escalate.wait", step: map[string]any{"control": "escalate", "levels": []any{map[string]any{"waitMin": 0}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["steps"] = []any{test.step}
			requireIssue(t, rulecomp.Check(c, true, newFakeIndex()), "NOT_SUPPORTED", "steps", "")
		})
	}
}

func TestDetectorValidation(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera", Type: "motion"}}
	c := eventContent("motion", target(cameraID))
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"detector": "missing"}
	requireIssue(t, rulecomp.Check(c, true, idx), "VALIDATION_FAILED", "match.detector", "")
	c["triggers"].([]any)[0].(map[string]any)["match"] = map[string]any{"detector": "detector"}
	if issues := rulecomp.Check(c, true, idx); len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	m := compile(t, c, idx)
	if len(m.Conditions) != 1 || m.Conditions[0].GetDetector().GetSourceAp() != "det/camera" {
		t.Fatalf("conditions = %+v", m.Conditions)
	}
}

func TestWhenAnyRequiresRuleFeature(t *testing.T) {
	restricted := rulecomp.Builtin()
	restricted.Reference.RuleFeatures = []string{}
	rulecomp.SetOverride(&restricted)
	t.Cleanup(func() { rulecomp.SetOverride(nil) })

	c := content()
	c["start"] = "event"
	c["runMode"] = "always"
	c["whenLogic"] = "any"
	c["triggers"] = []any{trigger("motion", target(cameraID)), trigger("linecross", target(cameraID))}
	issues := rulecomp.Check(c, true, newFakeIndex())
	requireIssue(t, issues, "NOT_SUPPORTED", "triggers", "rule.featureNotDeclared")
	params, _ := issues[0].Params["params"].(map[string]any)
	if params["feature"] != "whenAny" {
		t.Fatalf("feature = %v, ожидали whenAny", params["feature"])
	}
	if off := rulecomp.Check(c, false, newFakeIndex()); len(off) != 0 {
		t.Fatalf("выключенное правило: issues = %+v", off)
	}
}
