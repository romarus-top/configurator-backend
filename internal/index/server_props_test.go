package index_test

import (
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/unitver"
)

func TestServerStateMapping(t *testing.T) {
	tests := []struct {
		ngpState string
		state    string
		text     string
	}{
		{ngpState: "STARTED", state: "active", text: "Работает"},
		{ngpState: "STOPPED", state: "stopped", text: "Остановлен"},
		{ngpState: "CRASHED", state: "noLink", text: "Нет связи"},
		{ngpState: "FORBIDDEN", state: "noLink", text: "Нет связи"},
	}
	for _, tt := range tests {
		t.Run(tt.ngpState, func(t *testing.T) {
			const uid = "20000001-0000-4000-8000-000000000000"
			idx, err := index.Build(index.Snapshot{
				Domain: index.Domain{UID: "10000001-0000-4000-8000-000000000000"},
				Nodes:  []index.Node{{UID: "hosts/" + uid, ID: uid, Name: "Сервер", Allocated: true, State: tt.ngpState}},
			})
			if err != nil {
				t.Fatal(err)
			}
			entry, err := idx.Get(uid)
			if err != nil {
				t.Fatal(err)
			}
			if entry.Properties["state"] != tt.state || entry.Properties["stateText"] != tt.text {
				t.Fatalf("state = %#v, stateText = %#v; ожидали %q, %q", entry.Properties["state"], entry.Properties["stateText"], tt.state, tt.text)
			}
		})
	}
}

func TestServerPropsUnknownBeforePlatformRead(t *testing.T) {
	const uid = "20000001-0000-4000-8000-000000000000"
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "10000001-0000-4000-8000-000000000000"},
		Nodes:  []index.Node{{UID: "hosts/" + uid, ID: uid, Name: "Сервер", Allocated: true, State: "STARTED"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := idx.Get(uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "logLevel"} {
		if value, ok := entry.Properties[name].(string); !ok || value != "" {
			t.Errorf("%s = %#v, ожидали пустую строку", name, entry.Properties[name])
		}
	}
}

func TestApplyRecordUpdatesServerLogLevel(t *testing.T) {
	entry := index.Entry{Kind: "server", Properties: map[string]any{"logLevel": "INFO"}}
	updated := index.ApplyRecord(entry, unitver.Record{
		Epoch: "aaaa0001", N: 2, Props: map[string]any{"logLevel": "DEBUG"},
	})
	if updated.Properties["logLevel"] != "DEBUG" || updated.Version != "aaaa0001.2" {
		t.Fatalf("запись другого экземпляра: %#v, версия %q", updated.Properties, updated.Version)
	}
}
