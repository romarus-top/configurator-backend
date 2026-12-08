package kinds

import (
	"encoding/json"
	"testing"
)

// X23 (план 3.3, раздел 2.3): события и действия правил видов — только из справочника rulecomp.
func TestDefaultKindsFollowRuleCatalog(t *testing.T) {
	type event struct {
		ID   string `json:"id"`
		Rule *bool  `json:"rule"`
	}
	type action struct {
		ID         string `json:"id"`
		RuleAction bool   `json:"ruleAction"`
		RuleOnly   bool   `json:"ruleOnly"`
	}
	var doc struct {
		Items []struct {
			Kind    string   `json:"kind"`
			Events  []event  `json:"events"`
			Actions []action `json:"actions"`
		} `json:"items"`
	}
	if err := json.Unmarshal(Default().List(), &doc); err != nil {
		t.Fatal(err)
	}
	events := map[string]map[string]*bool{}
	actions := map[string]map[string]action{}
	for _, item := range doc.Items {
		events[item.Kind] = map[string]*bool{}
		actions[item.Kind] = map[string]action{}
		for _, e := range item.Events {
			events[item.Kind][e.ID] = e.Rule
		}
		for _, a := range item.Actions {
			actions[item.Kind][a.ID] = a
		}
	}
	ruleEvent := func(kind, id string) bool {
		rule, ok := events[kind][id]
		if !ok {
			t.Fatalf("у вида %s нет события %s", kind, id)
		}
		return rule == nil || *rule
	}
	for _, c := range []struct {
		kind, id string
		want     bool
	}{
		{"camera", "motion", true},
		{"camera", "abandoned", true},
		{"camera", "face.detected", true},
		{"server", "server.down", true},
		{"server", "load.high", false},
		{"storage", "replication.done", false}, // нет ветки MacroCondition (ответы-3.3, раздел 7а)
		{"volume", "volume.error", false},
		{"eventsrc", "text", false}, // вида нет в справочнике — событий правил нет
	} {
		if got := ruleEvent(c.kind, c.id); got != c.want {
			t.Errorf("%s/%s: событие правила = %v, ожидалось %v", c.kind, c.id, got, c.want)
		}
	}
	for _, c := range []struct {
		kind, id    string
		present, ra bool
	}{
		{"camera", "arm", true, true},
		{"camera", "ptz.tour", true, true},
		{"camera", "detect", false, false}, // ruleOnly вне справочника удаляется
		{"camera", "disable", false, false},
		{"camera", "probe", true, false},
		{"server", "service", true, true},
		{"server", "program", false, false},
	} {
		a, ok := actions[c.kind][c.id]
		if ok != c.present || ok && a.RuleAction != c.ra {
			t.Errorf("%s/%s: есть=%v ruleAction=%v, ожидалось есть=%v ruleAction=%v", c.kind, c.id, ok, a.RuleAction, c.present, c.ra)
		}
	}
	// Каталог вида и перечень согласованы.
	raw, ok := Default().Kind("camera")
	if !ok {
		t.Fatal("нет вида camera")
	}
	var camera struct {
		Actions []action `json:"actions"`
	}
	if err := json.Unmarshal(raw, &camera); err != nil {
		t.Fatal(err)
	}
	for _, a := range camera.Actions {
		if a.ID == "detect" {
			t.Error("GET /kinds/camera отдаёт detect")
		}
	}
}
