package rulecomp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"configurator-backend/internal/rulecomp"
)

// Набор как one-domain: проверки record, armed, online без fields, действие rule.runrule.
var extendFixture = json.RawMessage(`{"reference":{
	"ruleActions":[{"source":"rule","action":"runrule","fields":[{"id":"ruleId"}]}],
	"ruleChecks":[{"what":"record","depth":true},{"what":"armed"},{"what":"online"}],
	"templateVars":[{"name":"камера","label":{"key":"k","text":"Камера","lang":"ru"}}]}}`)

// Р9 и Р10 (../consolem/tests/api-automation.js:174, :879): новое действие системы, проверка с fields
// и переменная с checks приходят fixturePatch; служебный режим объявляет их без исполнения (Р-5, 1 = Б).
var extendPatch = json.RawMessage(`{"reference":{
	"ruleActions":[{"source":"rule","action":"runrule","fields":[{"id":"ruleId"}]},
		{"source":"ntf","action":"sms","fields":[{"id":"phone","schema":{"type":"string"}},{"id":"retries","optional":true,"schema":{"type":"integer"}}]}],
	"ruleChecks":[{"what":"online","fields":[{"id":"mode","optional":true,"schema":{"type":"string","enum":["a","b"]}},{"id":"need","schema":{"type":"integer"}}]}],
	"templateVars":[{"name":"камера","label":{"key":"k","text":"Камера","lang":"ru"}},
		{"name":"okList","label":{"key":"t.okList","text":"Прошли","lang":"ru"},"checks":["online"]}]}}`)

func withExtension(t *testing.T) {
	t.Helper()
	catalog, err := rulecomp.Restrict(rulecomp.Builtin(), extendFixture, extendPatch)
	if err != nil || catalog == nil {
		t.Fatalf("Restrict: %v %v", catalog, err)
	}
	rulecomp.SetOverride(catalog)
	t.Cleanup(func() { rulecomp.SetOverride(nil) })
}

func TestRestrictAddsPatchedActionCheckAndVariable(t *testing.T) {
	withExtension(t)
	ref := rulecomp.Catalog().Reference
	if !slices.ContainsFunc(ref.RuleActions, func(a rulecomp.SystemAction) bool {
		return a.Source == "ntf" && a.Action == "sms" && len(a.Fields) == 2
	}) {
		t.Fatalf("ntf.sms не добавлено: %+v", ref.RuleActions)
	}
	i := slices.IndexFunc(ref.RuleChecks, func(c rulecomp.CheckCatalog) bool { return c.What == "online" })
	if i < 0 || len(ref.RuleChecks[i].Fields) != 2 {
		t.Fatalf("проверка online с fields не добавлена: %+v", ref.RuleChecks)
	}
	if slices.ContainsFunc(ref.RuleChecks, func(c rulecomp.CheckCatalog) bool { return c.What == "record" }) {
		t.Fatal("record снят из patch, но остался")
	}
	j := slices.IndexFunc(ref.TemplateVars, func(v rulecomp.TemplateVariable) bool { return v.Name == "okList" })
	if j < 0 || !slices.Equal(ref.TemplateVars[j].Checks, []string{"online"}) {
		t.Fatalf("переменная okList с checks не добавлена: %+v", ref.TemplateVars)
	}
}

// Элемент набора, повторённый в patch без изменений, тоже объявлен: тест ждёт этого
// (../consolem/tests/api-automation.js:150, :157).
func TestRestrictAddsUnchangedFixtureElementMissingInBase(t *testing.T) {
	patch := json.RawMessage(`{"reference":{"ruleChecks":[{"what":"online"}]}}`)
	catalog, err := rulecomp.Restrict(rulecomp.Builtin(), extendFixture, patch)
	if err != nil || catalog == nil {
		t.Fatalf("Restrict: %v %v", catalog, err)
	}
	if !slices.ContainsFunc(catalog.Reference.RuleChecks, func(c rulecomp.CheckCatalog) bool { return c.What == "online" }) {
		t.Fatal("online из patch не объявлен")
	}
	if slices.ContainsFunc(catalog.Reference.RuleChecks, func(c rulecomp.CheckCatalog) bool { return c.What == "armed" }) {
		t.Fatal("armed снят patch, но остался")
	}
}

func smsRule(extra map[string]any) rulecomp.Content {
	step := map[string]any{"source": "ntf", "action": "sms", "phone": "+70000000000"}
	for k, v := range extra {
		step[k] = v
	}
	c := content()
	c["steps"] = []any{step}
	return c
}

func TestExtensionActionFieldsByCatalog(t *testing.T) {
	withExtension(t)
	idx := newFakeIndex()
	if issues := rulecomp.Check(smsRule(map[string]any{"retries": float64(2)}), true, idx); len(issues) != 0 {
		t.Fatalf("действие из каталога: %+v", issues)
	}
	requireIssue(t, rulecomp.Check(smsRule(map[string]any{"volume": float64(5)}), true, idx), "NOT_SUPPORTED", "steps", "action.fieldNotDeclared")
	requireIssue(t, rulecomp.Check(smsRule(map[string]any{"subject": "s"}), true, idx), "NOT_SUPPORTED", "steps", "action.fieldNotDeclared")
	requireIssue(t, rulecomp.Check(smsRule(map[string]any{"retries": "два"}), true, idx), "VALIDATION_FAILED", "steps", "")
	missing := smsRule(nil)
	delete(missing["steps"].([]any)[0].(map[string]any), "phone")
	requireIssue(t, rulecomp.Check(missing, true, idx), "RULE_INVALID", "steps", "action.field")
	m := compile(t, smsRule(map[string]any{"retries": float64(2)}), idx)
	if len(m.Rules) != 0 {
		t.Fatalf("действие без исполнения попало в макрос: %+v", m.Rules)
	}
}

func onlineRule(params map[string]any, yes []any) rulecomp.Content {
	c := content()
	step := map[string]any{"control": "check", "what": "online", "target": target(cameraID), "yes": yes, "no": []any{}}
	if params != nil {
		step["params"] = params
	}
	c["steps"] = append(c["steps"].([]any), step)
	return c
}

func TestExtensionCheckParamsByCatalog(t *testing.T) {
	withExtension(t)
	idx := newFakeIndex()
	if issues := rulecomp.Check(onlineRule(map[string]any{"mode": "a", "need": float64(3)}, nil), true, idx); len(issues) != 0 {
		t.Fatalf("проверка из каталога: %+v", issues)
	}
	if issues := rulecomp.Check(onlineRule(map[string]any{"need": float64(0)}, nil), true, idx); len(issues) != 0 {
		t.Fatalf("необязательное поле: %+v", issues)
	}
	extra := rulecomp.Check(onlineRule(map[string]any{"need": float64(1), "extra": float64(1)}, nil), true, idx)
	requireIssue(t, extra, "NOT_SUPPORTED", "steps", "control.paramNotDeclared")
	// Порядок ключей — как в контракте: тест consolem сравнивает строку JSON (api-automation.js:891).
	if got, _ := json.Marshal(extra[0].Params["params"]); string(got) != `{"what":"online","field":"extra"}` {
		t.Fatalf("params отказа: %v", got)
	}
	for name, params := range map[string]map[string]any{
		"enum":     {"mode": "c", "need": float64(1)},
		"type":     {"need": "3"},
		"required": {"mode": "b"},
	} {
		issues := rulecomp.Check(onlineRule(params, nil), true, idx)
		requireIssue(t, issues, "RULE_INVALID", "steps", "control.params")
		if got, _ := json.Marshal(issues[0].Params["params"]); name == "enum" && string(got) != `{"what":"online","field":"mode"}` {
			t.Fatalf("%s: поле %v", name, issues[0].Params)
		}
	}
	// Встроенная проверка без fields: параметр — paramNotDeclared.
	c := content()
	c["steps"] = append(c["steps"].([]any), map[string]any{"control": "check", "what": "armed", "target": target(cameraID), "yes": []any{}, "no": []any{}, "params": map[string]any{"x": float64(1)}})
	rulecomp.SetOverride(nil)
	requireIssue(t, rulecomp.Check(c, true, idx), "NOT_SUPPORTED", "steps", "control.paramNotDeclared")
	withExtension(t)
	m := compile(t, onlineRule(map[string]any{"need": float64(1)}, nil), idx)
	if len(m.Rules) != 1 {
		t.Fatalf("проверка без исполнения попала в макрос или пропало действие: %+v", m.Rules)
	}
}

func alarmText(text string) map[string]any {
	return action("alarm", target(cameraID), map[string]any{"text": text})
}

func TestTemplateVariableScopedByChecks(t *testing.T) {
	withExtension(t)
	idx := newFakeIndex()
	if issues := rulecomp.Check(onlineRule(map[string]any{"need": float64(1)}, []any{alarmText("Прошли: {okList}")}), true, idx); len(issues) != 0 {
		t.Fatalf("переменная в ветке yes: %+v", issues)
	}
	nested := onlineRule(map[string]any{"need": float64(1)}, nil)
	steps := nested["steps"].([]any)
	steps[len(steps)-1].(map[string]any)["no"] = []any{map[string]any{"control": "check", "what": "online", "target": target(cameraID),
		"params": map[string]any{"need": float64(2)}, "yes": []any{alarmText("{okList}")}, "no": []any{}}}
	if issues := rulecomp.Check(nested, true, idx); len(issues) != 0 {
		t.Fatalf("переменная во вложенной ветке: %+v", issues)
	}
	top := content()
	top["steps"] = append(top["steps"].([]any), alarmText("Прошли: {okList}"))
	requireIssue(t, rulecomp.Check(top, true, idx), "RULE_INVALID", "steps", "action.unknownVar")
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
