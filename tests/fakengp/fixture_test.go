package fakengp_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

const (
	meUID     = "90000001-0000-4000-8000-000000000000"
	cameraUID = "30000013-0000-4000-8000-000000000000"
)

func loadOneDomain(t *testing.T, patch []byte) *fakengp.Store {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestFixtureLoadsOneDomainCounts(t *testing.T) {
	st := loadOneDomain(t, nil)
	c := st.CountByKind()
	if c["server"] != 24 || c["camera"] != 78 || c["folder"] != 31 {
		t.Fatalf("counts: %v", c)
	}
	if len(st.Users) != 387 {
		t.Fatalf("users = %d", len(st.Users))
	}
	if st.Timezone != "Europe/Moscow" {
		t.Fatalf("timezone = %q", st.Timezone)
	}
	if st.MeUserID != meUID {
		t.Fatalf("me = %q", st.MeUserID)
	}
}

func TestFixturePatchAppliesMergePatch(t *testing.T) {
	if tz := loadOneDomain(t, []byte(`{"timezone":"UTC"}`)).Timezone; tz != "UTC" {
		t.Fatalf("timezone = %q", tz)
	}
	if tz := loadOneDomain(t, nil).Timezone; tz != "Europe/Moscow" {
		t.Fatalf("timezone = %q", tz)
	}
}

func TestFixturePatchRemovesFieldWithNull(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"timezone":null}`))
	if st.Timezone != "" {
		t.Fatalf("timezone = %q", st.Timezone)
	}
}

func TestFixtureRejectsBadJSON(t *testing.T) {
	if _, err := fakengp.LoadFixture([]byte(`{`), nil); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	if _, err := fakengp.LoadFixture(data.OneDomain, []byte(`[`)); err == nil {
		t.Fatal("ожидалась ошибка патча")
	}
}

const defaultGroupID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"

func TestFixtureTreeCounts(t *testing.T) {
	st := loadOneDomain(t, nil)
	allocated := 0
	for _, u := range st.Units {
		if u.Kind == "server" && u.Props["allocated"] == true {
			allocated++
		}
	}
	memberships := 0
	for _, m := range st.Memberships {
		if m.GroupID != defaultGroupID {
			memberships++
		}
	}
	noFolder := 0
	for _, c := range st.Cameras {
		groups := 0
		for _, id := range c.GroupIDs {
			if id != defaultGroupID {
				groups++
			}
		}
		if groups == 0 {
			noFolder++
		}
	}
	got := map[string]int{
		"folders":     len(st.Folders),
		"memberships": memberships,
		"cameras":     len(st.Cameras),
		"allocated":   allocated,
		"free":        len(st.FreeNodes),
		"storages":    len(st.Storages),
		"volumes":     len(st.Volumes),
		"bindings":    len(st.Bindings),
		"detectors":   len(st.Detectors),
		"noFolder":    noFolder,
	}
	want := map[string]int{
		"folders":     31,
		"memberships": 225,
		"cameras":     78,
		"allocated":   12,
		"free":        12,
		"storages":    19,
		"volumes":     19,
		"bindings":    43,
		"detectors":   14,
		"noFolder":    22,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("числа дерева: got %v, want %v", got, want)
	}
}

func TestFixtureCameraIdentity(t *testing.T) {
	st := loadOneDomain(t, nil)
	first := st.Cameras[0]
	if first.VideoAP != cameraUID || first.NodeUID != "20000001-0000-4000-8000-000000000000" ||
		first.DeviceUID != "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1" {
		t.Fatalf("первая камера: %+v", first)
	}
	second := st.Cameras[1]
	if second.VideoAP != "30000038-0000-4000-8000-000000000000" ||
		second.DeviceUID != "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.2" {
		t.Fatalf("вторая камера: %+v", second)
	}
	if len(first.GroupIDs) == 0 || first.GroupIDs[len(first.GroupIDs)-1] != defaultGroupID {
		t.Fatalf("группы первой камеры: %v", first.GroupIDs)
	}
}

func TestFixtureMultiChannelOnlyWithPatch(t *testing.T) {
	st := loadOneDomain(t, []byte(`{"stand":{"multiChannel":true}}`))
	first, second := st.Cameras[0], st.Cameras[1]
	if first.DeviceUID != second.DeviceUID {
		t.Fatalf("камеры не на одном устройстве: %q и %q", first.DeviceUID, second.DeviceUID)
	}
	if first.VideoAP == second.VideoAP {
		t.Fatal("у двух каналов совпала внешняя камера")
	}

	plain := loadOneDomain(t, nil)
	if plain.Cameras[0].DeviceUID == plain.Cameras[1].DeviceUID {
		t.Fatal("обычный набор one-domain стал многоканальным")
	}
}

func TestFixtureStorageAndDetectorLinks(t *testing.T) {
	st := loadOneDomain(t, nil)
	if got := st.Folders[0].Parent; got != defaultGroupID {
		t.Fatalf("родитель корневой папки = %q", got)
	}
	if got := st.Storages[0]; got.UID != "50000001-0000-4000-8000-000000000000" ||
		got.NodeUID != "20000001-0000-4000-8000-000000000000" ||
		got.Props["storage"] != "object" || got.Props["retentionDays"] != float64(30) ||
		got.Props["storage_type"] != "object" || got.Props["day_depth"] != float64(30) {
		t.Fatalf("первое хранилище: %+v", got)
	}
	var networkVolume *fakengp.Volume
	for i := range st.Storages {
		if st.Storages[i].UID == "50000009-0000-4000-8000-000000000000" {
			if got := st.Storages[i].NodeUID; got != "20000001-0000-4000-8000-000000000000" {
				t.Fatalf("узел сетевого хранилища = %q", got)
			}
		}
	}
	for i := range st.Volumes {
		if st.Volumes[i].UID == "60000022-0000-4000-8000-000000000000" {
			networkVolume = &st.Volumes[i]
		}
	}
	if networkVolume == nil || networkVolume.StorageUID != "50000009-0000-4000-8000-000000000000" ||
		networkVolume.Props["user"] != "fake-user" || networkVolume.Props["password"] != "fake-volume-secret" {
		t.Fatalf("сетевой том: %+v", networkVolume)
	}
	if got := st.Detectors[0]; got.UID != "30000016-0000-4000-8000-000000000000" ||
		got.NodeUID != "20000001-0000-4000-8000-000000000000" || got.CameraRef != cameraUID {
		t.Fatalf("первый детектор: %+v", got)
	}
	var bindings []string
	for _, b := range st.Bindings {
		if b.CameraRef == "30000043-0000-4000-8000-000000000000" {
			bindings = append(bindings, b.StorageUID)
		}
	}
	wantBindings := []string{
		"50000001-0000-4000-8000-000000000000",
		"50000009-0000-4000-8000-000000000000",
		"50000024-0000-4000-8000-000000000000",
	}
	if !reflect.DeepEqual(bindings, wantBindings) {
		t.Fatalf("привязки камеры: got %v, want %v", bindings, wantBindings)
	}
}

func TestFixtureStreamsPerCamera(t *testing.T) {
	st := loadOneDomain(t, nil)
	total := 0
	for _, camera := range st.Cameras {
		if len(camera.Streams) != 2 {
			t.Fatalf("у камеры %s потоков = %d, ожидалось 2", camera.VideoAP, len(camera.Streams))
		}
		total += len(camera.Streams)
	}
	if total != 156 {
		t.Fatalf("всего потоков = %d, ожидалось 156", total)
	}
	streams := st.Cameras[0].Streams
	if streams[0].Number != 1 || streams[0].FPS != 25 || streams[0].Res != "1920x1080" ||
		streams[0].Codec != "H.264" || !streams[0].Enabled {
		t.Fatalf("основной поток: %+v", streams[0])
	}
	if streams[1].Number != 2 || streams[1].FPS != 12 || streams[1].Res != "640x360" ||
		streams[1].Codec != "H.264" || !streams[1].Enabled {
		t.Fatalf("второй поток: %+v", streams[1])
	}

	t.Run("без потоков", func(t *testing.T) {
		st := loadOneDomain(t, withoutFixtureUnits(t,
			"30000013-0001-4000-8000-000000000000",
			"30000013-0002-4000-8000-000000000000",
		))
		if len(st.Cameras[0].Streams) != 0 {
			t.Fatalf("у камеры без объектов stream остались потоки: %+v", st.Cameras[0].Streams)
		}
	})
	t.Run("явный номер", func(t *testing.T) {
		const streamUID = "30000013-0001-4000-8000-000000000000"
		patch := patchFixtureUnits(t, func(unit map[string]any) {
			if unit["uid"] == streamUID {
				unit["properties"].(map[string]any)["stream_index"] = 7
			}
		})
		st := loadOneDomain(t, patch)
		if got := st.Cameras[0].Streams[0].Number; got != 7 {
			t.Fatalf("явный номер потока = %d, ожидалось 7", got)
		}
	})
}

func TestFixtureDetectorGroups(t *testing.T) {
	const otherDetectorUID = "30000289-0000-4000-8000-000000000000"
	patch := patchFixtureUnits(t, func(unit map[string]any) {
		if unit["uid"] == otherDetectorUID {
			unit["properties"].(map[string]any)["detectorKind"] = "lpr"
		}
	})
	st := loadOneDomain(t, patch)
	counts := map[string]int{}
	for _, detector := range st.Detectors {
		kind, _ := detector.Props["detectorKind"].(string)
		switch kind {
		case "motion":
			if !reflect.DeepEqual(detector.Groups, []string{"DG_MOTION_DETECTOR"}) {
				t.Errorf("группы детектора motion: %v", detector.Groups)
			}
		case "lpr":
			if !reflect.DeepEqual(detector.Groups, []string{"DG_LPR_DETECTOR"}) {
				t.Errorf("группы детектора lpr: %v", detector.Groups)
			}
		default:
			if len(detector.Groups) != 0 {
				t.Errorf("группы детектора %s: %v", kind, detector.Groups)
			}
		}
		for _, group := range detector.Groups {
			counts[group]++
		}
	}
	want := map[string]int{"DG_MOTION_DETECTOR": 3, "DG_LPR_DETECTOR": 1}
	if !reflect.DeepEqual(counts, want) {
		t.Fatalf("детекторы по группам: got %v, want %v", counts, want)
	}
}

func TestFixtureDeviceProperties(t *testing.T) {
	patch := patchFixtureUnits(t, func(unit map[string]any) {
		if unit["uid"] != cameraUID {
			return
		}
		properties := unit["properties"].(map[string]any)
		properties["firmware"] = "5.4.3"
		properties["user"] = "fixture-user"
		properties["password"] = "fixture-secret"
		properties["preRecordSec"] = 7
		properties["stream"] = "sub"
	})
	st := loadOneDomain(t, patch)
	first := st.Cameras[0]
	if got := first.DeviceProps["firmware"]; got != "5.4.3" {
		t.Errorf("firmware = %v", got)
	}
	if got := first.DeviceProps["mac_address"]; got != "00:11:22:33:44:55" {
		t.Errorf("mac_address = %v", got)
	}
	if got := first.DeviceProps["user"]; got != "fixture-user" {
		t.Errorf("user = %v", got)
	}
	if password, ok := first.DeviceProps["password"].(string); !ok || password == "" {
		t.Error("password не перенесён в свойства устройства")
	}
	if got := first.DeviceProps["geoLocationLatitude"]; got != 55.751244 {
		t.Errorf("geoLocationLatitude = %v", got)
	}
	if got := first.DeviceProps["geoLocationLongitude"]; got != 37.618423 {
		t.Errorf("geoLocationLongitude = %v", got)
	}
	if got := first.DeviceProps["geoLocationAzimuth"]; got != float64(180) {
		t.Errorf("geoLocationAzimuth = %v", got)
	}

	if !first.Telemetry {
		t.Error("у PTZ-камеры нет Telemetry")
	}
	ptz := 0
	for _, camera := range st.Cameras {
		isPTZ, _ := camera.Props["ptz"].(bool)
		if camera.Telemetry != isPTZ {
			t.Errorf("Telemetry камеры %s = %v при ptz = %v", camera.VideoAP, camera.Telemetry, isPTZ)
		}
		if camera.Telemetry {
			ptz++
		}
	}
	if ptz != 2 {
		t.Errorf("PTZ-камер = %d, ожидалось 2", ptz)
	}

	var binding *fakengp.Binding
	for i := range st.Bindings {
		if st.Bindings[i].CameraRef == cameraUID && st.Bindings[i].StorageUID == "50000001-0000-4000-8000-000000000000" {
			binding = &st.Bindings[i]
			break
		}
	}
	if binding == nil {
		t.Fatal("основная привязка первой камеры не найдена")
	}
	if got := binding.Props["day_depth"]; got != float64(45) {
		t.Errorf("day_depth = %v", got)
	}
	if got := binding.Props["prerecord_sec"]; got != float64(7) {
		t.Errorf("prerecord_sec = %v", got)
	}
	if got := binding.Props["streaming_id"]; got != "sub" {
		t.Errorf("streaming_id = %v", got)
	}
}

func TestFixtureRejectsFolderParentCycle(t *testing.T) {
	const first = "40000002-0000-4000-8000-000000000000"
	const second = "40000003-0000-4000-8000-000000000000"
	patch := patchFixtureUnits(t, func(unit map[string]any) {
		switch unit["uid"] {
		case first:
			unit["parentId"] = second
		case second:
			unit["parentId"] = first
		}
	})
	_, err := fakengp.LoadFixture(data.OneDomain, patch)
	if err == nil || !strings.Contains(err.Error(), "цикл") {
		t.Fatalf("ошибка цикла = %v", err)
	}
}

func TestFixtureHiddenFromPatch(t *testing.T) {
	const secondCameraUID = "30000038-0000-4000-8000-000000000000"
	st := loadOneDomain(t, []byte(`{"stand":{"hiddenIds":["`+cameraUID+`","`+secondCameraUID+`"]}}`))
	if len(st.Hidden) != 2 {
		t.Fatalf("скрыто %d камер: %v", len(st.Hidden), st.Hidden)
	}
	for _, uid := range []string{cameraUID, secondCameraUID} {
		if _, ok := st.Hidden[uid]; !ok {
			t.Errorf("камера %s не скрыта", uid)
		}
	}
}

func TestFixtureDerivedListsDeterministic(t *testing.T) {
	first := loadOneDomain(t, nil)
	second := loadOneDomain(t, nil)
	if !reflect.DeepEqual(first, second) {
		t.Fatal("две загрузки одного набора дали разные данные")
	}
}

func TestFixturePatchRemovesDerivedReferences(t *testing.T) {
	t.Run("camera", func(t *testing.T) {
		st := loadOneDomain(t, withoutFixtureUnits(t, cameraUID))
		if len(st.Cameras) != 77 {
			t.Fatalf("камер = %d", len(st.Cameras))
		}
		for _, m := range st.Memberships {
			if m.VideoAP == cameraUID {
				t.Fatalf("осталось членство удалённой камеры: %+v", m)
			}
		}
		for _, b := range st.Bindings {
			if b.CameraRef == cameraUID {
				t.Fatalf("осталась привязка удалённой камеры: %+v", b)
			}
		}
		for _, d := range st.Detectors {
			if d.CameraRef == cameraUID {
				t.Fatalf("остался детектор удалённой камеры: %+v", d)
			}
		}
	})
	t.Run("folder", func(t *testing.T) {
		const folderUID = "40000002-0000-4000-8000-000000000000"
		st := loadOneDomain(t, withoutFixtureUnits(t, folderUID))
		for _, f := range st.Folders {
			if f.UID == folderUID || f.Parent == folderUID {
				t.Fatalf("папка ссылается на удалённую: %+v", f)
			}
		}
		for _, m := range st.Memberships {
			if m.GroupID == folderUID {
				t.Fatalf("осталось членство удалённой папки: %+v", m)
			}
		}
		for _, c := range st.Cameras {
			for _, id := range c.GroupIDs {
				if id == folderUID {
					t.Fatalf("камера ссылается на удалённую папку: %s", c.VideoAP)
				}
			}
		}
	})
	t.Run("storage", func(t *testing.T) {
		const storageUID = "50000001-0000-4000-8000-000000000000"
		st := loadOneDomain(t, withoutFixtureUnits(t, storageUID))
		for _, s := range st.Storages {
			if s.UID == storageUID {
				t.Fatalf("осталось удалённое хранилище: %+v", s)
			}
		}
		for _, v := range st.Volumes {
			if v.StorageUID == storageUID {
				t.Fatalf("остался том удалённого хранилища: %+v", v)
			}
		}
		for _, b := range st.Bindings {
			if b.StorageUID == storageUID {
				t.Fatalf("осталась привязка удалённого хранилища: %+v", b)
			}
		}
	})
}

func patchFixtureUnits(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	var fixture struct {
		Units []json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		t.Fatal(err)
	}
	for i, raw := range fixture.Units {
		var unit map[string]any
		if err := json.Unmarshal(raw, &unit); err != nil {
			t.Fatal(err)
		}
		mutate(unit)
		updated, err := json.Marshal(unit)
		if err != nil {
			t.Fatal(err)
		}
		fixture.Units[i] = updated
	}
	patch, err := json.Marshal(map[string]any{"units": fixture.Units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

func withoutFixtureUnits(t *testing.T, removed ...string) []byte {
	t.Helper()
	var fixture struct {
		Units []json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		t.Fatal(err)
	}
	drop := make(map[string]bool, len(removed))
	for _, uid := range removed {
		drop[uid] = true
	}
	units := fixture.Units[:0]
	for _, raw := range fixture.Units {
		var u struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(raw, &u); err != nil {
			t.Fatal(err)
		}
		if !drop[u.UID] {
			units = append(units, raw)
		}
	}
	patch, err := json.Marshal(map[string]any{"units": units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

// loadedEnv — окружение с загруженным набором.
func loadedEnv(t *testing.T) (*env, *fakengp.Server) {
	t.Helper()
	e, s := newEnvServer(t)
	s.Load(loadOneDomain(t, nil))
	return e, s
}

func TestListUnitsUsesFixtureDeviceUID(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	const deviceUID = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1"
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{deviceUID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 || resp.GetUnits()[0].GetUid() != deviceUID {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
	if got := resp.GetUnits()[0].GetType(); got != "DeviceIpint" {
		t.Fatalf("type = %q", got)
	}
}

func TestListUnitsRootListsFixtureServersAsNodes(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	dom := resp.GetUnits()[0].GetUnits()[0]
	if len(dom.GetUnits()) != 12 {
		t.Fatalf("узлов = %d", len(dom.GetUnits()))
	}
	n := dom.GetUnits()[0]
	if n.GetType() != "Node" || n.GetUid() != "hosts/20000001-0000-4000-8000-000000000000" || !n.GetStripped() {
		t.Fatalf("узел: %v", n)
	}
}

// П0-13, Н-1: запрос узла отдаёт его со статусом ACTIVE и детьми.
func TestListUnitsNodeReturnsActiveWithChildren(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	const serverUID = "20000001-0000-4000-8000-000000000000"
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{serverUID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
	n := resp.GetUnits()[0]
	if n.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE || len(n.GetUnits()) == 0 {
		t.Fatalf("узел: status=%v детей=%d", n.GetStatus(), len(n.GetUnits()))
	}
	hasDevice := false
	for _, c := range n.GetUnits() {
		if !c.GetStripped() {
			t.Fatalf("ребёнок не укорочен: %v", c)
		}
		switch c.GetType() {
		case "DeviceIpint":
			hasDevice = true
		case "MultimediaStorage", "AVDetector":
		default:
			t.Fatalf("неожиданный тип ребёнка: %q", c.GetType())
		}
	}
	if !hasDevice {
		t.Fatal("среди детей нет DeviceIpint")
	}
}

func TestListUnitsHostsNameReturnsActiveNode(t *testing.T) {
	e := newEnv(t) // набор не загружен: узел по умолчанию NODE1
	tok := e.login(t).GetTokenValue()
	resp, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{UnitUids: []string{"hosts/NODE1"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 1 || resp.GetUnits()[0].GetStatus() != configpb.EUnitStatus_UNIT_STATUS_ACTIVE ||
		resp.GetUnits()[0].GetUid() != "hosts/NODE1" || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("units = %v, not_found = %v", resp.GetUnits(), resp.GetNotFoundObjects())
	}
}

func TestAuthenticateFixtureUser(t *testing.T) {
	_, s := loadedEnv(t)
	r, err := s.AuthenticateEx2(context.Background(), &authpb.AuthenticateRequest{UserName: "root", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK || r.GetUserId() != meUID {
		t.Fatalf("ответ: %v", r)
	}
}

func TestLoadKeepsIssuedTokens(t *testing.T) {
	e, s := newEnvServer(t)
	tok := e.login(t).GetTokenValue()
	s.Load(loadOneDomain(t, nil))
	if _, err := e.cfg.ListUnits(withToken(tok), &configpb.ListUnitsRequest{}); err != nil {
		t.Fatalf("токен сброшен загрузкой: %v", err)
	}
}

// Выключенная учётка отвечает кодом USER_LOCKED (UNVERIFIED П0-11).
func TestAuthenticateDisabledUserIsLocked(t *testing.T) {
	s := fakengp.New(fakengp.Options{
		Users:    []fakengp.User{{ID: "u1", Login: "off", Name: "Off", Enabled: false}},
		Password: testPassword,
	})
	r, err := s.AuthenticateEx2(context.Background(), &authpb.AuthenticateRequest{UserName: "off", Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED || r.GetTokenValue() != "" {
		t.Fatalf("ответ: %v", r)
	}
}

func TestNewPanicsOnEmptyPassword(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("ожидалась паника")
		}
	}()
	fakengp.New(fakengp.Options{Users: []fakengp.User{testUser}})
}
