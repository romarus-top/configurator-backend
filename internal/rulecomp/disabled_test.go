package rulecomp_test

import (
	"testing"
)

func TestDisabledDoesNotEmitUnreadableFields(t *testing.T) {
	c := content()
	c["enabled"] = false
	c["steps"] = []any{action("record", area("folder", folderID), map[string]any{"fps": 20})}
	m := compile(t, c, newFakeIndex())
	group := m.Rules[0].GetAction().GetAction().GetGroupEx()
	if group == nil || group.GetWriteArchive().GetFps() != 0 {
		t.Fatalf("групповой fps = %+v", group)
	}
}

func TestDisabledSkipsUnsupportedFromEvent(t *testing.T) {
	c := content()
	c["enabled"] = false
	c["steps"] = []any{action("preset", fromEvent(), map[string]any{"preset": 1})}
	m := compile(t, c, newFakeIndex())
	if len(m.Rules) != 0 {
		t.Fatalf("rules = %+v", m.Rules)
	}
}
