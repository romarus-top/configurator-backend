package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Пустая правка {} объекта вида без правимых полей (Unit.writable = []) ничего не меняет и не
// нарушает список writable: контракт отказывает 422 NOT_SUPPORTED только за поле вне списка
// (../consolem/api/openapi.json:18920). Мок отвечает на {} объектом без изменений, после
// проверки If-Match (../consolem/api/server.js:4683-4698). Раньше бакенд читал такой объект
// из NGP как камеру и отвечал 404.
func TestPatchEmptyNonWritableKind(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	for _, uid := range []string{writeArchive, writeServer} {
		before, version := e.get(t, uid)

		got := e.patch(uid, version, `{}`)
		if got.Code != http.StatusOK {
			t.Fatalf("%s: {} — %d %s, ожидали 200", uid, got.Code, got.Body)
		}
		if etag := strings.Trim(got.Header().Get("ETag"), `"`); etag != version {
			t.Errorf("%s: ETag %q, ожидали прежнюю версию %q", uid, etag, version)
		}
		var body map[string]any
		if err := json.Unmarshal(got.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["uid"] != before["uid"] || body["version"] != before["version"] || body["name"] != before["name"] {
			t.Errorf("%s: ответ %v, ожидали объект без изменений %v", uid, body, before)
		}

		if stale := e.patch(uid, "stale-version", `{}`); stale.Code != http.StatusPreconditionFailed {
			t.Errorf("%s: {} со старой версией — %d %s, ожидали 412", uid, stale.Code, stale.Body)
		}
		if named := e.patch(uid, version, `{"name":"Новое"}`); named.Code != http.StatusUnprocessableEntity ||
			!strings.Contains(named.Body.String(), "NOT_SUPPORTED") {
			t.Errorf("%s: правка имени — %d %s, ожидали 422 NOT_SUPPORTED", uid, named.Code, named.Body)
		}
	}
}
