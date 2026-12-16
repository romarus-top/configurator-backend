package rules_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
)

// Т7 смены пина 0.90.0: reference.ruleFields — свойства правила, которые бакенд исполняет. Вне списка
// значение «нет» принимается, другое — 422 NOT_SUPPORTED с field (../consolem/api/openapi.json:12304-12309).
func TestRuleFieldsNotDeclared(t *testing.T) {
	e := newRuleEnv(t)
	labels := ruleContent(false)
	labels["labels"] = []any{"x"}
	_, err := e.service.Create(context.Background(), testSession(), labels, e.idx)
	wantNotSupportedField(t, err, "labels")
	empty := ruleContent(false)
	empty["labels"] = []any{}
	empty["operatorMenu"] = true
	e.create(t, empty)
	r := e.create(t, ruleContent(false))

	catalog := rulecomp.Builtin()
	catalog.Reference.RuleFields = []string{}
	rulecomp.SetOverride(&catalog)
	t.Cleanup(func() { rulecomp.SetOverride(nil) })
	menu := ruleContent(false)
	menu["operatorMenu"] = true
	_, err = e.service.Create(context.Background(), testSession(), menu, e.idx)
	wantNotSupportedField(t, err, "operatorMenu")
	result, err := e.service.Update(context.Background(), testSession(), rules.UpdateRequest{
		IdempotencyKey: "update-menu-1",
		Items:          []rules.UpdateItem{{RuleID: r["id"].(string), Version: r["version"].(string), Set: map[string]any{"mute": nil, "logOnly": false}}},
	}, e.idx)
	if err != nil || len(result.Done) != 1 {
		t.Fatalf("значение «нет» вне списка: %+v, %v", result, err)
	}
}

func wantNotSupportedField(t *testing.T, err error, field string) {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != field {
		t.Fatalf("err=%v, ожидали 422 NOT_SUPPORTED, field %s", err, field)
	}
}
