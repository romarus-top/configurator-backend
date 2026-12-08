package kinds

import (
	"encoding/json"
	"fmt"
	"slices"

	"configurator-backend/internal/rulecomp"
)

// applyRuleCatalog оставляет у видов только события и действия правил справочника среза
// (план 3.3, раздел 2.3, X23): событие вне справочника получает rule: false (норма
// ../consolem/tests/api-rules.js:405-410), действие правил вне справочника теряет ruleAction,
// а ruleOnly — удаляется целиком: без ruleAction его нельзя вызвать ни прямо, ни правилом.
// Вид вне справочника — без событий и действий правил: у NGP для них нет пары (П-33-3).
// Тот же справочник проверяет правило (rulecomp.Check), поэтому /kinds и проверка не расходятся.
func applyRuleCatalog(raw []byte, catalog rulecomp.CatalogData) ([]byte, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("разобрать перечень видов: %w", err)
	}
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(document["items"], &items); err != nil {
		return nil, fmt.Errorf("разобрать items: %w", err)
	}
	for _, item := range items {
		var kind string
		if err := json.Unmarshal(item["kind"], &kind); err != nil {
			return nil, fmt.Errorf("разобрать kind: %w", err)
		}
		spec := catalog.Kinds[kind]
		if raw, ok := item["events"]; ok {
			var events []map[string]json.RawMessage
			if err := json.Unmarshal(raw, &events); err != nil {
				return nil, fmt.Errorf("события вида %s: %w", kind, err)
			}
			for _, event := range events {
				var id string
				_ = json.Unmarshal(event["id"], &id)
				if !slices.Contains(spec.Events, id) {
					event["rule"] = json.RawMessage("false")
				}
			}
			var err error
			if item["events"], err = json.Marshal(events); err != nil {
				return nil, fmt.Errorf("события вида %s: %w", kind, err)
			}
		}
		if raw, ok := item["actions"]; ok {
			var actions []map[string]json.RawMessage
			if err := json.Unmarshal(raw, &actions); err != nil {
				return nil, fmt.Errorf("действия вида %s: %w", kind, err)
			}
			kept := actions[:0]
			for _, action := range actions {
				var id string
				var ruleAction, ruleOnly bool
				_ = json.Unmarshal(action["id"], &id)
				_ = json.Unmarshal(action["ruleAction"], &ruleAction)
				_ = json.Unmarshal(action["ruleOnly"], &ruleOnly)
				if ruleAction && !slices.Contains(spec.RuleActions, id) {
					if ruleOnly {
						continue
					}
					delete(action, "ruleAction")
				}
				kept = append(kept, action)
			}
			var err error
			if item["actions"], err = json.Marshal(kept); err != nil {
				return nil, fmt.Errorf("действия вида %s: %w", kind, err)
			}
		}
	}
	var err error
	if document["items"], err = json.Marshal(items); err != nil {
		return nil, err
	}
	return json.Marshal(document)
}
