package fakengp

import (
	"strings"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// embeddedStorageModels — модели с embeddedStorageRef NVR из пакета драйверов; подделка .rep не читает.
// /opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:338-359 (Virtual), :420-457 (Virtual IP server),
// :460-481 (ExternalArchive), :485-505 (ExternalArchive muted), :508-541 (TestDevice), :545-566 (generic).
var embeddedStorageModels = map[string]map[string]bool{
	"Virtual": {
		"Virtual": true, "Virtual IP server": true, "ExternalArchive": true,
		"ExternalArchive muted": true, "TestDevice": true, "generic": true,
	},
}

func hasEmbeddedStorageModel(camera Camera) bool {
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	return embeddedStorageModels[vendor][model]
}

// Стенд: docs/dev-notes/работа/stand_edge.out.txt:24-30 — один EmbeddedStorage.0 с четырьмя свойствами.
func newEmbeddedStorage(camera Camera) EmbeddedStorage {
	return EmbeddedStorage{
		Unit: Unit{
			UID:      camera.DeviceUID + "/EmbeddedStorage.0",
			Kind:     "embeddedStorage",
			ParentID: camera.DeviceUID,
			Props: map[string]any{
				"display_name": "", "enabled": false, "cacheDepth": int32(0), "cacheUpdatePeriod": int32(0),
			},
		},
		DeviceUID:   camera.DeviceUID,
		AccessPoint: camera.DeviceUID + "/MultimediaStorage.0",
		NodeUID:     camera.NodeUID,
	}
}

func embeddedStorageUIDFromAP(accessPoint string) string {
	const marker = "/MultimediaStorage."
	position := strings.LastIndex(accessPoint, marker)
	if position < 0 || !strings.Contains(accessPoint[:position], "/DeviceIpint.") {
		return ""
	}
	id := accessPoint[position+len(marker):]
	if id == "" || strings.Contains(id, "/") {
		return ""
	}
	return accessPoint[:position] + "/EmbeddedStorage." + id
}

func embeddedStorageIntProperty(props map[string]any, name string) int32 {
	switch value := props[name].(type) {
	case int32:
		return value
	case float64:
		return int32(value)
	default:
		return 0
	}
}

func embeddedStorageRange(min, max int32) *configpb.PropertyDescriptor_RangeConstraint {
	return &configpb.PropertyDescriptor_RangeConstraint{RangeConstraint: &configpb.RangeConstraint{
		Min:     &configpb.RangeConstraint_MinInt{MinInt: min},
		Max:     &configpb.RangeConstraint_MaxInt{MaxInt: max},
		Default: &configpb.RangeConstraint_DefaultInt{DefaultInt: 0},
	}}
}

// Стенд: docs/dev-notes/работа/stand_edge.out.txt:28,409-412 — полные дескрипторы и readonly без CAMERA_ACCESS_FULL.
func embeddedStorageUnit(storage EmbeddedStorage, camera Camera, properties, readonly, hidden bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:         storage.UID,
		Type:        "EmbeddedStorage",
		AccessPoint: storage.AccessPoint,
		ConfigName:  storage.DeviceUID,
		ConfigEtag:  camera.ConfigETag,
	}
	if hidden {
		return unit
	}
	id, _ := camera.Props["identifier"].(string)
	if id == "" {
		id = camera.DeviceDisplayID
	}
	unit.DisplayId = id + ".0"
	unit.DisplayName = storage.Name
	if enabled(storage.Props) {
		unit.Status = configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	} else {
		unit.Status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
	}
	if !properties {
		return unit
	}
	unit.Properties = []*configpb.PropertyDescriptor{
		{
			Id: "display_name", Name: "Name", Description: "Embedded storage name.", Type: "string",
			Readonly: readonly, Value: &configpb.PropertyDescriptor_ValueString{ValueString: storage.Name},
		},
		{
			Id: "enabled", Name: "Enable", Description: "Enable embedded storage.", Type: "bool",
			Readonly: readonly, Value: &configpb.PropertyDescriptor_ValueBool{ValueBool: enabled(storage.Props)},
		},
		{
			Id: "cacheDepth", Name: "Cache depth", Type: "int32", Readonly: readonly,
			Value:       &configpb.PropertyDescriptor_ValueInt32{ValueInt32: embeddedStorageIntProperty(storage.Props, "cacheDepth")},
			Constraints: embeddedStorageRange(0, 365),
		},
		{
			Id: "cacheUpdatePeriod", Name: "Cache update period", Type: "int32", Readonly: readonly,
			Value:       &configpb.PropertyDescriptor_ValueInt32{ValueInt32: embeddedStorageIntProperty(storage.Props, "cacheUpdatePeriod")},
			Constraints: embeddedStorageRange(0, 86400),
		},
	}
	return unit
}

// Стенд: docs/dev-notes/работа/stand_edge.out.txt:175-176 — factory предлагает включённое хранилище только после removed.
func embeddedStorageFactory() *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{Type: "EmbeddedStorage", Properties: []*configpb.PropertyDescriptor{
		intProperty("display_id", 0), stringProperty("display_name", ""), boolProperty("enabled", true),
		intProperty("cacheUpdatePeriod", 0), intProperty("cacheDepth", 0),
	}}
}

func (st *Store) embeddedStorageIndex(uid string) (int, bool) {
	for i := range st.EmbeddedStorages {
		if st.EmbeddedStorages[i].UID == uid {
			return i, true
		}
	}
	return -1, false
}

func (st *Store) embeddedDeviceIndex(deviceUID string) (int, bool) {
	for i := range st.EmbeddedStorages {
		if st.EmbeddedStorages[i].DeviceUID == deviceUID {
			return i, true
		}
	}
	return -1, false
}

func (st *Store) deviceCameraIndex(deviceUID string) (int, bool) {
	for i := range st.Cameras {
		if st.Cameras[i].DeviceUID == deviceUID {
			return i, true
		}
	}
	return -1, false
}

func validEmbeddedStorageProperties(unit *configpb.Unit) bool {
	// Стенд: docs/dev-notes/работа/stand_edge.out.txt:62-72 — выход за диапазон отклоняет всю правку.
	for _, property := range unit.GetProperties() {
		value, ok := property.GetValue().(*configpb.Property_ValueInt32)
		if !ok {
			continue
		}
		switch property.GetId() {
		case "cacheDepth":
			if value.ValueInt32 < 0 || value.ValueInt32 > 365 {
				return false
			}
		case "cacheUpdatePeriod":
			if value.ValueInt32 < 0 || value.ValueInt32 > 86400 {
				return false
			}
		}
	}
	return true
}

func applyEmbeddedStorageProperties(storage *EmbeddedStorage, unit *configpb.Unit) {
	// Стенд: docs/dev-notes/работа/stand_edge.out.txt:74-77 — неизвестное свойство молча принимается.
	for name, value := range creationProps(unit) {
		switch name {
		case "display_name", "enabled", "cacheDepth", "cacheUpdatePeriod":
			storage.Props[name] = value
		}
	}
	if name, ok := storage.Props["display_name"].(string); ok {
		storage.Name = name
		storage.Unit.Name = name
	}
}

func (s *Server) publishEmbeddedStorageTopology(accessPoint string, action eventspb.ConfigChangedEvent_ChangeAction) {
	archiveAction := eventspb.ArchiveChangedEvent_CHANGED
	componentAction := eventspb.ComponentChangedEvent_CHANGED
	if action == eventspb.ConfigChangedEvent_ADDED {
		archiveAction = eventspb.ArchiveChangedEvent_ADDED
		componentAction = eventspb.ComponentChangedEvent_ADDED
	} else if action == eventspb.ConfigChangedEvent_REMOVED {
		archiveAction = eventspb.ArchiveChangedEvent_REMOVED
		componentAction = eventspb.ComponentChangedEvent_REMOVED
	}
	// Стенд: docs/dev-notes/работа/stand_edge.out.txt:39-46,185-186,228-234 — Archive и Component по точке хранилища.
	s.PublishEvent(newArchiveChangedEvent(accessPoint, archiveAction))
	s.PublishEvent(newComponentChangedEvent(accessPoint, componentAction))
}

func (s *Server) finishEmbeddedStorageChange(cameraIndex int, action eventspb.ConfigChangedEvent_ChangeAction) {
	camera := s.store.Cameras[cameraIndex]
	// Стенд: docs/dev-notes/работа/stand_edge.out.txt:39-46 — два ConfigChangedEvent пакета DeviceIpint и CameraChangedEvent.
	for _, event := range s.store.finishCameraChange(cameraIndex, true) {
		s.PublishEvent(event)
	}
	s.publishEmbeddedStorageTopology(camera.DeviceUID+"/MultimediaStorage.0", action)
}

func (s *Server) addEmbeddedStorageLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	cameraIndex, ok := s.store.deviceCameraIndex(parent.GetUid())
	if !ok || s.opts.NoDeviceSetup || s.opts.NoCameraFullAccess || s.nodeUnavailable(s.store.Cameras[cameraIndex].NodeUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	if _, exists := s.store.embeddedDeviceIndex(parent.GetUid()); exists || !validEmbeddedStorageProperties(child) {
		// Стенд: docs/dev-notes/работа/stand_edge.out.txt:166-170 — duplicate added отклоняет родителя DeviceIpint без событий.
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	camera := &s.store.Cameras[cameraIndex]
	storageUID := parent.GetUid() + "/EmbeddedStorage.0"
	if !hasEmbeddedStorageModel(*camera) {
		// Стенд: docs/dev-notes/работа/stand_edge.out.txt:289-300 — uid в added есть, объекта нет, пакет и камера меняются.
		resp.Added = append(resp.Added, storageUID)
		for _, event := range s.store.finishCameraChange(cameraIndex, true) {
			s.PublishEvent(event)
		}
		return
	}
	storage := newEmbeddedStorage(*camera)
	applyEmbeddedStorageProperties(&storage, child)
	s.store.EmbeddedStorages = append(s.store.EmbeddedStorages, storage)
	s.configIdx = nil
	resp.Added = append(resp.Added, storageUID)
	s.finishEmbeddedStorageChange(cameraIndex, eventspb.ConfigChangedEvent_ADDED)
}

func (s *Server) changeEmbeddedStorageLocked(unit *configpb.Unit) (handled, success bool) {
	index, ok := s.store.embeddedStorageIndex(unit.GetUid())
	if !ok {
		return false, false
	}
	storage := &s.store.EmbeddedStorages[index]
	cameraIndex, ok := s.store.deviceCameraIndex(storage.DeviceUID)
	if !ok || s.opts.NoDeviceSetup || s.opts.NoCameraFullAccess || s.nodeUnavailable(storage.NodeUID) {
		return true, false
	}
	if !validEmbeddedStorageProperties(unit) {
		return true, false
	}
	wasEnabled := enabled(storage.Props)
	applyEmbeddedStorageProperties(storage, unit)
	s.finishEmbeddedStorageChange(cameraIndex, eventspb.ConfigChangedEvent_CHANGED)
	if value, present := changeBoolProperty(unit, "enabled"); present && value != wasEnabled {
		// Стенд: docs/dev-notes/работа/stand_edge.out.txt:131-145 — включение даёт кэшируемое ObjectActivatedEvent,
		// выключение снимает его парой WithdrawCachedEvent (:143-145).
		if value {
			s.PublishCachedEvent(objectActivatedCacheTag(storage.AccessPoint), newObjectActivatedEvent(storage.AccessPoint, storage.NodeUID, true))
		} else if s.withdrawActivated(storage.AccessPoint, storage.NodeUID, false) == 0 {
			// Подделка не кладёт состояния в кэш при загрузке набора и создании (стенд кладёт:
			// stand_edge.out.txt:120-126). Тогда хранилище, включённое в наборе, без тега: шлём обычное событие.
			s.PublishEvent(newObjectActivatedEvent(storage.AccessPoint, storage.NodeUID, false))
		}
	}
	return true, true
}

func (s *Server) removeEmbeddedStorageLocked(uid string) bool {
	index, ok := s.store.embeddedStorageIndex(uid)
	if !ok {
		return false
	}
	storage := s.store.EmbeddedStorages[index]
	cameraIndex, ok := s.store.deviceCameraIndex(storage.DeviceUID)
	if !ok || s.opts.NoDeviceSetup || s.opts.NoCameraFullAccess || s.nodeUnavailable(storage.NodeUID) {
		return false
	}
	s.store.EmbeddedStorages = append(s.store.EmbeddedStorages[:index], s.store.EmbeddedStorages[index+1:]...)
	s.configIdx = nil
	s.finishEmbeddedStorageChange(cameraIndex, eventspb.ConfigChangedEvent_REMOVED)
	// Стенд: docs/dev-notes/работа/stand_edge.out.txt:195-197 — удаление снимает состояние хранилища.
	s.withdrawActivated(storage.AccessPoint, storage.NodeUID, false)
	return true
}

func (s *Server) takeDeviceEmbeddedStorageLocked(deviceUID string) (EmbeddedStorage, bool) {
	index, ok := s.store.embeddedDeviceIndex(deviceUID)
	if !ok {
		return EmbeddedStorage{}, false
	}
	storage := s.store.EmbeddedStorages[index]
	s.store.EmbeddedStorages = append(s.store.EmbeddedStorages[:index], s.store.EmbeddedStorages[index+1:]...)
	s.configIdx = nil
	return storage, true
}
