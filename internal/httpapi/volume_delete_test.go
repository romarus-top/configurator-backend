package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// Хранилище набора one-domain с единственным томом (план 2.1, раздел 3.2: LAST_VOLUME проверяет бакенд,
// NGP удаляет последний том без отказа — стенд-2.1-пробы.md:151).
const (
	lastVolumeStorage = "50000001-0000-4000-8000-000000000000"
	lastVolume        = "60000001-0000-4000-8000-000000000000"
)

func deleteRows(t *testing.T, body string) (done []string, failed map[string]string) {
	t.Helper()
	var out struct {
		Done   []string `json:"done"`
		Failed []struct {
			ID   string `json:"id"`
			Code string `json:"code"`
		} `json:"failed"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("ответ удаления: %v %s", err, body)
	}
	failed = map[string]string{}
	for _, row := range out.Failed {
		failed[row.ID] = row.Code
	}
	return out.Done, failed
}

func TestDeleteLastVolumeRefused(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, lastVolume)
	calls := e.changeCalls()
	rec := deleteURIWithVersion(e.h, "/units/"+lastVolume, version)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "LAST_VOLUME")
	var body struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Field != "/uid" {
		t.Fatalf("field = %q, ответ %s", body.Field, rec.Body)
	}
	if got := e.changeCalls(); got != calls {
		t.Fatalf("ChangeConfig после отказа: %d, было %d", got, calls)
	}
}

func TestDeleteLastVolumeWithStorageGroup(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, volVersion := e.get(t, lastVolume)
	_, archVersion := e.get(t, lastVolumeStorage)
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"last-volume-group","items":[{"id":"`+lastVolume+`","version":"`+volVersion+`"},{"id":"`+lastVolumeStorage+`","version":"`+archVersion+`"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	done, failed := deleteRows(t, rec.Body.String())
	if len(done) != 2 || len(failed) != 0 {
		t.Fatalf("done %v, failed %v", done, failed)
	}
}

func TestDeleteLastVolumeStaleStorage(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, volVersion := e.get(t, lastVolume)
	_, archVersion := e.get(t, lastVolumeStorage)
	rec := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"last-volume-stale","items":[{"id":"`+lastVolume+`","version":"`+volVersion+`"},{"id":"`+lastVolumeStorage+`","version":"`+archVersion+`x"}]}`)
	done, failed := deleteRows(t, rec.Body.String())
	if len(done) != 0 || failed[lastVolume] != "LAST_VOLUME" || failed[lastVolumeStorage] != "VERSION_MISMATCH" {
		t.Fatalf("done %v, failed %v", done, failed)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+lastVolume, ""); got.Code != http.StatusOK {
		t.Fatalf("том удалён: %d", got.Code)
	}
}

func TestOperationLastVolumeStorageStepInvalid(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, volVersion := e.get(t, lastVolume)
	_, archVersion := e.get(t, lastVolumeStorage)
	rec := doReq(e.h, http.MethodPost, "/operations", `{"idempotencyKey":"last-volume-step","items":[{"uid":"`+lastVolume+`","delete":true},{"uid":"`+lastVolumeStorage+`","delete":true,"params":{"wipe":true}}],"expectedVersions":{"`+lastVolume+`":"`+volVersion+`","`+lastVolumeStorage+`":"`+archVersion+`"}}`)
	if rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
		t.Fatalf("operation: %d %s", rec.Code, rec.Body)
	}
	done := e.waitOperation(t, decodeOperation(t, rec.Body.String())["id"].(string))
	items, _ := done["items"].([]any)
	codes := []any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		codes = append(codes, item["code"])
	}
	if len(codes) != 2 || codes[0] != "LAST_VOLUME" || codes[1] != "VALIDATION_FAILED" {
		t.Fatalf("коды шагов: %v (%v)", codes, done)
	}
}

func TestDeleteVolumeKeepFilesParam(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, lastVolumeStorage)
	for _, query := range []string{"keepFiles=yes", "wipe=true"} {
		rec := deleteURIWithVersion(e.h, "/units/"+lastVolumeStorage+"?"+query, version)
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		var body struct {
			Field string `json:"field"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		want := map[string]string{"keepFiles=yes": "keepFiles", "wipe=true": "wipe"}[query]
		if body.Field != want {
			t.Fatalf("%s: field %q", query, body.Field)
		}
	}
	rec := deleteURIWithVersion(e.h, "/units/"+lastVolumeStorage+"?keepFiles=true", version)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("keepFiles=true: %d %s", rec.Code, rec.Body)
	}
	for _, removal := range e.server.Removals() {
		if removal.Props["remove_file"] || removal.Props["erase_volume_data"] {
			t.Fatalf("keepFiles=true, а стирание: %+v", removal)
		}
	}
}

// Без keepFiles файлы удаляются (контракт), а хранилище со стиранием NGP удаляет только без томов
// (ACR-85002, стенд-2.1-пробы.md:151): тома первыми, по одному, потом хранилище.
func TestDeleteStorageErasesVolumesFirst(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, lastVolumeStorage)
	rec := deleteURIWithVersion(e.h, "/units/"+lastVolumeStorage, version)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	removals := e.server.Removals()
	if len(removals) != 2 || removals[0].Type != "ArchiveVolume" || removals[1].Type != "MultimediaStorage" {
		t.Fatalf("порядок удаления: %+v", removals)
	}
	if !removals[0].Props["erase_volume_data"] || !removals[0].Props["remove_file"] {
		t.Fatalf("том без стирания: %+v", removals[0])
	}
}

func TestDeleteObjectsKeepFilesOption(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, lastVolumeStorage)
	odd := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"keep-files-odd","items":[{"id":"`+lastVolumeStorage+`","version":"`+version+`","options":{"keepFiles":"yes"}}]}`)
	if _, failed := deleteRows(t, odd.Body.String()); failed[lastVolumeStorage] != "VALIDATION_FAILED" {
		t.Fatalf("keepFiles не boolean: %s", odd.Body)
	}
	ok := doReq(e.h, http.MethodPost, "/objects/delete", `{"idempotencyKey":"keep-files-ok","items":[{"id":"`+lastVolumeStorage+`","version":"`+version+`","options":{"keepFiles":true}}]}`)
	if done, failed := deleteRows(t, ok.Body.String()); len(done) != 1 || len(failed) != 0 {
		t.Fatalf("keepFiles: %s", ok.Body)
	}
}
