package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/opstep"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestCreateStorageVolumesKeepDisks(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Два тома","properties":{"storage":"block","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"E","properties":{"disk":"E:","sizeBytes":1024,"mode":"file"}},{"kind":"volume","name":"F","properties":{"disk":"F:","sizeBytes":1024,"mode":"file"}}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("создание томов: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Done[0].Units) != 3 {
		t.Fatalf("ответ: %s", rec.Body)
	}
	for i, want := range []string{"E:", "F:"} {
		volume := response.Done[0].Units[i+1]
		// Т1-2: disk и mode бакенд выводит из пути тома NGP и корней узла.
		properties := volume["properties"].(map[string]any)
		if properties["disk"] != want || properties["mode"] != "file" || properties["dir"] != want {
			t.Errorf("том %d = %#v, ожидали disk и dir %q, mode file", i, properties, want)
		}
	}
}

func TestDeleteUnitRevertNotSupported(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	if rec := deleteWithVersion(e.h, patchCamera, version); rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE: %d %s", rec.Code, rec.Body)
	}
	list := doReq(e.h, http.MethodGet, "/operations", "")
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) == 0 {
		t.Fatalf("операции: %s", list.Body)
	}
	id := page.Items[0]["id"].(string)
	rec := doReq(e.h, http.MethodPost, "/operations/"+id+"/revert", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("revert: %d %s", rec.Code, rec.Body)
	}
	done := e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	item := done["items"].([]any)[0].(map[string]any)
	if item["state"] != "fail" || item["code"] != "NOT_SUPPORTED" {
		t.Fatalf("откат удаления: %+v", item)
	}
}

func TestMoveUnitIgnoresFingerprintAndChecksParent(t *testing.T) {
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
	rec := moveWithVersion(e.h, server.UID, version, `{"parentId":"`+server.DomainID+`","params":{"fingerprint":"ignored"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move с fingerprint: %d %s", rec.Code, rec.Body)
	}
	folder := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"folder","name":"Не домен","domainId":"`+writeDomain+`","properties":{}}]}`)
	var created struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(folder.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	folderID := created.Done[0].Units[0]["uid"].(string)
	_, version = e.get(t, server.UID)
	rec = moveWithVersion(e.h, server.UID, version, `{"parentId":"`+folderID+`"}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "PARENT_MISMATCH")
}

func TestProbeUsesVendorCatalog(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"params":{"ip":"192.0.2.201","port":80,"vendor":"Axis","serverId":"` + writeServer + `"}}`
	rec := doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/actions/probe", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("probe Axis: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Result map[string]any `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || response.Result["model"] != "generic" {
		t.Fatalf("модель Axis: %s", rec.Body)
	}
	body = strings.Replace(body, "Axis", "Noname", 1)
	rec = doReq(e.h, http.MethodPost, "/units/"+patchCamera+"/actions/probe", body)
	// З3-4: Probe с неизвестным brand у NGP — Internal, бакенд отдаёт probeFailed.
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "probeFailed") {
		t.Fatalf("неизвестный производитель: %d %s", rec.Code, rec.Body)
	}
}

func TestFormatVolumeStatesAndBusy(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	control := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(control, httptest.NewRequest(http.MethodPost, "/control/format-duration", strings.NewReader(`{"ms":1500}`)))
	if control.Code != http.StatusNoContent {
		t.Fatalf("format-duration: %d", control.Code)
	}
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
	if rec.Code != http.StatusAccepted {
		t.Fatalf("format: %d %s", rec.Code, rec.Body)
	}
	got := doReq(e.h, http.MethodGet, "/units/"+volume.UID, "")
	var current map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil || current["properties"].(map[string]any)["state"] != "format" {
		t.Fatalf("состояние сразу после format: %d %s", got.Code, got.Body)
	}
	repeat := doReq(e.h, http.MethodPost, "/units/"+volume.UID+"/actions/format", `{}`)
	wantProblem(t, repeat, http.StatusConflict, "BUSY")
	opID := decodeOperation(t, rec.Body.String())["id"].(string)
	e.waitOperation(t, opID)
	got = doReq(e.h, http.MethodGet, "/units/"+volume.UID, "")
	current = map[string]any{}
	if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil {
		t.Fatal(err)
	}
	status := current["status"].(map[string]any)
	observed, _ := status["observed"].(map[string]any)
	if current["properties"].(map[string]any)["state"] != "ready" || observed["usedPercent"] != float64(0) {
		t.Fatalf("после форматирования: %s", got.Body)
	}
}

// Состояние format видно на другом экземпляре: оно читается из захвата записи версии тома,
// а не из индекса экземпляра, принявшего команду (чередователь приёмки шлёт GET на B).
func TestFormatVolumeStateOnOtherInstance(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	control := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(control, httptest.NewRequest(http.MethodPost, "/control/format-duration", strings.NewReader(`{"ms":1500}`)))
	if control.Code != http.StatusNoContent {
		t.Fatalf("format-duration: %d", control.Code)
	}
	other := e.secondInstance(t)
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	volume := blockVolume(t, idx)
	if got := doReq(other, http.MethodGet, "/units/"+volume.UID, ""); got.Code != http.StatusOK {
		t.Fatalf("GET до format: %d %s", got.Code, got.Body)
	}
	rec := doReq(e.h, http.MethodPost, "/units/"+volume.UID+"/actions/format", `{}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("format: %d %s", rec.Code, rec.Body)
	}
	got := doReq(other, http.MethodGet, "/units/"+volume.UID, "")
	var current map[string]any
	if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil || current["properties"].(map[string]any)["state"] != "format" {
		t.Fatalf("состояние на другом экземпляре: %d %s", got.Code, got.Body)
	}
	e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	got = doReq(other, http.MethodGet, "/units/"+volume.UID, "")
	current = map[string]any{}
	if err := json.Unmarshal(got.Body.Bytes(), &current); err != nil || current["properties"].(map[string]any)["state"] != "ready" {
		t.Fatalf("после форматирования на другом экземпляре: %s", got.Body)
	}
}

// Р3-3: object-том больше свободного места NGP не форматирует и отвечает CONFIG_ERROR_UNKNOWN
// «Operation failed». Stepper создаётся на каждый вызов (OperationStepper.stepper), поэтому реестр ответов
// общий: иначе Resolve не видит ответа и ждёт срок Q (на стенде — 120 с).
func TestCreateObjectVolumeNoSpaceFailsFast(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{VolumeFreeBytes: 2 << 30}, unitver.Options{})
	e.operations.Stepper.answers = opstep.NewAnswers().WithWindow(300*time.Millisecond, 50*time.Millisecond)
	body := `{"items":[{"kind":"archive.local","parentId":"` + writeServer + `","name":"Нет места","properties":{"storage":"object","encrypted":false,"retentionDays":14,"provider":null},"children":[{"kind":"volume","name":"E:\\Big","properties":{"disk":"E:","sizeBytes":536870912000,"mode":"dir","dir":"E:\\Big"}}]}]}`
	started := time.Now()
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("создание заняло %v", elapsed)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("создание: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done   []json.RawMessage `json:"done"`
		Failed []struct {
			Code   string         `json:"code"`
			Field  string         `json:"field"`
			Params map[string]any `json:"params"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 0 || len(response.Failed) != 1 {
		t.Fatalf("ответ: %s", rec.Body)
	}
	failed := response.Failed[0]
	if failed.Code != "UPSTREAM_UNAVAILABLE" || failed.Field != "/children/0" || failed.Params["reason"] != "CONFIG_ERROR_UNKNOWN" {
		t.Fatalf("отказ: %+v", failed)
	}
}
