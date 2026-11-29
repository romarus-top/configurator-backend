package fakengp_test

import (
	"errors"
	"io"
	"regexp"
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Чтение по uid, кластер Б волны Б1 (docs/plans/С-чтение-и-права.md, раздел 3).

// Ч2-1: без домена в наборе uid домена — domains/<GUID>, display_id — тот же GUID, имя — только
// в display_name и свойстве display_name (стенд: docs/dev-notes/стенд-проверки-находки.md, Ч2-1).
func TestRootDomainUIDIsGUID(t *testing.T) {
	const guid = "46fbf83c-eb6d-4913-9fa1-653b5a277358"
	for _, tc := range []struct {
		name string
		opts fakengp.Options
		want string
	}{
		{"по умолчанию", fakengp.Options{}, ""},
		{"из Options", fakengp.Options{DomainGUID: guid}, guid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.opts.Users, tc.opts.Password, tc.opts.DomainName = []fakengp.User{testUser}, testPassword, "Ubuntu"
			e, _ := newEnvWithOptions(t, tc.opts)
			resp := listFakeUnits(t, e, e.login(t).GetTokenValue(), int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES))
			dom := resp.GetUnits()[0].GetUnits()[0]
			id := dom.GetDisplayId()
			if tc.want != "" && id != tc.want {
				t.Fatalf("display_id домена = %q, ждали %q", id, tc.want)
			}
			if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`).MatchString(id) {
				t.Fatalf("display_id домена = %q, ждали GUID", id)
			}
			if dom.GetUid() != "domains/"+id || dom.GetDisplayName() != "Ubuntu" {
				t.Fatalf("домен: uid=%q display_name=%q", dom.GetUid(), dom.GetDisplayName())
			}
			if prop := fakeProperty(dom, "display_name"); prop == nil || prop.GetValueString() != "Ubuntu" {
				t.Fatalf("свойство display_name = %v", prop)
			}
		})
	}
}

// Ч2-2: свободный узел (allocated=false) по uid — unreachable_objects, без объекта, и по hosts/<имя>,
// и по имени (стенд: docs/dev-notes/работа/stand_ch2_read.out.txt:23-24).
func TestFreeNodeByUIDUnreachable(t *testing.T) {
	st := loadOneDomain(t, nil)
	free := ""
	for _, unit := range st.Units {
		if unit.Kind == "server" && unit.Props["allocated"] != true {
			free = unit.UID
			break
		}
	}
	if free == "" {
		t.Fatal("в наборе нет свободного узла")
	}
	e := loadedEnvWithStore(t, st)
	token := e.login(t).GetTokenValue()
	for _, uid := range []string{"hosts/" + free, free} {
		for name, resp := range map[string]*configpb.ListUnitsResponse{
			"ListUnits":       listFakeUnits(t, e, token, 0, uid),
			"ListUnitsStream": streamFakeUnits(t, e, token, uid),
		} {
			if len(resp.GetUnits()) != 0 || len(resp.GetNotFoundObjects()) != 0 ||
				len(resp.GetUnreachableObjects()) != 1 || resp.GetUnreachableObjects()[0] != uid {
				t.Errorf("%s(%s): units=%d not_found=%v unreachable=%v", name, uid,
					len(resp.GetUnits()), resp.GetNotFoundObjects(), resp.GetUnreachableObjects())
			}
		}
	}
}

// З1-4: ListUnitsStream по прямому uid ArchiveContext отдаёт привязку со свойствами
// (стенд: docs/dev-notes/работа/stand_z1.out.txt:474-476).
func TestArchiveContextByUID(t *testing.T) {
	st := loadOneDomain(t, nil)
	e := loadedEnvWithStore(t, st)
	token := e.login(t).GetTokenValue()
	storage := readChangeUnits(t, e, token, fakeStorageUID)[fakeStorageUID]
	var child *configpb.UnitDescriptor
	for _, unit := range storage.GetUnits() {
		if unit.GetType() == "ArchiveContext" {
			child = unit
			break
		}
	}
	if child == nil {
		t.Fatal("у хранилища нет привязки")
	}
	resp := streamFakeUnitsMode(t, e, token, int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES), child.GetUid())
	if len(resp.GetNotFoundObjects()) != 0 || len(resp.GetUnits()) != 1 {
		t.Fatalf("привязка %s: units=%d not_found=%v", child.GetUid(), len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	got := resp.GetUnits()[0]
	if got.GetUid() != child.GetUid() || got.GetType() != "ArchiveContext" || got.GetStripped() {
		t.Fatalf("привязка = %v", got)
	}
	if prop := fakeProperty(got, "camera_ref"); prop == nil || prop.GetValueString() != child.GetDisplayId() {
		t.Fatalf("camera_ref = %v", prop)
	}
}

// З2-1: display_id камеры многоканального устройства — <устройство>.<канал>; одноканальная камера
// с каналом 0 наследует номер устройства (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:30-40,
// стенд: docs/dev-notes/работа/stand_z2_multi.out.txt:9-17, docs/dev-notes/работа/stand_z1.out.txt:1200).
func TestMultiChannelCameraDisplayID(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"stand":{"multiChannel":true}}`))
	// Набор, как стенд после сброса, не хранит у каналов сырого display_id (Б1-2, stand_z1.out.txt:96).
	// Четвёртой камере его задаём: так выглядит канал, которому номер записали напрямую.
	namedID, _ := st.Cameras[3].Props["identifier"].(string)
	st.Cameras[3].ChannelProps["display_id"] = namedID
	first, second, single, named := st.Cameras[0], st.Cameras[1], st.Cameras[2], st.Cameras[3]
	device, _ := first.Props["identifier"].(string)
	e := loadedEnvWithStore(t, st)
	token := e.login(t).GetTokenValue()
	mode := int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES)
	channel := func(camera fakengp.Camera) *configpb.UnitDescriptor {
		uid := camera.DeviceUID + "/VideoChannel." + map[int]string{0: "0", 1: "1"}[camera.ChannelNumber]
		return readChangeUnitsMode(t, e, token, mode, uid)[uid]
	}
	for i, camera := range []fakengp.Camera{first, second} {
		unit := channel(camera)
		want := device + "." + map[int]string{0: "0", 1: "1"}[i]
		if unit.GetDisplayId() != want {
			t.Errorf("канал %d: display_id = %q, ждали %q", i, unit.GetDisplayId(), want)
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:644-658 — у многоканального устройства
		// сырое display_id есть всегда; пустое сохранённое заменяет номер канала.
		if prop := fakeProperty(unit, "display_id"); prop == nil || prop.GetValueString() != want[len(device)+1:] {
			t.Errorf("канал %d: сырое display_id = %v", i, prop)
		}
	}
	singleID, _ := single.Props["identifier"].(string)
	if got := channel(single).GetDisplayId(); got != singleID {
		t.Errorf("одноканальная камера: display_id = %q, ждали номер устройства %q", got, singleID)
	}
	if prop := fakeProperty(channel(single), "display_id"); prop != nil {
		t.Errorf("одноканальная камера без сохранённого display_id: свойство %v", prop)
	}
	// Одноканальная камера с непустым сохранённым display_id — <устройство>.<display_id> (stand_z1.out.txt:1200).
	if got, want := channel(named).GetDisplayId(), namedID+"."+namedID; got != want {
		t.Errorf("одноканальная камера с сырым display_id: %q, ждали %q", got, want)
	}
}

// Е1-6: etag в варианте consul — пять чисел через точку (В-Б3; стенд 31672.31672.31672.31672.31672),
// новый на каждую фиксацию.
func TestConfigETagConsulFormat(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := fakeDeviceUID + "/VideoChannel.0"
	before := readChangeUnits(t, e, token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	if resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("display_name", "Е1-6")},
	}); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, e, token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	format := regexp.MustCompile(`^\d+(\.\d+){4}$`)
	if !format.MatchString(before) || !format.MatchString(after) || before == after {
		t.Fatalf("etag до %q, после %q", before, after)
	}
}

func streamFakeUnits(t *testing.T, e *env, token string, uids ...string) *configpb.ListUnitsResponse {
	t.Helper()
	return streamFakeUnitsMode(t, e, token, 0, uids...)
}

// streamFakeUnitsMode собирает ответы ListUnitsStream в один ListUnitsResponse.
func streamFakeUnitsMode(t *testing.T, e *env, token string, mode int32, uids ...string) *configpb.ListUnitsResponse {
	t.Helper()
	stream, err := e.cfg.ListUnitsStream(withToken(token), &configpb.ListUnitsStreamRequest{UnitUids: uids, DisplayMode: mode})
	if err != nil {
		t.Fatal(err)
	}
	result := &configpb.ListUnitsResponse{}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return result
		}
		if err != nil {
			t.Fatal(err)
		}
		result.Units = append(result.Units, resp.GetUnits()...)
		result.NotFoundObjects = append(result.NotFoundObjects, resp.GetNotFoundObjects()...)
		result.UnreachableObjects = append(result.UnreachableObjects, resp.GetUnreachableObjects()...)
	}
}
