// Пакет rulecomp проверяет правила среза 3.3 и переводит их в макросы NGP.
package rulecomp

import (
	_ "embed"
	"encoding/json"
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

// Catalog возвращает независимую копию единственного справочника среза.
func Catalog() CatalogData {
	var catalog CatalogData
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog
}
