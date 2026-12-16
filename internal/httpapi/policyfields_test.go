package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// declaredPolicyFields — reference.access.policyFields бакенда (Т7 смены пина 0.90.0, И1 «Списки Т7»).
var declaredPolicyFields = []string{"pwdMinLength", "pwdComplexity", "pwdage", "lockAfterFails", "lockMinutes", "clientIpAllow"}

func TestReferenceDeclaresRuleAndPolicyFields(t *testing.T) {
	m := getReferenceBody(t)
	var ruleFields []string
	if err := json.Unmarshal(m["ruleFields"], &ruleFields); err != nil || !slices.Equal(ruleFields, []string{"operatorMenu"}) {
		t.Fatalf("ruleFields = %s", m["ruleFields"])
	}
	var section struct {
		PolicyFields []string `json:"policyFields"`
	}
	if err := json.Unmarshal(m["access"], &section); err != nil || !slices.Equal(section.PolicyFields, declaredPolicyFields) {
		t.Fatalf("access.policyFields = %v (%v)", section.PolicyFields, err)
	}
}

func (e accessWriteEnv) policyFields(t *testing.T) []string {
	t.Helper()
	var ref struct {
		Access struct {
			PolicyFields []string `json:"policyFields"`
		} `json:"access"`
	}
	if rec := e.call(http.MethodGet, "/reference", "", nil); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &ref) != nil {
		t.Fatalf("GET /reference: %d %s", rec.Code, rec.Body)
	}
	return ref.Access.PolicyFields
}

func wantPolicyNotSupported(t *testing.T, rec interface {
	Result() *http.Response
}, body, field string) {
	t.Helper()
	var p struct {
		Code  string `json:"code"`
		Field string `json:"field"`
	}
	if rec.Result().StatusCode != http.StatusUnprocessableEntity || json.Unmarshal([]byte(body), &p) != nil || p.Code != "NOT_SUPPORTED" || p.Field != field {
		t.Fatalf("ожидали 422 NOT_SUPPORTED, field %s: %d %s", field, rec.Result().StatusCode, body)
	}
}

// TestPolicyFieldsDefault: без подмены объявлены шесть полей; поле вне списка с новым значением —
// 422 NOT_SUPPORTED после проверки версии, прежнее значение принимается.
func TestPolicyFieldsDefault(t *testing.T) {
	e := newAccessWriteEnv(t)
	if got := e.policyFields(t); !slices.Equal(got, declaredPolicyFields) {
		t.Fatalf("policyFields = %v", got)
	}
	var cur map[string]any
	rec := e.call(http.MethodGet, "/access/policy", "", nil)
	if json.Unmarshal(rec.Body.Bytes(), &cur) != nil {
		t.Fatal(rec.Body)
	}
	v1 := cur["version"].(string)
	ifMatch := map[string]string{"If-Match": `"` + v1 + `"`}
	for body, field := range map[string]string{`{"twoFactor":"admins"}`: "twoFactor", `{"pwdHistory":3}`: "pwdHistory", `{"singleLogon":true}`: "singleLogon"} {
		rec := e.call(http.MethodPatch, "/access/policy", body, ifMatch)
		wantPolicyNotSupported(t, rec, rec.Body.String(), field)
	}
	if rec := e.call(http.MethodPatch, "/access/policy", `{"singleLogon":true}`, map[string]string{"If-Match": `"stale"`}); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("старая версия: сначала 412, потом поля: %d %s", rec.Code, rec.Body)
	}
	same, _ := json.Marshal(map[string]any{"pwdHistory": cur["pwdHistory"], "singleLogon": cur["singleLogon"], "rememberMe": cur["rememberMe"], "twoFactor": "off", "lockAfterFails": 7})
	if rec := e.call(http.MethodPatch, "/access/policy", string(same), ifMatch); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lockAfterFails":7`) {
		t.Fatalf("прежние значения и объявленное поле: %d %s", rec.Code, rec.Body)
	}
}

// TestPolicyFieldsFixturePatch: сброс с reference.access.policyFields сужает список (C/tests/api-access.js:768-776).
func TestPolicyFieldsFixturePatch(t *testing.T) {
	e := newAccessWriteEnvFixture(t, `{"reference":{"access":{"policyFields":["pwdMinLength"]}}}`)
	if got := e.policyFields(t); !slices.Equal(got, []string{"pwdMinLength"}) {
		t.Fatalf("policyFields = %v", got)
	}
	v1 := e.version(t, "/access/policy")
	rec := e.call(http.MethodPatch, "/access/policy", `{"lockAfterFails":999}`, map[string]string{"If-Match": `"` + v1 + `"`})
	wantPolicyNotSupported(t, rec, rec.Body.String(), "lockAfterFails")
	if rec := e.call(http.MethodPatch, "/access/policy", `{"pwdMinLength":12}`, map[string]string{"If-Match": `"` + v1 + `"`}); rec.Code != http.StatusOK {
		t.Fatalf("объявленное поле: %d %s", rec.Code, rec.Body)
	}
}
