package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/kinds"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/rules"
)

func TestRulesHTTP(t *testing.T) {
	var f restartableFake
	f.start(t)
	t.Cleanup(func() { stopTreeFake(t, &f) })
	conn := f.conn(t)
	system := NewSystemLogin(conn, "root", devPassword, time.Now)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	service := rules.New(conn, conn, SystemDo(system))
	idx := handlerTestIndex(t)
	source := staticIndexSource{idx: idx}
	records := oprec.New()
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source, stepper.Sessions, stepper.Records = source, sessions, records
	runner := &oprun.Runner{Instance: "test", Sessions: sessions, KV: conn, Conn: conn, Records: records, Stepper: stepper}
	operations := &OperationService{Records: records, Runner: runner, KV: conn, Source: source, Stepper: stepper, Catalog: kinds.Default(), Rules: service}
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, System: system,
		IndexSource: source, Rules: service, Operations: operations,
	})
	call := func(method, path string, body any, etag string) *httptest.ResponseRecorder {
		var raw string
		if body != nil {
			encoded, _ := json.Marshal(body)
			raw = string(encoded)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(raw))
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	reference := call(http.MethodGet, "/reference", nil, "")
	if reference.Code != http.StatusOK {
		t.Fatalf("reference: %d %s", reference.Code, reference.Body)
	}
	var caps struct {
		Capabilities struct {
			Operations []string `json:"operations"`
			Sections   []struct {
				ID string `json:"id"`
			} `json:"sections"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(reference.Body.Bytes(), &caps)
	for _, op := range []string{"listRules", "getRule", "listRuleVersions", "createRule", "putRule", "updateRules", "reorderRules", "runRule"} {
		if !slices.Contains(caps.Capabilities.Operations, op) {
			t.Errorf("%s не объявлена", op)
		}
	}
	if !slices.ContainsFunc(caps.Capabilities.Sections, func(s struct {
		ID string `json:"id"`
	}) bool {
		return s.ID == "automation"
	}) {
		t.Fatal("раздел automation не объявлен")
	}
	blank := ruleBody(false)
	created := call(http.MethodPost, "/rules", blank, "")
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var rule map[string]any
	_ = json.Unmarshal(created.Body.Bytes(), &rule)
	id, version := rule["id"].(string), rule["version"].(string)
	if created.Header().Get("ETag") != `"`+version+`"` || rule["validForSec"] != float64(30) || rule["mute"] != nil {
		t.Fatalf("created=%v ETag=%q", rule, created.Header().Get("ETag"))
	}
	if _, exists := rule["status"]; exists {
		t.Fatal("у выключенного правила есть status")
	}
	for _, path := range []string{"/rules", "/rules/" + id, "/rules/" + id + "/versions"} {
		if rec := call(http.MethodGet, path, nil, ""); rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := call(http.MethodPut, "/rules/"+id, ruleBody(false), ""); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("без If-Match: %d %s", rec.Code, rec.Body)
	}
	changedBody := ruleBody(false)
	changedBody["name"] = "Новое имя"
	changed := call(http.MethodPut, "/rules/"+id, changedBody, `"`+version+`"`)
	if changed.Code != http.StatusOK {
		t.Fatalf("put: %d %s", changed.Code, changed.Body)
	}
	_ = json.Unmarshal(changed.Body.Bytes(), &rule)
	version = rule["version"].(string)
	updateBody := map[string]any{"idempotencyKey": "http-rules-update-1", "items": []any{map[string]any{
		"ruleId": id, "version": version, "set": map[string]any{"enabled": true},
	}}}
	updated := call(http.MethodPost, "/rules/update", updateBody, "")
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), `"done":[{`) {
		t.Fatalf("update: %d %s", updated.Code, updated.Body)
	}
	if !strings.Contains(updated.Body.String(), `"status":{"state":`) || !strings.Contains(updated.Body.String(), `","reason":"`) {
		t.Fatalf("порядок полей status не соответствует RuleStatus: %s", updated.Body)
	}
	repeated := call(http.MethodPost, "/rules/update", updateBody, "")
	if repeated.Body.String() != updated.Body.String() {
		t.Fatalf("идемпотентный ответ различается:\n%s\n%s", updated.Body, repeated.Body)
	}
	var updateResult rules.UpdateResult
	_ = json.Unmarshal(updated.Body.Bytes(), &updateResult)
	reordered := call(http.MethodPost, "/rules/reorder", map[string]any{"items": []any{map[string]any{
		"ruleId": id, "version": updateResult.Done[0]["version"], "order": 9,
	}}}, "")
	if reordered.Code != http.StatusOK || !strings.Contains(reordered.Body.String(), `"order":9`) {
		t.Fatalf("reorder: %d %s", reordered.Code, reordered.Body)
	}
	var reorderResult struct {
		Items []map[string]any `json:"items"`
	}
	_ = json.Unmarshal(reordered.Body.Bytes(), &reorderResult)
	version = reorderResult.Items[0]["version"].(string)
	withOptions := call(http.MethodPost, "/objects/delete", map[string]any{
		"idempotencyKey": "http-rule-options-1", "items": []any{map[string]any{"id": id, "version": version, "options": map[string]any{"keepFiles": true}}},
	}, "")
	if withOptions.Code != http.StatusOK || !strings.Contains(withOptions.Body.String(), "VALIDATION_FAILED") {
		t.Fatalf("options правила: %d %s", withOptions.Code, withOptions.Body)
	}
	deleted := call(http.MethodPost, "/objects/delete", map[string]any{
		"idempotencyKey": "http-rule-delete-1", "items": []any{map[string]any{"id": id, "version": version}},
	}, "")
	if deleted.Code != http.StatusOK || !strings.Contains(deleted.Body.String(), `"done":["`+id+`"]`) {
		t.Fatalf("delete: %d %s", deleted.Code, deleted.Body)
	}
	for _, path := range []string{"/rules/" + id, "/rules/" + id + "/versions"} {
		if rec := call(http.MethodGet, path, nil, ""); rec.Code != http.StatusNotFound {
			t.Fatalf("после удаления GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
}

func ruleBody(enabled bool) map[string]any {
	return map[string]any{
		"name": "Правило", "enabled": enabled, "logOnly": false, "logOnlySince": nil,
		"start": "manual", "runMode": "manual", "operatorMenu": false, "ratePerMinute": 6,
		"windowSec": 0, "runAt": nil, "repeat": "skip", "triggers": []any{}, "conditions": []any{},
		"steps": []any{map[string]any{"type": "unitAction", "action": "record", "target": map[string]any{
			"include": []any{map[string]any{"uid": renderCameraUID}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false,
		}, "params": map[string]any{"duration": "min", "minutes": 5}}},
		"owner": "root", "purpose": "", "serverId": nil, "runAsRoleId": nil, "allowChain": true,
	}
}

// Р8 (вторая часть): шаг delete в POST /operations ведёт каскад в правила, как одиночное и групповое
// удаление: правило остаётся, удалённая цель — в target.gone (../consolem/tests/api-bulk.js:129-131).
func TestOperationDeleteStepCascadesIntoRules(t *testing.T) {
	var f restartableFake
	f.start(t)
	t.Cleanup(func() { stopTreeFake(t, &f) })
	conn := f.conn(t)
	system := NewSystemLogin(conn, "root", devPassword, time.Now)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	service := rules.New(conn, conn, SystemDo(system))
	source := staticIndexSource{idx: handlerTestIndex(t)}
	records := oprec.New()
	stepper := NewOperationStepper(120 * time.Second)
	stepper.Source, stepper.Sessions, stepper.Records, stepper.Gone = source, sessions, records, service.Gone
	runner := &oprun.Runner{Instance: "test", Sessions: sessions, KV: conn, Conn: conn, Records: records, Stepper: stepper}
	operations := &OperationService{Records: records, Runner: runner, KV: conn, Source: source, Stepper: stepper, Catalog: kinds.Default(), Rules: service}
	h, _ := newTestServerWith(t, Deps{Conn: conn, Sessions: sessions, System: system, IndexSource: source, Rules: service, Operations: operations})
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		encoded, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(encoded)))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	created := call(http.MethodPost, "/rules", ruleBody(false))
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var rule map[string]any
	_ = json.Unmarshal(created.Body.Bytes(), &rule)
	camera, err := source.idx.Get(renderCameraUID)
	if err != nil {
		t.Fatal(err)
	}
	op := call(http.MethodPost, "/operations", map[string]any{
		"idempotencyKey": "rule-gone-by-operation", "items": []any{map[string]any{"uid": renderCameraUID, "delete": true}},
		"expectedVersions": map[string]any{renderCameraUID: camera.Version}, "wait": true,
	})
	if op.Code != http.StatusOK && op.Code != http.StatusAccepted {
		t.Fatalf("операция: %d %s", op.Code, op.Body)
	}
	opID := decodeOperation(t, op.Body.String())["id"].(string)
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := decodeOperation(t, call(http.MethodGet, "/operations/"+opID, nil).Body.String())
		if state["state"] == "done" {
			if state["ok"] != float64(1) {
				t.Fatalf("шаг delete: %+v", state)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("операция не завершилась: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := call(http.MethodGet, "/rules/"+rule["id"].(string), nil)
	var after struct {
		Steps []struct {
			Target struct {
				Gone []string `json:"gone"`
			} `json:"target"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &after); err != nil || len(after.Steps) != 1 || !slices.Equal(after.Steps[0].Target.Gone, []string{camera.Name}) {
		t.Fatalf("правило после удаления цели: %d %s", got.Code, got.Body)
	}
}
