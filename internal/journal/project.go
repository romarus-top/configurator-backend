// Пакет journal проецирует хранимые события NGP в записи журнала consolem.
package journal

import (
	"cmp"
	"encoding/json"
	"strings"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	export "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/types/known/anypb"
)

// Entry — запись журнала. Точки доступа нужны читателю для отбора и проверки видимости.
type Entry struct {
	ID         string    `json:"id"`
	At         time.Time `json:"at"`
	OccurredAt time.Time `json:"occurredAt"`
	Category   string    `json:"category"`
	Level      string    `json:"level"`
	Kind       string    `json:"kind"`
	Source     string    `json:"source"`
	DeviceID   string    `json:"deviceId,omitempty"`
	CameraID   string    `json:"cameraId,omitempty"`
	Actor      string    `json:"actor"`
	Text       string    `json:"text"`
	Fields     *Fields   `json:"fields,omitempty"`

	AccessPoint       string `json:"-"`
	CameraAccessPoint string `json:"-"`
	// DeviceName — имя объекта DeviceID в индексе на момент чтения (столбец CSV).
	DeviceName string `json:"-"`
}

type Fields struct {
	IP string `json:"ip,omitempty"`
}

// ProjectCtx связывает AP с внешним ID. Пустой результат означает, что объект не найден.
// Language задаёт язык запасной подписи. Локализация истории NGP приходит готовой.
type ProjectCtx struct {
	DeviceID func(accessPoint string) string
	Language string
}

func (ctx ProjectCtx) resolve(ap string) string {
	if ap == "" || ctx.DeviceID == nil {
		return ""
	}
	return ctx.DeviceID(ap)
}

// Project возвращает false для неизвестного типа или записи без пригодного ключа.
func Project(ev *events.Event, ctx ProjectCtx) (Entry, bool) {
	body := ev.GetBody()
	if body == nil {
		return Entry{}, false
	}
	entry := projectBody(body, ev.GetLocalization().GetText())
	if entry.ID == "" || entry.At.IsZero() {
		return Entry{}, false
	}

	spec := projectedKinds[entry.Kind]
	entry.Category = cmp.Or(entry.Category, spec.category)
	entry.Level = cmp.Or(entry.Level, spec.level, "info")
	entry.Source = spec.source
	entry.OccurredAt = entry.At
	entry.Actor = cmp.Or(entry.Actor, "система")
	if entry.Text == "" {
		entry.Text = entry.Kind
		if ctx.Language == "" || strings.EqualFold(strings.SplitN(ctx.Language, "-", 2)[0], "ru") {
			entry.Text = cmp.Or(spec.label, entry.Kind)
		}
	}
	entry.DeviceID = ctx.resolve(entry.AccessPoint)
	entry.CameraID = ctx.resolve(entry.CameraAccessPoint)
	// Движение и другие виды камеры относятся к каналу. У события
	// det.triggered объектом остаётся детектор, а камера идёт отдельной связью.
	if entry.Kind != "det.triggered" && body.MessageIs(&events.DetectorEvent{}) {
		entry.DeviceID = cmp.Or(entry.CameraID, entry.DeviceID)
	}
	return entry, true
}

type stampedBody interface {
	GetGuid() string
	GetTimestamp() string
}

func projectBody(body *anypb.Any, localized string) Entry {
	if body.MessageName() == "axxonsoft.bl.events.TimeSyncEvent" {
		entry := timeSync(body.GetValue())
		entry.Text = localized
		return entry
	}
	message, err := body.UnmarshalNew()
	if err != nil {
		return Entry{}
	}
	entry := Entry{Text: localized}
	if stamped, ok := message.(stampedBody); ok {
		entry.ID = stamped.GetGuid()
		entry.At = parseTimestamp(stamped.GetTimestamp())
	}

	switch ev := message.(type) {
	case *events.ACFAEvent:
		entry.Kind = "acfa.event"
		entry.AccessPoint = cmp.Or(ev.GetObjectId().GetAccessPoint(), ev.GetUid())
	case *events.Alert:
		entry.Kind = "alarm.raised"
		entry.AccessPoint = ev.GetCamera().GetAccessPoint()
		entry.CameraAccessPoint = entry.AccessPoint
		if ev.GetInitiatorType() == events.Alert_AIT_USER {
			entry.Actor = ev.GetInitiator()
		}
	case *events.AlertState:
		entry.Kind = alertStateKind(ev)
		entry.Level = alertLevel(ev.GetSeverity())
		entry.AccessPoint = ev.GetCamera().GetAccessPoint()
		entry.CameraAccessPoint = entry.AccessPoint
		if ev.GetReviewerType() == events.AlertState_RT_USER {
			entry.Actor = ev.GetReviewer()
		}
	case *events.ArchiveReplicationProgressEvent:
		entry.Kind = replicationKind(ev.GetState())
		entry.AccessPoint = ev.GetObjectId()
		entry.CameraAccessPoint = ev.GetOrigin().GetAccessPoint()
	case *events.AuditEvent:
		projectAudit(&entry, ev)
	case *events.CameraArmStateEvent:
		entry.Kind = armKind(ev.GetState())
		entry.AccessPoint = ev.GetCamera().GetAccessPoint()
		entry.CameraAccessPoint = entry.AccessPoint
	case *events.CounterEvent:
		entry.Kind = "counter.state"
		entry.AccessPoint = ev.GetCounter().GetGuid()
		entry.CameraAccessPoint = ev.GetTrigger().GetCamera().GetAccessPoint()
	case *events.CpuOverloadedEvent:
		entry.Kind = "load.high"
	case *events.DetectorEvent:
		projectDetector(&entry, ev)
	case *export.ExportEvent:
		projectExport(&entry, ev)
	case *events.HidEvent:
		entry.Kind = "hid.state"
	case *events.IntegrityEvent:
		entry.Kind = "integrity.state"
		if ev.GetState() == events.IntegrityEvent_SI_COMPROMISED {
			entry.Category, entry.Level = "alarm", "error"
		}
	case *events.IpDeviceStateChangedEvent:
		entry.Kind = deviceKind(ev.GetState())
		entry.AccessPoint = cmp.Or(ev.GetObjectIdExt().GetAccessPoint(), ev.GetObjectIdDeprecated())
	case *events.LDAPSynchronizationStateChangedEvent:
		entry.Kind = "ldap.sync"
		if ts := ev.GetTimestamp(); ts.IsValid() {
			entry.At = ts.AsTime()
			entry.ID = bodyID(ev, ev.GetNodeInfo().GetName(), entry.At)
		}
	case *events.LoosingVmdaData:
		entry.Kind = "vmda.lost"
		entry.AccessPoint = ev.GetObjectId().GetAccessPoint()
	case *events.MacroEvent:
		entry.Kind = macroKind(ev.GetPhase())
		entry.AccessPoint = ev.GetMacro().GetGuid()
		entry.CameraAccessPoint = ev.GetCamera().GetAccessPoint()
		if ev.GetInitiatorType() == events.MacroEvent_MIT_MANUAL {
			entry.Actor = ev.GetInitiatorName()
		}
	case *events.NotificationExternal:
		entry.Kind = "notification.external"
		entry.AccessPoint = ev.GetNotifier().GetAccessPoint()
		entry.ID = bodyID(ev, ev.GetNodeInfo().GetName(), entry.At)
	case *events.PTZEvent:
		entry.Kind = ptzKind(ev.GetReason())
		entry.AccessPoint = ev.GetTelemetry().GetAccessPoint()
		entry.CameraAccessPoint = ev.GetCamera().GetAccessPoint()
		if ev.GetSubjectType() == events.PTZEvent_ST_USER {
			entry.Actor = ev.GetSubjectName()
		}
	case *events.ReplicationStateEvent:
		entry.Kind = "replication.state"
		entry.AccessPoint = ev.GetReplica().GetAccessPoint()
	case *events.StateControlStateChangeEvent:
		projectStateControl(&entry, ev)
	case *events.StorageVolumeHealth:
		entry.Kind = volumeKind(ev.GetState())
		entry.AccessPoint = ev.GetArchive().GetAccessPoint()
	case *events.TextEvent:
		entry.Kind = "text"
		entry.AccessPoint = ev.GetTextSource().GetAccessPoint()
		entry.CameraAccessPoint = textCamera(ev)
	case *events.UserLockedEvent:
		entry.Kind = "user.locked"
	default:
		return Entry{}
	}
	return entry
}

func parseTimestamp(value string) time.Time {
	// time.Parse принимает дробную часть секунды и для формата без явной дроби.
	if stamp, err := time.Parse("20060102T150405", value); err == nil {
		return stamp.UTC()
	}
	stamp, _ := time.Parse(time.RFC3339Nano, value)
	return stamp.UTC()
}

// TimeSyncEvent отсутствует в пине Go. Нужные поля — строки 1 (guid) и 3 (timestamp).
// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.Internal.proto:58-64.
func timeSync(data []byte) Entry {
	entry := Entry{Kind: "ntp"}
	for len(data) > 0 {
		number, wire, n := protowire.ConsumeField(data)
		if n < 0 {
			return Entry{}
		}
		if wire == protowire.BytesType && (number == 1 || number == 3) {
			_, _, tagLen := protowire.ConsumeTag(data)
			value, _ := protowire.ConsumeString(data[tagLen:n])
			if number == 1 {
				entry.ID = value
			} else {
				entry.At = parseTimestamp(value)
			}
		}
		data = data[n:]
	}
	return entry
}

// stampLayout — RFC 3339 с девятью знаками дроби: строки at одной ширины сравниваются как время.
// Тест consolem «Журнал: новые первыми…» сравнивает at строками (../consolem/tests/api-read.js:348),
// а time.Time в JSON срезает нули дроби: 05.3798Z строкой больше 05.379813Z (П0-4 пина 1207419).
const stampLayout = "2006-01-02T15:04:05.000000000Z07:00"

// MarshalJSON пишет at и occurredAt в UTC постоянной ширины; остальные поля — как в структуре.
func (e Entry) MarshalJSON() ([]byte, error) {
	type plain Entry
	return json.Marshal(struct {
		plain
		At         string `json:"at"`
		OccurredAt string `json:"occurredAt"`
	}{plain(e), e.At.UTC().Format(stampLayout), e.OccurredAt.UTC().Format(stampLayout)})
}
