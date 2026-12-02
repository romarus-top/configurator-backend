package sse_test

import (
	"encoding/json"
	"strings"
	"testing"

	"configurator-backend/internal/sse"
)

func TestHubPublishUserExportOnlyAuthor(t *testing.T) {
	hub, srv := newHubServer(t, 200)
	_, alice := openHub(t, srv, "alice", "", "")
	nextMessage(t, alice)
	_, bob := openHub(t, srv, "bob", "", "")
	nextMessage(t, bob)
	hub.PublishUser("alice", sse.Message{"type": "export.finished", "kind": "exportJob", "entityId": "job-1"})
	hub.PublishUser("bob", sse.Message{"type": "test.reset"})
	var msg map[string]any
	lines := readMessage(t, alice)
	if len(lines) != 2 {
		t.Fatalf("SSE = %v", lines)
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &msg); err != nil {
		t.Fatal(err)
	}
	if msg["type"] != "export.finished" {
		t.Fatalf("автор получил %v", msg)
	}
	lines = readMessage(t, bob)
	if len(lines) != 2 {
		t.Fatalf("SSE = %v", lines)
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(lines[1], "data: ")), &msg); err != nil {
		t.Fatal(err)
	}
	if msg["type"] != "test.reset" {
		t.Fatalf("другой пользователь получил %v", msg)
	}
}
