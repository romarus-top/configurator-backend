package fakengp

import (
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// PosDevice — устройство кассы: DeviceIpint с одним TextEventSource и без видеоканалов.
// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1797-1812 — источники идут детьми устройства,
// uid — <устройство>/TextEventSource.<id>; точка журнала — <устройство>/SourceEndpoint.textEvent:<id>
// (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1836-1838, :1856-1861).
// UNVERIFIED: на стенде источника кассы нет (docs/dev-notes/стенд-2.1-пробы.md:107); набор кассу не
// описывает, подделка ставит одну на первый размещённый сервер на связи.
type PosDevice struct {
	UID     string `json:"uid"`
	NodeUID string `json:"nodeUid"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// PosSourceAccessPoint — точка журнала TextEvent источника 0 устройства кассы.
func PosSourceAccessPoint(deviceUID string) string {
	return deviceUID + "/SourceEndpoint.textEvent:0"
}

func (st *Store) seedPosDevices() {
	for _, unit := range st.Units {
		if unit.Kind == "server" && unit.Props["allocated"] == true && unit.Link != "offline" {
			st.PosDevices = append(st.PosDevices, PosDevice{
				UID: "hosts/" + unit.UID + "/DeviceIpint.990001", NodeUID: unit.UID, Name: "Касса 1", Enabled: true,
			})
			return
		}
	}
}

func (st *Store) posDevice(uid string) *PosDevice {
	for i := range st.PosDevices {
		if st.PosDevices[i].UID == uid {
			return &st.PosDevices[i]
		}
	}
	return nil
}

func posDeviceUnit(device PosDevice, stripped, properties, subunits bool) *configpb.UnitDescriptor {
	status := configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	if !device.Enabled {
		status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
	}
	unit := &configpb.UnitDescriptor{
		Uid: device.UID, AccessPoint: device.UID, Type: "DeviceIpint", Stripped: stripped,
		DisplayId: "990001", DisplayName: device.Name, Status: status,
	}
	if properties {
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("vendor", "POS"), stringProperty("model", "Generic"),
			stringProperty("display_name", device.Name), boolProperty("enabled", device.Enabled),
		}
	}
	if subunits {
		unit.Units = append(unit.Units, posSourceUnit(device, properties))
	}
	return unit
}

// posSourceUnit — TextEventSource устройства: NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1662-1686.
func posSourceUnit(device PosDevice, properties bool) *configpb.UnitDescriptor {
	status := configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	if !device.Enabled {
		status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
	}
	unit := &configpb.UnitDescriptor{
		Uid: device.UID + "/TextEventSource.0", Type: "TextEventSource", DisplayId: "0",
		DisplayName: device.Name, Status: status,
	}
	if properties {
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("display_name", device.Name), boolProperty("enabled", device.Enabled),
		}
	}
	return unit
}

// posSampleLines — пример чека в журнале кассы до первой строки из /control/text-event: так строки
// видны сразу после сброса, как у встроенного сервера контракта (../consolem/tests/api-devices.js:1861-1873).
var posSampleLines = []string{"ЧЕК 1024", "Хлеб  1 x 45,00", "ИТОГО 45,00"}

// seedPosSamplesLocked кладёт пример чека каждой кассе набора. Вызывается под s.mu.
func (s *Server) seedPosSamplesLocked() {
	if s.store == nil {
		return
	}
	s.textSamples = map[string]bool{}
	now := s.opts.Now().UTC()
	for _, device := range s.store.PosDevices {
		source := PosSourceAccessPoint(device.UID)
		for i, text := range posSampleLines {
			at := now.Add(time.Duration(i-len(posSampleLines)) * time.Minute).Format("20060102T150405.000")
			s.textEvents = append(s.textEvents, &eventspb.TextEvent{
				Guid: newPrivacyMaskUUID(), Timestamp: at,
				NodeInfo: &eventspb.NodeRef{Name: device.NodeUID}, TextSource: &eventspb.ComponentRef{AccessPoint: source},
				Data: []*eventspb.TextEvent_TextTuple{{Timestamp: at, Text: text}},
			})
		}
		s.textSamples[source] = true
	}
}

// dropPosSamplesLocked убирает пример чека источника: первая настоящая строка начинает журнал с пустого.
func (s *Server) dropPosSamplesLocked(source string) {
	if !s.textSamples[source] {
		return
	}
	delete(s.textSamples, source)
	kept := s.textEvents[:0]
	for _, event := range s.textEvents {
		if event.GetTextSource().GetAccessPoint() != source {
			kept = append(kept, event)
		}
	}
	s.textEvents = kept
}

// removePosDeviceLocked удаляет кассу вместе с её журналом. Вызывается под s.mu.
func (s *Server) removePosDeviceLocked(uid string) bool {
	for i, device := range s.store.PosDevices {
		if device.UID != uid {
			continue
		}
		if s.nodeUnavailable(device.NodeUID) {
			return false
		}
		s.store.PosDevices = append(s.store.PosDevices[:i], s.store.PosDevices[i+1:]...)
		s.dropPosSamplesLocked(PosSourceAccessPoint(uid))
		return true
	}
	return false
}
