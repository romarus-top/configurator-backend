package fakengp_test

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/tests/fakengp"
)

func addTestVolume(t *testing.T, fixture archiveBindingEnv, storageUID, volumeType, path string, format bool, key string) string {
	t.Helper()
	properties := []*configpb.Property{
		{
			Id: "volume_type", Value: &configpb.Property_ValueString{ValueString: volumeType},
			Properties: []*configpb.Property{{
				Id: "connection_params", Value: &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{
					Properties: []*configpb.Property{stringChangeProperty("path", path)},
				}},
			}},
		},
		boolChangeProperty("format", format),
	}
	if format {
		properties = append(properties, uint64ChangeProperty("volume_size", 1<<30))
	}
	if key != "" {
		properties = append(properties, stringChangeProperty("aes_key_hex", key))
	}
	resp, err := fixture.env.cfg.ChangeConfig(withToken(fixture.token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: storageUID, Type: "MultimediaStorage", Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: properties}},
		}},
	})
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("создание тома: resp=%v err=%v", resp, err)
	}
	return resp.GetAdded()[0]
}

func newVolumeEnv(t *testing.T, color, volumeType, path string, format bool, key string) (archiveBindingEnv, string, string) {
	t.Helper()
	fixture := newArchiveBindingEnv(t)
	storageUID := addFakeStorage(t, fixture.env, fixture.token, color, "object")
	fixture.storages = []fakengp.Storage{{Unit: fakengp.Unit{UID: storageUID}}}
	volumeUID := addTestVolume(t, fixture, storageUID, volumeType, path, format, key)
	return fixture, storageUID, volumeUID
}

func probeTestVolume(fixture archiveBindingEnv, volumeType, path, key string) (*archivepb.ProbeVolumeResponse, error) {
	return archivepb.NewArchiveVolumeServiceClient(fixture.env.conn).ProbeVolume(withToken(fixture.token), &archivepb.ProbeVolumeRequest{
		VolumeType: volumeType, NodeName: testNodeUID, ConnectionParams: map[string]string{"path": path}, AesKeyHex: key,
	})
}

func TestProbeVolumeObjectAndBlock(t *testing.T) {
	const path = "/var/lib/ngp/probe-object"
	fixture, _, _ := newVolumeEnv(t, "probe-object", "object", path, true, "")
	resp, err := probeTestVolume(fixture, "object", path, "")
	if err != nil || resp.GetStatusCode() != archivepb.ProbeVolumeResponse_OK || resp.GetLabel() != path {
		t.Fatalf("ProbeVolume(object): resp=%v err=%v", resp, err)
	}
	resp, err = probeTestVolume(fixture, "block", "/var/lib/ngp/probe.afs", "")
	if err != nil || resp.GetStatusCode() != archivepb.ProbeVolumeResponse_NOT_A_VOLUME ||
		resp.GetErrorDetails() != "ProbeVolume for block storage not implemented" {
		t.Fatalf("ProbeVolume(block): resp=%v err=%v", resp, err)
	}
	resp, err = probeTestVolume(fixture, "object", "/var/lib/ngp/no-such-volume", "")
	if err != nil || resp.GetStatusCode() != archivepb.ProbeVolumeResponse_NOT_A_VOLUME || !strings.Contains(resp.GetErrorDetails(), "not a volume") {
		t.Fatalf("ProbeVolume(несуществующий): resp=%v err=%v", resp, err)
	}
}

func TestProbeVolumeAESAfterFlush(t *testing.T) {
	const (
		path = "/var/lib/ngp/probe-aes"
		key1 = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
		key2 = "ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
	)
	fixture, _, volumeUID := newVolumeEnv(t, "probe-aes", "object", path, true, key1)
	_, resp := addTestArchiveContext(t, fixture, fixture.storages[0])
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("привязка: %v", resp.GetFailedReason())
	}
	source := historySource(t, fixture)
	setTestHistory(t, fixture, source, [][2]int64{{1000, 2000}}, false)
	for _, key := range []string{key2, ""} {
		got, err := probeTestVolume(fixture, "object", path, key)
		if err != nil || got.GetStatusCode() != archivepb.ProbeVolumeResponse_OK {
			t.Fatalf("до сброса ключ %q: resp=%v err=%v", key, got, err)
		}
	}
	change, err := changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
		Uid: volumeUID, Type: "ArchiveVolume", Properties: []*configpb.Property{stringChangeProperty("label", "После сброса")},
	})
	if err != nil || len(change.GetFailed()) != 0 {
		t.Fatalf("сброс правкой тома: resp=%v err=%v", change, err)
	}
	for _, tc := range []struct {
		key  string
		want archivepb.ProbeVolumeResponse_EProbeResultCode
	}{{key1, archivepb.ProbeVolumeResponse_OK}, {key2, archivepb.ProbeVolumeResponse_ENCRYPTED}, {"", archivepb.ProbeVolumeResponse_ENCRYPTED}} {
		got, err := probeTestVolume(fixture, "object", path, tc.key)
		if err != nil || got.GetStatusCode() != tc.want {
			t.Fatalf("после сброса ключ %q: status=%v err=%v", tc.key, got.GetStatusCode(), err)
		}
	}
	unit := readTestArchiveContext(t, fixture, volumeUID)
	storedKey := fakeProperty(unit, "aes_key_hex").GetValueString()
	if storedKey == "" || storedKey == key1 {
		t.Fatalf("ListUnitsStream отдал заданный ключ или пустое значение: %q", storedKey)
	}

	change, err = changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
		Uid: volumeUID, Type: "ArchiveVolume", Properties: []*configpb.Property{stringChangeProperty("aes_key_hex", key2)},
	})
	if err != nil || len(change.GetFailed()) != 0 {
		t.Fatalf("смена ключа: resp=%v err=%v", change, err)
	}
	oldKey, err := probeTestVolume(fixture, "object", path, key1)
	newKey, newErr := probeTestVolume(fixture, "object", path, key2)
	if err != nil || newErr != nil || oldKey.GetStatusCode() != archivepb.ProbeVolumeResponse_OK || newKey.GetStatusCode() != archivepb.ProbeVolumeResponse_ENCRYPTED {
		t.Fatalf("после смены ключа: old=%v err=%v new=%v err=%v", oldKey, err, newKey, newErr)
	}
	history, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{AccessPoint: source})
	if err != nil || history.GetResult() != archivepb.GetHistory2Response_TRY_LATER {
		t.Fatalf("запись после смены ключа: history=%v err=%v", history, err)
	}
	change, err = changeConfig(t, fixture.env, fixture.token, &configpb.Unit{
		Uid: volumeUID, Type: "ArchiveVolume", Properties: []*configpb.Property{stringChangeProperty("aes_key_hex", "")},
	})
	if err != nil || len(change.GetFailed()) != 0 {
		t.Fatalf("пустой ключ: resp=%v err=%v", change, err)
	}
	if got := fakeProperty(readTestArchiveContext(t, fixture, volumeUID), "aes_key_hex").GetValueString(); got == "" {
		t.Fatal("пустая строка сняла шифрование")
	}
	if got, err := probeTestVolume(fixture, "object", path, key1); err != nil || got.GetStatusCode() != archivepb.ProbeVolumeResponse_OK {
		t.Fatalf("старый ключ после пустой записи: resp=%v err=%v", got, err)
	}
}

func TestAttachExistingKeepsHistory(t *testing.T) {
	const path = "/var/lib/ngp/attach-existing"
	fixture, storageUID, _ := newVolumeEnv(t, "attach-existing", "object", path, true, "")
	uid, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("привязка: %v", resp.GetFailedReason())
	}
	source := historySource(t, fixture)
	intervals := [][2]int64{{1000, 2000}, {4000, 5000}}
	setTestHistory(t, fixture, source, intervals, false)
	if resp := removeFakeUnit(t, fixture.env, fixture.token, storageUID, "MultimediaStorage"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление хранилища с сохранением: %v", resp.GetFailedReason())
	}
	if got, err := probeTestVolume(fixture, "object", path, ""); err != nil || got.GetStatusCode() != archivepb.ProbeVolumeResponse_OK {
		t.Fatalf("сохранённый том: resp=%v err=%v", got, err)
	}

	storageUID = addFakeStorage(t, fixture.env, fixture.token, "attach-existing", "object")
	fixture.storages[0].UID = storageUID
	addTestVolume(t, fixture, storageUID, "object", path, false, "")
	recreated, resp := addTestArchiveContext(t, fixture, fixture.storages[0], boolChangeProperty("constant_recording", true))
	if recreated != uid || len(resp.GetFailed()) != 0 {
		t.Fatalf("повторная привязка: uid %q → %q failed=%v", uid, recreated, resp.GetFailedReason())
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		history, err := archivepb.NewArchiveServiceClient(fixture.env.conn).GetHistory2(withToken(fixture.token), &archivepb.GetHistory2Request{
			AccessPoint: source, BeginTime: 0, EndTime: 6000,
		})
		if err == nil && history.GetResult() == archivepb.GetHistory2Response_FULL && len(history.GetIntervals()) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("прежняя история не восстановлена: history=%v err=%v", history, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestVolumeKeepFilesThenProbe(t *testing.T) {
	const path = "/var/lib/ngp/keep-files"
	fixture, _, volumeUID := newVolumeEnv(t, "keep-files", "object", path, true, "")
	if resp := removeFakeUnit(t, fixture.env, fixture.token, volumeUID, "ArchiveVolume"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление последнего тома: %v", resp.GetFailedReason())
	}
	if got, err := probeTestVolume(fixture, "object", path, ""); err != nil || got.GetStatusCode() != archivepb.ProbeVolumeResponse_OK {
		t.Fatalf("ProbeVolume после keepFiles: resp=%v err=%v", got, err)
	}
}

func TestListDirectoryPathSemantics(t *testing.T) {
	const path = "/var/lib/ngp/directory-volume"
	fixture, _, _ := newVolumeEnv(t, "directory-volume", "object", path, true, "")
	client := configpb.NewFileSystemBrowserClient(fixture.env.conn)
	direct, err := client.ListDirectory(withToken(fixture.token), &configpb.ListDirectoryRequest{NodeName: testNodeUID, Path: path})
	if err != nil || direct.GetError() != nil {
		t.Fatalf("ListDirectory: resp=%v err=%v", direct, err)
	}
	trailing, err := client.ListDirectory(withToken(fixture.token), &configpb.ListDirectoryRequest{NodeName: testNodeUID, Path: path + "/"})
	if err != nil || trailing.GetError() != nil || len(trailing.GetEntries()) != len(direct.GetEntries()) {
		t.Fatalf("концевой /: resp=%v err=%v", trailing, err)
	}
	for _, candidate := range []string{strings.ToUpper(path), path + "/missing"} {
		resp, err := client.ListDirectory(withToken(fixture.token), &configpb.ListDirectoryRequest{NodeName: testNodeUID, Path: candidate})
		if err != nil || resp.GetError().GetStatus() != configpb.FSError_NOT_FOUND {
			t.Fatalf("ListDirectory(%q): resp=%v err=%v", candidate, resp, err)
		}
	}
	resp, err := client.ListDirectory(withToken(fixture.token), &configpb.ListDirectoryRequest{NodeName: testNodeUID, Path: `\\192.168.1.138`})
	if err != nil || resp.GetError().GetStatus() != configpb.FSError_PERMISSIONS_ERROR || status.Code(err) != codes.OK {
		t.Fatalf("SMB без ресурса: resp=%v err=%v", resp, err)
	}
}
