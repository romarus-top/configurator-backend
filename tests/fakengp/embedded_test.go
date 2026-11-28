package fakengp_test

import (
	"encoding/json"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func addVirtualDevice(t *testing.T, e *env, token, model, id string) string {
	t.Helper()
	return addFakeDeviceWithProps(t, e, token, []*configpb.Property{
		stringChangeProperty("vendor", "Virtual"),
		stringChangeProperty("model", model),
		stringChangeProperty("display_id", id),
		stringChangeProperty("display_name", "Встроенное хранилище "+id),
		boolChangeProperty("enabled", false),
	})
}

func addEmbeddedStorage(t *testing.T, e *env, token, deviceUID string, properties ...*configpb.Property) *configpb.ChangeConfigResponse {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: deviceUID, Type: "DeviceIpint",
			Units: []*configpb.Unit{{Type: "EmbeddedStorage", Properties: properties}},
		}},
	})
	if err != nil {
		t.Fatalf("ChangeConfig(add EmbeddedStorage): %v", err)
	}
	return resp
}

func readEmbeddedAccessPoint(t *testing.T, e *env, token, accessPoint string) *configpb.ListUnitsResponse {
	t.Helper()
	resp, err := e.cfg.ListUnitsByAccessPoints(withToken(token), &configpb.ListUnitsByAccessPointsRequest{
		AccessPoints: []string{accessPoint},
	})
	if err != nil {
		t.Fatalf("ListUnitsByAccessPoints(%s): %v", accessPoint, err)
	}
	return resp
}

func assertEmbeddedNotFound(t *testing.T, e *env, token, uid, accessPoint, wantUID, wantAccessPoint string) {
	t.Helper()
	byUID := listFakeUnits(t, e, token, 0, uid)
	if len(byUID.GetUnits()) != 0 || !slices.Equal(byUID.GetNotFoundObjects(), []string{wantUID}) {
		t.Fatalf("по uid %s: units=%v not_found=%v, want [%s]", uid, byUID.GetUnits(), byUID.GetNotFoundObjects(), wantUID)
	}
	byAP := readEmbeddedAccessPoint(t, e, token, accessPoint)
	if len(byAP.GetUnits()) != 0 || !slices.Equal(byAP.GetNotFoundObjects(), []string{wantAccessPoint}) {
		t.Fatalf("по точке %s: units=%v not_found=%v, want [%s]", accessPoint, byAP.GetUnits(), byAP.GetNotFoundObjects(), wantAccessPoint)
	}
}

func assertEmbeddedWriteFailed(t *testing.T, resp *configpb.ChangeConfigResponse, failedUID string) {
	t.Helper()
	if len(resp.GetFailed()) != 1 || resp.GetFailed()[0].GetUid() != failedUID ||
		len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
		resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
		t.Fatalf("ответ отказа = %v", resp)
	}
}

func TestEmbeddedStorageCreatedWithVirtualModel(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual", "9201")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	units := readChangeUnits(t, e, token, deviceUID, storageUID)
	storage := units[storageUID]
	if storage == nil {
		t.Fatalf("нет %s: %v", storageUID, units)
	}
	if storage.GetType() != "EmbeddedStorage" || storage.GetDisplayId() != "9201.0" ||
		storage.GetAccessPoint() != deviceUID+"/MultimediaStorage.0" ||
		storage.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_INACTIVE || storage.GetConfigName() != deviceUID {
		t.Fatalf("дескриптор = %v", storage)
	}
	if len(storage.GetProperties()) != 4 {
		t.Fatalf("свойства = %v", storage.GetProperties())
	}
	name := fakeProperty(storage, "display_name")
	enabled := fakeProperty(storage, "enabled")
	depth := fakeProperty(storage, "cacheDepth")
	period := fakeProperty(storage, "cacheUpdatePeriod")
	if name.GetName() != "Name" || name.GetDescription() != "Embedded storage name." || name.GetType() != "string" || name.GetValueString() != "" {
		t.Fatalf("display_name = %v", name)
	}
	if enabled.GetName() != "Enable" || enabled.GetDescription() != "Enable embedded storage." || enabled.GetType() != "bool" || enabled.GetValueBool() {
		t.Fatalf("enabled = %v", enabled)
	}
	for _, tc := range []struct {
		prop *configpb.PropertyDescriptor
		name string
		max  int32
	}{
		{depth, "Cache depth", 365},
		{period, "Cache update period", 86400},
	} {
		if tc.prop.GetName() != tc.name || tc.prop.GetType() != "int32" || tc.prop.GetValueInt32() != 0 {
			t.Fatalf("свойство диапазона = %v", tc.prop)
		}
		r := tc.prop.GetRangeConstraint()
		if r.GetMinInt() != 0 || r.GetMaxInt() != tc.max || r.GetDefaultInt() != 0 {
			t.Fatalf("диапазон = %v, want 0…%d", r, tc.max)
		}
	}
	children := fakeChildUIDs(units[deviceUID])
	wantChildren := []string{storageUID, deviceUID + "/VideoChannel.0"}
	if !slices.Equal(children, wantChildren) {
		t.Fatalf("дети устройства = %v, want %v", children, wantChildren)
	}
}

func TestEmbeddedStorageReadByUIDAndAccessPoint(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual", "9202")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	byUID := listFakeUnits(t, e, token, 0, storageUID)
	byAP := readEmbeddedAccessPoint(t, e, token, deviceUID+"/MultimediaStorage.0")
	if len(byUID.GetUnits()) != 1 || len(byAP.GetUnits()) != 1 || !proto.Equal(byUID.GetUnits()[0], byAP.GetUnits()[0]) {
		t.Fatalf("по uid = %v\nпо точке = %v", byUID, byAP)
	}
}

func TestEmbeddedStorageRights(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts fakengp.Options
	}{
		{"без права настройки устройств", fakengp.Options{NoDeviceSetup: true}},
		{"без права настройки архивов", fakengp.Options{NoArchiveSetup: true}},
		{"без полного доступа к камере", fakengp.Options{NoCameraFullAccess: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := newChangeEnv(t, tc.opts)
			deviceUID := addVirtualDevice(t, e, token, "Virtual", "9203")
			storageUID := deviceUID + "/EmbeddedStorage.0"
			accessPoint := deviceUID + "/MultimediaStorage.0"
			if tc.opts.NoDeviceSetup {
				assertEmbeddedNotFound(t, e, token, storageUID, accessPoint, storageUID, accessPoint)
			} else {
				byUID := listFakeUnits(t, e, token, 0, storageUID)
				byAP := readEmbeddedAccessPoint(t, e, token, accessPoint)
				if len(byUID.GetUnits()) != 1 || len(byAP.GetUnits()) != 1 {
					t.Fatalf("чтение: по uid=%v по точке=%v", byUID, byAP)
				}
				for _, property := range byUID.GetUnits()[0].GetProperties() {
					if property.GetReadonly() != tc.opts.NoCameraFullAccess {
						t.Fatalf("readonly %s = %v", property.GetId(), property.GetReadonly())
					}
				}
			}
			resp, err := changeConfig(t, e, token, &configpb.Unit{
				Uid: storageUID, Type: "EmbeddedStorage",
				Properties: []*configpb.Property{boolChangeProperty("enabled", true)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.opts.NoArchiveSetup {
				if len(resp.GetFailed()) != 0 {
					t.Fatalf("правка без права архивов = %v", resp)
				}
				storage := readChangeUnits(t, e, token, storageUID)[storageUID]
				if storage.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE {
					t.Fatalf("после правки = %v", storage)
				}
			} else {
				assertEmbeddedWriteFailed(t, resp, storageUID)
			}
		})
	}
}

func TestEmbeddedStorageChangePropertiesAndRanges(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual", "9204")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	for _, enabled := range []bool{true, false} {
		resp, err := changeConfig(t, e, token, &configpb.Unit{
			Uid: storageUID, Type: "EmbeddedStorage",
			Properties: []*configpb.Property{boolChangeProperty("enabled", enabled)},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("enabled=%v: resp=%v err=%v", enabled, resp, err)
		}
		want := configpb.EUnitStatus_UNIT_STATUS_INACTIVE
		if enabled {
			want = configpb.EUnitStatus_UNIT_STATUS_ACTIVE
		}
		if got := readChangeUnits(t, e, token, storageUID)[storageUID].GetStatus(); got != want {
			t.Fatalf("enabled=%v: status=%v, want %v", enabled, got, want)
		}
	}
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: storageUID, Type: "EmbeddedStorage",
		Properties: []*configpb.Property{
			stringChangeProperty("display_name", "Край"),
			int32ChangeProperty("cacheDepth", 365),
			int32ChangeProperty("cacheUpdatePeriod", 86400),
		},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("границы: resp=%v err=%v", resp, err)
	}
	storage := readChangeUnits(t, e, token, storageUID)[storageUID]
	if fakeProperty(storage, "display_name").GetValueString() != "Край" ||
		fakeProperty(storage, "cacheDepth").GetValueInt32() != 365 ||
		fakeProperty(storage, "cacheUpdatePeriod").GetValueInt32() != 86400 {
		t.Fatalf("после границ = %v", storage)
	}
	for _, property := range []*configpb.Property{
		int32ChangeProperty("cacheDepth", 366),
		int32ChangeProperty("cacheDepth", -1),
		int32ChangeProperty("cacheUpdatePeriod", 86401),
		int32ChangeProperty("cacheUpdatePeriod", -1),
	} {
		resp, err := changeConfig(t, e, token, &configpb.Unit{Uid: storageUID, Type: "EmbeddedStorage", Properties: []*configpb.Property{property}})
		if err != nil {
			t.Fatal(err)
		}
		assertEmbeddedWriteFailed(t, resp, storageUID)
	}
	resp, err = changeConfig(t, e, token, &configpb.Unit{
		Uid: storageUID, Type: "EmbeddedStorage",
		Properties: []*configpb.Property{stringChangeProperty("noSuchProp", "ignored")},
	})
	if err != nil || len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 0 {
		t.Fatalf("неизвестное свойство: resp=%v err=%v", resp, err)
	}
}

func TestEmbeddedStorageRemoveAndAddAgain(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual", "9205")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	accessPoint := deviceUID + "/MultimediaStorage.0"
	assertEmbeddedWriteFailed(t, addEmbeddedStorage(t, e, token, deviceUID), deviceUID)

	resp := removeFakeUnit(t, e, token, storageUID, "EmbeddedStorage")
	if len(resp.GetFailed()) != 0 {
		t.Fatalf("removed = %v", resp)
	}
	assertEmbeddedNotFound(t, e, token, storageUID, accessPoint, storageUID, storageUID)
	factoryDevice := listFakeUnits(t, e, token, int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY), deviceUID).GetUnits()[0]
	if len(factoryDevice.GetFactory()) != 1 || factoryDevice.GetFactory()[0].GetType() != "EmbeddedStorage" ||
		!fakeProperty(factoryDevice.GetFactory()[0], "enabled").GetValueBool() ||
		fakeProperty(factoryDevice.GetFactory()[0], "display_id").GetValueInt32() != 0 {
		t.Fatalf("factory после removed = %v", factoryDevice.GetFactory())
	}

	resp = addEmbeddedStorage(t, e, token, deviceUID)
	if !slices.Equal(resp.GetAdded(), []string{storageUID}) || len(resp.GetFailed()) != 0 {
		t.Fatalf("added после removed = %v", resp)
	}
	storage := readChangeUnits(t, e, token, storageUID)[storageUID]
	if storage == nil || fakeProperty(storage, "enabled").GetValueBool() ||
		fakeProperty(storage, "cacheDepth").GetValueInt32() != 0 || fakeProperty(storage, "cacheUpdatePeriod").GetValueInt32() != 0 {
		t.Fatalf("созданное заново = %v", storage)
	}
}

func TestEmbeddedStorageRemovedWithDevice(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual", "9206")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	if resp := removeFakeUnit(t, e, token, deviceUID, "DeviceIpint"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление устройства = %v", resp)
	}
	assertEmbeddedNotFound(t, e, token, storageUID, deviceUID+"/MultimediaStorage.0", storageUID, storageUID)
}

func TestEmbeddedStorageUnsupportedModel(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, e, token, "Virtual several streams", "9207")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	accessPoint := deviceUID + "/MultimediaStorage.0"
	assertEmbeddedNotFound(t, e, token, storageUID, accessPoint, storageUID, storageUID)
	device := listFakeUnits(t, e, token, 0, deviceUID).GetUnits()[0]
	if len(device.GetUnits()) != 1 || device.GetUnits()[0].GetType() != "VideoChannel" {
		t.Fatalf("дети устройства без хранилища = %v", device)
	}
	factoryDevice := listFakeUnits(t, e, token, int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY), deviceUID).GetUnits()[0]
	if len(factoryDevice.GetFactory()) != 0 {
		t.Fatalf("factory устройства без хранилища = %v", factoryDevice.GetFactory())
	}
	resp := addEmbeddedStorage(t, e, token, deviceUID)
	if !slices.Equal(resp.GetAdded(), []string{storageUID}) || len(resp.GetFailed()) != 0 {
		t.Fatalf("added на модели без хранилища = %v", resp)
	}
	assertEmbeddedNotFound(t, e, token, storageUID, accessPoint, storageUID, storageUID)
}

func embeddedEventSignature(t *testing.T, event *eventspb.Event) string {
	t.Helper()
	switch event.GetEventType() {
	case eventspb.EEventType_ET_ConfigChangedEvent:
		var body eventspb.ConfigChangedEvent
		if err := event.GetBody().UnmarshalTo(&body); err != nil {
			t.Fatal(err)
		}
		return "config:" + body.GetName() + ":" + body.GetAction().String() + ":" + body.GetType()
	case eventspb.EEventType_ET_CameraChangedEvent:
		var body eventspb.CameraChangedEvent
		if err := event.GetBody().UnmarshalTo(&body); err != nil {
			t.Fatal(err)
		}
		return "camera:" + body.GetId() + ":" + body.GetAction().String()
	case eventspb.EEventType_ET_ArchiveChangedEvent:
		var body eventspb.ArchiveChangedEvent
		if err := event.GetBody().UnmarshalTo(&body); err != nil {
			t.Fatal(err)
		}
		return "archive:" + body.GetId() + ":" + body.GetAction().String()
	case eventspb.EEventType_ET_ComponentChangedEvent:
		var body eventspb.ComponentChangedEvent
		if err := event.GetBody().UnmarshalTo(&body); err != nil {
			t.Fatal(err)
		}
		return "component:" + body.GetId() + ":" + body.GetAction().String()
	default:
		t.Fatalf("неожиданный тип = %v", event.GetEventType())
		return ""
	}
}

func assertEmbeddedEvents(t *testing.T, stream eventStream, want []string) {
	t.Helper()
	got := make([]string, len(want))
	for i := range want {
		got[i] = embeddedEventSignature(t, nextEvent(t, stream))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("события =\n%v\nwant\n%v", got, want)
	}
}

func TestEmbeddedStorageEvents(t *testing.T) {
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{})
	filters := includeEventTypes(
		eventspb.EEventType_ET_ConfigChangedEvent,
		eventspb.EEventType_ET_CameraChangedEvent,
		eventspb.EEventType_ET_ArchiveChangedEvent,
		eventspb.EEventType_ET_ComponentChangedEvent,
	)
	stream, _ := n.pull(t, "embedded-events", filters)
	n.awaitActive(t, "embedded-events", filters)
	deviceUID := addVirtualDevice(t, n.env, n.token, "Virtual", "9208")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	accessPoint := deviceUID + "/MultimediaStorage.0"
	videoAP := deviceUID + "/SourceEndpoint.video:0:0"
	assertEmbeddedEvents(t, stream, []string{
		"config:" + deviceUID + ":ADDED:DeviceIpint",
		"camera:" + videoAP + ":ADDED",
		"archive:" + accessPoint + ":ADDED",
		"component:" + videoAP + ":ADDED",
		"component:" + accessPoint + ":ADDED",
	})

	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: storageUID, Type: "EmbeddedStorage",
		Properties: []*configpb.Property{boolChangeProperty("enabled", true)},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("правка = %v, %v", resp, err)
	}
	changed := []string{
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"camera:" + videoAP + ":CHANGED",
		"archive:" + accessPoint + ":CHANGED",
		"component:" + accessPoint + ":CHANGED",
	}
	assertEmbeddedEvents(t, stream, changed)

	if resp := removeFakeUnit(t, n.env, n.token, storageUID, "EmbeddedStorage"); len(resp.GetFailed()) != 0 {
		t.Fatalf("removed = %v", resp)
	}
	assertEmbeddedEvents(t, stream, []string{
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"camera:" + videoAP + ":CHANGED",
		"archive:" + accessPoint + ":REMOVED",
		"component:" + accessPoint + ":REMOVED",
	})

	if resp := addEmbeddedStorage(t, n.env, n.token, deviceUID); len(resp.GetFailed()) != 0 {
		t.Fatalf("added = %v", resp)
	}
	assertEmbeddedEvents(t, stream, []string{
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"config:" + deviceUID + ":CHANGED:DeviceIpint",
		"camera:" + videoAP + ":CHANGED",
		"archive:" + accessPoint + ":ADDED",
		"component:" + accessPoint + ":ADDED",
	})

	if resp := removeFakeUnit(t, n.env, n.token, deviceUID, "DeviceIpint"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление устройства = %v", resp)
	}
	assertEmbeddedEvents(t, stream, []string{
		"config:" + deviceUID + ":REMOVED:DeviceIpint",
		"camera:" + videoAP + ":REMOVED",
		"archive:" + accessPoint + ":REMOVED",
		"component:" + videoAP + ":REMOVED",
		"component:" + accessPoint + ":REMOVED",
	})
}

func TestEmbeddedStorageEnabledPublishesActivation(t *testing.T) {
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, n.env, n.token, "Virtual", "9209")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	accessPoint := deviceUID + "/MultimediaStorage.0"
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	stream, _ := n.pull(t, "embedded-activation", filters)
	n.awaitActive(t, "embedded-activation", filters)
	for _, activated := range []bool{true, false} {
		resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
			Uid: storageUID, Type: "EmbeddedStorage",
			Properties: []*configpb.Property{boolChangeProperty("enabled", activated)},
		})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("enabled=%v: resp=%v err=%v", activated, resp, err)
		}
		// Выключение снимает состояние парой WithdrawCachedEvent (stand_edge.out.txt:143-145).
		body := &eventspb.ObjectActivatedEvent{}
		if activated {
			if err := nextCachedEvent(t, stream).GetBody().UnmarshalTo(body); err != nil {
				t.Fatal(err)
			}
		} else {
			_, body = nextWithdraw(t, stream)
		}
		if body.GetIsActivated() != activated || body.GetObjectIdExt().GetAccessPoint() != accessPoint {
			t.Fatalf("активация = %v, want %v %s", body, activated, accessPoint)
		}
	}
}

func TestEmbeddedStorageAppearsInPatchedFixture(t *testing.T) {
	var document map[string]any
	if err := json.Unmarshal(data.OneDomain, &document); err != nil {
		t.Fatal(err)
	}
	units := document["units"].([]any)
	for _, raw := range units {
		unit := raw.(map[string]any)
		if unit["kind"] != "camera" {
			continue
		}
		properties := unit["properties"].(map[string]any)
		properties["vendor"] = "Virtual"
		properties["model"] = "Virtual"
		break
	}
	patch, err := json.Marshal(map[string]any{"units": units})
	if err != nil {
		t.Fatal(err)
	}
	st := loadOneDomain(t, patch)
	deviceUID := st.Cameras[0].DeviceUID
	e := loadedEnvWithStore(t, st)
	token := e.login(t).GetTokenValue()
	storageUID := deviceUID + "/EmbeddedStorage.0"
	resp := listFakeUnits(t, e, token, 0, storageUID)
	if len(resp.GetUnits()) != 1 || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("снимок после fixturePatch: units=%v not_found=%v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
}

// nextWithdraw ждёт пару «WithdrawCachedEvent{tag,id} + тело» и возвращает префикс и тело.
func nextWithdraw(t *testing.T, stream eventStream) (*eventspb.WithdrawCachedEvent, *eventspb.ObjectActivatedEvent) {
	t.Helper()
	items := nextNonEmpty(t, stream).GetItems()
	w := &eventspb.WithdrawCachedEvent{}
	if len(items) != 2 || items[0].GetEventName() != "axxonsoft.bl.events.WithdrawCachedEvent" || items[0].GetBody().UnmarshalTo(w) != nil {
		t.Fatalf("ждали пару WithdrawCachedEvent + тело, пришло %v", items)
	}
	body := &eventspb.ObjectActivatedEvent{}
	if items[1].GetEventType() != eventspb.EEventType_ET_ObjectActivatedEvent || items[1].GetBody().UnmarshalTo(body) != nil {
		t.Fatalf("тело пары = %v", items[1])
	}
	return w, body
}

// cachedTagsUntilMarker открывает новую подписку и собирает теги начального снимка до маркера.
func cachedTagsUntilMarker(t *testing.T, n *notifierEnv, id string, filters *eventspb.EventFilters) map[string]bool {
	t.Helper()
	stream, cancel := n.pull(t, id, filters)
	defer cancel()
	n.awaitActive(t, id, filters)
	n.server.PublishEvent(testEvent("marker", eventspb.EEventType_ET_ObjectActivatedEvent, "marker"))
	tags := map[string]bool{}
	for {
		items := nextNonEmpty(t, stream).GetItems()
		if len(items) == 1 && items[0].GetEventName() == "marker" {
			return tags
		}
		c := &eventspb.CacheableEvent{}
		if len(items) == 2 && items[0].GetBody().UnmarshalTo(c) == nil {
			tags[c.GetTag()] = true
		}
	}
}

// Стенд (Е1, Е2-5): выключение встроенного хранилища снимает его состояние парой WithdrawCachedEvent,
// а не публикует кэшируемое «не активно» (docs/dev-notes/работа/stand_edge.out.txt:143-145);
// NGP: ../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:366-373, :402-427.
func TestEmbeddedStorageDisableWithdrawsCachedState(t *testing.T) {
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, n.env, n.token, "Virtual", "9210")
	storageUID := deviceUID + "/EmbeddedStorage.0"
	accessPoint := deviceUID + "/MultimediaStorage.0"
	tag := accessPoint + "_ET_ObjectActivatedEvent_22"
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	stream, _ := n.pull(t, "embedded-withdraw", filters)
	n.awaitActive(t, "embedded-withdraw", filters)
	set := func(v bool) {
		resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{Uid: storageUID, Type: "EmbeddedStorage",
			Properties: []*configpb.Property{boolChangeProperty("enabled", v)}})
		if err != nil || len(resp.GetFailed()) != 0 {
			t.Fatalf("enabled=%v: resp=%v err=%v", v, resp, err)
		}
	}
	set(true)
	var on eventspb.ObjectActivatedEvent
	if err := nextCachedEvent(t, stream).GetBody().UnmarshalTo(&on); err != nil || !on.GetIsActivated() {
		t.Fatalf("включение = %v, err=%v", &on, err)
	}
	set(false)
	w, body := nextWithdraw(t, stream)
	if w.GetTag() != tag || body.GetIsActivated() || body.GetObjectIdExt().GetAccessPoint() != accessPoint {
		t.Fatalf("снятие = %v / %v, want тег %s", w, body, tag)
	}
	if tags := cachedTagsUntilMarker(t, n, "embedded-withdraw-late", filters); tags[tag] {
		t.Fatalf("новый подписчик получил снятый тег %s", tag)
	}
}

// Стенд (Е2-4, Е2-5): удаление устройства снимает кэшируемые состояния его точек парами
// WithdrawCachedEvent (docs/dev-notes/работа/stand_e2_events.out.txt:189-208, stand_edge.out.txt:530-533).
func TestDeviceRemovalWithdrawsCachedStates(t *testing.T) {
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{})
	deviceUID := addVirtualDevice(t, n.env, n.token, "Virtual", "9211")
	accessPoint := deviceUID + "/MultimediaStorage.0"
	tag := accessPoint + "_ET_ObjectActivatedEvent_22"
	if resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{Uid: deviceUID + "/EmbeddedStorage.0", Type: "EmbeddedStorage",
		Properties: []*configpb.Property{boolChangeProperty("enabled", true)}}); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("enabled=true: resp=%v err=%v", resp, err)
	}
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	if tags := cachedTagsUntilMarker(t, n, "device-withdraw-before", filters); !tags[tag] {
		t.Fatalf("до удаления в кэше нет %s: %v", tag, tags)
	}
	stream, _ := n.pull(t, "device-withdraw", filters)
	n.awaitActive(t, "device-withdraw", filters)
	// Начальный снимок новой подписки — до маркера.
	n.server.PublishEvent(testEvent("marker", eventspb.EEventType_ET_ObjectActivatedEvent, "marker"))
	for {
		if items := nextNonEmpty(t, stream).GetItems(); len(items) == 1 && items[0].GetEventName() == "marker" {
			break
		}
	}
	if resp := removeFakeUnit(t, n.env, n.token, deviceUID, "DeviceIpint"); len(resp.GetFailed()) != 0 {
		t.Fatalf("удаление устройства = %v", resp)
	}
	for {
		items := nextNonEmpty(t, stream).GetItems()
		if len(items) == 2 && items[0].GetEventName() == "axxonsoft.bl.events.CacheableEvent" {
			t.Fatalf("удаление опубликовало кэшируемое состояние вместо снятия: %v", items)
		}
		w := &eventspb.WithdrawCachedEvent{}
		if len(items) == 2 && items[0].GetBody().UnmarshalTo(w) == nil && w.GetTag() == tag {
			break
		}
	}
	if tags := cachedTagsUntilMarker(t, n, "device-withdraw-late", filters); tags[tag] {
		t.Fatalf("новый подписчик получил снятый тег %s", tag)
	}
}
