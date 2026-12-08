package rulecomp_test

import (
	"testing"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/rulecomp"
)

func TestReplicateFromAllSourceCameras(t *testing.T) {
	c := content()
	c["steps"] = []any{action("replicateFrom", target("archive"), map[string]any{"sourceId": "source-archive"})}
	m := compile(t, c, newFakeIndex())
	if len(m.Rules) != 1 {
		t.Fatalf("rules = %+v", m.Rules)
	}
	replication := m.Rules[0].GetAction().GetAction().GetReplication()
	if replication.GetCamera() != "" || replication.GetArchive() != "ap/archive" || replication.GetMode() != logic.ReplicationAction_RM_BLIND_REPLICATION {
		t.Fatalf("replication = %+v", replication)
	}
}

func TestReplicateFromAbsoluteIntervalNotDeclared(t *testing.T) {
	c := content()
	c["steps"] = []any{action("replicateFrom", target("archive"), map[string]any{"sourceId": "source-archive", "from": "2026-12-01T00:00:00Z", "to": "2026-12-02T00:00:00Z"})}
	requireIssue(t, rulecomp.Check(c, true, newFakeIndex()), "NOT_SUPPORTED", "steps", "action.fieldNotDeclared")
}
