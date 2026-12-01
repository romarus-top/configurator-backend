package fakengp_test

import (
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"configurator-backend/tests/fakengp"
)

type archiveBindingEnv struct {
	env      *env
	server   *fakengp.Server
	token    string
	userID   string
	camera   fakengp.Camera
	channel  string
	storages []fakengp.Storage
}

func newArchiveBindingEnv(t *testing.T) archiveBindingEnv {
	t.Helper()
	st := loadOneDomain(t, nil)
	var camera *fakengp.Camera
	for i := range st.Cameras {
		bound := false
		for _, binding := range st.Bindings {
			bound = bound || binding.CameraRef == st.Cameras[i].VideoAP
		}
		if !bound {
			camera = &st.Cameras[i]
			break
		}
	}
	if camera == nil || len(st.Storages) < 2 {
		t.Fatal("в наборе нужны свободная камера и два хранилища")
	}
	e, server := newEnvServer(t)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	session := e.login(t)
	return archiveBindingEnv{
		env: e, server: server, token: session.GetTokenValue(), userID: session.GetUserId(), camera: *camera,
		channel: camera.DeviceUID + "/VideoChannel.0", storages: st.Storages[:2],
	}
}

func addTestArchiveContext(t *testing.T, fixture archiveBindingEnv, storage fakengp.Storage, props ...*configpb.Property) (string, *configpb.ChangeConfigResponse) {
	t.Helper()
	properties := []*configpb.Property{stringChangeProperty("camera_ref", fixture.camera.VideoAP)}
	properties = append(properties, props...)
	resp, err := fixture.env.cfg.ChangeConfig(withToken(fixture.token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: storage.UID, Type: "MultimediaStorage",
			Units: []*configpb.Unit{{Type: "ArchiveContext", Properties: properties}},
		}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(add ArchiveContext): %v", err)
	}
	if len(resp.GetAdded()) > 0 {
		return resp.GetAdded()[0], resp
	}
	return "", resp
}

func readTestArchiveContext(t *testing.T, fixture archiveBindingEnv, uid string) *configpb.UnitDescriptor {
	t.Helper()
	units := readChangeUnits(t, fixture.env, fixture.token, uid)
	if units[uid] == nil {
		t.Fatalf("ArchiveContext %s не найден", uid)
	}
	return units[uid]
}

func testArchiveBindings(t *testing.T, fixture archiveBindingEnv) []*domainpb.ArchiveBinding {
	t.Helper()
	stream, err := domainpb.NewDomainServiceClient(fixture.env.conn).BatchGetCameras(withToken(fixture.token), &domainpb.BatchGetCamerasRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: fixture.camera.VideoAP}},
	})
	if err != nil {
		t.Fatalf("BatchGetCameras: %v", err)
	}
	resp, err := stream.Recv()
	if err != nil || len(resp.GetItems()) != 1 {
		t.Fatalf("BatchGetCameras: items=%v err=%v", resp.GetItems(), err)
	}
	return resp.GetItems()[0].GetArchiveBindings()
}

func bindingByStorage(t *testing.T, bindings []*domainpb.ArchiveBinding, storage fakengp.Storage) *domainpb.ArchiveBinding {
	t.Helper()
	accessPoint := storage.UID + "/MultimediaStorage"
	for _, binding := range bindings {
		if binding.GetStorage() == accessPoint {
			return binding
		}
	}
	t.Fatalf("привязка к %s не найдена: %v", accessPoint, bindings)
	return nil
}

func TestArchiveContextDefaultBinding(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	first, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 || first == "" {
		t.Fatalf("первая привязка: added=%v failed=%v", resp.GetAdded(), resp.GetFailedReason())
	}
	if got := bindingByStorage(t, testArchiveBindings(t, fixture), fixture.storages[0]); !got.GetIsDefault() || !got.GetIsPermanent() {
		t.Fatalf("первая привязка: default=%v permanent=%v", got.GetIsDefault(), got.GetIsPermanent())
	}
	second, resp := addTestArchiveContext(t, fixture, fixture.storages[1])
	if len(resp.GetFailed()) != 0 || second == "" {
		t.Fatalf("вторая привязка: added=%v failed=%v", resp.GetAdded(), resp.GetFailedReason())
	}
	bindings := testArchiveBindings(t, fixture)
	if !bindingByStorage(t, bindings, fixture.storages[0]).GetIsDefault() || bindingByStorage(t, bindings, fixture.storages[1]).GetIsDefault() {
		t.Fatal("вторая привязка изменила основной архив")
	}

	changeDefault := func(value string) {
		t.Helper()
		resp, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
			Uid: fixture.channel, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("default_archive", value)},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("default_archive=%q: resp=%v err=%v", value, resp, err)
		}
	}
	changeDefault(fixture.storages[1].UID + "/MultimediaStorage")
	bindings = testArchiveBindings(t, fixture)
	if bindingByStorage(t, bindings, fixture.storages[0]).GetIsDefault() || !bindingByStorage(t, bindings, fixture.storages[1]).GetIsDefault() {
		t.Fatal("верная точка не перенесла основной архив")
	}
	changeDefault(fixture.storages[0].UID + "/MultimediaStorage.0")
	for _, binding := range testArchiveBindings(t, fixture) {
		if binding.GetIsDefault() {
			t.Fatalf("неверная точка оставила основной архив: %v", binding)
		}
	}

	if resp := removeFakeUnit(t, fixture.env, fixture.token, second, "ArchiveContext"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление привязки: %v", resp.GetFailedReason())
	}
	recreated, resp := addTestArchiveContext(t, fixture, fixture.storages[1])
	if len(resp.GetFailed()) != 0 || recreated != second {
		t.Fatalf("откат удаления: uid %q → %q, failed=%v", second, recreated, resp.GetFailedReason())
	}
}

func TestArchiveContextDuplicateRejected(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	uid, resp := addTestArchiveContext(t, fixture, fixture.storages[0])
	if uid == "" || len(resp.GetFailed()) != 0 {
		t.Fatalf("первая привязка: %v", resp)
	}
	duplicate, resp := addTestArchiveContext(t, fixture, fixture.storages[0])
	if duplicate != "" || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT {
		t.Fatalf("повторная привязка: added=%v failed=%v", resp.GetAdded(), resp.GetFailedReason())
	}
}

func TestArchiveContextDefaultsAndNoRangeCheck(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	uid, resp := addTestArchiveContext(t, fixture, fixture.storages[0])
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("создание: %v", resp.GetFailedReason())
	}
	assertContext := func(uid string, prerecord int32, fps float64) {
		t.Helper()
		unit := readTestArchiveContext(t, fixture, uid)
		for name, want := range map[string]int32{"prerecord_sec": prerecord, "day_depth": 0} {
			prop := fakeProperty(unit, name)
			if prop == nil || prop.GetValueInt32() != want {
				t.Errorf("%s = %v, ожидали %d", name, prop, want)
			}
		}
		if prop := fakeProperty(unit, "specific_fps"); prop == nil || prop.GetValueDouble() != fps {
			t.Errorf("specific_fps = %v, ожидали %v", prop, fps)
		}
	}
	assertContext(uid, 3, 0)
	for _, prerecord := range []int32{-1, 0, 100000} {
		resp, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
			Uid: uid, Type: "ArchiveContext", Properties: []*configpb.Property{int32ChangeProperty("prerecord_sec", prerecord)},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("prerecord_sec=%d: resp=%v err=%v", prerecord, resp, err)
		}
		assertContext(uid, prerecord, 0)
	}
	for _, fps := range []float64{5, 0.3} {
		resp, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
			Uid: uid, Type: "ArchiveContext", Properties: []*configpb.Property{{
				Id: "specific_fps", Value: &configpb.Property_ValueDouble{ValueDouble: fps},
			}},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("specific_fps=%v: resp=%v err=%v", fps, resp, err)
		}
		assertContext(uid, 100000, fps)
	}
}
