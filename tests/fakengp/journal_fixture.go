package fakengp

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
	"google.golang.org/protobuf/types/known/anypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

type fixtureJournalEntry struct {
	ID         string `json:"id"`
	At         string `json:"at"`
	OccurredAt string `json:"occurredAt"`
	DeviceID   string `json:"deviceId"`
	Actor      string `json:"actor"`
	Text       string `json:"text"`
	Fields     struct {
		IP string `json:"ip"`
	} `json:"fields"`
}

func (st *Store) seedJournal(rows []fixtureJournalEntry, shift time.Duration) error {
	for _, row := range rows {
		at, ok := parseTextEventTime(row.At)
		if row.OccurredAt != "" {
			at, ok = parseTextEventTime(row.OccurredAt)
		}
		if !ok || row.ID == "" {
			return fmt.Errorf("запись journal %q: нужны id и время события", row.ID)
		}
		at = at.Add(shift).UTC().Truncate(time.Microsecond)
		node := st.fixtureJournalNode(journalOfficeNode)
		var cameraRef *eventspb.ComponentRef
		var subjects []string
		for _, camera := range st.Cameras {
			if camera.UID == row.DeviceID && camera.NodeUID != "" {
				node = st.fixtureJournalNode(camera.NodeUID)
				cameraRef = &eventspb.ComponentRef{AccessPoint: camera.VideoAP, FriendlyName: camera.Name}
				subjects = append(subjects, camera.VideoAP)
				break
			}
		}
		if node == nil {
			continue
		}
		body, typ, node := st.fixtureJournalBody(row, cameraRef, node)
		switch body := body.(type) {
		case *eventspb.DetectorEvent:
			if ap := body.GetDetectorExt().GetAccessPoint(); ap != "" {
				subjects = append(subjects, ap)
			}
		case *eventspb.StorageVolumeHealth:
			if ap := body.GetArchive().GetAccessPoint(); ap != "" {
				subjects = append(subjects, ap)
			}
		case *mmexport.ExportEvent:
			subjects = append(subjects, body.GetSession().GetId())
		}
		// NGP: ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:168-178, :661-682 —
		// имя узла входит в subjects аудита и синхронизации времени.
		if typ == eventspb.EEventType_ET_Audit || typ == eventspb.EEventType_ET_TimeSyncEvent {
			subjects = append(subjects, node.GetName())
		} else if len(subjects) == 0 {
			subjects = append(subjects, "hosts/"+node.GetName())
		}
		setJournalString(body, "guid", row.ID)
		setJournalString(body, "timestamp", at.Format(journalTimeLayout))
		packed := new(anypb.Any)
		// Динамическое тело TimeSyncEvent должно давать те же байты после каждого сброса.
		if err := anypb.MarshalFrom(packed, body, proto.MarshalOptions{Deterministic: true}); err != nil {
			return fmt.Errorf("запись journal %q: %w", row.ID, err)
		}
		event := &eventspb.Event{
			EventType: typ, EventName: string(body.ProtoReflect().Descriptor().FullName()),
			Body: packed, Subjects: subjects, Localization: &eventspb.Localization{Text: row.Text},
		}
		st.journal = append(st.journal, makeJournalRecord(node.GetName(), at, event, body))
	}
	return nil
}

const (
	journalOfficeNode   = "20000001-0000-4000-8000-000000000000"
	journalWorkshopNode = "20000004-0000-4000-8000-000000000000"
)

func (st *Store) fixtureJournalNode(id string) *eventspb.NodeRef {
	var first *eventspb.NodeRef
	for _, unit := range st.Units {
		if unit.Kind != "server" || unit.Props["allocated"] != true {
			continue
		}
		node := &eventspb.NodeRef{Name: unit.UID, FriendlyName: unit.Name}
		if unit.UID == id {
			return node
		}
		if first == nil {
			first = node
		}
	}
	return first
}

// В-165 и docs/dev-notes/ngp-ответы-4.md:289-306 задают типы исходных 18 записей
// и ближайшие тела для синтетических событий без нативной пары.
func (st *Store) fixtureJournalBody(row fixtureJournalEntry, camera *eventspb.ComponentRef, node *eventspb.NodeRef) (proto.Message, eventspb.EEventType, *eventspb.NodeRef) {
	audit := &eventspb.AuditEvent{
		NodeInfo: node, User: &eventspb.AuditEvent_UserInfo{Name: row.Actor}, IpAddress: row.Fields.IP,
	}
	// Детектор набора распознаём по deviceId, а не по номеру записи. Событие без исходного канала
	// NGP отдаёт с AP детектора в обоих полях: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:735-757.
	for _, d := range st.Detectors {
		if d.UID != row.DeviceID {
			continue
		}
		node = st.fixtureJournalNode(d.NodeUID)
		ref := &eventspb.ComponentRef{AccessPoint: detectorAccessPoint(d), FriendlyName: d.Name}
		return &eventspb.DetectorEvent{
			State: eventspb.DetectorEvent_HAPPENED, EventType: "plateRecognized",
			OriginExt: ref, DetectorExt: ref, NodeInfo: node,
		}, eventspb.EEventType_ET_DetectorEvent, node
	}
	id, _, _ := strings.Cut(row.ID, "-")
	switch id {
	case "c0000004":
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1251-1266, :1297-1300.
		audit.Operation = eventspb.AuditEvent_AE_ARCHIVE_SETUP
		if archive, ok := st.byUID["50000001-0000-4000-8000-000000000000"]; ok {
			audit.Params = []*eventspb.AuditEvent_Parameter{{Name: "archive", Value: archive.Name}}
		}
	case "c0000005", "c0000011", "c0000017":
		state, kind, detectorKind := eventspb.DetectorEvent_BEGAN, "motion", "motion"
		switch id {
		case "c0000011":
			kind, detectorKind = "oneLine", "linecross"
		case "c0000017":
			state, kind, detectorKind = eventspb.DetectorEvent_HAPPENED, "lostObject", "abandoned"
		}
		// NGP: ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:36-50 — AP камеры и детектора.
		detector := &eventspb.DetectorEvent{State: state, EventType: kind, OriginExt: camera}
		for _, d := range st.Detectors {
			if d.CameraRef == camera.GetAccessPoint() && d.Props["detectorKind"] == detectorKind {
				detector.DetectorExt = &eventspb.ComponentRef{AccessPoint: detectorAccessPoint(d), FriendlyName: d.Name}
				break
			}
		}
		return detector, eventspb.EEventType_ET_DetectorEvent, node
	case "c0000006":
		// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1267-1276.
		node = st.fixtureJournalNode(journalWorkshopNode)
		body := journalTimeSync.New().Interface()
		setJournalString(body, "node_name", node.GetName())
		return body, eventspb.EEventType_ET_TimeSyncEvent, node
	case "c0000007":
		// NGP: ../ngp.axxon/BL/NativeBL/audit/src/AuditController.cpp:78-85.
		audit.Operation = eventspb.AuditEvent_AE_USER_ADD
		audit.Params = []*eventspb.AuditEvent_Parameter{{Name: "obj_user", Value: "guard13"}}
	case "c0000008", "c0000012", "c0000014":
		// Синтетические строки В-165. Отказ КПП хранится на наблюдающем узле.
		state := eventspb.IpDeviceStateChangedEvent_IPDS_DISCONNECTED
		switch id {
		case "c0000012":
			state = eventspb.IpDeviceStateChangedEvent_IPDS_REBOOTED
		case "c0000014":
			state = eventspb.IpDeviceStateChangedEvent_IPDS_IPINT_INTERNAL_FAILURE
		}
		return &eventspb.IpDeviceStateChangedEvent{State: state, ObjectIdExt: camera, NodeInfo: node}, eventspb.EEventType_ET_IpDeviceStateChangedEvent, node
	case "c0000009":
		// NGP: ../ngp.axxon/BL/NativeBL/ExportService.cpp:1567-1581.
		return &mmexport.ExportEvent{
			Session: &mmexport.Session{Id: "hosts/" + node.GetName() + "/" + row.ID},
			State:   &mmexport.State{State: mmexport.EState_S_COMPLETED, Result: &mmexport.Result{Succeeded: true}},
		}, eventspb.EEventType_ET_ExportEvent, node
	case "c0000010":
		// NGP: ../ngp.axxon/BL/NativeBL/audit/src/AuditController.cpp:141-151.
		audit.Operation = eventspb.AuditEvent_AE_ROLE_SETUP
		audit.Params = []*eventspb.AuditEvent_Parameter{{Name: "obj_role", Value: "Оператор"}}
	case "c0000015", "c0000024":
		// Синтетические строки В-165. Тело не кодирует заполнение.
		archiveID, volumeID := "50000001-0000-4000-8000-000000000000", "60000001-0000-4000-8000-000000000000"
		if id == "c0000015" {
			archiveID, volumeID = "50000009-0000-4000-8000-000000000000", "60000022-0000-4000-8000-000000000000"
		}
		body := &eventspb.StorageVolumeHealth{NodeInfo: node, State: eventspb.StorageVolumeHealth_UNKNOWN}
		if archive, ok := st.byUID[archiveID]; ok {
			body.Archive = &eventspb.ComponentRef{AccessPoint: archive.UID, FriendlyName: archive.Name}
		}
		if volume, ok := st.byUID[volumeID]; ok {
			body.VolumeId = volume.UID
		}
		return body, eventspb.EEventType_ET_StorageVolumeHealth, node
	case "c0000016":
		// NGP: ../ngp.axxon/BL/NativeBL/audit/src/AuditController.cpp:259-264.
		audit.Operation = eventspb.AuditEvent_AE_MACRO_REMOVE
		audit.Macro = &eventspb.MacroRef{FriendlyName: "Тест"}
	case "c0000018":
		// В-165: операция аудита без нативного кода создания резервной копии.
	case "c0000019":
		// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:2704-2726 —
		// скрытый параметр получает группу hidden_value.
		audit.Operation = eventspb.AuditEvent_AE_USER_SETUP
		audit.Params = []*eventspb.AuditEvent_Parameter{
			{Name: "obj_user", Value: "ivan"}, {Name: "setting", Value: "UsersConfig_UserPassword"},
			{Group: "hidden_value", Name: "value", Value: "fixture-redacted-value"},
		}
	case "c0000020":
		// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:2876-2945.
		body := &eventspb.ACFAEvent{
			NodeInfo: node, Phase: eventspb.ACFAEvent_MOMENTARY, LocalizedString: row.Text,
			ObjectId: &eventspb.ComponentRef{FriendlyName: "Дверь склада"},
			Data:     &eventspb.ACFAEvent_Event_{Event: &eventspb.ACFAEvent_Event{Id: "open", Name: "Открытие"}},
		}
		return body, eventspb.EEventType_ET_ACFAEvent, node
	case "c0000022":
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1261-1314.
		audit.Operation = eventspb.AuditEvent_AE_ARCHIVE_BINDING_SETUP
		if camera != nil {
			audit.Components = []*eventspb.ComponentRef{camera}
		}
	}
	return audit, eventspb.EEventType_ET_Audit, node
}

func setJournalString(body proto.Message, name protoreflect.Name, value string) {
	message := body.ProtoReflect()
	if field := message.Descriptor().Fields().ByName(name); field != nil && field.Kind() == protoreflect.StringKind && !field.IsList() {
		message.Set(field, protoreflect.ValueOfString(value))
	}
}

var (
	journalTimeSync         = newTimeSyncMessageType()
	journalMessageTypes     = journalTypes{protoregistry.GlobalTypes}
	journalUnmarshalOptions = proto.UnmarshalOptions{Resolver: journalMessageTypes}
)

type journalTypes struct{ *protoregistry.Types }

func (r journalTypes) FindMessageByName(name protoreflect.FullName) (protoreflect.MessageType, error) {
	if name == journalTimeSync.Descriptor().FullName() {
		return journalTimeSync, nil
	}
	return r.Types.FindMessageByName(name)
}

func (r journalTypes) FindMessageByURL(url string) (protoreflect.MessageType, error) {
	return r.FindMessageByName(protoreflect.FullName(url[strings.LastIndexByte(url, '/')+1:]))
}

// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.Internal.proto:58-64.
// В закреплённой генерации есть код события, а тело описано только во внутреннем proto NGP.
func newTimeSyncMessageType() protoreflect.MessageType {
	field := func(name string, number int32, kind descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{Name: proto.String(name), Number: proto.Int32(number), Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: kind.Enum()}
	}
	const str = descriptorpb.FieldDescriptorProto_TYPE_STRING
	ntp := field("ntp", 2, descriptorpb.FieldDescriptorProto_TYPE_MESSAGE)
	ntp.TypeName = proto.String(string((&tzpb.NTP{}).ProtoReflect().Descriptor().FullName()))
	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name: proto.String("axxonsoft/bl/events/Events.Internal.proto"), Package: proto.String("axxonsoft.bl.events"), Syntax: proto.String("proto3"),
		Dependency: []string{tzpb.File_axxonsoft_bl_tz_TimeZonesManager_proto.Path()},
		MessageType: []*descriptorpb.DescriptorProto{{
			Name:  proto.String("TimeSyncEvent"),
			Field: []*descriptorpb.FieldDescriptorProto{field("guid", 1, str), ntp, field("timestamp", 3, str), field("node_name", 4, str)},
		}},
	}, protoregistry.GlobalFiles)
	if err != nil {
		panic(err)
	}
	return dynamicpb.NewMessageType(file.Messages().Get(0))
}
