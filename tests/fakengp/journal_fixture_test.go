package fakengp

import (
	"slices"
	"testing"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/journal"
	"configurator-backend/tests/fakengp/data"
)

// Запись набора с deviceId детектора — событие детектора без исходного канала: origin_ext
// и detector_ext равны его AP. NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:735-757.
func TestSeedJournalDetectorRow(t *testing.T) {
	const detectorUID = "30000013-0073-4000-8000-000000000002"
	st, err := LoadFixtureLayers(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 29, 8, 54, 8, 0, time.UTC)
	// Номер записи не из известных: ветка выбирается по deviceId.
	row := fixtureJournalEntry{
		ID: "c0000999-0000-4000-8000-000000000000", At: at.Format(time.RFC3339),
		DeviceID: detectorUID, Actor: "система", Text: "Детектор сработал: Номера",
	}
	st.journal = nil
	if err := st.seedJournal([]fixtureJournalEntry{row}, 0); err != nil {
		t.Fatal(err)
	}
	if len(st.journal) != 1 {
		t.Fatalf("записей %d, ожидалась 1", len(st.journal))
	}
	record := st.journal[0]
	i := slices.IndexFunc(st.Detectors, func(d Detector) bool { return d.UID == detectorUID })
	if i < 0 {
		t.Fatal("в наборе нет детектора номеров")
	}
	ap := detectorAccessPoint(st.Detectors[i])
	if record.node != st.Detectors[i].NodeUID || record.guid != row.ID || !record.at.Equal(at) {
		t.Fatalf("узел %q, guid %q, время %s", record.node, record.guid, record.at)
	}
	var body eventspb.DetectorEvent
	if err := record.event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	if record.event.GetEventType() != eventspb.EEventType_ET_DetectorEvent ||
		body.GetOriginExt().GetAccessPoint() != ap || body.GetDetectorExt().GetAccessPoint() != ap ||
		body.GetState() != eventspb.DetectorEvent_HAPPENED || body.GetEventType() != "plateRecognized" ||
		!slices.Equal(record.event.GetSubjects(), []string{ap}) {
		t.Fatalf("событие %v, тело %v", record.event, &body)
	}

	entry, ok := journal.Project(record.event, journal.ProjectCtx{DeviceID: func(ap string) string { return "id:" + ap }})
	if !ok || entry.Kind != "det.triggered" || entry.DeviceID != "id:"+ap || entry.CameraID != "" {
		t.Fatalf("проекция = %+v (%v)", entry, ok)
	}
}
