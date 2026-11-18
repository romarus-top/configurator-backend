package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func createStreamForDelete(t *testing.T, e *patchEnv, name string) map[string]any {
	t.Helper()
	rec := doReq(e.h, http.MethodPost, "/units", `{"items":[{"kind":"stream","parentId":"`+patchCamera+`","name":"`+name+`","properties":{"res":"640x480","fps":5}}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create %s: %d %s", name, rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Done[0].Units) != 1 {
		t.Fatalf("ответ создания: %s", rec.Body)
	}
	return response.Done[0].Units[0]
}

func TestCreatedStreamsGetUniqueIDs(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	first := createStreamForDelete(t, e, "Первый")
	second := createStreamForDelete(t, e, "Второй")
	firstID := first["properties"].(map[string]any)["streamId"]
	secondID := second["properties"].(map[string]any)["streamId"]
	if firstID == secondID {
		t.Fatalf("два потока получили streamId %#v", firstID)
	}
}

func TestDeleteNonLastStreamFailurePreserved(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	first := createStreamForDelete(t, e, "Не последний")
	_ = createStreamForDelete(t, e, "Последний")
	uid := first["uid"].(string)
	rec := deleteWithVersion(e.h, uid, first["version"].(string))
	if rec.Code == http.StatusNoContent {
		t.Fatalf("не последний поток удалён: %d %s", rec.Code, rec.Body)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+uid, ""); got.Code != http.StatusOK {
		t.Fatalf("поток не сохранился после отказа: %d %s", got.Code, got.Body)
	}
}

func TestDeleteLastStreamUsesStoredUID(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	stream := createStreamForDelete(t, e, "Последний")
	uid := stream["uid"].(string)
	rec := deleteWithVersion(e.h, uid, stream["version"].(string))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE последнего: %d %s", rec.Code, rec.Body)
	}
	if got := doReq(e.h, http.MethodGet, "/units/"+uid, ""); got.Code != http.StatusNotFound {
		t.Fatalf("GET после DELETE: %d %s", got.Code, got.Body)
	}
	list := doReq(e.h, http.MethodGet, "/units?parentId="+patchCamera+"&kind=stream", "")
	var page struct {
		Items []any `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 2 {
		t.Fatalf("список после DELETE: %s", list.Body)
	}
}
