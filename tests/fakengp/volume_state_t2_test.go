package fakengp_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Факты — docs/dev-notes/работа/stand_t2_volumes.out.txt (далее T2), находки Т2-2, Т2-4, Т2-5.

func addObjectVolume(t *testing.T, e *env, token, storageUID, path string, extra ...*configpb.Property) string {
	t.Helper()
	props := []*configpb.Property{
		{Id: "volume_type", Value: &configpb.Property_ValueString{ValueString: "object"}, Properties: []*configpb.Property{
			{Id: "connection_params", Value: &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{
				Properties: []*configpb.Property{stringChangeProperty("schema", "file"), stringChangeProperty("path", path)},
			}}},
			stringChangeProperty("label", "t2"),
		}},
		uint64ChangeProperty("volume_size", 1<<30),
		boolChangeProperty("format", true),
	}
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: storageUID, Type: "MultimediaStorage",
			Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: append(props, extra...)}}}},
	})
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("add object volume: resp=%v err=%v", resp, err)
	}
	return resp.GetAdded()[0]
}

func changeUnit(t *testing.T, e *env, token, uid, unitType string, props ...*configpb.Property) {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		Changed: []*configpb.Unit{{Uid: uid, Type: unitType, Properties: props}},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("change %s: resp=%v err=%v", uid, resp, err)
	}
}

func volumeState(t *testing.T, e *env, token, storageUID, volumeID string) *archivepb.VolumeState {
	t.Helper()
	client := archivepb.NewArchiveServiceClient(e.conn)
	resp, err := client.GetVolumesState(withToken(token), &archivepb.GetVolumesStateRequest{
		AccessPoint: storageUID + "/MultimediaStorage", VolumeIds: []string{volumeID},
	})
	if err != nil {
		t.Fatalf("GetVolumesState: %v", err)
	}
	return resp.GetVolumesState()[volumeID]
}

func volumeStatus(t *testing.T, e *env, token, volumeUID string) configpb.EUnitStatus {
	t.Helper()
	unit := readChangeUnits(t, e, token, volumeUID)[volumeUID]
	if unit == nil {
		t.Fatalf("volume %s not listed", volumeUID)
	}
	return unit.GetStatus()
}

// Т2-2: статус тома — из auto_mount, а не из enabled (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1982).
// auto_mount=false — INACTIVE и UNMOUNTED без progress (T2:18-19); правка без auto_mount
// возвращает автомонтирование (:1468; T2:29-33).
func TestObjectVolumeStatusFollowsAutoMount(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := addFakeStorage(t, e, token, "t2-object", "object")
	volumeUID := addObjectVolume(t, e, token, storageUID, "/mnt/t2-e", boolChangeProperty("auto_mount", false))
	if got := volumeStatus(t, e, token, volumeUID); got != configpb.EUnitStatus_UNIT_STATUS_INACTIVE {
		t.Fatalf("status with auto_mount=false = %v, want INACTIVE", got)
	}
	volumeID := fakeProperty(readChangeUnits(t, e, token, volumeUID)[volumeUID], "volume_id").GetValueString()
	state := volumeState(t, e, token, storageUID, volumeID)
	if state.GetState() != archivepb.VolumeState_UNMOUNTED || state.GetProgress() != nil {
		t.Fatalf("state with auto_mount=false = %v, want UNMOUNTED without progress", state)
	}

	changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("readonly", false))
	if got := volumeStatus(t, e, token, volumeUID); got != configpb.EUnitStatus_UNIT_STATUS_ACTIVE {
		t.Fatalf("status after change without auto_mount = %v, want ACTIVE", got)
	}
	if state := volumeState(t, e, token, storageUID, volumeID); state.GetState() != archivepb.VolumeState_MOUNTED {
		t.Fatalf("state after change without auto_mount = %v, want MOUNTED", state)
	}

	changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("auto_mount", false))
	if got := volumeStatus(t, e, token, volumeUID); got != configpb.EUnitStatus_UNIT_STATUS_INACTIVE {
		t.Fatalf("status after auto_mount=false = %v, want INACTIVE", got)
	}
}

// Т2-2: у block-тома auto_mount нет — при создании всегда true (ArchiveConfigurator.cpp:1336).
func TestBlockVolumeIgnoresAutoMount(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := addFakeStorage(t, e, token, "t2-block", "block")
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: storageUID, Type: "MultimediaStorage", Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: []*configpb.Property{
			{Id: "volume_type", Value: &configpb.Property_ValueString{ValueString: "block"}, Properties: []*configpb.Property{
				{Id: "connection_params", Value: &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{
					Properties: []*configpb.Property{stringChangeProperty("path", "/mnt/t2-block.afs")},
				}}},
			}},
			uint64ChangeProperty("volume_size", 1<<30),
			boolChangeProperty("auto_mount", false),
		}}}}},
	})
	if err != nil || len(resp.GetAdded()) != 1 {
		t.Fatalf("add block volume: resp=%v err=%v", resp, err)
	}
	if got := volumeStatus(t, e, token, resp.GetAdded()[0]); got != configpb.EUnitStatus_UNIT_STATUS_ACTIVE {
		t.Fatalf("block status = %v, want ACTIVE", got)
	}
}

// Т2-5: выключенное хранилище — GetVolumesState InvalidArgument «Can't resolve reference» (T2:39-41);
// после включения — ещё окно StorageResolveDelay (T2:45-50), затем состояние томов (T2:51-52).
func TestDisabledStorageVolumesStateInvalidArgument(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{StorageResolveDelay: 200 * time.Millisecond})
	storageUID := addFakeStorage(t, e, token, "t2-disabled", "block")
	client := archivepb.NewArchiveServiceClient(e.conn)
	request := &archivepb.GetVolumesStateRequest{AccessPoint: storageUID + "/MultimediaStorage"}
	wantMessage := "Can't resolve reference to " + storageUID + "/MultimediaStorage"
	waitResolved := func(stage string) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for {
			_, err := client.GetVolumesState(withToken(token), request)
			if err == nil {
				return
			}
			if status.Code(err) != codes.InvalidArgument || time.Now().After(deadline) {
				t.Fatalf("%s: %v", stage, err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitResolved("after create")

	changeUnit(t, e, token, storageUID, "MultimediaStorage", boolChangeProperty("enabled", false))
	time.Sleep(300 * time.Millisecond)
	_, err := client.GetVolumesState(withToken(token), request)
	if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != wantMessage {
		t.Fatalf("disabled storage = %v, want INVALID_ARGUMENT %q", err, wantMessage)
	}

	changeUnit(t, e, token, storageUID, "MultimediaStorage", boolChangeProperty("enabled", true))
	if _, err := client.GetVolumesState(withToken(token), request); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("right after enable = %v, want INVALID_ARGUMENT", err)
	}
	waitResolved("after enable")
}

// Т2-4: FormatVolumes исправного block-тома — сначала FORMATTING progress=50 (T2:13),
// затем UNMOUNTED progress=100 и MOUNTED (T2:14-15). Окно FORMATTING задаёт Options.FormattingDuration.
func TestFormatBlockShowsFormatting(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{FormattingDuration: 150 * time.Millisecond})
	storageUID := addFakeStorage(t, e, token, "t2-format", "block")
	const path = "/mnt/t2-format.afs"
	if resp, err := addFakeVolume(t, e, token, storageUID, "block", path); err != nil || len(resp.GetAdded()) != 1 {
		t.Fatalf("add volume: resp=%v err=%v", resp, err)
	}
	// Создание с format=true FORMATTING не показывает (T2:6).
	if state := volumeState(t, e, token, storageUID, path); state.GetState() == archivepb.VolumeState_FORMATTING {
		t.Fatalf("state after create = %v, при создании NGP FORMATTING не показывает", state)
	}
	client := archivepb.NewArchiveServiceClient(e.conn)
	if _, err := client.FormatVolumes(withToken(token), &archivepb.FormatVolumesRequest{
		AccessPoint: storageUID + "/MultimediaStorage", Volumes: []*archivepb.FormatVolumesRequest_Volume{{Id: path}},
	}); err != nil {
		t.Fatal(err)
	}
	state := volumeState(t, e, token, storageUID, path)
	if state.GetState() != archivepb.VolumeState_FORMATTING || state.GetProgress().GetValue() != 50 {
		t.Fatalf("state during format = %v, want FORMATTING progress=50", state)
	}
	seenUnmounted := false
	deadline := time.Now().Add(2 * time.Second)
	for {
		state = volumeState(t, e, token, storageUID, path)
		if state.GetState() == archivepb.VolumeState_UNMOUNTED {
			seenUnmounted = true
		}
		if state.GetState() == archivepb.VolumeState_MOUNTED {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("volume did not mount: %v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !seenUnmounted {
		t.Fatal("UNMOUNTED between FORMATTING and MOUNTED not seen")
	}
}
