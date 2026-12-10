package fakengp_test

import (
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/tests/fakengp"
)

// С-Н4 (П1-6), стенд П-С-137 (docs/dev-notes/работа/stand_probe_p511lc.out.txt): тестовой factory linecross
// нет; пересечение линии — трекер SceneDescription под видеоканалом и AppDataDetector CrossOneLine под ним.
// Поддетектор — ребёнок трекера в чтении, удаление трекера уносит его.
func TestLineCrossPairLikeStand(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	channel := fakeDeviceUID + "/VideoChannel.0"
	add := func(parent, parentType, unitType, detector string) *configpb.ChangeConfigResponse {
		t.Helper()
		resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
			ForceAddUnits: true,
			Added: []*configpb.Unit{{Uid: parent, Type: parentType, Units: []*configpb.Unit{{
				Type: unitType, Properties: []*configpb.Property{
					stringChangeProperty("detector", detector), stringChangeProperty("display_name", "Линия"),
				},
			}}}},
		})
		if err != nil {
			t.Fatalf("ChangeConfig: %v", err)
		}
		return resp
	}
	if resp := add(channel, "VideoChannel", "AVDetector", "linecross"); len(resp.GetAdded()) != 0 ||
		len(resp.GetFailedReason()) != 1 || resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND {
		t.Fatalf("linecross в factory AVDetector: %v", resp)
	}
	resp := add(channel, "VideoChannel", "AVDetector", "SceneDescription")
	if len(resp.GetAdded()) != 1 {
		t.Fatalf("трекер: %v", resp)
	}
	tracker := resp.GetAdded()[0]
	resp = add(tracker, "AVDetector", "AppDataDetector", "CrossOneLine")
	if len(resp.GetAdded()) != 1 {
		t.Fatalf("поддетектор: %v", resp)
	}
	sub := resp.GetAdded()[0]
	units := readChangeUnitsMode(t, e, token, 0x5, tracker, channel)
	children := units[tracker].GetUnits()
	if len(children) != 1 || children[0].GetUid() != sub || children[0].GetType() != "AppDataDetector" ||
		detectorProperty(children[0], "detector").GetValueString() != "CrossOneLine" {
		t.Fatalf("дети трекера: %v", children)
	}
	for _, child := range units[channel].GetUnits() {
		if child.GetUid() == sub {
			t.Fatalf("поддетектор среди детей видеоканала: %v", child)
		}
	}
	if resp := add(sub, "AppDataDetector", "AppDataDetector", "CrossOneLine"); len(resp.GetAdded()) != 0 {
		t.Fatalf("поддетектор под поддетектором: %v", resp)
	}
	if resp, err := removeTestDetector(t, e, token, tracker); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление трекера: %v %v", resp, err)
	}
	if left := readChangeUnits(t, e, token, tracker, sub); len(left) != 0 {
		t.Fatalf("после удаления трекера: %v", left)
	}
}
