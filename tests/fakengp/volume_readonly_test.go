package fakengp_test

import (
	"net/http"
	"testing"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestVolumeReadonlyRoundTrip(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := addFakeStorage(t, e, token, "readonly-object", "object")
	volumeUID := addObjectVolume(t, e, token, storageUID, "/mnt/readonly-object")
	volumeID := fakeProperty(readChangeUnits(t, e, token, volumeUID)[volumeUID], "volume_id").GetValueString()

	for _, want := range []bool{true, false} {
		changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("readonly", want))
		unit := readChangeUnits(t, e, token, volumeUID)[volumeUID]
		if got := fakeProperty(unit, "readonly"); got == nil || got.GetValueBool() != want {
			t.Fatalf("ListUnitsStream readonly=%v, свойство %v", want, got)
		}
		state := volumeState(t, e, token, storageUID, volumeID)
		if state.GetReadonly() != want || state.GetState() != archivepb.VolumeState_MOUNTED {
			t.Fatalf("GetVolumesState после readonly=%v: %v, хотели MOUNTED", want, state)
		}
	}
}

func waitVolumeMounted(t *testing.T, e *env, token, storageUID, volumeID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state := volumeState(t, e, token, storageUID, volumeID)
		if state.GetState() == archivepb.VolumeState_MOUNTED {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("том не перемонтировался: %v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBlockVolumeRemountOnReadonly(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	storageUID := addFakeStorage(t, e, token, "readonly-block", "block")
	const path = "/mnt/readonly-block.afs"
	resp, err := addFakeVolume(t, e, token, storageUID, "block", path)
	if err != nil || len(resp.GetAdded()) != 1 {
		t.Fatalf("add block: resp=%v err=%v", resp, err)
	}
	volumeUID := resp.GetAdded()[0]
	waitVolumeMounted(t, e, token, storageUID, path)

	// По умолчанию подделка повторяет секундное перемонтирование стенда.
	changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("readonly", true))
	state := volumeState(t, e, token, storageUID, path)
	if state.GetState() != archivepb.VolumeState_UNMOUNTED || !state.GetReadonly() {
		t.Fatalf("сразу после readonly=true: %v, хотели UNMOUNTED ro=true", state)
	}
	if unit := readChangeUnits(t, e, token, volumeUID)[volumeUID]; !fakeProperty(unit, "readonly").GetValueBool() {
		t.Fatalf("ListUnitsStream не отдал readonly=true: %v", unit)
	}
	waitVolumeMounted(t, e, token, storageUID, path)

	if rec := postControlPath(t, server.ControlHandler(), "/control/volume-remount", `{"ms":100}`); rec.Code != http.StatusNoContent {
		t.Fatalf("volume-remount: %d %s", rec.Code, rec.Body)
	}
	changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("readonly", false))
	if state := volumeState(t, e, token, storageUID, path); state.GetState() != archivepb.VolumeState_UNMOUNTED || state.GetReadonly() {
		t.Fatalf("сразу после readonly=false: %v, хотели UNMOUNTED ro=false", state)
	}
	waitVolumeMounted(t, e, token, storageUID, path)

	if rec := postControlPath(t, server.ControlHandler(), "/control/volume-remount", `{"ms":0}`); rec.Code != http.StatusNoContent {
		t.Fatalf("volume-remount 0: %d %s", rec.Code, rec.Body)
	}
	changeUnit(t, e, token, volumeUID, "ArchiveVolume", boolChangeProperty("readonly", true))
	if state := volumeState(t, e, token, storageUID, path); state.GetState() != archivepb.VolumeState_MOUNTED || !state.GetReadonly() {
		t.Fatalf("при ms=0: %v, хотели сразу MOUNTED ro=true", state)
	}
}
