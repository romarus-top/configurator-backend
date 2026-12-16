package fakengp_test

import (
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// expectConfigPair проверяет пару ConfigChangedEvent CHANGED одной фиксации пакета: стенд шлёт
// сначала событие с etag до правки, затем с новым (Е1-4, docs/dev-notes/работа/stand_e1_write.out.txt:9-10).
func expectConfigPair(t *testing.T, stream eventStream, name, before, after string) {
	t.Helper()
	first := decodeConfigEvent(t, nextEvent(t, stream))
	second := decodeConfigEvent(t, nextEvent(t, stream))
	for i, event := range []*eventspb.ConfigChangedEvent{first, second} {
		if event.GetName() != name || event.GetAction() != eventspb.ConfigChangedEvent_CHANGED {
			t.Fatalf("событие пары %d = %v, ждали CHANGED %s", i+1, event, name)
		}
	}
	if before == after || first.GetEtag() != before || second.GetEtag() != after {
		t.Fatalf("etag пары = %q, %q; ждали до %q, после %q", first.GetEtag(), second.GetEtag(), before, after)
	}
}

// nextConfigChange читает пару CHANGED одной фиксации и возвращает второе событие — с новым etag.
func nextConfigChange(t *testing.T, stream eventStream) *eventspb.ConfigChangedEvent {
	t.Helper()
	first := decodeConfigEvent(t, nextEvent(t, stream))
	second := decodeConfigEvent(t, nextEvent(t, stream))
	if first.GetName() != second.GetName() || first.GetAction() != eventspb.ConfigChangedEvent_CHANGED ||
		second.GetAction() != eventspb.ConfigChangedEvent_CHANGED || first.GetEtag() == second.GetEtag() {
		t.Fatalf("пара CHANGED = %v; %v", first, second)
	}
	return second
}

func TestConfigChangedPairOnCameraChange(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, cancel := n.pull(t, "pair-camera", filters)
	n.awaitActive(t, "pair-camera", filters)
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Пара событий")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	expectConfigPair(t, stream, fakeDeviceUID, before, after)
	if event := decodeCameraEvent(t, nextEvent(t, stream)); event.GetId() != cameraUID {
		t.Fatalf("событие топологии = %v", event)
	}
	expectNoEvent(t, stream, cancel)
}

func TestConfigChangedPairOnStorageChange(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, cancel := n.pull(t, "pair-storage", includeConfig())
	n.awaitActive(t, "pair-storage", includeConfig())
	before := readChangeUnits(t, n.env, n.token, fakeStorageUID)[fakeStorageUID].GetConfigEtag()
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: fakeStorageUID, Type: "MultimediaStorage",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Пара хранилища")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, n.env, n.token, fakeStorageUID)[fakeStorageUID].GetConfigEtag()
	expectConfigPair(t, stream, fakeStorageUID, before, after)
	expectNoEvent(t, stream, cancel)
}

// Переименование детектора камеры даёт пару пакета детектора и CameraChangedEvent его камеры
// (З4-1, docs/dev-notes/стенд-проверки-находки.md:101).
func TestDetectorRenameGivesConfigPairAndCameraEvent(t *testing.T) {
	n := loadedNotifierEnv(t)
	uid := addTestDetector(t, n.env, n.token, "", "До пары")
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, cancel := n.pull(t, "pair-detector", filters)
	n.awaitActive(t, "pair-detector", filters)
	before := readChangeUnits(t, n.env, n.token, uid)[uid].GetConfigEtag()
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: uid, Type: "AVDetector",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "После пары")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("rename: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, n.env, n.token, uid)[uid].GetConfigEtag()
	expectConfigPair(t, stream, uid, before, after)
	if event := decodeCameraEvent(t, nextEvent(t, stream)); event.GetId() != cameraUID ||
		event.GetAction() != eventspb.CameraChangedEvent_CHANGED {
		t.Fatalf("событие камеры детектора = %v", event)
	}
	expectNoEvent(t, stream, cancel)
}

// Запись, правка и удаление маски дают пару пакета устройства и CameraChangedEvent камеры
// (З4-1, docs/dev-notes/работа/stand_z4_detmask.out.txt:28-44).
func TestPrivacyMaskWritesGiveConfigPairAndCameraEvent(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, cancel := n.pull(t, "pair-mask", filters)
	n.awaitActive(t, "pair-mask", filters)
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	etag := func() string {
		return readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	}
	expectCamera := func(step string) {
		t.Helper()
		if event := decodeCameraEvent(t, nextEvent(t, stream)); event.GetId() != cameraUID ||
			event.GetAction() != eventspb.CameraChangedEvent_CHANGED {
			t.Fatalf("%s: событие камеры = %v", step, event)
		}
	}

	before := etag()
	resp := addPrivacyMask(t, n.env, n.token, channelUID,
		privacyMaskUnit([2]float64{0.1, 0.2}, [2]float64{0.3, 0.2}, [2]float64{0.3, 0.4}))
	if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 {
		t.Fatalf("добавление маски = %v", resp)
	}
	maskUID := resp.GetAdded()[0]
	after := etag()
	expectConfigPair(t, stream, fakeDeviceUID, before, after)
	expectCamera("добавление")

	before = after
	changed, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: maskUID, Type: "PrivacyMask",
		Properties: []*configpb.Property{privacyPolygonProperty([2]float64{0.1, 0.1}, [2]float64{0.5, 0.1}, [2]float64{0.5, 0.5}, [2]float64{0.1, 0.5})},
	})
	if err != nil || len(changed.GetFailed()) != 0 {
		t.Fatalf("правка маски: resp=%v err=%v", changed, err)
	}
	after = etag()
	expectConfigPair(t, stream, fakeDeviceUID, before, after)
	expectCamera("правка")

	before = after
	removed, err := n.env.cfg.ChangeConfig(withToken(n.token), &configpb.ChangeConfigRequest{
		Removed: []*configpb.Unit{{Uid: maskUID, Type: "PrivacyMask"}},
	})
	if err != nil || len(removed.GetFailed()) != 0 {
		t.Fatalf("удаление маски: resp=%v err=%v", removed, err)
	}
	after = etag()
	expectConfigPair(t, stream, fakeDeviceUID, before, after)
	expectCamera("удаление")
	expectNoEvent(t, stream, cancel)
}

// Добавление и удаление потока дают пару ConfigChangedEvent устройства, и чтение после них
// отдаёт etag второго события (найдено в волне А1, docs/plans/С-кластер-В.md, таблица 2.1).
func TestStreamAddRemoveStoresEventETag(t *testing.T) {
	n := loadedNotifierEnv(t)
	stream, cancel := n.pull(t, "pair-stream", includeConfig())
	n.awaitActive(t, "pair-stream", includeConfig())
	channelUID := fakeDeviceUID + "/VideoChannel.0"
	before := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	resp, err := n.env.cfg.ChangeConfig(withToken(n.token), &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
		Uid: channelUID, Type: "VideoChannel", Units: []*configpb.Unit{{Type: "Streaming", Properties: []*configpb.Property{
			int32ChangeProperty("streaming_id", 1),
		}}},
	}}})
	if err != nil || len(resp.GetAdded()) != 1 {
		t.Fatalf("добавление потока: resp=%v err=%v", resp, err)
	}
	afterAdd := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	expectConfigPair(t, stream, fakeDeviceUID, before, afterAdd)

	channel := readChangeUnits(t, n.env, n.token, channelUID)[channelUID]
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:759-762 — за потоками
	// могут следовать связанные компоненты. Выбираем последний поток.
	var last string
	for _, unit := range channel.GetUnits() {
		if unit.GetType() == "Streaming" {
			last = unit.GetUid()
		}
	}
	if last == "" {
		t.Fatal("в канале нет потока")
	}
	if removed := removeFakeUnit(t, n.env, n.token, last, "Streaming"); len(removed.GetFailed()) != 0 {
		t.Fatalf("удаление потока %s = %v", last, removed)
	}
	afterRemove := readChangeUnits(t, n.env, n.token, fakeDeviceUID)[fakeDeviceUID].GetConfigEtag()
	expectConfigPair(t, stream, fakeDeviceUID, afterAdd, afterRemove)
	expectNoEvent(t, stream, cancel)
}
