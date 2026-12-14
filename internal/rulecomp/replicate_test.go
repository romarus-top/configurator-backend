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

func TestReplicateEventWindowUsesSpecifiedFragment(t *testing.T) {
	c := content()
	c["steps"] = []any{action("replicate", target(cameraID), map[string]any{"period": "event", "beforeSec": 5, "afterSec": 10})}
	m := compile(t, c, newFakeIndex())
	r := m.Rules[0].GetAction().GetAction().GetReplication()
	if r.GetMode() != logic.ReplicationAction_RM_SPECIFIED_FRAGMENT || r.GetOffsetMs() != 5000 || r.GetSpanMs() != 15000 {
		t.Fatalf("replication = %+v", r)
	}
}

func TestReplicateLastMinutesOffsetsBackFromTrigger(t *testing.T) {
	c := content()
	c["steps"] = []any{action("replicate", target(cameraID), map[string]any{"period": "last", "minutes": 5})}
	m := compile(t, c, newFakeIndex())
	r := m.Rules[0].GetAction().GetAction().GetReplication()
	if r.GetMode() != logic.ReplicationAction_RM_SPECIFIED_FRAGMENT || r.GetOffsetMs() != 300000 || r.GetSpanMs() != 300000 {
		t.Fatalf("replication = %+v", r)
	}
}
