package fakengp

import (
	"slices"
	"testing"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func TestEventBuilders(t *testing.T) {
	tests := []struct {
		name           string
		event          *eventspb.Event
		eventType      eventspb.EEventType
		subject        string
		packetName     string
		etag           string
		configAction   eventspb.ConfigChangedEvent_ChangeAction
		topologyID     string
		topologyAction string
	}{
		{
			name: "camera config", event: newConfigChangedEvent("hosts/n1/DeviceIpint.1", "n1", eventspb.ConfigChangedEvent_CHANGED, "e1"),
			eventType: eventspb.EEventType_ET_ConfigChangedEvent, subject: "hosts/n1/DeviceIpint.1", packetName: "hosts/n1/DeviceIpint.1", etag: "e1", configAction: eventspb.ConfigChangedEvent_CHANGED,
		},
		{
			name: "camera removed config keeps previous etag", event: newConfigChangedEvent("hosts/n1/DeviceIpint.1", "n1", eventspb.ConfigChangedEvent_REMOVED, "previous"),
			eventType: eventspb.EEventType_ET_ConfigChangedEvent, subject: "hosts/n1/DeviceIpint.1", packetName: "hosts/n1/DeviceIpint.1", etag: "previous", configAction: eventspb.ConfigChangedEvent_REMOVED,
		},
		{
			name: "camera topology", event: newCameraChangedEvent("camera-ap", eventspb.CameraChangedEvent_CHANGED),
			eventType: eventspb.EEventType_ET_CameraChangedEvent, subject: "camera-ap", topologyID: "camera-ap", topologyAction: "CHANGED",
		},
		{
			name: "stream topology", event: newComponentChangedEvent("stream-ap", eventspb.ComponentChangedEvent_REMOVED),
			eventType: eventspb.EEventType_ET_ComponentChangedEvent, subject: "stream-ap", topologyID: "stream-ap", topologyAction: "REMOVED",
		},
		{
			name: "archive topology", event: newArchiveChangedEvent("archive-ap", eventspb.ArchiveChangedEvent_ADDED),
			eventType: eventspb.EEventType_ET_ArchiveChangedEvent, subject: "archive-ap", topologyID: "archive-ap", topologyAction: "ADDED",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if tc.event.GetEventType() != tc.eventType {
				t.Fatalf("тип = %v, want %v", tc.event.GetEventType(), tc.eventType)
			}
			want := []string{tc.subject}
			if tc.eventType == eventspb.EEventType_ET_ConfigChangedEvent {
				// М1-4: имя пакета, тип и короткое имя узла (../ngp.axxon/BL/NativeBL/EventTypeTraits.h:786-799).
				want = []string{tc.subject, "DeviceIpint", "n1"}
			}
			if got := tc.event.GetSubjects(); !slices.Equal(got, want) {
				t.Fatalf("subjects = %v, want %v", got, want)
			}
			switch tc.eventType {
			case eventspb.EEventType_ET_ConfigChangedEvent:
				var body eventspb.ConfigChangedEvent
				if err := tc.event.GetBody().UnmarshalTo(&body); err != nil {
					t.Fatal(err)
				}
				if body.GetName() != tc.packetName || body.GetNodeName() != "n1" || body.GetAction() != tc.configAction || body.GetEtag() != tc.etag {
					t.Fatalf("Cfg = %v", &body)
				}
			case eventspb.EEventType_ET_CameraChangedEvent:
				var body eventspb.CameraChangedEvent
				if err := tc.event.GetBody().UnmarshalTo(&body); err != nil {
					t.Fatal(err)
				}
				if body.GetId() != tc.topologyID || body.GetAction().String() != tc.topologyAction {
					t.Fatalf("Camera = %v", &body)
				}
			case eventspb.EEventType_ET_ComponentChangedEvent:
				var body eventspb.ComponentChangedEvent
				if err := tc.event.GetBody().UnmarshalTo(&body); err != nil {
					t.Fatal(err)
				}
				if body.GetId() != tc.topologyID || body.GetAction().String() != tc.topologyAction {
					t.Fatalf("Component = %v", &body)
				}
			case eventspb.EEventType_ET_ArchiveChangedEvent:
				var body eventspb.ArchiveChangedEvent
				if err := tc.event.GetBody().UnmarshalTo(&body); err != nil {
					t.Fatal(err)
				}
				if body.GetId() != tc.topologyID || body.GetAction().String() != tc.topologyAction {
					t.Fatalf("Archive = %v", &body)
				}
			}
		})
	}
}

func TestSharedMembershipHostAndActivationEventBuilders(t *testing.T) {
	shared := newSharedConfigChangedEvent("groups/Group.g1", eventspb.SharedConfigChangedEvent_CHANGED, "e2")
	var sharedBody eventspb.SharedConfigChangedEvent
	if err := shared.GetBody().UnmarshalTo(&sharedBody); err != nil {
		t.Fatal(err)
	}
	if shared.GetEventType() != eventspb.EEventType_ET_SharedConfigChangedEvent || sharedBody.GetName() != "groups/Group.g1" || sharedBody.GetEtag() != "e2" || sharedBody.GetAction() != eventspb.SharedConfigChangedEvent_CHANGED {
		t.Fatalf("Shared = %v, тело %v", shared, &sharedBody)
	}

	member := newGroupMembershipChangedEvent("g1")
	var memberBody eventspb.GroupMembershipChangedEvent
	if err := member.GetBody().UnmarshalTo(&memberBody); err != nil {
		t.Fatal(err)
	}
	if member.GetEventType() != eventspb.EEventType_ET_GroupMembershipChangedEvent || memberBody.GetGroupId() != "g1" {
		t.Fatalf("Member = %v, тело %v", member, &memberBody)
	}

	host := newHostStatusChangedEvent("n1", "Узел 1", "d1", eventspb.HostStatus_HOST_STOPPED)
	var hostBody eventspb.HostStatus
	if err := host.GetBody().UnmarshalTo(&hostBody); err != nil {
		t.Fatal(err)
	}
	if host.GetEventType() != eventspb.EEventType_ET_HostStatusChangedEvent || hostBody.GetNodeName() != "n1" || hostBody.GetNodeDisplayName() != "Узел 1" || hostBody.GetStatus() != eventspb.HostStatus_HOST_STOPPED {
		t.Fatalf("Host = %v, тело %v", host, &hostBody)
	}

	activated := newObjectActivatedEvent("camera-ap", "n1", false)
	var activatedBody eventspb.ObjectActivatedEvent
	if err := activated.GetBody().UnmarshalTo(&activatedBody); err != nil {
		t.Fatal(err)
	}
	if activated.GetEventType() != eventspb.EEventType_ET_ObjectActivatedEvent || activatedBody.GetIsActivated() || activatedBody.GetObjectIdExt().GetAccessPoint() != "camera-ap" || activatedBody.GetNodeInfo().GetName() != "n1" {
		t.Fatalf("ObjectActivated = %v, тело %v", activated, &activatedBody)
	}
}
