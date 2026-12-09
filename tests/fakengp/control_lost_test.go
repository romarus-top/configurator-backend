package fakengp_test

import (
	"net/http"
	"testing"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// К2: device.lost детектора удаляет его из набора и шлёт ConfigChangedEvent REMOVED подписчикам —
// как удаление детектора через ChangeConfig (removeDetector). Эталон — ../consolem/api/server.js:6611-6613.
func TestControlDeviceLostRemovesDetector(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent)
	stream, _ := n.pull(t, "lost", filters)
	n.awaitActive(t, "lost", filters)
	h := n.server.ControlHandler()
	detector := loadOneDomain(t, nil).Detectors[0]

	if rec := postControlPath(t, h, "/control/events", `{"type":"device.lost","deviceId":"`+detector.UID+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("device.lost: %d %s", rec.Code, rec.Body)
	}
	cfg := decodeConfigEvent(t, nextEvent(t, stream))
	if cfg.GetName() != detector.UID || cfg.GetAction() != eventspb.ConfigChangedEvent_REMOVED {
		t.Fatalf("Cfg после device.lost = %v", cfg)
	}
	if rec := postControlPath(t, h, "/control/events", `{"type":"device.lost","deviceId":"`+detector.UID+`"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("повторный device.lost: %d, ждали 404", rec.Code)
	}
}
