package fakengp_test

import (
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

func newReplicationEnv(t *testing.T) (archiveBindingEnv, string) {
	t.Helper()
	fixture := newArchiveBindingEnv(t)
	deviceUID := addVirtualDevice(t, fixture.env, fixture.token, "TestDevice", "9271")
	fixture.camera.DeviceUID = deviceUID
	fixture.camera.VideoAP = deviceUID + "/SourceEndpoint.video:0:0"
	fixture.channel = deviceUID + "/VideoChannel.0"
	resp, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
		Uid: deviceUID + "/EmbeddedStorage.0", Type: "EmbeddedStorage",
		Properties: []*configpb.Property{boolChangeProperty("enabled", true)},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("включение встроенного архива: resp=%v err=%v", resp, err)
	}
	return fixture, deviceUID + "/MultimediaStorage.0"
}

func addTestReplication(t *testing.T, fixture archiveBindingEnv, origin string, props ...*configpb.Property) (string, *configpb.ChangeConfigResponse) {
	t.Helper()
	properties := []*configpb.Property{
		stringChangeProperty("camera_ref", fixture.camera.VideoAP),
		stringChangeProperty("replication_archive", origin),
		boolChangeProperty("constant_replication", false),
	}
	properties = append(properties, props...)
	resp, err := fixture.env.cfg.ChangeConfig(withToken(fixture.token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: fixture.storages[0].UID, Type: "MultimediaStorage",
			Units: []*configpb.Unit{{Type: "Replication", Properties: properties}},
		}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(add Replication): %v", err)
	}
	if len(resp.GetAdded()) > 0 {
		return resp.GetAdded()[0], resp
	}
	return "", resp
}

func TestReplicationSpecificFps(t *testing.T) {
	fixture, origin := newReplicationEnv(t)
	live, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("живой контекст: %v", resp.GetFailedReason())
	}
	replication, resp := addTestReplication(t, fixture, origin)
	if replication == "" || len(resp.GetFailed()) != 0 {
		t.Fatalf("создание Replication: %v", resp)
	}
	if got := readTestArchiveContext(t, fixture, live); got.GetUid() != live {
		t.Fatal("Replication удалил живой контекст")
	}
	binding := bindingByStorage(t, testArchiveBindings(t, fixture), fixture.storages[0])
	if !binding.GetHasLiveSources() || !binding.GetHasReplicaSources() || binding.GetOriginStorage().GetValue() != origin {
		t.Fatalf("привязка после Replication: live=%v replica=%v origin=%q",
			binding.GetHasLiveSources(), binding.GetHasReplicaSources(), binding.GetOriginStorage().GetValue())
	}
	var backupSource string
	for _, source := range binding.GetSources() {
		if source.GetOriginStorageSource() != "" {
			backupSource = source.GetAccessPoint()
		}
	}
	if backupSource == "" {
		t.Fatal("у привязки нет источника реплики BackupSource")
	}

	for _, fps := range []float64{-1, 0.05, 0.3, 5, 0} {
		resp, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
			Uid: replication, Type: "Replication", Properties: []*configpb.Property{{
				Id: "specific_fps", Value: &configpb.Property_ValueDouble{ValueDouble: fps},
			}},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("specific_fps=%v: resp=%v err=%v", fps, resp, err)
		}
		unit := readTestArchiveContext(t, fixture, replication)
		if prop := fakeProperty(unit, "specific_fps"); prop == nil || prop.GetValueDouble() != fps {
			t.Fatalf("specific_fps=%v: свойство %v", fps, prop)
		}
	}
}

func TestReplicationSecondRejected(t *testing.T) {
	fixture, origin := newReplicationEnv(t)
	first, resp := addTestReplication(t, fixture, origin)
	if first == "" || len(resp.GetFailed()) != 0 {
		t.Fatalf("первая Replication: %v", resp)
	}
	second, resp := addTestReplication(t, fixture, origin)
	if second != "" || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT {
		t.Fatalf("вторая Replication: added=%v failed=%v", resp.GetAdded(), resp.GetFailedReason())
	}
}

func TestReplicationRemoveKeepsLive(t *testing.T) {
	fixture, origin := newReplicationEnv(t)
	live, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("живой контекст: %v", resp.GetFailedReason())
	}
	replication, resp := addTestReplication(t, fixture, origin)
	if replication == "" || len(resp.GetFailed()) != 0 {
		t.Fatalf("Replication: %v", resp)
	}
	if resp := removeFakeUnit(t, fixture.env, fixture.token, replication, "Replication"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление Replication: %v", resp.GetFailedReason())
	}
	if got := readTestArchiveContext(t, fixture, live); got.GetUid() != live {
		t.Fatal("живой контекст исчез после удаления Replication")
	}
	binding := bindingByStorage(t, testArchiveBindings(t, fixture), fixture.storages[0])
	if !binding.GetHasLiveSources() || binding.GetHasReplicaSources() || binding.GetOriginStorage() != nil {
		t.Fatalf("привязка после удаления Replication: %v", binding)
	}
	for _, source := range binding.GetSources() {
		if source.GetOriginStorageSource() != "" {
			t.Fatalf("источник реплики остался после удаления: %v", source)
		}
	}
}
