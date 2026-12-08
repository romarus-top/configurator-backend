package fakengp

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1728-1747 — событие пакета несёт имя, узел, действие и etag.
// NGP: ../ngp.axxon/CIS/InfraServer/ConfigSnapshot.cpp:101-104,460-468 — удаление сохраняет прежнюю ревизию пакета.
func newConfigChangedEvent(name, node string, action eventspb.ConfigChangedEvent_ChangeAction, etag string) *eventspb.Event {
	packetType := ""
	for _, candidate := range []string{"DeviceIpint", "MultimediaStorage", "AVDetector"} {
		if strings.Contains(name, "/"+candidate+".") {
			packetType = candidate
			break
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1728-1747 — тип пакета входит в ConfigChangedEvent.
	// NGP: ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:786-799 — subjects: имя пакета, тип и короткое имя узла (М1-4).
	return packEvent(eventspb.EEventType_ET_ConfigChangedEvent, &eventspb.ConfigChangedEvent{
		Name: name, NodeName: node, Type: packetType, Action: action, Etag: etag,
	}, name, packetType, node)
}

// newConfigChangedPair — пара событий одной фиксации пакета, как на стенде: сначала с etag до правки,
// затем с новым через 2–4 мс (Е1-4, docs/dev-notes/работа/stand_e1_write.out.txt:9-10, :72-73).
// ADDED и REMOVED остаются одиночными: пар для них стенд не показал.
func newConfigChangedPair(name, node, before, after string) []*eventspb.Event {
	return []*eventspb.Event{
		newConfigChangedEvent(name, node, eventspb.ConfigChangedEvent_CHANGED, before),
		newConfigChangedEvent(name, node, eventspb.ConfigChangedEvent_CHANGED, after),
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/TopologyProvider.cpp:176-198 — событие топологии называет точку доступа без etag.
func newCameraChangedEvent(id string, action eventspb.CameraChangedEvent_ChangeAction) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_CameraChangedEvent, &eventspb.CameraChangedEvent{Id: id, Action: action}, id)
}

// NGP: ../ngp.axxon/BL/NativeBL/ComponentModel.h:1330-1374 — потоки и детекторы дают ComponentChangedEvent.
func newComponentChangedEvent(id string, action eventspb.ComponentChangedEvent_ChangeAction) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_ComponentChangedEvent, &eventspb.ComponentChangedEvent{Id: id, Action: action}, id)
}

// NGP: ../ngp.axxon/BL/NativeBL/TopologyProvider.cpp:267-287 — хранилище даёт ArchiveChangedEvent.
func newArchiveChangedEvent(id string, action eventspb.ArchiveChangedEvent_ChangeAction) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_ArchiveChangedEvent, &eventspb.ArchiveChangedEvent{Id: id, Action: action}, id)
}

// NGP: ../ngp.axxon/BL/NativeBL/GroupsProvider.cpp:105-123 — папка является общим пакетом groups/Group.<uuid>.
// etag есть у всех действий, у REMOVED — прежняя ревизия (EventTransform.cpp:1773-1775;
// стенд — docs/dev-notes/работа/stand_m1_events.out.txt:59-62).
func newSharedConfigChangedEvent(name string, action eventspb.SharedConfigChangedEvent_ChangeAction, etag string) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_SharedConfigChangedEvent, &eventspb.SharedConfigChangedEvent{
		Name: name, Action: action, Etag: etag,
	}, name)
}

// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:2371-2376 — событие состава содержит только group_id.
func newGroupMembershipChangedEvent(groupID string) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_GroupMembershipChangedEvent, &eventspb.GroupMembershipChangedEvent{GroupId: groupID}, groupID)
}

// NGP: ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:565-590,1818-1839 и EventTypeTraits.h:398-410 —
// создание отметки публикует тип 74 с id отметки в теле и subject.
func newBookmarkChangedEvent(id string, action eventspb.BookmarkChangedEvent_ChangeAction) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_BookmarkChangedEvent, &eventspb.BookmarkChangedEvent{Id: id, Action: action}, id)
}

// NGP: ../ngp.axxon/BL/NativeBL/NodeStatesWatchdog.cpp:501-547 — локальный watchdog сообщает состояние любого узла домена.
func newHostStatusChangedEvent(node, displayName, domain string, state eventspb.HostStatus_EHostState) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_HostStatusChangedEvent, &eventspb.HostStatus{
		NodeName: node, NodeDisplayName: displayName, Domain: domain, Status: state,
	}, node)
}

// NGP: ../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:24-65 — состояние связи содержит точку доступа, узел и is_activated.
func newObjectActivatedEvent(id, node string, activated bool) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_ObjectActivatedEvent, &eventspb.ObjectActivatedEvent{
		IsActivated: activated,
		ObjectIdExt: &eventspb.ComponentRef{AccessPoint: id},
		NodeInfo:    &eventspb.NodeRef{Name: node},
	}, id)
}

// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:624-672 — обновление ограничений
// преобразуется в LicenseServiceEvent.restrictions_updated с локальным узлом.
func newLicenseRestrictionsUpdatedEvent(node, displayName string) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_LicenseServiceEvent, &eventspb.LicenseServiceEvent{
		Reporter: &eventspb.LicenseServiceEvent_LocalHost{LocalHost: &eventspb.NodeRef{Name: node, FriendlyName: displayName}},
		Value:    &eventspb.LicenseServiceEvent_RestrictionsUpdated_{RestrictionsUpdated: &eventspb.LicenseServiceEvent_RestrictionsUpdated{}},
	}, node)
}

// NGP: ../ngp.axxon/BL/NativeBL/MacrosHolder.cpp:30-40 и EventTypeTraits.h:897-909 —
// MacroConfigEvent содержит UUID, действие и ревизию общего пакета; subject — UUID макроса.
func newMacroConfigEvent(id string, incident logicpb.MacroConfigEvent_EventCase, etag string) *eventspb.Event {
	return packEvent(eventspb.EEventType_ET_MacroConfigEvent, &logicpb.MacroConfigEvent{
		Macro: id, Incident: incident, Etag: etag,
	}, id)
}

func packEvent(eventType eventspb.EEventType, body proto.Message, subjects ...string) *eventspb.Event {
	packed, err := anypb.New(body)
	if err != nil {
		panic(fmt.Sprintf("fakengp: не удалось упаковать событие %v: %v", eventType, err))
	}
	return &eventspb.Event{
		EventType: eventType,
		EventName: string(body.ProtoReflect().Descriptor().FullName()),
		Body:      packed,
		Subjects:  subjects,
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:52-63 и Events.cpp:371-405 —
// тег кэша состоит из точки доступа, имени типа и числового типа gRPC-события.
func objectActivatedCacheTag(id string) string {
	return fmt.Sprintf("%s_ET_ObjectActivatedEvent_%d", id, eventspb.EEventType_ET_ObjectActivatedEvent)
}
