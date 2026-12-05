package fakengp_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
	"configurator-backend/tests/fakengp"
)

const (
	testNodeUID = "20000001-0000-4000-8000-000000000000"
	testNode    = "hosts/" + testNodeUID
)

func boolChangeProperty(id string, value bool) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueBool{ValueBool: value}}
}

func uint64ChangeProperty(id string, value uint64) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueUint64{ValueUint64: value}}
}

func addFakeDevice(t *testing.T, e *env, token, id, name string) string {
	t.Helper()
	return addFakeDeviceWithProps(t, e, token, []*configpb.Property{
		stringChangeProperty("vendor", "ACME"),
		stringChangeProperty("model", "Camera1"),
		stringChangeProperty("display_id", id),
		stringChangeProperty("display_name", name),
		stringChangeProperty("address", "192.0.2.90"),
		int32ChangeProperty("port", 80),
		boolChangeProperty("enabled", true),
	})
}

func addFakeDeviceWithProps(t *testing.T, e *env, token string, props []*configpb.Property) string {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: testNode, Type: "Node",
			Units: []*configpb.Unit{{Type: "DeviceIpint", Properties: props}},
		}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(add device): %v", err)
	}
	if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("ChangeConfig(add device) = %v", resp)
	}
	return resp.GetAdded()[0]
}

func removeFakeUnit(t *testing.T, e *env, token, uid, unitType string) *configpb.ChangeConfigResponse {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		Removed: []*configpb.Unit{{Uid: uid, Type: unitType}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(remove %s): %v", uid, err)
	}
	return resp
}

func addFakeStorage(t *testing.T, e *env, token, color, storageType string) string {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: testNode, Type: "Node",
			Units: []*configpb.Unit{{Type: "MultimediaStorage", Properties: []*configpb.Property{
				stringChangeProperty("color", color),
				stringChangeProperty("display_name", "Архив "+color),
				stringChangeProperty("storage_type", storageType),
				int32ChangeProperty("day_depth", 30),
			}}},
		}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(add storage): %v", err)
	}
	if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("ChangeConfig(add storage) = %v", resp)
	}
	return resp.GetAdded()[0]
}

func addFakeVolume(t *testing.T, e *env, token, storageUID, volumeType, path string) (*configpb.ChangeConfigResponse, error) {
	t.Helper()
	return e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: storageUID, Type: "MultimediaStorage",
			Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: []*configpb.Property{
				// Путь вложен в volume_type, как у клиента AxxonNext (Т1-1).
				{Id: "volume_type", Value: &configpb.Property_ValueString{ValueString: volumeType}, Properties: []*configpb.Property{
					{Id: "connection_params", Value: &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{
						Properties: []*configpb.Property{stringChangeProperty("path", path)},
					}}},
				}},
				uint64ChangeProperty("volume_size", 1<<30),
				boolChangeProperty("format", true),
			}}},
		}},
	})
}

// Реальный NGP разбирает archiveBinding как имя точки доступа хранилища
// (../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:306-310): uid без «/MultimediaStorage» не проходит
// PrepareAddUnit, и ChangeConfig отвечает «No suitable configurator found»
// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2726-2741). Значения — из factory узла
// (docs/dev-notes/работа/stand_probe_factory_archivebinding.out.txt).
func TestAddDeviceArchiveBindingNeedsStorageAccessPoint(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: testNode, Type: "Node", Units: []*configpb.Unit{{Type: "DeviceIpint", Properties: []*configpb.Property{
			stringChangeProperty("vendor", "ACME"), stringChangeProperty("model", "Camera1"),
			stringChangeProperty("display_id", "9002"),
			stringChangeProperty("archiveBinding", "50000001-0000-4000-8000-000000000000"),
		}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetAdded()) != 0 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND ||
		resp.GetFailedReason()[0].GetDescription() != "No suitable configurator found" {
		t.Fatalf("ChangeConfig с uid хранилища вместо точки доступа = %v", resp)
	}
}

func TestAddDeviceBuildsChildren(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := "50000001-0000-4000-8000-000000000000"
	uid := addFakeDeviceWithProps(t, e, token, []*configpb.Property{
		stringChangeProperty("vendor", "ACME"),
		stringChangeProperty("model", "Camera1"),
		stringChangeProperty("display_id", "9001"),
		stringChangeProperty("display_name", "Новая камера"),
		stringChangeProperty("address", "192.0.2.91"),
		stringChangeProperty("archiveBinding", storageUID+"/MultimediaStorage"),
		stringChangeProperty("recordingMode", "always"),
	})
	if want := testNode + "/DeviceIpint.9001"; uid != want {
		t.Fatalf("created uid = %q, want %q", uid, want)
	}
	channelUID := uid + "/VideoChannel.0"
	streamUID := channelUID + "/Streaming.0"
	units := readChangeUnits(t, e, token, uid, channelUID, storageUID)
	device := units[uid]
	if device == nil || device.GetType() != "DeviceIpint" || device.GetDisplayName() != "Новая камера" {
		t.Fatalf("device = %v", device)
	}
	if len(device.GetUnits()) != 1 || device.GetUnits()[0].GetUid() != channelUID {
		t.Fatalf("model children = %v", device.GetUnits())
	}
	channel := units[channelUID]
	if channel == nil || channel.GetType() != "VideoChannel" || channel.GetAccessPoint() == "" || len(channel.GetUnits()) != 1 {
		t.Fatalf("channel = %v", channel)
	}
	if stream := channel.GetUnits()[0]; stream.GetUid() != streamUID || stream.GetType() != "Streaming" {
		t.Fatalf("primary stream = %v", stream)
	}
	foundBinding := false
	for _, child := range units[storageUID].GetUnits() {
		if child.GetType() == "ArchiveContext" && fakeProperty(child, "camera_ref").GetValueString() == channel.GetAccessPoint() {
			// СП-1: полные свойства привязки — по её uid.
			full := listFakeUnits(t, e, token, 0, child.GetUid()).GetUnits()
			foundBinding = len(full) == 1 && fakeProperty(full[0], "constant_recording").GetValueBool()
		}
	}
	if !foundBinding {
		t.Fatalf("archiveBinding not applied: %v", units[storageUID].GetUnits())
	}
	if camera := findDomainCamera(t, e, channel.GetAccessPoint()); camera == nil || camera.GetDisplayName() != "Новая камера" {
		t.Fatalf("ListCameras after create = %v", camera)
	}
}

// З1-1: стенд на создание DeviceIpint с занятым display_id и MultimediaStorage с занятым color
// отвечает failed с родителем Node и вложенным объектом, без кода, «fanout request has failed»;
// старый пакет цел, событий нет (docs/dev-notes/работа/stand_z1.out.txt:668-672).
func TestAddTakenDisplayIDAndColorFail(t *testing.T) {
	n := loadedNotifierEnv(t)
	storageUID := addFakeStorage(t, n.env, n.token, "z1-color", "block")
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, cancel := n.pull(t, "z1-taken", filters)
	defer cancel()
	n.awaitActive(t, "z1-taken", filters)
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID, storageUID)

	cases := []struct {
		name string
		unit *configpb.Unit
	}{
		{"устройство", &configpb.Unit{Type: "DeviceIpint", Properties: []*configpb.Property{
			stringChangeProperty("vendor", "ACME"), stringChangeProperty("model", "Camera1"),
			stringChangeProperty("display_id", strings.TrimPrefix(fakeDeviceUID, testNode+"/DeviceIpint.")),
			stringChangeProperty("display_name", "Поверх первой"),
		}}},
		{"хранилище", &configpb.Unit{Type: "MultimediaStorage", Properties: []*configpb.Property{
			stringChangeProperty("color", "z1-color"), stringChangeProperty("display_name", "Второй архив"),
		}}},
	}
	for _, c := range cases {
		resp, err := n.env.cfg.ChangeConfig(withToken(n.token), &configpb.ChangeConfigRequest{
			ForceAddUnits: true,
			Added:         []*configpb.Unit{{Uid: testNode, Type: "Node", Units: []*configpb.Unit{c.unit}}},
		})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if len(resp.GetAdded()) != 0 || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 {
			t.Fatalf("%s: ответ = %v", c.name, resp)
		}
		failed, reason := resp.GetFailed()[0], resp.GetFailedReason()[0]
		if failed.GetUid() != testNode || failed.GetType() != "Node" || len(failed.GetUnits()) != 1 ||
			failed.GetUnits()[0].GetType() != c.unit.GetType() {
			t.Fatalf("%s: failed = %v", c.name, failed)
		}
		if reason.GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN || reason.GetDescription() != "fanout request has failed" {
			t.Fatalf("%s: причина = %v", c.name, reason)
		}
	}
	after := readChangeUnits(t, n.env, n.token, fakeDeviceUID, storageUID)
	for _, uid := range []string{fakeDeviceUID, storageUID} {
		if after[uid] == nil || after[uid].GetDisplayName() != before[uid].GetDisplayName() ||
			after[uid].GetConfigEtag() != before[uid].GetConfigEtag() {
			t.Fatalf("%s изменился: до %v, после %v", uid, before[uid], after[uid])
		}
	}
	expectNoEvent(t, stream, cancel)
}

func TestRemoveDeviceCascade(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := addFakeDevice(t, e, token, "9003", "Удаляемая камера")
	channelUID := uid + "/VideoChannel.0"
	channel := readChangeUnits(t, e, token, channelUID)[channelUID]
	detectorResp, err := e.cfg.ChangeConfig(withToken(token), addDetectorRequest(channelUID, "", "Каскадный детектор"))
	if err != nil || len(detectorResp.GetAdded()) != 1 {
		t.Fatalf("add detector: resp=%v err=%v", detectorResp, err)
	}
	detectorUID := detectorResp.GetAdded()[0]
	folder := "40000002-0000-4000-8000-000000000000"
	membership, err := groupspb.NewGroupManagerClient(e.conn).SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{
		AddedObjects: []*groupspb.Membership{{Object: channel.GetAccessPoint(), GroupId: folder}},
	})
	if err != nil || len(membership.GetFailedAddedObjects()) != 0 {
		t.Fatalf("membership: resp=%v err=%v", membership, err)
	}

	if resp := removeFakeUnit(t, e, token, uid, "DeviceIpint"); len(resp.GetFailed()) != 0 {
		t.Fatalf("remove device = %v", resp)
	}
	units := readChangeUnits(t, e, token, uid, channelUID, channelUID+"/Streaming.0", detectorUID, folder)
	for _, gone := range []string{uid, channelUID, channelUID + "/Streaming.0", detectorUID} {
		if units[gone] != nil {
			t.Errorf("%s survived device removal", gone)
		}
	}
	if groups, err := groupspb.NewGroupManagerClient(e.conn).ListGroups(withToken(token), &groupspb.ListGroupsRequest{}); err != nil {
		t.Fatal(err)
	} else if !slices.ContainsFunc(groups.GetGroups(), func(g *groupspb.Group) bool { return g.GetGroupId() == folder }) {
		t.Fatal("device removal deleted a group")
	}
}

func TestRemoveTwiceFails(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := addFakeDevice(t, e, token, "9004", "Два удаления")
	if resp := removeFakeUnit(t, e, token, uid, "DeviceIpint"); len(resp.GetFailed()) != 0 {
		t.Fatalf("first remove = %v", resp)
	}
	resp := removeFakeUnit(t, e, token, uid, "DeviceIpint")
	if len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN {
		t.Fatalf("second remove = %v", resp)
	}
}

func TestChangeGroupsSubtree(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := groupspb.NewGroupManagerClient(e.conn)
	const (
		root     = "41000001-0000-4000-8000-000000000001"
		child    = "41000001-0000-4000-8000-000000000002"
		survivor = "40000002-0000-4000-8000-000000000000"
	)
	_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: root, Name: "Корень"},
		{GroupId: child, Name: "Потомок", Parent: root},
	}})
	if err != nil {
		t.Fatalf("ChangeGroups(add): %v", err)
	}
	groups, err := client.ListGroups(withToken(token), &groupspb.ListGroupsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, parent string }{{root, defaultGroupID}, {child, root}} {
		if !slices.ContainsFunc(groups.GetGroups(), func(g *groupspb.Group) bool {
			return g.GetGroupId() == tc.id && g.GetParent() == tc.parent
		}) {
			t.Errorf("group %s with parent %s not created: %v", tc.id, tc.parent, groups.GetGroups())
		}
	}
	if _, err := client.SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{AddedObjects: []*groupspb.Membership{
		{Object: cameraUID, GroupId: root}, {Object: cameraUID, GroupId: survivor},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{RemovedGroups: []string{root}}); err != nil {
		t.Fatalf("ChangeGroups(remove): %v", err)
	}
	groups, _ = client.ListGroups(withToken(token), &groupspb.ListGroupsRequest{})
	for _, id := range []string{root, child} {
		if slices.ContainsFunc(groups.GetGroups(), func(g *groupspb.Group) bool { return g.GetGroupId() == id }) {
			t.Errorf("group %s survived subtree removal", id)
		}
	}
	camera, notFound := batchGetFakeCamera(t, e, cameraUID)
	if camera == nil || len(notFound) != 0 || slices.Contains(camera.GetGroupIds(), root) || !slices.Contains(camera.GetGroupIds(), survivor) {
		t.Fatalf("camera membership after folder removal = %v, not_found=%v", camera, notFound)
	}
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{RemovedGroups: []string{root}}); status.Code(err) != codes.Internal {
		t.Fatalf("remove missing group = %v, want INTERNAL", err)
	}
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{Name: "Без id"}}}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty group id = %v, want INVALID_ARGUMENT", err)
	}
}

func TestChangeGroupsRejectsDuplicateAndUnknownParentAtomically(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := groupspb.NewGroupManagerClient(e.conn)
	const id = "41000002-0000-4000-8000-000000000001"
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{GroupId: id, Name: "Первый"}}}); err != nil {
		t.Fatal(err)
	}
	_, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: "41000002-0000-4000-8000-000000000002", Name: "Не должно записаться"},
		{GroupId: id, Name: "Повтор"},
	}})
	if status.Code(err) != codes.Internal {
		t.Fatalf("duplicate = %v, want INTERNAL", err)
	}
	groups, _ := client.ListGroups(withToken(token), &groupspb.ListGroupsRequest{})
	if slices.ContainsFunc(groups.GetGroups(), func(g *groupspb.Group) bool { return g.GetGroupId() == "41000002-0000-4000-8000-000000000002" }) {
		t.Fatal("failed ChangeGroups committed a partial set")
	}
	if _, err := client.ChangeGroups(withToken(token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{
		GroupId: "41000002-0000-4000-8000-000000000003", Parent: "missing", Name: "Нет родителя",
	}}}); status.Code(err) != codes.Internal {
		t.Fatalf("unknown parent = %v, want INTERNAL", err)
	}
}

func TestStorageThenVolume(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := addFakeStorage(t, e, token, "fake-archive-a", "block")
	if want := testNode + "/MultimediaStorage.fake-archive-a"; storageUID != want {
		t.Fatalf("storage uid = %q, want %q", storageUID, want)
	}
	resp, err := addFakeVolume(t, e, token, storageUID, "block", "/var/lib/ngp/fake-archive-a.afs")
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("add volume: resp=%v err=%v", resp, err)
	}
	volumeUID := resp.GetAdded()[0]
	units := readChangeUnits(t, e, token, storageUID, volumeUID)
	if units[storageUID] == nil || units[volumeUID] == nil || units[volumeUID].GetType() != "ArchiveVolume" {
		t.Fatalf("storage/volume = %v", units)
	}
	// NGP отдаёт у block-тома только volume_id (путь) и readonly; uid — base32 пути (Т1-2, Т1-3).
	if prop := fakeProperty(units[volumeUID], "volume_id"); prop == nil || prop.GetValueString() != "/var/lib/ngp/fake-archive-a.afs" {
		t.Fatalf("volume_id = %v", prop)
	}
	for _, name := range []string{"path", "volume_type", "disk", "mode"} {
		if prop := fakeProperty(units[volumeUID], name); prop != nil {
			t.Errorf("том отдаёт %s = %v, NGP его не отдаёт", name, prop)
		}
	}
	if want := storageUID + "/ArchiveVolume.F53GC4RPNRUWEL3OM5YC6ZTBNNSS2YLSMNUGS5TFFVQS4YLGOM"; volumeUID != want {
		t.Fatalf("volume uid = %q, want %q", volumeUID, want)
	}
	again, err := addFakeVolume(t, e, token, storageUID, "block", "/var/lib/ngp/fake-archive-a.afs")
	if err != nil || len(again.GetFailedReason()) != 1 ||
		again.GetFailedReason()[0].GetDescription() != "can't add volume to archive, such volume already exists" {
		t.Fatalf("тот же путь = %v err=%v", again, err)
	}
}

// Т1-1: плоский path на верхнем уровне NGP не читает (stand_t1_volumes.out.txt:21).
func TestFlatVolumePathRejected(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	storageUID := addFakeStorage(t, e, token, "fake-archive-flat", "block")
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: storageUID, Type: "MultimediaStorage", Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: []*configpb.Property{
			stringChangeProperty("volume_type", "block"),
			stringChangeProperty("path", "/var/lib/ngp/flat.afs"),
			uint64ChangeProperty("volume_size", 1<<30),
		}}}}},
	})
	if err != nil || len(resp.GetFailedReason()) != 1 {
		t.Fatalf("flat = %v err=%v", resp, err)
	}
	reason := resp.GetFailedReason()[0]
	if reason.GetCode() != configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT ||
		reason.GetDescription() != "can't add volume to archive, file path is empty" ||
		!slices.Equal(reason.GetProperties(), []string{"file_name", "path"}) {
		t.Fatalf("reason = %v", reason)
	}
}

func TestVolumeWithoutStorageNotFound(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := addFakeVolume(t, e, token, testNode+"/MultimediaStorage.missing", "block", "/var/lib/ngp/missing.afs")
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND || len(resp.GetAdded()) != 0 {
		t.Fatalf("volume without storage = %v", resp)
	}
}

func TestRemoveStorageSwitchesDefaultArchive(t *testing.T) {
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	st := loadOneDomain(t, nil)
	const (
		mainStorage  = "50000001-0000-4000-8000-000000000000"
		extraStorage = "50000004-0000-4000-8000-000000000000"
	)
	st.Bindings = append(st.Bindings, fakengp.Binding{StorageUID: extraStorage, CameraRef: cameraUID, Props: map[string]any{"constant_recording": false}})
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	if resp := removeFakeUnit(t, e, token, mainStorage, "MultimediaStorage"); len(resp.GetFailed()) != 0 {
		t.Fatalf("remove storage = %v", resp)
	}
	units := readChangeUnits(t, e, token, mainStorage, extraStorage, st.Cameras[0].DeviceUID)
	if units[mainStorage] != nil || units[extraStorage] == nil {
		t.Fatalf("storages after removal = %v", units)
	}
	if got := st.Cameras[0].Props["archiveId"]; got != extraStorage {
		t.Fatalf("default archive = %v, want %s", got, extraStorage)
	}
	found := false
	for _, child := range units[extraStorage].GetUnits() {
		if child.GetType() == "ArchiveContext" && fakeProperty(child, "camera_ref").GetValueString() == cameraUID {
			found = true
		}
	}
	if !found {
		t.Fatal("existing extra binding did not survive")
	}
}

func TestFormatBlockThenMounted(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/format-duration", `{"ms":200}`); rec.Code != http.StatusNoContent {
		t.Fatalf("format-duration: %d %s", rec.Code, rec.Body)
	}
	client := archivepb.NewArchiveServiceClient(e.conn)
	const (
		storageAP = "50000007-0000-4000-8000-000000000000/MultimediaStorage"
		volumeID  = "60000020-0000-4000-8000-000000000000"
	)
	resp, err := client.FormatVolumes(withToken(token), &archivepb.FormatVolumesRequest{
		AccessPoint: storageAP, Volumes: []*archivepb.FormatVolumesRequest_Volume{{Id: volumeID}},
	})
	if err != nil || len(resp.GetResults()) != 1 || resp.GetResults()[0].GetStatusCode() != archivepb.FormatVolumesResponse_DONE {
		t.Fatalf("FormatVolumes: resp=%v err=%v", resp, err)
	}
	state, err := client.GetVolumesState(withToken(token), &archivepb.GetVolumesStateRequest{AccessPoint: storageAP, VolumeIds: []string{volumeID}})
	if err != nil || state.GetVolumesState()[volumeID].GetState() != archivepb.VolumeState_UNMOUNTED ||
		state.GetVolumesState()[volumeID].GetProgress().GetValue() != 100 {
		t.Fatalf("initial state: resp=%v err=%v, want UNMOUNTED progress=100", state, err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		state, err = client.GetVolumesState(withToken(token), &archivepb.GetVolumesStateRequest{AccessPoint: storageAP, VolumeIds: []string{volumeID}})
		if err == nil && state.GetVolumesState()[volumeID].GetState() == archivepb.VolumeState_MOUNTED {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("volume did not mount: resp=%v err=%v", state, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNewBlockVolumeUnmountsBeforeMounted(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	if rec := postControlPath(t, server.ControlHandler(), "/control/format-duration", `{"ms":200}`); rec.Code != http.StatusNoContent {
		t.Fatalf("format-duration: %d %s", rec.Code, rec.Body)
	}
	storageUID := addFakeStorage(t, e, token, "new-block", "block")
	const path = "/mnt/new-block.afs"
	resp, err := addFakeVolume(t, e, token, storageUID, "block", path)
	if err != nil || len(resp.GetAdded()) != 1 || len(resp.GetFailed()) != 0 {
		t.Fatalf("add volume: resp=%v err=%v", resp, err)
	}
	client := archivepb.NewArchiveServiceClient(e.conn)
	request := &archivepb.GetVolumesStateRequest{AccessPoint: storageUID + "/MultimediaStorage", VolumeIds: []string{path}}
	state, err := client.GetVolumesState(withToken(token), request)
	if err != nil || state.GetVolumesState()[path].GetState() != archivepb.VolumeState_UNMOUNTED ||
		state.GetVolumesState()[path].GetProgress().GetValue() != 100 {
		t.Fatalf("new volume state: resp=%v err=%v, want UNMOUNTED progress=100", state, err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		state, err = client.GetVolumesState(withToken(token), request)
		if err == nil && state.GetVolumesState()[path].GetState() == archivepb.VolumeState_MOUNTED {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("new volume did not mount: resp=%v err=%v", state, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNewStorageResolveDelay(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{StorageResolveDelay: 200 * time.Millisecond})
	storageUID := addFakeStorage(t, e, token, "resolve-delay", "block")
	client := archivepb.NewArchiveServiceClient(e.conn)
	request := &archivepb.GetVolumesStateRequest{AccessPoint: storageUID + "/MultimediaStorage"}
	_, err := client.GetVolumesState(withToken(token), request)
	wantMessage := "Can't resolve reference to " + storageUID + "/MultimediaStorage"
	if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != wantMessage {
		t.Fatalf("new storage state error = %v, want INVALID_ARGUMENT %q", err, wantMessage)
	}
	deadline := time.Now().Add(time.Second)
	for {
		state, err := client.GetVolumesState(withToken(token), request)
		if err == nil {
			if len(state.GetVolumesState()) != 0 {
				t.Fatalf("new storage volumes = %v, want empty", state)
			}
			break
		}
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("state after resolve window = %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("storage reference did not resolve: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFormatObjectDoneNoop(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := archivepb.NewArchiveServiceClient(e.conn)
	const (
		storageAP = "50000001-0000-4000-8000-000000000000/MultimediaStorage"
		volumeID  = "60000001-0000-4000-8000-000000000000"
	)
	resp, err := client.FormatVolumes(withToken(token), &archivepb.FormatVolumesRequest{
		AccessPoint: storageAP, Volumes: []*archivepb.FormatVolumesRequest_Volume{{Id: volumeID}},
	})
	if err != nil || len(resp.GetResults()) != 1 || resp.GetResults()[0].GetStatusCode() != archivepb.FormatVolumesResponse_DONE {
		t.Fatalf("object FormatVolumes: resp=%v err=%v", resp, err)
	}
	state, err := client.GetVolumesState(withToken(token), &archivepb.GetVolumesStateRequest{AccessPoint: storageAP, VolumeIds: []string{volumeID}})
	if err != nil || state.GetVolumesState()[volumeID].GetState() != archivepb.VolumeState_MOUNTED {
		t.Fatalf("object state changed: resp=%v err=%v", state, err)
	}
}

func TestAddDropNode(t *testing.T) {
	e, _ := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	client := domainpb.NewDomainManagerClient(e.conn)
	st := loadOneDomain(t, nil)
	if len(st.FreeNodes) == 0 {
		t.Fatal("no free node in fixture")
	}
	name := st.FreeNodes[0].UID
	resp, err := client.AddNode(withToken(token), &domainpb.AddNodeRequest{NodeName: name})
	if err != nil || resp.GetStatus() != domainpb.AddNodeResponse_OK || resp.GetNodeName() != name {
		t.Fatalf("AddNode: resp=%v err=%v", resp, err)
	}
	resp, err = client.AddNode(withToken(token), &domainpb.AddNodeRequest{NodeName: name})
	if err != nil || resp.GetStatus() != domainpb.AddNodeResponse_NODE_IS_NOT_FREE {
		t.Fatalf("second AddNode: resp=%v err=%v", resp, err)
	}
	nodes, err := client.EnumerateNodes(withToken(token), &domainpb.EnumerateNodesRequest{})
	if err != nil || !slices.ContainsFunc(nodes.GetNodes(), func(n *domainpb.Node) bool { return n.GetName() == name }) ||
		slices.ContainsFunc(nodes.GetFreeNodes(), func(n *domainpb.Node) bool { return n.GetName() == name }) {
		t.Fatalf("EnumerateNodes after add: resp=%v err=%v", nodes, err)
	}
	drop, err := client.DropNode(withToken(token), &domainpb.DropNodeRequest{NodeName: name})
	if err != nil || drop.GetStatus() != domainpb.DropNodeResponse_OK {
		t.Fatalf("DropNode: resp=%v err=%v", drop, err)
	}
	drop, err = client.DropNode(withToken(token), &domainpb.DropNodeRequest{NodeName: name})
	if err != nil || drop.GetStatus() != domainpb.DropNodeResponse_FAILED {
		t.Fatalf("second DropNode: resp=%v err=%v", drop, err)
	}
}

func TestLicenseLimit(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/license-limit", `{"service":"DeviceIpint","limit":1}`); rec.Code != http.StatusNoContent {
		t.Fatalf("license-limit: %d %s", rec.Code, rec.Body)
	}
	client := licensepb.NewLicenseServiceClient(e.conn)
	resp, err := client.IsPossibleToLaunch(withToken(token), &licensepb.IsPossibleToLaunchRequest{ServiceName: "DeviceIpint", Quantity: 1})
	if err != nil || !resp.GetIsPossible() {
		t.Fatalf("within limit: resp=%v err=%v", resp, err)
	}
	resp, err = client.IsPossibleToLaunch(withToken(token), &licensepb.IsPossibleToLaunchRequest{ServiceName: "DeviceIpint", Quantity: 2})
	if err != nil || resp.GetIsPossible() || resp.GetError().GetCode() != int32(licensepb.Code_LIMIT_EXCEEDED) {
		t.Fatalf("over limit: resp=%v err=%v", resp, err)
	}
}

func TestControlFailNext(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/fail-next", `{"method":"ChangeConfig","n":2}`); rec.Code != http.StatusNoContent {
		t.Fatalf("fail-next: %d %s", rec.Code, rec.Body)
	}
	change := &configpb.Unit{Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "После отказа"),
	}}
	if resp, err := changeConfig(t, e, token, change); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("first call: resp=%v err=%v", resp, err)
	}
	if _, err := changeConfig(t, e, token, change); status.Code(err) != codes.Unavailable {
		t.Fatalf("second call = %v, want UNAVAILABLE", err)
	}
	if resp, err := changeConfig(t, e, token, change); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("third call: resp=%v err=%v", resp, err)
	}
}

func TestAdditionalStreamOnlyLastRemovable(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addFakeDevice(t, e, token, "9005", "Потоки")
	channelUID := deviceUID + "/VideoChannel.0"
	addStream := func(id int32) string {
		t.Helper()
		resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
			Uid: channelUID, Type: "VideoChannel", Units: []*configpb.Unit{{Type: "Streaming", Properties: []*configpb.Property{
				int32ChangeProperty("streaming_id", id),
			}}},
		}}})
		if err != nil || len(resp.GetAdded()) != 1 || len(resp.GetFailed()) != 0 {
			t.Fatalf("add stream %d: resp=%v err=%v", id, resp, err)
		}
		return resp.GetAdded()[0]
	}
	// Стенд (З1-2, П13-13): response.added на единицу больше нулевой позиции ListUnitsStream.
	if got, want := addStream(1), channelUID+"/Streaming.2"; got != want {
		t.Fatalf("second stream response = %q, want %q", got, want)
	}
	if got, want := addStream(2), channelUID+"/Streaming.3"; got != want {
		t.Fatalf("third stream response = %q, want %q", got, want)
	}
	for _, uid := range []string{channelUID + "/Streaming.0", channelUID + "/Streaming.1"} {
		if resp := removeFakeUnit(t, e, token, uid, "Streaming"); len(resp.GetFailed()) != 1 {
			t.Fatalf("remove non-last %s = %v", uid, resp)
		}
	}
	if resp := removeFakeUnit(t, e, token, channelUID+"/Streaming.2", "Streaming"); len(resp.GetFailed()) != 0 {
		t.Fatalf("remove last = %v", resp)
	}
	channel := readChangeUnits(t, e, token, channelUID)[channelUID]
	if len(channel.GetUnits()) != 2 || channel.GetUnits()[0].GetUid() != channelUID+"/Streaming.0" || channel.GetUnits()[1].GetUid() != channelUID+"/Streaming.1" {
		t.Fatalf("streams after removal = %v", channel.GetUnits())
	}
}

func TestProbeResultsAndListDirectory(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	discovery := discoverypb.NewDiscoveryServiceClient(e.conn)
	for _, tc := range []struct {
		name string
		req  *discoverypb.ProbeRequest
	}{
		{name: "unknown brand", req: &discoverypb.ProbeRequest{ConnectionInfo: "192.0.2.100:80:u:p|UnknownVendor"}},
		{name: "empty brand without suffix", req: &discoverypb.ProbeRequest{ConnectionInfo: "192.0.2.100:80:u:p"}},
		{name: "address without device", req: &discoverypb.ProbeRequest{ConnectionInfo: "198.51.100.7:80:u:p|ACME"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := discovery.Probe(withToken(token), tc.req); status.Code(err) != codes.Internal {
				t.Fatalf("Probe = %v, want INTERNAL", err)
			}
		})
	}
	resp, err := discovery.Probe(withToken(token), &discoverypb.ProbeRequest{ConnectionInfo: "192.0.2.100:80:u:p|ACME"})
	if err != nil || len(resp.GetDeviceDescription()) != 1 || resp.GetDeviceDescription()[0].GetSupportMode() != discoverypb.ESupportMode_FULL_SUPPORT {
		t.Fatalf("known probe: resp=%v err=%v", resp, err)
	}
	if _, err := discovery.Probe(withToken(token), &discoverypb.ProbeRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("empty probe = %v, want INVALID_ARGUMENT", err)
	}

	fs := configpb.NewFileSystemBrowserClient(e.conn)
	// Корни узла — диски сервера набора: раздел с томом part — блочное устройство, остальные — каталоги.
	roots, err := fs.ListDirectory(withToken(token), &configpb.ListDirectoryRequest{NodeName: testNodeUID})
	if err != nil || len(roots.GetEntries()) != 14 || roots.GetEntries()[1].GetPath() != "D:" ||
		roots.GetEntries()[1].GetType() != configpb.EFileType_DIRECTORY {
		t.Fatalf("корни: resp=%v err=%v", roots, err)
	}
	disks, err := fs.ListDirectory(withToken(token), &configpb.ListDirectoryRequest{NodeName: "20000005-0000-4000-8000-000000000000", Type: configpb.EFileType_BLOCK_DEVICE})
	if err != nil || len(disks.GetEntries()) != 1 || disks.GetEntries()[0].GetPath() != "D:" {
		t.Fatalf("ListDirectory: resp=%v err=%v", disks, err)
	}
	for _, entry := range disks.GetEntries() {
		if entry.GetType() != configpb.EFileType_BLOCK_DEVICE || entry.GetPath() == "" || entry.GetSizeBytes() == 0 {
			t.Errorf("disk = %v", entry)
		}
	}
}

func TestNodeFactoryAvailableThroughStream(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	stream, err := e.cfg.ListUnitsStream(withToken(token), &configpb.ListUnitsStreamRequest{
		UnitUids: []string{testNode}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY),
	})
	if err != nil {
		t.Fatal(err)
	}
	var factories []*configpb.UnitDescriptor
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, unit := range resp.GetUnits() {
			factories = append(factories, unit.GetFactory()...)
		}
	}
	for _, unitType := range []string{"DeviceIpint", "MultimediaStorage"} {
		if !slices.ContainsFunc(factories, func(u *configpb.UnitDescriptor) bool { return u.GetType() == unitType }) {
			t.Errorf("factory %s missing: %v", unitType, factories)
		}
	}
}

func TestChangeGroupsEmitsSharedEventsWithoutMembershipEvent(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_SharedConfigChangedEvent)
	stream, cancel := n.pull(t, "groups-13", filters)
	defer cancel()
	n.awaitActive(t, "groups-13", filters)
	membershipFilters := includeEventTypes(eventspb.EEventType_ET_GroupMembershipChangedEvent)
	membershipStream, membershipCancel := n.pull(t, "groups-13-membership", membershipFilters)
	n.awaitActive(t, "groups-13-membership", membershipFilters)
	client := groupspb.NewGroupManagerClient(n.env.conn)
	const id = "41000003-0000-4000-8000-000000000001"
	if _, err := client.ChangeGroups(withToken(n.token), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{GroupId: id, Name: "События"}}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		event := nextEvent(t, stream)
		if event.GetEventType() != eventspb.EEventType_ET_SharedConfigChangedEvent {
			t.Fatalf("add event %d = %v", i, event)
		}
	}
	if _, err := client.ChangeGroups(withToken(n.token), &groupspb.ChangeGroupsRequest{RemovedGroups: []string{id}}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		event := nextEvent(t, stream)
		if event.GetEventType() != eventspb.EEventType_ET_SharedConfigChangedEvent {
			t.Fatalf("remove event %d = %v", i, event)
		}
	}
	expectNoEvent(t, membershipStream, membershipCancel)
}

func TestFormatVolumeRejectsUnknown(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := archivepb.NewArchiveServiceClient(e.conn)
	resp, err := client.FormatVolumes(withToken(token), &archivepb.FormatVolumesRequest{
		AccessPoint: "50000007-0000-4000-8000-000000000000/MultimediaStorage",
		Volumes:     []*archivepb.FormatVolumesRequest_Volume{{Id: "missing"}},
	})
	if err != nil || len(resp.GetResults()) != 1 || resp.GetResults()[0].GetStatusCode() != archivepb.FormatVolumesResponse_NOT_FOUND {
		t.Fatalf("unknown volume: resp=%v err=%v", resp, err)
	}
}

func TestLicenseLimitZero(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	if rec := postControlPath(t, server.ControlHandler(), "/control/license-limit", `{"service":"DeviceIpint","limit":0}`); rec.Code != http.StatusNoContent {
		t.Fatalf("license-limit: %d %s", rec.Code, rec.Body)
	}
	resp, err := licensepb.NewLicenseServiceClient(e.conn).IsPossibleToLaunch(withToken(token), &licensepb.IsPossibleToLaunchRequest{ServiceName: "DeviceIpint", Quantity: 1})
	if err != nil || resp.GetIsPossible() || resp.GetError().GetCode() != 5 {
		t.Fatalf("zero limit: resp=%v err=%v", resp, err)
	}
}

func TestStorageCreationDoesNotAcceptNestedVolume(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
		Uid: testNode, Type: "Node", Units: []*configpb.Unit{{
			Type: "MultimediaStorage",
			Properties: []*configpb.Property{
				stringChangeProperty("color", "nested-volume"), stringChangeProperty("storage_type", "block"),
			},
			Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: []*configpb.Property{stringChangeProperty("path", "/x")}}},
		}},
	}}})
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("nested add: resp=%v err=%v", resp, err)
	}
	storageUID := resp.GetAdded()[0]
	storage := readChangeUnits(t, e, token, storageUID)[storageUID]
	if storage == nil || len(storage.GetUnits()) != 0 {
		t.Fatalf("nested volume was accepted in one call: %v", storage)
	}
}

// Д1-1: AddNode и DropNode шлют события типа 18 парами, как watchdog NGP (stand_d1_domain.out.txt:297-335).
func TestAddDropNodePublishesHostStatusPairs(t *testing.T) {
	e, _ := newHostStatusEnv(t)
	token := e.login(t).GetTokenValue()
	st := loadOneDomain(t, nil)
	name := st.FreeNodes[0].UID
	ctx, cancel := context.WithCancel(withToken(token))
	t.Cleanup(cancel)
	notifier := eventspb.NewDomainNotifierClient(e.conn)
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_HostStatusChangedEvent}}}
	stream, err := notifier.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: "d1-1", Filters: filters})
	if err != nil {
		t.Fatalf("PullEvents: %v", err)
	}
	if _, err := stream.Recv(); err != nil { // первый пакет — подписка открыта
		t.Fatalf("Recv: %v", err)
	}
	client := domainpb.NewDomainManagerClient(e.conn)
	if resp, err := client.AddNode(withToken(token), &domainpb.AddNodeRequest{NodeName: name}); err != nil || resp.GetStatus() != domainpb.AddNodeResponse_OK {
		t.Fatalf("AddNode: resp=%v err=%v", resp, err)
	}
	if resp, err := client.DropNode(withToken(token), &domainpb.DropNodeRequest{NodeName: name}); err != nil || resp.GetStatus() != domainpb.DropNodeResponse_OK {
		t.Fatalf("DropNode: resp=%v err=%v", resp, err)
	}
	var got []string
	for len(got) < 7 {
		packet, err := stream.Recv()
		if err != nil {
			t.Fatalf("Recv: %v (получено %v)", err, got)
		}
		for _, item := range packet.GetItems() {
			var host eventspb.HostStatus
			if err := item.GetBody().UnmarshalTo(&host); err != nil || host.GetNodeName() != name {
				t.Fatalf("событие %v: %v", item, err)
			}
			domain, transient := strings.CutSuffix(host.GetDomain(), "-TRANSIENT")
			mark := ""
			switch {
			case domain == "":
			case strings.HasPrefix(domain, "domains/"):
				t.Fatalf("domain с префиксом uid: %q", domain)
			case transient:
				mark = "D-TRANSIENT"
			default:
				mark = "D"
			}
			got = append(got, mark+"/"+host.GetStatus().String())
		}
	}
	want := []string{
		"/HOST_STOPPED", "D-TRANSIENT/HOST_STARTED", "D-TRANSIENT/HOST_STOPPED", "D/HOST_STARTED",
		"D/HOST_STOPPED", "D-TRANSIENT/HOST_STOPPED", "/HOST_STARTED",
	}
	if !slices.Equal(got, want) {
		t.Errorf("события: %v\nждали:   %v", got, want)
	}
}

func TestCreatedDeviceMACProperty(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: testNode, Type: "Node", Units: []*configpb.Unit{{Type: "DeviceIpint", Properties: []*configpb.Property{
			stringChangeProperty("vendor", "ACME"), stringChangeProperty("model", "Camera1"),
			stringChangeProperty("display_id", "9020"), stringChangeProperty("mac_address", "00:00:00:00:00:21"),
		}}}}},
	})
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("создание с MAC: %v, %v", resp, err)
	}
	device := readChangeUnits(t, e, token, resp.GetAdded()[0])[resp.GetAdded()[0]]
	if got := fakeProperty(device, "mac_address").GetValueString(); got != "00:00:00:00:00:21" {
		t.Fatalf("mac_address = %q, ожидали сохранённый MAC", got)
	}
}
