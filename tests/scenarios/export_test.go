package scenarios

// Сценарии A8 плана 2.1, раздел 4.3: выгрузки (ADR-026) на двух экземплярах и поддельном NGP.

import (
	"bytes"
	"crypto/aes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Срок аренды задания и шаг опроса наблюдателя (internal/exports/types.go): прод-сроки, ключа стенда нет.
const (
	exportLease = 30 * time.Second
	exportPoll  = 2 * time.Second
	// exportFileBytes — размер файла подделки (tests/fakengp/export.go, finishExportLocked).
	exportFileBytes = 256*1024 + 17
)

type exportJobView struct {
	ID       string         `json:"id"`
	State    string         `json:"state"`
	Progress map[string]any `json:"progress"`
	Parts    []struct {
		UID   string `json:"uid"`
		State string `json:"state"`
		Code  string `json:"code"`
	} `json:"parts"`
	Files []struct {
		ID        string `json:"id"`
		UID       string `json:"uid"`
		Name      string `json:"name"`
		SizeBytes int64  `json:"sizeBytes"`
		MediaType string `json:"mediaType"`
	} `json:"files"`
	Request map[string]any `json:"request"`
}

// exportBody — выгрузка часа записи камеры: отрезок внутри сетки истории подделки (3 часа записи, час дыры).
func exportBody(key string) map[string]any {
	from := time.Now().UTC().Truncate(4 * time.Hour).Add(-4 * time.Hour).Add(30 * time.Minute)
	return map[string]any{
		"mode": "video", "cameras": []map[string]any{{"uid": recordCamera}}, "format": "mkv", "idempotencyKey": key,
		"periods": []map[string]any{{"from": from.Format(time.RFC3339), "to": from.Add(time.Hour).Format(time.RFC3339)}},
	}
}

func decodeExport(t *testing.T, raw []byte) exportJobView {
	t.Helper()
	var job exportJobView
	if err := json.Unmarshal(raw, &job); err != nil {
		t.Fatalf("задание выгрузки: %v; %s", err, raw)
	}
	return job
}

func createExport(t *testing.T, base string, body map[string]any) exportJobView {
	t.Helper()
	return decodeExport(t, mustDo(t, http.MethodPost, base+"/exports", body, http.StatusAccepted))
}

func getExport(t *testing.T, base, id string) exportJobView {
	t.Helper()
	return decodeExport(t, mustDo(t, http.MethodGet, base+"/exports/"+id, nil, http.StatusOK))
}

func waitExport(t *testing.T, base, id, state string, timeout time.Duration) exportJobView {
	t.Helper()
	var job exportJobView
	eventually(t, timeout, "выгрузка "+id+" не стала "+state, func() bool {
		job = getExport(t, base, id)
		return job.State == state
	})
	return job
}

func (s stand) exportDelay(t *testing.T, d time.Duration) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/export-delay", map[string]any{"ms": d.Milliseconds()}, http.StatusNoContent)
}

func exportEvent(id, eventType string) func(message) bool {
	return func(m message) bool {
		return m.Type() == eventType && m.Data["kind"] == "exportJob" && m.Data["entityId"] == id
	}
}

// onlyFinished ждёт d и проверяет, что второго export.finished задания нет; прочие сообщения допустимы.
func (st *stream) onlyFinished(t *testing.T, id string, d time.Duration) {
	t.Helper()
	deadline := time.After(d)
	for {
		select {
		case msg, ok := <-st.messages:
			if !ok {
				t.Fatalf("поток %s закрылся", st.name)
			}
			if exportEvent(id, "export.finished")(msg) {
				t.Fatalf("поток %s: export.finished пришёл второй раз: %s", st.name, msg)
			}
		case <-deadline:
			return
		}
	}
}

// exportFileURL — адрес файла: после /test/reset экземпляр отдаёт stub:// с настоящим токеном
// (internal/exports/link.go), адрес скачивания собираем из него.
func exportFileURL(t *testing.T, linkBase, downloadBase, id, fileID string) string {
	t.Helper()
	var link struct {
		URL       string    `json:"url"`
		ExpiresAt time.Time `json:"expiresAt"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodPost, linkBase+"/exports/"+id+"/files/"+fileID+"/link", nil, http.StatusOK), &link); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	token := parsed.Query().Get("t")
	if token == "" {
		token = parsed.Query().Get("token")
	}
	if token == "" {
		t.Fatalf("ссылка без токена: %s", link.URL)
	}
	query := url.Values{"expires": {strconv.FormatInt(link.ExpiresAt.Unix(), 10)}, "token": {token}}
	return downloadBase + "/exports/" + id + "/files/" + fileID + "/content?" + query.Encode()
}

func download(t *testing.T, address, byteRange string, want int) []byte {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != want {
		t.Fatalf("скачивание: %d, want %d: %v", resp.StatusCode, want, err)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("Content-Disposition: %q", resp.Header.Get("Content-Disposition"))
	}
	return raw
}

// Жизненный цикл без пароля (строка C/tests/api-export.js:100 в части без пароля): 202, повтор ключа на
// другом экземпляре — то же задание, ход и итог по одному разу в потоках обоих, ссылка A работает на B,
// отмена идущего и удаление (раздел 3.7).
func TestA8ExportLifecycleWithoutPassword(t *testing.T) {
	s := operationStand(t)
	s.exportDelay(t, 3*time.Second)
	streamA, _ := openStream(t, "A", s.a, "", "")
	streamB, _ := openStream(t, "B", s.b, "", "")
	body := exportBody(scenarioName("a8-export"))
	job := createExport(t, s.a, body)
	if job.State != "queued" || len(job.Parts) != 1 || job.Parts[0].UID != recordCamera || job.Parts[0].State != "wait" {
		t.Fatalf("новое задание: %+v", job)
	}
	if same := createExport(t, s.b, body); same.ID != job.ID {
		t.Fatalf("повтор ключа на B: %s, want %s", same.ID, job.ID)
	}
	deadline := time.Now().Add(15 * time.Second)
	for _, st := range []*stream{streamA, streamB} {
		st.waitFor(t, deadline, "export.progress", exportEvent(job.ID, "export.progress"))
		st.waitFor(t, deadline, "export.finished", exportEvent(job.ID, "export.finished"))
	}
	done := waitExport(t, s.b, job.ID, "done", exportPoll)
	if len(done.Files) != 1 || done.Files[0].UID != recordCamera || done.Files[0].SizeBytes != exportFileBytes || done.Parts[0].State != "ok" {
		t.Fatalf("готовое задание: %+v", done)
	}
	streamA.onlyFinished(t, job.ID, 2*exportPoll)
	streamB.onlyFinished(t, job.ID, 100*time.Millisecond)

	address := exportFileURL(t, s.a, s.b, job.ID, done.Files[0].ID)
	whole := download(t, address, "", http.StatusOK)
	if len(whole) != exportFileBytes || !bytes.HasPrefix(whole, []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		t.Fatalf("файл: %d байт", len(whole))
	}
	if part := download(t, address, "bytes=100000-100099", http.StatusPartialContent); !bytes.Equal(part, whole[100000:100100]) {
		t.Fatal("Range не совпал с файлом")
	}
	if code, _ := do(t, http.MethodGet, address+"0", nil); code == http.StatusOK {
		t.Fatal("испорченный токен принят")
	}

	s.exportDelay(t, 10*time.Minute)
	running := createExport(t, s.a, exportBody(scenarioName("a8-cancel")))
	waitExport(t, s.b, running.ID, "running", 5*time.Second)
	cancelled := decodeExport(t, mustDo(t, http.MethodPost, s.b+"/exports/"+running.ID+"/cancel", nil, http.StatusOK))
	if cancelled.State != "cancelled" || cancelled.Parts[0].State != "cancel" {
		t.Fatalf("отмена на B: %+v", cancelled)
	}
	mustDo(t, http.MethodPost, s.a+"/exports/"+running.ID+"/cancel", nil, http.StatusConflict)
	mustDo(t, http.MethodDelete, s.b+"/exports/"+job.ID, nil, http.StatusNoContent)
	mustDo(t, http.MethodGet, s.a+"/exports/"+job.ID, nil, http.StatusNotFound)
	mustDo(t, http.MethodDelete, s.a+"/exports/"+job.ID, nil, http.StatusNotFound)
}

// Экземпляр-владелец задания остановлен или заморожен — второй подхватывает опрос, export.finished
// приходит один раз (ADR-026).
func TestA8ExportTakeoverFinishedOnce(t *testing.T) {
	for _, mode := range []string{"stop", "freeze"} {
		t.Run(mode, func(t *testing.T) {
			s := operationStand(t)
			t.Cleanup(func() {
				s.resumeB(t)
				s.stopB(t)
				s.startB(t)
			})
			s.exportDelay(t, 10*time.Second)
			streamA, _ := openStream(t, "A", s.a, "", "")
			s.resetCalls(t)
			job := createExport(t, s.b, exportBody(scenarioName("a8-takeover")))
			waitExport(t, s.a, job.ID, "running", 5*time.Second)
			var streamB *stream
			if mode == "stop" {
				s.stopB(t)
			} else {
				streamB, _ = openStream(t, "B", s.b, "", "")
				s.pauseB(t)
			}
			lost := time.Now()
			streamA.waitFor(t, lost.Add(exportLease+2*exportPoll+5*time.Second), "export.finished", exportEvent(job.ID, "export.finished"))
			t.Logf("%s: A объявил итог через %s после потери владельца", mode, time.Since(lost).Round(time.Millisecond))
			done := getExport(t, s.a, job.ID)
			if done.State != "done" || len(done.Files) != 1 {
				t.Fatalf("итог после перехвата: %+v", done)
			}
			if got := callsSuffix(t, s, "StartSession"); got != 1 {
				t.Fatalf("сессия выгрузки начата %d раз, want 1", got)
			}
			if mode == "stop" {
				s.startB(t)
				s.warm(t)
				streamB, _ = openStream(t, "B", s.b, "", "")
			} else {
				s.resumeB(t)
				streamB.waitFor(t, time.Now().Add(3*exportPoll), "export.finished", exportEvent(job.ID, "export.finished"))
			}
			streamA.onlyFinished(t, job.ID, 3*exportPoll)
			streamB.onlyFinished(t, job.ID, 100*time.Millisecond)
			if after := getExport(t, s.b, job.ID); after.State != "done" || len(after.Files) != 1 {
				t.Fatalf("прежний владелец испортил задание: %+v", after)
			}
		})
	}
}

// ZIP с паролем открывается верным паролем и не открывается неверным; пароля нет в SharedKV, задании,
// событиях и журнале экземпляров (раздел 3.7).
func TestA8ExportZipPassword(t *testing.T) {
	s := operationStand(t)
	s.exportDelay(t, 0)
	streamA, _ := openStream(t, "A", s.a, "", "")
	password := fmt.Sprintf("a8-secret-%d", time.Now().UnixNano())
	body := exportBody(scenarioName("a8-zip"))
	body["password"] = password
	job := createExport(t, s.a, body)
	finished := streamA.waitFor(t, time.Now().Add(10*time.Second), "export.finished", exportEvent(job.ID, "export.finished"))
	done := waitExport(t, s.b, job.ID, "done", exportPoll)
	if len(done.Files) != 1 || !strings.HasSuffix(done.Files[0].Name, ".zip") || done.Files[0].MediaType != "application/zip" {
		t.Fatalf("файл с паролем: %+v", done.Files)
	}
	archive := download(t, exportFileURL(t, s.a, s.b, job.ID, done.Files[0].ID), "", http.StatusOK)
	if int64(len(archive)) != done.Files[0].SizeBytes {
		t.Fatalf("ZIP %d байт, в задании %d", len(archive), done.Files[0].SizeBytes)
	}
	plain, err := openFirstZIPEntry(archive, password)
	if err != nil || len(plain) != exportFileBytes || !bytes.HasPrefix(plain, []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		t.Fatalf("верный пароль: %d байт, %v", len(plain), err)
	}
	if _, err := openFirstZIPEntry(archive, password+"x"); err == nil {
		t.Fatal("неверный пароль открыл архив")
	}

	secret := []byte(password)
	items := s.kvItems(t)
	if len(items) == 0 {
		t.Fatal("SharedKV пуст: проверять нечего")
	}
	for _, item := range items {
		if bytes.Contains(item.Value, secret) || strings.Contains(item.Key, password) {
			t.Fatalf("пароль в SharedKV: %s", scenarioKVKey(item.Key))
		}
	}
	if raw, _ := json.Marshal(finished.Data); bytes.Contains(raw, secret) {
		t.Fatal("пароль в export.finished")
	}
	if raw, _ := json.Marshal(done.Request); bytes.Contains(raw, secret) {
		t.Fatal("пароль в задании")
	}
	path := os.Getenv("SCENARIO_LOG")
	if path == "" {
		t.Log("SCENARIO_LOG не задан: журнал экземпляров не проверен")
		return
	}
	logs, err := os.ReadFile(path)
	if err != nil || len(logs) == 0 {
		t.Fatalf("журнал стенда %s: %d байт, %v", path, len(logs), err)
	}
	if bytes.Contains(logs, secret) {
		t.Fatal("пароль в журнале экземпляров")
	}
}

// openFirstZIPEntry расшифровывает первую запись WinZip AE-2 независимо от internal/exports.
func openFirstZIPEntry(raw []byte, password string) ([]byte, error) {
	if len(raw) < 30 || binary.LittleEndian.Uint32(raw) != 0x04034b50 || binary.LittleEndian.Uint16(raw[8:]) != 99 {
		return nil, errors.New("нет записи AES")
	}
	size := int(binary.LittleEndian.Uint32(raw[18:]))
	start := 30 + int(binary.LittleEndian.Uint16(raw[26:])) + int(binary.LittleEndian.Uint16(raw[28:]))
	if size < 28 || start+size > len(raw) {
		return nil, errors.New("запись обрезана")
	}
	entry := raw[start : start+size]
	keys, err := pbkdf2.Key(sha1.New, password, entry[:16], 1000, 66)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(keys[64:], entry[16:18]) {
		return nil, errors.New("пароль не совпал")
	}
	cipherText := entry[18 : size-10]
	mac := hmac.New(sha1.New, keys[32:64])
	_, _ = mac.Write(cipherText)
	if !hmac.Equal(mac.Sum(nil)[:10], entry[size-10:]) {
		return nil, errors.New("HMAC не совпал")
	}
	block, err := aes.NewCipher(keys[:32])
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(cipherText))
	var counter, stream [16]byte
	for offset := 0; offset < len(cipherText); offset += len(stream) {
		binary.LittleEndian.PutUint64(counter[:], uint64(offset/len(stream)+1))
		block.Encrypt(stream[:], counter[:])
		for i := offset; i < min(offset+len(stream), len(cipherText)); i++ {
			plain[i] = cipherText[i] ^ stream[i-offset]
		}
	}
	return plain, nil
}
