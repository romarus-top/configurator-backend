package index

import (
	"testing"

	"configurator-backend/internal/extid"
)

// Источник кассы: TextEventSource устройства NGP → вид eventsrc верхнего уровня (план 2.1, X9).
func TestTextEventSourceIsEventsrc(t *testing.T) {
	snapshot := testSnapshot()
	const source = "hosts/server/DeviceIpint.7/TextEventSource.0"
	snapshot.TextSources = []TextSource{{UID: source, DeviceUID: "hosts/server/DeviceIpint.7", NodeUID: testNodeUID, Name: "Касса 1", Enabled: true}}
	idx := buildTestIndex(t, snapshot)
	entry := getTestEntry(t, idx, extid.FromNGP(source))
	if entry.Kind != "eventsrc" || entry.Name != "Касса 1" || entry.ParentID != "" {
		t.Fatalf("eventsrc = %+v", entry)
	}
	if entry.NGPUID != "hosts/server/DeviceIpint.7/SourceEndpoint.textEvent:0" {
		t.Fatalf("точка журнала = %q", entry.NGPUID)
	}
	server := getTestEntry(t, idx, extid.FromNGP(testNodeUID))
	if entry.Properties["serverId"] != server.UID || entry.Properties["enabled"] != true {
		t.Fatalf("свойства = %v", entry.Properties)
	}
}

func TestTextEventSourceAccessPoint(t *testing.T) {
	for uid, want := range map[string]string{
		"hosts/N/DeviceIpint.7/TextEventSource.0":  "hosts/N/DeviceIpint.7/SourceEndpoint.textEvent:0",
		"hosts/N/DeviceIpint.7/TextEventSource.12": "hosts/N/DeviceIpint.7/SourceEndpoint.textEvent:12",
		"hosts/N/DeviceIpint.7/Other.1":            "",
	} {
		if got := textSourceAccessPoint(uid); got != want {
			t.Errorf("textSourceAccessPoint(%q) = %q, хотели %q", uid, got, want)
		}
	}
}
