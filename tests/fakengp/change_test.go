package fakengp_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func stringChangeProperty(id, value string) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueString{ValueString: value}}
}

func int32ChangeProperty(id string, value int32) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueInt32{ValueInt32: value}}
}

func changeConfig(t *testing.T, e *env, token string, changed ...*configpb.Unit) (*configpb.ChangeConfigResponse, error) {
	t.Helper()
	return e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: changed})
}

func readChangeUnits(t *testing.T, e *env, token string, uids ...string) map[string]*configpb.UnitDescriptor {
	t.Helper()
	return readChangeUnitsMode(t, e, token, 0, uids...)
}

func readChangeUnitsMode(t *testing.T, e *env, token string, mode int32, uids ...string) map[string]*configpb.UnitDescriptor {
	t.Helper()
	stream, err := e.cfg.ListUnitsStream(withToken(token), &configpb.ListUnitsStreamRequest{UnitUids: uids, DisplayMode: mode})
	if err != nil {
		t.Fatalf("ListUnitsStream: %v", err)
	}
	result := map[string]*configpb.UnitDescriptor{}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return result
		}
		if err != nil {
			t.Fatalf("ListUnitsStream.Recv: %v", err)
		}
		for _, unit := range resp.GetUnits() {
			result[unit.GetUid()] = unit
		}
	}
}

func newChangeEnv(t *testing.T, opts fakengp.Options) (*env, string) {
	t.Helper()
	if len(opts.Users) == 0 {
		opts.Users = []fakengp.User{testUser}
	}
	if opts.Password == "" {
		opts.Password = testPassword
	}
	e, server := newEnvWithOptions(t, opts)
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return e, e.login(t).GetTokenValue()
}

func loadedNotifierEnvWithOptions(t *testing.T, opts fakengp.Options) *notifierEnv {
	t.Helper()
	if len(opts.Users) == 0 {
		opts.Users = []fakengp.User{testUser}
	}
	if opts.Password == "" {
		opts.Password = testPassword
	}
	if opts.EventHeartbeat == 0 {
		opts.EventHeartbeat = 15 * time.Millisecond
	}
	e, server := newEnvWithOptions(t, opts)
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	return &notifierEnv{env: e, server: server, client: eventspb.NewDomainNotifierClient(e.conn), token: token}
}

func expectNoEvent(t *testing.T, stream eventStream, cancel context.CancelFunc) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		for {
			packet, err := stream.Recv()
			if err != nil {
				result <- err
				return
			}
			if len(packet.GetItems()) > 0 {
				result <- errors.New("получено неожиданное событие")
				return
			}
		}
	}()
	select {
	case err := <-result:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("событие после пустого изменения: %v", err)
		}
	case <-time.After(60 * time.Millisecond):
	}
	cancel()
}

func TestChangeConfigPartialUpdateAndEventMatchesReadETag(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, _ := n.pull(t, "partial", filters)
	n.awaitActive(t, "partial", filters)
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
	beforeETag := before[fakeDeviceUID].GetConfigEtag()

	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
		Properties: []*configpb.Property{
			stringChangeProperty("display_name", "Изменённая камера"),
			stringChangeProperty("display_id", "55"),
		},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	event := nextConfigChange(t, stream)
	if event.GetName() != fakeDeviceUID || event.GetAction() != eventspb.ConfigChangedEvent_CHANGED ||
		!regexp.MustCompile(`^\d+(\.\d+){4}$`).MatchString(event.GetEtag()) || event.GetEtag() == beforeETag {
		t.Fatalf("событие пакета = %v, прежний etag = %q", event, beforeETag)
	}
	if cameraEvent := decodeCameraEvent(t, nextEvent(t, stream)); cameraEvent.GetId() != cameraUID {
		t.Fatalf("событие топологии = %v", cameraEvent)
	}

	units := readChangeUnits(t, n.env, n.token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
	device := units[fakeDeviceUID]
	channel := units[fakeDeviceUID+"/VideoChannel.0"]
	if device == nil || channel == nil {
		t.Fatalf("после записи units = %v", units)
	}
	if device.GetConfigEtag() != event.GetEtag() || channel.GetConfigEtag() != event.GetEtag() {
		t.Fatalf("etag события %q, устройство %q, канал %q", event.GetEtag(), device.GetConfigEtag(), channel.GetConfigEtag())
	}
	if prop := fakeProperty(channel, "display_name"); prop == nil || prop.GetValueString() != "Изменённая камера" {
		t.Fatalf("display_name после записи = %v", prop)
	}
	if prop := fakeProperty(channel, "display_id"); prop == nil || prop.GetValueString() != "55" {
		t.Fatalf("display_id после записи = %v", prop)
	}
	// З2-1: непустое display_id канала одноканальной камеры NGP показывает как <устройство>.<канал>
	// (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:30-40, стенд — docs/dev-notes/работа/stand_z1.out.txt:1200).
	if camera := findDomainCamera(t, n.env, cameraUID); camera == nil ||
		camera.GetDisplayName() != "Изменённая камера" || camera.GetDisplayId() != "1.55" {
		t.Fatalf("ListCameras после записи = %v", camera)
	}
}

func TestChangeConfigDeviceCredentialsAndEmptyPassword(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: fakeDeviceUID, Type: "DeviceIpint",
		Properties: []*configpb.Property{
			stringChangeProperty("user", "new-user"),
			stringChangeProperty("password", "new-password"),
		},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	device := readChangeUnits(t, e, token, fakeDeviceUID)[fakeDeviceUID]
	if prop := fakeProperty(device, "user"); prop == nil || prop.GetValueString() != "new-user" {
		t.Fatalf("user = %v", prop)
	}
	if prop := fakeProperty(device, "password"); prop == nil || prop.GetValueString() != "new-password" {
		t.Fatalf("password = %v", prop)
	}
	if prop := fakeProperty(device, "useDefaultAuthentication"); prop == nil || prop.GetValueBool() {
		t.Fatalf("useDefaultAuthentication = %v", prop)
	}

	if _, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: fakeDeviceUID, Type: "DeviceIpint",
		Properties: []*configpb.Property{stringChangeProperty("password", "")},
	}); err != nil {
		t.Fatal(err)
	}
	device = readChangeUnits(t, e, token, fakeDeviceUID)[fakeDeviceUID]
	if prop := fakeProperty(device, "password"); prop == nil || prop.GetValueString() != "" {
		t.Fatalf("пустой password = %v", prop)
	}
	if prop := fakeProperty(device, "useDefaultAuthentication"); prop == nil || !prop.GetValueBool() {
		t.Fatalf("useDefaultAuthentication после очистки = %v", prop)
	}
}

func TestChangeConfigMultiChannelDeviceUpdatesBothCameras(t *testing.T) {
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	st := loadOneDomain(t, []byte(`{"stand":{"multiChannel":true}}`))
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	deviceUID := st.Cameras[0].DeviceUID
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: deviceUID, Type: "DeviceIpint",
		Properties: []*configpb.Property{stringChangeProperty("user", "shared-user")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	for i := range st.Cameras[:2] {
		if got := st.Cameras[i].DeviceProps["user"]; got != "shared-user" {
			t.Errorf("user камеры %d = %v", i, got)
		}
	}
	units := readChangeUnitsMode(t, e, token, 0x5, deviceUID, deviceUID+"/VideoChannel.0", deviceUID+"/VideoChannel.1")
	if got := units[deviceUID].GetUnits(); len(got) != 2 || got[0].GetUid() != deviceUID+"/VideoChannel.0" || got[1].GetUid() != deviceUID+"/VideoChannel.1" {
		t.Fatalf("каналы общего DeviceIpint = %v", got)
	}
	etag := units[deviceUID].GetConfigEtag()
	if etag == "" {
		t.Fatal("устройство не получило config_etag")
	}
	for _, uid := range []string{deviceUID + "/VideoChannel.0", deviceUID + "/VideoChannel.1"} {
		if units[uid] == nil || units[uid].GetConfigEtag() != etag {
			t.Errorf("канал %s = %v, etag пакета %q", uid, units[uid], etag)
		}
	}
	streams0 := units[deviceUID+"/VideoChannel.0"].GetUnits()
	streams1 := units[deviceUID+"/VideoChannel.1"].GetUnits()
	if len(streams0) == 0 || len(streams1) == 0 || streams0[0].GetAccessPoint() == streams1[0].GetAccessPoint() {
		t.Fatalf("точки доступа потоков каналов совпали: %v и %v", streams0, streams1)
	}
}

func TestChangeConfigMultipleChangesOnePackageSingleRevision(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, cancel := n.pull(t, "group", includeConfig())
	n.awaitActive(t, "group", includeConfig())
	resp, err := changeConfig(t, n.env, n.token,
		&configpb.Unit{Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: []*configpb.Property{
			stringChangeProperty("display_name", "Групповая правка"),
		}},
		&configpb.Unit{Uid: fakeDeviceUID, Type: "DeviceIpint", Properties: []*configpb.Property{
			stringChangeProperty("user", "group-user"),
		}},
	)
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	event := nextConfigChange(t, stream)
	units := readChangeUnits(t, n.env, n.token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
	if units[fakeDeviceUID].GetConfigEtag() != event.GetEtag() ||
		units[fakeDeviceUID+"/VideoChannel.0"].GetConfigEtag() != event.GetEtag() {
		t.Fatalf("пакет получил разные etag: event=%v units=%v", event, units)
	}
	expectNoEvent(t, stream, cancel)
}

func TestChangeConfigEmptyChangedDoesNothing(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, cancel := n.pull(t, "empty", includeConfig())
	n.awaitActive(t, "empty", includeConfig())
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	resp, err := changeConfig(t, n.env, n.token)
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	if after != before {
		t.Fatalf("etag пустого changed = %q, был %q", after, before)
	}
	expectNoEvent(t, stream, cancel)
}

func TestChangeConfigSameValueGetsNewRevision(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, _ := n.pull(t, "same", includeConfig())
	n.awaitActive(t, "same", includeConfig())
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Главный вход")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	event := nextConfigChange(t, stream)
	after := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	if after == before || after != event.GetEtag() {
		t.Fatalf("etag повтора = %q, был %q, событие %q", after, before, event.GetEtag())
	}
}

func TestChangeConfigUnknownPropertyAndWrongTypeIgnored(t *testing.T) {
	for _, tc := range []struct {
		name  string
		props []*configpb.Property
	}{
		{name: "unknown", props: []*configpb.Property{stringChangeProperty("unknown", "value")}},
		{name: "wrong type", props: []*configpb.Property{int32ChangeProperty("display_name", 42)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := newChangeEnv(t, fakengp.Options{})
			before := readChangeUnits(t, e, token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
			resp, err := changeConfig(t, e, token, &configpb.Unit{
				Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: tc.props,
			})
			if err != nil || len(resp.GetFailed()) != 0 {
				t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
			}
			units := readChangeUnits(t, e, token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
			if units[fakeDeviceUID].GetConfigEtag() == before {
				t.Fatal("неизвестное свойство или неверный тип не изменил ревизию")
			}
			if prop := fakeProperty(units[fakeDeviceUID+"/VideoChannel.0"], "display_name"); prop == nil || prop.GetValueString() != "Главный вход" {
				t.Fatalf("display_name изменился: %v", prop)
			}
		})
	}
}

func TestChangeConfigClearDisplayIDUsesDerivedIdentifier(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_id", "")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	units := readChangeUnits(t, e, token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
	channel := units[fakeDeviceUID+"/VideoChannel.0"]
	if prop := fakeProperty(channel, "display_id"); prop != nil {
		t.Fatalf("сырое display_id не исчезло: %v", prop)
	}
	if channel.GetDisplayId() != "1" || units[fakeDeviceUID].GetDisplayId() != "1" {
		t.Fatalf("производные display_id: канал %q, устройство %q", channel.GetDisplayId(), units[fakeDeviceUID].GetDisplayId())
	}
	if camera := findDomainCamera(t, e, cameraUID); camera == nil || camera.GetDisplayId() != "1" {
		t.Fatalf("ListCameras.display_id = %v", camera)
	}
}

func TestChangeConfigMicrophoneChangesPackageNotCamera(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, _ := n.pull(t, "microphone", includeConfig())
	n.awaitActive(t, "microphone", includeConfig())
	microphoneUID := fakeDeviceUID + "/Microphone.0"
	beforeCamera := findDomainCamera(t, n.env, cameraUID)
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: microphoneUID, Type: "Microphone",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Новый микрофон")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	event := nextConfigChange(t, stream)
	units := readChangeUnits(t, n.env, n.token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0", microphoneUID)
	microphone := units[microphoneUID]
	if microphone == nil || microphone.GetDisplayName() != "Новый микрофон" {
		t.Fatalf("микрофон = %v", microphone)
	}
	for uid, unit := range units {
		if unit.GetConfigEtag() != event.GetEtag() {
			t.Errorf("etag %s = %q, событие %q", uid, unit.GetConfigEtag(), event.GetEtag())
		}
	}
	afterCamera := findDomainCamera(t, n.env, cameraUID)
	if !proto.Equal(beforeCamera, afterCamera) {
		t.Fatalf("карточка камеры изменилась:\n before=%v\n after=%v", beforeCamera, afterCamera)
	}
}

func TestChangeConfigPermissionAndUnavailableFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts fakengp.Options
	}{
		{name: "no device setup", opts: fakengp.Options{NoDeviceSetup: true}},
		{name: "no camera full access", opts: fakengp.Options{NoCameraFullAccess: true}},
		{name: "unavailable node", opts: fakengp.Options{UnavailableNodes: []string{fakeServerUID}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := newChangeEnv(t, tc.opts)
			change := &configpb.Unit{
				Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
				Properties: []*configpb.Property{stringChangeProperty("display_name", "Не должно записаться")},
			}
			resp, err := changeConfig(t, e, token, change)
			if err != nil {
				t.Fatalf("ChangeConfig: %v", err)
			}
			if len(resp.GetFailed()) != 1 || !proto.Equal(resp.GetFailed()[0], change) || len(resp.GetFailedReason()) != 1 ||
				resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN {
				t.Fatalf("ответ отказа = %v", resp)
			}
		})
	}
}

func TestControlDeleteEventUsesPreviousETag(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, _ := n.pull(t, "delete-etag", filters)
	n.awaitActive(t, "delete-etag", filters)
	h := n.server.ControlHandler()
	if rec := postControlPath(t, h, "/control/edit", `{"op":"rename","uid":"`+cameraUID+`","name":"Перед удалением"}`); rec.Code != 200 {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	previous := nextConfigChange(t, stream).GetEtag()
	_ = decodeCameraEvent(t, nextEvent(t, stream))
	if rec := postControlPath(t, h, "/control/edit", `{"op":"delete","uid":"`+cameraUID+`"}`); rec.Code != 200 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	removed := decodeConfigEvent(t, nextEvent(t, stream))
	if removed.GetAction() != eventspb.ConfigChangedEvent_REMOVED || removed.GetEtag() != previous {
		t.Fatalf("etag удаления = %q, прежний = %q", removed.GetEtag(), previous)
	}
}

func TestListUserGlobalPermissionsDeviceSetupSwitch(t *testing.T) {
	for _, tc := range []struct {
		name          string
		noDeviceSetup bool
		want          bool
	}{
		{name: "default", want: true},
		{name: "disabled", noDeviceSetup: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := newChangeEnv(t, fakengp.Options{NoDeviceSetup: tc.noDeviceSetup})
			resp, err := securitypb.NewSecurityServiceClient(e.conn).ListUserGlobalPermissions(withToken(token), &emptypb.Empty{})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, permissions := range resp.GetPermissions() {
				for _, feature := range permissions.GetFeatureAccess() {
					if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP {
						found = true
					}
				}
			}
			if found != tc.want {
				t.Fatalf("FEATURE_ACCESS_DEVICES_SETUP = %v, ожидали %v; permissions=%v", found, tc.want, resp.GetPermissions())
			}
		})
	}
}

func TestCameraAccessSwitch(t *testing.T) {
	for _, tc := range []struct {
		name         string
		noFullAccess bool
		want         securitypb.ECameraAccess
	}{
		{name: "default full", want: securitypb.ECameraAccess_CAMERA_ACCESS_FULL},
		{name: "monitoring", noFullAccess: true, want: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, _ := newChangeEnv(t, fakengp.Options{NoCameraFullAccess: tc.noFullAccess})
			camera := findDomainCamera(t, e, cameraUID)
			if camera == nil || camera.GetCameraAccess() != tc.want {
				t.Fatalf("camera_access = %v, ожидали %v", camera.GetCameraAccess(), tc.want)
			}
		})
	}
}

func TestControlResetPermissionSwitches(t *testing.T) {
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{})
	h := n.server.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","noDeviceSetup":true,"noCameraFullAccess":true}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	resp, err := securitypb.NewSecurityServiceClient(n.env.conn).ListUserGlobalPermissions(withToken(n.token), &emptypb.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	for _, permissions := range resp.GetPermissions() {
		for _, feature := range permissions.GetFeatureAccess() {
			if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP {
				t.Fatal("reset оставил FEATURE_ACCESS_DEVICES_SETUP")
			}
		}
	}
	if camera := findDomainCamera(t, n.env, cameraUID); camera == nil || camera.GetCameraAccess() != securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
		t.Fatalf("camera_access после reset = %v", camera)
	}
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != 200 {
		t.Fatalf("повторный reset: %d %s", rec.Code, rec.Body)
	}
	if camera := findDomainCamera(t, n.env, cameraUID); camera == nil || camera.GetCameraAccess() != securitypb.ECameraAccess_CAMERA_ACCESS_FULL {
		t.Fatalf("camera_access после восстановления = %v", camera)
	}
}

func TestControlEditDirectSet(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field string
		value string
		read  func(*testing.T, *env, string, map[string]*configpb.UnitDescriptor, string)
	}{
		{
			name: "display name", field: "display_name", value: "Прямое имя",
			read: func(t *testing.T, e *env, token string, units map[string]*configpb.UnitDescriptor, etag string) {
				channel := units[fakeDeviceUID+"/VideoChannel.0"]
				if prop := fakeProperty(channel, "display_name"); prop == nil || prop.GetValueString() != "Прямое имя" {
					t.Fatalf("display_name = %v", prop)
				}
				if camera := findDomainCamera(t, e, cameraUID); camera == nil || camera.GetDisplayName() != "Прямое имя" {
					t.Fatalf("ListCameras = %v", camera)
				}
			},
		},
		{
			name: "display id", field: "display_id", value: "77",
			read: func(t *testing.T, _ *env, _ string, units map[string]*configpb.UnitDescriptor, _ string) {
				if prop := fakeProperty(units[fakeDeviceUID+"/VideoChannel.0"], "display_id"); prop == nil || prop.GetValueString() != "77" {
					t.Fatalf("display_id = %v", prop)
				}
			},
		},
		{
			name: "user", field: "user", value: "direct-user",
			read: func(t *testing.T, _ *env, _ string, units map[string]*configpb.UnitDescriptor, _ string) {
				if prop := fakeProperty(units[fakeDeviceUID], "user"); prop == nil || prop.GetValueString() != "direct-user" {
					t.Fatalf("user = %v", prop)
				}
			},
		},
		{
			name: "microphone", field: "Microphone.display_name", value: "Прямой микрофон",
			read: func(t *testing.T, _ *env, _ string, units map[string]*configpb.UnitDescriptor, _ string) {
				microphone := units[fakeDeviceUID+"/Microphone.0"]
				if microphone == nil || microphone.GetDisplayName() != "Прямой микрофон" {
					t.Fatalf("microphone = %v", microphone)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Без полного доступа к камере ChangeConfig отказывает, прямая правка проходит. NoDeviceSetup здесь
			// не годится: без права устройство и канал по uid скрыты, и прочитать итог нельзя (Ч3-1).
			n := loadedNotifierEnvWithOptions(t, fakengp.Options{NoCameraFullAccess: true})
			stream, _ := n.pull(t, "direct-"+tc.field, includeConfig())
			n.awaitActive(t, "direct-"+tc.field, includeConfig())
			body := `{"op":"set","uid":"` + cameraUID + `","field":"` + tc.field + `","value":"` + tc.value + `","direct":true}`
			if rec := postControlPath(t, n.server.ControlHandler(), "/control/edit", body); rec.Code != 200 {
				t.Fatalf("set: %d %s", rec.Code, rec.Body)
			}
			event := nextConfigChange(t, stream)
			uids := []string{fakeDeviceUID, fakeDeviceUID + "/VideoChannel.0", fakeDeviceUID + "/Microphone.0"}
			units := readChangeUnits(t, n.env, n.token, uids...)
			if units[fakeDeviceUID].GetConfigEtag() != event.GetEtag() {
				t.Fatalf("etag чтения %q, событие %q", units[fakeDeviceUID].GetConfigEtag(), event.GetEtag())
			}
			tc.read(t, n.env, n.token, units, event.GetEtag())
		})
	}
}

func TestControlCameraConfigETag(t *testing.T) {
	n := loadedNotifierEnv(t)
	h := n.server.ControlHandler()
	readETag := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/camera?uid="+cameraUID, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /control/camera: %d %s", rec.Code, rec.Body)
		}
		var body struct {
			ConfigETag string `json:"configEtag"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.ConfigETag
	}
	before := readETag()
	if rec := postControlPath(t, h, "/control/edit", `{"op":"set","uid":"`+cameraUID+`","field":"Microphone.display_name","value":"Другой микрофон","direct":true}`); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if after := readETag(); after == "" || after == before {
		t.Fatalf("config_etag микрофона: было %q, стало %q", before, after)
	}
}

func TestControlHoldChange(t *testing.T) {
	n := loadedNotifierEnv(t)
	h := n.server.ControlHandler()
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":true}`); rec.Code != 204 {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })
	type changeResult struct {
		resp *configpb.ChangeConfigResponse
		err  error
	}
	result := make(chan changeResult, 1)
	go func() {
		resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
			Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
			Properties: []*configpb.Property{stringChangeProperty("display_name", "После удержания")},
		})
		result <- changeResult{resp: resp, err: err}
	}()

	deadline := time.Now().Add(time.Second)
	for {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/hold-change", nil))
		var state struct {
			Waiting bool `json:"waiting"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if rec.Code == 200 && state.Waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ChangeConfig не дошёл до удержания")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case got := <-result:
		t.Fatalf("ChangeConfig вернулся до снятия удержания: %+v", got)
	default:
	}
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != 204 {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	select {
	case got := <-result:
		if got.err != nil || len(got.resp.GetFailed()) != 0 {
			t.Fatalf("ChangeConfig после снятия: resp=%v err=%v", got.resp, got.err)
		}
	case <-time.After(time.Second):
		t.Fatal("ChangeConfig не вернулся после снятия удержания")
	}
	units := readChangeUnits(t, n.env, n.token, fakeDeviceUID+"/VideoChannel.0")
	if prop := fakeProperty(units[fakeDeviceUID+"/VideoChannel.0"], "display_name"); prop == nil || prop.GetValueString() != "После удержания" {
		t.Fatalf("display_name = %v", prop)
	}
}

func TestControlHoldChangeAfterApply(t *testing.T) {
	n := loadedNotifierEnv(t)
	h := n.server.ControlHandler()
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":true,"after":true}`); rec.Code != 204 {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })
	type changeResult struct {
		resp *configpb.ChangeConfigResponse
		err  error
	}
	result := make(chan changeResult, 1)
	go func() {
		resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
			Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
			Properties: []*configpb.Property{stringChangeProperty("display_name", "Записано до удержания")},
		})
		result <- changeResult{resp: resp, err: err}
	}()

	deadline := time.Now().Add(time.Second)
	for {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/hold-change", nil))
		var state struct {
			Waiting bool `json:"waiting"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		if rec.Code == 200 && state.Waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ChangeConfig не дошёл до удержания")
		}
		time.Sleep(5 * time.Millisecond)
	}
	units := readChangeUnits(t, n.env, n.token, fakeDeviceUID+"/VideoChannel.0")
	if prop := fakeProperty(units[fakeDeviceUID+"/VideoChannel.0"], "display_name"); prop == nil || prop.GetValueString() != "Записано до удержания" {
		t.Fatalf("при after=true вызов удержан до применения: %v", prop)
	}
	if rec := postControlPath(t, h, "/control/edit", `{"op":"set","uid":"`+cameraUID+`","field":"display_name","value":"Прямой клиент","direct":true}`); rec.Code != http.StatusOK {
		t.Fatalf("прямая правка: %d %s", rec.Code, rec.Body)
	}
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != 204 {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	select {
	case got := <-result:
		if got.err != nil || len(got.resp.GetFailed()) != 0 {
			t.Fatalf("ChangeConfig после снятия: resp=%v err=%v", got.resp, got.err)
		}
	case <-time.After(time.Second):
		t.Fatal("ChangeConfig не вернулся после снятия удержания")
	}
	units = readChangeUnits(t, n.env, n.token, fakeDeviceUID+"/VideoChannel.0")
	if prop := fakeProperty(units[fakeDeviceUID+"/VideoChannel.0"], "display_name"); prop == nil || prop.GetValueString() != "Прямой клиент" {
		t.Fatalf("прямая правка под удержанием потеряна: %v", prop)
	}
}

// Пустой unit_uids в потоке — ни одного сообщения: цикл по порциям не выполняется
// (NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1765-1770). Корень отдаёт
// только унарный ListUnits (:557-558) или поток с явным uid "root" (UnitConfigurator.cpp:20).
// Расхождение найдено на стенде этапа С (docs/dev-notes/работа/stand_probe_root.out.txt).
func TestListUnitsStreamEmptyListSendsNothing(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	if got := readChangeUnits(t, e, token); len(got) != 0 {
		t.Fatalf("пустой список: %d объектов, ожидали 0", len(got))
	}
	got := readChangeUnits(t, e, token, "root")
	if root, ok := got["root"]; !ok || root.GetType() != "root" {
		t.Fatalf("unit_uids=[root]: %v, ожидали корень", got)
	}
}

// В-Б2: право настройки архивов в ListUserGlobalPermissions идёт за выключателем NoArchiveSetup,
// как право устройств за NoDeviceSetup; NGP проверяет FEATURE_ACCESS_ARCHIVES_SETUP по тем же
// глобальным правам ролей (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1026,
// ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1245-1255).
func TestListUserGlobalPermissionsArchiveSetupSwitch(t *testing.T) {
	for _, tc := range []struct {
		name           string
		noArchiveSetup bool
		want           bool
	}{
		{name: "default", want: true},
		{name: "disabled", noArchiveSetup: true, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := newChangeEnv(t, fakengp.Options{NoArchiveSetup: tc.noArchiveSetup})
			resp, err := securitypb.NewSecurityServiceClient(e.conn).ListUserGlobalPermissions(withToken(token), &emptypb.Empty{})
			if err != nil {
				t.Fatal(err)
			}
			found, devices := false, false
			for _, permissions := range resp.GetPermissions() {
				for _, feature := range permissions.GetFeatureAccess() {
					switch feature {
					case securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP:
						found = true
					case securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP:
						devices = true
					}
				}
			}
			if found != tc.want || !devices {
				t.Fatalf("FEATURE_ACCESS_ARCHIVES_SETUP = %v, ожидали %v; DEVICES_SETUP = %v; permissions=%v", found, tc.want, devices, resp.GetPermissions())
			}
		})
	}
}
