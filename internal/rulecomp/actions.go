package rulecomp

import (
	"configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

func (c *compiler) compileActionRules(step map[string]any) ([]*logic.MacroRule, *Issue) {
	if source := text(step, "source"); source != "" && !ExecutableAction(source, text(step, "action")) {
		// Действие системы из fixturePatch объявлено без исполнения (поправка к ADR-023): в макрос не идёт.
		return nil, nil
	}
	if text(step, "source") == "rule" && text(step, "action") == "runrule" {
		// runrule — InvokeMacroAction: docs/dev-notes/ngp-ответы-3.3.md:113.
		action := &logic.Action{Type: &logic.Action_Macro{Macro: &logic.InvokeMacroAction{Macro: text(step, "ruleId")}}}
		return []*logic.MacroRule{actionRule(action)}, nil
	}
	resolved, e := resolveTarget(step["target"], c.idx, "steps")
	if e != nil {
		return nil, e
	}
	name := text(step, "action")
	params := object(step["params"])
	if resolved.fromEvent && !supportsFromEvent(name) {
		e := notSupported("steps", "target.notDeclared", map[string]any{"action": name, "target": "fromEvent"})
		return nil, &e
	}
	if name == "replicateFrom" {
		return c.compileReplicateFrom(resolved, params)
	}
	if len(resolved.groups) > 0 || resolved.domainUID != "" || len(resolved.objects) > 1 {
		if name == "preset" || name == "ptz.tour" || name == "output" {
			e := notSupported("steps", "target.notDeclared", map[string]any{"action": name})
			return nil, &e
		}
		if name == "record" {
			params = withoutField(params, "fps")
		}
		inner, e := buildAction(name, Object{}, params, c.idx)
		if e != nil {
			return nil, e
		}
		objects := resolved.accessPoints()
		if resolved.domainUID != "" {
			objects = nil
			for _, node := range c.idx.DomainNodes(resolved.domainUID) {
				objects = append(objects, node.AccessPoint)
			}
		}
		// GroupActionEx сохраняет динамическую папку; random не выпускаем: docs/dev-notes/ngp-ответы-3.3.md:617.
		action := &logic.Action{Type: &logic.Action_GroupEx{GroupEx: &logic.GroupActionEx{Groups: resolved.groups, Objects: unique(objects)}}}
		if !setGroupAction(action.GetGroupEx(), inner) {
			e := notSupported("steps", "target.notDeclared", map[string]any{"action": name})
			return nil, &e
		}
		return []*logic.MacroRule{recordStep(name, params, actionRule(action))}, nil
	}
	var object Object
	if len(resolved.objects) == 1 {
		object = resolved.objects[0]
	}
	// Пустая цель поддержанного действия заполняется FitAction: docs/dev-notes/ngp-ответы-3.3.md:503-505.
	action, e := buildAction(name, object, params, c.idx)
	if e != nil {
		return nil, e
	}
	rules := []*logic.MacroRule{recordStep(name, params, actionRule(action))}
	if name == "output" {
		if pulse, ok := integerField(params, "pulseMs"); ok && pulse > 0 {
			// Импульс — возврат через отдельный wait: docs/dev-notes/ngp-ответы-3.3.md:79,105.
			rules = append(rules, &logic.MacroRule{Type: &logic.MacroRule_Timeout{Timeout: &logic.MacroTimeoutRule{TimeoutMs: int32(pulse)}}})
			state, _ := params["state"].(bool)
			reverse, _ := buildAction(name, object, map[string]any{"state": !state}, c.idx)
			rules = append(rules, actionRule(reverse))
		}
	}
	return rules, nil
}

func supportsFromEvent(name string) bool {
	switch name {
	case "record", "alarm", "arm", "disarm", "export", "replicate":
		return true
	}
	return false
}

func withoutField(params map[string]any, field string) map[string]any {
	out := make(map[string]any, len(params))
	for key, value := range params {
		if key != field {
			out[key] = value
		}
	}
	return out
}

// recordStep ставит срок записи duration:min в timeout_ms шага. post_event_timeout_ms NGP отсчитывает
// только после завершения действия, а действие без срока и отмены не завершается
// (../ngp.axxon/BL/LogicServer/WriteArchiveHandler.cpp:126, ActiveMacro.cpp:1526-1544; стенд — П-С-131,
// docs/dev-notes/стенд-пробы-перед-3.4.md, раздел 4.1). minutes 0 — запись без срока, как раньше.
func recordStep(name string, params map[string]any, rule *logic.MacroRule) *logic.MacroRule {
	if name != "record" {
		return rule
	}
	if minutes, ok := integerField(params, "minutes"); ok && minutes > 0 {
		rule.GetAction().TimeoutMs = int32(minutes * 60000)
	}
	return rule
}

func actionRule(action *logic.Action) *logic.MacroRule {
	return &logic.MacroRule{Type: &logic.MacroRule_Action{Action: &logic.MacroActionRule{Action: action}}}
}

func buildAction(name string, object Object, params map[string]any, idx Index) (*logic.Action, *Issue) {
	switch name {
	case "arm", "disarm":
		// arm/disarm — ArmStateAction: docs/dev-notes/ngp-ответы-3.3.md:100.
		return &logic.Action{Type: &logic.Action_ArmState{ArmState: &logic.ArmStateAction{Zone: object.AccessPoint, NewState: name == "arm"}}}, nil
	case "preset":
		preset, _ := integerField(params, "preset")
		speed, _ := integerField(params, "speed")
		hold, _ := integerField(params, "holdSec")
		// preset использует AP телеметрии: docs/dev-notes/ngp-ответы-3.3.md:99.
		return &logic.Action{Type: &logic.Action_GotoPtz{GotoPtz: &logic.GotoPTZPresetAction{Telemetry: object.TelemetryAccessPoint, PresetNumber: int32(preset), Speed: float64(speed), KeepTime: int32(hold)}}}, nil
	case "record":
		preSec, _ := integerField(params, "preSec")
		fps, _ := integerField(params, "fps")
		archive := archiveAccessPoint(text(params, "archive"), idx)
		// Базовая запись, preSec и fps: docs/dev-notes/ngp-ответы-3.3.md:96; минуты — срок шага (recordStep).
		return &logic.Action{Type: &logic.Action_WriteArchive{WriteArchive: &logic.WriteArchiveAction{Camera: object.AccessPoint, Archive: archive, MinPrerecordMs: int32(preSec * 1000), Fps: float32(fps)}}}, nil
	case "alarm":
		alert := &logic.RaiseAlertAction{Zone: object.AccessPoint}
		switch text(params, "mode") {
		case "armed":
			alert.Mode = logic.RaiseAlertAction_RAM_AlwaysIfArmed
		case "noactive":
			alert.Mode = logic.RaiseAlertAction_RAM_AlwaysIfNoActiveAlert
		default:
			alert.Mode = logic.RaiseAlertAction_RAM_Always
		}
		if text(params, "priority") == "high" {
			alert.Priority = events.EAlertPriority_AP_HIGH
		} else {
			alert.Priority = events.EAlertPriority_AP_MEDIUM
		}
		if text(params, "comment") == "required" {
			alert.RequiredComment = &logic.MandatoryComment{ConfirmedAlarm: true, SuspiciousSituation: true, FalseAlarm: true}
		}
		// Текст остаётся в записи правила: NGP его не подставляет (docs/dev-notes/ngp-ответы-3.3.md:21).
		return &logic.Action{Type: &logic.Action_RaiseAlert{RaiseAlert: alert}}, nil
	case "export":
		before, _ := integerField(params, "beforeSec")
		after, _ := integerField(params, "afterSec")
		export := &logic.MMExportAction{Camera: object.AccessPoint, SpanMs: int32((before + after) * 1000), OffsetMs: int32(-before * 1000)}
		if text(params, "mode") == "snapshot" {
			export.Mode = logic.MMExportAction_EM_SNAPSHOT
		} else {
			export.Mode = logic.MMExportAction_EM_RUNTIME_FRAGMENT
		}
		// Кадр и интервал вокруг события: docs/dev-notes/ngp-ответы-3.3.md:101.
		return &logic.Action{Type: &logic.Action_Export{Export: export}}, nil
	case "replicate":
		replication := &logic.ReplicationAction{Camera: object.AccessPoint, Archive: archiveAccessPoint(text(params, "archive"), idx)}
		switch text(params, "period") {
		case "event":
			// В NGP RM_RUNTIME_FRAGMENT ждёт cancel_conditions и игнорирует offset/span;
			// окно [t − beforeSec, t + afterSec] даёт RM_SPECIFIED_FRAGMENT с положительным offset_ms
			// (../ngp.axxon/BL/LogicServer/ReplicationHandler.cpp:46-81, 106-111, 134-142;
			// docs/dev-notes/ngp-ответы-3.5-средства-ngp.md:40, 62).
			replication.Mode = logic.ReplicationAction_RM_SPECIFIED_FRAGMENT
			before, _ := integerField(params, "beforeSec")
			after, _ := integerField(params, "afterSec")
			replication.SpanMs = int32((before + after) * 1000)
			replication.OffsetMs = int32(before * 1000)
		case "whole":
			replication.Mode = logic.ReplicationAction_RM_BLIND_REPLICATION
		case "last":
			// Окно [t − minutes, t]: offset_ms = span_ms = minutes × 60000 (ReplicationHandler.cpp:140-141).
			replication.Mode = logic.ReplicationAction_RM_SPECIFIED_FRAGMENT
			minutes, _ := integerField(params, "minutes")
			ms := int32(minutes * 60000)
			replication.SpanMs = ms
			replication.OffsetMs = ms
		default:
			replication.Mode = logic.ReplicationAction_RM_OFFLINE_FRAGMENT
		}
		// prevention_ms не задаётся: отсутствие читается как 20000 (docs/dev-notes/ngp-ответы-3.3.md:614).
		return &logic.Action{Type: &logic.Action_Replication{Replication: replication}}, nil
	case "ptz.tour":
		command := logic.GotoPTZTourAction_TC_START
		if text(params, "command") == "stop" {
			command = logic.GotoPTZTourAction_TC_STOP
		}
		// start/stop тура: docs/dev-notes/ngp-ответы-3.3.md:104.
		return &logic.Action{Type: &logic.Action_GotoPtzTour{GotoPtzTour: &logic.GotoPTZTourAction{Telemetry: object.TelemetryAccessPoint, TourName: text(params, "tour"), CommandType: command}}}, nil
	case "output":
		effect := logic.SwitchRelayAction_SD_OFF
		if on, _ := params["state"].(bool); on {
			effect = logic.SwitchRelayAction_SD_ON
		}
		// on/off реле: docs/dev-notes/ngp-ответы-3.3.md:105.
		return &logic.Action{Type: &logic.Action_SwitchRelay{SwitchRelay: &logic.SwitchRelayAction{Relay: object.AccessPoint, Effect: effect}}}, nil
	case "service":
		// service управляет именованной службой: docs/dev-notes/ngp-ответы-3.3.md:107.
		return &logic.Action{Type: &logic.Action_ServiceState{ServiceState: &logic.ServiceStateAction{Service: text(params, "service"), Enable: text(params, "state") != "off"}}}, nil
	default:
		e := notSupported("steps", "action.notDeclared", map[string]any{"action": name})
		return nil, &e
	}
}

func (c *compiler) compileReplicateFrom(resolved targetSpec, params map[string]any) ([]*logic.MacroRule, *Issue) {
	archive, ok := resolved.single()
	if !ok {
		e := notSupported("steps", "target.notDeclared", map[string]any{"action": "replicateFrom"})
		return nil, &e
	}
	cameraIDs := stringsOf(params["cameraIds"])
	if len(cameraIDs) == 0 {
		cameraIDs = []string{""}
	}
	var rules []*logic.MacroRule
	for _, cameraID := range cameraIDs {
		cameraAP := ""
		if cameraID != "" {
			camera, ok := c.idx.Object(cameraID)
			if !ok {
				e := validation("steps", map[string]any{"uid": cameraID})
				return nil, &e
			}
			cameraAP = camera.AccessPoint
		}
		// Приёмник и камеры переводятся в ReplicationAction: docs/dev-notes/ngp-ответы-3.3.md:103.
		replication := &logic.ReplicationAction{Mode: logic.ReplicationAction_RM_BLIND_REPLICATION, Camera: cameraAP, Archive: archive.AccessPoint}
		rules = append(rules, actionRule(&logic.Action{Type: &logic.Action_Replication{Replication: replication}}))
	}
	return rules, nil
}

func archiveAccessPoint(uid string, idx Index) string {
	if uid == "" {
		return ""
	}
	object, ok := idx.Object(uid)
	if !ok {
		return ""
	}
	return object.AccessPoint
}

func setGroupAction(group *logic.GroupActionEx, action *logic.Action) bool {
	if group == nil || action == nil {
		return false
	}
	switch value := action.Type.(type) {
	case *logic.Action_WriteArchive:
		group.Action = &logic.GroupActionEx_WriteArchive{WriteArchive: value.WriteArchive}
	case *logic.Action_RaiseAlert:
		group.Action = &logic.GroupActionEx_RaiseAlert{RaiseAlert: value.RaiseAlert}
	case *logic.Action_ArmState:
		group.Action = &logic.GroupActionEx_ArmState{ArmState: value.ArmState}
	case *logic.Action_Export:
		group.Action = &logic.GroupActionEx_Export{Export: value.Export}
	case *logic.Action_Replication:
		group.Action = &logic.GroupActionEx_Replication{Replication: value.Replication}
	case *logic.Action_ServiceState:
		group.Action = &logic.GroupActionEx_ServiceState{ServiceState: value.ServiceState}
	default:
		return false
	}
	return true
}
