package rulecomp_test

import (
	"testing"

	"configurator-backend/internal/rulecomp"
)

// Т7 плана смены пина 94a5291a (docs/plans/пин-94a5291a.md, раздел 6.2): диапазон, «вне диапазона» и «содержит»
// в match включённого правила — только по признаку reference.ruleFeatures; без признака — 422 NOT_SUPPORTED,
// rule.featureNotDeclared, как undeclared → eventBad встроенного сервера (../consolem/api/rule-engine.js:722-730).
// Срез бакенда объявляет только whenAny (internal/rulecomp/data/rule_catalog.json:23).

func matchRule(match map[string]any) rulecomp.Content {
	c := eventContent("plate.recognized", target(cameraID))
	c["triggers"].([]any)[0].(map[string]any)["match"] = match
	return c
}

func waitEventRule(match map[string]any) rulecomp.Content {
	event := trigger("motion", target(cameraID))
	event["match"] = match
	c := content()
	c["steps"] = append([]any{map[string]any{"control": "waitEvent", "event": event, "sec": 5, "yes": []any{}, "no": []any{}}}, c["steps"].([]any)...)
	return c
}

func requireFeature(t *testing.T, issues []rulecomp.Issue, field, feature string) {
	t.Helper()
	for _, issue := range issues {
		if issue.Code == "NOT_SUPPORTED" && issue.Field == field && issueCode(issue) == "rule.featureNotDeclared" && issueParams(issue)["feature"] == feature {
			return
		}
	}
	t.Fatalf("ошибки = %+v, нужна NOT_SUPPORTED %s rule.featureNotDeclared feature=%s", issues, field, feature)
}

func noFeatureIssue(t *testing.T, issues []rulecomp.Issue) {
	t.Helper()
	for _, issue := range issues {
		if issueCode(issue) == "rule.featureNotDeclared" {
			t.Fatalf("лишний отказ по признаку: %+v", issue)
		}
	}
}

func TestMatchFeaturesNotDeclared(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera"}}
	for _, test := range []struct {
		name, feature string
		value         any
	}{
		{name: "диапазон", feature: "matchRange", value: map[string]any{"min": 80, "max": 95}},
		{name: "одна граница", feature: "matchRange", value: map[string]any{"max": 95}},
		{name: "outside: false — обычный диапазон", feature: "matchRange", value: map[string]any{"min": 20, "max": 80, "outside": false}},
		// Без matchRange первым называется он, как в eventBad встроенного сервера; отказ по matchOutside виден,
		// только когда matchRange объявлен — в срезе его нет.
		{name: "вне диапазона", feature: "matchRange", value: map[string]any{"min": 20, "max": 80, "outside": true}},
		{name: "содержит", feature: "matchText", value: map[string]any{"contains": []any{"отмена", "скидка"}}},
		{name: "содержит строкой 0.73.0", feature: "matchText", value: map[string]any{"contains": "{отмена}"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			issues := rulecomp.Check(matchRule(map[string]any{"confidence": test.value}), true, idx)
			requireFeature(t, issues, "triggers", test.feature)
		})
	}
}

func TestMatchFeatureOutsideFalseNeedsOnlyRange(t *testing.T) {
	issues := rulecomp.Check(matchRule(map[string]any{"confidence": map[string]any{"min": 20, "max": 80, "outside": false}}), true, newFakeIndex())
	for _, issue := range issues {
		if issueParams(issue)["feature"] == "matchOutside" {
			t.Fatalf("outside: false требует matchOutside: %+v", issue)
		}
	}
}

func TestMatchFeatureWaitEventFieldIsSteps(t *testing.T) {
	issues := rulecomp.Check(waitEventRule(map[string]any{"text": map[string]any{"contains": []any{"отмена"}}}), true, newFakeIndex())
	requireFeature(t, issues, "steps", "matchText")
}

func TestMatchFeaturesSkipped(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera"}}
	t.Run("выключенное правило", func(t *testing.T) {
		noFeatureIssue(t, rulecomp.Check(matchRule(map[string]any{"confidence": map[string]any{"min": 80}}), false, idx))
	})
	t.Run("равенство строке и числу", func(t *testing.T) {
		noFeatureIssue(t, rulecomp.Check(matchRule(map[string]any{"plate": "A001AA", "pass": 3}), true, idx))
	})
	t.Run("детектор", func(t *testing.T) {
		noFeatureIssue(t, rulecomp.Check(matchRule(map[string]any{"detector": "detector"}), true, idx))
	})
}

// Выключенное правило хранится целиком, и сборка фильтров NGP не должна превращать «содержит» и «вне диапазона»
// в диапазон: {contains} давал [0, 0], outside: true — диапазон «внутри».
func TestDisabledMatchFiltersKeepOnlyPlainRange(t *testing.T) {
	idx := newFakeIndex()
	idx.detectors[cameraID] = []rulecomp.Detector{{UID: "detector", AccessPoint: "det/camera"}}
	c := matchRule(map[string]any{
		"confidence": map[string]any{"min": 80, "max": 95},
		"text":       map[string]any{"contains": []any{"отмена"}},
		"speed":      map[string]any{"min": 20, "max": 80, "outside": true},
	})
	c["enabled"] = false
	m := compile(t, c, idx)
	details := m.Conditions[0].GetDetector().Details
	if len(details) != 1 || details[0].GetKey() != "confidence" || details[0].GetRangeValue().GetUpper() != 95 {
		t.Fatalf("details = %+v", details)
	}
}
