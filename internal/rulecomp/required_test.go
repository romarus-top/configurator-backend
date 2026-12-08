package rulecomp_test

import (
	"testing"

	"configurator-backend/internal/rulecomp"
)

func TestRequiredActionFields(t *testing.T) {
	for _, test := range []struct {
		name string
		step map[string]any
	}{
		{name: "preset", step: action("preset", target(cameraID), nil)},
		{name: "output", step: action("output", target("relay"), map[string]any{"pulseMs": 500})},
		{name: "replicateFrom", step: action("replicateFrom", target("archive"), map[string]any{"cameraIds": []any{cameraID}})},
		{name: "service", step: action("service", target(serverID), nil)},
		{name: "runrule", step: map[string]any{"source": "rule", "action": "runrule"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := content()
			c["steps"] = []any{test.step}
			requireIssue(t, rulecomp.Check(c, true, newFakeIndex()), "RULE_INVALID", "steps", "action.field")
		})
	}
}
