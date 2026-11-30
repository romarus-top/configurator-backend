package fakengp_test

import (
	"net/http"
	"strconv"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func setFakeDisk(t *testing.T, server *fakengp.Server, node, path string, capacity, free uint64) {
	t.Helper()
	body := `{"node":"` + node + `","path":"` + path + `","capacity":` + jsonUint(capacity) + `,"free":` + jsonUint(free) + `}`
	if rec := postControlPath(t, server.ControlHandler(), "/control/disks", body); rec.Code != http.StatusNoContent {
		t.Fatalf("POST /control/disks: %d %s", rec.Code, rec.Body)
	}
}

func jsonUint(value uint64) string {
	return strconv.FormatUint(value, 10)
}

func getFakeSpace(t *testing.T, e *env, token, node, path string) (*configpb.GetSpaceResponse, error) {
	t.Helper()
	return configpb.NewFileSystemBrowserClient(e.conn).GetSpace(withToken(token), &configpb.GetSpaceRequest{NodeName: node, Path: path})
}

func requireSpace(t *testing.T, e *env, token, node, path string, free, capacity uint64) {
	t.Helper()
	resp, err := getFakeSpace(t, e, token, node, path)
	if err != nil {
		t.Fatalf("GetSpace(%q): %v", path, err)
	}
	if resp.GetError().GetStatus() != configpb.FSError_OK || resp.GetSpaceInfo().GetFreeBytes() != free || resp.GetSpaceInfo().GetCapacityBytes() != capacity {
		t.Fatalf("GetSpace(%q) = %v, хотели free=%d capacity=%d", path, resp, free, capacity)
	}
}

func TestGetSpaceAfterVolume(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	const (
		root     = "/mnt/space"
		capacity = uint64(8 << 30)
		free     = uint64(6 << 30)
	)
	setFakeDisk(t, server, testNodeUID, root, capacity, free)
	requireSpace(t, e, token, testNodeUID, root, free, capacity)
	requireSpace(t, e, token, testNodeUID, root+"/nested/volume", free, capacity)

	blockStorage := addFakeStorage(t, e, token, "space-block", "block")
	const blockPath = root + "/block.afs"
	resp, err := addFakeVolume(t, e, token, blockStorage, "block", blockPath)
	if err != nil || len(resp.GetAdded()) != 1 {
		t.Fatalf("add block: resp=%v err=%v", resp, err)
	}
	requireSpace(t, e, token, testNodeUID, root, free-4_194_304, capacity)
	state := volumeState(t, e, token, blockStorage, blockPath)
	if state.GetUsedBytes() != 4_194_304 || state.GetCapacityBytes() != 1<<30 {
		t.Fatalf("block state = %v", state)
	}
	if resp := removeFakeUnit(t, e, token, resp.GetAdded()[0], "ArchiveVolume"); len(resp.GetFailed()) != 0 {
		t.Fatalf("remove block = %v", resp)
	}
	requireSpace(t, e, token, testNodeUID, root, free, capacity)

	objectStorage := addFakeStorage(t, e, token, "space-object", "object")
	objectUID := addObjectVolume(t, e, token, objectStorage, root+"/object")
	requireSpace(t, e, token, testNodeUID, root, free-20_480, capacity)
	objectID := fakeProperty(readChangeUnits(t, e, token, objectUID)[objectUID], "volume_id").GetValueString()
	state = volumeState(t, e, token, objectStorage, objectID)
	if state.GetUsedBytes() != 0 || state.GetCapacityBytes() != 1<<30 {
		t.Fatalf("object state = %v", state)
	}
	if resp := removeFakeUnit(t, e, token, objectUID, "ArchiveVolume"); len(resp.GetFailed()) != 0 {
		t.Fatalf("remove object = %v", resp)
	}
	requireSpace(t, e, token, testNodeUID, root, free, capacity)
}

func TestGetSpaceErrors(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	setFakeDisk(t, server, testNodeUID, "/mnt/errors", 1000, 700)
	requireSpace(t, e, token, "", "/mnt/errors", 700, 1000)

	// Диск набора без freeBytes: свободным считается весь sizeBytes, вложенный каталог наследует корень.
	requireSpace(t, e, token, testNodeUID, `D:\nested`, 13_194_139_533_312, 13_194_139_533_312)
	resp, err := getFakeSpace(t, e, token, testNodeUID, "/mnt/missing")
	if err != nil || resp.GetError().GetStatus() != configpb.FSError_NOT_FOUND {
		t.Fatalf("нет каталога: resp=%v err=%v, хотели OK/NOT_FOUND", resp, err)
	}
	for _, path := range []string{"", "relative/path"} {
		_, err := getFakeSpace(t, e, token, testNodeUID, path)
		if status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
			t.Errorf("path %q: %v, хотели INTERNAL Operation failed", path, err)
		}
	}
	_, err = getFakeSpace(t, e, token, "node-outside-domain", "/mnt/errors")
	if status.Code(err) != codes.Unavailable || status.Convert(err).Message() != "Can't get connection channel!" {
		t.Fatalf("чужой узел: %v", err)
	}
}

func TestObjectVolumeNoSpaceFails(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	setFakeDisk(t, server, testNodeUID, "/mnt/full", 8<<30, 1<<20)
	storageUID := addFakeStorage(t, e, token, "space-full-object", "object")
	resp, err := addFakeVolume(t, e, token, storageUID, "object", "/mnt/full/object")
	if err != nil || len(resp.GetAdded()) != 0 || len(resp.GetFailed()) != 1 {
		t.Fatalf("object без места: resp=%v err=%v", resp, err)
	}
	if len(resp.GetFailedReason()) != 1 || resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
		resp.GetFailedReason()[0].GetDescription() != "Operation failed" {
		t.Fatalf("failed_reason = %v", resp.GetFailedReason())
	}
	requireSpace(t, e, token, testNodeUID, "/mnt/full", 1<<20, 8<<30)
	units := readChangeUnits(t, e, token, storageUID)
	if len(units[storageUID].GetUnits()) != 0 {
		t.Fatalf("после отказа создан том: %v", units[storageUID])
	}
}

func TestBlockVolumeBiggerThanFreeCreated(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	setFakeDisk(t, server, testNodeUID, "/mnt/small", 8<<30, 1<<20)
	storageUID := addFakeStorage(t, e, token, "space-small-block", "block")
	resp, err := addFakeVolume(t, e, token, storageUID, "block", "/mnt/small/big.afs")
	if err != nil || len(resp.GetAdded()) != 1 || len(resp.GetFailed()) != 0 {
		t.Fatalf("block больше места: resp=%v err=%v", resp, err)
	}
	requireSpace(t, e, token, testNodeUID, "/mnt/small", 0, 8<<30)
	if state := volumeState(t, e, token, storageUID, "/mnt/small/big.afs"); state.GetUsedBytes() != 4_194_304 || state.GetCapacityBytes() != 1<<30 {
		t.Fatalf("state = %v", state)
	}
}
