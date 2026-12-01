package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// Сервер набора с 13 дисками данных: подделка сеет на каждом файл .afs и папку object-тома (tests/fakengp/found_files.go).
const findServer = "20000001-0000-4000-8000-000000000000"

func findItems(t *testing.T, e *patchEnv, params string) []map[string]any {
	t.Helper()
	rec := doReq(e.h, http.MethodPost, "/kinds/archive.local/actions/findVolumes", `{"params":`+params+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("findVolumes %s: %d %s", params, rec.Code, rec.Body)
	}
	var out struct {
		Result struct {
			Items []map[string]any `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Result.Items
}

// api-archive.js:220 — папка человека: регистр, косая черта и её вид не важны; корень диска — все тома диска.
func TestFindVolumesPath(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	all := findItems(t, e, `{"serverId":"`+findServer+`"}`)
	var file map[string]any
	disks := map[string]int{}
	for _, item := range all {
		disks[item["disk"].(string)]++
		if item["mode"] == "file" && file == nil {
			file = item
		}
		if item["disk"] == "C:" || item["dir"] == `D:\AxxonArchive\Офис` {
			t.Fatalf("системный диск или подключённый том в списке: %v", item)
		}
	}
	if file == nil || len(all) < 4 {
		t.Fatalf("тома: %v", all)
	}
	if file["storage"] != "block" || file["file"] != "Архив 2024.afs" || file["sizeBytes"].(float64) <= 0 {
		t.Fatalf("файл: %v", file)
	}
	disk, dir := file["disk"].(string), file["dir"].(string)
	inDir := findItems(t, e, `{"serverId":"`+findServer+`","path":`+jsonString(dir)+`}`)
	if len(inDir) != 1 || inDir[0]["dir"] != dir {
		t.Fatalf("в папке %s: %v", dir, inDir)
	}
	for _, path := range []string{disk, disk + `\`, strings.ToLower(disk) + "/"} {
		if got := findItems(t, e, `{"serverId":"`+findServer+`","path":`+jsonString(path)+`}`); len(got) != disks[disk] {
			t.Fatalf("корень %q: %d, на диске %d", path, len(got), disks[disk])
		}
	}
	if got := findItems(t, e, `{"serverId":"`+findServer+`","path":`+jsonString(disk+`\Нет такой папки`)+`}`); len(got) != 0 {
		t.Fatalf("пустая папка: %v", got)
	}
	if got := findItems(t, e, `{"serverId":"`+findServer+`","path":""}`); len(got) != len(all) {
		t.Fatalf("пустой path: %d, все %d", len(got), len(all))
	}
	wantProblem(t, doReq(e.h, http.MethodPost, "/kinds/archive.local/actions/findVolumes", `{"params":{}}`), http.StatusUnprocessableEntity, "VALIDATION_FAILED")
}

func TestGenerateKey(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	keys := map[string]bool{}
	for range 2 {
		rec := doReq(e.h, http.MethodPost, "/kinds/volume/actions/generateKey", `{"params":{}}`)
		var out struct {
			Result struct {
				Key string `json:"key"`
			} `json:"result"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(out.Result.Key) {
			t.Fatalf("generateKey: %d %s", rec.Code, rec.Body)
		}
		keys[out.Result.Key] = true
	}
	if len(keys) != 2 {
		t.Fatal("два вызова дали один ключ")
	}
}

func jsonString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func createAttach(t *testing.T, e *patchEnv, storage, volume string) (int, map[string]any) {
	t.Helper()
	body := `{"idempotencyKey":"attach-` + strings.ReplaceAll(volume, `"`, "") + storage + `","items":[{"kind":"archive.local","parentId":"` + findServer + `","name":"С записями",` +
		`"properties":{"storage":"` + storage + `","encrypted":false,"retentionDays":30,"provider":null},"children":[{"kind":"volume","name":"E:","properties":` + volume + `}]}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func firstFailedRow(t *testing.T, out map[string]any) (code, field, reason string) {
	t.Helper()
	failed, _ := out["failed"].([]any)
	if len(failed) == 0 {
		t.Fatalf("нет отказа: %v", out)
	}
	row := failed[0].(map[string]any)
	params, _ := row["params"].(map[string]any)
	code, _ = row["code"].(string)
	field, _ = row["field"].(string)
	reason, _ = params["reason"].(string)
	return code, field, reason
}

// api-archive.js:179-200 — attachExisting: адрес из findVolumes, тип хранения как у хранилища, без форматирования.
func TestAttachExistingVolume(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	const fileVolume = `{"disk":"E:","sizeBytes":1073741824,"mode":"file","dir":"E:\\Axxon","file":"Архив 2024.afs","attachExisting":true}`
	_, out := createAttach(t, e, "block", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Нет","attachExisting":true}`)
	if code, field, reason := firstFailedRow(t, out); code != "VALIDATION_FAILED" || field != "/children/0/properties/attachExisting" || reason != "notFound" {
		t.Fatalf("нет тома: %s %s %s %v", code, field, reason, out)
	}
	_, out = createAttach(t, e, "block", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\AxxonArchive\\Объектный","attachExisting":true}`)
	if code, field, reason := firstFailedRow(t, out); code != "VALIDATION_FAILED" || field != "/children/0/properties/attachExisting" || reason != "storageMismatch" {
		t.Fatalf("объектный у блочного: %s %s %s", code, field, reason)
	}
	_, out = createAttach(t, e, "object", fileVolume)
	if code, _, reason := firstFailedRow(t, out); code != "VALIDATION_FAILED" || reason != "storageMismatch" {
		t.Fatalf("файл .afs у объектного: %s %s", code, reason)
	}
	status, out := createAttach(t, e, "block", fileVolume)
	if failed, _ := out["failed"].([]any); status != http.StatusOK || len(failed) != 0 {
		t.Fatalf("подключение: %d %v", status, out)
	}
	for _, item := range findItems(t, e, `{"serverId":"`+findServer+`","path":"E:\\Axxon"}`) {
		t.Fatalf("подключённый том ещё в findVolumes: %v", item)
	}
}

// api-storage.js:454 — шифрование 1.6: только object-том, ключ обязателен, NGP получает aes_key_hex.
func TestCreateEncryptedVolume(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	const key = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	_, out := createAttach(t, e, "block", `{"disk":"E:","sizeBytes":1073741824,"mode":"file","dir":"E:\\Новый","file":"v.afs","encrypted":true,"encryptionKey":"`+key+`"}`)
	if code, field, _ := firstFailedRow(t, out); code != "NOT_SUPPORTED" || field != "/children/0/properties/encrypted" {
		t.Fatalf("блочный том: %s %s", code, field)
	}
	_, out = createAttach(t, e, "object", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Шифр","encrypted":true}`)
	if code, field, reason := firstFailedRow(t, out); code != "VALIDATION_FAILED" || field != "/children/0/properties/encryptionKey" || reason != "keyRequired" {
		t.Fatalf("без ключа: %s %s %s", code, field, reason)
	}
	status, out := createAttach(t, e, "object", `{"disk":"E:","sizeBytes":1073741824,"mode":"dir","dir":"E:\\Шифр","encrypted":true,"encryptionKey":"`+key+`"}`)
	done, _ := out["done"].([]any)
	if status != http.StatusOK || len(done) != 1 {
		t.Fatalf("создание: %d %v", status, out)
	}
	var volumeUID string
	for _, unit := range done[0].(map[string]any)["units"].([]any) {
		if unit.(map[string]any)["kind"] == "volume" {
			volumeUID = unit.(map[string]any)["uid"].(string)
		}
	}
	got, _ := e.get(t, volumeUID)
	props, _ := got["properties"].(map[string]any)
	secrets, _ := got["secrets"].(map[string]any)
	if props["encrypted"] != true || secrets["encryptionKey"] != true || strings.Contains(fmtJSON(got), key) {
		t.Fatalf("том: %v", got)
	}
}

func fmtJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
