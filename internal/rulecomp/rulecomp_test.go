package rulecomp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/schedule"
	"google.golang.org/protobuf/proto"

	"configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

const (
	cameraID  = "30000013-0000-4000-8000-000000000000"
	camera2ID = "30000041-0000-4000-8000-000000000000"
	folderID  = "40000000-0000-4000-8000-000000000000"
	domainID  = "10000001-0000-4000-8000-000000000000"
	serverID  = "20000001-0000-4000-8000-000000000000"
	ruleID    = "70000001-0000-4000-8000-000000000000"
)

type fakeIndex struct {
	objects   map[string]rulecomp.Object
	detectors map[string][]rulecomp.Detector
	folders   map[string][]string
	nodes     map[string][]rulecomp.Node
}

func (f *fakeIndex) Object(uid string) (rulecomp.Object, bool) {
	object, ok := f.objects[uid]
	return object, ok
}

func (f *fakeIndex) Detectors(cameraUID string) []rulecomp.Detector {
	return f.detectors[cameraUID]
}

func (f *fakeIndex) FolderMembers(folderUID string) []string {
	return f.folders[folderUID]
}

func (f *fakeIndex) DomainNodes(domainUID string) []rulecomp.Node {
	return f.nodes[domainUID]
}

func newFakeIndex() *fakeIndex {
	f := &fakeIndex{
		objects:   map[string]rulecomp.Object{},
		detectors: map[string][]rulecomp.Detector{},
		folders:   map[string][]string{},
		nodes:     map[string][]rulecomp.Node{},
	}
	for _, id := range []string{cameraID, camera2ID, "30000038-0000-4000-8000-000000000000"} {
		f.objects[id] = rulecomp.Object{
			UID: id, Kind: "camera", AccessPoint: "ap/" + id,
			DeviceAccessPoint: "device/" + id, TelemetryAccessPoint: "telemetry/" + id,
			DomainUID: domainID,
		}
		f.detectors[id] = []rulecomp.Detector{{UID: "detector-" + id, AccessPoint: "det/" + id, Type: "motion"}}
	}
	f.objects[folderID] = rulecomp.Object{UID: folderID, Kind: "folder", GroupGUID: "group-folder", DomainUID: domainID}
	f.objects[domainID] = rulecomp.Object{UID: domainID, Kind: "domain", DomainUID: domainID}
	f.objects[serverID] = rulecomp.Object{UID: serverID, Kind: "server", NodeName: "Node1", DomainUID: domainID}
	f.objects["archive"] = rulecomp.Object{UID: "archive", Kind: "archive.local", AccessPoint: "ap/archive", DomainUID: domainID}
	f.objects["source-archive"] = rulecomp.Object{UID: "source-archive", Kind: "archive.local", AccessPoint: "ap/source-archive", DomainUID: domainID}
	f.objects["relay"] = rulecomp.Object{UID: "relay", Kind: "relay", AccessPoint: "ap/relay", DomainUID: domainID, Channel: 2, HasChannel: true}
	f.objects["sensor"] = rulecomp.Object{UID: "sensor", Kind: "sensor", AccessPoint: "ap/sensor", DomainUID: domainID}
	f.objects["detector"] = rulecomp.Object{UID: "detector", Kind: "det", AccessPoint: "ap/detector", DomainUID: domainID}
	f.folders[folderID] = []string{cameraID}
	f.nodes[domainID] = []rulecomp.Node{{UID: serverID, Name: "Node1", AccessPoint: "hosts/Node1"}, {UID: "server2", Name: "Node2", AccessPoint: "hosts/Node2"}}
	return f
}

func target(ids ...string) map[string]any {
	include := make([]any, 0, len(ids))
	for _, id := range ids {
		include = append(include, map[string]any{"uid": id})
	}
	return map[string]any{"include": include, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
}

func area(area, id string) map[string]any {
	return map[string]any{"include": []any{map[string]any{"area": area, "uid": id}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
}

func fromEvent() map[string]any {
	return map[string]any{"include": []any{}, "exclude": []any{}, "gone": []any{}, "fromEvent": true}
}

func trigger(event string, dst map[string]any) map[string]any {
	return map[string]any{"source": "unit", "kinds": []any{"camera"}, "event": event, "target": dst, "match": map[string]any{}}
}

func action(name string, dst map[string]any, params map[string]any) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	return map[string]any{"type": "unitAction", "action": name, "target": dst, "params": params}
}

func content() rulecomp.Content {
	return rulecomp.Content{
		"name": "Правило", "enabled": true, "logOnly": false, "logOnlySince": nil,
		"start": "manual", "runMode": "manual", "operatorMenu": false,
		"ratePerMinute": 6, "windowSec": 0, "runAt": nil, "repeat": "skip",
		"triggers": []any{}, "conditions": []any{},
		"steps": []any{map[string]any{"source": "rule", "action": "runrule", "ruleId": ruleID}},
		"owner": "admin", "purpose": "", "serverId": serverID, "runAsRoleId": nil, "allowChain": true,
	}
}

func eventContent(event string, dst map[string]any) rulecomp.Content {
	c := content()
	c["start"] = "event"
	c["runMode"] = "always"
	c["triggers"] = []any{trigger(event, dst)}
	return c
}

func compile(t *testing.T, c rulecomp.Content, idx rulecomp.Index) *logic.MacroConfig {
	t.Helper()
	m, err := rulecomp.Compile(ruleID, c, idx)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	return m
}

func issueCode(issue rulecomp.Issue) string {
	code, _ := issue.Params["code"].(string)
	return code
}

func issueParams(issue rulecomp.Issue) map[string]any {
	params, _ := issue.Params["params"].(map[string]any)
	return params
}

func requireIssue(t *testing.T, issues []rulecomp.Issue, code, field, reason string) {
	t.Helper()
	if len(issues) == 0 {
		t.Fatalf("нет ошибок, нужна %s/%s", code, reason)
	}
	for _, issue := range issues {
		if issue.Code == code && issue.Field == field && (reason == "" || issueCode(issue) == reason) {
			return
		}
	}
	t.Fatalf("ошибки = %+v, нужна %s %s %s", issues, code, field, reason)
}

func TestCatalogSlice(t *testing.T) {
	catalog := rulecomp.Catalog()
	if !reflect.DeepEqual(catalog.Reference.RuleStarts, []string{"event", "schedule", "manual"}) {
		t.Fatalf("ruleStarts = %v", catalog.Reference.RuleStarts)
	}
	if len(catalog.Reference.RuleActions) != 1 || catalog.Reference.RuleActions[0].Action != "runrule" {
		t.Fatalf("ruleActions = %+v", catalog.Reference.RuleActions)
	}
	wantVars := []string{"камера", "устройство", "событие", "время", "правило"}
	if len(catalog.Reference.TemplateVars) != len(wantVars) {
		t.Fatalf("templateVars = %+v", catalog.Reference.TemplateVars)
	}
	for n, want := range wantVars {
		if catalog.Reference.TemplateVars[n].Name != want || catalog.Reference.TemplateVars[n].Label.Text == "" {
			t.Errorf("templateVars[%d] = %+v", n, catalog.Reference.TemplateVars[n])
		}
	}
	if got := catalog.Kinds["camera"].Events; len(got) != 17 {
		t.Fatalf("события камеры = %v", got)
	}
}

func TestCompileStartsAndFeatures(t *testing.T) {
	idx := newFakeIndex()
	c := eventContent("motion", target(cameraID))
	c["operatorMenu"] = true
	c["whenLogic"] = "any"
	m := compile(t, c, idx)
	if !m.Mode.Enabled || !m.Mode.IsAddToMenu || m.Mode.GetTimeZone() == nil || m.Mode.GetTimeZone().GetTimezoneId() != schedule.GateZoneID(ruleID) || len(m.Conditions) == 0 {
		t.Fatalf("режим/условия = %+v / %+v", m.Mode, m.Conditions)
	}
	manual := compile(t, content(), idx)
	if len(manual.Conditions) != 0 || manual.Mode.GetCommon() == nil {
		t.Fatalf("ручной макрос = %+v", manual)
	}
}

func TestCompileConditions(t *testing.T) {
	for _, test := range []struct {
		name      string
		condition map[string]any
		dst       map[string]any
		check     string
	}{
		{name: "armed camera", condition: map[string]any{"kind": "armed", "target": target(cameraID), "value": true}, check: "arming"},
		{name: "armed false swaps branches", condition: map[string]any{"kind": "armed", "target": target(cameraID), "value": false}, check: "arming"},
		{name: "recording camera", condition: map[string]any{"kind": "recording", "target": target(cameraID)}, check: "record"},
		{name: "armed nonempty folder", condition: map[string]any{"kind": "armed", "target": area("folder", folderID), "value": true}, check: "arming"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["conditions"] = []any{test.condition}
			m := compile(t, c, newFakeIndex())
			root := m.Rules[0].GetCheck()
			if root == nil {
				t.Fatalf("корень = %+v", m.Rules[0])
			}
			if test.check == "arming" && root.GetArming() == nil || test.check == "record" && root.GetRecord() == nil {
				t.Fatalf("check = %+v", root)
			}
			failure := root.FailureRules[0]
			if test.condition["value"] == false {
				failure = root.SuccessRules[0]
			}
			if failure.GetAbort() == nil {
				t.Fatalf("ветка отказа = %+v", failure)
			}
		})
	}
}

func TestCompileControls(t *testing.T) {
	for _, test := range []struct {
		name   string
		step   map[string]any
		assert func(*logic.MacroRule) bool
	}{
		{name: "wait", step: map[string]any{"control": "wait", "sec": 5}, assert: func(r *logic.MacroRule) bool { return r.GetTimeout().GetTimeoutMs() == 5000 }},
		{name: "waitEvent", step: map[string]any{"control": "waitEvent", "event": trigger("motion", target(cameraID)), "sec": 5, "yes": []any{map[string]any{"control": "abort"}}, "no": []any{}}, assert: func(r *logic.MacroRule) bool {
			return r.GetWait().GetTimeoutMs() == 5000 && len(r.GetWait().CancelConditions) == 1 && len(r.GetWait().EventRules) == 1
		}},
		{name: "check record", step: map[string]any{"control": "check", "what": "record", "target": target(cameraID), "depthSec": 60, "yes": []any{}, "no": []any{}}, assert: func(r *logic.MacroRule) bool { return r.GetCheck().GetRecord().GetDepthMs() == 60000 }},
		{name: "check armed folder", step: map[string]any{"control": "check", "what": "armed", "target": area("folder", folderID), "yes": []any{}, "no": []any{}}, assert: func(r *logic.MacroRule) bool { return r.GetCheck().GetArming().GetCamera() == "group-folder" }},
		{name: "after", step: map[string]any{"control": "after", "sec": 5}, assert: func(r *logic.MacroRule) bool { return r.GetAfter().GetTimeoutMs() == 5000 }},
		{name: "abort", step: map[string]any{"control": "abort"}, assert: func(r *logic.MacroRule) bool { return r.GetAbort() != nil }},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["steps"] = []any{test.step, c["steps"].([]any)[0]}
			m := compile(t, c, newFakeIndex())
			if !test.assert(m.Rules[0]) {
				t.Fatalf("шаг = %+v", m.Rules[0])
			}
		})
	}
}

func TestCompileActions(t *testing.T) {
	for _, test := range []struct {
		name   string
		step   map[string]any
		assert func(*logic.Action) bool
	}{
		{name: "arm", step: action("arm", target(cameraID), nil), assert: func(a *logic.Action) bool {
			return a.GetArmState().GetZone() == "ap/"+cameraID && a.GetArmState().GetNewState()
		}},
		{name: "disarm", step: action("disarm", target(cameraID), nil), assert: func(a *logic.Action) bool { return a.GetArmState() != nil && !a.GetArmState().GetNewState() }},
		{name: "preset", step: action("preset", target(cameraID), map[string]any{"preset": 4, "speed": 50, "holdSec": 10}), assert: func(a *logic.Action) bool {
			return a.GetGotoPtz().GetTelemetry() == "telemetry/"+cameraID && a.GetGotoPtz().GetPresetNumber() == 4 && a.GetGotoPtz().GetSpeed() == 50 && a.GetGotoPtz().GetKeepTime() == 10
		}},
		{name: "record", step: action("record", target(cameraID), map[string]any{"duration": "min", "minutes": 10, "preSec": 3, "fps": 20}), assert: func(a *logic.Action) bool {
			w := a.GetWriteArchive()
			return w.GetCamera() == "ap/"+cameraID && w.GetPostEventTimeoutMs() == 0 && w.GetMinPrerecordMs() == 3000 && w.GetFps() == 20
		}},
		{name: "alarm", step: action("alarm", target(cameraID), map[string]any{"priority": "high", "mode": "armed"}), assert: func(a *logic.Action) bool {
			r := a.GetRaiseAlert()
			return r.GetZone() == "ap/"+cameraID && r.GetPriority() == events.EAlertPriority_AP_HIGH && r.GetMode() == logic.RaiseAlertAction_RAM_AlwaysIfArmed
		}},
		{name: "export snapshot", step: action("export", target(cameraID), map[string]any{"mode": "snapshot"}), assert: func(a *logic.Action) bool { return a.GetExport().GetMode() == logic.MMExportAction_EM_SNAPSHOT }},
		{name: "export clip", step: action("export", target(cameraID), map[string]any{"mode": "clip", "beforeSec": 5, "afterSec": 10}), assert: func(a *logic.Action) bool {
			return a.GetExport().GetMode() == logic.MMExportAction_EM_RUNTIME_FRAGMENT && a.GetExport().GetSpanMs() == 15000 && a.GetExport().GetOffsetMs() == -5000
		}},
		{name: "replicate offline", step: action("replicate", target(cameraID), map[string]any{"period": "offline"}), assert: func(a *logic.Action) bool {
			return a.GetReplication().GetMode() == logic.ReplicationAction_RM_OFFLINE_FRAGMENT && a.GetReplication().GetPreventionMs() == nil
		}},
		{name: "replicate last", step: action("replicate", target(cameraID), map[string]any{"period": "last", "minutes": 5}), assert: func(a *logic.Action) bool {
			return a.GetReplication().GetMode() == logic.ReplicationAction_RM_SPECIFIED_FRAGMENT && a.GetReplication().GetSpanMs() == 300000 && a.GetReplication().GetOffsetMs() == 300000
		}},
		{name: "ptz tour", step: action("ptz.tour", target(cameraID), map[string]any{"command": "stop", "tour": "Вход"}), assert: func(a *logic.Action) bool {
			return a.GetGotoPtzTour().GetCommandType() == logic.GotoPTZTourAction_TC_STOP && a.GetGotoPtzTour().GetTourName() == "Вход"
		}},
		{name: "relay output", step: action("output", target("relay"), map[string]any{"state": true, "port": 2}), assert: func(a *logic.Action) bool {
			return a.GetSwitchRelay().GetRelay() == "ap/relay" && a.GetSwitchRelay().GetEffect() == logic.SwitchRelayAction_SD_ON
		}},
		{name: "archive replicateFrom", step: action("replicateFrom", target("archive"), map[string]any{"sourceId": "source-archive", "cameraIds": []any{cameraID}}), assert: func(a *logic.Action) bool {
			return a.GetReplication().GetArchive() == "ap/archive" && a.GetReplication().GetCamera() == "ap/"+cameraID
		}},
		{name: "server service", step: action("service", target(serverID), map[string]any{"service": "NativeBL", "state": "off"}), assert: func(a *logic.Action) bool {
			return a.GetServiceState().GetService() == "NativeBL" && !a.GetServiceState().GetEnable()
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["steps"] = []any{test.step}
			m := compile(t, c, newFakeIndex())
			a := m.Rules[0].GetAction().GetAction()
			if !test.assert(a) {
				t.Fatalf("действие = %+v", a)
			}
		})
	}
}

// duration:min — срок шага timeout_ms, а не post_event_timeout_ms: NGP отсчитывает post только после
// завершения действия, а действие без срока и отмены не завершается (П-С-131,
// docs/dev-notes/стенд-пробы-перед-3.4.md, раздел 4.1). Для папки срок стоит на внешнем шаге:
// групповой обработчик передаёт Complete каждой камере (../ngp.axxon/BL/LogicServer/GroupActionHandler.cpp:182-201).
func TestCompileRecordMinutesIsStepTimeout(t *testing.T) {
	for _, test := range []struct {
		name   string
		target map[string]any
		write  func(*logic.Action) *logic.WriteArchiveAction
	}{
		{name: "камера", target: target(cameraID), write: func(a *logic.Action) *logic.WriteArchiveAction { return a.GetWriteArchive() }},
		{name: "папка", target: area("folder", folderID), write: func(a *logic.Action) *logic.WriteArchiveAction { return a.GetGroupEx().GetWriteArchive() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["steps"] = []any{action("record", test.target, map[string]any{"duration": "min", "minutes": 10})}
			m := compile(t, c, newFakeIndex())
			step := m.Rules[0].GetAction()
			if step.GetTimeoutMs() != 600000 {
				t.Fatalf("timeout_ms шага = %d, ждали 600000", step.GetTimeoutMs())
			}
			w := test.write(step.GetAction())
			if w == nil || w.GetPostEventTimeoutMs() != 0 {
				t.Fatalf("запись = %+v, ждали post_event_timeout_ms 0", w)
			}
		})
	}
}

func TestCompileRunRule(t *testing.T) {
	m := compile(t, content(), newFakeIndex())
	if got := m.Rules[0].GetAction().GetAction().GetMacro().GetMacro(); got != ruleID {
		t.Fatalf("macro = %q", got)
	}
}

func TestCompileTargetAreasAndFromEvent(t *testing.T) {
	idx := newFakeIndex()
	c := eventContent("alarm.raised", area("folder", folderID))
	m := compile(t, c, idx)
	group := m.Conditions[0].GetGroup()
	if group == nil || !reflect.DeepEqual(group.Groups, []string{"group-folder"}) || group.GetAlert().GetZoneAp() != "" {
		t.Fatalf("групповое условие = %+v", group)
	}
	c = eventContent("alarm.raised", area("domain", domainID))
	m = compile(t, c, idx)
	if group := m.Conditions[0].GetGroup(); group == nil || len(group.Groups) != 0 || len(group.Objects) != 0 {
		t.Fatalf("доменное условие = %+v", group)
	}
	c = content()
	c["steps"] = []any{action("arm", area("folder", folderID), nil)}
	m = compile(t, c, idx)
	groupAction := m.Rules[0].GetAction().GetAction().GetGroupEx()
	if groupAction == nil || !reflect.DeepEqual(groupAction.Groups, []string{"group-folder"}) || groupAction.Random || groupAction.GetArmState() == nil {
		t.Fatalf("групповое действие = %+v", groupAction)
	}
	c["steps"] = []any{action("record", fromEvent(), map[string]any{"duration": "min", "minutes": 1})}
	m = compile(t, c, idx)
	if got := m.Rules[0].GetAction().GetAction().GetWriteArchive().GetCamera(); got != "" {
		t.Fatalf("fromEvent camera = %q", got)
	}
}

func TestHashStableMapOrder(t *testing.T) {
	a := &logic.MacroConfig{Guid: "ignored", Name: "Правило", Mode: &logic.MacroMode{Type: &logic.MacroMode_Common{}}, Conditions: map[int32]*logic.MacroCondition{}, Rules: map[int32]*logic.MacroRule{}}
	b := proto.Clone(a).(*logic.MacroConfig)
	b.Guid = "other-guid"
	b.Conditions = map[int32]*logic.MacroCondition{}
	b.Rules = map[int32]*logic.MacroRule{}
	for _, key := range []int32{9, 1, 5} {
		a.Conditions[key] = &logic.MacroCondition{Condition: &logic.MacroCondition_Alert{Alert: &logic.AlertMacroCondition{ZoneAp: fmt.Sprint(key)}}}
	}
	for _, key := range []int32{5, 9, 1} {
		b.Conditions[key] = &logic.MacroCondition{Condition: &logic.MacroCondition_Alert{Alert: &logic.AlertMacroCondition{ZoneAp: fmt.Sprint(key)}}}
	}
	if rulecomp.Hash(a) != rulecomp.Hash(b) || len(rulecomp.Hash(a)) != 16 {
		t.Fatalf("хэши = %q / %q", rulecomp.Hash(a), rulecomp.Hash(b))
	}
	b.Name = "Другое"
	if rulecomp.Hash(a) == rulecomp.Hash(b) {
		t.Fatal("имя не вошло в хэш")
	}
}

func TestDiffTombstones(t *testing.T) {
	oldMacro := &logic.MacroConfig{
		Conditions: map[int32]*logic.MacroCondition{1: {Path: "old"}, 7: {Path: "drop"}},
		Rules:      map[int32]*logic.MacroRule{2: {Type: &logic.MacroRule_Check{Check: &logic.MacroCheckRule{Type: &logic.MacroCheckRule_Arming{Arming: &logic.ArmStateCheck{}}, SuccessRules: map[int32]*logic.MacroRule{9: {Path: "old nested"}}}}, Path: "old"}, 8: {Path: "drop"}},
	}
	newMacro := &logic.MacroConfig{
		Name:       "new",
		Conditions: map[int32]*logic.MacroCondition{1: {Path: "new"}},
		Rules:      map[int32]*logic.MacroRule{2: {Type: &logic.MacroRule_Check{Check: &logic.MacroCheckRule{Type: &logic.MacroCheckRule_Arming{Arming: &logic.ArmStateCheck{}}, SuccessRules: map[int32]*logic.MacroRule{4: {Path: "nested"}}}}}},
	}
	got := rulecomp.Diff(oldMacro, newMacro)
	if got.Conditions[1].GetPath() != "new" || got.Conditions[7].GetCondition() != nil || got.Rules[8].GetType() != nil {
		t.Fatalf("diff = %+v", got)
	}
	if len(got.Rules[2].GetCheck().SuccessRules) != 1 || got.Rules[2].GetCheck().SuccessRules[4].GetPath() != "nested" {
		t.Fatalf("вложенные map изменены: %+v", got.Rules[2])
	}
	if newMacro.Conditions[7] != nil || newMacro.Rules[8] != nil {
		t.Fatal("Diff изменил аргумент new")
	}
}

func TestDisabledOutOfCatalogKeepsContent(t *testing.T) {
	c := content()
	c["enabled"] = false
	c["start"] = "schedule"
	c["runAt"] = map[string]any{"days": []any{1}, "time": "10:00", "everyMin": 60}
	c["triggers"] = []any{trigger("silent", area("server", serverID))}
	c["conditions"] = []any{map[string]any{"kind": "online", "target": nil}}
	c["steps"] = []any{action("scan", target(cameraID), map[string]any{"detectorKind": "motion", "beforeSec": 0, "afterSec": 0})}
	before, _ := json.Marshal(c)
	if issues := rulecomp.Check(c, false, newFakeIndex()); len(issues) != 0 {
		t.Fatalf("выключенное правило: %+v", issues)
	}
	m := compile(t, c, newFakeIndex())
	after, _ := json.Marshal(c)
	if string(before) != string(after) || m.Mode.Enabled || len(m.Conditions) != 0 || len(m.Rules) != 0 {
		t.Fatalf("содержимое/макрос = %s / %+v", after, m)
	}
}

func TestNoCheckWithoutType(t *testing.T) {
	c := content()
	c["conditions"] = []any{map[string]any{"kind": "armed", "target": target(cameraID), "value": true}}
	c["steps"] = []any{map[string]any{"control": "check", "what": "record", "target": target(cameraID), "depthSec": 1, "yes": []any{}, "no": []any{}}, content()["steps"].([]any)[0]}
	m := compile(t, c, newFakeIndex())
	var walk func(map[int32]*logic.MacroRule)
	walk = func(rules map[int32]*logic.MacroRule) {
		for _, rule := range rules {
			if check := rule.GetCheck(); check != nil {
				if check.GetRecord() == nil && check.GetArming() == nil {
					t.Fatalf("check без типа: %+v", check)
				}
				walk(check.SuccessRules)
				walk(check.FailureRules)
			}
			if wait := rule.GetWait(); wait != nil {
				walk(wait.EventRules)
				walk(wait.TimeoutRules)
			}
		}
	}
	walk(m.Rules)
}

func TestLostObjectByType(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{
		{UID: "left", AccessPoint: "det/left", Type: "LostObject", LostObjectType: "given"},
		{UID: "taken", AccessPoint: "det/taken", Type: "LostObject", LostObjectType: "taken"},
		{UID: "any", AccessPoint: "det/any", Type: "LostObject", LostObjectType: "any"},
	}
	for _, test := range []struct{ event, want string }{{"abandoned", "det/left"}, {"disappeared", "det/taken"}} {
		t.Run(test.event, func(t *testing.T) {
			m := compile(t, eventContent(test.event, target(cameraID)), idx)
			if len(m.Conditions) != 1 || m.Conditions[0].GetDetector().GetSourceAp() != test.want || m.Conditions[0].GetDetector().GetEventType() != "lostObject" {
				t.Fatalf("условия = %+v", m.Conditions)
			}
		})
	}
}

func TestFixtureRulesCompile(t *testing.T) {
	data, err := os.ReadFile("../../../consolem/api/fixtures/one-domain.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Rules []rulecomp.Content `json:"rules"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Rules) != 7 {
		t.Fatalf("правил = %d", len(fixture.Rules))
	}
	want := map[string]string{
		"70000001-0000-4000-8000-000000000000": "",
		"70000003-0000-4000-8000-000000000000": "control.notDeclared",
		"70000004-0000-4000-8000-000000000000": "",
		"70000005-0000-4000-8000-000000000000": "",
		"70000007-0000-4000-8000-000000000000": "action.notDeclared",
		"70000009-0000-4000-8000-000000000000": "",
		"70000012-0000-4000-8000-000000000000": "",
	}
	for _, rule := range fixture.Rules {
		t.Run(rule["name"].(string), func(t *testing.T) {
			enabled, _ := rule["enabled"].(bool)
			issues := rulecomp.Check(rule, enabled, newFakeIndex())
			wantCode := want[rule["id"].(string)]
			if wantCode != "" {
				requireIssue(t, issues, "NOT_SUPPORTED", "steps", wantCode)
				return
			}
			if len(issues) != 0 {
				t.Fatalf("issues = %+v", issues)
			}
			m, err := rulecomp.Compile(rule["id"].(string), rule, newFakeIndex())
			if err != nil {
				t.Fatalf("Compile: %v", err)
			}
			if m.GetGuid() != rule["id"] {
				t.Fatalf("guid = %q", m.GetGuid())
			}
		})
	}
}

func TestCatalogIsIndependent(t *testing.T) {
	a := rulecomp.Catalog()
	a.Reference.RuleStarts[0] = "changed"
	a.Kinds["camera"].Events[0] = "changed"
	b := rulecomp.Catalog()
	if strings.Join(b.Reference.RuleStarts, ",") != "event,schedule,manual" || b.Kinds["camera"].Events[0] != "motion" {
		t.Fatal("Catalog отдаёт разделяемые срезы")
	}
}
