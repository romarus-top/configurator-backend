package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const writeArchive = "50000001-0000-4000-8000-000000000000"

func cameraCreateArchiveBody(key string, archiveID string) string {
	body := cameraCreateBody(key, "")
	body = strings.Replace(body, `,"serverId":"`+writeServer+`"`, "", 1)
	body = strings.Replace(body, `"archiveId":"`+writeArchive+`"`, `"archiveId":"`+archiveID+`"`, 1)
	if archiveID == "" {
		body = strings.Replace(body, `,"archiveId":""`, "", 1)
	}
	return body
}

func TestCreateCameraUsesArchiveServer(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", cameraCreateArchiveBody("camera-archive-node", writeArchive))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"serverId":"`+writeServer+`"`) {
		t.Fatalf("камера под сервером хранилища: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateCameraRequiresArchiveID(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	calls := e.changeCalls()
	rec := doReq(e.h, http.MethodPost, "/units", cameraCreateArchiveBody("camera-no-archive", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_FAILED"`) || !strings.Contains(rec.Body.String(), `"field":"/properties/archiveId"`) {
		t.Fatalf("камера без archiveId: %d %s", rec.Code, rec.Body)
	}
	if e.changeCalls() != calls {
		t.Fatal("строка без archiveId вызвала ChangeConfig")
	}
}

func TestCreateStreamUnderExistingCamera(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"idempotencyKey":"stream-existing","items":[{"kind":"stream","parentId":"` + patchCamera + `","name":"Для облака","properties":{"res":"1280x720","fps":10}}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("создание потока: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Failed) != 0 {
		t.Fatalf("ответ потока: %s", rec.Body)
	}
	stream := response.Done[0].Units[0]
	properties := stream["properties"].(map[string]any)
	if stream["parentId"] != patchCamera || properties["fps"] != float64(10) || properties["width"] != float64(1280) || properties["height"] != float64(720) {
		t.Fatalf("созданный поток: %+v", stream)
	}
	_, version := e.get(t, stream["uid"].(string))
	// Имя потока NGP не хранит (IpintListUnit.cpp:184-189), решение владельца 2026-11-28 (А-24-1).
	if rec := e.patch(stream["uid"].(string), version, `{"name":"Облако"}`); rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rec.Body.String(), `"NOT_SUPPORTED"`) || !strings.Contains(rec.Body.String(), `"/name"`) {
		t.Fatalf("PATCH имени потока: %d %s, ожидали 422 NOT_SUPPORTED /name", rec.Code, rec.Body)
	}
	if stream["name"] != "Third stream" {
		t.Fatalf("имя созданного потока = %v, ожидали имя NGP по номеру", stream["name"])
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
	if rec := e.patch(main.UID, mainVersion, `{"properties":{"fps":15}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH fps основного потока: %d %s", rec.Code, rec.Body)
	}
	camera, _ := e.get(t, patchCamera)
	if camera["properties"].(map[string]any)["fps"] != float64(15) {
		t.Fatalf("fps камеры после PATCH потока: %+v", camera)
	}
	if rec := e.patch(patchCamera, camera["version"].(string), `{"properties":{"fps":20}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH fps камеры: %d %s", rec.Code, rec.Body)
	}
	updatedMain, _ := e.get(t, main.UID)
	if updatedMain["properties"].(map[string]any)["fps"] != float64(20) {
		t.Fatalf("fps потока после PATCH камеры: %+v", updatedMain)
	}
	time.Sleep(200 * time.Millisecond)
	_, version = e.get(t, stream["uid"].(string))
	if rec := deleteWithVersion(e.h, stream["uid"].(string), version); rec.Code != http.StatusNoContent {
		t.Fatalf("удаление потока: %d %s", rec.Code, rec.Body)
	}
}

func TestCreateNestedFolderParent(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	root := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"folder","name":"Корень","domainId":"`+writeDomain+`","properties":{}}]}`)
	if root.Code != http.StatusOK {
		t.Fatalf("корневая папка: %d %s", root.Code, root.Body)
	}
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(root.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	rootID := created.Done[0].Units[0]["uid"].(string)
	child := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"folder","name":"Вложенная","parentId":"`+rootID+`","properties":{}}]}`)
	if child.Code != http.StatusOK {
		t.Fatalf("вложенная папка: %d %s", child.Code, child.Body)
	}
	var nested struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(child.Body.Bytes(), &nested); err != nil || nested.Done[0].Units[0]["parentId"] != rootID {
		t.Fatalf("parentId вложенной папки: %s", child.Body)
	}
}

func TestCreateStorageReturnsFullObjects(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Хранилище HTTP","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"O:\\A","properties":{"disk":"O:","dir":"O:\\A","sizeBytes":1024,"mode":"dir"}}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("хранилище: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Done[0].Units) != 2 {
		t.Fatalf("ответ хранилища: %s", rec.Body)
	}
	archive := response.Done[0].Units[0]
	volume := response.Done[0].Units[1]
	if archive["properties"].(map[string]any)["encrypted"] != false || archive["parentId"] != writeServer {
		t.Fatalf("хранилище: %+v", archive)
	}
	properties := volume["properties"].(map[string]any)
	status := volume["status"].(map[string]any)
	observed, _ := status["observed"].(map[string]any)
	if properties["state"] != "ready" || observed["usedPercent"] != float64(0) || volume["parentId"] != archive["uid"] {
		t.Fatalf("том: %+v", volume)
	}
	if properties["disk"] != "O:" || properties["mode"] != "dir" || properties["dir"] != `O:\A` {
		t.Fatalf("disk/mode/dir тома: %+v", properties)
	}
}

// Т1-2: диск не из disks[] сервера — 422 VALIDATION_FAILED на disk (../consolem/tests/api-storage.js:64).
func TestCreateStorageUnknownDisk(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Нет диска","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"Z:","properties":{"disk":"Z:","sizeBytes":1024,"mode":"dir"}}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if !strings.Contains(rec.Body.String(), `"field":"/children/0/properties/disk"`) || !strings.Contains(rec.Body.String(), "VALIDATION_FAILED") {
		t.Fatalf("Z: = %d %s", rec.Code, rec.Body)
	}
}

func TestCreateVolumeUnderExistingStorageFailsInStep(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"idempotencyKey":"volume-existing","items":[{"uid":"` + writeArchive + `","createUnit":{"kind":"volume","name":"X","properties":{"disk":"X:","sizeBytes":1024,"mode":"dir"}}}],"expectedVersions":{}}`
	rec := doReq(e.h, http.MethodPost, "/operations", body)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST /operations: %d %s", rec.Code, rec.Body)
	}
	op := decodeOperation(t, rec.Body.String())
	done := e.waitOperation(t, op["id"].(string))
	item := done["items"].([]any)[0].(map[string]any)
	if item["state"] != "fail" || item["code"] != "NOT_SUPPORTED" {
		t.Fatalf("шаг тома: %+v", item)
	}
}

// fps камеры, записанный через A, виден в GET основного потока через B: поток сверяет
// версию родительской камеры с SharedKV (../consolem/tests/api-devices.js:407-408).
func TestStreamSeesCameraFpsOnOtherInstance(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	other := e.secondInstance(t)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	main := firstChildOfKind(t, idx, patchCamera, "stream")
	if got := doReq(other, http.MethodGet, "/units/"+main.UID, ""); got.Code != http.StatusOK {
		t.Fatalf("GET потока до правки: %d %s", got.Code, got.Body)
	}
	camera, version := e.get(t, patchCamera)
	_ = camera
	if rec := e.patch(patchCamera, version, `{"properties":{"fps":20}}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH fps камеры: %d %s", rec.Code, rec.Body)
	}
	got := doReq(other, http.MethodGet, "/units/"+main.UID, "")
	var stream map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &stream); err != nil || stream["properties"].(map[string]any)["fps"] != float64(20) {
		t.Fatalf("fps потока на другом экземпляре: %d %s", got.Code, got.Body)
	}
}

// З1-1, В-В1: color хранилища клиент не задаёт — схема archive.local закрыта (additionalProperties: false),
// поэтому занятый color у NGP бывает только у своего хранилища той же операции.
func TestCreateStorageColorRejected(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"С цветом","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null,"color":"Lavender"}}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	// POST /units отдаёт отказ строкой failed с кодом VALIDATION_FAILED (422 строки), а не ответом 422.
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"code":"VALIDATION_FAILED","field":"/properties/color","params":{"keyword":"additionalProperties"}`) {
		t.Fatalf("color = %d %s", rec.Code, rec.Body)
	}
}
