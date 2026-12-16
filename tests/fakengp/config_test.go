package fakengp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	fakeDomainUID         = "10000001-0000-4000-8000-000000000000"
	fakeServerUID         = "20000001-0000-4000-8000-000000000000"
	fakeDeviceUID         = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1"
	fakeSecondDeviceUID   = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.2"
	fakeStorageUID        = "50000001-0000-4000-8000-000000000000"
	fakeNetworkStorageUID = "50000009-0000-4000-8000-000000000000"
	fakeVolumeUID         = "60000001-0000-4000-8000-000000000000"
	fakeNetworkVolumeUID  = "60000022-0000-4000-8000-000000000000"
)

func loadedEnvWithStore(t *testing.T, st *fakengp.Store) *env {
	t.Helper()
	e, s := newEnvServer(t)
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	return e
}

func listFakeUnits(t *testing.T, e *env, token string, mode int32, uids ...string) *configpb.ListUnitsResponse {
	t.Helper()
	resp, err := e.cfg.ListUnits(withToken(token), &configpb.ListUnitsRequest{
		UnitUids:    uids,
		DisplayMode: mode,
	})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func fakeProperty(unit *configpb.UnitDescriptor, id string) *configpb.PropertyDescriptor {
	for _, prop := range unit.GetProperties() {
		if prop.GetId() == id {
			return prop
		}
	}
	return nil
}

func fakeTrait(unit *configpb.UnitDescriptor, id string) *configpb.PropertyDescriptor {
	for _, trait := range unit.GetTraits() {
		if trait.GetId() == id {
			return trait
		}
	}
	return nil
}

func fakeChild(unit *configpb.UnitDescriptor, uid string) *configpb.UnitDescriptor {
	for _, child := range unit.GetUnits() {
		if child.GetUid() == uid {
			return child
		}
	}
	return nil
}

func fakeChildUIDs(unit *configpb.UnitDescriptor) []string {
	var uids []string
	for _, child := range unit.GetUnits() {
		uids = append(uids, child.GetUid())
	}
	return uids
}

func fakeDeviceUIDFor(t *testing.T, st *fakengp.Store, videoAP string) string {
	t.Helper()
	for _, camera := range st.Cameras {
		if camera.VideoAP == videoAP {
			return camera.DeviceUID
		}
	}
	t.Fatalf("камера %s не найдена в наборе", videoAP)
	return ""
}

func fakeHasSecretAttribute(prop *configpb.PropertyDescriptor) bool {
	for _, attr := range prop.GetAttributes() {
		if attr.GetSecret() != nil {
			return true
		}
	}
	return false
}

func TestFakeDomainUIDIsFixtureUID(t *testing.T) {
	st := loadOneDomain(t, nil)
	e := loadedEnvWithStore(t, st)
	tok := e.login(t).GetTokenValue()

	resp := listFakeUnits(t, e, tok, 0)
	root := resp.GetUnits()[0]
	domain := root.GetUnits()[0]
	if domain.GetUid() != fakeDomainUID {
		t.Fatalf("uid домена = %q, want %q", domain.GetUid(), fakeDomainUID)
	}
	if len(domain.GetUnits()) != 12 {
		t.Fatalf("распределённых узлов = %d, want 12", len(domain.GetUnits()))
	}
	allocated := make(map[string]bool)
	for _, unit := range st.Units {
		if unit.Kind == "server" && unit.Props["allocated"] == true {
			allocated[unit.UID] = true
		}
	}
	for _, node := range domain.GetUnits() {
		// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233 — uid узла домена hosts/<имя>.
		if !allocated[strings.TrimPrefix(node.GetUid(), "hosts/")] {
			t.Errorf("в домен попал нераспределённый узел %q", node.GetUid())
		}
		if !node.GetStripped() || len(node.GetUnits()) != 0 {
			t.Errorf("узел %q должен быть укороченным и без детей", node.GetUid())
		}
	}
}

func TestFakeNodeChildrenRespectMask(t *testing.T) {
	st := loadOneDomain(t, nil)
	e := loadedEnvWithStore(t, st)
	tok := e.login(t).GetTokenValue()
	disabledUID := fakeDeviceUIDFor(t, st, "30000041-0000-4000-8000-000000000000")

	t.Run("children_only", func(t *testing.T) {
		resp := listFakeUnits(t, e, tok, 0x4, fakeServerUID)
		node := resp.GetUnits()[0]
		if len(node.GetUnits()) == 0 {
			t.Fatal("у узла нет детей")
		}
		var device, storage, detector bool
		for _, child := range node.GetUnits() {
			if !child.GetStripped() {
				t.Errorf("ребёнок %q не укорочен", child.GetUid())
			}
			if len(child.GetProperties()) != 0 || len(child.GetTraits()) != 0 {
				t.Errorf("у ребёнка %q есть свойства при маске 0x4", child.GetUid())
			}
			switch child.GetType() {
			case "DeviceIpint":
				device = true
			case "MultimediaStorage":
				storage = true
			case "AVDetector":
				detector = true
			}
		}
		if !device || !storage || !detector {
			t.Fatalf("типы детей: device=%v storage=%v detector=%v", device, storage, detector)
		}
		if fakeChild(node, fakeDeviceUID) == nil {
			t.Fatalf("нет устройства %q", fakeDeviceUID)
		}
	})

	t.Run("children_and_properties", func(t *testing.T) {
		resp := listFakeUnits(t, e, tok, 0x5, fakeServerUID)
		node := resp.GetUnits()[0]
		device := fakeChild(node, fakeDeviceUID)
		if device == nil {
			t.Fatalf("нет устройства %q", fakeDeviceUID)
		}
		for _, tc := range []struct {
			id    string
			value string
		}{
			{id: "address", value: "192.168.1.21"},
			{id: "vendor", value: "Hikvision"},
			{id: "model", value: "DS-2CD2143G2"},
			{id: "display_id", value: "1"},
			{id: "display_name", value: "Главный вход"},
		} {
			prop := fakeProperty(device, tc.id)
			if prop == nil || prop.GetValueString() != tc.value {
				t.Errorf("свойство %q не совпадает с набором", tc.id)
			}
		}
		if prop := fakeProperty(device, "port"); prop == nil || prop.GetValueInt32() != 80 {
			t.Error("port != 80")
		}
		if fakeProperty(device, "enabled") != nil {
			t.Error("у укороченного устройства есть свойство enabled")
		}
		disabled := fakeChild(node, disabledUID)
		if disabled == nil || disabled.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_INACTIVE {
			t.Error("выключенное устройство не передало INACTIVE через status")
		}
		if trait := fakeTrait(fakeChild(node, st.Detectors[0].UID), "camera_ref"); trait == nil || trait.GetValueString() != cameraUID {
			t.Error("у детектора нет traits.camera_ref видеоканала")
		}

		again := listFakeUnits(t, e, tok, 0x5, fakeServerUID)
		if !reflect.DeepEqual(fakeChildUIDs(node), fakeChildUIDs(again.GetUnits()[0])) {
			t.Fatal("порядок детей узла меняется между запросами")
		}
	})

	t.Run("properties_only", func(t *testing.T) {
		resp := listFakeUnits(t, e, tok, 0x1, fakeServerUID)
		if len(resp.GetUnits()[0].GetUnits()) != 0 {
			t.Fatal("дети вернулись без бита 0x4")
		}
	})
}

func TestFakeFullDeviceHasCredentials(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp := listFakeUnits(t, e, tok, 0, fakeDeviceUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %d, not_found = %v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	device := resp.GetUnits()[0]
	if device.GetUid() != fakeDeviceUID || device.GetType() != "DeviceIpint" || device.GetStripped() {
		t.Fatalf("неверное полное описание устройства: uid=%q type=%q stripped=%v", device.GetUid(), device.GetType(), device.GetStripped())
	}
	if prop := fakeProperty(device, "enabled"); prop == nil || !prop.GetValueBool() {
		t.Error("enabled != true")
	}
	if prop := fakeProperty(device, "user"); prop == nil || prop.GetValueString() != "fake-camera-login" {
		t.Error("user не совпадает с тестовой учётной записью")
	}
	password := fakeProperty(device, "password")
	if password == nil || password.GetValueString() != "fake-camera-secret" {
		t.Fatal("password не передан открытым тестовым значением")
	}
	if !fakeHasSecretAttribute(password) {
		t.Error("у password нет атрибута secret")
	}
}

func TestListUnitsVideoChannelStreams(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnitsByAccessPoints(withToken(tok), &configpb.ListUnitsByAccessPointsRequest{
		AccessPoints: []string{cameraUID},
		DisplayMode:  0x5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("units = %d, not_found = %v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	channel := resp.GetUnits()[0]
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	if channel.GetUid() != channelUID || channel.GetType() != "VideoChannel" ||
		channel.GetAccessPoint() != cameraUID || channel.GetStripped() {
		t.Fatalf("канал: uid=%q type=%q access_point=%q stripped=%v",
			channel.GetUid(), channel.GetType(), channel.GetAccessPoint(), channel.GetStripped())
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:759-762 — рядом с потоками
	// в видеоканале приходят связанные объекты, в том числе микрофон.
	var streams []*configpb.UnitDescriptor
	for _, child := range channel.GetUnits() {
		if child.GetType() == "Streaming" {
			streams = append(streams, child)
		}
	}
	if len(streams) != 2 {
		t.Fatalf("потоков = %d, want 2", len(streams))
	}

	cameras, _, _, _ := readCameraPage(t, domainpb.NewDomainServiceClient(e.conn), withToken(tok), &domainpb.ListCamerasRequest{
		View: domainpb.EViewMode_VIEW_MODE_FULL,
	})
	for i, stream := range streams {
		if stream.GetType() != "Streaming" || stream.GetUid() != fmt.Sprintf("%s/Streaming.%d", channelUID, i) {
			t.Errorf("поток %d: type=%q uid=%q", i, stream.GetType(), stream.GetUid())
		}
		if stream.GetAccessPoint() != cameras[0].GetVideoStreams()[i].GetStreamAcessPoint() {
			t.Errorf("поток %d: ListUnits AP=%q, ListCameras AP=%q",
				i, stream.GetAccessPoint(), cameras[0].GetVideoStreams()[i].GetStreamAcessPoint())
		}
	}
	mainStream := streams[0]
	for _, tc := range []struct {
		id    string
		value string
	}{
		{id: "resolution", value: "1920x1080"},
		{id: "videoCodec", value: "H.264"},
	} {
		if prop := fakeProperty(mainStream, tc.id); prop == nil || prop.GetValueString() != tc.value {
			t.Errorf("свойство %q не совпадает с набором", tc.id)
		}
	}
	if prop := fakeProperty(mainStream, "fps"); prop == nil || prop.GetValueInt32() != 25 {
		t.Error("fps основного потока != 25")
	}
	if got := s.Calls()[configpb.ConfigurationService_ListUnitsByAccessPoints_FullMethodName]; got != 1 {
		t.Errorf("ListUnitsByAccessPoints calls = %d, want 1", got)
	}
}

func TestDeviceChannelsStripped(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp := listFakeUnits(t, e, tok, 0x5, fakeDeviceUID)
	device := resp.GetUnits()[0]
	if len(device.GetUnits()) != 1 {
		t.Fatalf("каналов устройства = %d, want 1", len(device.GetUnits()))
	}
	channel := device.GetUnits()[0]
	if channel.GetUid() != fakeDeviceUID+"/VideoChannel.0" || channel.GetType() != "VideoChannel" ||
		channel.GetAccessPoint() != cameraUID || !channel.GetStripped() {
		t.Fatalf("укороченный канал: uid=%q type=%q access_point=%q stripped=%v",
			channel.GetUid(), channel.GetType(), channel.GetAccessPoint(), channel.GetStripped())
	}
	if len(channel.GetUnits()) != 0 || len(channel.GetProperties()) != 0 {
		t.Fatalf("у укороченного канала есть дети или свойства: %v", channel)
	}
}

func TestListUnitsByAccessPointsNotFound(t *testing.T) {
	t.Run("незнакомая точка", func(t *testing.T) {
		e, _ := loadedEnv(t)
		tok := e.login(t).GetTokenValue()
		resp, err := e.cfg.ListUnitsByAccessPoints(withToken(tok), &configpb.ListUnitsByAccessPointsRequest{
			AccessPoints: []string{"unknown-access-point"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.GetUnits()) != 0 || !reflect.DeepEqual(resp.GetNotFoundObjects(), []string{"unknown-access-point"}) {
			t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
		}
	})
	t.Run("без права настройки устройств", func(t *testing.T) {
		e, s := newEnvWithOptions(t, fakengp.Options{
			Users: []fakengp.User{testUser}, Password: testPassword, NoDeviceSetup: true,
		})
		if err := s.Load(loadOneDomain(t, nil)); err != nil {
			t.Fatal(err)
		}
		tok := e.login(t).GetTokenValue()
		resp, err := e.cfg.ListUnitsByAccessPoints(withToken(tok), &configpb.ListUnitsByAccessPointsRequest{
			AccessPoints: []string{cameraUID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.GetUnits()) != 0 || !reflect.DeepEqual(resp.GetNotFoundObjects(), []string{cameraUID}) {
			t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
		}
	})
}

func TestFakeStorageHasVolumesAndBindings(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp := listFakeUnits(t, e, tok, 0, fakeStorageUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %d, not_found = %v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	storage := resp.GetUnits()[0]
	if storage.GetUid() != fakeStorageUID || storage.GetType() != "MultimediaStorage" {
		t.Fatalf("хранилище: uid=%q type=%q", storage.GetUid(), storage.GetType())
	}
	for _, tc := range []struct {
		id    string
		value string
	}{
		{id: "display_name", value: "Хранилище — Офис"},
		{id: "storage_type", value: "object"},
	} {
		if prop := fakeProperty(storage, tc.id); prop == nil || prop.GetValueString() != tc.value {
			t.Errorf("свойство хранилища %q не совпадает", tc.id)
		}
	}
	if prop := fakeProperty(storage, "enabled"); prop == nil || !prop.GetValueBool() {
		t.Error("у хранилища enabled != true")
	}
	if prop := fakeProperty(storage, "day_depth"); prop == nil || prop.GetValueInt32() != 30 {
		t.Error("у хранилища day_depth != 30")
	}
	volume := fakeChild(storage, fakeVolumeUID)
	if volume == nil || volume.GetType() != "ArchiveVolume" || volume.GetDisplayId() != "D:" {
		t.Error("том D: не вернулся как ArchiveVolume")
	}
	var binding *configpb.UnitDescriptor
	for _, child := range storage.GetUnits() {
		if child.GetType() == "ArchiveContext" {
			if prop := fakeProperty(child, "camera_ref"); prop != nil && prop.GetValueString() == cameraUID {
				binding = child
				break
			}
		}
	}
	if binding == nil {
		t.Fatal("нет ArchiveContext первой камеры")
	}
	if prop := fakeProperty(binding, "archive_ref"); prop == nil || prop.GetValueString() == "" {
		t.Error("у ArchiveContext пустой archive_ref")
	}
	if prop := fakeProperty(binding, "archive_name"); prop == nil || prop.GetValueString() != "Хранилище — Офис" {
		t.Error("у ArchiveContext неверный archive_name")
	}
	// СП-1: ребёнок хранилища укорочен, как у NGP (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:751-759).
	if fakeProperty(binding, "day_depth") != nil || fakeProperty(binding, "constant_recording") != nil {
		t.Error("у ребёнка хранилища ArchiveContext полные свойства")
	}
	binding = listFakeUnits(t, e, tok, 0, binding.GetUid()).GetUnits()[0]
	// retentionDays: 45 у камеры набора → day_depth привязки; streaming_id набор не задаёт. prerecord_sec NGP
	// отдаёт всегда, без значения — 0, stream_index — основной поток
	// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:625, :631, :650-660).
	if prop := fakeProperty(binding, "day_depth"); prop == nil || prop.GetValueInt32() != 45 {
		t.Error("у ArchiveContext day_depth != 45")
	}
	if prop := fakeProperty(binding, "prerecord_sec"); prop == nil || prop.GetValueInt32() != 0 {
		t.Errorf("prerecord_sec = %v, ожидали 0", prop)
	}
	if prop := fakeProperty(binding, "stream_index"); prop == nil || prop.GetValueString() != "main" {
		t.Errorf("stream_index = %v, ожидали основной поток", prop)
	}
	if fakeProperty(binding, "streaming_id") != nil {
		t.Error("у ArchiveContext свойство, которого нет в наборе")
	}

	again := listFakeUnits(t, e, tok, 0, fakeStorageUID)
	if !reflect.DeepEqual(fakeChildUIDs(storage), fakeChildUIDs(again.GetUnits()[0])) {
		t.Fatal("порядок детей хранилища меняется между запросами")
	}
}

func TestArchiveContextConstantRecordingFromFixture(t *testing.T) {
	for _, tc := range []struct {
		name       string
		recordMode string
		want       bool
	}{
		{name: "always", recordMode: "always", want: true},
		{name: "none", recordMode: "none", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patch := patchFixtureUnits(t, func(unit map[string]any) {
				if unit["uid"] == cameraUID {
					unit["properties"].(map[string]any)["recordMode"] = tc.recordMode
				}
			})
			e, s := newEnvServer(t)
			if err := s.Load(loadOneDomain(t, patch)); err != nil {
				t.Fatal(err)
			}
			resp := listFakeUnits(t, e, e.login(t).GetTokenValue(), 0, fakeBindingUID)
			if len(resp.GetUnits()) != 1 {
				t.Fatal("нет ArchiveContext первой камеры")
			}
			binding := resp.GetUnits()[0]
			prop := fakeProperty(binding, "constant_recording")
			if prop == nil || prop.GetValueBool() != tc.want {
				t.Fatalf("constant_recording = %v, want %v", prop, tc.want)
			}
		})
	}
}

func TestFakeVolumePasswordHasSecretAttribute(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp := listFakeUnits(t, e, tok, 0, fakeNetworkStorageUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %d, not_found = %v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	volume := fakeChild(resp.GetUnits()[0], fakeNetworkVolumeUID)
	if volume == nil {
		t.Fatalf("нет тома %q", fakeNetworkVolumeUID)
	}
	// Т1и-2: у object-тома SMB учётная запись — в группе connection_params, как у NGP на стенде.
	params := fakeProperty(volume, "connection_params")
	if params == nil || params.GetValueProperties() == nil {
		t.Fatal("нет connection_params сетевого тома")
	}
	group := &configpb.UnitDescriptor{Properties: params.GetValueProperties().GetProperties()}
	if prop := fakeProperty(group, "schema"); prop == nil || prop.GetValueString() != "smb" {
		t.Errorf("schema = %v, ждали smb", prop)
	}
	if prop := fakeProperty(volume, "user"); prop != nil {
		t.Error("user сетевого object-тома на верхнем уровне")
	}
	if prop := fakeProperty(group, "user"); prop == nil || prop.GetValueString() != "fake-user" {
		t.Error("user сетевого тома не совпадает")
	}
	password := fakeProperty(group, "password")
	if password == nil || password.GetValueString() != "fake-volume-secret" {
		t.Fatal("password сетевого тома не передан открытым тестовым значением")
	}
	if !fakeHasSecretAttribute(password) {
		t.Error("у password сетевого тома нет атрибута secret")
	}
}

func TestFakeHiddenDeviceIsOpaque(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"stand":{"hiddenIds":["`+cameraUID+`"]}}`))
	e := loadedEnvWithStore(t, st)
	tok := e.login(t).GetTokenValue()

	node := listFakeUnits(t, e, tok, 0x5, fakeServerUID).GetUnits()[0]
	stripped := fakeChild(node, fakeDeviceUID)
	if stripped == nil || stripped.GetDisplayName() != "Главный вход" || fakeProperty(stripped, "address") == nil {
		t.Fatal("укороченное скрытое устройство потеряло обычные поля")
	}

	resp := listFakeUnits(t, e, tok, 0, fakeDeviceUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %d, not_found = %v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	full := resp.GetUnits()[0]
	if full.GetUid() != fakeDeviceUID || full.GetType() != "DeviceIpint" {
		t.Fatalf("непрозрачный объект: uid=%q type=%q", full.GetUid(), full.GetType())
	}
	if full.GetDisplayId() != "" || full.GetDisplayName() != "" || len(full.GetProperties()) != 0 ||
		len(full.GetTraits()) != 0 || full.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_UNSPECIFIED {
		t.Fatal("полное скрытое устройство не непрозрачное")
	}
}

func TestFakeListUnitsUnavailableNodeIsUnreachable(t *testing.T) {
	st := loadOneDomain(t, nil)
	e, s := newEnvWithOptions(t, fakengp.Options{
		Users:            []fakengp.User{testUser},
		Password:         testPassword,
		UnavailableNodes: []string{fakeServerUID},
	})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	bindingUID := fakeBindingUID
	uids := []string{
		fakeServerUID,
		fakeDeviceUID,
		fakeStorageUID,
		fakeVolumeUID,
		bindingUID,
		st.Detectors[0].UID,
	}
	resp := listFakeUnits(t, e, tok, 0, uids...)
	if len(resp.GetUnits()) != 0 || !reflect.DeepEqual(resp.GetUnreachableObjects(), uids) {
		t.Fatalf("units = %v, unreachable = %v, want %v", resp.GetUnits(), resp.GetUnreachableObjects(), uids)
	}
	if len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("существующие объекты в not_found: %v", resp.GetNotFoundObjects())
	}

	root := listFakeUnits(t, e, tok, 0).GetUnits()[0]
	node := fakeChild(root.GetUnits()[0], "hosts/"+fakeServerUID)
	if node == nil || node.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_INACTIVE {
		t.Fatalf("недоступный узел в корне: %v", node)
	}
}

func TestFakeListUnitsReturnsDetectorAndVolumeByUID(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	detectorUID := "30000016-0000-4000-8000-000000000000"
	resp := listFakeUnits(t, e, tok, 0x5, detectorUID, fakeVolumeUID)
	if len(resp.GetUnits()) != 2 || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
	detector, volume := resp.GetUnits()[0], resp.GetUnits()[1]
	if detector.GetUid() != detectorUID || detector.GetType() != "AVDetector" || detector.GetStripped() {
		t.Fatalf("детектор по uid: %v", detector)
	}
	if trait := fakeTrait(detector, "camera_ref"); trait == nil || trait.GetValueString() != cameraUID {
		t.Fatalf("traits детектора: %v", detector.GetTraits())
	}
	if volume.GetUid() != fakeVolumeUID || volume.GetType() != "ArchiveVolume" {
		t.Fatalf("том по uid: %v", volume)
	}
}

// Точка доступа видеоканала по uid — not_found_objects (стенд: docs/dev-notes/работа/stand_ch2_read.out.txt:25-26).
// Привязку ArchiveContext по uid стенд отдаёт (З1-4) — TestArchiveContextByUID.
func TestFakeListUnitsMarksIntentionallyUnsupportedUIDsNotFound(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp := listFakeUnits(t, e, tok, 0, cameraUID)
	if !reflect.DeepEqual(resp.GetNotFoundObjects(), []string{cameraUID}) {
		t.Fatalf("not_found = %v", resp.GetNotFoundObjects())
	}
}

func TestFakeListUnitsPanicsOnInvalidProperty(t *testing.T) {
	for _, tc := range []struct {
		name     string
		property string
		value    any
	}{
		{name: "enabled_type", property: "enabled", value: "yes"},
		{name: "port_type", property: "port", value: "80"},
		{name: "port_overflow", property: "port", value: float64(1 << 31)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			patch := patchFixtureUnits(t, func(unit map[string]any) {
				if unit["uid"] == cameraUID {
					unit["properties"].(map[string]any)[tc.property] = tc.value
				}
			})
			st := loadOneDomain(t, patch)
			s := fakengp.New(fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
			if err := s.Load(st); err != nil {
				t.Fatal(err)
			}
			defer func() {
				r := recover()
				if r == nil {
					t.Fatalf("свойство %q неверного значения не вызвало панику", tc.property)
				}
				if !strings.Contains(fmt.Sprint(r), tc.property) {
					t.Fatalf("паника без имени свойства %q: %v", tc.property, r)
				}
			}()
			_, _ = s.ListUnits(context.Background(), &configpb.ListUnitsRequest{
				UnitUids:    []string{fakeDeviceUID},
				DisplayMode: 1,
			})
		})
	}
}

func TestFakeListUnitsClassifiesMissingAndUnknownNode(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	missing := "hosts/" + fakeServerUID + "/DeviceIpint.999"
	unknown := "hosts/unknown-node/DeviceIpint.1"
	ctx, cancel := context.WithTimeout(withToken(tok), time.Second)
	defer cancel()
	resp, err := e.cfg.ListUnits(ctx, &configpb.ListUnitsRequest{UnitUids: []string{missing, unknown}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resp.GetNotFoundObjects(), []string{missing}) {
		t.Fatalf("not_found = %v, want [%s]", resp.GetNotFoundObjects(), missing)
	}
	if !reflect.DeepEqual(resp.GetUnreachableObjects(), []string{unknown}) {
		t.Fatalf("unreachable = %v, want [%s]", resp.GetUnreachableObjects(), unknown)
	}
}

func TestFakeCameraWithoutNodeIsAbsent(t *testing.T) {
	st := loadOneDomain(t, fixtureWithoutCameraNode(t, cameraUID))
	orphanUID := fakeDeviceUIDFor(t, st, cameraUID)
	e := loadedEnvWithStore(t, st)
	tok := e.login(t).GetTokenValue()

	resp := listFakeUnits(t, e, tok, 0, rootUIDForTest, fakeServerUID, fakeStorageUID, orphanUID, cameraUID)
	if len(resp.GetUnits()) != 3 {
		t.Fatalf("units = %d, want root, node и storage", len(resp.GetUnits()))
	}
	if !reflect.DeepEqual(resp.GetNotFoundObjects(), []string{orphanUID, cameraUID}) {
		t.Fatalf("not_found = %v, want [%s %s]", resp.GetNotFoundObjects(), orphanUID, cameraUID)
	}
	for _, unit := range resp.GetUnits() {
		assertFakeCameraAbsent(t, unit, orphanUID)
	}
}

const rootUIDForTest = "root"

func assertFakeCameraAbsent(t *testing.T, unit *configpb.UnitDescriptor, orphanUID string) {
	t.Helper()
	if unit.GetUid() == orphanUID || unit.GetUid() == cameraUID {
		t.Errorf("камера без узла вернулась как %q", unit.GetUid())
	}
	for _, prop := range append(append([]*configpb.PropertyDescriptor{}, unit.GetProperties()...), unit.GetTraits()...) {
		if prop.GetId() == "camera_ref" && prop.GetValueString() == cameraUID {
			t.Errorf("камера без узла осталась в %q", unit.GetUid())
		}
	}
	for _, child := range unit.GetUnits() {
		assertFakeCameraAbsent(t, child, orphanUID)
	}
}

func TestFakeListUnitsBatchProcessesEveryUID(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	uids := []string{fakeDeviceUID, fakeStorageUID, fakeSecondDeviceUID}
	resp := listFakeUnits(t, e, tok, 0x5, uids...)
	if len(resp.GetUnits()) != len(uids) {
		t.Fatalf("units = %d, want %d; not_found = %v", len(resp.GetUnits()), len(uids), resp.GetNotFoundObjects())
	}
	for i, uid := range uids {
		if resp.GetUnits()[i].GetUid() != uid {
			t.Errorf("units[%d] = %q, want %q", i, resp.GetUnits()[i].GetUid(), uid)
		}
	}
	if len(fakeChild(resp.GetUnits()[1], fakeVolumeUID).GetUid()) == 0 {
		t.Error("хранилище из пакетного запроса вернулось без тома")
	}
}

func fixtureWithoutCameraNode(t *testing.T, cameraUID string) []byte {
	t.Helper()
	var fixture struct {
		Units []json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		t.Fatal(err)
	}
	for i, raw := range fixture.Units {
		var unit map[string]any
		if err := json.Unmarshal(raw, &unit); err != nil {
			t.Fatal(err)
		}
		if unit["uid"] != cameraUID {
			continue
		}
		props, _ := unit["properties"].(map[string]any)
		delete(props, "serverId")
		raw, err := json.Marshal(unit)
		if err != nil {
			t.Fatal(err)
		}
		fixture.Units[i] = raw
	}
	patch, err := json.Marshal(map[string]any{"units": fixture.Units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

// Р1-1, Н-В1: незнакомая точка видеоканала — в not_found_objects uid видеоканала
// (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1980-1993, IpintConfigurator.cpp:261-272;
// стенд — stand_r1_limits.out.txt:25), точка хранилища — uid хранилища без /MultimediaStorage
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:862-894). Точка не того вида — сама точка.
func TestListUnitsByAccessPointsNotFoundCanonical(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnitsByAccessPoints(withToken(tok), &configpb.ListUnitsByAccessPointsRequest{AccessPoints: []string{
		"hosts/Node1/DeviceIpint.99999/SourceEndpoint.video:3:1",
		"hosts/Node1/MultimediaStorage.NoSuch/MultimediaStorage",
		"no/such/ap",
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"hosts/Node1/DeviceIpint.99999/VideoChannel.3", "hosts/Node1/MultimediaStorage.NoSuch", "no/such/ap"}
	if !slices.Equal(resp.GetNotFoundObjects(), want) {
		t.Fatalf("not_found_objects = %v, ожидали %v", resp.GetNotFoundObjects(), want)
	}
}
