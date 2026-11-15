package sse_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/sse"
)

type fakeTimer struct{}

func (fakeTimer) Stop() bool { return true }

func newHubServer(t *testing.T, watchMax int) (*sse.Hub, *httptest.Server) {
	t.Helper()
	clientSeq := 0
	hub := sse.NewHub(sse.HubOptions{
		Options: sse.Options{
			NewClientID: func() string {
				clientSeq++
				return fmt.Sprintf("client-%d", clientSeq)
			},
			WatchMax: watchMax,
		},
		Epoch: "test-epoch",
		UserOf: func(r *http.Request) (string, error) {
			user := r.Header.Get("X-Test-User")
			if user == "" {
				user = "alice"
			}
			return user, nil
		},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			clientID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/stream/"), "/watch")
			r.SetPathValue("clientId", clientID)
			hub.WatchHandler().ServeHTTP(w, r)
			return
		}
		hub.Handler().ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return hub, srv
}

func openHub(t *testing.T, srv *httptest.Server, user, watch, lastID string) (*http.Response, *bufio.Scanner) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/stream?watch="+watch, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Test-User", user)
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("статус открытия = %d", resp.StatusCode)
	}
	return resp, bufio.NewScanner(resp.Body)
}

func nextMessage(t *testing.T, sc *bufio.Scanner) (string, map[string]any) {
	t.Helper()
	return parse(t, readMessage(t, sc))
}

func entityChange(uid, version string, near ...string) index.Change {
	return index.Change{
		Type: index.ChangeChanged, Kind: "camera", UID: uid, Version: version, Near: near,
	}
}

func putWatch(t *testing.T, srv *httptest.Server, user, clientID, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, srv.URL+"/stream/"+clientID+"/watch", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-User", user)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestHubReplaysOnlyMessagesAfterKnownID(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	first, sc := openHub(t, srv, "alice", "camera-1", "")
	nextMessage(t, sc)
	hub.Publish("alice", []index.Change{entityChange("camera-1", "v1", "camera-1")})
	id1, firstChange := nextMessage(t, sc)
	first.Body.Close()

	hub.Publish("alice", []index.Change{
		entityChange("camera-1", "v2", "camera-1"),
		entityChange("camera-1", "v3", "camera-1"),
	})
	_, replay := openHub(t, srv, "alice", "camera-1", id1)
	_, hello := nextMessage(t, replay)
	if hello["type"] != "stream.hello" {
		t.Fatalf("первое сообщение = %v", hello)
	}
	id2, second := nextMessage(t, replay)
	id3, third := nextMessage(t, replay)
	if second["entityId"] != "camera-1" || second["version"] != "v2" || third["version"] != "v3" {
		t.Fatalf("досылка = %v, %v", second, third)
	}
	if id2 != "test-epoch.2" || id3 != "test-epoch.3" {
		t.Errorf("id досылки = %q, %q", id2, id3)
	}
	if second["at"] == firstChange["at"] && second["version"] == firstChange["version"] {
		t.Error("досылка повторила сообщение Last-Event-ID")
	}
}

// После stream.hello без своих сообщений EventSource переподключается с id приветствия.
// Чужие сообщения в истории не должны превращать такую досылку в stream.reset.
func TestHubReplayAfterHelloIDIgnoresOtherUsersTraffic(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	first, sc := openHub(t, srv, "alice", "camera-1", "")
	helloID, _ := nextMessage(t, sc)
	first.Body.Close()

	hub.Publish("bob", []index.Change{entityChange("camera-9", "v1", "camera-9")})
	hub.Publish("alice", []index.Change{entityChange("camera-1", "v2", "camera-1")})

	_, replay := openHub(t, srv, "alice", "camera-1", helloID)
	nextMessage(t, replay)
	_, msg := nextMessage(t, replay)
	if msg["type"] != "entity.changed" || msg["version"] != "v2" {
		t.Fatalf("после приветствия = %v, ждали досылку entity.changed v2", msg)
	}
}

func TestHubReplayPreservesIDAndTime(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	hub = sse.NewHub(sse.HubOptions{
		Options: sse.Options{Now: func() time.Time { return now }},
		Epoch:   "test-epoch",
		UserOf:  func(*http.Request) (string, error) { return "alice", nil },
	})
	srv = httptest.NewServer(hub.Handler())
	t.Cleanup(srv.Close)
	resp, sc := openHub(t, srv, "alice", "camera-1", "")
	_, hello := nextMessage(t, sc)
	resp.Body.Close()
	now = now.Add(time.Second)
	hub.Publish("alice", []index.Change{entityChange("camera-1", "v1", "camera-1")})
	now = now.Add(time.Second)
	_, replay := openHub(t, srv, "alice", "camera-1", hello["id"].(string))
	nextMessage(t, replay)
	id, msg := nextMessage(t, replay)
	if id != "test-epoch.1" || msg["at"] != "2026-11-15T10:00:01Z" {
		t.Fatalf("досланное сообщение изменило id/at: %v", msg)
	}
}

func TestHubResetOnForeignOrMalformedLastEventID(t *testing.T) {
	for _, lastID := range []string{"other.1", "not-an-id", "test-epoch.nope"} {
		t.Run(lastID, func(t *testing.T) {
			_, srv := newHubServer(t, 200)
			_, sc := openHub(t, srv, "alice", "", lastID)
			nextMessage(t, sc)
			_, msg := nextMessage(t, sc)
			if msg["type"] != "stream.reset" {
				t.Fatalf("второе сообщение = %v, ожидали stream.reset", msg)
			}
		})
	}
}

func TestHubResetWhenLastEventIDOlderThanHistory(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	changes := make([]index.Change, 502)
	for i := range changes {
		changes[i] = entityChange("camera-1", fmt.Sprint(i), "camera-1")
	}
	hub.Publish("alice", changes)
	_, sc := openHub(t, srv, "alice", "camera-1", "test-epoch.1")
	nextMessage(t, sc)
	_, msg := nextMessage(t, sc)
	if msg["type"] != "stream.reset" {
		t.Fatalf("второе сообщение = %v, ожидали stream.reset", msg)
	}
}

func TestHubPutWatchRejectsUnknownElsewhereAndOtherUser(t *testing.T) {
	t.Run("unknown", func(t *testing.T) {
		_, srv := newHubServer(t, 200)
		resp := putWatch(t, srv, "alice", "missing", `{"ids":["camera-1"]}`)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("статус = %d", resp.StatusCode)
		}
	})
	t.Run("elsewhere", func(t *testing.T) {
		hub, srv := newHubServer(t, 200)
		_, sc := openHub(t, srv, "alice", "camera-1", "")
		_, hello := nextMessage(t, sc)
		hub.MarkElsewhere()
		resp := putWatch(t, srv, "alice", hello["clientId"].(string), `{"ids":["camera-2"]}`)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("статус = %d", resp.StatusCode)
		}
	})
	t.Run("other user", func(t *testing.T) {
		_, srv := newHubServer(t, 200)
		_, sc := openHub(t, srv, "alice", "camera-1", "")
		_, hello := nextMessage(t, sc)
		resp := putWatch(t, srv, "bob", hello["clientId"].(string), `{"ids":["camera-2"]}`)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("статус = %d", resp.StatusCode)
		}
	})
}

func TestHubRoutesEntityByNearAndUser(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	_, alice := openHub(t, srv, "alice", "parent-1", "")
	nextMessage(t, alice)
	_, bob := openHub(t, srv, "bob", "parent-1", "")
	nextMessage(t, bob)

	hub.Publish("alice", []index.Change{entityChange("child-1", "a1", "child-1", "parent-1")})
	_, msg := nextMessage(t, alice)
	if msg["type"] != "entity.changed" || msg["entityId"] != "child-1" {
		t.Fatalf("наблюдатель родителя получил %v", msg)
	}

	hub.Publish("bob", []index.Change{entityChange("child-2", "b1", "child-2", "parent-1")})
	_, msg = nextMessage(t, bob)
	if msg["entityId"] != "child-2" {
		t.Fatalf("поток другого пользователя получил чужое событие: %v", msg)
	}
}

func TestHubCoalescesTreeChangesAndUnionsParents(t *testing.T) {
	var flush func()
	hub := sse.NewHub(sse.HubOptions{
		Options: sse.Options{NewClientID: func() string { return "client-1" }},
		Epoch:   "test-epoch",
		UserOf:  func(*http.Request) (string, error) { return "alice", nil },
		AfterFunc: func(_ time.Duration, fn func()) sse.Timer {
			flush = fn
			return fakeTimer{}
		},
	})
	srv := httptest.NewServer(hub.Handler())
	t.Cleanup(srv.Close)
	_, sc := openHub(t, srv, "alice", "camera-1", "")
	nextMessage(t, sc)

	// Первая правка уходит сразу (передний фронт, как эталон), следующие в интервале копятся.
	hub.Publish("alice", []index.Change{{Type: index.ChangeTreeChanged, Layout: "servers", ParentIDs: []string{"s1"}}})
	if _, msg := nextMessage(t, sc); msg["type"] != "tree.changed" || msg["layout"] != "servers" || flush != nil {
		t.Fatalf("первый tree.changed: %v, таймер %v", msg, flush != nil)
	}
	hub.Publish("alice", []index.Change{
		{Type: index.ChangeTreeChanged, Layout: "folders", ParentIDs: []string{"p2", "p1"}},
		{Type: index.ChangeTreeChanged, Layout: "folders", ParentIDs: []string{"p3", "p1"}},
	})
	if flush == nil {
		t.Fatal("таймер tree.changed не создан")
	}
	hub.Publish("alice", []index.Change{entityChange("camera-1", "v1", "camera-1")})
	if _, msg := nextMessage(t, sc); msg["type"] != "entity.changed" {
		t.Fatalf("tree.changed ушёл до таймера: %v", msg)
	}
	flush()
	_, msg := nextMessage(t, sc)
	if msg["type"] != "tree.changed" || msg["layout"] != "folders" {
		t.Fatalf("сообщение = %v", msg)
	}
	wantParents := []any{"p1", "p2", "p3"}
	if !reflect.DeepEqual(msg["parentIds"], wantParents) {
		t.Errorf("parentIds = %v, ожидали %v", msg["parentIds"], wantParents)
	}
}

func TestHubStatusOnlyAddsStatusPayload(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	_, sc := openHub(t, srv, "alice", "camera-1", "")
	nextMessage(t, sc)
	change := entityChange("camera-1", "v1", "camera-1")
	change.StatusOnly = true
	hub.Publish("alice", []index.Change{change})
	_, msg := nextMessage(t, sc)
	if !reflect.DeepEqual(msg["payload"], map[string]any{"status": true}) {
		t.Fatalf("payload = %v", msg["payload"])
	}
}

func TestHubPutWatchReplacesListAndChecksLimit(t *testing.T) {
	hub, srv := newHubServer(t, 1)
	_, sc := openHub(t, srv, "alice", "camera-1", "")
	_, hello := nextMessage(t, sc)
	clientID := hello["clientId"].(string)

	resp := putWatch(t, srv, "alice", clientID, `{"ids":["camera-2"]}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("PUT watch: статус = %d", resp.StatusCode)
	}
	hub.Publish("alice", []index.Change{
		entityChange("camera-1", "old", "camera-1"),
		entityChange("camera-2", "new", "camera-2"),
	})
	_, msg := nextMessage(t, sc)
	if msg["entityId"] != "camera-2" {
		t.Fatalf("watch не заменён: %v", msg)
	}

	resp = putWatch(t, srv, "alice", clientID, `{"ids":["camera-2","camera-3"]}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("сверх предела: статус = %d", resp.StatusCode)
	}
	var p map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p["code"] != "VALIDATION_FAILED" || p["field"] != "ids" {
		t.Errorf("Problem = %v", p)
	}
}

func TestHubPublishAllReachesEveryUser(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	_, alice := openHub(t, srv, "alice", "", "")
	nextMessage(t, alice)
	_, bob := openHub(t, srv, "bob", "", "")
	nextMessage(t, bob)
	hub.PublishAll(sse.Message{"type": "test.reset"})
	for user, sc := range map[string]*bufio.Scanner{"alice": alice, "bob": bob} {
		_, msg := nextMessage(t, sc)
		if msg["type"] != "test.reset" {
			t.Errorf("%s получил %v", user, msg)
		}
	}
}

func TestHubReplays500MessagesWithin100ms(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	resp, sc := openHub(t, srv, "alice", "camera-1", "")
	_, hello := nextMessage(t, sc)
	resp.Body.Close()
	changes := make([]index.Change, 500)
	for i := range changes {
		changes[i] = entityChange("camera-1", fmt.Sprint(i), "camera-1")
	}
	hub.Publish("alice", changes)

	started := time.Now()
	_, replay := openHub(t, srv, "alice", "camera-1", hello["id"].(string))
	nextMessage(t, replay)
	for i := 0; i < 500; i++ {
		_, msg := nextMessage(t, replay)
		if msg["type"] != "entity.changed" || msg["version"] != fmt.Sprint(i) {
			t.Fatalf("сообщение %d = %v", i, msg)
		}
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("досылка 500 сообщений заняла %s, больше 100 мс", elapsed)
	}
}

func TestHubWatchRejectsMalformedBody(t *testing.T) {
	_, srv := newHubServer(t, 200)
	_, sc := openHub(t, srv, "alice", "", "")
	_, hello := nextMessage(t, sc)
	clientID := hello["clientId"].(string)
	for _, body := range []string{`{}`, `{"ids":null}`, `{"ids":[1]}`, `{"ids":[],"extra":true}`, `{"ids":[]} garbage`} {
		resp := putWatch(t, srv, "alice", clientID, body)
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("тело %s: статус = %d", body, resp.StatusCode)
		}
	}
}

func TestHubWatchSuccessHasEmptyBody(t *testing.T) {
	_, srv := newHubServer(t, 200)
	_, sc := openHub(t, srv, "alice", "", "")
	_, hello := nextMessage(t, sc)
	resp := putWatch(t, srv, "alice", hello["clientId"].(string), `{"ids":[]}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("статус = %d", resp.StatusCode)
	}
	var body bytes.Buffer
	if _, err := body.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	if body.Len() != 0 {
		t.Errorf("тело 204 = %q", body.Bytes())
	}
}
