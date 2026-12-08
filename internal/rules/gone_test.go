package rules_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"configurator-backend/internal/rules"
)

func TestGoneRewritesRuleAndHistory(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(true))
	id := r["id"].(string)
	content := ruleContent(true)
	content["name"] = "Вторая версия"
	if _, err := e.service.Put(context.Background(), testSession(), id, r["version"].(string), content, nil, e.idx); err != nil {
		t.Fatal(err)
	}
	before, _ := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err := e.service.Gone(context.Background(), map[string]string{testCameraID: "Камера"}, e.idx); err != nil {
		t.Fatal(err)
	}
	got, err := e.service.Get(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	target := got["steps"].([]any)[0].(map[string]any)["target"].(map[string]any)
	if len(target["include"].([]any)) != 0 || !reflect.DeepEqual(target["gone"], []any{"Камера"}) {
		t.Fatalf("цель после каскада: %v", target)
	}
	if got["version"] == before["version"] {
		t.Fatal("версия правила не поднялась")
	}
	status, _ := got["status"].(*rules.RuleStatus)
	if status == nil || status.State != "unfit" || status.Reason != "rule.targetGone" {
		t.Fatalf("status=%+v, ожидали unfit rule.targetGone", status)
	}
	if e.fake.macros[id].GetMode().GetEnabled() {
		t.Fatal("макрос негодного правила остался включённым")
	}
	versions, err := e.service.Versions(context.Background(), testSession(), id, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(versions)
	if len(versions) != 2 || strings.Contains(string(raw), testCameraID) {
		t.Fatalf("история не поправлена: %s", raw)
	}
}

func TestGoneUntouchedRuleKeepsVersion(t *testing.T) {
	e := newRuleEnv(t)
	r := e.create(t, ruleContent(false))
	if err := e.service.Gone(context.Background(), map[string]string{"30000001-0000-4000-8000-000000000099": "Другая"}, e.idx); err != nil {
		t.Fatal(err)
	}
	got, _ := e.service.Get(context.Background(), testSession(), r["id"].(string), e.idx)
	if got["version"] != r["version"] {
		t.Fatal("каскад тронул правило без удалённого объекта")
	}
}
