package fakengp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func postControlPath(t *testing.T, h http.Handler, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
	return rec
}

func loadedNotifierEnv(t *testing.T) *notifierEnv {
	t.Helper()
	n := newNotifierEnv(t, 0)
	if err := n.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return n
}

func includeEventTypes(types ...eventspb.EEventType) *eventspb.EventFilters {
	filters := &eventspb.EventFilters{}
	for _, eventType := range types {
		filters.Include = append(filters.Include, &eventspb.EventFilter{EventType: eventType})
	}
	return filters
}

func nextEvent(t *testing.T, stream eventStream) *eventspb.Event {
	t.Helper()
	for {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if len(packet.GetItems()) == 0 {
			continue
		}
		if len(packet.GetItems()) != 1 {
			t.Fatalf("пакет содержит %d событий, want 1", len(packet.GetItems()))
		}
		return packet.GetItems()[0]
	}
}

// nextCachedEvent — тело кэшируемого состояния: пакет «префикс CacheableEvent + тело» (Е1-1).
func nextCachedEvent(t *testing.T, stream eventStream) *eventspb.Event {
	t.Helper()
	for {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		items := packet.GetItems()
		if len(items) == 0 {
			continue
		}
		if len(items) != 2 || items[0].GetEventName() != "axxonsoft.bl.events.CacheableEvent" {
			t.Fatalf("пакет = %v, ждали префикс CacheableEvent и тело", packet)
		}
		return items[1]
	}
}

func decodeConfigEvent(t *testing.T, event *eventspb.Event) *eventspb.ConfigChangedEvent {
	t.Helper()
	if event.GetEventType() != eventspb.EEventType_ET_ConfigChangedEvent {
		t.Fatalf("тип = %v, want ConfigChangedEvent", event.GetEventType())
	}
	var body eventspb.ConfigChangedEvent
	if err := event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	return &body
}

func decodeCameraEvent(t *testing.T, event *eventspb.Event) *eventspb.CameraChangedEvent {
	t.Helper()
	if event.GetEventType() != eventspb.EEventType_ET_CameraChangedEvent {
		t.Fatalf("тип = %v, want CameraChangedEvent", event.GetEventType())
	}
	var body eventspb.CameraChangedEvent
	if err := event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	return &body
}

func findDomainCamera(t *testing.T, e *env, uid string) *domainpb.Camera {
	t.Helper()
	items, _, _, _ := readCameraPage(t, domainpb.NewDomainServiceClient(e.conn), withToken(e.login(t).GetTokenValue()), &domainpb.ListCamerasRequest{})
	for _, camera := range items {
		if camera.GetAccessPoint() == uid {
			return camera
		}
	}
	return nil
}

func batchGetFakeCamera(t *testing.T, e *env, uid string) (*domainpb.Camera, []string) {
	t.Helper()
	stream, err := domainpb.NewDomainServiceClient(e.conn).BatchGetCameras(withToken(e.login(t).GetTokenValue()), &domainpb.BatchGetCamerasRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: uid}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var items []*domainpb.Camera
	var notFound []string
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		items = append(items, resp.GetItems()...)
		notFound = append(notFound, resp.GetNotFoundObjects()...)
	}
	if len(items) > 0 {
		return items[0], notFound
	}
	return nil, notFound
}

func TestControlEditRenamePublishesPairAndChangesRPC(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, _ := n.pull(t, "rename", filters)
	n.awaitActive(t, "rename", filters)

	rec := postControlPath(t, n.server.ControlHandler(), "/control/edit", `{"op":"rename","uid":"`+cameraUID+`","name":"Новое имя"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	cfg := nextConfigChange(t, stream)
	if cfg.GetName() != fakeDeviceUID || cfg.GetNodeName() != fakeServerUID || cfg.GetAction() != eventspb.ConfigChangedEvent_CHANGED || cfg.GetEtag() == "" {
		t.Fatalf("Cfg после rename = %v", cfg)
	}
	camera := decodeCameraEvent(t, nextEvent(t, stream))
	if camera.GetId() != cameraUID || camera.GetAction() != eventspb.CameraChangedEvent_CHANGED {
		t.Fatalf("Camera после rename = %v", camera)
	}

	if got := findDomainCamera(t, n.env, cameraUID); got == nil || got.GetDisplayName() != "Новое имя" {
		t.Fatalf("ListCameras после rename = %v", got)
	}
	resp := listFakeUnits(t, n.env, n.token, 0, fakeDeviceUID)
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("ListUnits после rename: %v", resp)
	}
	if prop := fakeProperty(resp.GetUnits()[0], "display_name"); prop == nil || prop.GetValueString() != "Новое имя" {
		t.Fatalf("display_name после rename = %v", prop)
	}
	if got, notFound := batchGetFakeCamera(t, n.env, cameraUID); got == nil || got.GetDisplayName() != "Новое имя" || len(notFound) != 0 {
		t.Fatalf("BatchGetCameras после rename = %v, not_found=%v", got, notFound)
	}
}

func TestControlEditDisableEnableAndValidation(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent)
	stream, _ := n.pull(t, "enabled", filters)
	n.awaitActive(t, "enabled", filters)
	h := n.server.ControlHandler()

	rec := postControlPath(t, h, "/control/edit", `{"op":"disable","uid":"`+cameraUID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}
	firstETag := nextConfigChange(t, stream).GetEtag()
	if got := decodeCameraEvent(t, nextEvent(t, stream)); got.GetAction() != eventspb.CameraChangedEvent_CHANGED || got.GetId() != cameraUID {
		t.Fatalf("Camera после disable = %v", got)
	}
	if firstETag == "" {
		t.Fatal("пустой etag после disable")
	}
	if got := findDomainCamera(t, n.env, cameraUID); got == nil || got.GetEnabled() {
		t.Fatalf("ListCameras после disable = %v", got)
	}
	resp := listFakeUnits(t, n.env, n.token, 0, fakeDeviceUID)
	if len(resp.GetUnits()) != 1 || resp.GetUnits()[0].GetStatus().String() != "UNIT_STATUS_INACTIVE" {
		t.Fatalf("ListUnits после disable = %v", resp)
	}
	if got, _ := batchGetFakeCamera(t, n.env, cameraUID); got == nil || got.GetEnabled() {
		t.Fatalf("BatchGetCameras после disable = %v", got)
	}

	rec = postControlPath(t, h, "/control/edit", `{"op":"enable","uid":"`+cameraUID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	secondETag := nextConfigChange(t, stream).GetEtag()
	if secondETag == "" || secondETag == firstETag {
		t.Fatalf("etag после enable = %q, прежний = %q", secondETag, firstETag)
	}
	if got := decodeCameraEvent(t, nextEvent(t, stream)); got.GetAction() != eventspb.CameraChangedEvent_CHANGED {
		t.Fatalf("Camera после enable = %v", got)
	}
	if got := findDomainCamera(t, n.env, cameraUID); got == nil || !got.GetEnabled() {
		t.Fatalf("ListCameras после enable = %v", got)
	}

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{name: "unknown uid", body: `{"op":"enable","uid":"missing"}`, want: http.StatusNotFound},
		{name: "unknown op", body: `{"op":"other","uid":"` + cameraUID + `"}`, want: http.StatusBadRequest},
		{name: "rename without name", body: `{"op":"rename","uid":"` + cameraUID + `"}`, want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := postControlPath(t, h, "/control/edit", tc.body); rec.Code != tc.want {
				t.Fatalf("статус = %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func TestControlEditDeletePublishesChildrenAndRemovesCamera(t *testing.T) {
	n := loadedNotifierEnv(t)
	if rec := postControlPath(t, n.server.ControlHandler(), "/control/edit", `{"op":"rename","uid":"`+cameraUID+`","name":"Перед удалением"}`); rec.Code != http.StatusOK {
		t.Fatalf("подготовка ревизии: %d %s", rec.Code, rec.Body)
	}
	filters := includeEventTypes(eventspb.EEventType_ET_ConfigChangedEvent, eventspb.EEventType_ET_CameraChangedEvent, eventspb.EEventType_ET_ComponentChangedEvent)
	stream, _ := n.pull(t, "delete", filters)
	n.awaitActive(t, "delete", filters)

	rec := postControlPath(t, n.server.ControlHandler(), "/control/edit", `{"op":"delete","uid":"`+cameraUID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	configs, cameras, components := 0, 0, 0
	removedIDs := map[string]bool{}
	for range 32 {
		event := nextEvent(t, stream)
		switch event.GetEventType() {
		case eventspb.EEventType_ET_ConfigChangedEvent:
			configs++
			body := decodeConfigEvent(t, event)
			if body.GetAction() != eventspb.ConfigChangedEvent_REMOVED ||
				(body.GetName() == fakeDeviceUID && body.GetEtag() == "") {
				t.Fatalf("Cfg удаления = %v", body)
			}
		case eventspb.EEventType_ET_CameraChangedEvent:
			cameras++
			body := decodeCameraEvent(t, event)
			if body.GetAction() != eventspb.CameraChangedEvent_REMOVED {
				t.Fatalf("Camera удаления = %v", body)
			}
			removedIDs[body.GetId()] = true
		case eventspb.EEventType_ET_ComponentChangedEvent:
			components++
			var body eventspb.ComponentChangedEvent
			if err := event.GetBody().UnmarshalTo(&body); err != nil {
				t.Fatal(err)
			}
			if body.GetAction() != eventspb.ComponentChangedEvent_REMOVED {
				t.Fatalf("Component удаления = %v", &body)
			}
			removedIDs[body.GetId()] = true
		}
	}
	if configs != 16 || cameras != 1 || components != 15 || len(removedIDs) != 16 || !removedIDs[cameraUID] {
		t.Fatalf("событий Cfg/Camera/Component = %d/%d/%d, ids = %d", configs, cameras, components, len(removedIDs))
	}
	if got := findDomainCamera(t, n.env, cameraUID); got != nil {
		t.Fatalf("ListCameras после delete вернул %v", got)
	}
	resp := listFakeUnits(t, n.env, n.token, 0, fakeDeviceUID)
	if len(resp.GetUnits()) != 0 || len(resp.GetNotFoundObjects()) != 1 || resp.GetNotFoundObjects()[0] != fakeDeviceUID {
		t.Fatalf("ListUnits после delete = %v", resp)
	}
	if got, notFound := batchGetFakeCamera(t, n.env, cameraUID); got != nil || len(notFound) != 1 || notFound[0] != cameraUID {
		t.Fatalf("BatchGetCameras после delete = %v, not_found=%v", got, notFound)
	}
}

func TestControlDeviceSignalChangesStateAndReplaysLatestCache(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	first, cancel := n.pull(t, "signal-1", filters)
	n.awaitActive(t, "signal-1", filters)
	h := n.server.ControlHandler()

	if rec := postControlPath(t, h, "/control/events", `{"type":"device.signal","deviceId":"`+cameraUID+`","online":false}`); rec.Code != http.StatusOK {
		t.Fatalf("offline: %d %s", rec.Code, rec.Body)
	}
	assertActivationEvent(t, nextCachedEvent(t, first), false)
	cancel()
	n.awaitRemoved(t, "signal-1")

	second, cancelSecond := n.pull(t, "signal-2", filters)
	assertActivationEvent(t, nextCachedEvent(t, second), false)
	if rec := postControlPath(t, h, "/control/events", `{"type":"device.signal","deviceId":"`+cameraUID+`","online":true}`); rec.Code != http.StatusOK {
		t.Fatalf("online: %d %s", rec.Code, rec.Body)
	}
	assertActivationEvent(t, nextCachedEvent(t, second), true)
	cancelSecond()
	n.awaitRemoved(t, "signal-2")

	third, _ := n.pull(t, "signal-3", filters)
	assertActivationEvent(t, nextCachedEvent(t, third), true)

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{name: "online not bool", body: `{"type":"device.signal","deviceId":"` + cameraUID + `","online":"yes"}`, want: http.StatusUnprocessableEntity},
		{name: "other type", body: `{"type":"device.fault","deviceId":"` + cameraUID + `","online":true}`, want: http.StatusUnprocessableEntity},
		{name: "unknown uid", body: `{"type":"device.signal","deviceId":"missing","online":true}`, want: http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := postControlPath(t, h, "/control/events", tc.body); rec.Code != tc.want {
				t.Fatalf("статус = %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
		})
	}
}

func assertActivationEvent(t *testing.T, event *eventspb.Event, want bool) {
	t.Helper()
	if event.GetEventType() != eventspb.EEventType_ET_ObjectActivatedEvent {
		t.Fatalf("тип = %v, want ObjectActivatedEvent", event.GetEventType())
	}
	var body eventspb.ObjectActivatedEvent
	if err := event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	if body.GetIsActivated() != want || body.GetObjectIdExt().GetAccessPoint() != cameraUID {
		t.Fatalf("ObjectActivated = %v, want activated=%v", &body, want)
	}
}

func TestControlResetDisconnectsAndClearsCachedEvents(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	stream, _ := n.pull(t, "reset-old", filters)
	n.awaitActive(t, "reset-old", filters)
	if rec := postControlPath(t, n.server.ControlHandler(), "/control/events", `{"type":"device.signal","deviceId":"`+cameraUID+`","online":false}`); rec.Code != http.StatusOK {
		t.Fatalf("signal: %d %s", rec.Code, rec.Body)
	}
	assertActivationEvent(t, nextCachedEvent(t, stream), false)

	if rec := postControl(t, n.server.ControlHandler(), `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	for {
		packet, err := recvPacket(t, stream)
		if err != nil {
			break
		}
		if len(packet.GetItems()) != 0 {
			t.Fatalf("после сброса пришло событие %v", packet)
		}
	}
	reopened, _ := n.pull(t, "reset-new", filters)
	expectHeartbeat(t, reopened)
}

func TestControlStateIncludesPatchedStand(t *testing.T) {
	_, s := newEnvServer(t)
	h := s.ControlHandler()
	if rec := postControl(t, h, `{"fixture":"one-domain","fixturePatch":{"stand":{"unread":3,"summaryOff":true}}}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	state := getControlState(t, h)
	if state.Stand.Unread != 3 || !state.Stand.SummaryOff {
		t.Fatalf("stand = %+v, want unread=3 summaryOff=true", state.Stand)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
	var raw struct {
		Stand map[string]any `json:"stand"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw.Stand["unread"]; !ok {
		t.Fatalf("нет нижнего ключа unread: %s", rec.Body)
	}
	if _, ok := raw.Stand["summaryOff"]; !ok {
		t.Fatalf("нет ключа summaryOff: %s", rec.Body)
	}
}

// Разрыв событий для сценария A2: каналы закрываются, PullEvents отвечает UNAVAILABLE
// до конца паузы, правка в паузе подписчику не приходит.
func TestControlEventsBreakRefusesUntilPauseEnds(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_ObjectActivatedEvent)
	stream, _ := n.pull(t, "break-old", filters)
	n.awaitActive(t, "break-old", filters)

	h := n.server.ControlHandler()
	if subs := controlSubscriptions(t, h); len(subs) != 1 || subs[0] != "break-old" {
		t.Fatalf("subscriptions = %v, want [break-old]", subs)
	}
	for _, body := range []string{`{}`, `{"ms":0}`, `{"ms":60001}`, `не json`} {
		if rec := postControlPath(t, h, "/control/events/break", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("break %s: %d, want 400", body, rec.Code)
		}
	}
	// Пауза с запасом: между разрывом и отказом идут конец потока, чтение состояния и новый PullEvents.
	// При 300 мс под нагрузкой пауза кончалась раньше отказа — задержка 310 мс перед pull роняла тест.
	const pause = 1500 * time.Millisecond
	breakAt := time.Now()
	if rec := postControlPath(t, h, "/control/events/break", fmt.Sprintf(`{"ms":%d}`, pause.Milliseconds())); rec.Code != http.StatusOK {
		t.Fatalf("break: %d %s", rec.Code, rec.Body)
	}
	expectStreamEnd(t, stream)
	if subs := controlSubscriptions(t, h); len(subs) != 0 {
		t.Fatalf("subscriptions после разрыва = %v, want []", subs)
	}

	refused, _ := n.pull(t, "break-new", filters)
	if _, err := refused.Recv(); status.Code(err) != codes.Unavailable {
		t.Fatalf("PullEvents в паузе: %v, want UNAVAILABLE", err)
	}

	time.Sleep(time.Until(breakAt.Add(pause + 50*time.Millisecond)))
	reopened, _ := n.pull(t, "break-new", filters)
	expectHeartbeat(t, reopened)
}

func controlSubscriptions(t *testing.T, h http.Handler) []string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/state", nil))
	var state struct {
		Subscriptions []string `json:"subscriptions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.Subscriptions == nil {
		t.Fatalf("нет ключа subscriptions: %s", rec.Body)
	}
	return state.Subscriptions
}
