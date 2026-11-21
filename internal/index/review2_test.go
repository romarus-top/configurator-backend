package index

import "testing"

func TestServerUIDMapByName(t *testing.T) {
	previous := newIndex(map[string]Entry{
		"server-external": {UID: "server-external", Kind: "server", Name: "Сервер — Архив"},
		"other":           {UID: "other", Kind: "camera", Name: "Сервер — Архив"},
	}, map[string]string{}, nil)
	got := serverUIDsByName(previous)
	if got["Сервер — Архив"] != "server-external" {
		t.Fatalf("serverUIDsByName = %v", got)
	}
	if serverUIDsByName(nil) != nil {
		t.Fatal("для prev=nil ожидали nil")
	}
}
