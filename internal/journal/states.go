package journal

import (
	"cmp"
	"slices"
	"strings"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	export "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
)

func alertStateKind(ev *events.AlertState) string {
	switch ev.GetState() {
	case events.AlertState_ST_WANT_PROCESSING:
		return "alarm.taken"
	case events.AlertState_ST_CLOSED:
		switch ev.GetSeverity() {
		case events.AlertState_SV_ALARM:
			return "alarm.confirmed"
		case events.AlertState_SV_WARNING:
			return "alarm.suspicious"
		case events.AlertState_SV_FALSE:
			return "alarm.false"
		default:
			return "alarm.closed"
		}
	default:
		return "alarm.state"
	}
}

func alertLevel(severity events.AlertState_ESeverity) string {
	switch severity {
	case events.AlertState_SV_ALARM:
		return "alarm"
	case events.AlertState_SV_WARNING:
		return "error"
	default:
		return "info"
	}
}

func replicationKind(state events.ArchiveReplicationProgressEvent_State) string {
	switch state {
	case events.ArchiveReplicationProgressEvent_BSP_IN_PROGRESS:
		return "replication.progress"
	case events.ArchiveReplicationProgressEvent_BSP_FINISHED:
		return "replication.done"
	case events.ArchiveReplicationProgressEvent_BSP_TIMEOUT_ERROR,
		events.ArchiveReplicationProgressEvent_BSP_INTERNAL_ERROR,
		events.ArchiveReplicationProgressEvent_BSP_NO_DATA:
		return "replication.failed"
	default:
		return "replication.state"
	}
}

func projectAudit(entry *Entry, ev *events.AuditEvent) {
	entry.Kind = "audit"
	switch ev.GetOperation() {
	case events.AuditEvent_AE_USER_LOGIN:
		entry.Kind = "login"
	case events.AuditEvent_AE_USER_LOGOUT:
		entry.Kind = "logout"
	case events.AuditEvent_AE_USER_LOGIN_FAILED:
		entry.Kind = "login.fail"
	case events.AuditEvent_AE_JOURNAL_EXPORT:
		entry.Kind = "jexport"
	}
	entry.Actor = ev.GetUser().GetName()
	if address := ev.GetIpAddress(); address != "" {
		entry.Fields = &Fields{IP: address}
	}
	for _, component := range ev.GetComponents() {
		ap := component.GetAccessPoint()
		entry.AccessPoint = cmp.Or(entry.AccessPoint, ap)
		if component.GetGroup() == "camera" {
			entry.CameraAccessPoint = cmp.Or(entry.CameraAccessPoint, ap)
		}
	}
	entry.AccessPoint = cmp.Or(entry.AccessPoint, ev.GetMacro().GetGuid())
	entry.Text = maskAuditText(entry.Text, ev.GetParams())
}

func maskAuditText(text string, params []*events.AuditEvent_Parameter) string {
	var hidden []string
	for _, param := range params {
		if param.GetGroup() == "hidden_value" && param.GetValue() != "" {
			hidden = append(hidden, param.GetValue())
		}
	}
	if len(hidden) == 0 {
		return text
	}
	// Сначала скрываем длинное значение, если у двух значений общий префикс.
	slices.SortFunc(hidden, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	replacements := make([]string, 0, 2*len(hidden))
	for _, value := range hidden {
		replacements = append(replacements, value, "*****")
	}
	return strings.NewReplacer(replacements...).Replace(text)
}

func armKind(state events.CameraArmStateEvent_ECameraArmState) string {
	switch state {
	case events.CameraArmStateEvent_CS_Arm:
		return "arm.on"
	case events.CameraArmStateEvent_CS_ArmPrivate:
		return "arm.private"
	case events.CameraArmStateEvent_CS_Disarm:
		return "arm.off"
	default:
		return "arm.state"
	}
}

func projectDetector(entry *Entry, ev *events.DetectorEvent) {
	detector := cmp.Or(ev.GetDetectorExt().GetAccessPoint(), ev.GetDetectorDeprecated())
	origin := cmp.Or(ev.GetOriginExt().GetAccessPoint(), ev.GetOriginDeprecated())
	entry.AccessPoint = cmp.Or(detector, origin)
	entry.Kind = "det.triggered"
	if origin != "" && origin != detector {
		entry.CameraAccessPoint = origin
		entry.Kind = detectorKind(ev.GetEventType())
	}
	switch ev.GetState() {
	case events.DetectorEvent_BEGAN, events.DetectorEvent_ENDED:
		entry.Level = "service"
	default:
		entry.Level = "info"
	}
}

func detectorKind(eventType string) string {
	switch eventType {
	case "motion", "MotionDetected":
		return "motion"
	case "oneLine":
		return "linecross"
	case "lostObject":
		return "abandoned"
	case "lotsObjects":
		return "crowd"
	case "TamperingDetected":
		return "tamper"
	case "faceAppeared":
		return "face.detected"
	case "plateRecognized":
		return "plate.recognized"
	default:
		return "other"
	}
}

func projectExport(entry *Entry, ev *export.ExportEvent) {
	entry.Kind = "export"
	state := ev.GetState()
	if state.GetState() == export.EState_S_COMPLETED && state.GetResult() != nil && !state.GetResult().GetSucceeded() {
		entry.Kind = "export.failed"
	}
	entry.Actor = ev.GetUserName()
	options := ev.GetSession().GetOptions()
	entry.AccessPoint = options.GetExportAgentAccessPoint()
	if live := options.GetLive().GetSources(); len(live) == 1 {
		entry.CameraAccessPoint = live[0].GetOrigin()
	}
	if archive := options.GetArchive().GetSources(); len(archive) == 1 {
		entry.CameraAccessPoint = archive[0].GetOrigin()
	}
}

func deviceKind(state events.IpDeviceStateChangedEvent_State) string {
	switch state {
	case events.IpDeviceStateChangedEvent_IPDS_SIGNAL_LOST, events.IpDeviceStateChangedEvent_IPDS_DISCONNECTED:
		return "device.lost"
	case events.IpDeviceStateChangedEvent_IPDS_SIGNAL_RESTORED, events.IpDeviceStateChangedEvent_IPDS_CONNECTED:
		return "device.restored"
	case events.IpDeviceStateChangedEvent_IPDS_AUTHORIZATION_FAILED:
		return "device.auth"
	default:
		return "device.state"
	}
}

func macroKind(phase events.MacroEvent_EActionExecutionPhase) string {
	switch phase {
	case events.MacroEvent_AEP_STARTED:
		return "rule.fire"
	case events.MacroEvent_AEP_COMPLETED:
		return "rule.finished"
	case events.MacroEvent_AEP_FAILED, events.MacroEvent_AEP_INTERRUPTED:
		return "rule.failed"
	default:
		return "rule.state"
	}
}

func ptzKind(reason events.PTZEvent_Reason) string {
	switch reason {
	case events.PTZEvent_PER_ENTERED_PRESET:
		return "ptz.moved"
	case events.PTZEvent_PER_MANUAL_CONTROL, events.PTZEvent_PER_CONTROL_TAKEN:
		return "ptz.manual"
	case events.PTZEvent_PER_CANNOT_ENTER_PRESET:
		return "ptz.failed"
	default:
		return "ptz.state"
	}
}

func projectStateControl(entry *Entry, ev *events.StateControlStateChangeEvent) {
	entry.AccessPoint = ev.GetObjectId().GetAccessPoint()
	switch ev.GetMedia() {
	case events.StateControlStateChangeEvent_Storage:
		entry.CameraAccessPoint = ev.GetParentSource().GetAccessPoint()
		switch ev.GetNewState() {
		case events.StateControlStateChangeEvent_ON:
			entry.Kind = "rec.started"
		case events.StateControlStateChangeEvent_OFF:
			entry.Kind = "rec.stopped"
		default:
			entry.Kind = "rec.state"
		}
	case events.StateControlStateChangeEvent_Relay:
		entry.Kind = "relay.state"
	case events.StateControlStateChangeEvent_VoiceNotifier:
		entry.Kind = "notifier.state"
	default:
		entry.Kind = "media.state"
	}
}

func volumeKind(state events.StorageVolumeHealth_ESWHealthState) string {
	switch state {
	case events.StorageVolumeHealth_CORRUPTED:
		return "volume.error"
	case events.StorageVolumeHealth_RESTORED:
		return "volume.ok"
	default:
		return "volume.state"
	}
}

func textCamera(ev *events.TextEvent) string {
	if links := ev.GetLinks(); len(links) != 0 {
		if len(links) == 1 {
			return cmp.Or(links[0].GetCamera().GetAccessPoint(), links[0].GetAccessPoint())
		}
		return ""
	}
	if cameras := ev.GetLinkedCameras(); len(cameras) == 1 {
		return cameras[0].GetAccessPoint()
	}
	return ""
}
