package fakengp_test

import (
	"testing"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Права, кластер Б волны Б2 (docs/plans/С-чтение-и-права.md, раздел 3; таблица шести случаев —
// docs/dev-notes/ngp-ответы-стенд-чтение.md, раздел 2.3).

func rightsEnv(t *testing.T, opts fakengp.Options) (*env, string) {
	t.Helper()
	opts.Users, opts.Password = []fakengp.User{testUser}, testPassword
	e, s := newEnvWithOptions(t, opts)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return e, e.login(t).GetTokenValue()
}

func nodeChild(t *testing.T, e *env, token, uid string) *configpb.UnitDescriptor {
	t.Helper()
	nodeUID := "hosts/" + fakeServerUID
	resp := listFakeUnits(t, e, token, 0, nodeUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("узел %s: units=%d not_found=%v", nodeUID, len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
	return fakeChild(resp.GetUnits()[0], uid)
}

// assertHidden — оба RPC отдают uid в not_found_objects и не отдают объекта.
func assertHidden(t *testing.T, e *env, token string, uids ...string) {
	t.Helper()
	for _, uid := range uids {
		for name, resp := range map[string]*configpb.ListUnitsResponse{
			"ListUnits":       listFakeUnits(t, e, token, 0, uid),
			"ListUnitsStream": streamFakeUnits(t, e, token, uid),
		} {
			if len(resp.GetUnits()) != 0 || len(resp.GetUnreachableObjects()) != 0 ||
				len(resp.GetNotFoundObjects()) != 1 || resp.GetNotFoundObjects()[0] != uid {
				t.Errorf("%s(%s): units=%d not_found=%v unreachable=%v", name, uid,
					len(resp.GetUnits()), resp.GetNotFoundObjects(), resp.GetUnreachableObjects())
			}
		}
	}
}

// Ч3-1: без FEATURE_ACCESS_DEVICES_SETUP DeviceIpint и его VideoChannel по uid — not_found_objects
// в ListUnits и ListUnitsStream (../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:125-131, :155-172);
// среди детей узла устройство укорочено и без детей (../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:150-172;
// стенд — docs/dev-notes/работа/stand_ch3_rights.out.txt:89-102, :111-132).
func TestNoDeviceSetupHidesDeviceByUID(t *testing.T) {
	e, token := rightsEnv(t, fakengp.Options{NoDeviceSetup: true})
	assertHidden(t, e, token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")

	device := nodeChild(t, e, token, fakeDeviceUID)
	if device == nil || device.GetType() != "DeviceIpint" || !device.GetStripped() || len(device.GetUnits()) != 0 {
		t.Fatalf("устройство среди детей узла: %v", device)
	}
}

// Ч3-1: с правом устройство по uid полное, с каналами — контроль, что режим выключается.
func TestDeviceSetupShowsDeviceByUID(t *testing.T) {
	e, token := rightsEnv(t, fakengp.Options{})
	resp := streamFakeUnits(t, e, token, fakeDeviceUID, fakeDeviceUID+"/VideoChannel.0")
	if len(resp.GetUnits()) != 2 || len(resp.GetNotFoundObjects()) != 0 {
		t.Fatalf("units=%d not_found=%v", len(resp.GetUnits()), resp.GetNotFoundObjects())
	}
}

// Ч3-2: без FEATURE_ACCESS_ARCHIVES_SETUP хранилище, его том и привязка по uid и хранилище по точке
// доступа — not_found_objects: ArchiveConfigurator принимает весь путь MultimediaStorage и проверяет право
// до заказа пакета (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-858, :862-865). Среди детей
// узла хранилище остаётся (стенд — находка Ч3-2, docs/dev-notes/стенд-проверки-находки.md).
func TestNoArchiveSetupHidesStorageByUID(t *testing.T) {
	full, fullToken := rightsEnv(t, fakengp.Options{})
	storage := readChangeUnits(t, full, fullToken, fakeStorageUID)[fakeStorageUID]
	var binding string
	for _, child := range storage.GetUnits() {
		if child.GetType() == "ArchiveContext" {
			binding = child.GetUid()
			break
		}
	}
	if binding == "" {
		t.Fatal("у хранилища нет привязки")
	}

	e, token := rightsEnv(t, fakengp.Options{NoArchiveSetup: true})
	assertHidden(t, e, token, fakeStorageUID, fakeVolumeUID, binding)

	accessPoint := storage.GetAccessPoint()
	resp, err := e.cfg.ListUnitsByAccessPoints(withToken(token), &configpb.ListUnitsByAccessPointsRequest{
		AccessPoints: []string{accessPoint},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != 0 || len(resp.GetNotFoundObjects()) != 1 || resp.GetNotFoundObjects()[0] != accessPoint {
		t.Fatalf("по точке доступа %s: units=%d not_found=%v", accessPoint, len(resp.GetUnits()), resp.GetNotFoundObjects())
	}

	child := nodeChild(t, e, token, fakeStorageUID)
	if child == nil || child.GetType() != "MultimediaStorage" || !child.GetStripped() {
		t.Fatalf("хранилище среди детей узла: %v", child)
	}
	// Право архивов не трогает устройства.
	if got := streamFakeUnits(t, e, token, fakeDeviceUID); len(got.GetUnits()) != 1 {
		t.Fatalf("устройство без права архивов: not_found=%v", got.GetNotFoundObjects())
	}
}

// Ч3-2: режим включается полем /control/reset noArchiveSetup и выключается следующим сбросом.
func TestControlNoArchiveSetup(t *testing.T) {
	e, s := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","noArchiveSetup":true}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body.String())
	}
	token := e.login(t).GetTokenValue()
	assertHidden(t, e, token, fakeStorageUID)
	if rec := postControl(t, h, `{"fixture":"one-domain"}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body.String())
	}
	if got := listFakeUnits(t, e, token, 0, fakeStorageUID); len(got.GetUnits()) != 1 {
		t.Fatalf("после сброса без noArchiveSetup: not_found=%v", got.GetNotFoundObjects())
	}
}

// Б2-2: без FEATURE_ACCESS_ARCHIVES_SETUP ChangeConfig хранилища и его привязки отказывает generic failed
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1094-1095, ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-174);
// событий нет, устройства право не трогает.
func TestNoArchiveSetupRefusesStorageChange(t *testing.T) {
	full, fullToken := rightsEnv(t, fakengp.Options{})
	var binding string
	for _, child := range readChangeUnits(t, full, fullToken, fakeStorageUID)[fakeStorageUID].GetUnits() {
		if child.GetType() == "ArchiveContext" {
			binding = child.GetUid()
		}
	}
	n := loadedNotifierEnvWithOptions(t, fakengp.Options{NoArchiveSetup: true})
	stream, cancel := n.pull(t, "no-archive-change", includeConfig())
	n.awaitActive(t, "no-archive-change", includeConfig())
	for _, change := range []*configpb.Unit{
		{Uid: fakeStorageUID, Type: "MultimediaStorage", Properties: []*configpb.Property{stringChangeProperty("display_name", "Не записать")}},
		{Uid: binding, Type: "ArchiveContext", Properties: []*configpb.Property{int32ChangeProperty("prerecord_sec", 7)}},
	} {
		resp, err := changeConfig(t, n.env, n.token, change)
		if err != nil || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
			resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
			resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
			t.Fatalf("%s: resp=%v err=%v", change.GetType(), resp, err)
		}
	}
	expectNoEvent(t, stream, cancel)
}

// Б2-2: без FEATURE_ACCESS_ARCHIVES_SETUP добавление и удаление под путём MultimediaStorage
// отказывают, как правка; стенд — docs/dev-notes/работа/stand_b2_rights.out.txt (проба -b2). Добавление: PrepareAddUnit отвечает false
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1026-1027), другого конфигуратора нет, и при
// force_add_units ребёнок уходит в failed с CONFIG_ERROR_NOT_FOUND «No suitable configurator found»
// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2707-2733). Удаление: PrepareRemoveUnit отвечает
// false (ArchiveConfigurator.cpp:1170-1171), ChangeConfig узла бросает исключение (ConfigurationService.cpp:2850-2855),
// и разветвитель отдаёт generic failed (ConfigurationService.cpp:146-174). Хранилище и том остаются.
func TestNoArchiveSetupRefusesStorageAddRemove(t *testing.T) {
	full, fullToken := rightsEnv(t, fakengp.Options{})
	var volumeUID string
	for _, child := range readChangeUnits(t, full, fullToken, fakeStorageUID)[fakeStorageUID].GetUnits() {
		if child.GetType() == "ArchiveVolume" {
			volumeUID = child.GetUid()
		}
	}
	if volumeUID == "" {
		t.Fatal("у хранилища набора нет тома")
	}

	e, token := rightsEnv(t, fakengp.Options{NoArchiveSetup: true})
	wantAddRefused := func(name string, resp *configpb.ChangeConfigResponse, err error) {
		t.Helper()
		if err != nil || len(resp.GetAdded()) != 0 || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
			resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND ||
			resp.GetFailedReason()[0].GetDescription() != "No suitable configurator found" {
			t.Fatalf("%s: resp=%v err=%v", name, resp, err)
		}
	}
	storage, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: "hosts/" + fakeServerUID, Type: "Node", Units: []*configpb.Unit{{Type: "MultimediaStorage", Properties: []*configpb.Property{
			stringChangeProperty("color", "fake-no-right"),
			stringChangeProperty("display_name", "Без права"),
			stringChangeProperty("storage_type", "object"),
			int32ChangeProperty("day_depth", 30),
		}}}}},
	})
	wantAddRefused("хранилище", storage, err)
	// Стенд, случай 2 (docs/dev-notes/работа/stand_b2_rights.out.txt): без force_add_units — пустой ответ.
	silent, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		Added: []*configpb.Unit{{Uid: "hosts/" + fakeServerUID, Type: "Node", Units: []*configpb.Unit{{Type: "MultimediaStorage", Properties: []*configpb.Property{
			stringChangeProperty("color", "fake-no-right-silent"),
			stringChangeProperty("storage_type", "object"),
		}}}}},
	})
	if err != nil || len(silent.GetAdded()) != 0 || len(silent.GetFailed()) != 0 || len(silent.GetFailedReason()) != 0 {
		t.Fatalf("без force_add_units: resp=%v err=%v", silent, err)
	}
	volume, err := addFakeVolume(t, e, token, fakeStorageUID, "object", "/var/lib/ngp/no-right")
	wantAddRefused("том", volume, err)

	for _, unit := range []*configpb.Unit{{Uid: volumeUID, Type: "ArchiveVolume"}, {Uid: fakeStorageUID, Type: "MultimediaStorage"}} {
		resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{unit}})
		if err != nil || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
			resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
			resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
			t.Fatalf("удаление %s: resp=%v err=%v", unit.GetType(), resp, err)
		}
	}
	if nodeChild(t, e, token, fakeStorageUID) == nil {
		t.Fatal("хранилище пропало среди детей узла после отказа удаления")
	}
}

// Б2-2, смешанный запрос (стенд — docs/dev-notes/работа/stand_b2_mixed.out.txt:24-31): правку или удаление
// объекта хранилищ без FEATURE_ACCESS_ARCHIVES_SETUP не берёт ни один конфигуратор, ChangeConfig узла бросает
// исключение (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2810-2814, :2850-2855), и разветвитель отказывает
// всем объектам запроса к узлу (:146-174). Переименование камеры того же узла тоже не применяется.
func TestNoArchiveSetupMixedRequestRefusesWholeNode(t *testing.T) {
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	rename := &configpb.Unit{Uid: channelUID, Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Смешанный запрос")}}
	for _, tc := range []struct {
		name string
		req  *configpb.ChangeConfigRequest
	}{
		{name: "правка камеры и удаление хранилища", req: &configpb.ChangeConfigRequest{
			Changed: []*configpb.Unit{rename}, Removed: []*configpb.Unit{{Uid: fakeStorageUID, Type: "MultimediaStorage"}}}},
		{name: "правка камеры и правка хранилища", req: &configpb.ChangeConfigRequest{
			Changed: []*configpb.Unit{rename, {Uid: fakeStorageUID, Type: "MultimediaStorage",
				Properties: []*configpb.Property{stringChangeProperty("display_name", "Без права")}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := rightsEnv(t, fakengp.Options{NoArchiveSetup: true})
			before := fakeProperty(readChangeUnits(t, e, token, channelUID)[channelUID], "display_name").GetValueString()
			resp, err := e.cfg.ChangeConfig(withToken(token), tc.req)
			if err != nil || len(resp.GetFailed()) != 2 || len(resp.GetFailedReason()) != 2 {
				t.Fatalf("resp=%v err=%v; ожидали отказ обоим объектам", resp, err)
			}
			for _, reason := range resp.GetFailedReason() {
				if reason.GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN || reason.GetDescription() != "fanout request has failed" {
					t.Fatalf("причина = %v", reason)
				}
			}
			if after := fakeProperty(readChangeUnits(t, e, token, channelUID)[channelUID], "display_name").GetValueString(); after != before {
				t.Fatalf("имя камеры = %q, было %q: правка применилась при отказе узла", after, before)
			}
			if nodeChild(t, e, token, fakeStorageUID) == nil {
				t.Fatal("хранилище пропало")
			}
		})
	}
}

// Объект в changed или removed, которого не берёт ни один конфигуратор, даёт отказ всем added, changed и removed
// его узла, и ничего не применяется: NGP бросает исключение при планировании (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2810-2814,
// :2850-2855), разветвитель ставит generic failed всему запросу узла (:146-174). Стенд — stand_b2_mixed.out.txt:24-28.
// Объект чужого узла этот узел не задевает: разветвитель делит запрос по узлам (:176-196).
func TestUnknownUnitRefusesWholeNode(t *testing.T) {
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	rename := func() *configpb.Unit {
		return &configpb.Unit{Uid: channelUID, Type: "VideoChannel",
			Properties: []*configpb.Property{stringChangeProperty("display_name", "Смешанный запрос")}}
	}
	unknown := func(node string) *configpb.Unit {
		return &configpb.Unit{Uid: "hosts/" + node + "/B2NoConfigurator.1", Type: "B2NoConfigurator",
			Properties: []*configpb.Property{stringChangeProperty("display_name", "Б2")}}
	}
	for _, tc := range []struct {
		name    string
		req     *configpb.ChangeConfigRequest
		failed  int
		renamed bool
	}{
		{name: "правка камеры и удаление неизвестного", failed: 2, req: &configpb.ChangeConfigRequest{
			Changed: []*configpb.Unit{rename()}, Removed: []*configpb.Unit{unknown(fakeServerUID)}}},
		{name: "правка камеры и правка неизвестного", failed: 2, req: &configpb.ChangeConfigRequest{
			Changed: []*configpb.Unit{rename(), unknown(fakeServerUID)}}},
		{name: "удаление хранилища и удаление неизвестного", failed: 2, req: &configpb.ChangeConfigRequest{
			Removed: []*configpb.Unit{{Uid: fakeStorageUID, Type: "MultimediaStorage"}, unknown(fakeServerUID)}}},
		{name: "неизвестный объект чужого узла", failed: 1, renamed: true, req: &configpb.ChangeConfigRequest{
			Changed: []*configpb.Unit{rename()}, Removed: []*configpb.Unit{unknown("OtherNode")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, token := rightsEnv(t, fakengp.Options{})
			before := fakeProperty(readChangeUnits(t, e, token, channelUID)[channelUID], "display_name").GetValueString()
			resp, err := e.cfg.ChangeConfig(withToken(token), tc.req)
			if err != nil || len(resp.GetFailed()) != tc.failed || len(resp.GetFailedReason()) != tc.failed {
				t.Fatalf("resp=%v err=%v; ожидали отказ %d объектам", resp, err, tc.failed)
			}
			for _, reason := range resp.GetFailedReason() {
				if reason.GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN || reason.GetDescription() != "fanout request has failed" {
					t.Fatalf("причина = %v", reason)
				}
			}
			after := fakeProperty(readChangeUnits(t, e, token, channelUID)[channelUID], "display_name").GetValueString()
			if tc.renamed && after != "Смешанный запрос" {
				t.Fatalf("имя камеры = %q: отказ чужого узла задел этот узел", after)
			}
			if !tc.renamed && after != before {
				t.Fatalf("имя камеры = %q, было %q: правка применилась при отказе узла", after, before)
			}
			if nodeChild(t, e, token, fakeStorageUID) == nil {
				t.Fatal("хранилище пропало")
			}
		})
	}
}

// changed без свойств, детей, шаблонов и opaque_params NGP отбрасывает до планирования
// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:252-267; стенд — первый прогон случая 7 -b2, 2026-11-28):
// такой объект не даёт отказа, даже если его не берёт ни один конфигуратор.
func TestChangeConfigDropsEmptyChanged(t *testing.T) {
	e, token := rightsEnv(t, fakengp.Options{})
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{
		{Uid: channelUID, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("display_name", "С пустой правкой")}},
		{Uid: "hosts/" + fakeServerUID + "/NoConfigurator.1", Type: "NoConfigurator"},
	}})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("resp=%v err=%v; пустой changed должен отбрасываться", resp, err)
	}
	if got := fakeProperty(readChangeUnits(t, e, token, channelUID)[channelUID], "display_name").GetValueString(); got != "С пустой правкой" {
		t.Fatalf("имя камеры = %q", got)
	}
}

// uid ArchiveContext — base32 без «=» от точки камеры без hosts/<узел>/ (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:433-436,
// :745; стенд — docs/dev-notes/работа/stand_actx_uid.out.txt). Значение посчитано отдельно:
// base64.b32encode(b"30000013-0000-4000-8000-000000000000").rstrip("=").
const fakeBindingUID = fakeStorageUID + "/ArchiveContext.GMYDAMBQGAYTGLJQGAYDALJUGAYDALJYGAYDALJQGAYDAMBQGAYDAMBQGA"

// Правка привязки по uid NGP проходит, а по uid с сырой точкой камеры — отказ узла: NGP декодирует id контекста
// как base32 и не находит привязку (ArchiveConfigurator.cpp:2651-2660). Стенд — stand_actx_uid.out.txt.
func TestArchiveContextChangeNeedsNGPUID(t *testing.T) {
	e, token := rightsEnv(t, fakengp.Options{})
	change := func(uid string) *configpb.ChangeConfigResponse {
		resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{
			{Uid: uid, Type: "ArchiveContext", Properties: []*configpb.Property{{Id: "prerecord_sec", Value: &configpb.Property_ValueInt32{ValueInt32: 7}}}}}})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if resp := change(fakeStorageUID + "/ArchiveContext." + cameraUID); len(resp.GetFailed()) != 1 ||
		resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
		t.Fatalf("правка по сырому uid: %v; ожидали отказ", resp)
	}
	if resp := change(fakeBindingUID); len(resp.GetFailed()) != 0 {
		t.Fatalf("правка по uid NGP: %v", resp)
	}
	binding := readChangeUnits(t, e, token, fakeBindingUID)[fakeBindingUID]
	if prop := fakeProperty(binding, "prerecord_sec"); prop.GetValueInt32() != 7 {
		t.Fatalf("prerecord_sec = %v, ожидали 7", prop)
	}
}
