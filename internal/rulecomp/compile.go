package rulecomp

import (
	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/schedule"
)

// Compile строит полный MacroConfig. У выключенного правила элементы вне справочника пропускаются.
func Compile(ruleID string, content Content, idx Index) (*logic.MacroConfig, error) {
	enabled, _ := content["enabled"].(bool)
	if issues := Check(content, enabled, idx); len(issues) > 0 {
		return nil, &Error{Issues: issues}
	}
	c := compiler{idx: idx, tolerant: !enabled}
	start := text(content, "start")
	runMode := text(content, "runMode")
	auto := (start == "event" || start == "schedule") && runMode != "manual"
	macro := &logic.MacroConfig{
		Guid: ruleID,
		Name: text(content, "name"),
		Mode: &logic.MacroMode{
			Enabled:     enabled,
			IsAddToMenu: func() bool { value, _ := content["operatorMenu"].(bool); return value }(),
			Type:        &logic.MacroMode_Common{Common: &logic.MacroModeCommon{}},
		},
		Conditions: map[int32]*logic.MacroCondition{},
		Rules:      map[int32]*logic.MacroRule{},
	}
	if auto {
		// Автоматические правила работают через зону-затвор (ADR-032, п. 1).
		macro.Mode.Type = &logic.MacroMode_TimeZone{TimeZone: &logic.MacroModeTimeZone{TimezoneId: schedule.GateZoneID(ruleID)}}
	}
	if start == "event" && runMode != "manual" {
		for _, tr := range objects(content["triggers"]) {
			conditions, e := c.compileTrigger(tr)
			if e != nil {
				if c.tolerant {
					continue
				}
				return nil, &Error{Issues: []Issue{*e}}
			}
			for _, condition := range conditions {
				macro.Conditions[int32(len(macro.Conditions))] = condition
			}
		}
	}
	if start == "schedule" && runMode != "manual" {
		if validRunAt(object(content["runAt"])) {
			// Старт по расписанию: зона недели run(ruleId) + TimeZoneMacroCondition BEGINNING (ADR-032, п. 6).
			macro.Conditions[0] = &logic.MacroCondition{
				Condition: &logic.MacroCondition_Timezone{
					Timezone: &logic.TimeZoneMacroCondition{
						TimezoneId:   schedule.RunZoneID(ruleID),
						BoundaryCase: logic.TimeZoneMacroCondition_TB_BEGINING,
					},
				},
			}
		}
	}
	steps, err := c.compileRules(objects(content["steps"]))
	if err != nil {
		return nil, err
	}
	macro.Rules = c.compileConditions(objects(content["conditions"]), steps)
	macro.CameraBindings = unique(c.bindings)
	return macro, nil
}

type compiler struct {
	idx      Index
	tolerant bool
	bindings []string
}

func (c *compiler) compileConditions(conditions []map[string]any, next map[int32]*logic.MacroRule) map[int32]*logic.MacroRule {
	for n := len(conditions) - 1; n >= 0; n-- {
		kind := text(conditions[n], "kind")
		if kind == "time" || kind == "mode" {
			// Условия «Время» и «Режим» несёт зона-затвор правила, в макрос они не попадают (ADR-032, п. 2).
			continue
		}
		rule, e := c.compileCondition(conditions[n], next)
		if e != nil {
			if c.tolerant {
				continue
			}
			return map[int32]*logic.MacroRule{0: {Type: &logic.MacroRule_Abort{Abort: &logic.MacroAbortRule{}}}}
		}
		next = map[int32]*logic.MacroRule{0: rule}
	}
	return next
}

func (c *compiler) compileCondition(condition map[string]any, next map[int32]*logic.MacroRule) (*logic.MacroRule, *Issue) {
	resolved, e := resolveTarget(condition["target"], c.idx, "conditions")
	if e != nil {
		return nil, e
	}
	check := &logic.MacroCheckRule{}
	switch text(condition, "kind") {
	case "armed":
		// Arming принимает камеру или GUID группы: docs/dev-notes/ngp-ответы-3.3.md:85.
		target, e := checkTarget(resolved)
		if e != nil {
			return nil, e
		}
		check.Type = &logic.MacroCheckRule_Arming{Arming: &logic.ArmStateCheck{Camera: target}}
	case "recording":
		// Условие recording читает текущую запись с нулевой глубиной: docs/dev-notes/ngp-ответы-3.3.md:69.
		target, e := checkTarget(resolved)
		if e != nil {
			return nil, e
		}
		check.Type = &logic.MacroCheckRule_Record{Record: &logic.RecordCheck{Camera: target, DepthMs: 0}}
	default:
		e := notSupported("conditions", "cond.notDeclared", map[string]any{"condition": text(condition, "kind")})
		return nil, &e
	}
	check.SuccessRules = next
	check.FailureRules = map[int32]*logic.MacroRule{0: {Type: &logic.MacroRule_Abort{Abort: &logic.MacroAbortRule{}}}}
	if value, ok := condition["value"].(bool); ok && !value {
		// value=false меняет ветки: docs/dev-notes/ngp-ответы-3.3.md:68.
		check.SuccessRules, check.FailureRules = check.FailureRules, check.SuccessRules
	}
	return &logic.MacroRule{Type: &logic.MacroRule_Check{Check: check}}, nil
}

func checkTarget(resolved targetSpec) (string, *Issue) {
	if resolved.fromEvent {
		return "", nil
	}
	if len(resolved.objects) == 1 && len(resolved.groups) == 0 && resolved.domainUID == "" {
		return resolved.objects[0].AccessPoint, nil
	}
	if len(resolved.groups) == 1 && len(resolved.objects) == 0 && resolved.domainUID == "" {
		return resolved.groups[0], nil
	}
	e := notSupported("steps", "target.notDeclared", nil)
	return "", &e
}

func (c *compiler) compileRules(steps []map[string]any) (map[int32]*logic.MacroRule, error) {
	out := map[int32]*logic.MacroRule{}
	for _, step := range steps {
		rules, e := c.compileRule(step)
		if e != nil {
			if c.tolerant {
				continue
			}
			return nil, &Error{Issues: []Issue{*e}}
		}
		for _, rule := range rules {
			out[int32(len(out))] = rule
		}
	}
	return out, nil
}

func (c *compiler) compileRule(step map[string]any) ([]*logic.MacroRule, *Issue) {
	control := text(step, "control")
	if control == "" {
		return c.compileActionRules(step)
	}
	switch control {
	case "wait":
		// wait — MacroTimeoutRule: docs/dev-notes/ngp-ответы-3.3.md:79.
		return []*logic.MacroRule{{Type: &logic.MacroRule_Timeout{Timeout: &logic.MacroTimeoutRule{TimeoutMs: milliseconds(step, "sec")}}}}, nil
	case "waitEvent":
		// waitEvent — условия, ветка события и ветка таймаута: docs/dev-notes/ngp-ответы-3.3.md:80.
		conditions, e := c.compileTrigger(object(step["event"]))
		if e != nil {
			return nil, e
		}
		yes, err := c.compileRules(objects(step["yes"]))
		if err != nil {
			return nil, &err.(*Error).Issues[0]
		}
		no, err := c.compileRules(objects(step["no"]))
		if err != nil {
			return nil, &err.(*Error).Issues[0]
		}
		wait := &logic.MacroWaitRule{TimeoutMs: milliseconds(step, "sec"), CancelConditions: map[int32]*logic.MacroCondition{}, EventRules: yes, TimeoutRules: no}
		for n, condition := range conditions {
			wait.CancelConditions[int32(n)] = condition
		}
		return []*logic.MacroRule{{Type: &logic.MacroRule_Wait{Wait: wait}}}, nil
	case "check":
		if !ExecutableCheck(text(step, "what")) && containsFunc(Catalog().Reference.RuleChecks, func(k CheckCatalog) bool { return k.What == text(step, "what") }) {
			// Проверка из fixturePatch объявлена без исполнения (поправка к ADR-023): в макрос не идёт.
			return nil, nil
		}
		resolved, e := resolveTarget(step["target"], c.idx, "steps")
		if e != nil {
			return nil, e
		}
		target, e := checkTarget(resolved)
		if e != nil {
			return nil, e
		}
		check := &logic.MacroCheckRule{}
		switch text(step, "what") {
		case "record":
			check.Type = &logic.MacroCheckRule_Record{Record: &logic.RecordCheck{Camera: target, DepthMs: milliseconds(step, "depthSec")}}
		case "armed":
			check.Type = &logic.MacroCheckRule_Arming{Arming: &logic.ArmStateCheck{Camera: target}}
		default:
			e := notSupported("steps", "control.notDeclared", map[string]any{"control": "check", "what": text(step, "what")})
			return nil, &e
		}
		yes, err := c.compileRules(objects(step["yes"]))
		if err != nil {
			return nil, &err.(*Error).Issues[0]
		}
		no, err := c.compileRules(objects(step["no"]))
		if err != nil {
			return nil, &err.(*Error).Issues[0]
		}
		check.SuccessRules, check.FailureRules = yes, no
		return []*logic.MacroRule{{Type: &logic.MacroRule_Check{Check: check}}}, nil
	case "after":
		// after — отдельный MacroAfterRule: docs/dev-notes/ngp-ответы-3.3.md:87.
		return []*logic.MacroRule{{Type: &logic.MacroRule_After{After: &logic.MacroAfterRule{TimeoutMs: milliseconds(step, "sec")}}}}, nil
	case "abort":
		// abort — MacroAbortRule: docs/dev-notes/ngp-ответы-3.3.md:88.
		return []*logic.MacroRule{{Type: &logic.MacroRule_Abort{Abort: &logic.MacroAbortRule{}}}}, nil
	default:
		e := notSupported("steps", "control.notDeclared", map[string]any{"control": control})
		return nil, &e
	}
}
