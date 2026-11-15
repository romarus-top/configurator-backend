package index

import (
	"reflect"
	"testing"
	"time"
)

func TestDomainSummaryCountsEnabledCameras(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 5, 6, 0, time.UTC)
	for _, test := range []struct {
		name    string
		entries map[string]Entry
		want    Summary
	}{
		{
			name: "связь и выключенные камеры",
			entries: map[string]Entry{
				"online":         summaryCamera("online", "domain-1", true, "online"),
				"offline":        summaryCamera("offline", "domain-1", true, "offline"),
				"unknown":        summaryCamera("unknown", "domain-1", true, "unknown"),
				"disabled":       summaryCamera("disabled", "domain-1", false, "offline"),
				"other-domain":   summaryCamera("other-domain", "domain-2", true, "offline"),
				"server-offline": {UID: "server-offline", Kind: "server", DomainID: "domain-1", Status: Status{Link: "offline"}},
			},
			want: Summary{Total: 3, Offline: 1, Silent: 0, At: time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)},
		},
		{
			name: "только выключенные",
			entries: map[string]Entry{
				"disabled": summaryCamera("disabled", "domain-1", false, "offline"),
			},
			want: Summary{At: time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			idx := newIndex(test.entries, map[string]string{}, nil)
			if got := idx.DomainSummary("domain-1", now); !reflect.DeepEqual(got, test.want) {
				t.Errorf("DomainSummary() = %+v, ожидали %+v", got, test.want)
			}
		})
	}
}

func summaryCamera(uid, domainID string, enabled bool, link string) Entry {
	return Entry{
		UID: uid, Kind: "camera", DomainID: domainID,
		Properties: map[string]any{"enabled": enabled}, Status: Status{Link: link},
	}
}

func TestDomainSummaryRoundCache(t *testing.T) {
	start := time.Date(2026, 11, 15, 12, 5, 0, 0, time.UTC)
	entries := map[string]Entry{
		"camera": summaryCamera("camera", "domain-1", true, "online"),
	}
	idx := newIndex(entries, map[string]string{}, nil)
	first := idx.DomainSummary("domain-1", start)
	updated := idx.WithStatus("camera", Status{Link: "offline"})

	sameRound := start.Add(14 * time.Minute)
	if got := updated.DomainSummary("domain-1", sameRound); !reflect.DeepEqual(got, first) {
		t.Errorf("итог внутри круга = %+v, ожидали прежний %+v", got, first)
	}
	nextRound := start.Add(15 * time.Minute)
	wantNext := Summary{Total: 1, Offline: 1, At: time.Date(2026, 11, 15, 12, 20, 0, 0, time.UTC)}
	if got := updated.DomainSummary("domain-1", nextRound); !reflect.DeepEqual(got, wantNext) {
		t.Errorf("итог нового круга = %+v, ожидали %+v", got, wantNext)
	}

	firstInstance := newIndex(entries, map[string]string{}, nil)
	secondInstance := newIndex(entries, map[string]string{}, nil)
	firstSummary := firstInstance.DomainSummary("domain-1", start)
	secondSummary := secondInstance.DomainSummary("domain-1", start)
	if !reflect.DeepEqual(firstSummary, secondSummary) {
		t.Errorf("два независимых кэша: %+v != %+v", firstSummary, secondSummary)
	}
}
