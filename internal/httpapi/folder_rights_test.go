package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"configurator-backend/internal/standreset"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// folderRightsActor — пользователь набора без роли «Администратор» (как reader в api-access.js:300).
const folderRightsActor = "olga"

// actorStand — состояние стенда с учёткой actAs: пустая — вход З-1 (root).
type actorStand struct{ actor atomic.Value }

func (s *actorStand) State(context.Context) (standreset.State, error) {
	actor, _ := s.actor.Load().(string)
	return standreset.State{Actor: actor}, nil
}

func doReqHeader(h http.Handler, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for name, value := range header {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func unitsOfKind(t *testing.T, h http.Handler, kind string) []map[string]any {
	t.Helper()
	rec := doReq(h, http.MethodGet, "/units?kind="+kind+"&limit=1000", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /units?kind=%s: %d %s", kind, rec.Code, rec.Body)
	}
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

// П0-2 приёмки 3.2 (api-access.js:300): папки ведёт только «Администратор» (роль с unr). NGP
// пускает к ChangeGroups по FEATURE_ACCESS_DEVICES_SETUP (GroupManager.cpp:567-571), правило
// контракта строже — отказ даёт бакенд до NGP, кодом строки, а не неизвестным исходом.
func TestFolderWritesOnlyAdmin(t *testing.T) {
	stand := &actorStand{}
	e := newPatchEnvStand(t, fakengp.Options{}, unitver.Options{}, nil, stand)
	domains := unitsOfKind(t, e.h, "domain")
	folder, folderVersion := e.get(t, moveFolderID)
	var camera map[string]any
	for _, unit := range unitsOfKind(t, e.h, "camera") {
		if folders, _ := unit["folders"].([]any); len(folders) > 0 {
			camera = unit
			break
		}
	}
	if camera == nil {
		t.Fatal("в наборе нет камеры в папке")
	}
	uid := camera["uid"].(string)
	cam, camVersion := e.get(t, uid)
	stand.actor.Store(folderRightsActor)

	created := doReqHeader(e.h, http.MethodPost, "/units",
		`{"idempotencyKey":"folder-rights-create","items":[{"kind":"folder","name":"Новая","domainId":"`+domains[0]["uid"].(string)+`","parentId":null,"properties":{}}]}`, nil)
	var made struct {
		Failed []struct {
			Code string `json:"code"`
		} `json:"failed"`
	}
	_ = json.Unmarshal(created.Body.Bytes(), &made)
	if len(made.Failed) != 1 || made.Failed[0].Code != "PERMISSION_DENIED" {
		t.Fatalf("создать папку: %d %s", created.Code, created.Body)
	}

	ifMatch := map[string]string{"If-Match": `"` + folderVersion + `"`, "Content-Type": "application/merge-patch+json"}
	wantProblem(t, doReqHeader(e.h, http.MethodPatch, "/units/"+moveFolderID, `{"name":"Другая"}`, ifMatch), http.StatusForbidden, "PERMISSION_DENIED")
	wantProblem(t, doReqHeader(e.h, http.MethodDelete, "/units/"+moveFolderID, "", ifMatch), http.StatusForbidden, "PERMISSION_DENIED")
	// Тест контракта шлёт версию папки из набора (api-access.js:307-308, :328): право — раньше If-Match.
	stale := map[string]string{"If-Match": `"stale"`, "Content-Type": "application/json"}
	wantProblem(t, doReqHeader(e.h, http.MethodPatch, "/units/"+moveFolderID, `{"name":"Другая"}`,
		map[string]string{"If-Match": `"stale"`, "Content-Type": "application/merge-patch+json"}), http.StatusForbidden, "PERMISSION_DENIED")
	wantProblem(t, doReqHeader(e.h, http.MethodDelete, "/units/"+moveFolderID, "", stale), http.StatusForbidden, "PERMISSION_DENIED")
	wantProblem(t, doReqHeader(e.h, http.MethodPost, "/units/"+moveFolderID+"/move", `{"parentId":"`+moveFolderTargetID+`"}`, stale), http.StatusForbidden, "PERMISSION_DENIED")
	wantProblem(t, doReqHeader(e.h, http.MethodPost, "/units/"+moveFolderID+"/move", `{"parentId":"`+moveFolderTargetID+`"}`,
		map[string]string{"If-Match": `"` + folderVersion + `"`, "Content-Type": "application/json"}), http.StatusForbidden, "PERMISSION_DENIED")

	next := []string{}
	for _, f := range cam["folders"].([]any) {
		if f != cam["folders"].([]any)[0] {
			next = append(next, f.(string))
		}
	}
	nextJSON, _ := json.Marshal(next)
	denied := doReqHeader(e.h, http.MethodPatch, "/units/"+uid, `{"folders":`+string(nextJSON)+`}`,
		map[string]string{"If-Match": `"` + camVersion + `"`, "Content-Type": "application/merge-patch+json"})
	wantProblem(t, denied, http.StatusForbidden, "PERMISSION_DENIED")
	var deniedBody struct {
		Field string `json:"field"`
	}
	_ = json.Unmarshal(denied.Body.Bytes(), &deniedBody)
	if deniedBody.Field != "/folders" {
		t.Fatalf("указатель отказа PATCH {folders}: %s", denied.Body)
	}

	for n, item := range []string{`{"uid":"` + uid + `","folders":` + string(nextJSON) + `}`, `{"uid":"` + uid + `","patch":{"folders":` + string(nextJSON) + `}}`} {
		body := `{"idempotencyKey":"folder-rights-op-` + string(rune('a'+n)) + `","items":[` + item + `],"expectedVersions":{"` + uid + `":"` + camVersion + `"},"wait":true}`
		rec := doReqHeader(e.h, http.MethodPost, "/operations", body, nil)
		if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
			t.Fatalf("операция %s: %d %s", item, rec.Code, rec.Body)
		}
		op := decodeOperation(t, rec.Body.String())
		if op["state"] != "done" {
			op = e.waitOperation(t, op["id"].(string))
		}
		step := op["items"].([]any)[0].(map[string]any)
		if step["state"] != "fail" || step["code"] != "PERMISSION_DENIED" {
			t.Fatalf("шаг %s: %v", item, step)
		}
	}

	stand.actor.Store("")
	after, _ := e.get(t, uid)
	if !slices.Equal(toStrings(after["folders"]), toStrings(cam["folders"])) {
		t.Fatalf("папки камеры изменились: %v → %v", cam["folders"], after["folders"])
	}
	if again, _ := e.get(t, moveFolderID); again["name"] != folder["name"] {
		t.Fatalf("папку переименовали: %v", again["name"])
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		out = append(out, x.(string))
	}
	return out
}

// api-automation.js:381: «Администратор» правит состав папок камеры PATCH {folders}. folders — не поле
// Unit.writable (там name и свойства, ../consolem/api/openapi.json, Unit.writable), поэтому список
// writable его не ограничивает — как validateUnits (units_write.go).
func TestPatchCameraFoldersByAdmin(t *testing.T) {
	e := newPatchEnvStand(t, fakengp.Options{}, unitver.Options{}, nil, &actorStand{})
	var camera map[string]any
	for _, unit := range unitsOfKind(t, e.h, "camera") {
		if folders, _ := unit["folders"].([]any); len(folders) > 0 {
			camera = unit
			break
		}
	}
	if camera == nil {
		t.Fatal("в наборе нет камеры в папке")
	}
	uid := camera["uid"].(string)
	cam, version := e.get(t, uid)
	next := append(toStrings(cam["folders"]), moveFolderID)
	if slices.Contains(toStrings(cam["folders"]), moveFolderID) {
		next = toStrings(cam["folders"])[1:]
	}
	body, _ := json.Marshal(map[string]any{"folders": next})
	rec := doReqHeader(e.h, http.MethodPatch, "/units/"+uid, string(body),
		map[string]string{"If-Match": `"` + version + `"`, "Content-Type": "application/merge-patch+json"})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH {folders}: %d %s", rec.Code, rec.Body)
	}
	after, _ := e.get(t, uid)
	got, want := toStrings(after["folders"]), slices.Clone(next)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("папки камеры: %v, ждали %v", got, want)
	}
}
