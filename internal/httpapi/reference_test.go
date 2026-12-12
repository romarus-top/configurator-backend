package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"configurator-backend/api"
	"configurator-backend/internal/caps"
	"configurator-backend/internal/rulecomp"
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

func TestReferenceDeclaredOperations(t *testing.T) {
	m := getReferenceBody(t)
	var c struct {
		Operations []string        `json:"operations"`
		Features   json.RawMessage `json:"features"`
	}
	if err := json.Unmarshal(m["capabilities"], &c); err != nil {
		t.Fatal(err)
	}
	want := []string{"getMe", "getReference", "stream", "putStreamWatch", "getTreeChildren", "getTreePaths", "listUnits", "getUnit", "listKinds", "getKind", "getUnitSchema", "patchUnit", "listOperations", "createOperation", "getOperation", "cancelOperation", "retryFailedOperation", "revertOperation", "redoOperation", "createUnits", "deleteUnit", "deleteObjects", "getCreatable", "validateUnits", "moveUnit", "runUnitAction", "runKindAction", "getUnitTimeline", "getUnitRecordingDays", "listUnitBookmarks", "createUnitBookmark", "fetchUnitArchive", "putUnitPtz", "deleteUnitPtz", "putUnitPreset", "deleteUnitPreset", "listUnitPosRaw", "listLicenses", "getExportGrant", "getExportReference", "checkExport", "listExports", "createExport", "getExport", "deleteExport", "cancelExport", "retryExport", "getExportFileLink", "getDiscovery", "startDiscovery", "stopDiscovery", "getAccess", "listAccessUsers", "listAccessHistory", "listAccessCellHistory", "listRoleObjects", "applyAccess", "getAccessPolicy", "patchAccessPolicy", "unlockAccessUser"}
	want = append(want, "listRules", "getRule", "listRuleVersions", "createRule", "putRule", "updateRules", "reorderRules", "runRule")
	want = append(want, "listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule",
		"getModes", "putModes", "getModeCurrent", "setModeCurrent", "listJournal", "listJournalKinds", "exportJournal")
	if !reflect.DeepEqual(c.Operations, want) {
		t.Errorf("operations = %v, ожидали %v", c.Operations, want)
	}
	if string(c.Features) != `["exportVideo","exportFrame","exportLiveFrame","exportMultiCamera","exportSingleFile","exportPassword"]` {
		t.Errorf("features = %s, ожидали шесть возможностей выгрузки", c.Features)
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
	// Контракт 0.35.0: ключи механизма без необязательного ruleCrossDomainActions
	if len(s.Required) != 9 {
		t.Fatalf("required = %d полей, ожидали 9", len(s.Required))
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

func TestReferenceSectionsObjectsExportAndJournal(t *testing.T) {
	m := getReferenceBody(t)
	var c struct {
		Sections []struct {
			ID string `json:"id"`
		} `json:"sections"`
	}
	if err := json.Unmarshal(m["capabilities"], &c); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range c.Sections {
		got = append(got, s.ID)
	}
	// Объявлены операции разделов «Объекты», «Автоматизация», «Права», «Выгрузка» и «Журнал».
	if want := []string{"objects", "automation", "access", "vms.export", "journal"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sections = %v, ожидали %v", got, want)
	}
}

// X23 (план 3.3, раздел 2.3): GET /reference отдаёт справочник правил среза rulecomp, а не набора.
func TestReferenceRuleCatalogIsSlice(t *testing.T) {
	m := getReferenceBody(t)
	for key, want := range map[string]any{
		"ruleStarts":   []any{"event", "schedule", "manual"},
		"ruleFeatures": []any{"whenAny"},
	} {
		var got any
		if err := json.Unmarshal(m[key], &got); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v; ожидалось %v", key, got, want)
		}
	}
	var targets struct {
		Areas []string `json:"areas"`
	}
	if err := json.Unmarshal(m["ruleTargets"], &targets); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(targets.Areas, []string{"folder", "domain"}) {
		t.Errorf("ruleTargets.areas = %v; server не объявляем (план 3.3, раздел 2.3)", targets.Areas)
	}
}

// Справочник правил в GET /reference — текущий, с подменой сброса стенда (fixturePatch, ADR-023),
// а не собранный при старте: иначе проверка правил и объявленное расходятся (Р10, api-automation.js:883).
func TestReferenceShowsRuleCatalogOverride(t *testing.T) {
	table, err := caps.Load(api.OpenAPI)
	if err != nil {
		t.Fatal(err)
	}
	h := New(Deps{Caps: table, Sessions: stubSessions{}})
	catalog := rulecomp.Builtin()
	catalog.Reference.RuleChecks = append(catalog.Reference.RuleChecks, rulecomp.CheckCatalog{What: "online"})
	rulecomp.SetOverride(&catalog)
	t.Cleanup(func() { rulecomp.SetOverride(nil) })
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/reference", nil))
	var m map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	var checks []rulecomp.CheckCatalog
	if err := json.Unmarshal(m["ruleChecks"], &checks); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(checks, func(c rulecomp.CheckCatalog) bool { return c.What == "online" }) {
		t.Fatalf("ruleChecks без подмены: %s", m["ruleChecks"])
	}
}

func TestReferenceHasRuleStoredOnly(t *testing.T) {
	m := getReferenceBody(t)
	var storedOnly []string
	if err := json.Unmarshal(m["ruleStoredOnly"], &storedOnly); err != nil {
		t.Fatalf("ruleStoredOnly (%s): %v", m["ruleStoredOnly"], err)
	}
	want := []string{"ratePerMinute", "repeat"}
	if !reflect.DeepEqual(storedOnly, want) {
		t.Fatalf("ruleStoredOnly = %v, ожидали %v", storedOnly, want)
	}
	restricted, err := rulecomp.Restrict(rulecomp.Builtin(), json.RawMessage(`{"reference":{"ruleFeatures":["whenAny"]}}`), json.RawMessage(`{"reference":{"ruleFeatures":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(restricted.Reference.RuleStoredOnly, want) {
		t.Fatalf("после Restrict ruleStoredOnly = %v, ожидали %v", restricted.Reference.RuleStoredOnly, want)
	}
}
