package journal

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	export "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	testGUID      = "12345678-1234-4234-8234-123456789abc"
	testTimestamp = "20261212T030405.123456"
)

var testAt = time.Date(2026, 12, 12, 3, 4, 5, 123456000, time.UTC)

func wrapped(t *testing.T, body proto.Message, localized string) *events.Event {
	t.Helper()
	anyBody, err := anypb.New(body)
	if err != nil {
		t.Fatal(err)
	}
	return &events.Event{Body: anyBody, Localization: &events.Localization{Text: localized}}
}

func timeSyncBody() *anypb.Any {
	data := protowire.AppendString(protowire.AppendTag(nil, 1, protowire.BytesType), testGUID)
	data = protowire.AppendBytes(protowire.AppendTag(data, 2, protowire.BytesType), nil)
	data = protowire.AppendString(protowire.AppendTag(data, 3, protowire.BytesType), testTimestamp)
	data = protowire.AppendString(protowire.AppendTag(data, 4, protowire.BytesType), "Node1")
	return &anypb.Any{TypeUrl: "type.googleapis.com/axxonsoft.bl.events.TimeSyncEvent", Value: data}
}

func TestProjectEveryStoredType(t *testing.T) {
	object := &events.ComponentRef{AccessPoint: "object"}
	camera := &events.ComponentRef{AccessPoint: "camera"}
	for _, tc := range []struct {
		body                                          proto.Message
		kind, category, source, level, object, camera string
	}{
		{&events.ACFAEvent{Guid: testGUID, Timestamp: testTimestamp, ObjectId: object}, "acfa.event", "info", "acfa", "info", "object", ""},
		{&events.Alert{Guid: testGUID, Timestamp: testTimestamp, Camera: camera}, "alarm.raised", "alarm", "cam", "alarm", "camera", "camera"},
		{&events.AlertState{Guid: testGUID, Timestamp: testTimestamp, Camera: camera, State: events.AlertState_ST_WANT_PROCESSING}, "alarm.taken", "alarm", "cam", "info", "camera", "camera"},
		{&events.ArchiveReplicationProgressEvent{Guid: testGUID, Timestamp: testTimestamp, ObjectId: "object", Origin: camera}, "replication.progress", "info", "storage", "info", "object", "camera"},
		{&events.AuditEvent{Guid: testGUID, Timestamp: testTimestamp, Components: []*events.ComponentRef{{}, object}}, "audit", "audit", "backend", "audit", "object", ""},
		{&events.CameraArmStateEvent{Guid: testGUID, Timestamp: testTimestamp, Camera: camera}, "arm.off", "info", "cam", "info", "camera", "camera"},
		{&events.CounterEvent{Guid: testGUID, Timestamp: testTimestamp, Counter: &events.CounterRef{Guid: "object"}}, "counter.state", "info", "backend", "info", "object", ""},
		{&events.CpuOverloadedEvent{Guid: testGUID, Timestamp: testTimestamp}, "load.high", "info", "rec", "info", "", ""},
		{&events.DetectorEvent{Guid: testGUID, Timestamp: testTimestamp, DetectorExt: object, OriginExt: camera, EventType: "MotionDetected", State: events.DetectorEvent_BEGAN}, "motion", "info", "cam", "service", "object", "camera"},
		{&export.ExportEvent{Guid: testGUID, Timestamp: testTimestamp, Session: &export.Session{Options: &export.Options{
			ExportAgentAccessPoint: "object", Mode: &export.Options_Live{Live: &export.LiveMode{Sources: []*export.LiveMode_Source{{Origin: "camera"}}}},
		}}}, "export", "info", "backend", "info", "object", "camera"},
		{&events.HidEvent{Guid: testGUID, Timestamp: testTimestamp}, "hid.state", "info", "rec", "info", "", ""},
		{&events.IntegrityEvent{Guid: testGUID, Timestamp: testTimestamp, State: events.IntegrityEvent_SI_COMPROMISED}, "integrity.state", "alarm", "rec", "error", "", ""},
		{&events.IpDeviceStateChangedEvent{Guid: testGUID, Timestamp: testTimestamp, ObjectIdExt: object, State: events.IpDeviceStateChangedEvent_IPDS_SIGNAL_LOST}, "device.lost", "alarm", "cam", "error", "object", ""},
		{&events.LDAPSynchronizationStateChangedEvent{Timestamp: timestamppb.New(testAt)}, "ldap.sync", "info", "backend", "info", "", ""},
		{&events.LoosingVmdaData{Guid: testGUID, Timestamp: testTimestamp, ObjectId: object}, "vmda.lost", "alarm", "rec", "error", "object", ""},
		{&events.MacroEvent{Guid: testGUID, Timestamp: testTimestamp, Macro: &events.MacroRef{Guid: "object"}, Camera: camera}, "rule.fire", "info", "backend", "service", "object", "camera"},
		{&events.NotificationExternal{Timestamp: testTimestamp, Notifier: object}, "notification.external", "info", "backend", "info", "object", ""},
		{&events.PTZEvent{Guid: testGUID, Timestamp: testTimestamp, Telemetry: object, Camera: camera}, "ptz.moved", "info", "cam", "info", "object", "camera"},
		{&events.ReplicationStateEvent{Guid: testGUID, Timestamp: testTimestamp, Replica: object}, "replication.state", "info", "rec", "info", "object", ""},
		{&events.StateControlStateChangeEvent{Guid: testGUID, Timestamp: testTimestamp, ObjectId: object, ParentSource: camera}, "rec.started", "info", "rec", "info", "object", "camera"},
		{&events.StorageVolumeHealth{Guid: testGUID, Timestamp: testTimestamp, Archive: object}, "volume.error", "alarm", "rec", "error", "object", ""},
		{&events.TextEvent{Guid: testGUID, Timestamp: testTimestamp, TextSource: object, Links: []*events.TextEvent_Link{{Camera: camera}}}, "text", "info", "eventsrc", "info", "object", "camera"},
		{nil, "ntp", "info", "rec", "info", "", ""},
		{&events.UserLockedEvent{Guid: testGUID, Timestamp: testTimestamp, Username: "заблокированный"}, "user.locked", "info", "backend", "info", "", ""},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			ev := &events.Event{Body: timeSyncBody(), Localization: &events.Localization{Text: "Описание"}}
			if tc.body != nil {
				ev = wrapped(t, tc.body, "Описание")
			}
			ctx := ProjectCtx{Language: "ru", DeviceID: func(ap string) string { return "id:" + ap }}
			got, ok := Project(ev, ctx)
			if !ok || got.Kind != tc.kind || got.Category != tc.category || got.Source != tc.source || got.Level != tc.level ||
				got.Actor != "система" || got.Text != "Описание" || got.At != testAt || got.OccurredAt != testAt {
				t.Fatalf("проекция %#v, ok=%v", got, ok)
			}
			wantDevice := ctx.resolve(tc.object)
			if tc.kind == "motion" {
				wantDevice = ctx.resolve(tc.camera)
			}
			if got.DeviceID != wantDevice || got.AccessPoint != tc.object {
				t.Fatalf("объект %q %q, ожидался %q (%q)", got.DeviceID, got.AccessPoint, wantDevice, tc.object)
			}
			if want := ctx.resolve(tc.camera); got.CameraID != want || got.CameraAccessPoint != tc.camera {
				t.Fatalf("камера %q %q, ожидалась %q (%q)", got.CameraID, got.CameraAccessPoint, want, tc.camera)
			}
			if tc.kind != "ldap.sync" && tc.kind != "notification.external" && got.ID != testGUID {
				t.Fatalf("id = %q, ожидался GUID тела", got.ID)
			}
		})
	}
}

func TestIDFromBodyGUID(t *testing.T) {
	for i, phase := range []events.DetectorEvent_AlertState{
		events.DetectorEvent_BEGAN, events.DetectorEvent_ENDED, events.DetectorEvent_HAPPENED, events.DetectorEvent_SPECIFIED,
	} {
		guid := testGUID[:35] + string(rune('1'+i))
		item := wrapped(t, &events.DetectorEvent{Guid: guid, Timestamp: testTimestamp, State: phase, MultiPhaseId: testGUID}, "")
		for range 2 {
			got, ok := Project(item, ProjectCtx{})
			if !ok || got.ID != guid {
				t.Fatalf("фаза %v: id=%q, ok=%v, ожидался %q", phase, got.ID, ok, guid)
			}
		}
	}
}

func TestIDv5Deterministic(t *testing.T) {
	ldap := &events.LDAPSynchronizationStateChangedEvent{Timestamp: timestamppb.New(testAt), NodeInfo: &events.NodeRef{Name: "Node1"}}
	original := wrapped(t, ldap, "Первый текст")
	entry, ok := Project(original, ProjectCtx{})
	if !ok || len(entry.ID) != 36 || entry.ID[14] != '5' || !strings.ContainsRune("89ab", rune(entry.ID[19])) {
		t.Fatalf("UUIDv5 = %q, ok=%v", entry.ID, ok)
	}
	repeated, _ := Project(wrapped(t, ldap, "Перевод"), ProjectCtx{Language: "en"})
	if repeated.ID != entry.ID {
		t.Fatal("локализация изменила ключ")
	}
	for _, change := range []func(*events.LDAPSynchronizationStateChangedEvent){
		func(ev *events.LDAPSynchronizationStateChangedEvent) { ev.NodeInfo.Name = "Node2" },
		func(ev *events.LDAPSynchronizationStateChangedEvent) {
			ev.Timestamp = timestamppb.New(testAt.Add(time.Second))
		},
		func(ev *events.LDAPSynchronizationStateChangedEvent) {
			ev.LastSuccessfulSynchronization = timestamppb.New(testAt)
		},
	} {
		updated := proto.CloneOf(ldap)
		change(updated)
		edited, _ := Project(wrapped(t, updated, ""), ProjectCtx{})
		if entry.ID == edited.ID {
			t.Fatalf("изменение тела не изменило ключ %q", entry.ID)
		}
	}
	first, _ := Project(wrapped(t, &events.NotificationExternal{Guid: testGUID, Timestamp: testTimestamp, Message: "Первое"}, ""), ProjectCtx{})
	second, _ := Project(wrapped(t, &events.NotificationExternal{Guid: testGUID, Timestamp: testTimestamp, Message: "Второе"}, ""), ProjectCtx{})
	if first.ID == "" || first.ID == testGUID || second.ID == "" || second.ID == first.ID {
		t.Fatalf("ключи внешних сообщений %q, %q", first.ID, second.ID)
	}
}

func TestActorLoginOrSystem(t *testing.T) {
	for _, tc := range []struct {
		body  proto.Message
		actor string
	}{
		{&events.AuditEvent{Guid: testGUID, Timestamp: testTimestamp, User: &events.AuditEvent_UserInfo{Name: "operator", FriendlyName: "Оператор"}}, "operator"},
		{&events.AuditEvent{Guid: testGUID, Timestamp: testTimestamp}, "система"},
		{&events.Alert{Guid: testGUID, Timestamp: testTimestamp, Initiator: "operator", InitiatorType: events.Alert_AIT_USER}, "operator"},
		{&events.Alert{Guid: testGUID, Timestamp: testTimestamp, Initiator: testGUID, InitiatorType: events.Alert_AIT_MACRO}, "система"},
		{&events.AlertState{Guid: testGUID, Timestamp: testTimestamp, Reviewer: "operator", ReviewerType: events.AlertState_RT_USER}, "operator"},
		{&events.PTZEvent{Guid: testGUID, Timestamp: testTimestamp, SubjectName: "operator", SubjectType: events.PTZEvent_ST_USER}, "operator"},
		{&export.ExportEvent{Guid: testGUID, Timestamp: testTimestamp, UserName: "operator"}, "operator"},
		{&events.MacroEvent{Guid: testGUID, Timestamp: testTimestamp, InitiatorType: events.MacroEvent_MIT_MANUAL, Value: &events.MacroEvent_InitiatorName{InitiatorName: "operator"}}, "operator"},
		{&events.MacroEvent{Guid: testGUID, Timestamp: testTimestamp, Value: &events.MacroEvent_InitiatorName{InitiatorName: "источник"}}, "система"},
		{&events.CameraArmStateEvent{Guid: testGUID, Timestamp: testTimestamp, Initiator: "идентификатор", State: events.CameraArmStateEvent_CS_ArmPrivate}, "система"},
	} {
		got, ok := Project(wrapped(t, tc.body, ""), ProjectCtx{})
		if !ok || got.Actor != tc.actor {
			t.Fatalf("%T: actor=%q, ожидался %q", tc.body, got.Actor, tc.actor)
		}
	}
}

func TestHiddenValueMasked(t *testing.T) {
	ev := wrapped(t, &events.AuditEvent{
		Guid: testGUID, Timestamp: testTimestamp, IpAddress: "192.0.2.42",
		Params: []*events.AuditEvent_Parameter{
			{Group: "hidden_value", Value: "hidden-test"},
			{Group: "hidden_value", Value: "hidden-test-long"},
			{Group: "hidden_value"},
			{Name: "raw-param", Value: "raw-test"},
		},
	}, "Новое значение: hidden-test-long (прежде hidden-test)")
	out, ok := Project(ev, ProjectCtx{})
	if !ok || out.Text != "Новое значение: ***** (прежде *****)" || out.Fields == nil || out.Fields.IP != "192.0.2.42" {
		t.Fatal("маска или адрес аудита потеряны")
	}
	jsonData, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"hidden-test", "raw-param", "raw-test", "params", "AccessPoint"} {
		if strings.Contains(string(jsonData), forbidden) {
			t.Fatalf("ответ содержит %q", forbidden)
		}
	}
}

func TestLevelBySeverity(t *testing.T) {
	for _, tc := range []struct {
		severity    events.AlertState_ESeverity
		kind, level string
	}{
		{events.AlertState_SV_UNCLASSIFIED, "alarm.closed", "info"},
		{events.AlertState_SV_FALSE, "alarm.false", "info"},
		{events.AlertState_SV_NOTICE, "alarm.closed", "info"},
		{events.AlertState_SV_WARNING, "alarm.suspicious", "error"},
		{events.AlertState_SV_ALARM, "alarm.confirmed", "alarm"},
		{99, "alarm.closed", "info"},
	} {
		state := &events.AlertState{Guid: testGUID, Timestamp: testTimestamp, State: events.AlertState_ST_CLOSED, Severity: tc.severity}
		entry, ok := Project(wrapped(t, state, ""), ProjectCtx{})
		if !ok || entry.Kind != tc.kind || entry.Level != tc.level {
			t.Fatalf("%v: kind=%q, level=%q", tc.severity, entry.Kind, entry.Level)
		}
	}
	for severity, want := range map[string]string{"alarm": "alarm", "critical": "alarm", "error": "error", "warning": "error", "notice": "info", "new": "info"} {
		if got := levelBySeverity(severity); got != want {
			t.Fatalf("%q: level=%q, ожидался %q", severity, got, want)
		}
	}
}

func TestOrderAtThenID(t *testing.T) {
	newer := Entry{At: testAt.Add(time.Microsecond), ID: "a"}
	first := Entry{At: testAt, ID: "b"}
	second := Entry{At: testAt.In(time.FixedZone("UTC+5", 5*3600)), ID: "a"}
	if !Less(newer, first) || !Less(first, second) || Less(second, first) || Less(first, newer) || Less(first, first) {
		t.Fatal("порядок должен идти по убыванию времени, затем ID")
	}
}

func TestProjectRejectsInvalidEvent(t *testing.T) {
	for _, ev := range []*events.Event{
		nil, {}, wrapped(t, &events.HostStatus{}, ""), wrapped(t, &events.DetectorEvent{Guid: testGUID, Timestamp: "ошибка"}, ""),
		wrapped(t, &events.DetectorEvent{Timestamp: testTimestamp}, ""), wrapped(t, &events.LDAPSynchronizationStateChangedEvent{}, ""),
		{Body: &anypb.Any{TypeUrl: "type.googleapis.com/axxonsoft.bl.events.AuditEvent", Value: []byte{255}}},
		{Body: &anypb.Any{TypeUrl: timeSyncBody().TypeUrl, Value: []byte{255}}},
	} {
		if entry, ok := Project(ev, ProjectCtx{}); ok || !reflect.DeepEqual(entry, Entry{}) {
			t.Errorf("проекция приняла неподдерживаемую или повреждённую запись")
		}
	}
}

func TestProjectStateVariants(t *testing.T) {
	for _, tc := range []struct {
		body                  proto.Message
		kind, category, level string
	}{
		{&events.ArchiveReplicationProgressEvent{State: events.ArchiveReplicationProgressEvent_BSP_FINISHED}, "replication.done", "info", "info"},
		{&events.ArchiveReplicationProgressEvent{State: events.ArchiveReplicationProgressEvent_BSP_TIMEOUT_ERROR}, "replication.failed", "alarm", "error"},
		{&events.ArchiveReplicationProgressEvent{State: events.ArchiveReplicationProgressEvent_BSP_NO_DATA}, "replication.failed", "alarm", "error"},
		{&events.ArchiveReplicationProgressEvent{State: 99}, "replication.state", "info", "info"},
		{&events.AuditEvent{Operation: events.AuditEvent_AE_USER_LOGIN}, "login", "audit", "audit"},
		{&events.AuditEvent{Operation: events.AuditEvent_AE_USER_LOGOUT}, "logout", "audit", "audit"},
		{&events.AuditEvent{Operation: events.AuditEvent_AE_USER_LOGIN_FAILED}, "login.fail", "audit", "audit"},
		{&events.AuditEvent{Operation: events.AuditEvent_AE_JOURNAL_EXPORT}, "jexport", "audit", "audit"},
		{&events.CameraArmStateEvent{State: events.CameraArmStateEvent_CS_Arm}, "arm.on", "info", "info"},
		{&events.CameraArmStateEvent{State: events.CameraArmStateEvent_CS_ArmPrivate}, "arm.private", "info", "info"},
		{&events.CameraArmStateEvent{State: 99}, "arm.state", "info", "info"},
		{&export.ExportEvent{State: &export.State{State: export.EState_S_COMPLETED, Result: &export.Result{}}}, "export.failed", "alarm", "error"},
		{&export.ExportEvent{State: &export.State{State: export.EState_S_COMPLETED, Result: &export.Result{Succeeded: true}}}, "export", "info", "info"},
		{&events.IntegrityEvent{State: events.IntegrityEvent_SI_TRUSTED}, "integrity.state", "info", "info"},
		{&events.IpDeviceStateChangedEvent{State: events.IpDeviceStateChangedEvent_IPDS_SIGNAL_RESTORED}, "device.restored", "info", "info"},
		{&events.IpDeviceStateChangedEvent{State: events.IpDeviceStateChangedEvent_IPDS_AUTHORIZATION_FAILED}, "device.auth", "alarm", "error"},
		{&events.IpDeviceStateChangedEvent{State: events.IpDeviceStateChangedEvent_IPDS_REBOOTED}, "device.state", "info", "info"},
		{&events.MacroEvent{Phase: events.MacroEvent_AEP_COMPLETED}, "rule.finished", "info", "info"},
		{&events.MacroEvent{Phase: events.MacroEvent_AEP_INTERRUPTED}, "rule.failed", "alarm", "error"},
		{&events.MacroEvent{Phase: 99}, "rule.state", "info", "info"},
		{&events.PTZEvent{Reason: events.PTZEvent_PER_MANUAL_CONTROL}, "ptz.manual", "info", "info"},
		{&events.PTZEvent{Reason: events.PTZEvent_PER_CANNOT_ENTER_PRESET}, "ptz.failed", "alarm", "error"},
		{&events.PTZEvent{Reason: 99}, "ptz.state", "info", "info"},
		{&events.StateControlStateChangeEvent{NewState: events.StateControlStateChangeEvent_OFF}, "rec.stopped", "info", "info"},
		{&events.StateControlStateChangeEvent{NewState: 99}, "rec.state", "info", "info"},
		{&events.StateControlStateChangeEvent{Media: events.StateControlStateChangeEvent_Relay}, "relay.state", "info", "info"},
		{&events.StateControlStateChangeEvent{Media: events.StateControlStateChangeEvent_VoiceNotifier}, "notifier.state", "info", "info"},
		{&events.StateControlStateChangeEvent{Media: 99}, "media.state", "info", "info"},
		{&events.StorageVolumeHealth{State: events.StorageVolumeHealth_RESTORED}, "volume.ok", "info", "info"},
		{&events.StorageVolumeHealth{State: events.StorageVolumeHealth_MAINTENANCE}, "volume.state", "info", "info"},
	} {
		msg := tc.body.ProtoReflect()
		fields := msg.Descriptor().Fields()
		msg.Set(fields.ByName("guid"), protoreflect.ValueOfString(testGUID))
		msg.Set(fields.ByName("timestamp"), protoreflect.ValueOfString(testAt.Format(time.RFC3339Nano)))
		got, ok := Project(wrapped(t, tc.body, ""), ProjectCtx{})
		if !ok || got.Kind != tc.kind || got.Category != tc.category || got.Level != tc.level || got.Text == "" || got.At != testAt {
			t.Errorf("%T → %#v (%v), ожидалось %s/%s/%s", tc.body, got, ok, tc.kind, tc.category, tc.level)
		}
	}
}

func TestProjectDetectorCodes(t *testing.T) {
	for eventType, kind := range map[string]string{
		"motion": "motion", "oneLine": "linecross", "lostObject": "abandoned",
		"lotsObjects": "crowd", "TamperingDetected": "tamper", "faceAppeared": "face.detected",
		"plateRecognized": "plate.recognized", "unknown": "other",
	} {
		event := &events.DetectorEvent{
			Guid: testGUID, Timestamp: testTimestamp, State: events.DetectorEvent_HAPPENED,
			EventType: eventType, DetectorDeprecated: "detector", OriginDeprecated: "camera",
		}
		got, ok := Project(wrapped(t, event, ""), ProjectCtx{})
		if !ok || got.Kind != kind || got.Level != "info" || got.AccessPoint != "detector" || got.CameraAccessPoint != "camera" {
			t.Errorf("%q → %#v (%v)", eventType, got, ok)
		}
	}
}

func TestProjectObjectCameraAndLegacyReferences(t *testing.T) {
	camera := &events.ComponentRef{AccessPoint: "camera", Group: "camera"}
	for _, tc := range []struct {
		body           proto.Message
		object, camera string
	}{
		{&events.ACFAEvent{Guid: testGUID, Timestamp: testTimestamp, Uid: "door"}, "door", ""},
		{&events.AuditEvent{Guid: testGUID, Timestamp: testTimestamp, Components: []*events.ComponentRef{camera}}, "camera", "camera"},
		{&events.AuditEvent{Guid: testGUID, Timestamp: testTimestamp, Macro: &events.MacroRef{Guid: "macro"}}, "macro", ""},
		{&events.IpDeviceStateChangedEvent{Guid: testGUID, Timestamp: testTimestamp, ObjectIdDeprecated: "old"}, "old", ""},
		{&events.TextEvent{Guid: testGUID, Timestamp: testTimestamp, LinkedCameras: []*events.ComponentRef{camera}}, "", "camera"},
		{&events.TextEvent{Guid: testGUID, Timestamp: testTimestamp, Links: []*events.TextEvent_Link{{AccessPoint: "camera"}}}, "", "camera"},
		{&events.TextEvent{Guid: testGUID, Timestamp: testTimestamp, Links: []*events.TextEvent_Link{{Camera: camera}, {Camera: camera}}}, "", ""},
		{&export.ExportEvent{Guid: testGUID, Timestamp: testTimestamp, Session: &export.Session{Options: &export.Options{
			Mode: &export.Options_Archive{Archive: &export.ArchiveMode{Sources: []*export.ArchiveMode_Source{{Origin: "camera"}}}},
		}}}, "", "camera"},
		{&export.ExportEvent{Guid: testGUID, Timestamp: testTimestamp, Session: &export.Session{Options: &export.Options{
			Mode: &export.Options_Live{Live: &export.LiveMode{Sources: []*export.LiveMode_Source{{Origin: "camera"}, {Origin: "another"}}}},
		}}}, "", ""},
	} {
		// Если объекта нет в снимке, AP всё равно нужен читателю для проверки прав.
		got, ok := Project(wrapped(t, tc.body, ""), ProjectCtx{DeviceID: func(string) string { return "" }})
		if !ok || got.AccessPoint != tc.object || got.CameraAccessPoint != tc.camera || got.DeviceID != "" || got.CameraID != "" {
			t.Errorf("%T → %#v (%v), ожидались AP %q и %q", tc.body, got, ok, tc.object, tc.camera)
		}
	}
}

func TestProjectUsesBodyTypeAndFallbackLanguage(t *testing.T) {
	event := wrapped(t, &events.NotificationExternal{Timestamp: testTimestamp}, "")
	event.EventType = events.EEventType_ET_StorageVolumeHealth
	russian, ok := Project(event, ProjectCtx{Language: "ru-RU"})
	english, alsoOK := Project(event, ProjectCtx{Language: "en-US"})
	if !ok || !alsoOK || russian.Kind != "notification.external" || russian.Text != "Внешнее уведомление" ||
		english.Text != "notification.external" || russian.ID != english.ID {
		t.Fatalf("телу уведомления соответствуют %#v и %#v", russian, english)
	}
}

func TestDetectorCameraKindsUseCameraDeviceID(t *testing.T) {
	const (
		detectorAP = "motion-detector"
		cameraAP   = "video-channel"
	)
	ctx := ProjectCtx{DeviceID: func(ap string) string { return "id:" + ap }}
	body := &events.DetectorEvent{
		Guid: testGUID, Timestamp: testTimestamp, DetectorDeprecated: detectorAP,
		OriginDeprecated: cameraAP, EventType: "MotionDetected",
	}
	entry, ok := Project(wrapped(t, body, ""), ctx)
	if !ok || entry.DeviceID != "id:"+cameraAP || entry.CameraID != "id:"+cameraAP ||
		entry.AccessPoint != detectorAP || entry.CameraAccessPoint != cameraAP {
		t.Fatalf("событие движения камеры = %+v", entry)
	}

	body.EventType = "vendor-specific"
	body.OriginDeprecated = detectorAP
	entry, ok = Project(wrapped(t, body, ""), ctx)
	if !ok || entry.Kind != "det.triggered" || entry.DeviceID != "id:"+detectorAP {
		t.Fatalf("событие самого детектора = %+v", entry)
	}
}
