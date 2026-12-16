package caps

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"configurator-backend/internal/rulecomp"
)

//go:embed reference.json
var referenceJSON []byte

// sectionNeeds — операции, без которых раздел приложения объявлять нельзя
// (описание Capabilities.sections в контракте 0.35.0). Раздел с несколькими
// наборами объявляется, если выполнен хотя бы один набор.
var sectionNeeds = map[string][][]string{
	"objects":    {{"listKinds", "listUnits", "getTreeChildren"}},
	"automation": {{"listRules"}},
	"access":     {{"getAccess"}},
	"settings":   {{"getSettings"}},
	"journal":    {{"listJournal"}},
	// Раздел выгрузки консоль показывает при createExport или listExports (index.html, appOn).
	"vms.export": {{"createExport"}, {"listExports"}},
}

// Sections — разделы набора, операции которых бакенд объявил; порядок — порядок набора.
// Незнакомый код без строки в sectionNeeds не объявляется: проверить его операции нечем.
func Sections(all []json.RawMessage, declared []string) ([]json.RawMessage, error) {
	have := make(map[string]bool, len(declared))
	for _, op := range declared {
		have[op] = true
	}
	out := []json.RawMessage{}
	for _, raw := range all {
		var s struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("разбор раздела: %w", err)
		}
		for _, set := range sectionNeeds[s.ID] {
			ok := true
			for _, op := range set {
				ok = ok && have[op]
			}
			if ok {
				out = append(out, raw)
				break
			}
		}
	}
	return out, nil
}

// Reference возвращает JSON раздела reference набора one-domain, где
// capabilities заменён на объявленный набор: операции Declared, без
// необязательных возможностей, разделы — те, чьи операции объявлены.
func Reference() ([]byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(referenceJSON, &m); err != nil {
		return nil, fmt.Errorf("разбор reference.json: %w", err)
	}
	var fixture struct {
		Sections []json.RawMessage `json:"sections"`
	}
	if err := json.Unmarshal(m["capabilities"], &fixture); err != nil {
		return nil, fmt.Errorf("разбор capabilities reference.json: %w", err)
	}
	sections, err := Sections(fixture.Sections, Declared)
	if err != nil {
		return nil, err
	}
	c, err := json.Marshal(struct {
		Operations []string          `json:"operations"`
		Features   []string          `json:"features"`
		Sections   []json.RawMessage `json:"sections"`
	}{Operations: Declared, Features: Features, Sections: sections})
	if err != nil {
		return nil, err
	}
	m["capabilities"] = c
	var accessSection map[string]json.RawMessage
	if err := json.Unmarshal(m["access"], &accessSection); err != nil {
		return nil, fmt.Errorf("разбор access reference.json: %w", err)
	}
	if accessSection["policyFields"], err = json.Marshal(PolicyFields); err != nil {
		return nil, err
	}
	if m["access"], err = json.Marshal(accessSection); err != nil {
		return nil, err
	}
	if err := PutRuleCatalog(m); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// PolicyFields — reference.access.policyFields (контракт 0.90.0, ../consolem/api/openapi.json:12127-12133):
// поля политики, которые исполняет NGP (И1 смены пина, «Списки Т7»). pwdHistory сюда не входит: при
// отказе NGP бакенд не даёт 422 PASSWORD_POLICY с reason history; singleLogon — NGP отклоняет новый вход,
// а не закрывает прежний; rememberMe и twoFactor не исполняются; требования к логину не поддержаны.
var PolicyFields = []string{"pwdMinLength", "pwdComplexity", "pwdage", "lockAfterFails", "lockMinutes", "clientIpAllow"}

// ruleKeys — ключи Reference, которые задаёт справочник правил среза (план 3.3, раздел 2.3, X23).
var ruleKeys = []string{"ruleStarts", "ruleActions", "ruleConditions", "ruleControls", "ruleChecks",
	"ruleTargets", "ruleFeatures", "ruleStoredOnly", "ruleFields", "templateVars"}

// PutRuleCatalog заменяет справочник правил набора справочником rulecomp: тот же справочник
// проверяет правило (rulecomp.Check), поэтому объявленное и принимаемое не расходятся. Справочник
// меняет сброс стенда (fixturePatch, ADR-023), поэтому GET /reference ставит его на каждый запрос.
func PutRuleCatalog(m map[string]json.RawMessage) error {
	raw, err := json.Marshal(rulecomp.Catalog().Reference)
	if err != nil {
		return fmt.Errorf("справочник правил: %w", err)
	}
	var rules map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rules); err != nil {
		return fmt.Errorf("справочник правил: %w", err)
	}
	for _, key := range ruleKeys {
		value, ok := rules[key]
		if !ok {
			return fmt.Errorf("в справочнике правил нет %s", key)
		}
		m[key] = value
	}
	return nil
}

// WatchMax возвращает limits.watchMax встроенного reference.
func WatchMax() (int, error) {
	var r struct {
		Limits struct {
			WatchMax int `json:"watchMax"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(referenceJSON, &r); err != nil {
		return 0, fmt.Errorf("разбор reference.json: %w", err)
	}
	if r.Limits.WatchMax <= 0 {
		return 0, fmt.Errorf("в reference.json нет limits.watchMax")
	}
	return r.Limits.WatchMax, nil
}
