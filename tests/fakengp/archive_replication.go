package fakengp

import (
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func replicationUID(storageUID, cameraRef string) string {
	return strings.Replace(archiveContextUID(storageUID, cameraRef), "/ArchiveContext.", "/Replication.", 1)
}

// replicationBackupSourceAP — точка BackupSource дорожки реплики.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:85; NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3334-3343.
// UNVERIFIED: имя backup.* выбрано подделкой; вызывающий получает его только из топологии и не разбирает.
func replicationBackupSourceAP(storageUID, cameraRef string) string {
	return strings.Replace(bindingSourceAccessPoint(Binding{StorageUID: storageUID, CameraRef: cameraRef}), "/Sources/src.", "/Sources/backup.", 1)
}

// addReplicationLocked создаёт независимую репликацию камеры. Для object on-demand живой ArchiveContext
// остаётся, а его привязка дополняется источником реплики.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:80-85; NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1864-1934.
func (s *Server) addReplicationLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	storage, ok := s.storageByUID(parent.GetUid())
	if !ok {
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "archive is not found")
		return
	}
	cameraRef := changeStringProperty(child, "camera_ref")
	origin := changeStringProperty(child, "replication_archive")
	cameraKnown := false
	for _, camera := range s.store.Cameras {
		cameraKnown = cameraKnown || camera.VideoAP == cameraRef
	}
	if !cameraKnown || origin == "" {
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "camera or replication archive is not found")
		return
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1875-1905 — источник ищется по точке архива и должен
	// иметь привязку этой камеры; встроенный архив — точка <устройство>/MultimediaStorage.N.
	if !s.replicationOriginKnown(origin, cameraRef) {
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "replication archive not found: "+origin)
		return
	}
	for _, replication := range s.store.Replications {
		if replication.StorageUID == storage.UID && replication.CameraRef == cameraRef {
			addChangeFailureProps(resp, child, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "context already exists", "camera_ref")
			return
		}
	}
	props := creationProps(child)
	if _, exists := props["specific_fps"]; !exists {
		props["specific_fps"] = float64(0)
	}
	if _, exists := props["day_depth"]; !exists {
		props["day_depth"] = int32(0)
	}
	uid := replicationUID(storage.UID, cameraRef)
	s.store.Replications = append(s.store.Replications, Replication{
		UID: uid, StorageUID: storage.UID, CameraRef: cameraRef, Origin: origin,
		BackupSource: replicationBackupSourceAP(storage.UID, cameraRef), Props: props,
	})
	for i := range s.store.Bindings {
		binding := &s.store.Bindings[i]
		if binding.StorageUID == storage.UID && binding.CameraRef == cameraRef {
			binding.Props["replicaSrc"] = true
			binding.Props["origin"] = origin
		}
	}
	resp.Added = append(resp.Added, uid)
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
}

func (s *Server) changeReplicationLocked(unit *configpb.Unit) bool {
	for i := range s.store.Replications {
		replication := &s.store.Replications[i]
		if replication.UID != unit.GetUid() {
			continue
		}
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:84-85 — specific_fps принимается без проверки диапазона.
		for name, value := range creationProps(unit) {
			replication.Props[name] = value
		}
		if storage, ok := s.storageByUID(replication.StorageUID); ok {
			s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
		}
		return true
	}
	return false
}

// removeReplicationLocked не восстанавливает и не удаляет живой контекст.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:84; NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:2786-2806.
func (s *Server) removeReplicationLocked(uid string) bool {
	for i, replication := range s.store.Replications {
		if replication.UID != uid {
			continue
		}
		s.store.Replications = append(s.store.Replications[:i], s.store.Replications[i+1:]...)
		for j := range s.store.Bindings {
			binding := &s.store.Bindings[j]
			if binding.StorageUID == replication.StorageUID && binding.CameraRef == replication.CameraRef {
				delete(binding.Props, "replicaSrc")
				delete(binding.Props, "origin")
			}
		}
		if storage, ok := s.storageByUID(replication.StorageUID); ok {
			s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
		}
		return true
	}
	return false
}

func replicationUnit(replication Replication, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{Uid: replication.UID, Type: "Replication", DisplayId: replication.CameraRef}
	if !properties {
		return unit
	}
	unit.Properties = []*configpb.PropertyDescriptor{
		stringProperty("camera_ref", replication.CameraRef),
		stringProperty("replication_archive", replication.Origin),
		boolProperty("constant_replication", boolValue("constant_replication", replication.Props["constant_replication"])),
	}
	if value, ok := replication.Props["specific_fps"].(float64); ok {
		unit.Properties = append(unit.Properties, doubleProperty("specific_fps", value))
	}
	switch value := replication.Props["day_depth"].(type) {
	case int32:
		unit.Properties = append(unit.Properties, intProperty("day_depth", value))
	case float64:
		unit.Properties = append(unit.Properties, intProperty("day_depth", int32(value)))
	}
	return unit
}

func (s *Server) replicationByUID(uid string) (Replication, bool) {
	for _, replication := range s.store.Replications {
		if replication.UID == uid {
			return replication, true
		}
	}
	return Replication{}, false
}

func (s *Server) replicationOriginKnown(origin, cameraRef string) bool {
	for _, binding := range s.store.Bindings {
		if binding.CameraRef == cameraRef && binding.StorageUID+"/MultimediaStorage" == origin {
			return true
		}
	}
	for _, embedded := range s.store.EmbeddedStorages {
		if embedded.AccessPoint != origin {
			continue
		}
		for _, camera := range s.store.Cameras {
			if camera.VideoAP == cameraRef && camera.DeviceUID == embedded.DeviceUID {
				return true
			}
		}
	}
	return false
}
