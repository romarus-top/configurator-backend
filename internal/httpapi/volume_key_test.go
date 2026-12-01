package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

const (
	volumeKey1 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	volumeKey2 = "ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
	volumeKey3 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

func createdVolumes(t *testing.T, out map[string]any) []string {
	t.Helper()
	done, _ := out["done"].([]any)
	if len(done) != 1 {
		t.Fatalf("создание: %v", out)
	}
	var uids []string
	for _, unit := range done[0].(map[string]any)["units"].([]any) {
		if unit.(map[string]any)["kind"] == "volume" {
			uids = append(uids, unit.(map[string]any)["uid"].(string))
		}
	}
	return uids
}

func createObjectArchive(t *testing.T, e *patchEnv, key string, volumes ...string) []string {
	t.Helper()
	children := ""
	for i, volume := range volumes {
		if i > 0 {
			children += ","
		}
		children += `{"kind":"volume","name":"E:","properties":` + volume + `}`
	}
	body := `{"idempotencyKey":"volume-key-` + key + `","items":[{"kind":"archive.local","parentId":"` + findServer + `","name":"Шифр ` + key + `",` +
		`"properties":{"storage":"object","encrypted":false,"retentionDays":30,"provider":null},"children":[` + children + `]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return createdVolumes(t, out)
}

func wantReason(t *testing.T, rec interface{ Result() *http.Response }, body []byte, code, field, reason string) {
	t.Helper()
	var got struct {
		Code   string         `json:"code"`
		Field  string         `json:"field"`
		Params map[string]any `json:"params"`
	}
	_ = json.Unmarshal(body, &got)
	if got.Code != code || got.Field != field || got.Params["reason"] != reason && reason != "" {
		t.Fatalf("отказ %s %s %v, хотели %s %s %s", got.Code, got.Field, got.Params, code, field, reason)
	}
}

// api-storage.js:454-484 — PATCH ключа: без ключа — keyRequired, смена у тома с данными — отказ,
// перенесённый том — keyRequired до своего ключа, чужой ключ — keyMismatch.
func TestPatchVolumeKey(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	vols := createObjectArchive(t, e, "a",
		`{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Шифр","encrypted":true,"encryptionKey":"`+volumeKey1+`"}`,
		`{"disk":"F:","sizeBytes":1073741824,"mode":"dir","dir":"F:\\Открытый"}`)
	encrypted, plain := vols[0], vols[1]

	unit, version := e.get(t, plain)
	if !contains(unit["writable"], "encryptionKey") || !contains(unit["writable"], "encrypted") {
		t.Fatalf("writable тома: %v", unit["writable"])
	}
	rec := e.patch(plain, version, `{"properties":{"encrypted":true}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	wantReason(t, rec, rec.Body.Bytes(), "VALIDATION_FAILED", "/properties/encryptionKey", "keyRequired")

	// Записи ещё не сброшены на диск — ключ меняется; правка сбрасывает данные (стенд-2.1-пробы.md:150).
	_, version = e.get(t, encrypted)
	if rec := e.patch(encrypted, version, `{"properties":{"encryptionKey":"`+volumeKey2+`"}}`); rec.Code != http.StatusOK {
		t.Fatalf("смена ключа без данных: %d %s", rec.Code, rec.Body)
	}
	// Данные записаны ключом 1: новый ключ NGP не перешифрует — отказ.
	_, version = e.get(t, encrypted)
	rec = e.patch(encrypted, version, `{"properties":{"encryptionKey":"`+volumeKey3+`"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
	wantReason(t, rec, rec.Body.Bytes(), "NOT_SUPPORTED", "/properties/encryptionKey", "")

	// Перенос: том снят с файлами и подключён новым хранилищем без ключа.
	_, version = e.get(t, encrypted)
	if rec := deleteURIWithVersion(e.h, "/units/"+encrypted+"?keepFiles=true", version); rec.Code != http.StatusNoContent {
		t.Fatalf("удаление с keepFiles: %d %s", rec.Code, rec.Body)
	}
	_, out := createAttach(t, e, "object", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Шифр","attachExisting":true,"encryptionKey":"`+volumeKey3+`"}`)
	if code, field, reason := firstFailedRow(t, out); code != "VALIDATION_FAILED" || field != "/children/0/properties/encryptionKey" || reason != "keyMismatch" {
		t.Fatalf("чужой ключ при подключении: %s %s %s", code, field, reason)
	}
	_, out = createAttach(t, e, "object", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Шифр","attachExisting":true}`)
	moved := createdVolumes(t, out)[0]
	unit, version = e.get(t, moved)
	props, _ := unit["properties"].(map[string]any)
	observed, _ := unit["status"].(map[string]any)["observed"].(map[string]any)
	if props["encrypted"] != true || observed["keyRequired"] != true {
		t.Fatalf("перенесённый том: %v", unit)
	}
	rec = e.patch(moved, version, `{"properties":{"encryptionKey":"`+volumeKey3+`"}}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	wantReason(t, rec, rec.Body.Bytes(), "VALIDATION_FAILED", "/properties/encryptionKey", "keyMismatch")
	if rec := e.patch(moved, version, `{"properties":{"encryptionKey":"`+volumeKey1+`"}}`); rec.Code != http.StatusOK {
		t.Fatalf("свой ключ: %d %s", rec.Code, rec.Body)
	}
	unit, _ = e.get(t, moved)
	if observed, _ := unit["status"].(map[string]any)["observed"].(map[string]any); observed["keyRequired"] != nil {
		t.Fatalf("ключ введён, а keyRequired остался: %v", unit)
	}
}

func contains(list any, want string) bool {
	items, _ := list.([]any)
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
