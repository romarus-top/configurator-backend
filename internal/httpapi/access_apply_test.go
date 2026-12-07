package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/sse"
)

func TestApplyHTTP(t *testing.T) {
	e := newAccessWriteEnv(t)
	version := e.version(t, "/access")
	rec := e.call(http.MethodGet, "/access", "", nil)
	var before struct {
		Roles []json.RawMessage `json:"roles"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	var role map[string]any
	for _, raw := range before.Roles {
		var candidate map[string]any
		_ = json.Unmarshal(raw, &candidate)
		if candidate["id"] == "80000003-0000-4000-8000-000000000000" {
			role = candidate
		}
	}
	if role == nil {
		t.Fatal("роль не найдена")
	}
	role["comment"] = "Комментарий через apply"
	body, _ := json.Marshal(map[string]any{
		"version": version,
		"changes": []any{map[string]any{"kind": "role", "id": role["id"], "op": "set", "value": role}},
		"history": []any{map[string]any{"text": "Изменён комментарий", "roleId": role["id"]}}, "cellHistory": []any{},
	})
	rec = e.call(http.MethodPost, "/access/apply", string(body), nil)
	var result access.ApplyResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &result) != nil || !result.Applied || result.Access == nil {
		t.Fatalf("POST /access/apply: %d %s", rec.Code, rec.Body)
	}
	if result.Access.Version == version || rec.Header().Get("ETag") != `"`+result.Access.Version+`"` {
		t.Fatalf("version=%q ETag=%q", result.Access.Version, rec.Header().Get("ETag"))
	}
	if got := e.version(t, "/access"); got != result.Access.Version {
		t.Fatalf("GET после apply: %q, ждём %q", got, result.Access.Version)
	}
	rec = e.call(http.MethodPost, "/access/apply", string(body), nil)
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("старая версия: %d %s", rec.Code, rec.Body)
	}
	rec = e.call(http.MethodGet, "/access/history?limit=1", "", nil)
	var history struct {
		Items []struct {
			Actor string `json:"actor"`
			Text  string `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &history); err != nil || len(history.Items) != 1 || history.Items[0].Actor != "root" || history.Items[0].Text != "Изменён комментарий" {
		t.Fatalf("история: %+v, %v", history, err)
	}
	rec = e.call(http.MethodGet, "/reference", "", nil)
	var reference struct {
		Capabilities struct {
			Operations []string `json:"operations"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &reference)
	if !slices.Contains(reference.Capabilities.Operations, "applyAccess") {
		t.Fatal("applyAccess не объявлен")
	}
}

type accessEventRecorder struct{ messages []sse.Message }

func (r *accessEventRecorder) PublishAll(message sse.Message) {
	r.messages = append(r.messages, message)
}

func TestAccessPollPublishesOtherInstance(t *testing.T) {
	e := newAccessWriteEnv(t)
	service := access.New(e.conn, e.conn, e.system)
	events := &accessEventRecorder{}
	service.Publisher = events
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	version := e.version(t, "/access")
	var rootID string
	if err := e.system(t.Context(), func(ctx context.Context) error {
		page, err := e.conn.Users(ctx, ngp.UserPage{PageSize: 500})
		for _, user := range page.Users {
			if user.Login == "root" {
				rootID = user.ID
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	writer := access.New(e.conn, e.conn, e.system)
	if err := e.system(t.Context(), func(ctx context.Context) error {
		_, err := writer.Apply(ctx, ngp.Session{UserID: rootID, Login: "root"}, access.ApplyRequest{Version: version, Changes: []access.Change{}, History: []json.RawMessage{}, CellHistory: []json.RawMessage{}}, handlerTestIndex(t))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(events.messages) != 0 {
		t.Fatal("чужая запись опубликована до опроса")
	}
	if err := service.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(events.messages) != 1 || events.messages[0]["kind"] != "access" || events.messages[0]["type"] != "entity.changed" {
		t.Fatalf("чужое событие: %+v", events.messages)
	}
}

func TestApplyHTTPUsesFixtureReference(t *testing.T) {
	e := newAccessWriteEnvFixture(t, `{"reference":{"access":{"levels":{"cam":["FORBID","MON","FULL"]}}}}`)
	version := e.version(t, "/access")
	if err := e.system(t.Context(), func(ctx context.Context) error {
		records, err := e.conn.KVGet(ctx, []ngp.KVRecord{{Key: access.ReferenceKey}}, false)
		if err != nil {
			return err
		}
		if len(records) != 1 || !strings.Contains(string(records[0].Value), `"cam":["FORBID","MON","FULL"]`) {
			t.Fatalf("засев reference: %+v", records)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	page, err := handlerTestIndex(t).List(index.Filter{Kinds: []string{"camera"}}, "", 1)
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("камера для roleObject: %+v, %v", page, err)
	}
	objectID := page.Items[0].Entry.UID
	body, _ := json.Marshal(map[string]any{
		"version": version,
		"changes": []any{map[string]any{"kind": "roleObject", "id": "80000002-0000-4000-8000-000000000000", "op": "set", "value": map[string]any{
			"objectId": objectID, "levels": map[string]string{"cam": "ONLY_ARCHIVE"},
		}}},
		"history": []any{}, "cellHistory": []any{},
	})
	rec := e.call(http.MethodPost, "/access/apply", string(body), nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "NOT_SUPPORTED") {
		t.Fatalf("уровень вне reference текущего набора: %d %s", rec.Code, rec.Body)
	}
}
