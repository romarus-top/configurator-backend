package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/romarus-top/configurator-backend/api"
	"github.com/romarus-top/configurator-backend/internal/caps"
)

func getReferenceBody(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	table, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	New(Deps{Caps: table, Sessions: stubSessions{}}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reference", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("статус = %d, ожидали 200: %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestReferenceDeclares27(t *testing.T) {
	m := getReferenceBody(t)
	var c struct {
		Operations []string        `json:"operations"`
		Features   json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(m["capabilities"], &c); err != nil {
		t.Fatal(err)
	}
	want := []string{"getMe", "getReference", "stream", "putStreamWatch", "getTreeChildren", "getTreePaths", "listUnits", "getUnit", "listKinds", "getKind", "getUnitSchema", "patchUnit", "listOperations", "createOperation", "getOperation", "cancelOperation", "retryFailedOperation", "revertOperation", "redoOperation", "createUnits", "deleteUnit", "deleteObjects", "getCreatable", "validateUnits", "moveUnit", "runUnitAction", "runKindAction"}
	if !reflect.DeepEqual(c.Operations, want) {
		t.Errorf("operations = %v, ожидали %v", c.Operations, want)
	}
	if string(c.Features) != "[]" {
		t.Errorf("features = %s, ожидали []", c.Features)
	}
}

func TestReferenceHasRequiredFields(t *testing.T) {
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required             []string                   `json:"required"`
				Properties           map[string]json.RawMessage `json:"properties"`
				AdditionalProperties *bool                      `json:"additionalProperties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(api.OpenAPI, &doc); err != nil {
		t.Fatal(err)
	}
	s := doc.Components.Schemas["Reference"]
	if len(s.Required) != 15 {
		t.Fatalf("required = %d полей, ожидали 15", len(s.Required))
	}
	m := getReferenceBody(t)
	for _, f := range s.Required {
		if _, ok := m[f]; !ok {
			t.Errorf("в ответе нет обязательного поля %q", f)
		}
	}
	if s.AdditionalProperties == nil || *s.AdditionalProperties {
		t.Fatal("ожидали additionalProperties: false")
	}
	for k := range m {
		if _, ok := s.Properties[k]; !ok {
			t.Errorf("лишний ключ %q вне properties", k)
		}
	}
}

func TestReferenceRecordModes(t *testing.T) {
	m := getReferenceBody(t)
	var got []string
	if err := json.Unmarshal(m["recordModes"], &got); err != nil {
		t.Fatal(err)
	}
	want := []string{"none", "always", "motion", "sched", "replica", "backup"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("recordModes = %v, ожидали %v", got, want)
	}
}
