package problem_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/romarus-top/configurator-backend/api"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

func TestProblemContentType(t *testing.T) {
	rec := httptest.NewRecorder()
	p := problem.New(404, problem.CodeNoRoute, "нет такой операции")
	p.Field = "/kind"
	problem.Write(rec, p)

	if rec.Code != 404 {
		t.Errorf("статус = %d, ожидали 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["Status"]; ok {
		t.Error("в теле есть поле Status")
	}
	if _, ok := m["status"]; ok {
		t.Error("в теле есть поле status")
	}
	if m["code"] != "NO_ROUTE" || m["message"] != "нет такой операции" || m["field"] != "/kind" {
		t.Errorf("тело = %v", m)
	}
	if _, ok := m["params"]; ok {
		t.Error("пустой params должен быть опущен")
	}
}

func TestProblemCodesExistInContract(t *testing.T) {
	var spec struct {
		Components struct {
			Schemas struct {
				ProblemCode struct {
					Enum []string `json:"enum"`
				}
			}
		}
	}
	if err := json.Unmarshal(api.OpenAPI, &spec); err != nil {
		t.Fatal(err)
	}
	in := map[string]bool{}
	for _, c := range spec.Components.Schemas.ProblemCode.Enum {
		in[c] = true
	}
	codes := []string{
		problem.CodeNoRoute, problem.CodeNotFound, problem.CodeTestSupportOff,
		problem.CodeUnauthorized, problem.CodePermissionDenied, problem.CodeValidationFailed,
		problem.CodeUpstreamUnavailable, problem.CodeNotSupported,
	}
	for _, c := range codes {
		if !in[c] {
			t.Errorf("кода %q нет в ProblemCode контракта", c)
		}
	}
}
