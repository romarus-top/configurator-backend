package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// ПО-1 (стенд, 2026-11-28): шаг move в POST /operations собирается так же, как POST /units/{uid}/move.
// Раньше Req шага был голой строкой uid домена, parseMove её не разбирал, и шаг всегда кончался
// fail VALIDATION_FAILED (docs/dev-notes/стенд-проверки-находки.md, раздел «Разбор строки…»).
// Тест WebUI «Серверы: групповой перенос…» (../consolem/tests/api-domains.js:157-172) ждёт ok на приёме
// и fail NOT_FOUND на неизвестном домене.
func TestOperationMoveServer(t *testing.T) {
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
	before := ""
	run := func(label, move string) map[string]any {
		t.Helper()
		_, version := e.get(t, server.UID)
		before = version
		body := `{"idempotencyKey":"move-` + label + `","items":[{"uid":"` + server.UID + `","move":` + move +
			`,"params":{}}],"expectedVersions":{"` + server.UID + `":"` + version + `"},"wait":true}`
		rec := doReq(e.h, http.MethodPost, "/operations", body)
		if rec.Code != http.StatusOK && rec.Code != http.StatusAccepted {
			t.Fatalf("%s: POST /operations %d %s", label, rec.Code, rec.Body)
		}
		op := decodeOperation(t, rec.Body.String())
		if op["state"] != "done" {
			op = e.waitOperation(t, op["id"].(string))
		}
		item := op["items"].([]any)[0].(map[string]any)
		if item["targetId"] != server.UID {
			t.Fatalf("%s: targetId = %v, ждали внешний uid %s", label, item["targetId"], server.UID)
		}
		return item
	}
	allocated := func() string {
		rec := doReq(e.h, http.MethodGet, "/units/"+server.UID, "")
		switch {
		case strings.Contains(rec.Body.String(), `"allocated":true`):
			return "true"
		case strings.Contains(rec.Body.String(), `"allocated":false`):
			return "false"
		}
		return rec.Body.String()
	}

	unknown := run("unknown", `"10009999-0000-4000-8000-000000000000"`)
	if unknown["state"] != "fail" || unknown["code"] != "NOT_FOUND" {
		t.Fatalf("неизвестный домен: шаг %+v, ждали fail NOT_FOUND", unknown)
	}
	if got := allocated(); got != "false" {
		t.Fatalf("неизвестный домен: allocated = %s, ждали false", got)
	}

	accept := run("accept", `"`+server.DomainID+`"`)
	if accept["state"] != "ok" {
		t.Fatalf("приём: шаг %+v, ждали ok", accept)
	}
	if got := allocated(); got != "true" {
		t.Fatalf("приём: allocated = %s, ждали true", got)
	}
	// ПО-6: версия шага — версия объекта после шага, как у GET (тест WebUI «Серверы: повтор операции…»,
	// ../consolem/tests/api-domains.js:174-181).
	checkVersion := func(label string, item map[string]any) {
		t.Helper()
		_, after := e.get(t, server.UID)
		if item["version"] != after || after == before {
			t.Fatalf("%s: версия шага %v, GET %s, до шага %s", label, item["version"], after, before)
		}
	}
	checkVersion("приём", accept)

	exclude := run("exclude", `null`)
	if exclude["state"] != "ok" {
		t.Fatalf("исключение: шаг %+v, ждали ok", exclude)
	}
	if got := allocated(); got != "false" {
		t.Fatalf("исключение: allocated = %s, ждали false", got)
	}
	checkVersion("исключение", exclude)
}
