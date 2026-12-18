package journal

import (
	"encoding/json"
	"os"
	"testing"

	"configurator-backend/internal/kinds"
)

func TestKindsCover100FixtureCodes(t *testing.T) {
	raw, err := os.ReadFile("../../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Kinds []struct {
			Events []struct{ ID string }
		}
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	fixtureCodes := map[string]bool{}
	for _, kind := range fixture.Kinds {
		for _, event := range kind.Events {
			fixtureCodes[event.ID] = true
		}
	}
	if len(fixtureCodes) != 100 {
		t.Fatalf("в наборе %d кодов, ожидалось 100", len(fixtureCodes))
	}
	codes := map[string]bool{}
	for _, kind := range Kinds(*kinds.Default()) {
		codes[kind.ID] = true
	}
	for code := range fixtureCodes {
		if !codes[code] {
			t.Errorf("нет кода %q из набора пина", code)
		}
	}
}

func TestKindsUniqueAndLabeled(t *testing.T) {
	levels := map[string]bool{"info": true, "service": true, "audit": true, "error": true, "alarm": true}
	catalog := Kinds(*kinds.Default())
	seen := map[string]Kind{}
	for i, kind := range catalog {
		if kind.ID == "" || kind.Label.Text == "" || !levels[kind.Level] {
			t.Errorf("неполный вид %#v", kind)
		}
		if i > 0 && catalog[i-1].ID >= kind.ID {
			t.Errorf("код %q повторился или нарушен порядок", kind.ID)
		}
		seen[kind.ID] = kind
	}
	for id, level := range map[string]string{
		"jexport": "audit", "rule.fire": "service", "replication.failed": "error",
		"alarm.raised": "alarm", "ldap.sync": "info", "login": "audit",
	} {
		if seen[id].Level != level {
			t.Errorf("%q: группа %q, ожидалась %q", id, seen[id].Level, level)
		}
	}
}
