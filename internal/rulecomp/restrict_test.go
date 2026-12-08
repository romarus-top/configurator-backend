package rulecomp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"configurator-backend/internal/rulecomp"
)

func TestRestrictRemovesKindActionAndSystemAction(t *testing.T) {
	fixture := json.RawMessage(`{"kinds":[{"kind":"camera","actions":[{"id":"record"},{"id":"arm"},{"id":"preset"}],"events":[{"id":"motion"}]}],"reference":{"ruleActions":[{"source":"rule","action":"runrule"}],"ruleFeatures":["whenAny"]}}`)
	patch := json.RawMessage(`{"kinds":[{"kind":"camera","actions":[{"id":"record"},{"id":"arm"}],"events":[{"id":"motion"}]}],"reference":{"ruleActions":[],"ruleFeatures":[]}}`)
	got, err := rulecomp.Restrict(rulecomp.Builtin(), fixture, patch)
	if err != nil || got == nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
	if actions := got.Kinds["camera"].RuleActions; slices.Contains(actions, "preset") || !slices.Contains(actions, "record") {
		t.Fatalf("действия камеры: %v", actions)
	}
	if len(got.Reference.RuleActions) != 0 || len(got.Reference.RuleFeatures) != 0 {
		t.Fatalf("reference: %+v", got.Reference)
	}
	if len(got.Kinds["camera"].Events) == 0 {
		t.Fatal("события камеры, которых нет в наборе, сняты")
	}
}

func TestRestrictWithoutRulePartsIsNil(t *testing.T) {
	got, err := rulecomp.Restrict(rulecomp.Builtin(), nil, json.RawMessage(`{"access":{"roles":[]}}`))
	if err != nil || got != nil {
		t.Fatalf("got=%v err=%v", got, err)
	}
}

func TestOverrideNarrowsCheck(t *testing.T) {
	defer rulecomp.SetOverride(nil)
	catalog, _ := rulecomp.Restrict(rulecomp.Builtin(), json.RawMessage(`{"reference":{"ruleControls":[{"control":"wait"},{"control":"check"}]}}`), json.RawMessage(`{"reference":{"ruleControls":[{"control":"wait"}]}}`))
	rulecomp.SetOverride(catalog)
	if slices.ContainsFunc(rulecomp.Catalog().Reference.RuleControls, func(c rulecomp.ControlCatalog) bool { return c.Control == "check" }) {
		t.Fatal("подмена не действует")
	}
	rulecomp.SetOverride(nil)
	if !slices.ContainsFunc(rulecomp.Catalog().Reference.RuleControls, func(c rulecomp.ControlCatalog) bool { return c.Control == "check" }) {
		t.Fatal("встроенный справочник не вернулся")
	}
}
