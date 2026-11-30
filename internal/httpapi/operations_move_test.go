package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// ПО-1 (стенд, 2026-11-28): шаг move в POST /operations собирается так же, как POST /units/{uid}/move.
// Раньше Req шага был голой строкой uid домена, parseMove её не разбирал, и шаг всегда кончался
// fail VALIDATION_FAILED (docs/dev-notes/стенд-проверки-находки.md, раздел «Разбор строки…»).
// Тест WebUI «Серверы: групповой перенос…» (../consolem/tests/api-domains.js:185-200) ждёт ok на приёме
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
	// ../consolem/tests/api-domains.js:202-209).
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

// Занятость шага move (передача после ПО-3а): POST /units/{uid}/move писал в шаг TargetID — имя узла
// NGP, а POST /operations — внешний uid сервера. По TargetID строятся захваты отката, повтора и
// retryFailed (operationPlanItems) и holds операции, поэтому откат переноса захватывал ключ имени узла
// и не видел операцию над тем же сервером. Цель шага — внешний uid в обоих путях.
func TestMoveUnitTargetIsExternalUID(t *testing.T) {
	e := newPatchEnvFixture(t, fakengp.Options{}, unitver.Options{}, namedFreeNodePatch(t, "Node9"))
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	server := freeServer(t, idx)
	if server.NGPUID != "hosts/Node9" || server.UID == "Node9" {
		t.Fatalf("свободный сервер: uid %s, NGP %s; ждали hosts/Node9 с внешним uid-хэшем", server.UID, server.NGPUID)
	}
	_, version := e.get(t, server.UID)
	if rec := moveWithVersion(e.h, server.UID, version, `{"parentId":"`+server.DomainID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("приём: %d %s", rec.Code, rec.Body)
	}
	history, err := e.records.ReadHistory(e.ctx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Top) != 1 {
		t.Fatalf("история после переноса: %v, ждали одну операцию", history.Top)
	}
	op, err := e.records.Read(e.ctx, e.conn, history.Top[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(op.Items) != 1 || op.Items[0].Action != "move" || op.Items[0].TargetID != server.UID {
		t.Fatalf("шаг переноса: %+v, ждали move с TargetID %s", op.Items, server.UID)
	}
	for target := range op.Holds {
		if target != server.UID {
			t.Fatalf("holds операции переноса: ключ %q, ждали %s", target, server.UID)
		}
	}
	revert := doReq(e.h, http.MethodPost, "/operations/"+op.ID+"/revert", "")
	if revert.Code != http.StatusAccepted {
		t.Fatalf("откат переноса: %d %s", revert.Code, revert.Body)
	}
	done := e.waitOperation(t, decodeOperation(t, revert.Body.String())["id"].(string))
	item := done["items"].([]any)[0].(map[string]any)
	if done["state"] != "done" || item["state"] != "ok" || item["targetId"] != server.UID {
		t.Fatalf("откат переноса: %+v", done)
	}
	if rec := doReq(e.h, http.MethodGet, "/units/"+server.UID, ""); !strings.Contains(rec.Body.String(), `"allocated":false`) {
		t.Fatalf("после отката сервер не свободен: %s", rec.Body)
	}
}

// namedFreeNodePatch — патч набора: свободный сервер получает имя узла NGP не в форме UUID, как на
// стенде (hosts/Node3). Тогда его внешний uid — хэш uid NGP и не совпадает с именем узла
// (internal/index/build.go, nodeExternalUID).
func namedFreeNodePatch(t *testing.T, name string) []byte {
	t.Helper()
	var doc struct {
		Units []map[string]any `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &doc); err != nil {
		t.Fatal(err)
	}
	renamed := false
	for _, unit := range doc.Units {
		props, _ := unit["properties"].(map[string]any)
		if unit["kind"] == "server" && props["allocated"] == false && !renamed {
			unit["uid"] = name
			renamed = true
		}
	}
	if !renamed {
		t.Fatal("в наборе нет свободного сервера")
	}
	patch, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return patch
}
