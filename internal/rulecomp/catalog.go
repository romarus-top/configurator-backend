// Пакет rulecomp проверяет правила среза 3.3 и переводит их в макросы NGP.
package rulecomp

import (
	_ "embed"
	"encoding/json"
	"sync/atomic"
)

//go:embed data/rule_catalog.json
var catalogJSON []byte

type CatalogData struct {
	Reference Reference              `json:"reference"`
	Kinds     map[string]KindCatalog `json:"kinds"`
}

type Reference struct {
	RuleStarts     []string           `json:"ruleStarts"`
	RuleActions    []SystemAction     `json:"ruleActions"`
	RuleConditions []ConditionCatalog `json:"ruleConditions"`
	RuleControls   []ControlCatalog   `json:"ruleControls"`
	RuleChecks     []CheckCatalog     `json:"ruleChecks"`
	RuleTargets    TargetCatalog      `json:"ruleTargets"`
	RuleFeatures   []string           `json:"ruleFeatures"`
	TemplateVars   []TemplateVariable `json:"templateVars"`
}

type SystemAction struct {
	Source string           `json:"source"`
	Action string           `json:"action"`
	Fields []map[string]any `json:"fields"`
}

type ConditionCatalog struct {
	Kind       string   `json:"kind"`
	Implements []string `json:"implements,omitempty"`
	Target     bool     `json:"target,omitempty"`
}

type ControlCatalog struct {
	Control  string   `json:"control"`
	Branches []string `json:"branches"`
}

type CheckCatalog struct {
	What       string   `json:"what"`
	Implements []string `json:"implements,omitempty"`
	Depth      bool     `json:"depth,omitempty"`
}

type TargetCatalog struct {
	Areas       []string          `json:"areas"`
	FromEvent   bool              `json:"fromEvent"`
	AreaRight   map[string]string `json:"areaRight,omitempty"`
	AreaLayouts map[string]string `json:"areaLayouts,omitempty"`
}

type TemplateVariable struct {
	Name   string   `json:"name"`
	Label  Text     `json:"label"`
	Events []string `json:"events,omitempty"`
	Kinds  []string `json:"kinds,omitempty"`
	Format bool     `json:"format,omitempty"`
	Source string   `json:"source,omitempty"`
}

type Text struct {
	Key  string `json:"key"`
	Text string `json:"text"`
	Lang string `json:"lang"`
}

type KindCatalog struct {
	Events      []string `json:"events"`
	RuleActions []string `json:"ruleActions"`
}

// override — справочник набора стенда после /test/reset с fixturePatch (SetOverride); nil — встроенный.
var override atomic.Pointer[[]byte]

// Catalog возвращает независимую копию справочника среза: подменённого сбросом стенда, если он есть.
func Catalog() CatalogData {
	raw := catalogJSON
	if patched := override.Load(); patched != nil {
		raw = *patched
	}
	var catalog CatalogData
	if err := json.Unmarshal(raw, &catalog); err != nil {
		panic(err)
	}
	return catalog
}

// Builtin — встроенный справочник среза без подмены.
func Builtin() CatalogData {
	var catalog CatalogData
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog
}

// SetOverride подменяет справочник процесса; nil возвращает встроенный. Подмену держит SharedKV
// (internal/rules, CatalogKey), каждый запрос правил сверяет её заново: экземпляров может быть два.
func SetOverride(catalog *CatalogData) {
	if catalog == nil {
		override.Store(nil)
		return
	}
	raw, err := json.Marshal(catalog)
	if err != nil {
		panic(err)
	}
	override.Store(&raw)
}

// Restrict сужает справочник base по fixturePatch набора (ADR-023; C/tests/api-automation.js:28-32).
// Снимается только то, что patch убрал из набора fixture: событие или действие вида (kinds[].events,
// kinds[].actions) и элемент reference.rule*, которые есть в наборе и которых нет в patch. Добавить
// своё исполнение patch не может: у NGP его нет (П-33-3). nil — patch справочник правил не трогает.
func Restrict(base CatalogData, fixture, patch json.RawMessage) (*CatalogData, error) {
	if len(patch) == 0 {
		return nil, nil
	}
	type document struct {
		Kinds     []map[string]json.RawMessage `json:"kinds"`
		Reference map[string]json.RawMessage   `json:"reference"`
	}
	var doc, set0 document
	if err := json.Unmarshal(patch, &doc); err != nil {
		return nil, err
	}
	if len(fixture) > 0 {
		if err := json.Unmarshal(fixture, &set0); err != nil {
			return nil, err
		}
	}
	out := base
	out.Kinds = map[string]KindCatalog{}
	for name, kind := range base.Kinds {
		out.Kinds[name] = KindCatalog{Events: append([]string(nil), kind.Events...), RuleActions: append([]string(nil), kind.RuleActions...)}
	}
	fixtureKinds := map[string]map[string]json.RawMessage{}
	for _, kind := range set0.Kinds {
		fixtureKinds[kindID(kind)] = kind
	}
	changed := false
	for _, kind := range doc.Kinds {
		id := normalizeKind(kindID(kind))
		current, ok := out.Kinds[id]
		if !ok {
			continue
		}
		before := fixtureKinds[kindID(kind)]
		if raw, ok := kind["actions"]; ok {
			current.RuleActions = drop(current.RuleActions, removed(idsOf(before["actions"], "id"), idsOf(raw, "id")))
		}
		if raw, ok := kind["events"]; ok {
			current.Events = drop(current.Events, removed(idsOf(before["events"], "id"), idsOf(raw, "id")))
		}
		out.Kinds[id] = current
		changed = true
	}
	ref, ref0 := doc.Reference, set0.Reference
	gone := func(key, field string) (map[string]bool, bool) {
		raw, ok := ref[key]
		if !ok {
			return nil, false
		}
		changed = true
		if field == "" {
			return set(removed(stringsOfRaw(ref0[key]), stringsOfRaw(raw))), true
		}
		return set(removed(idsOf(ref0[key], field), idsOf(raw, field))), true
	}
	if names, ok := gone("ruleStarts", ""); ok {
		out.Reference.RuleStarts = filter(base.Reference.RuleStarts, func(v string) bool { return !names[v] })
	}
	if names, ok := gone("ruleActions", "action"); ok {
		out.Reference.RuleActions = filter(base.Reference.RuleActions, func(a SystemAction) bool { return !names[a.Action] })
	}
	if names, ok := gone("ruleConditions", "kind"); ok {
		out.Reference.RuleConditions = filter(base.Reference.RuleConditions, func(c ConditionCatalog) bool { return !names[c.Kind] })
	}
	if names, ok := gone("ruleControls", "control"); ok {
		out.Reference.RuleControls = filter(base.Reference.RuleControls, func(c ControlCatalog) bool { return !names[c.Control] })
	}
	if names, ok := gone("ruleChecks", "what"); ok {
		out.Reference.RuleChecks = filter(base.Reference.RuleChecks, func(c CheckCatalog) bool { return !names[c.What] })
	}
	if names, ok := gone("ruleFeatures", ""); ok {
		out.Reference.RuleFeatures = filter(base.Reference.RuleFeatures, func(v string) bool { return !names[v] })
	}
	if names, ok := gone("templateVars", "name"); ok {
		out.Reference.TemplateVars = filter(base.Reference.TemplateVars, func(v TemplateVariable) bool { return !names[v.Name] })
	}
	if raw, ok := ref["ruleTargets"]; ok {
		var targets, targets0 struct {
			Areas     *[]string `json:"areas"`
			FromEvent *bool     `json:"fromEvent"`
		}
		if json.Unmarshal(raw, &targets) == nil {
			_ = json.Unmarshal(ref0["ruleTargets"], &targets0)
			if targets.Areas != nil {
				var areas0 []string
				if targets0.Areas != nil {
					areas0 = *targets0.Areas
				}
				names := set(removed(areas0, *targets.Areas))
				out.Reference.RuleTargets.Areas = filter(base.Reference.RuleTargets.Areas, func(v string) bool { return !names[v] })
			}
			if targets.FromEvent != nil && !*targets.FromEvent {
				out.Reference.RuleTargets.FromEvent = false
			}
			changed = true
		}
	}
	if !changed {
		return nil, nil
	}
	return &out, nil
}

func kindID(kind map[string]json.RawMessage) string {
	var id string
	if json.Unmarshal(kind["kind"], &id) == nil && id != "" {
		return id
	}
	_ = json.Unmarshal(kind["id"], &id)
	return id
}

// removed — элементы before, которых нет в after.
func removed(before, after []string) []string {
	keep := set(after)
	var out []string
	for _, value := range before {
		if !keep[value] {
			out = append(out, value)
		}
	}
	return out
}

func drop(values, gone []string) []string {
	names := set(gone)
	return filter(values, func(v string) bool { return !names[v] })
}

func idsOf(raw json.RawMessage, field string) []string {
	var rows []map[string]any
	if json.Unmarshal(raw, &rows) != nil {
		return nil
	}
	var out []string
	for _, row := range rows {
		if value, ok := row[field].(string); ok {
			out = append(out, value)
		}
	}
	return out
}

func stringsOfRaw(raw json.RawMessage) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}

func set(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func filter[T any](values []T, ok func(T) bool) []T {
	out := []T{}
	for _, value := range values {
		if ok(value) {
			out = append(out, value)
		}
	}
	return out
}
