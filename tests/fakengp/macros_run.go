package fakengp

import (
	"maps"
	"slices"
	"strings"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"google.golang.org/protobuf/proto"
)

func (s *Server) publishMacroInput(event *eventspb.Event) {
	if event.GetExternal() || event.GetBody() == nil {
		return
	}
	var body proto.Message
	switch event.GetEventType() {
	case eventspb.EEventType_ET_CameraArmStateEvent:
		body = &eventspb.CameraArmStateEvent{}
	case eventspb.EEventType_ET_DetectorEvent:
		body = &eventspb.DetectorEvent{}
	default:
		return
	}
	if event.GetBody().UnmarshalTo(body) != nil {
		return
	}
	s.mu.Lock()
	now := s.opts.Now()
	events := s.triggerMacrosLocked(body, now)
	s.mu.Unlock()
	s.relayMacroEvents(events)
}

// NGP: ../ngp.axxon/BL/LogicServer/MacroEventFilter.cpp:387-403 — корневой затвор
// проверяет зону до условий события. Пустой GUID пропускает, отсутствующая зона закрывает затвор.
func (s *Server) triggerMacrosLocked(event proto.Message, now time.Time) []*eventspb.Event {
	var events []*eventspb.Event
	for _, id := range slices.Sorted(maps.Keys(s.macros)) {
		macro := s.macros[id]
		mode := macro.GetMode()
		if !mode.GetEnabled() || time.Now().Before(s.macroTriggers[id]) {
			continue
		}
		if gate := mode.GetTimeZone(); gate != nil {
			zone := gate.GetTimezoneId()
			if zone != "" && zone != "00000000-0000-0000-0000-000000000000" && s.timezones.active[zone] == "" {
				continue
			}
		} else if mode.GetCommon() == nil {
			continue
		}
		for _, condition := range macro.GetConditions() {
			if initiator, matches := macroEventMatches(condition, event); matches {
				events = append(events, s.runMacroLocked(macro, now, initiator, "")...)
				break
			}
		}
	}
	return events
}

// NGP: ../ngp.axxon/BL/LogicServer/MacroEventFilter.cpp:387-403 и Н-171/Н-184 в заметках 3.4.
func macroEventMatches(condition *logicpb.MacroCondition, event proto.Message) (eventspb.MacroEvent_EMacroInitiatorType, bool) {
	switch event := event.(type) {
	case *tzpb.TimeZoneEvent:
		c := condition.GetTimezone()
		return eventspb.MacroEvent_MIT_TIMEZONE_EVENT, c != nil && c.GetTimezoneId() == event.GetId() &&
			((c.GetBoundaryCase() == logicpb.TimeZoneMacroCondition_TB_BEGINING && event.GetBoundary() == tzpb.TimeZoneEvent_BEGINNING) ||
				(c.GetBoundaryCase() == logicpb.TimeZoneMacroCondition_TB_ENDING && event.GetBoundary() == tzpb.TimeZoneEvent_ENDING))
	case *eventspb.CameraArmStateEvent:
		c := condition.GetArm()
		return eventspb.MacroEvent_MIT_ARM_STATE_EVENT, c != nil && c.GetZone() == event.GetCamera().GetAccessPoint() && c.GetState() == event.GetState()
	case *eventspb.DetectorEvent:
		c := condition.GetDetector()
		return eventspb.MacroEvent_MIT_DETECTOR_EVENT, c != nil && c.GetSourceAp() == event.GetDetectorExt().GetAccessPoint() &&
			c.GetEventType() == event.GetEventType() && c.GetState() == event.GetState()
	}
	return 0, false
}

// NGP: ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:182-196 — subjects содержат узел и при наличии AP камеры.
// UNVERIFIED: подделка фиксирует запуск и публикует начало действий, используемых пробой 3.4.
func (s *Server) runMacroLocked(macro *logicpb.MacroConfig, now time.Time, initiator eventspb.MacroEvent_EMacroInitiatorType, login string) []*eventspb.Event {
	s.macroLaunches = append(s.macroLaunches, macroLaunch{GUID: macro.GetGuid(), Login: login, At: now})
	node := strings.TrimPrefix(s.currentNodeLocked(), "hosts/")
	actions := macro.GetRules()
	var events []*eventspb.Event
	for _, id := range slices.Sorted(maps.Keys(actions)) {
		action := actions[id].GetAction().GetAction()
		var kind eventspb.MacroEvent_ERuleActionType
		var camera string
		switch {
		case action.GetWriteArchive() != nil:
			kind, camera = eventspb.MacroEvent_RAT_WRITE_ARCHIVE, action.GetWriteArchive().GetCamera()
		case action.GetArmState() != nil:
			kind, camera = eventspb.MacroEvent_RAT_ARM_STATE, action.GetArmState().GetZone()
		default:
			continue
		}
		guid, err := newControlMacroGUID()
		if err != nil {
			panic(err)
		}
		body := &eventspb.MacroEvent{
			Guid: guid, Timestamp: now.UTC().Format("20060102T150405.000000"),
			NodeInfo:      &eventspb.NodeRef{Name: node, FriendlyName: node},
			Macro:         &eventspb.MacroRef{Guid: macro.GetGuid(), FriendlyName: macro.GetName()},
			InitiatorType: initiator, ActionType: kind, Phase: eventspb.MacroEvent_AEP_STARTED,
		}
		subjects := []string{node}
		if camera != "" {
			body.Camera = &eventspb.ComponentRef{AccessPoint: camera}
			subjects = append(subjects, camera)
		}
		if login != "" {
			body.Value = &eventspb.MacroEvent_InitiatorName{InitiatorName: login}
		}
		event := packEvent(eventspb.EEventType_ET_MacroEvent, body, subjects...)
		s.PublishEvent(event)
		events = append(events, event)
	}
	return events
}
