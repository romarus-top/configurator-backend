package rulecomp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"configurator-backend/internal/rulecomp"
)

// Т7 смены пина 0.90.0: справочник объявляет ruleFields — operatorMenu; fixturePatch сужает список,
// но не добавляет свойств без исполнения (../consolem/tests/api-rules.js:37-38).
func TestRestrictRuleFields(t *testing.T) {
	if got := rulecomp.Builtin().Reference.RuleFields; !slices.Equal(got, []string{"operatorMenu"}) {
		t.Fatalf("встроенный ruleFields = %v", got)
	}
	for patch, want := range map[string][]string{
		`{"reference":{"ruleFields":["operatorMenu"]}}`:          {"operatorMenu"},
		`{"reference":{"ruleFields":["operatorMenu","labels"]}}`: {"operatorMenu"},
		`{"reference":{"ruleFields":[]}}`:                        {},
	} {
		out, err := rulecomp.Restrict(rulecomp.Builtin(), nil, json.RawMessage(patch))
		if err != nil || out == nil {
			t.Fatalf("%s: %v, %v", patch, out, err)
		}
		if !slices.Equal(out.Reference.RuleFields, want) {
			t.Errorf("%s: ruleFields = %v, ожидали %v", patch, out.Reference.RuleFields, want)
		}
	}
}
