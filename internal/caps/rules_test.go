package caps

import (
	"encoding/json"
	"reflect"
	"testing"

	"configurator-backend/internal/rulecomp"
)

// X23 (план 3.3, раздел 2.3): справочник правил в /reference — срез rulecomp, а не набор one-domain.
func TestReferenceRuleCatalogFromRulecomp(t *testing.T) {
	data, err := Reference()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rulecomp.Catalog().Reference)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for _, key := range ruleKeys {
		if !reflect.DeepEqual(got[key], want[key]) {
			t.Errorf("%s = %v; ожидалось %v", key, got[key], want[key])
		}
	}
	if starts := got["ruleStarts"]; !reflect.DeepEqual(starts, []any{"event", "schedule", "manual"}) {
		t.Errorf("ruleStarts = %v; ожидали event, schedule, manual (3.4)", starts)
	}
	if got["limits"] == nil || got["capabilities"] == nil {
		t.Error("прочие ключи reference пропали")
	}
}
