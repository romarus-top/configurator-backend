package rulecomp

import (
	"encoding/json"
	"maps"
	"reflect"
	"regexp"
	"slices"
)

var templatePattern = regexp.MustCompile(`\{([^{}@]+)(?:@[^{}]*@)?\}`)
var runAtTimePattern = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

// Check проверяет включённое правило без записи и сети. Выключенное хранится целиком.
func Check(content Content, enabled bool, idx Index) []Issue {
	if !enabled {
		return nil
	}
	var issues []Issue

	// Поля без исполнителя NGP: docs/plans/3.3-правила.md:84-96.
	if runAt := object(content["runAt"]); runAt != nil {
		if random, _ := runAt["randomShift"].(bool); random {
			if _, ok := integerField(runAt, "everyMin"); !ok {
				addIssue(&issues, invalid("start", "rule.noEvery", nil))
			}
		}
		if _, ok := integerField(runAt, "everyMin"); ok {
			addIssue(&issues, notSupported("start", "rule.featureNotDeclared", map[string]any{"feature": "every"}))
		}
	}
	if value, ok := integerField(content, "validForSec"); ok && value != 30 {
		addIssue(&issues, notSupported("validForSec", "rule.featureNotDeclared", map[string]any{"feature": "validForSec"}))
	}
	if value, _ := content["logOnly"].(bool); value {
		addIssue(&issues, notSupported("logOnly", "rule.featureNotDeclared", map[string]any{"feature": "logOnly"}))
	}
	if mute, ok := content["mute"]; ok && mute != nil && mute != false {
		addIssue(&issues, notSupported("mute", "rule.featureNotDeclared", map[string]any{"feature": "mute"}))
	}
	if role := content["runAsRoleId"]; role != nil && role != "" {
		addIssue(&issues, notSupported("runAsRoleId", "rule.featureNotDeclared", map[string]any{"feature": "runAsRoleId"}))
	}
	for _, field := range []string{"labels", "operatorMenu"} {
		labels, _ := content[field].([]any)
		menu, _ := content[field].(bool)
		if (len(labels) > 0 || menu) && !contains(Catalog().Reference.RuleFields, field) {
			addIssue(&issues, notSupported(field, "rule.featureNotDeclared", map[string]any{"feature": field}))
		}
	}
	start := text(content, "start")
	if !contains(Catalog().Reference.RuleStarts, start) {
		addIssue(&issues, notSupported("start", "rule.startNotDeclared", map[string]any{"start": start}))
	}
	if logic, _ := content["condLogic"].(string); logic == "any" {
		// OR проверок у NGP нет: docs/dev-notes/ngp-ответы-3.3.md:52.
		addIssue(&issues, notSupported("conditions", "rule.featureNotDeclared", map[string]any{"feature": "condAny"}))
	}
	triggers := objects(content["triggers"])
	when := text(content, "whenLogic")
	if when == "" {
		when = "all"
	}
	window, _ := integerField(content, "windowSec")
	if len(triggers) > 1 && when == "all" {
		if window == 0 {
			addIssue(&issues, invalid("triggers", "rule.noWindow", nil))
		} else {
			// Корневые условия — только OR: docs/dev-notes/ngp-ответы-3.3.md:49-50.
			addIssue(&issues, notSupported("triggers", "rule.featureNotDeclared", map[string]any{"feature": "whenAll"}))
		}
	}
	if when == "any" && !contains(Catalog().Reference.RuleFeatures, "whenAny") {
		addIssue(&issues, notSupported("triggers", "rule.featureNotDeclared", map[string]any{"feature": "whenAny"}))
	}
	if when == "any" && window > 0 {
		addIssue(&issues, invalid("triggers", "rule.extraWindow", nil))
	}
	if start == "event" && len(triggers) == 0 {
		addIssue(&issues, invalid("triggers", "trigger.noTarget", nil))
	}
	if start == "schedule" && !validRunAt(object(content["runAt"])) {
		addIssue(&issues, invalid("start", "rule.noRunAt", nil))
	}
	for _, tr := range triggers {
		checkTrigger(tr, idx, &issues, "triggers")
	}
	for _, condition := range objects(content["conditions"]) {
		checkCondition(condition, idx, &issues)
	}
	steps := objects(content["steps"])
	if !hasAction(steps) {
		addIssue(&issues, invalid("steps", "rule.noAction", nil))
	}
	checkSteps(steps, triggers, idx, &issues, nil)
	return issues
}

func addIssue(issues *[]Issue, value Issue) {
	*issues = append(*issues, value)
}

func checkTrigger(tr map[string]any, idx Index, issues *[]Issue, field string) {
	event := text(tr, "event")
	dst := tr["target"]
	match := object(tr["match"])
	checkMatchFeatures(match, field, issues)
	if !triggerDeclared(tr, idx) {
		addIssue(issues, notSupported(field, "trigger.notDeclared", map[string]any{"event": event}))
		return
	}
	resolved, e := resolveTarget(dst, idx, field)
	if e != nil {
		addIssue(issues, *e)
		return
	}
	if resolved.empty() {
		addIssue(issues, invalid(field, "trigger.noTarget", map[string]any{"event": event}))
	}
	if detectorID := text(match, "detector"); detectorID != "" {
		valid := false
		for _, camera := range resolved.cameras() {
			for _, detector := range idx.Detectors(camera.UID) {
				if detector.UID == detectorID {
					valid = true
				}
			}
		}
		if len(resolved.cameras()) == 0 {
			_, valid = idx.Object(detectorID)
		}
		if !valid {
			addIssue(issues, validation("match.detector", map[string]any{"uid": detectorID}))
		}
	}
	for key, value := range match {
		if key == "detector" || key == "port" || key == "value" || key == "event" || key == "thresholdSec" {
			continue
		}
		if bounds := object(value); IsMatchRange(value) {
			min, hasMin := numberField(bounds, "min")
			max, hasMax := numberField(bounds, "max")
			if hasMin && hasMax && min > max {
				addIssue(issues, validation("match."+key, map[string]any{"reason": "range"}))
			}
		}
	}
}

// IsMatchRange — диапазон {min, max} в match: объект только из ключей min, max и outside, хотя бы один из них
// (isRange, ../consolem/api/rule-engine.js:1065).
func IsMatchRange(value any) bool {
	bounds := object(value)
	if len(bounds) == 0 {
		return false
	}
	for key := range bounds {
		if key != "min" && key != "max" && key != "outside" {
			return false
		}
	}
	return true
}

// IsMatchContains — «содержит» {contains: …} в match: объект с единственным ключом contains
// (isContains, ../consolem/api/rule-engine.js:1070).
func IsMatchContains(value any) bool {
	m := object(value)
	_, ok := m["contains"]
	return ok && len(m) == 1
}

// checkMatchFeatures отказывает включённому правилу в диапазоне, «вне диапазона» и «содержит», пока признак не объявлен
// в reference.ruleFeatures: 422 NOT_SUPPORTED, rule.featureNotDeclared — порядок и смысл eventBad встроенного сервера
// (../consolem/api/rule-engine.js:722-730). outside: false — обычный диапазон, ему хватает matchRange (с 0.74.0).
// Признаки читаются из каталога: объявление признака снимет отказ без правки проверки.
func checkMatchFeatures(match map[string]any, field string, issues *[]Issue) {
	declared := Catalog().Reference.RuleFeatures
	need := func(feature string, has func(any) bool) bool {
		if contains(declared, feature) {
			return false
		}
		for _, value := range match {
			if has(value) {
				addIssue(issues, notSupported(field, "rule.featureNotDeclared", map[string]any{"feature": feature}))
				return true
			}
		}
		return false
	}
	if need("matchRange", IsMatchRange) {
		return
	}
	if need("matchOutside", func(v any) bool { return IsMatchRange(v) && object(v)["outside"] == true }) {
		return
	}
	need("matchText", IsMatchContains)
}

func triggerDeclared(tr map[string]any, idx Index) bool {
	event := text(tr, "event")
	kinds := stringsOf(tr["kinds"])
	if len(kinds) == 0 {
		resolved, e := resolveTarget(tr["target"], idx, "triggers")
		if e == nil {
			for _, object := range resolved.objects {
				kinds = append(kinds, object.Kind)
			}
		}
	}
	catalog := Catalog()
	if len(kinds) == 0 {
		for _, kind := range catalog.Kinds {
			if contains(kind.Events, event) {
				return true
			}
		}
		return false
	}
	for _, kind := range kinds {
		if contains(catalog.Kinds[normalizeKind(kind)].Events, event) {
			return true
		}
	}
	return false
}

func checkCondition(condition map[string]any, idx Index, issues *[]Issue) {
	kind := text(condition, "kind")
	if !containsFunc(Catalog().Reference.RuleConditions, func(c ConditionCatalog) bool { return c.Kind == kind }) {
		addIssue(issues, notSupported("conditions", "cond.notDeclared", map[string]any{"condition": kind}))
		return
	}
	switch kind {
	case "time":
		if text(condition, "scheduleId") == "" {
			addIssue(issues, invalid("conditions", "cond.scheduleGone", nil))
		}
		return
	case "mode":
		if len(stringsOf(condition["modeIds"])) == 0 {
			addIssue(issues, invalid("conditions", "cond.noMode", nil))
		}
		return
	}
	resolved, e := resolveTarget(condition["target"], idx, "conditions")
	if e != nil {
		addIssue(issues, *e)
		return
	}
	if resolved.empty() {
		addIssue(issues, invalid("conditions", "control.noTarget", map[string]any{"condition": kind}))
		return
	}
	if resolved.domainUID != "" || len(resolved.objects) > 1 {
		addIssue(issues, notSupported("conditions", "target.notDeclared", map[string]any{"condition": kind}))
	}
	for _, folder := range resolved.folders {
		if len(idx.FolderMembers(folder.UID)) == 0 {
			// Пустая группа оставляет Good=true; бакенд отклоняет её: docs/dev-notes/ngp-ответы-3.3.md:83-85.
			addIssue(issues, invalid("conditions", "control.noTarget", map[string]any{"uid": folder.UID}))
		}
	}
}

// checkSteps проверяет шаги; scope — проверки (what) шагов check, в ветках которых лежат steps:
// переменная шаблона с checks видна только в них (../consolem/tests/api-automation.js:897-902).
func checkSteps(steps []map[string]any, triggers []map[string]any, idx Index, issues *[]Issue, scope []string) {
	for _, step := range steps {
		if control := text(step, "control"); control != "" {
			checkControl(step, control, triggers, idx, issues, scope)
			continue
		}
		checkAction(step, idx, issues, scope)
	}
}

func checkControl(step map[string]any, control string, triggers []map[string]any, idx Index, issues *[]Issue, scope []string) {
	catalog := Catalog()
	if !containsFunc(catalog.Reference.RuleControls, func(c ControlCatalog) bool { return c.Control == control }) {
		addIssue(issues, notSupported("steps", "control.notDeclared", map[string]any{"control": control}))
		return
	}
	if control == "check" {
		what := text(step, "what")
		i := slices.IndexFunc(catalog.Reference.RuleChecks, func(c CheckCatalog) bool { return c.What == what })
		if i < 0 {
			addIssue(issues, notSupported("steps", "control.notDeclared", map[string]any{"control": control, "what": what}))
			return
		}
		checkCheckParams(step, catalog.Reference.RuleChecks[i], issues)
		if !ExecutableCheck(what) {
			// Проверка, объявленная только fixturePatch (без исполнения): цель и ветки.
			resolved, e := resolveTarget(step["target"], idx, "steps")
			if e != nil {
				addIssue(issues, *e)
				return
			}
			if resolved.empty() {
				addIssue(issues, invalid("steps", "control.noTarget", map[string]any{"what": what}))
			}
			inner := append(slices.Clip(scope), what)
			checkSteps(objects(step["yes"]), triggers, idx, issues, inner)
			checkSteps(objects(step["no"]), triggers, idx, issues, inner)
			return
		}
	}
	switch control {
	case "wait", "waitEvent", "after":
		sec, _ := integerField(step, "sec")
		if sec < 1 || sec > 3600 {
			// Сроки контракта: docs/dev-notes/контракт-3.3-правила.md:329-331.
			addIssue(issues, invalid("steps", "control.sec", map[string]any{"control": control, "sec": sec}))
		}
	case "check":
	case "abort":
	default:
		addIssue(issues, notSupported("steps", "control.notDeclared", map[string]any{"control": control}))
		return
	}
	switch control {
	case "waitEvent":
		event := object(step["event"])
		if event != nil {
			// Событие шага waitEvent отвечает полем steps, как eventBad(a.event, "steps") встроенного сервера
			// (../consolem/api/rule-engine.js:744).
			checkTrigger(event, idx, issues, "steps")
		}
		checkSteps(objects(step["yes"]), triggers, idx, issues, scope)
		checkSteps(objects(step["no"]), triggers, idx, issues, scope)
	case "check":
		what := text(step, "what")
		if what != "record" && what != "armed" {
			addIssue(issues, notSupported("steps", "control.notDeclared", map[string]any{"control": control, "what": what}))
			return
		}
		resolved, e := resolveTarget(step["target"], idx, "steps")
		if e != nil {
			addIssue(issues, *e)
			return
		}
		if resolved.empty() {
			addIssue(issues, invalid("steps", "control.noTarget", map[string]any{"what": what}))
		}
		if what == "record" {
			depth, ok := integerField(step, "depthSec")
			if !ok || depth < 1 || depth > 86400 {
				addIssue(issues, invalid("steps", "control.depth", map[string]any{"depthSec": step["depthSec"]}))
			}
		}
		if resolved.fromEvent && !hasCameraTrigger(triggers, idx) {
			addIssue(issues, invalid("steps", "control.noEventDevice", map[string]any{"what": what}))
		}
		if resolved.domainUID != "" || len(resolved.objects) > 1 {
			addIssue(issues, notSupported("steps", "target.notDeclared", map[string]any{"what": what}))
		}
		for _, folder := range resolved.folders {
			if len(idx.FolderMembers(folder.UID)) == 0 {
				addIssue(issues, invalid("steps", "control.noTarget", map[string]any{"what": what, "uid": folder.UID}))
			}
		}
		inner := append(slices.Clip(scope), what)
		checkSteps(objects(step["yes"]), triggers, idx, issues, inner)
		checkSteps(objects(step["no"]), triggers, idx, issues, inner)
	}
}

func hasCameraTrigger(triggers []map[string]any, idx Index) bool {
	for _, tr := range triggers {
		if contains(stringsOf(tr["kinds"]), "camera") {
			return true
		}
		resolved, e := resolveTarget(tr["target"], idx, "triggers")
		if e == nil && (len(resolved.cameras()) > 0 || len(resolved.groups) > 0 || resolved.domainUID != "") {
			return true
		}
	}
	return false
}

func hasAction(steps []map[string]any) bool {
	for _, step := range steps {
		if text(step, "action") != "" {
			return true
		}
		for _, branch := range []string{"yes", "no"} {
			if hasAction(objects(step[branch])) {
				return true
			}
		}
	}
	return false
}

func checkAction(step map[string]any, idx Index, issues *[]Issue, scope []string) {
	source := text(step, "source")
	actionName := text(step, "action")
	if source != "" {
		actions := Catalog().Reference.RuleActions
		i := slices.IndexFunc(actions, func(a SystemAction) bool { return a.Source == source && a.Action == actionName })
		switch {
		case i < 0:
			addIssue(issues, notSupported("steps", "action.notDeclared", map[string]any{"action": actionName, "source": source}))
		case ExecutableAction(source, actionName): // встроенное действие системы одно — rule.runrule
			if text(step, "ruleId") == "" {
				addIssue(issues, invalid("steps", "action.field", map[string]any{"action": actionName, "field": "ruleId"}))
			}
		default:
			checkSystemFields(step, actions[i], issues, scope)
		}
		return
	}
	resolved, e := resolveTarget(step["target"], idx, "steps")
	if e != nil {
		addIssue(issues, *e)
		return
	}
	if resolved.empty() {
		addIssue(issues, invalid("steps", "action.field", map[string]any{"field": "target"}))
		return
	}
	kind := ""
	if object, ok := resolved.single(); ok {
		kind = object.Kind
	} else if resolved.fromEvent {
		kind = "camera"
	}
	if kind == "" {
		for _, candidate := range []string{"camera", "relay", "archive.local", "archive.network", "server"} {
			if contains(Catalog().Kinds[candidate].RuleActions, actionName) {
				kind = candidate
				break
			}
		}
	}
	if !contains(Catalog().Kinds[kind].RuleActions, actionName) {
		addIssue(issues, notSupported("steps", "action.notDeclared", map[string]any{"action": actionName}))
		return
	}
	if resolved.fromEvent && !supportsFromEvent(actionName) {
		// FitAction заполняет только перечисленные действия: docs/dev-notes/ngp-ответы-3.3.md:505.
		addIssue(issues, notSupported("steps", "target.notDeclared", map[string]any{"action": actionName, "target": "fromEvent"}))
	}
	params := object(step["params"])
	for _, field := range requiredActionParams[actionName] {
		value, ok := params[field]
		if !ok || value == nil || value == "" {
			addIssue(issues, invalid("steps", "action.field", map[string]any{"action": actionName, "field": field}))
		}
	}
	if actionName == "output" {
		if _, ok := params["state"].(bool); !ok {
			addIssue(issues, invalid("steps", "action.field", map[string]any{"action": actionName, "field": "state"}))
		}
	}
	allowed := actionParams[actionName]
	for field, value := range params {
		rule, ok := allowed[field]
		if !ok {
			addIssue(issues, notSupported("steps", "action.fieldNotDeclared", map[string]any{"action": actionName, "field": field}))
			continue
		}
		if rule.unsupported || rule.unsupportedGroup && (len(resolved.groups) > 0 || resolved.domainUID != "") {
			addIssue(issues, notSupported("steps", "action.fieldNotDeclared", map[string]any{"action": actionName, "field": field}))
		}
		if len(rule.enum) > 0 {
			if s, ok := value.(string); ok && !contains(rule.enum, s) {
				addIssue(issues, notSupported("steps", "action.fieldNotDeclared", map[string]any{"action": actionName, "field": field}))
			}
		}
		if number, ok := integer(value); ok && number < rule.min {
			addIssue(issues, invalid("steps", "action.field", map[string]any{"action": actionName, "field": field}))
		}
	}
	if (len(resolved.groups) > 0 || resolved.domainUID != "") && (actionName == "preset" || actionName == "ptz.tour" || actionName == "output") {
		addIssue(issues, notSupported("steps", "target.notDeclared", map[string]any{"action": actionName}))
	}
	if actionName == "output" {
		if port, ok := integerField(params, "port"); ok {
			if object, single := resolved.single(); single && object.HasChannel && port != int64(object.Channel) {
				addIssue(issues, invalid("steps", "action.portMismatch", map[string]any{"port": port, "channel": object.Channel}))
			}
		}
	}
	for _, field := range []string{"text", "subject", "body", "url"} {
		if value, ok := params[field].(string); ok {
			checkTemplate(value, issues, scope)
		}
	}
	if value, ok := step["text"].(string); ok {
		checkTemplate(value, issues, scope)
	}
}

type paramRule struct {
	min              int64
	enum             []string
	unsupported      bool
	unsupportedGroup bool
}

var requiredActionParams = map[string][]string{
	"preset":        {"preset"},
	"output":        {"state"},
	"replicateFrom": {"sourceId"},
	"service":       {"service"},
}

var actionParams = map[string]map[string]paramRule{
	"arm": {}, "disarm": {},
	"preset":    {"preset": {min: 0}, "speed": {min: 1}, "holdSec": {min: 0}},
	"record":    {"duration": {enum: []string{"min"}}, "minutes": {min: 0}, "archive": {}, "preSec": {min: 0}, "fps": {min: 1, unsupportedGroup: true}},
	"alarm":     {"priority": {enum: []string{"normal", "high"}}, "text": {}, "mode": {enum: []string{"always", "armed", "noactive"}}, "comment": {enum: []string{"none", "required"}}},
	"export":    {"mode": {enum: []string{"snapshot", "clip"}}, "beforeSec": {min: 0}, "afterSec": {min: 0}},
	"replicate": {"period": {enum: []string{"event", "offline", "whole", "last"}}, "minutes": {min: 1}, "beforeSec": {min: 0}, "afterSec": {min: 0}, "archive": {}},
	"ptz.tour":  {"command": {enum: []string{"start", "stop"}}, "tour": {}},
	"output":    {"state": {}, "port": {min: 0}, "pulseMs": {min: 1}},
	// Абсолютные from/to не выражаются offset от неизвестного времени события:
	// ../ngp.axxon/BL/LogicServer/ReplicationHandler.cpp:100-142.
	"replicateFrom": {"sourceId": {}, "cameraIds": {}, "from": {unsupported: true}, "to": {unsupported: true}},
	"service":       {"service": {}, "state": {enum: []string{"on", "off"}}},
}

func checkTemplate(value string, issues *[]Issue, scope []string) {
	catalog := Catalog()
	for _, match := range templatePattern.FindAllStringSubmatch(value, -1) {
		name := match[1]
		known := false
		for _, variable := range catalog.Reference.TemplateVars {
			// Переменная с checks — итог проверки: видна только в ветках check этих проверок.
			if variable.Name == name && (len(variable.Checks) == 0 || slices.ContainsFunc(variable.Checks, func(w string) bool { return slices.Contains(scope, w) })) {
				known = true
				break
			}
		}
		if !known {
			addIssue(issues, invalid("steps", "action.unknownVar", map[string]any{"name": name}))
		}
	}
}

func containsFunc[T any](values []T, ok func(T) bool) bool {
	for _, value := range values {
		if ok(value) {
			return true
		}
	}
	return false
}

// checkSystemFields проверяет действие системы, объявленное только справочником (с 0.54.0 вариант
// открыт): поля шага — по fields каталога (../consolem/api/openapi.json, RuleActionField). Поля нет в
// fields или значение вне enum — action.fieldNotDeclared; значение не по типу schema — VALIDATION_FAILED;
// обязательного поля нет — action.field.
func checkSystemFields(step map[string]any, action SystemAction, issues *[]Issue, scope []string) {
	fields := fieldsByID(action.Fields)
	for _, key := range slices.Sorted(maps.Keys(step)) {
		if key == "source" || key == "action" {
			continue
		}
		field, ok := fields[key]
		if !ok {
			addIssue(issues, notSupported("steps", "action.fieldNotDeclared", map[string]any{"action": action.Action, "field": key}))
			continue
		}
		typed, inEnum := schemaAccepts(object(field["schema"]), step[key])
		switch {
		case !typed:
			addIssue(issues, validation("steps", map[string]any{"action": action.Action, "field": key}))
		case !inEnum:
			addIssue(issues, notSupported("steps", "action.fieldNotDeclared", map[string]any{"action": action.Action, "field": key}))
		}
		if value, ok := step[key].(string); ok {
			checkTemplate(value, issues, scope)
		}
	}
	for _, id := range requiredFields(action.Fields) {
		if value, ok := step[id]; !ok || value == nil || value == "" {
			addIssue(issues, invalid("steps", "action.field", map[string]any{"action": action.Action, "field": id}))
		}
	}
}

// checkCheckParams — params шага check по reference.ruleChecks[].fields (с 0.64.0): параметра нет в
// fields — NOT_SUPPORTED control.paramNotDeclared; значение не по schema или обязательного нет —
// RULE_INVALID control.params.
func checkCheckParams(step map[string]any, check CheckCatalog, issues *[]Issue) {
	params := object(step["params"])
	fields := fieldsByID(check.Fields)
	for _, key := range slices.Sorted(maps.Keys(params)) {
		field, ok := fields[key]
		if !ok {
			addIssue(issues, checkParamIssue("NOT_SUPPORTED", "control.paramNotDeclared", check.What, key))
			continue
		}
		if typed, inEnum := schemaAccepts(object(field["schema"]), params[key]); !typed || !inEnum {
			addIssue(issues, checkParamIssue("RULE_INVALID", "control.params", check.What, key))
		}
	}
	for _, id := range requiredFields(check.Fields) {
		if value, ok := params[id]; !ok || value == nil || value == "" {
			addIssue(issues, checkParamIssue("RULE_INVALID", "control.params", check.What, id))
		}
	}
}

func fieldsByID(fields []map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(fields))
	for _, field := range fields {
		if id, ok := field["id"].(string); ok {
			out[id] = field
		}
	}
	return out
}

func requiredFields(fields []map[string]any) []string {
	var out []string
	for _, field := range fields {
		id, _ := field["id"].(string)
		if optional, _ := field["optional"].(bool); id != "" && !optional {
			out = append(out, id)
		}
	}
	return out
}

// schemaAccepts — подмножество JSON Schema полей каталога: type и enum. Нет schema — значение любое.
func schemaAccepts(schema map[string]any, value any) (typed, inEnum bool) {
	typed = true
	switch schema["type"] {
	case "string":
		_, typed = value.(string)
	case "integer":
		_, typed = integer(value)
	case "number":
		switch value.(type) {
		case float64, int, int64, json.Number:
		default:
			typed = false
		}
	case "boolean":
		_, typed = value.(bool)
	case "array":
		_, typed = value.([]any)
	case "object":
		_, typed = value.(map[string]any)
	}
	enum, _ := schema["enum"].([]any)
	if len(enum) == 0 {
		return typed, true
	}
	return typed, slices.ContainsFunc(enum, func(v any) bool { return reflect.DeepEqual(v, value) })
}

// checkParamIssue — отказ по параметру проверки; params — в порядке контракта {what, field}: тест сравнивает
// объект целиком через JSON (../consolem/tests/api-automation.js:891), а ключи карты Go сортирует.
func checkParamIssue(code, reason, what, field string) Issue {
	return Issue{Code: code, Field: "steps", Params: map[string]any{"code": reason, "params": orderedParam{What: what, Field: field}}}
}

type orderedParam struct {
	What  string `json:"what"`
	Field string `json:"field"`
}

func validRunAt(runAt map[string]any) bool {
	if runAt == nil {
		return false
	}
	if !runAtTimePattern.MatchString(text(runAt, "time")) {
		return false
	}
	switch days := runAt["days"].(type) {
	case []any:
		if len(days) == 0 {
			return false
		}
		for _, raw := range days {
			day, ok := integer(raw)
			if !ok || day < 0 || day > 6 {
				return false
			}
		}
		return true
	case []int:
		if len(days) == 0 {
			return false
		}
		for _, day := range days {
			if day < 0 || day > 6 {
				return false
			}
		}
		return true
	default:
		return false
	}
}
