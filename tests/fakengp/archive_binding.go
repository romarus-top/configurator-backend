package fakengp

import (
	"encoding/base32"
	"strings"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// defaultArchiveAP читает явную связь канала; у старых наборов её заменяет archiveId камеры.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:71.
func (s *Server) defaultArchiveAP(camera Camera) string {
	if value, ok := camera.ChannelProps["default_archive"].(string); ok {
		return value
	}
	if uid, ok := camera.Props["archiveId"].(string); ok && uid != "" {
		return uid + "/MultimediaStorage"
	}
	return ""
}

func (s *Server) setDefaultArchive(camera *Camera, accessPoint string) {
	if camera.ChannelProps == nil {
		camera.ChannelProps = map[string]any{}
	}
	camera.ChannelProps["default_archive"] = accessPoint
	if uid, ok := strings.CutSuffix(accessPoint, "/MultimediaStorage"); ok {
		camera.Props["archiveId"] = uid
	}
	s.store.byUID[camera.UID] = camera.Unit
}

func (s *Server) bindingIsDefault(binding Binding) bool {
	for _, camera := range s.store.Cameras {
		if camera.VideoAP != binding.CameraRef {
			continue
		}
		if accessPoint := s.defaultArchiveAP(camera); accessPoint != "" {
			return accessPoint == binding.StorageUID+"/MultimediaStorage"
		}
		break
	}
	// Стенд: docs/dev-notes/стенд-2.1-пробы.md:71 — до явного default_archive основной является первая привязка.
	for _, candidate := range s.store.Bindings {
		if candidate.CameraRef == binding.CameraRef {
			return candidate.StorageUID == binding.StorageUID
		}
	}
	return false
}

// bindingSourceAccessPoint — стабильная точка видеодорожки привязки. Она сохраняется после перепривязки.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:57-58. Конкретный UUID источника подделка заменяет base32 точки камеры.
// UNVERIFIED: алгоритм имени src.* у NGP не воспроизводится; внешний смысл — непрозрачная точка доступа.
func bindingSourceAccessPoint(binding Binding) string {
	id := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(binding.CameraRef))
	return binding.StorageUID + "/Sources/src." + id
}

func (s *Server) removeArchiveContextLocked(uid string) bool {
	for i, binding := range s.store.Bindings {
		if archiveContextUID(binding.StorageUID, binding.CameraRef) != uid {
			continue
		}
		storage, ok := s.storageByUID(binding.StorageUID)
		if !ok {
			return false
		}
		wasDefault := s.bindingIsDefault(binding)
		s.store.Bindings = append(s.store.Bindings[:i], s.store.Bindings[i+1:]...)
		if wasDefault {
			for _, cameraIndex := range s.store.Cameras {
				if cameraIndex.VideoAP != binding.CameraRef {
					continue
				}
				for _, remaining := range s.store.Bindings {
					if remaining.CameraRef == binding.CameraRef {
						s.setDefaultArchive(&s.store.Cameras[i], remaining.StorageUID+"/MultimediaStorage")
						break
					}
				}
				break
			}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1216-1224 — контекст удаляется из пакета хранилища.
		s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
		return true
	}
	return false
}

func (s *Server) makeDomainArchiveBindings(camera Camera) []*domainpb.ArchiveBinding {
	var result []*domainpb.ArchiveBinding
	for _, binding := range s.store.Bindings {
		if binding.CameraRef != camera.VideoAP {
			continue
		}
		storage, ok := s.storageByUID(binding.StorageUID)
		if !ok {
			continue
		}
		accessPoint := storage.UID + "/MultimediaStorage"
		storageType := domainpb.EStorageType_ST_BLOCK
		if storage.Props["storage_type"] == "object" {
			storageType = domainpb.EStorageType_ST_OBJECT
		}
		prerecord := int32(0)
		switch value := binding.Props["prerecord_sec"].(type) {
		case int32:
			prerecord = value
		case float64:
			prerecord = int32(value)
		}
		item := &domainpb.ArchiveBinding{
			Name: camera.VideoAP, Storage: accessPoint,
			Archive: &domainpb.Archive{
				AccessPoint: accessPoint, DisplayName: storage.Name, Enabled: enabled(storage.Props), StorageType: storageType,
			},
			IsDefault:      s.bindingIsDefault(binding),
			IsPermanent:    boolValue("constant_recording", binding.Props["constant_recording"]),
			HasLiveSources: true,
			Sources: []*domainpb.StorageSource{{
				AccessPoint: bindingSourceAccessPoint(binding), Storage: accessPoint,
				Binding: archiveContextUID(binding.StorageUID, binding.CameraRef), MediaSource: camera.VideoAP,
				Origin: camera.VideoAP, Mimetype: "video/vc-raw", Prerecording: prerecord * 1000,
			}},
		}
		if origin, _ := binding.Props["origin"].(string); origin != "" && boolValue("replicaSrc", binding.Props["replicaSrc"]) {
			// Стенд: docs/dev-notes/работа/stand_p21_edge.out.txt:63-67 — живая дорожка остаётся, добавляется BackupSource.
			item.HasReplicaSources = true
			item.OriginStorage = wrapperspb.String(origin)
			for _, replication := range s.store.Replications {
				if replication.StorageUID == binding.StorageUID && replication.CameraRef == binding.CameraRef {
					item.Sources = append(item.Sources, &domainpb.StorageSource{
						AccessPoint: replication.BackupSource, Storage: accessPoint, Binding: replication.UID,
						MediaSource: camera.VideoAP, Origin: camera.VideoAP, Mimetype: "video/h264",
						OriginStorageSource: replication.Origin + "/Sources/src.0",
					})
				}
			}
		}
		result = append(result, item)
	}
	return result
}
