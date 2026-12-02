package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// Симптом 5 ADR-024: A правит поле stream камеры, B с устаревшим индексом сразу удаляет этот поток.
// Шаг удаления на B должен прочитать привязку записи свежо из NGP и отказать.
func TestDeleteRecordedStreamOnOtherInstanceReadsFreshBinding(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"Запись","properties":{"res":"640x480","fps":5}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("создание потока: %d %s", rec.Code, rec.Body)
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

	b := e.replica(t, 0)
	b.catchUp(t)
	if got := getOn(t, b.h, patchCamera)["properties"].(map[string]any)["stream"]; got == code {
		t.Fatalf("до правки камера на B уже пишет новый поток %q", code)
	}

	_, cameraVersion := e.get(t, patchCamera)
	if rec := e.patch(patchCamera, cameraVersion, `{"properties":{"stream":"`+code+`"}}`); rec.Code != http.StatusOK {
		t.Fatalf("A: запись по новому потоку: %d %s", rec.Code, rec.Body)
	}
	// GET на B сверил бы камеру с записью и подтянул правку (catchUp): индекс смотрим напрямую, версию берём с A.
	stale, err := b.cache.Current(index.Key{}).Get(patchCamera)
	if err != nil || stale.Properties["stream"] == code {
		t.Fatalf("индекс B уже знает правку A: тест не воспроизводит устаревшее поле (%v)", err)
	}

	version := getOn(t, e.h, uid)["version"].(string)
	rec = deleteWithVersion(b.h, uid, version)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var p struct{ Field string }
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.Field != "/properties/stream" {
		t.Fatalf("B: удаление записываемого потока: %s", rec.Body)
	}
}

func getOn(t *testing.T, h http.Handler, uid string) map[string]any {
	t.Helper()
	rec := doReq(h, http.MethodGet, "/units/"+uid, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", uid, rec.Code, rec.Body)
	}
	var unit map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &unit); err != nil {
		t.Fatal(err)
	}
	return unit
}
