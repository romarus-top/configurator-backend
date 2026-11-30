package fakengp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

// Папки набора one-domain: «Цех» и «КПП» — соседи под «Офис на Тверской».
const (
	holdFolderA = "40000006-0000-4000-8000-000000000000"
	holdFolderB = "40000007-0000-4000-8000-000000000000"
)

func waitHoldControl(t *testing.T, h http.Handler) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/hold-change", nil))
		var state struct {
			Waiting bool `json:"waiting"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if state.Waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("вызов не дошёл до удержания")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A6: удержание ChangeGroups — первый вызов ждёт снятия, второй проходит; ChangeConfig не держится.
func TestControlHoldChangeGroups(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	client := groupspb.NewGroupManagerClient(e.conn)
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":true,"method":"ChangeGroups"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })

	first := make(chan error, 1)
	go func() {
		_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
			GroupId: holdFolderA, Name: "Цех", Parent: holdFolderB,
		}}})
		first <- err
	}()
	waitHoldControl(t, h)
	// Второй вызов не ждёт: B под A проходит, пока первый удержан до применения.
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
		GroupId: holdFolderB, Name: "КПП", Parent: holdFolderA,
	}}}); err != nil {
		t.Fatalf("второй ChangeGroups при удержании первого: %v", err)
	}
	select {
	case err := <-first:
		t.Fatalf("первый ChangeGroups вернулся до снятия удержания: %v", err)
	default:
	}
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	select {
	case err := <-first:
		if err == nil {
			t.Fatal("A под B после B под A прошёл: цикл в наборе")
		}
	case <-time.After(time.Second):
		t.Fatal("первый ChangeGroups не вернулся после снятия удержания")
	}
}

// A6: удержание после применения — группа уже перенесена, ответ ждёт снятия.
func TestControlHoldChangeGroupsAfterApply(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	client := groupspb.NewGroupManagerClient(e.conn)
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":true,"after":true,"method":"ChangeGroups"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })
	result := make(chan error, 1)
	go func() {
		_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{ChangedGroupsInfo: []*groupspb.Group{{
			GroupId: holdFolderA, Name: "Цех", Parent: holdFolderB,
		}}})
		result <- err
	}()
	waitHoldControl(t, h)
	if got := reparentGroup(t, client, token, holdFolderA).GetParent(); got != holdFolderB {
		t.Fatalf("при after=true группа не перенесена до удержания: parent=%q", got)
	}
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("ChangeGroups после снятия: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ChangeGroups не вернулся после снятия удержания")
	}
}

func TestControlHoldChangeRejectsUnknownMethod(t *testing.T) {
	_, server := newChangeEnvWithServer(t)
	if rec := postControlPath(t, server.ControlHandler(), "/control/hold-change", `{"on":true,"method":"ListGroups"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("неизвестный method: %d %s", rec.Code, rec.Body)
	}
}

// A6: текущий узел подделки задаётся управлением — iss входа и продления, пустое значение
// возвращает узел по набору.
func TestControlCurrentNodeSetsIssuer(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	h := server.ControlHandler()
	const other = "20000004-0000-4000-8000-000000000000"
	if rec := postControlPath(t, h, "/control/current-node", `{"node":"`+other+`"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("current-node: %d %s", rec.Code, rec.Body)
	}
	if got := fakeTokenIssuer(t, e.login(t).GetTokenValue()); got != other {
		t.Fatalf("iss после смены узла = %q, want %s", got, other)
	}
	if rec := postControlPath(t, h, "/control/current-node", `{"node":""}`); rec.Code != http.StatusNoContent {
		t.Fatalf("current-node сброс: %d %s", rec.Code, rec.Body)
	}
	if got := fakeTokenIssuer(t, e.login(t).GetTokenValue()); got != testNodeUID {
		t.Fatalf("iss после сброса = %q, want %s", got, testNodeUID)
	}
}

func TestControlCurrentNodeRejectsUnknown(t *testing.T) {
	_, server := newChangeEnvWithServer(t)
	if rec := postControlPath(t, server.ControlHandler(), "/control/current-node", `{"node":"Нет такого"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("неизвестный узел: %d %s", rec.Code, rec.Body)
	}
}
