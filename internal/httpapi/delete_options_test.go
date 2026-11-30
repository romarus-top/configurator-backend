package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func deleteURIWithVersion(h http.Handler, uri, version string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, uri, nil)
	req.Header.Set("If-Match", `"`+version+`"`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDeleteUnitRejectsUnsupportedOptions(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	calls := e.changeCalls()

	rec := deleteURIWithVersion(e.h, "/units/"+patchCamera+"?keepFiles=true", version)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var body struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Field != "keepFiles" {
		t.Fatalf("field параметра = %q, ответ %s", body.Field, rec.Body)
	}
	if got := e.changeCalls(); got != calls {
		t.Fatalf("ChangeConfig после отказа = %d, было %d", got, calls)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusOK {
		t.Fatalf("объект изменён после отказа: %d %s", got.Code, got.Body)
	}

	missing := deleteURIWithVersion(e.h, "/units/missing?keepFiles=true", version)
	wantProblem(t, missing, http.StatusNotFound, "NOT_FOUND")
}

func TestDeleteUnitWithoutOptionsAndWithMoveTo(t *testing.T) {
	for _, test := range []struct {
		name  string
		query string
	}{
		{name: "without options"},
		{name: "moveTo", query: "?moveTo=" + writeDomain},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
			_, version := e.get(t, patchCamera)
			rec := deleteURIWithVersion(e.h, "/units/"+patchCamera+test.query, version)
			if rec.Code != http.StatusNoContent {
				t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
			}
		})
	}
}

type deleteObjectsResult struct {
	Done   []string `json:"done"`
	Failed []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	} `json:"failed"`
}

func decodeDeleteObjectsResult(t *testing.T, rec *httptest.ResponseRecorder) deleteObjectsResult {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("deleteObjects: %d %s", rec.Code, rec.Body)
	}
	var result deleteObjectsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDeleteObjectsRejectsOptionsRow(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	calls := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-option-row","items":[{"id":"`+patchCamera+`","version":"`+version+`","options":{"keepFiles":true}}]}`)
	result := decodeDeleteObjectsResult(t, rec)
	if len(result.Done) != 0 || len(result.Failed) != 1 || result.Failed[0].ID != patchCamera || result.Failed[0].Code != "VALIDATION_FAILED" {
		t.Fatalf("ответ deleteObjects: %+v", result)
	}
	if got := e.changeCalls(); got != calls {
		t.Fatalf("ChangeConfig после отказа строки = %d, было %d", got, calls)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusOK {
		t.Fatalf("объект удалён после отказа строки: %d %s", got.Code, got.Body)
	}
}

func TestDeleteObjectsOptionsMixedRows(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, firstVersion := e.get(t, patchCamera)
	_, secondVersion := e.get(t, multiChannelSecond)
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-option-mixed","items":[{"id":"`+patchCamera+`","version":"`+firstVersion+`","options":{"keepFiles":true}},{"id":"`+multiChannelSecond+`","version":"`+secondVersion+`"}]}`)
	result := decodeDeleteObjectsResult(t, rec)
	if len(result.Done) != 1 || result.Done[0] != multiChannelSecond || len(result.Failed) != 1 || result.Failed[0].ID != patchCamera || result.Failed[0].Code != "VALIDATION_FAILED" {
		t.Fatalf("ответ смешанного deleteObjects: %+v", result)
	}
	if got := e.changeCalls(); got != 1 {
		t.Fatalf("ChangeConfig = %d, ожидали один вызов только для второй строки", got)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusOK {
		t.Fatalf("первая камера удалена: %d %s", got.Code, got.Body)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+multiChannelSecond, ""); got.Code != http.StatusNotFound {
		t.Fatalf("вторая камера не удалена: %d %s", got.Code, got.Body)
	}
}

func TestDeleteObjectsEmptyOptions(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-empty-options","items":[{"id":"`+patchCamera+`","version":"`+version+`","options":{}}]}`)
	result := decodeDeleteObjectsResult(t, rec)
	if len(result.Done) != 1 || result.Done[0] != patchCamera || len(result.Failed) != 0 {
		t.Fatalf("ответ deleteObjects с пустыми options: %+v", result)
	}
}

func TestOperationDeleteRejectsParamsInStep(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	calls := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"operation-delete-options","items":[{"uid":"`+patchCamera+`","delete":true,"params":{"keepFiles":true}}],"expectedVersions":{"`+patchCamera+`":"`+version+`"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("createOperation: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	done := e.waitOperation(t, op["id"].(string))
	item := done["items"].([]any)[0].(map[string]any)
	params, _ := item["params"].(map[string]any)
	if item["state"] != "fail" || item["code"] != "VALIDATION_FAILED" || params["field"] != "/params/keepFiles" {
		t.Fatalf("шаг delete: %+v", item)
	}
	if got := e.changeCalls(); got != calls {
		t.Fatalf("ChangeConfig после отказа шага = %d, было %d", got, calls)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusOK {
		t.Fatalf("объект удалён после отказа шага: %d %s", got.Code, got.Body)
	}
}

func TestOperationDeleteEmptyParams(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"operation-delete-empty","items":[{"uid":"`+patchCamera+`","delete":true,"params":{}}],"expectedVersions":{"`+patchCamera+`":"`+version+`"}}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("createOperation: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	done := e.waitOperation(t, op["id"].(string))
	item := done["items"].([]any)[0].(map[string]any)
	if item["state"] != "ok" || item["code"] != nil {
		t.Fatalf("шаг delete с пустыми params: %+v", item)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusNotFound {
		t.Fatalf("объект не удалён: %d %s", got.Code, got.Body)
	}
}

func TestOperationPatchParamsStillRejectRequest(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	calls := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"operation-patch-params","items":[{"uid":"`+patchCamera+`","patch":{"name":"Новое имя"},"params":{"keepFiles":true}}],"expectedVersions":{"`+patchCamera+`":"`+version+`"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var body struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Field != "/items/0/params" {
		t.Fatalf("field отказа PATCH = %q, ответ %s", body.Field, rec.Body)
	}
	if got := e.changeCalls(); got != calls {
		t.Fatalf("ChangeConfig после отказа запроса = %d, было %d", got, calls)
	}
}
