package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestRunEditCommands(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantPath string
		wantBody map[string]any
	}{
		{name: "rename", args: []string{"rename", "cam-1", "Новое имя"}, wantPath: "/control/edit", wantBody: map[string]any{"op": "rename", "uid": "cam-1", "name": "Новое имя"}},
		{name: "disable", args: []string{"disable", "cam-1"}, wantPath: "/control/edit", wantBody: map[string]any{"op": "disable", "uid": "cam-1", "name": ""}},
		{name: "enable", args: []string{"enable", "cam-1"}, wantPath: "/control/edit", wantBody: map[string]any{"op": "enable", "uid": "cam-1", "name": ""}},
		{name: "delete", args: []string{"delete", "cam-1"}, wantPath: "/control/edit", wantBody: map[string]any{"op": "delete", "uid": "cam-1", "name": ""}},
		{name: "signal off", args: []string{"signal", "cam-1", "off"}, wantPath: "/control/events", wantBody: map[string]any{"type": "device.signal", "deviceId": "cam-1", "online": false}},
		{name: "break", args: []string{"break", "2000"}, wantPath: "/control/events/break", wantBody: map[string]any{"ms": float64(2000)}},
		{name: "signal on", args: []string{"signal", "cam-1", "on"}, wantPath: "/control/events", wantBody: map[string]any{"type": "device.signal", "deviceId": "cam-1", "online": true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			var gotBody map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				if r.Method != http.MethodPost {
					t.Errorf("метод = %s, want POST", r.Method)
				}
				if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
					t.Errorf("тело: %v", err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte("{}"))
			}))
			defer server.Close()

			args := append([]string{"--control", strings.TrimPrefix(server.URL, "http://")}, tc.args...)
			if err := runEdit(args, server.Client(), io.Discard); err != nil {
				t.Fatalf("runEdit: %v", err)
			}
			if gotPath != tc.wantPath || !reflect.DeepEqual(gotBody, tc.wantBody) {
				t.Fatalf("запрос = %s %v, want %s %v", gotPath, gotBody, tc.wantPath, tc.wantBody)
			}
		})
	}
}

func TestDiscoveryTimingFlags(t *testing.T) {
	cfg, err := parseServerFlags([]string{"--discovery-reader-linger", "50ms", "--discovery-watchdog", "100ms"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.discoveryReaderLinger.Milliseconds() != 50 || cfg.discoveryWatchdog.Milliseconds() != 100 {
		t.Fatalf("сроки поиска = %v, %v", cfg.discoveryReaderLinger, cfg.discoveryWatchdog)
	}
}
