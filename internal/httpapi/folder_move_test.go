package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

const (
	moveFolderID       = "40000002-0000-4000-8000-000000000000"
	moveFolderTargetID = "40000006-0000-4000-8000-000000000000"
)

func TestMoveFolderPreconditionRequired(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	req := httptest.NewRequest(http.MethodPost, "/units/"+moveFolderID+"/move", strings.NewReader(`{"parentId":null}`))
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	wantProblem(t, rec, http.StatusPreconditionRequired, "PRECONDITION_REQUIRED")
}

func TestMoveFolderToRoot(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	before, version := e.get(t, moveFolderID)
	rec := moveWithVersion(e.h, moveFolderID, version, `{"parentId":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	var after map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if after["parentId"] != nil || after["name"] != before["name"] || after["version"] == version {
		t.Fatalf("ответ переноса: %s", rec.Body)
	}
	if rec.Header().Get("ETag") != `"`+after["version"].(string)+`"` {
		t.Fatalf("ETag=%q version=%v", rec.Header().Get("ETag"), after["version"])
	}
	got, _ := e.get(t, moveFolderID)
	if got["parentId"] != nil || got["name"] != before["name"] {
		t.Fatalf("GET после переноса: %v", got)
	}
}

func TestMoveFolderOperationStep(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, moveFolderID)
	body := `{"idempotencyKey":"move-folder-http","items":[{"uid":"` + moveFolderID + `","move":"` + moveFolderTargetID + `"}],"expectedVersions":{"` + moveFolderID + `":"` + version + `"},"wait":true}`
	rec := doReq(e.h, http.MethodPost, "/operations", body)
	if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
		t.Fatalf("operation: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	if op["state"] != "done" {
		op = e.waitOperation(t, op["id"].(string))
	}
	item := op["items"].([]any)[0].(map[string]any)
	if item["state"] != "ok" {
		t.Fatalf("шаг move: %s", rec.Body)
	}
	got, _ := e.get(t, moveFolderID)
	if got["parentId"] != moveFolderTargetID {
		t.Fatalf("parentId=%v, ожидали %s", got["parentId"], moveFolderTargetID)
	}
}
