package sse_test

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/sse"
)

// БД-6 (T-10 на двух пользователях): разница общего индекса (user "") приходит потокам всех
// пользователей, а объект, невидимый пользователю, в его поток не попадает — ни сразу, ни досылкой.
func TestHubSharedChangesRespectVisibility(t *testing.T) {
	const hidden = "camera-x"
	seq := 0
	hub := sse.NewHub(sse.HubOptions{
		Options: sse.Options{NewClientID: func() string { seq++; return "client-" + string(rune('0'+seq)) }},
		Epoch:   "test-epoch",
		UserOf:  func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil },
		VisibleOf: func(r *http.Request) (func(string) bool, error) {
			if r.Header.Get("X-Test-User") != "bob" {
				return nil, nil
			}
			return func(uid string) bool { return uid != hidden }, nil
		},
		AfterFunc: func(_ time.Duration, fn func()) sse.Timer { return fakeTimer{} },
	})
	srv := httptest.NewServer(hub.Handler())
	t.Cleanup(srv.Close)

	_, alice := openHub(t, srv, "alice", "server-1", "")
	nextMessage(t, alice)
	_, bob := openHub(t, srv, "bob", "server-1", "")
	_, hello := nextMessage(t, bob)
	helloID := hello["id"].(string)

	hub.Publish("", []index.Change{
		entityChange(hidden, "v1", hidden, "server-1"),
		entityChange("camera-y", "v1", "camera-y", "server-1"),
		{Type: index.ChangeTreeChanged, Layout: "servers", ParentIDs: []string{hidden, "server-1"}},
		{Type: index.ChangeTreeChanged, Layout: "detectors", ParentIDs: []string{hidden}},
	})

	for _, want := range []string{hidden, "camera-y"} {
		if _, msg := nextMessage(t, alice); msg["entityId"] != want {
			t.Fatalf("Алиса получила %v, ожидали %s", msg, want)
		}
	}
	if _, msg := nextMessage(t, alice); msg["layout"] != "detectors" || !reflect.DeepEqual(msg["parentIds"], []any{hidden}) {
		t.Fatalf("Алиса: tree.changed детекторов = %v", msg)
	}
	if _, msg := nextMessage(t, alice); msg["layout"] != "servers" || !reflect.DeepEqual(msg["parentIds"], []any{hidden, "server-1"}) {
		t.Fatalf("Алиса: tree.changed серверов = %v", msg)
	}

	// Маркер после всех правок: сообщение только о X (tree.changed детекторов) Бобу не уходит,
	// поэтому за tree.changed серверов сразу идёт маркер.
	hub.Publish("bob", []index.Change{entityChange("marker", "v1", "marker", "server-1")})
	checkBob := func(label string, sc *bufio.Scanner) {
		t.Helper()
		if _, msg := nextMessage(t, sc); msg["entityId"] != "camera-y" {
			t.Fatalf("%s: Боб получил %v, ожидали camera-y (X скрыт)", label, msg)
		}
		if _, msg := nextMessage(t, sc); msg["type"] != "tree.changed" || !reflect.DeepEqual(msg["parentIds"], []any{"server-1"}) {
			t.Fatalf("%s: Боб получил %v, ожидали tree.changed без X", label, msg)
		}
		if _, msg := nextMessage(t, sc); msg["entityId"] != "marker" {
			t.Fatalf("%s: Боб получил %v вместо маркера: дошло сообщение только о X", label, msg)
		}
	}
	checkBob("поток", bob)

	_, replay := openHub(t, srv, "bob", "server-1", helloID)
	nextMessage(t, replay)
	checkBob("досылка", replay)
}
