package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestStreamResolutionUsesNGPName(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"Разрешение","properties":{"res":"1280x720","fps":10}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create stream: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	uid := response.Done[0].Units[0]["uid"].(string)
	_, version := e.get(t, uid)
	if rec := e.patch(uid, version, `{"properties":{"res":"640x480"}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH res: %d %s", rec.Code, rec.Body)
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := idx.Get(uid)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := index.LoadCameras(e.ctx, e.conn, idx, []string{patchCamera})
	if err != nil {
		t.Fatal(err)
	}
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{fresh[patchCamera].ChannelUID}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("сырое чтение потока: %v, %d", err, len(units))
	}
	var properties map[string]any
	for _, child := range units[0].Children {
		if child.UID == entry.NGPUID || child.DisplayName == entry.Name {
			properties = child.Properties
		}
	}
	if properties == nil {
		t.Fatalf("созданный поток не найден в канале: %s", entry.NGPUID)
	}
	if properties["resolution"] != "640x480" {
		t.Fatalf("resolution = %#v, ожидали 640x480; свойства %v", properties["resolution"], properties)
	}
	for _, name := range []string{"res", "width", "height"} {
		if _, exists := properties[name]; exists {
			t.Errorf("в NGP отправлено лишнее свойство %s", name)
		}
	}
}

func TestCameraStreamBindingValidationAndWrite(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	rec := e.patch(patchCamera, version, `{"properties":{"stream":"нет-такого"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var p struct{ Field string }
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != "/properties/stream" {
		t.Fatalf("неизвестный поток: %s", rec.Body)
	}
}

func TestDeleteRecordedAndMainStream(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"Запись","properties":{"res":"640x480","fps":5}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create stream: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	stream := created.Done[0].Units[0]
	uid := stream["uid"].(string)
	code := stream["properties"].(map[string]any)["streamId"].(string)
	_, cameraVersion := e.get(t, patchCamera)
	if rec := e.patch(patchCamera, cameraVersion, `{"properties":{"stream":"`+code+`"}}`); rec.Code != http.StatusOK {
		t.Fatalf("запись по новому потоку: %d %s", rec.Code, rec.Body)
	}
	cameraAfter, _ := e.get(t, patchCamera)
	if got := cameraAfter["properties"].(map[string]any)["stream"]; got != code {
		t.Fatalf("привязка записи = %#v, ожидали %q", got, code)
	}
	_, version := e.get(t, uid)
	rec = deleteWithVersion(e.h, uid, version)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var p struct{ Field string }
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != "/properties/stream" {
		t.Fatalf("удаление записываемого потока: %s", rec.Body)
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	main := firstChildOfKind(t, idx, patchCamera, "stream")
	_, mainVersion := e.get(t, main.UID)
	rec = deleteWithVersion(e.h, main.UID, mainVersion)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != "/properties/streamId" {
		t.Fatalf("удаление основного потока: %s", rec.Body)
	}
	camera, _ := e.get(t, patchCamera)
	if rec := e.patch(patchCamera, camera["version"].(string), `{"properties":{"stream":"main"}}`); rec.Code != http.StatusOK {
		t.Fatalf("запись по основному потоку: %d %s", rec.Code, rec.Body)
	}
	_, version = e.get(t, uid)
	if rec := deleteWithVersion(e.h, uid, version); rec.Code != http.StatusNoContent {
		t.Fatalf("удаление после смены записи: %d %s", rec.Code, rec.Body)
	}
}

func TestFreeServerKeepsFixtureUUID(t *testing.T) {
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
	name := strings.TrimPrefix(server.NGPUID, "hosts/")
	if server.UID != name {
		t.Fatalf("uid свободного сервера = %q, ожидали id набора %q", server.UID, name)
	}
	_, version := e.get(t, server.UID)
	rec := moveWithVersion(e.h, server.UID, version, `{"parentId":"`+server.DomainID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move по id набора: %d %s", rec.Code, rec.Body)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+server.UID, ""); got.Code != http.StatusOK {
		t.Fatalf("GET после приёма: %d %s", got.Code, got.Body)
	}
}

func TestFormatObjectVolumeRejected(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	var volume index.Entry
	for _, item := range page.Items {
		storage, getErr := idx.Get(item.Entry.ParentID)
		if getErr == nil && storage.Properties["storage"] == "object" {
			volume = item.Entry
			break
		}
	}
	if volume.UID == "" {
		t.Fatal("нет object-тома")
	}
	calls := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/units/"+volume.UID+"/actions/format", `{}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
	if e.changeCalls() != calls {
		t.Fatal("format object-тома вызвал ChangeConfig")
	}
}

// Версия в ответе PATCH потока — та, что записана в SharedKV: по ней проходит следующий
// DELETE (../consolem/tests/api-devices.js:345 и :318 удаляют с версией ответа правки имени).
func TestStreamPatchReturnsStoredVersion(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"Облако","properties":{"res":"640x480","fps":5}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create stream: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	uid := created.Done[0].Units[0]["uid"].(string)
	_, version := e.get(t, uid)
	named := e.patch(uid, version, `{"properties":{"res":"320x240"}}`)
	if named.Code != http.StatusOK {
		t.Fatalf("PATCH res: %d %s", named.Code, named.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(named.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	_, stored := e.get(t, uid)
	if body["version"] != stored {
		t.Fatalf("версия ответа PATCH = %v, в GET = %s", body["version"], stored)
	}
}

// Версия ответа PATCH stream камеры не сдвигается наблюдателем: хэш группы archive
// считается по свежему чтению привязки, а не по свойствам старого индекса
// (../consolem/tests/api-devices.js:355-357 шлют следующий PATCH с версией ответа).
func TestCameraStreamPatchVersionStable(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"Запись","properties":{"res":"640x480","fps":5}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create stream: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	code := created.Done[0].Units[0]["properties"].(map[string]any)["streamId"].(string)
	_, version := e.get(t, patchCamera)
	used := e.patch(patchCamera, version, `{"properties":{"stream":"`+code+`"}}`)
	if used.Code != http.StatusOK {
		t.Fatalf("PATCH stream: %d %s", used.Code, used.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(used.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, stored := e.get(t, patchCamera); body["version"] != stored {
		t.Fatalf("версия ответа PATCH = %v, в GET = %s", body["version"], stored)
	}
	back := e.patch(patchCamera, body["version"].(string), `{"properties":{"stream":"main"}}`)
	if back.Code != http.StatusOK {
		t.Fatalf("PATCH stream с версией ответа: %d %s", back.Code, back.Body)
	}
}
