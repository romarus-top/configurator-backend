package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

const writeDomain = "10000001-0000-4000-8000-000000000000"
const writeServer = "20000001-0000-4000-8000-000000000000"

func cameraCreateBody(key, identifier string) string {
	return `{"idempotencyKey":"` + key + `","items":[{"kind":"camera","name":"HTTP камера","domainId":"` + writeDomain + `","properties":{"identifier":"` + identifier + `","archiveId":"` + writeArchive + `","ip":"192.0.2.201","port":80,"vendor":"ACME","model":"Camera1","serverId":"` + writeServer + `","login":"operator","password":"camera-secret"},"children":[{"kind":"det","name":"HTTP детектор","properties":{"detectorKind":"motion"}}]}]}`
}

func TestCreateUnitsAndIdempotency(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := cameraCreateBody("create-http-1", "")
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("createUnits: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "camera-secret") {
		t.Fatalf("пароль в ответе: %s", rec.Body)
	}
	var response struct {
		Done []struct {
			Index int               `json:"index"`
			Units []json.RawMessage `json:"units"`
		} `json:"done"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Done[0].Units) != 2 || len(response.Failed) != 0 {
		t.Fatalf("ответ создания: %s", rec.Body)
	}
	var camera map[string]any
	if err := json.Unmarshal(response.Done[0].Units[0], &camera); err != nil {
		t.Fatal(err)
	}
	identifier, _ := camera["properties"].(map[string]any)["identifier"].(string)
	secrets, _ := camera["secrets"].(map[string]any)
	if identifier == "" || secrets["password"] != true {
		t.Fatalf("созданная камера: %+v", camera)
	}
	calls := e.changeCalls()
	repeat := doReq(e.h, http.MethodPost, "/units", body)
	if repeat.Code != http.StatusOK || e.changeCalls() != calls {
		t.Fatalf("повтор createUnits: %d %s; ChangeConfig %d → %d", repeat.Code, repeat.Body, calls, e.changeCalls())
	}
	var repeated struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(repeat.Body.Bytes(), &repeated); err != nil || len(repeated.Done) != 1 || repeated.Done[0].Units[0]["uid"] != camera["uid"] {
		t.Fatalf("ответ повтора: %s", repeat.Body)
	}
	records, err := e.conn.KVGet(e.ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if strings.HasPrefix(record.Key, "ops/") && strings.Contains(string(record.Value), "camera-secret") {
			t.Fatalf("пароль в записи операции %s", record.Key)
		}
	}
}

func TestDeleteUnitPreconditionsAndRepeat(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := doReq(e.h, http.MethodDelete, "/units/"+patchCamera, "")
	wantProblem(t, rec, http.StatusPreconditionRequired, "PRECONDITION_REQUIRED")
	rec = deleteWithVersion(e.h, patchCamera, "stale")
	wantProblem(t, rec, http.StatusPreconditionFailed, "VERSION_MISMATCH")
	rec = deleteWithVersion(e.h, patchCamera, version)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	wantProblem(t, deleteWithVersion(e.h, patchCamera, version), http.StatusNotFound, "NOT_FOUND")
}

func deleteWithVersion(h http.Handler, uid, version string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodDelete, "/units/"+uid, nil)
	req.Header.Set("If-Match", `"`+version+`"`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestDeleteUnitBusyDescendant(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	child := firstChild(t, idx, patchCamera)
	e.seedOperation(t, "hold-delete", "running", []string{"wait"})
	recs, err := e.versions.ReadKeys(e.ctx, e.conn, []string{child.UID})
	if err != nil {
		t.Fatal(err)
	}
	_, conflict, err := e.versions.Acquire(e.ctx, e.conn, recs, []string{child.UID}, "op/hold-delete")
	if err != nil || conflict {
		t.Fatalf("захват потомка: conflict=%v err=%v", conflict, err)
	}
	rec := deleteWithVersion(e.h, patchCamera, version)
	wantProblem(t, rec, http.StatusConflict, "BUSY")
	var p struct {
		Params map[string]any `json:"params"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Params["targetId"] != child.UID {
		t.Fatalf("BUSY потомка: %s", rec.Body)
	}
}

func firstChild(t *testing.T, idx *index.Index, uid string) index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{ParentID: uid}, "", 100)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("дети %s: %+v %v", uid, page, err)
	}
	return page.Items[0].Entry
}

func firstChildOfKind(t *testing.T, idx *index.Index, uid, kind string) index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{ParentID: uid, Kinds: []string{kind}}, "", 100)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("дети %s вида %s: %+v %v", uid, kind, page, err)
	}
	return page.Items[0].Entry
}

func TestDeleteObjectsRowsAndLimit(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-limit","items":[`+strings.Repeat(`{"id":"missing","version":"1"},`, 500)+`{"id":"missing","version":"1"}]}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	rec = doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-missing","items":[{"id":"missing","version":"1"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"NOT_FOUND"`) {
		t.Fatalf("NOT_FOUND строки: %d %s", rec.Code, rec.Body)
	}
	_, version := e.get(t, patchCamera)
	rec = doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-version","items":[{"id":"`+patchCamera+`","version":"stale"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"VERSION_MISMATCH"`) {
		t.Fatalf("VERSION_MISMATCH строки: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"delete-one","items":[{"id":"`+patchCamera+`","version":"`+version+`"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"done":["`+patchCamera+`"]`) {
		t.Fatalf("deleteObjects: %d %s", rec.Code, rec.Body)
	}
}

func TestDeleteObjectsParentAndChildOnce(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	child := firstChild(t, idx, patchCamera)
	_, parentVersion := e.get(t, patchCamera)
	_, childVersion := e.get(t, child.UID)
	body := `{"idempotencyKey":"delete-tree","items":[{"id":"` + patchCamera + `","version":"` + parentVersion + `"},{"id":"` + child.UID + `","version":"` + childVersion + `"}]}`
	rec := doReq(e.h, http.MethodPost, "/objects/delete", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("deleteObjects parent+child: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done   []string `json:"done"`
		Failed []any    `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 2 || len(response.Failed) != 0 {
		t.Fatalf("ответ каскада: %s", rec.Body)
	}
}

func TestCreateUnitsValidationFailure(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	camera, _ := e.get(t, patchCamera)
	identifier := camera["properties"].(map[string]any)["identifier"].(string)
	rec := doReq(e.h, http.MethodPost, "/units", cameraCreateBody("create-taken", identifier))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"IDENTIFIER_TAKEN"`) || !strings.Contains(rec.Body.String(), `"field":"/properties/identifier"`) {
		t.Fatalf("занятый номер: %d %s", rec.Code, rec.Body)
	}
}

func TestOperationStoreWithoutClientIdempotencyKey(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	op := oprec.Op{V: oprec.FormatV, ID: "without-key", Actor: "root", CreatedAt: time.Now(), State: "running"}
	created, _, err := e.records.Create(e.ctx, e.conn, op, oprec.Idem{}, nil, "test")
	if err != nil || !created {
		t.Fatalf("Create без ключа: created=%v err=%v", created, err)
	}
	records, err := e.conn.KVGet(e.ctx, []ngp.KVRecord{{Key: oprec.IdemPrefix + "without-key"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Revision != "" {
			t.Fatalf("создан служебный ключ идемпотентности: %+v", record)
		}
	}
}

func TestGetCreatable(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodGet, "/units/"+patchCamera+"/creatable", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("getCreatable: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			Kind    string `json:"kind"`
			Allowed bool   `json:"allowed"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, item := range body.Items {
		if item.Allowed {
			allowed[item.Kind] = true
		}
	}
	if !allowed["det"] || !allowed["stream"] || allowed["volume"] {
		t.Fatalf("creatable камеры: %+v", body.Items)
	}
	wantProblem(t, doReq(e.h, http.MethodGet, "/units/missing/creatable", ""), http.StatusNotFound, "NOT_FOUND")
}

func TestValidateUnitsDoesNotWrite(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[` +
		`{"uid":"` + patchCamera + `","patch":{"properties":{"port":-1}}},` +
		`{"uid":"` + patchCamera + `","patch":{"name":"Только проверка"}},` +
		`{"create":{"kind":"archive.local","parentId":"` + writeServer + `","properties":{}}},` +
		`{"create":{"kind":"stream","domainId":"` + writeDomain + `","name":"Поток","properties":{}}},` +
		`{"uid":"missing","patch":{"name":"Нет такого"}}]}`
	before := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/units/validate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("validateUnits: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Items []struct {
			Index  int  `json:"index"`
			OK     bool `json:"ok"`
			Errors []struct {
				Code   string         `json:"code"`
				Field  string         `json:"field"`
				Params map[string]any `json:"params"`
			} `json:"errors"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Items) != 5 {
		t.Fatalf("ответ validate: %s", rec.Body)
	}
	wantOK := []bool{false, true, false, false, false}
	for i, want := range wantOK {
		if response.Items[i].OK != want {
			t.Errorf("строка %d ok=%v, ожидали %v: %s", i, response.Items[i].OK, want, rec.Body)
		}
	}
	if response.Items[0].Errors[0].Params["keyword"] != "minimum" || response.Items[3].Errors[0].Code != "PARENT_MISMATCH" || response.Items[4].Errors[0].Code != "NOT_FOUND" {
		t.Fatalf("ошибки validate: %s", rec.Body)
	}
	if e.changeCalls() != before {
		t.Fatal("validateUnits вызвал ChangeConfig")
	}
	both := doReq(e.h, http.MethodPost, "/units/validate", `{"items":[{"uid":"`+patchCamera+`","patch":{"name":"x"}},{"uid":"`+patchCamera+`","patch":{"name":"x"},"create":{"kind":"folder","domainId":"`+writeDomain+`","properties":{}}}]}`)
	wantProblem(t, both, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var p struct{ Field string }
	if err := json.Unmarshal(both.Body.Bytes(), &p); err != nil || p.Field != "/items/1" {
		t.Fatalf("указатель строки: %s", both.Body)
	}
}

func TestMoveUnitServer(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	server := freeServer(t, idx)
	_, version := e.get(t, server.UID)
	rec := moveWithVersion(e.h, server.UID, "stale", `{"parentId":null}`)
	wantProblem(t, rec, http.StatusPreconditionFailed, "VERSION_MISMATCH")
	_, version = e.get(t, server.UID)
	rec = moveWithVersion(e.h, server.UID, version, `{"parentId":"`+server.DomainID+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"allocated":true`) {
		t.Fatalf("приём сервера: %d %s", rec.Code, rec.Body)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+server.UID, ""); got.Code != http.StatusOK || !strings.Contains(got.Body.String(), `"allocated":true`) {
		t.Fatalf("принятый сервер в индексе: %d %s", got.Code, got.Body)
	}
	_, cameraVersion := e.get(t, patchCamera)
	rec = moveWithVersion(e.h, patchCamera, cameraVersion, `{"parentId":null}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
}

func freeServer(t *testing.T, idx *index.Index) index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{Kinds: []string{"server"}}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if allocated, _ := item.Entry.Properties["allocated"].(bool); !allocated {
			return item.Entry
		}
	}
	t.Fatal("в наборе нет свободного сервера")
	return index.Entry{}
}

func moveWithVersion(h http.Handler, uid, version, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/units/"+uid+"/move", strings.NewReader(body))
	req.Header.Set("If-Match", `"`+version+`"`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRunUnitAndKindProbe(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	params := `{"params":{"ip":"192.0.2.201","port":80,"vendor":"ACME","serverId":"` + writeServer + `"}}`
	rec := doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/actions/probe", params)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result"`) {
		t.Fatalf("unit probe: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(e.h, http.MethodPost, "/kinds/camera/actions/probe", params)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result"`) {
		t.Fatalf("kind probe: %d %s", rec.Code, rec.Body)
	}
	wantProblem(t, doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/actions/unknown", `{}`), http.StatusNotFound, "NOT_FOUND")
	wantProblem(t, doReq(e.h, http.MethodPost, "/kinds/camera/actions/unknown", `{}`), http.StatusNotFound, "NOT_FOUND")
}

func TestRunFormatAndDeleteCapability(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	volume := blockVolume(t, idx)
	rec := doReq(e.h, http.MethodPost, "/units/"+volume.UID+"/actions/format", `{}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"revertible":false`) {
		t.Fatalf("format: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	done := e.waitOperation(t, op["id"].(string))
	if done["state"] != "done" {
		t.Fatalf("операция format: %+v", done)
	}
	_, version := e.get(t, volume.UID)
	// План 2.1, X4: том объявляет delete (vms.volume/1 1.6); единственный том хранилища — LAST_VOLUME
	rec = deleteWithVersion(e.h, volume.UID, version)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "LAST_VOLUME")
	var p struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != "/uid" {
		t.Fatalf("LAST_VOLUME: %s", rec.Body)
	}
}

func blockVolume(t *testing.T, idx *index.Index) index.Entry {
	t.Helper()
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		storage, err := idx.Get(item.Entry.ParentID)
		if err != nil || storage.Properties["storage"] != "block" {
			continue
		}
		// Том на выключенном сервере набора шаг format отвергает до вызова NGP (opstep/stepper.go).
		if server, err := idx.Get(storage.ParentID); err == nil && server.Status.Link == "offline" {
			continue
		}
		return item.Entry
	}
	t.Fatal("в наборе нет block-тома")
	return index.Entry{}
}

func TestCapabilitiesDeclare69Operations(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodGet, "/reference", "")
	var body struct {
		Capabilities struct {
			Operations []string `json:"operations"`
			Features   []string `json:"features"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Capabilities.Operations) != 69 || len(body.Capabilities.Features) != 6 {
		t.Fatalf("capabilities: %s", rec.Body)
	}
}

func TestCreateDeleteEventsIncludeChildren(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	before, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	rec := doReq(e.h, http.MethodPost, "/units", cameraCreateBody("create-events", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	created, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	changes := index.Diff(before, created)
	kinds := map[string]int{}
	var cameraUID string
	for _, change := range changes {
		if change.Type == index.ChangeCreated {
			kinds[change.Kind]++
			if change.Kind == "camera" {
				cameraUID = change.UID
			}
		}
	}
	if kinds["camera"] != 1 || kinds["det"] != 1 || cameraUID == "" {
		t.Fatalf("события создания: %+v", changes)
	}
	_, version := e.get(t, cameraUID)
	if rec := deleteWithVersion(e.h, cameraUID, version); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	deleted, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	changes = index.Diff(created, deleted)
	kinds = map[string]int{}
	for _, change := range changes {
		if change.Type == index.ChangeDeleted {
			kinds[change.Kind]++
		}
	}
	if kinds["camera"] != 1 || kinds["det"] != 1 || kinds["stream"] == 0 {
		t.Fatalf("события удаления: %+v", changes)
	}
}

func TestDeleteUnitCapturesSubtreeBeforeNGP(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	control := func(body string) {
		rec := httptest.NewRecorder()
		e.server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/hold-change", strings.NewReader(body)))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("hold-change: %d %s", rec.Code, rec.Body)
		}
	}
	control(`{"on":true}`)
	defer control(`{"on":false}`)
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- deleteWithVersion(e.h, patchCamera, version) }()
	deadline := time.Now().Add(3 * time.Second)
	for e.changeCalls() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if e.changeCalls() == 0 {
		t.Fatal("удаление не дошло до ChangeConfig")
	}
	records, err := e.conn.KVGet(e.ctx, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var operation oprec.Op
	for _, record := range records {
		if strings.HasPrefix(record.Key, "ops/") && record.Revision != "" {
			var candidate oprec.Op
			if json.Unmarshal(record.Value, &candidate) == nil && candidate.State == "running" && len(candidate.Items) == 1 && candidate.Items[0].Action == "delete" {
				operation = candidate
			}
		}
	}
	if operation.ID == "" {
		t.Fatal("операция удаления не найдена до ответа NGP")
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	children, err := childrenByParent(idx)
	if err != nil {
		t.Fatal(err)
	}
	for _, uid := range subtreeIDs(children, patchCamera) {
		rec := e.record(t, uid)
		if rec.Pending == nil || rec.Pending.Owner != "op/"+operation.ID {
			t.Fatalf("потомок %s не захвачен до ответа NGP: %+v", uid, rec)
		}
	}
	wantProblem(t, deleteWithVersion(e.h, patchCamera, version), http.StatusConflict, "BUSY")
	child := firstChildOfKind(t, idx, patchCamera, "det")
	_, childVersion := e.get(t, child.UID)
	wantProblem(t, deleteWithVersion(e.h, child.UID, childVersion), http.StatusConflict, "BUSY")
	control(`{"on":false}`)
	select {
	case rec := <-result:
		if rec.Code != http.StatusNoContent {
			t.Fatalf("удаление после освобождения: %d %s", rec.Code, rec.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("удаление не завершилось")
	}
}

// Отказ NGP на корне строки (модель не из каталога драйверов) — строка в failed с кодом, ответ 200,
// операция done. Раньше отменённый детектор доходил до Prepare и POST /units отвечал 503 (D3 1.3).
func TestCreateUnitsRootRejectedReturnsFailedRow(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := strings.Replace(cameraCreateBody("create-root-rejected", ""), `"Camera1"`, `"NoSuchModel"`, 1)
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("createUnits: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done   []any `json:"done"`
		Failed []struct {
			Code string `json:"code"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 0 || len(response.Failed) != 1 || response.Failed[0].Code == "" {
		t.Fatalf("ответ: %s", rec.Body)
	}
	if calls := e.changeCalls(); calls != 1 {
		t.Fatalf("ChangeConfig = %d, ожидали 1: детектор без камеры не создаётся", calls)
	}
}

// Без name вид с обязательным именем отказывает NAME_REQUIRED /name, как хуки beforeCreate мока
// (../consolem/api/profiles.js:1673-1675 — поток, :314 — папка, :361 — хранилище); камера получает имя по шаблону.
func TestCreateWithoutNameRequiredByProfile(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, row := range []string{
		`{"kind":"stream","parentId":"` + patchCamera + `","properties":{}}`,
		`{"kind":"folder","domainId":"` + writeDomain + `","properties":{}}`,
		`{"kind":"archive.local","parentId":"` + writeServer + `","properties":{"storage":"block","encrypted":false,"retentionDays":14,"provider":null}}`,
	} {
		code, field := failedRow(t, doReq(e.h, http.MethodPost, "/units", `{"items":[`+row+`]}`))
		if code != "NAME_REQUIRED" || field != "/name" {
			t.Errorf("%s: %s %s, ожидали NAME_REQUIRED /name", row, code, field)
		}
	}
	body := strings.Replace(cameraCreateBody("no-name-camera", ""), `"name":"HTTP камера",`, "", 1)
	if code, field := failedRow(t, doReq(e.h, http.MethodPost, "/units", body)); code != "" {
		t.Fatalf("камера без name: %s %s, ожидали имя по шаблону", code, field)
	}
}

// validateUnits и PATCH решают про folders одинаково: том (как хранилище, домен и поток) папок
// не пишет, и проверка без записи не должна обещать ok там, где правка ответит ошибкой.
func TestValidateUnitsFoldersLikePatch(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, writeVolumeID)
	body := `{"folders":[]}`
	validate := doReq(e.h, http.MethodPost, "/units/validate", `{"items":[{"uid":"`+writeVolumeID+`","patch":`+body+`}]}`)
	if validate.Code != http.StatusOK {
		t.Fatalf("validateUnits: %d %s", validate.Code, validate.Body)
	}
	var response struct {
		Items []struct {
			OK     bool `json:"ok"`
			Errors []struct {
				Code  string `json:"code"`
				Field string `json:"field"`
			} `json:"errors"`
		} `json:"items"`
	}
	if err := json.Unmarshal(validate.Body.Bytes(), &response); err != nil || len(response.Items) != 1 {
		t.Fatalf("ответ validate: %s", validate.Body)
	}
	patch := e.patch(writeVolumeID, version, body)
	if patch.Code == http.StatusOK {
		t.Fatalf("PATCH folders тома: %d %s — ожидали отказ", patch.Code, patch.Body)
	}
	var problem struct{ Code, Field string }
	_ = json.Unmarshal(patch.Body.Bytes(), &problem)
	got := response.Items[0]
	if got.OK || len(got.Errors) == 0 || got.Errors[0].Code != problem.Code || got.Errors[0].Field != problem.Field {
		t.Fatalf("validate %s, PATCH %d %s: ожидали ту же ошибку", validate.Body, patch.Code, patch.Body)
	}
}
