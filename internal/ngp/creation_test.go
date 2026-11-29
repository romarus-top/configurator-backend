package ngp_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const adapterNode = "hosts/20000001-0000-4000-8000-000000000000"

func adapterDeviceProps(id string) map[string]any {
	return map[string]any{
		"vendor":       "ACME",
		"model":        "Camera1",
		"display_id":   id,
		"display_name": "Камера адаптера",
		"address":      "192.0.2.120",
		"port":         int32(80),
		"enabled":      true,
	}
}

func postAdapterControl(t *testing.T, server *fakengp.Server, path, body string) {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("POST %s: %d %s", path, recorder.Code, recorder.Body)
	}
}

func TestAddDeviceReturnsUID(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	server.ResetCalls()
	uid, result, err := conn.AddDevice(ctx, adapterNode, adapterDeviceProps("9101"))
	if err != nil {
		t.Fatalf("AddDevice: %v", err)
	}
	if uid != adapterNode+"/DeviceIpint.9101" || result.UID != uid || len(result.Failed) != 0 {
		t.Fatalf("AddDevice = uid %q, result %+v", uid, result)
	}
	if got := server.Calls()[configpb.ConfigurationService_ListUnitsStream_FullMethodName]; got != 1 {
		t.Fatalf("factory reads = %d, want 1", got)
	}
	if got := server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 1 {
		t.Fatalf("ChangeConfig calls = %d, want 1", got)
	}
	units, notFound, unreachable, err := conn.ListUnitsStream(ctx, []string{uid}, 0)
	if err != nil || len(units) != 1 || len(units[0].Children) != 1 || len(notFound) != 0 || len(unreachable) != 0 {
		t.Fatalf("created device: units=%v notFound=%v unreachable=%v err=%v", units, notFound, unreachable, err)
	}
}

func TestAddStorageAndVolume(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	storageUID, storageResult, err := conn.AddStorage(ctx, adapterNode, map[string]any{
		"color": "adapter-archive", "display_name": "Архив адаптера", "storage_type": "block", "day_depth": int32(30),
	})
	if err != nil || storageUID == "" || storageResult.UID != storageUID || len(storageResult.Failed) != 0 {
		t.Fatalf("AddStorage = uid %q, result %+v, err %v", storageUID, storageResult, err)
	}
	volumeUID, volumeResult, err := conn.AddVolume(ctx, storageUID, ngp.VolumeProps("block", "/var/lib/ngp/adapter.afs", 1<<30))
	if err != nil || volumeUID == "" || volumeResult.UID != volumeUID || len(volumeResult.Failed) != 0 {
		t.Fatalf("AddVolume = uid %q, result %+v, err %v", volumeUID, volumeResult, err)
	}
	units, _, _, err := conn.ListUnitsStream(ctx, []string{storageUID}, 0)
	if err != nil || len(units) != 1 {
		t.Fatalf("storage read: units=%v err=%v", units, err)
	}
	found := false
	for _, child := range units[0].Children {
		if child.UID == volumeUID && child.Type == "ArchiveVolume" {
			found = true
		}
	}
	if !found {
		t.Fatalf("volume %s missing from storage children: %v", volumeUID, units[0].Children)
	}
}

func TestRemoveFailedKeptAsIs(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: adapterNode + "/DeviceIpint.99999", Type: "DeviceIpint"}})
	if err != nil {
		t.Fatalf("Remove failed became Go error: %v", err)
	}
	if len(result.Failed) != 1 || result.Failed[0].Reason != "CONFIG_ERROR_UNKNOWN" || result.Failed[0].Description != "fanout request has failed" {
		t.Fatalf("Remove result = %+v", result)
	}
}

func TestIsPossibleToLaunchLimit(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/license-limit", `{"service":"DeviceIpint","limit":1}`)
	ok, err := conn.IsPossibleToLaunch(ctx, "DeviceIpint", 1)
	if err != nil || !ok {
		t.Fatalf("within limit: ok=%v err=%v", ok, err)
	}
	ok, err = conn.IsPossibleToLaunch(ctx, "DeviceIpint", 2)
	if err != nil || ok {
		t.Fatalf("over limit: ok=%v err=%v", ok, err)
	}
}

// З3-2: INACTIVE службы лицензий — ошибка ErrLicenseInactive, а не «нельзя запустить»
// (docs/dev-notes/работа/stand_z3_licread.out.txt:7-10).
func TestIsPossibleToLaunchInactive(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/license-limit", `{"inactive":true}`)
	if ok, err := conn.IsPossibleToLaunch(ctx, "DeviceIpint", 1); ok || !errors.Is(err, ngp.ErrLicenseInactive) {
		t.Fatalf("служба лицензий не работает: ok=%v err=%v", ok, err)
	}
}

func TestFormatAndPollState(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/format-duration", `{"ms":100}`)
	const (
		storageAP = "50000007-0000-4000-8000-000000000000/MultimediaStorage"
		volumeID  = "60000020-0000-4000-8000-000000000000"
	)
	result, err := conn.FormatVolumes(ctx, storageAP, []string{volumeID})
	if err != nil || result[volumeID] != archivepb.FormatVolumesResponse_DONE.String() {
		t.Fatalf("FormatVolumes = %v, err=%v", result, err)
	}
	state, err := conn.VolumesState(ctx, storageAP, []string{volumeID})
	// Л-2: после FormatVolumes стенд показывает UNMOUNTED с progress=100, FORMATTING не виден.
	if err != nil || state[volumeID].State != archivepb.VolumeState_UNMOUNTED.String() {
		t.Fatalf("initial state = %+v, err=%v", state, err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		state, err = conn.VolumesState(ctx, storageAP, []string{volumeID})
		if err == nil && state[volumeID].State == archivepb.VolumeState_MOUNTED.String() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state did not become MOUNTED: %+v, err=%v", state, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChangeGroupsAdapter(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	const id = "42000001-0000-4000-8000-000000000001"
	if err := conn.ChangeGroups(ctx, []ngp.Group{{UID: id, Name: "Папка адаптера"}}, nil); err != nil {
		t.Fatalf("ChangeGroups(add): %v", err)
	}
	groups, err := conn.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, group := range groups {
		if group.UID == id && group.ParentID != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("created group missing: %v", groups)
	}
	if err := conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: id}}); err != nil {
		t.Fatalf("ChangeGroups(remove): %v", err)
	}
}

func TestAddDropNodeAdapter(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	nodes, err := conn.FreeNodes(ctx)
	if err != nil || len(nodes) == 0 {
		t.Fatalf("FreeNodes = %v, err=%v", nodes, err)
	}
	name := nodes[0].Name
	status, err := conn.AddNode(ctx, name, nil)
	if err != nil || status != "OK" {
		t.Fatalf("AddNode = %q, err=%v", status, err)
	}
	status, err = conn.AddNode(ctx, name, nil)
	if err != nil || status != "NODE_IS_NOT_FREE" {
		t.Fatalf("second AddNode = %q, err=%v", status, err)
	}
	status, err = conn.DropNode(ctx, name)
	if err != nil || status != "OK" {
		t.Fatalf("DropNode = %q, err=%v", status, err)
	}
}

func TestProbeAndListDisksAdapter(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	descriptions, err := conn.Probe(ctx, "192.0.2.130:80:u:p|Axis", "", "")
	if err != nil || len(descriptions) != 1 || descriptions[0].SupportMode != "UNSUPPORTED" {
		t.Fatalf("Probe = %+v, err=%v", descriptions, err)
	}
	// З3-4: неизвестный brand — ошибка RPC, а не описание UNSUPPORTED.
	if _, err := conn.Probe(ctx, "192.0.2.130:80:u:p|UnknownVendor", "", ""); err == nil {
		t.Fatal("Probe с неизвестным brand прошёл")
	}
	// Блочное устройство набора — раздел с томом part на сервере 20000005.
	disks, err := conn.ListDisks(ctx, "20000005-0000-4000-8000-000000000000")
	if err != nil || len(disks) != 1 || disks[0].Path != "D:" || disks[0].SizeBytes == 0 {
		t.Fatalf("ListDisks = %+v, err=%v", disks, err)
	}
	roots, err := conn.ListRoots(ctx, strings.TrimPrefix(adapterNode, "hosts/"))
	if err != nil || len(roots) != 14 || roots[0].Type != "DIRECTORY" {
		t.Fatalf("ListRoots = %+v, err=%v", roots, err)
	}
}
