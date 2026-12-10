package rulecomp

import (
	"sort"

	"configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/gen/ngp/axxonsoft/bl/license"
	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
)

func (c *compiler) compileTrigger(tr map[string]any) ([]*logic.MacroCondition, *Issue) {
	if tr == nil {
		e := invalid("steps", "control.notDeclared", map[string]any{"control": "waitEvent"})
		return nil, &e
	}
	resolved, e := resolveTarget(tr["target"], c.idx, "triggers")
	if e != nil {
		return nil, e
	}
	if resolved.empty() || resolved.fromEvent {
		e := invalid("triggers", "trigger.noTarget", map[string]any{"event": text(tr, "event")})
		return nil, &e
	}
	for _, camera := range resolved.cameras() {
		c.bindings = append(c.bindings, camera.AccessPoint)
	}
	c.bindings = append(c.bindings, resolved.groups...)
	if !triggerDeclared(tr, c.idx) {
		e := notSupported("triggers", "trigger.notDeclared", map[string]any{"event": text(tr, "event")})
		return nil, &e
	}
	event := text(tr, "event")
	match := object(tr["match"])
	if detectorEvent(event) {
		return c.compileDetectorTrigger(event, resolved, match)
	}
	if event == "det.triggered" {
		return c.compileGenericDetectorTrigger(resolved, match)
	}
	var conditions []*logic.MacroCondition
	appendCondition := func(condition *logic.MacroCondition) {
		if condition != nil {
			conditions = append(conditions, condition)
		}
	}
	for _, object := range resolved.objects {
		if event == "server.down" || event == "server.up" {
			object.Observer = c.observerFor(object)
		}
		condition := directEventCondition(event, object, match)
		appendCondition(condition)
	}
	if len(resolved.groups) > 0 || resolved.domainUID != "" {
		// Группа разворачивается исполнителем динамически: docs/dev-notes/ngp-ответы-3.3.md:58-60.
		prototype := directEventCondition(event, Object{}, match)
		appendCondition(groupMacroCondition(prototype, resolved.groups, nil))
	}
	if event == "server.down" || event == "server.up" || event == "license.lost" || event == "license.ok" {
		if resolved.domainUID != "" {
			conditions = nil
			for _, node := range c.idx.DomainNodes(resolved.domainUID) {
				object := Object{NodeName: node.Name, DomainUID: resolved.domainUID}
				object.Observer = c.observerFor(object)
				appendCondition(directEventCondition(event, object, match))
			}
		}
	}
	if len(conditions) == 0 {
		e := invalid("triggers", "trigger.noTarget", map[string]any{"event": event})
		return nil, &e
	}
	return conditions, nil
}

func detectorEvent(event string) bool {
	switch event {
	case "motion", "linecross", "abandoned", "disappeared", "crowd", "tamper", "face.detected", "plate.recognized", "io.input":
		return true
	}
	return false
}

func (c *compiler) compileDetectorTrigger(event string, resolved targetSpec, match map[string]any) ([]*logic.MacroCondition, *Issue) {
	var out []*logic.MacroCondition
	if event == "io.input" {
		for _, object := range resolved.objects {
			for _, condition := range detectorConditions(event, Detector{AccessPoint: object.AccessPoint}, match) {
				out = append(out, &logic.MacroCondition{Condition: &logic.MacroCondition_Detector{Detector: condition}})
			}
		}
		return out, nil
	}
	for _, camera := range resolved.cameras() {
		detectors := c.idx.Detectors(camera.UID)
		for _, detector := range detectors {
			if selected := text(match, "detector"); selected != "" && detector.UID != selected {
				continue
			}
			// В-151: lostObject различается настройкой детектора, детектор any не подходит:
			// docs/dev-notes/проверки-на-стенде.md:305.
			if event == "abandoned" && detector.LostObjectType != "given" || event == "disappeared" && detector.LostObjectType != "taken" {
				continue
			}
			for _, condition := range detectorConditions(event, detector, match) {
				out = append(out, &logic.MacroCondition{Condition: &logic.MacroCondition_Detector{Detector: condition}})
			}
		}
	}
	if len(resolved.groups) > 0 || resolved.domainUID != "" {
		if event == "abandoned" || event == "disappeared" {
			// Групповая форма не хранит LostObjectType, поэтому перечисляем детекторы членов папки.
			for _, folder := range resolved.folders {
				for _, member := range c.idx.FolderMembers(folder.UID) {
					camera, ok := c.idx.Object(member)
					if !ok || camera.Kind != "camera" {
						continue
					}
					for _, detector := range c.idx.Detectors(camera.UID) {
						if event == "abandoned" && detector.LostObjectType != "given" || event == "disappeared" && detector.LostObjectType != "taken" {
							continue
						}
						for _, condition := range detectorConditions(event, detector, match) {
							out = append(out, &logic.MacroCondition{Condition: &logic.MacroCondition_Detector{Detector: condition}})
						}
					}
				}
			}
		} else if len(detectorConditions(event, Detector{}, match)) > 0 {
			prototype := &logic.MacroCondition{Condition: &logic.MacroCondition_Detector{Detector: detectorConditions(event, Detector{}, match)[0]}}
			out = append(out, groupMacroCondition(prototype, resolved.groups, nil))
		}
	}
	if len(out) == 0 {
		e := invalid("triggers", "trigger.noTarget", map[string]any{"event": event})
		return nil, &e
	}
	return out, nil
}

func detectorConditions(event string, detector Detector, match map[string]any) []*logic.DetectorMacroCondition {
	type form struct {
		code  string
		state events.DetectorEvent_AlertState
	}
	var forms []form
	switch event {
	case "motion":
		// MotionDetected и Virtual motion: docs/dev-notes/ngp-ответы-3.3.md:468.
		forms = []form{{"MotionDetected", events.DetectorEvent_BEGAN}}
		if detector.Type == "Virtual" {
			forms = append(forms, form{"motion", events.DetectorEvent_BEGAN})
		}
	case "linecross":
		forms = []form{{"oneLine", events.DetectorEvent_BEGAN}} // docs/dev-notes/ngp-ответы-3.3.md:469.
	case "abandoned", "disappeared":
		forms = []form{{"lostObject", events.DetectorEvent_HAPPENED}} // docs/dev-notes/ngp-ответы-3.3.md:470-471.
	case "crowd":
		forms = []form{{"lotsObjects", events.DetectorEvent_BEGAN}} // docs/dev-notes/ngp-ответы-3.3.md:472.
		if detector.Type == "Virtual" {
			forms = append(forms, form{"lotsObjects", events.DetectorEvent_HAPPENED})
		}
	case "tamper":
		forms = []form{{"TamperingDetected", events.DetectorEvent_HAPPENED}} // docs/dev-notes/ngp-ответы-3.3.md:473.
	case "face.detected":
		// Два производителя требуют две OR-формы: docs/dev-notes/ngp-ответы-3.3.md:483.
		forms = []form{{"faceAppeared", events.DetectorEvent_SPECIFIED}, {"faceAppeared", events.DetectorEvent_HAPPENED}}
	case "plate.recognized":
		forms = []form{{"plateRecognized", events.DetectorEvent_HAPPENED}} // docs/dev-notes/ngp-ответы-3.3.md:484.
	case "io.input":
		switch text(match, "value") {
		case "active":
			forms = []form{{"Ray", events.DetectorEvent_BEGAN}}
		case "normal":
			forms = []form{{"Ray", events.DetectorEvent_ENDED}}
		default:
			forms = []form{{"Ray", events.DetectorEvent_BEGAN}, {"Ray", events.DetectorEvent_ENDED}, {"Ray", events.DetectorEvent_HAPPENED}}
		}
	}
	out := make([]*logic.DetectorMacroCondition, 0, len(forms))
	for _, form := range forms {
		details := specialFilters(match)
		if event == "face.detected" {
			// details лица NGP не читает: docs/dev-notes/ngp-ответы-3.3.md:619.
			details = nil
		}
		out = append(out, &logic.DetectorMacroCondition{EventType: form.code, SourceAp: detector.AccessPoint, State: form.state, Details: details})
	}
	return out
}

func (c *compiler) compileGenericDetectorTrigger(resolved targetSpec, match map[string]any) ([]*logic.MacroCondition, *Issue) {
	var out []*logic.MacroCondition
	// det.triggered — проекция событий детектора, три фазы запуска: docs/dev-notes/ngp-ответы-3.3.md:499.
	for _, object := range resolved.objects {
		if object.Kind != "det" {
			continue
		}
		for _, state := range []events.DetectorEvent_AlertState{events.DetectorEvent_BEGAN, events.DetectorEvent_HAPPENED, events.DetectorEvent_SPECIFIED} {
			condition := &logic.DetectorMacroCondition{EventType: text(match, "event"), SourceAp: object.AccessPoint, State: state, Details: specialFilters(match)}
			out = append(out, &logic.MacroCondition{Condition: &logic.MacroCondition_Detector{Detector: condition}})
		}
	}
	if len(out) == 0 {
		e := invalid("triggers", "trigger.noTarget", map[string]any{"event": "det.triggered"})
		return nil, &e
	}
	return out, nil
}

func (c *compiler) observerFor(object Object) string {
	// UNVERIFIED: выбираем первого другого узла наблюдателем; проверка — П-С-123.
	nodes := c.idx.DomainNodes(object.DomainUID)
	for _, node := range nodes {
		if node.Name != object.NodeName {
			return node.Name
		}
	}
	if len(nodes) > 0 {
		return nodes[0].Name
	}
	return object.NodeName
}

func directEventCondition(event string, object Object, match map[string]any) *logic.MacroCondition {
	switch event {
	case "device.lost", "device.restored":
		state := events.IpDeviceStateChangedEvent_IPDS_SIGNAL_LOST
		if event == "device.restored" {
			state = events.IpDeviceStateChangedEvent_IPDS_SIGNAL_RESTORED
		}
		threshold, _ := integerField(match, "thresholdSec")
		// Событие устройства содержит AP DeviceIpint: docs/dev-notes/ngp-ответы-3.3.md:474-475.
		return &logic.MacroCondition{Condition: &logic.MacroCondition_Device{Device: &logic.DeviceStateMacroCondition{Device: object.DeviceAccessPoint, State: state, Threshold: int32(threshold)}}}
	case "alarm.raised", "alarm.closed":
		alertCase := logic.AlertMacroCondition_AC_ALERT_RAISED
		if event == "alarm.closed" {
			alertCase = logic.AlertMacroCondition_AC_ALERT_CLOSED
		}
		return &logic.MacroCondition{Condition: &logic.MacroCondition_Alert{Alert: &logic.AlertMacroCondition{ZoneAp: object.AccessPoint, AlertCase: alertCase}}}
	case "rec.started", "rec.stopped":
		state := events.StateControlStateChangeEvent_ON
		if event == "rec.stopped" {
			state = events.StateControlStateChangeEvent_OFF
		}
		return &logic.MacroCondition{Condition: &logic.MacroCondition_ArchiveWrite{ArchiveWrite: &logic.WriteArchiveMacroCondition{Camera: object.AccessPoint, State: state}}}
	case "arm.on", "arm.off":
		state := events.CameraArmStateEvent_CS_Arm
		if event == "arm.off" {
			state = events.CameraArmStateEvent_CS_Disarm
		}
		return &logic.MacroCondition{Condition: &logic.MacroCondition_Arm{Arm: &logic.ArmStateCondition{Zone: object.AccessPoint, State: state}}}
	case "ptz.moved":
		// preset=-1 означает любой: docs/dev-notes/ngp-ответы-3.3.md:482.
		return &logic.MacroCondition{Condition: &logic.MacroCondition_Ptz{Ptz: &logic.PtzMacroCondition{Camera: object.AccessPoint, Reason: events.PTZEvent_PER_ENTERED_PRESET, Preset: -1}}}
	case "output.on":
		return &logic.MacroCondition{Condition: &logic.MacroCondition_Relay{Relay: &logic.RelayMacroCondition{Relay: object.AccessPoint, State: events.StateControlStateChangeEvent_ON}}}
	case "server.down", "server.up":
		state := logic.ServerStateMacroCondition_SS_OFFLINE
		if event == "server.up" {
			state = logic.ServerStateMacroCondition_SS_ONLINE
		}
		return &logic.MacroCondition{Condition: &logic.MacroCondition_ServerState{ServerState: &logic.ServerStateMacroCondition{Observer: object.Observer, Subject: object.NodeName, State: state}}}
	case "license.lost", "license.ok":
		status := license.LicenseServiceStatus_LS_Unavailable
		if event == "license.ok" {
			status = license.LicenseServiceStatus_LS_OK
		}
		// Лицензия использует имя узла, не AP: docs/dev-notes/ngp-ответы-3.3.md:487-488.
		return &logic.MacroCondition{Condition: &logic.MacroCondition_License{License: &logic.LicenseServerCondition{Node: object.NodeName, Status: status}}}
	}
	return nil
}

func groupMacroCondition(prototype *logic.MacroCondition, groups, objects []string) *logic.MacroCondition {
	if prototype == nil {
		return nil
	}
	group := &logic.GroupCondition{Groups: groups, Objects: objects}
	// path wrapper-группы не читается и здесь не задаётся: docs/dev-notes/ngp-ответы-3.3.md:610.
	switch condition := prototype.Condition.(type) {
	case *logic.MacroCondition_Alert:
		group.Condition = &logic.GroupCondition_Alert{Alert: condition.Alert}
	case *logic.MacroCondition_Device:
		group.Condition = &logic.GroupCondition_Device{Device: condition.Device}
	case *logic.MacroCondition_ArchiveWrite:
		group.Condition = &logic.GroupCondition_ArchiveWrite{ArchiveWrite: condition.ArchiveWrite}
	case *logic.MacroCondition_Arm:
		group.Condition = &logic.GroupCondition_Arm{Arm: condition.Arm}
	case *logic.MacroCondition_Ptz:
		group.Condition = &logic.GroupCondition_Ptz{Ptz: condition.Ptz}
	case *logic.MacroCondition_Relay:
		group.Condition = &logic.GroupCondition_Relay{Relay: condition.Relay}
	case *logic.MacroCondition_Detector:
		group.Condition = &logic.GroupCondition_Detector{Detector: condition.Detector}
	case *logic.MacroCondition_ServerState:
		group.Condition = &logic.GroupCondition_ServerState{ServerState: condition.ServerState}
	case *logic.MacroCondition_License:
		group.Condition = &logic.GroupCondition_License{License: condition.License}
	default:
		return nil
	}
	return &logic.MacroCondition{Condition: &logic.MacroCondition_Group{Group: group}}
}

func specialFilters(match map[string]any) []*logic.SpecialFilter {
	// details сравниваются по ключу и типу: docs/dev-notes/ngp-ответы-3.3.md:454-464.
	keys := make([]string, 0, len(match))
	for key := range match {
		switch key {
		case "detector", "port", "value", "event", "thresholdSec":
			continue
		default:
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	out := make([]*logic.SpecialFilter, 0, len(keys))
	for _, key := range keys {
		filter := &logic.SpecialFilter{Key: key}
		switch value := match[key].(type) {
		case string:
			filter.Value = &logic.SpecialFilter_StringValue{StringValue: value}
		case float64:
			filter.Value = &logic.SpecialFilter_DoubleValue{DoubleValue: value}
		case int:
			filter.Value = &logic.SpecialFilter_DoubleValue{DoubleValue: float64(value)}
		case map[string]any:
			// В фильтр NGP идёт только обычный диапазон. «Вне диапазона» и «содержит» SpecialFilter не выражает:
			// у включённого правила их отклоняет checkMatchFeatures, у выключенного (хранится целиком) фильтра нет.
			if !IsMatchRange(value) || value["outside"] == true {
				continue
			}
			min, _ := numberField(value, "min")
			max, _ := numberField(value, "max")
			filter.Value = &logic.SpecialFilter_RangeValue{RangeValue: &logic.SpecialFilter_Range{Lower: min, Upper: max}}
		default:
			continue
		}
		out = append(out, filter)
	}
	return out
}
