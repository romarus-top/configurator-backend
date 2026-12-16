package fakengp

import (
	"strings"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

type cameraArmState struct {
	state eventspb.CameraArmStateEvent_ECameraArmState
	login string
}

// NGP: ../ngp.axxon/BL/LogicServer/Zone.cpp:109-136,
// ../ngp.axxon/BL/NativeBL/CameraStateWatcher.cpp:22-35 — смена состояния зоны обновляет состояние камеры.
func (s *Server) publishCameraArm(accessPoint string, armed bool, login string) {
	var arm cameraArmState
	if armed {
		arm.state = eventspb.CameraArmStateEvent_CS_Arm
		if login != "" {
			arm = cameraArmState{state: eventspb.CameraArmStateEvent_CS_ArmPrivate, login: login}
		}
	}
	s.mu.Lock()
	node := s.currentNodeLocked()
	if s.store != nil {
		if camera := s.configIndex(s.store).byVideoAP[accessPoint]; camera != nil {
			node = camera.NodeUID
		}
	}
	if s.armStates == nil {
		s.armStates = make(map[string]cameraArmState)
	}
	s.armStates[accessPoint] = arm
	event := cameraArmEvent(accessPoint, node, arm)
	s.notifier.Publish(event)
	s.mu.Unlock()
	s.publishMacroInput(event)
}

// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1511-1538 и
// ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:468-479 — тип, AP, узел и логин частной охраны.
func cameraArmEvent(ap, node string, arm cameraArmState) *eventspb.Event {
	node = strings.TrimPrefix(node, "hosts/")
	return packEvent(eventspb.EEventType_ET_CameraArmStateEvent, &eventspb.CameraArmStateEvent{
		Camera:    &eventspb.ComponentRef{AccessPoint: ap},
		NodeInfo:  &eventspb.NodeRef{Name: node},
		State:     arm.state,
		Initiator: arm.login,
	}, ap)
}

// NGP: ../ngp.axxon/BL/LogicServer/Zone.cpp:52-69, :845-849 — зона при активации
// кэширует текущее состояние для новых подписчиков. В снимок входит начальное Disarm.
func (s *Server) armSnapshotLocked(filters *eventspb.EventFilters) []*eventspb.Event {
	if s.store == nil || !allowsArmSnapshot(filters) {
		return nil
	}
	var events []*eventspb.Event
	for _, camera := range s.store.Cameras {
		event := cameraArmEvent(camera.VideoAP, camera.NodeUID, s.armStates[camera.VideoAP])
		if matchesEventFilters(event, filters) {
			events = append(events, event)
		}
	}
	return events
}

func allowsArmSnapshot(filters *eventspb.EventFilters) bool {
	for _, filter := range filters.GetInclude() {
		if filter.GetEventType() == eventspb.EEventType_ET_CameraArmStateEvent {
			return true
		}
	}
	return false
}
