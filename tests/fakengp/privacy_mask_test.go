package fakengp_test

import (
	"regexp"
	"strings"
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func privacyPolygonProperty(points ...[2]float64) *configpb.Property {
	polygon := &primitivepb.SimplePolygon{}
	for _, point := range points {
		polygon.Points = append(polygon.Points, &primitivepb.Point{X: point[0], Y: point[1]})
	}
	return &configpb.Property{Id: "privacy_mask", Value: &configpb.Property_ValueSimplePolygon{ValueSimplePolygon: polygon}}
}

func privacyMaskUnit(points ...[2]float64) *configpb.Unit {
	return &configpb.Unit{Type: "PrivacyMask", Properties: []*configpb.Property{
		privacyPolygonProperty(points...), int32ChangeProperty("privacy_mask_type", 1),
	}}
}

func addPrivacyMask(t *testing.T, e *env, token, channelUID string, unit *configpb.Unit) *configpb.ChangeConfigResponse {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Added: []*configpb.Unit{{
		Uid: channelUID, Type: "VideoChannel", Units: []*configpb.Unit{unit},
	}}})
	if err != nil {
		t.Fatalf("ChangeConfig added PrivacyMask: %v", err)
	}
	return resp
}

func privacyMaskChildren(unit *configpb.UnitDescriptor) []*configpb.UnitDescriptor {
	var result []*configpb.UnitDescriptor
	for _, child := range unit.GetUnits() {
		if child.GetType() == "PrivacyMask" {
			result = append(result, child)
		}
	}
	return result
}

func TestPrivacyMaskAddReadAndConfigEvent(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, cancel := n.pull(t, "privacy-add", filters)
	defer cancel()
	n.awaitActive(t, "privacy-add", filters)
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	before := readChangeUnitsMode(t, n.env, n.token, 5, channelUID)[channelUID]

	resp := addPrivacyMask(t, n.env, n.token, channelUID,
		privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}, [2]float64{0.3, 0.4}))
	if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("ответ добавления = %v", resp)
	}
	maskUID := resp.GetAdded()[0]
	if !strings.HasPrefix(maskUID, channelUID+"/PrivacyMask.") ||
		!regexp.MustCompile(`^[0-9a-fA-F-]{36}$`).MatchString(strings.TrimPrefix(maskUID, channelUID+"/PrivacyMask.")) {
		t.Fatalf("uid маски = %q", maskUID)
	}

	after := readChangeUnitsMode(t, n.env, n.token, 5, channelUID)[channelUID]
	masks := privacyMaskChildren(after)
	if len(masks) != 1 || masks[0].GetUid() != maskUID {
		t.Fatalf("дети PrivacyMask = %v", masks)
	}
	polygon := fakeProperty(masks[0], "privacy_mask").GetValueSimplePolygon()
	if len(polygon.GetPoints()) != 3 || polygon.GetPoints()[0].GetX() != 0.1 || polygon.GetPoints()[0].GetY() != 0.2 {
		t.Fatalf("полигон = %v", polygon)
	}
	if got := fakeProperty(masks[0], "privacy_mask_type").GetValueInt32(); got != 1 {
		t.Fatalf("privacy_mask_type = %d", got)
	}
	event := nextConfigChange(t, stream)
	if event.GetName() != fakeDeviceUID || event.GetEtag() == before.GetConfigEtag() || after.GetConfigEtag() != event.GetEtag() {
		t.Fatalf("событие = %v, etag до %q после %q", event, before.GetConfigEtag(), after.GetConfigEtag())
	}
	// Стенд: запись маски даёт и CameraChangedEvent камеры (З4-1).
	if camera := decodeCameraEvent(t, nextEvent(t, stream)); camera.GetId() != cameraUID {
		t.Fatalf("событие камеры = %v", camera)
	}
	expectNoEvent(t, stream, cancel)
}

func TestPrivacyMaskRejectsTwoPointsAndHundredFirst(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	resp := addPrivacyMask(t, e, token, channelUID,
		privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}))
	if len(resp.GetFailed()) != 1 || resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT {
		t.Fatalf("две точки: %v", resp)
	}
	for i := 0; i < 100; i++ {
		resp = addPrivacyMask(t, e, token, channelUID,
			privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}, [2]float64{0.3, 0.4}))
		if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
			t.Fatalf("маска %d: %v", i+1, resp)
		}
	}
	resp = addPrivacyMask(t, e, token, channelUID,
		privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}, [2]float64{0.3, 0.4}))
	if len(resp.GetFailed()) != 1 || resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT {
		t.Fatalf("101-я маска: %v", resp)
	}
}

func TestPrivacyMaskChangeWithoutTypeResetsDefaultAndRemove(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	resp := addPrivacyMask(t, e, token, channelUID,
		privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}, [2]float64{0.3, 0.4}))
	if len(resp.GetAdded()) != 1 {
		t.Fatalf("добавление = %v", resp)
	}
	maskUID := resp.GetAdded()[0]
	changed, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
		Uid: maskUID, Type: "PrivacyMask", Properties: []*configpb.Property{
			privacyPolygonProperty([2]float64{0.5, 0.5}, [2]float64{0.6, 0.5}, [2]float64{0.6, 0.6}),
		},
	}}})
	if err != nil || len(changed.GetFailed()) != 0 {
		t.Fatalf("изменение = %v, %v", changed, err)
	}
	channel := readChangeUnitsMode(t, e, token, 5, channelUID)[channelUID]
	masks := privacyMaskChildren(channel)
	if len(masks) != 1 || fakeProperty(masks[0], "privacy_mask_type").GetValueInt32() != 0 ||
		fakeProperty(masks[0], "privacy_mask").GetValueSimplePolygon().GetPoints()[0].GetX() != 0.5 {
		t.Fatalf("маска после changed = %v", masks)
	}
	removed, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: maskUID, Type: "PrivacyMask"}}})
	if err != nil || len(removed.GetFailed()) != 0 {
		t.Fatalf("удаление = %v, %v", removed, err)
	}
	channel = readChangeUnitsMode(t, e, token, 5, channelUID)[channelUID]
	if got := privacyMaskChildren(channel); len(got) != 0 {
		t.Fatalf("маски после removed = %v", got)
	}
}

func TestPrivacyMaskFixtureBecomesChannelChild(t *testing.T) {
	st := loadOneDomain(t, nil)
	e := loadedEnvWithStore(t, st)
	token := e.login(t).GetTokenValue()
	deviceUID := fakeDeviceUIDFor(t, st, "30000044-0000-4000-8000-000000000000")
	channel := readChangeUnitsMode(t, e, token, 5, deviceUID+"/VideoChannel.0")[deviceUID+"/VideoChannel.0"]
	masks := privacyMaskChildren(channel)
	if len(masks) != 1 {
		t.Fatalf("маски из набора = %v", masks)
	}
	points := fakeProperty(masks[0], "privacy_mask").GetValueSimplePolygon().GetPoints()
	if len(points) != 4 || points[0].GetX() != 0.62 || points[0].GetY() != 0.08 {
		t.Fatalf("точки маски из набора = %v", points)
	}
}
