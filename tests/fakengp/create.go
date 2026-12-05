package fakengp

import (
	"sort"
	"strconv"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func (s *Server) addCreationLocked(resp *configpb.ChangeConfigResponse, parent *configpb.Unit, force bool) bool {
	children := parent.GetUnits()
	if len(children) == 0 {
		return false
	}
	switch children[0].GetType() {
	case "MultimediaStorage", "ArchiveVolume", "ArchiveContext", "Replication":
		// Б2-2: без FEATURE_ACCESS_ARCHIVES_SETUP PrepareAddUnit ArchiveConfigurator отвечает false
		// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1026-1027), другого конфигуратора нет, и
		// при force_add_units ребёнок уходит в failed, без флага — молча пропускается
		// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2707-2733). Стенд — оба случая:
		// docs/dev-notes/работа/stand_b2_rights.out.txt (проба -b2, случаи 1–3).
		if s.opts.NoArchiveSetup {
			if force {
				for _, child := range children {
					addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "No suitable configurator found")
				}
			}
			return true
		}
	}
	switch children[0].GetType() {
	case "DeviceIpint":
		for _, child := range children {
			s.addDeviceLocked(resp, parent, child)
		}
	case "MultimediaStorage":
		for _, child := range children {
			s.addStorageLocked(resp, parent, child)
		}
	case "ArchiveVolume":
		for _, child := range children {
			s.addVolumeLocked(resp, parent, child)
		}
	case "Streaming":
		for _, child := range children {
			s.addStreamLocked(resp, parent, child)
		}
	case "EmbeddedStorage":
		for _, child := range children {
			s.addEmbeddedStorageLocked(resp, parent, child)
		}
	case "ArchiveContext":
		for _, child := range children {
			s.addArchiveContextLocked(resp, parent, child)
		}
	case "Replication":
		for _, child := range children {
			s.addReplicationLocked(resp, parent, child)
		}
	default:
		return false
	}
	return true
}

func changeBoolProperty(unit *configpb.Unit, id string) (bool, bool) {
	for _, property := range unit.GetProperties() {
		if property.GetId() == id {
			value, ok := property.GetValue().(*configpb.Property_ValueBool)
			return value != nil && value.ValueBool, ok
		}
	}
	return false, false
}

func changeUint64Property(unit *configpb.Unit, id string) uint64 {
	for _, property := range unit.GetProperties() {
		if property.GetId() == id {
			if value, ok := property.GetValue().(*configpb.Property_ValueUint64); ok {
				return value.ValueUint64
			}
		}
	}
	return 0
}

func changeInt32Property(unit *configpb.Unit, id string, fallback int32) int32 {
	for _, property := range unit.GetProperties() {
		if property.GetId() == id {
			if value, ok := property.GetValue().(*configpb.Property_ValueInt32); ok {
				return value.ValueInt32
			}
		}
	}
	return fallback
}

func creationProps(child *configpb.Unit) map[string]any {
	props := map[string]any{}
	for _, property := range child.GetProperties() {
		switch value := property.GetValue().(type) {
		case *configpb.Property_ValueString:
			props[property.GetId()] = value.ValueString
		case *configpb.Property_ValueBool:
			props[property.GetId()] = value.ValueBool
		case *configpb.Property_ValueInt32:
			props[property.GetId()] = value.ValueInt32
		case *configpb.Property_ValueInt64:
			props[property.GetId()] = value.ValueInt64
		case *configpb.Property_ValueUint64:
			props[property.GetId()] = value.ValueUint64
		case *configpb.Property_ValueDouble:
			props[property.GetId()] = value.ValueDouble
		}
	}
	return props
}

// fakeDriverModels — пары vendor/model, которые знает пакет драйверов подделки. Axis — из каталога
// моделей вида камеры (allOf схемы camera в internal/kinds/data/kinds.json, с контракта 0.30.0;
// до него — GET /reference → deviceModels): мастер WebUI предлагает только его пары, и без них
// «Добавить устройства» на подделке не создал бы ни одной камеры.
var fakeDriverModels = map[string]map[string]bool{
	"ACME": {"Camera1": true},
	"Axis": {"P3245-LV": true, "M3067-P": true, "A1001": true, "Q1656": true},
	// Hikvision — из того же каталога: newCam тестов consolem (../consolem/tests/api-devices.js:64-65) создаёт
	// камеру с парой Hikvision/DS-2CD2143G2; после В-124 она доходит до ChangeConfig (строка api-devices.js:123).
	"Hikvision": {"DS-2CD2143G2": true, "DS-2CD2347G2": true, "DS-2DE7220IW-AE": true},
	// /opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:338-359,388-419,420-457,460-481,485-505,508-541,545-566.
	"Virtual": {
		"Virtual": true, "Virtual several streams": true, "Virtual IP server": true,
		"ExternalArchive": true, "ExternalArchive muted": true, "TestDevice": true, "generic": true,
	},
}

func (s *Server) addDeviceLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	nodeUID := strings.TrimPrefix(parent.GetUid(), "hosts/")
	if s.nodeUnavailable(nodeUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:306-310 — PrepareAddUnit разбирает archiveBinding
	// как имя точки доступа хранилища «<uid хранилища>/MultimediaStorage» (перечисление factory,
	// IpintConfiguratorHelper.cpp:686-697). Иное значение не проходит, и ChangeConfig отвечает
	// «No suitable configurator found» (ConfigurationService.cpp:2726-2741) до любых изменений.
	archiveUID := ""
	if binding := changeStringProperty(child, "archiveBinding"); binding != "" {
		var ok bool
		if archiveUID, ok = strings.CutSuffix(binding, "/MultimediaStorage"); !ok || archiveUID == "" {
			addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "No suitable configurator found")
			return
		}
	}
	vendor := changeStringProperty(child, "vendor")
	model := changeStringProperty(child, "model")
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:926-960 и
	// ../ngp.axxon/BL/NativeBL/IpintChangeBrandModel.cpp:13-40 — пара vendor/model выбирается в factory.
	if !fakeDriverModels[vendor][model] {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "model is not found")
		return
	}
	id := changeStringProperty(child, "display_id")
	if id == "" {
		id = s.nextDeviceID(nodeUID)
	}
	deviceUID := parent.GetUid() + "/DeviceIpint." + id
	name := changeStringProperty(child, "display_name")
	if name == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2179-2201 — пустое имя заменяется стандартным.
		name = "IP camera " + id
	}

	// Стенд (З1-1): display_id, занятый на узле, — failed родителя Node без кода, «fanout request has failed»,
	// старый пакет цел, событий нет (docs/dev-notes/работа/stand_z1.out.txt:668-672). Задержку стенда 13,6 с
	// подделка не повторяет.
	if s.deviceExists(deviceUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	address := changeStringProperty(child, "address")
	if address == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:143-156 — адрес по умолчанию.
		address = "0.0.0.0"
	}
	enabled, present := changeBoolProperty(child, "enabled")
	if !present {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeBrandModel.cpp:35-37 — enabled по умолчанию true.
		enabled = true
	}
	cameraProps := map[string]any{
		"identifier": id,
		"vendor":     vendor,
		"model":      model,
		"ip":         address,
		"port":       changeInt32Property(child, "port", 80),
		"enabled":    enabled,
		"serverId":   nodeUID,
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:617-620,978-1008 — режим читается, только если задан
	// archiveBinding; пустая строка — без записи, неизвестный — INVALID_ARGUMENT (стенд:
	// docs/dev-notes/работа/stand_p21_motion.out.txt). Встроенный детектор (on_motion/embedded) не моделируется.
	recording := changeStringProperty(child, "recordingMode")
	if archiveUID == "" {
		recording = ""
	}
	switch recording {
	case "", "on_motion":
	case "always":
		cameraProps["recordMode"] = "always"
	default:
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "Unknown recording mode provided: "+recording)
		return
	}
	channelUID := deviceUID + "/VideoChannel.0"
	videoAP := deviceUID + "/SourceEndpoint.video:0:0"
	streamUID := channelUID + "/Streaming.0"
	cameraUnit := Unit{UID: videoAP, Kind: "camera", Name: name, ParentID: nodeUID, Props: cameraProps, Link: "offline"}
	streamUnit := Unit{
		UID: streamUID, Kind: "stream", Name: "Основной поток", ParentID: videoAP,
		Props: map[string]any{"streamId": "0", "res": "1920x1080", "fps": float64(25), "codec": "H.264", "enabled": true},
	}
	camera := Camera{
		Unit: cameraUnit, DeviceUID: deviceUID, VideoAP: videoAP, NodeUID: nodeUID,
		GroupIDs: []string{defaultGroupID}, DeviceProps: creationProps(child),
		ChannelProps: map[string]any{"display_name": name},
		Streams:      []Stream{{Unit: streamUnit, Number: 1, FPS: 25, Res: "1920x1080", Codec: "H.264", Enabled: true}},
		ConfigETag:   s.store.nextETag(deviceUID),
	}
	if archiveUID != "" {
		if _, ok := s.storageByUID(archiveUID); !ok {
			addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "archive is not found")
			return
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:978-1055,1176-1196 — ArchiveContext создаётся вместе с каналами.
		cameraProps["archiveId"] = archiveUID
		s.store.Bindings = append(s.store.Bindings, Binding{StorageUID: archiveUID, CameraRef: videoAP, Props: bindingProperties(cameraProps)})
	}
	s.store.Cameras = append(s.store.Cameras, camera)
	embedded, hasEmbedded := EmbeddedStorage{}, false
	if hasEmbeddedStorageModel(camera) {
		// Стенд: docs/dev-notes/работа/stand_edge.out.txt:6-21,24-30 — модельное хранилище создаётся вместе с устройством.
		embedded, hasEmbedded = newEmbeddedStorage(camera), true
		s.store.EmbeddedStorages = append(s.store.EmbeddedStorages, embedded)
	}
	s.store.Units = append(s.store.Units, cameraUnit, streamUnit)
	s.store.byUID[videoAP] = cameraUnit
	s.store.byUID[streamUID] = streamUnit
	s.store.byServer[nodeUID] = append(s.store.byServer[nodeUID], cameraUnit)
	s.store.Memberships = append(s.store.Memberships, Membership{GroupID: defaultGroupID, VideoAP: videoAP})
	if s.configIdx != nil {
		s.configIdx.addCamera(&s.store.Cameras[len(s.store.Cameras)-1])
		if hasEmbedded {
			s.configIdx.addEmbeddedStorage(&s.store.EmbeddedStorages[len(s.store.EmbeddedStorages)-1])
		}
		for i := range s.store.Bindings {
			if s.store.Bindings[i].CameraRef == videoAP {
				s.configIdx.addBinding(&s.store.Bindings[i])
			}
		}
		s.configIdxFP = configFingerprint(s.store)
	}
	resp.Added = append(resp.Added, deviceUID)
	s.PublishEvent(newConfigChangedEvent(deviceUID, nodeUID, eventspb.ConfigChangedEvent_ADDED, camera.ConfigETag))
	s.PublishEvent(newCameraChangedEvent(videoAP, eventspb.CameraChangedEvent_ADDED))
	if hasEmbedded {
		s.PublishEvent(newArchiveChangedEvent(embedded.AccessPoint, eventspb.ArchiveChangedEvent_ADDED))
	}
	s.PublishEvent(newComponentChangedEvent(streamAccessPoint(camera, camera.Streams[0]), eventspb.ComponentChangedEvent_ADDED))
	if hasEmbedded {
		s.PublishEvent(newComponentChangedEvent(embedded.AccessPoint, eventspb.ComponentChangedEvent_ADDED))
	}
	if recording == "on_motion" {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1113-1133 — детектор движения и макрос записи
		// создаются вместе с устройством; макросов у подделки нет. Имя — как на стенде (stand_p21_motion.out.txt).
		s.addDetectorLocked(camera, "MotionDetection", "Motion detector", map[string]any{"detectorKind": "motion"})
	}
}

func (s *Server) deviceExists(deviceUID string) bool {
	for _, camera := range s.store.Cameras {
		if camera.DeviceUID == deviceUID {
			return true
		}
	}
	return false
}

func (s *Server) nextDeviceID(nodeUID string) string {
	maxID := 0
	for _, camera := range s.store.Cameras {
		if camera.NodeUID != nodeUID {
			continue
		}
		id, _ := camera.Props["identifier"].(string)
		if n, err := strconv.Atoi(id); err == nil && n > maxID {
			maxID = n
		}
	}
	// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:511-554 — SuggestObjectId выбирает максимум того же типа на узле плюс один.
	return strconv.Itoa(maxID + 1)
}

func (s *Server) addStorageLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	nodeUID := strings.TrimPrefix(parent.GetUid(), "hosts/")
	if s.nodeUnavailable(nodeUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	color := changeStringProperty(child, "color")
	if color == "" {
		color = "archive-" + strconv.Itoa(len(s.store.Storages)+1)
	}
	uid := parent.GetUid() + "/MultimediaStorage." + color
	// Стенд (З1-1): занятый color — тот же отказ, что у занятого display_id устройства, ~16 с
	// (docs/dev-notes/работа/stand_z1.out.txt:687-688).
	if _, taken := s.storageByUID(uid); taken {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	storageType := changeStringProperty(child, "storage_type")
	if storageType == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3683-3699 — storage_type по умолчанию block.
		storageType = "block"
	}
	name := changeStringProperty(child, "display_name")
	props := creationProps(child)
	props["color"] = color
	props["storage"] = storageType
	props["storage_type"] = storageType
	props["retentionDays"] = changeInt32Property(child, "day_depth", 0)
	props["day_depth"] = changeInt32Property(child, "day_depth", 0)
	props["enabled"] = true
	unit := Unit{UID: uid, Kind: "archive.local", Name: name, ParentID: nodeUID, Props: props}
	storage := Storage{Unit: unit, NodeUID: nodeUID}
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2720-2729 и
	// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3680-3701 — вложенный added тома при создании хранилища игнорируется.
	s.store.Storages = append(s.store.Storages, storage)
	s.rememberStorageCreated(storage)
	s.store.Units = append(s.store.Units, unit)
	s.store.byUID[uid] = unit
	resp.Added = append(resp.Added, uid)
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_ADDED)
}

func (s *Server) addVolumeLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	storage, ok := s.storageByUID(parent.GetUid())
	if !ok {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1000-1013 — пакет хранилища уже должен быть загружен.
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "storage is not found")
		return
	}
	if s.nodeUnavailable(storage.NodeUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	settings := readVolumeSettings(child)
	if !settings.hasType {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1322-1328 — без volume_type том не создаётся.
		addChangeFailureProps(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "undefined volume_type!", "volume_type")
		return
	}
	volumeType := settings.volumeType
	if volumeType == "local" || volumeType == "remote" {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1322-1324 — старая схема block-тома.
		volumeType = "block"
	}
	if object := storage.Props["storage_type"] == "object"; object != (volumeType == "object") {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1323-1328 (block-хранилище), :1591-1594 (object);
		// стенд 2026-12-02: object-том в block-хранилище — docs/dev-notes/приёмка-2.1-находки.md, ПС-2.
		text := "undefined volume_type!"
		if object {
			text = "undefined volume_type"
		}
		addChangeFailureProps(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, text, "volume_type")
		return
	}
	path := settings.path
	if path == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1363-1367; на стенде —
		// stand_t1_volumes.out.txt:21. UNVERIFIED: у object-тома без пути тот же отказ.
		addChangeFailureProps(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT,
			"can't add volume to archive, file path is empty", "file_name", "path")
		return
	}
	for _, volume := range s.store.Volumes {
		if volume.StorageUID == storage.UID && volume.Props[volumePathProp] == path {
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1396-1406 — путь уникален внутри хранилища.
			addChangeFailureProps(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT,
				"can't add volume to archive, such volume already exists", "file_name", "path")
			return
		}
	}
	if volumeType != "block" {
		free, known := uint64(0), false
		if s.opts.VolumeFreeBytes > 0 {
			free, known = s.opts.VolumeFreeBytes, true
		} else if _, space, ok := s.spaceAtLocked(storage.NodeUID, path); ok {
			free, known = space.free, true
		}
		if known && settings.size > free {
			// NGP: ../ngp.axxon/mmss/ObjectStorage/src/FileStorageVolumeOps.cpp:466-480 — no_space до форматирования;
			// ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2787-2791 — общий catch, CONFIG_ERROR_UNKNOWN.
			// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:153-155 — каталог не создан.
			addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "Operation failed")
			return
		}
	}
	volumeID := settings.volumeID
	name := path
	if volumeType == "block" {
		volumeID = blockVolumeID(path)
	} else {
		if volumeID == "" {
			volumeID = newPrivacyMaskUUID()
		}
		if settings.label != "" {
			name = settings.label
		}
	}
	uid := storage.UID + "/ArchiveVolume." + volumeID
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1336 — у block-тома auto_mount всегда true;
	// у object-тома — свойство auto_mount, по умолчанию true (:1468). Статус тома — из него (Т2-2).
	props := map[string]any{
		volumePathProp: path, volumeTypeProp: volumeType, "sizeBytes": settings.size, volumeAutoMountProp: true,
	}
	if volumeType == "block" {
		props["usedBytes"] = uint64(4_194_304)
	} else {
		props["volume_id"] = volumeID
		props["label"] = name
		if settings.aesKey != "" {
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1460-1476 — ключ задаётся при создании object-тома.
			props["aes_key_hex"] = settings.aesKey
		}
		if autoMount, present := changeBoolProperty(child, volumeAutoMountProp); present {
			props[volumeAutoMountProp] = autoMount
		}
	}
	unit := Unit{UID: uid, Kind: "volume", Name: name, ParentID: storage.UID, Props: props}
	s.store.Volumes = append(s.store.Volumes, Volume{Unit: unit, StorageUID: storage.UID})
	s.rememberVolumeData(storage, s.store.Volumes[len(s.store.Volumes)-1], settings)
	if volumeType == "block" && settings.format {
		// Новый файл тома заменяет прежний; с format=false файл остаётся прежним.
		s.rememberBlockFile(storage.NodeUID, path, settings.size)
	}
	s.adjustVolumeSpace(storage.NodeUID, path, volumeType, true)
	s.rememberVolumeCreated(s.store.Volumes[len(s.store.Volumes)-1])
	s.store.Units = append(s.store.Units, unit)
	s.store.byUID[uid] = unit
	resp.Added = append(resp.Added, uid)
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1415-1419 — созданный том возвращается в response.added.
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
}

// addArchiveContextLocked привязывает камеру к хранилищу. Повтор пары камера–хранилище отклоняется,
// а uid вычисляется из точки камеры, поэтому откат удаления возвращает тот же uid.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:71-75; NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1720-1824.
func (s *Server) addArchiveContextLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	storage, ok := s.storageByUID(parent.GetUid())
	if !ok {
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "archive is not found")
		return
	}
	cameraRef := changeStringProperty(child, "camera_ref")
	cameraIndex := -1
	for i := range s.store.Cameras {
		if s.store.Cameras[i].VideoAP == cameraRef {
			cameraIndex = i
			break
		}
	}
	if cameraIndex < 0 {
		addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "camera is not found")
		return
	}
	for _, binding := range s.store.Bindings {
		if binding.StorageUID == storage.UID && binding.CameraRef == cameraRef {
			addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "context already exists")
			return
		}
	}
	props := creationProps(child)
	// Стенд: docs/dev-notes/работа/stand_p21_bind_default.out.txt:94 — значения нового контекста по умолчанию.
	if _, exists := props["prerecord_sec"]; !exists {
		props["prerecord_sec"] = int32(3)
	}
	if _, exists := props["day_depth"]; !exists {
		props["day_depth"] = int32(0)
	}
	if _, exists := props["specific_fps"]; !exists {
		props["specific_fps"] = float64(0)
	}
	if _, exists := props["constant_recording"]; !exists {
		props["constant_recording"] = false
	}
	uid := archiveContextUID(storage.UID, cameraRef)
	binding := Binding{StorageUID: storage.UID, CameraRef: cameraRef, Props: props}
	s.store.Bindings = append(s.store.Bindings, binding)
	for _, volume := range s.store.Volumes {
		if volume.StorageUID != storage.UID {
			continue
		}
		if attachedAt, ok := volume.Props["attachedAt"].(time.Time); ok {
			// Стенд: docs/dev-notes/стенд-2.1-пробы.md:147 — object-том после format=false сначала отвечает TRY_LATER.
			// UNVERIFIED: подделка сокращает ожидание до 100 мс вместо примерно 10 с на стенде.
			if s.historyReadyAt == nil {
				s.historyReadyAt = map[string]time.Time{}
			}
			s.historyReadyAt[bindingSourceAccessPoint(binding)] = attachedAt.Add(100 * time.Millisecond)
		}
	}
	camera := &s.store.Cameras[cameraIndex]
	if s.defaultArchiveAP(*camera) == "" {
		s.setDefaultArchive(camera, storage.UID+"/MultimediaStorage")
	}
	resp.Added = append(resp.Added, uid)
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
}

func (s *Server) addStreamLocked(resp *configpb.ChangeConfigResponse, parent, child *configpb.Unit) {
	cameraIndex := -1
	for i := range s.store.Cameras {
		if videoChannelUID(s.store.Cameras[i]) == parent.GetUid() {
			cameraIndex = i
			break
		}
	}
	if cameraIndex < 0 {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	camera := &s.store.Cameras[cameraIndex]
	streamingID := changeInt32Property(child, "streaming_id", -1)
	if streamingID < 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintAddUnit.cpp:59-91 — streaming_id обязателен и выбирается из модели.
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "streaming_id is required")
		return
	}
	position := len(camera.Streams)
	uid := parent.GetUid() + "/Streaming." + strconv.Itoa(position)
	// NGP: ../ngp.axxon/BL/NativeBL/IpintAddUnit.cpp:71-90 — AddVideoStream берёт из запроса только
	// streaming_id; имя, разрешение и fps — по умолчанию модели (стенд, А-24-1: «Third stream»,
	// 100x100, 25 вместо запрошенных). Имя потока NGP не хранит: ListUnits отдаёт переведённое имя
	// по номеру (IpintListUnit.cpp:184-189).
	props := map[string]any{}
	name := ngpStreamName(position)
	fps := float64(25)
	res := "100x100"
	props["width"], props["height"] = 100, 100
	props["streamId"] = strconv.Itoa(int(streamingID))
	props["resolution"] = res
	props["fps"] = fps
	props["codec"] = "H.264"
	props["enabled"] = true
	unit := Unit{
		UID: uid, Kind: "stream", Name: name, ParentID: camera.VideoAP,
		Props: props,
	}
	stream := Stream{Unit: unit, Number: position + 1, FPS: int32(fps), Res: res, Codec: "H.264", Enabled: true}
	camera.Streams = append(camera.Streams, stream)
	s.store.Units = append(s.store.Units, unit)
	s.store.byUID[uid] = unit
	// Стенд (З1-2, П13-13): AddVideoStream возвращает новый размер коллекции (Streaming.3), а поток лежит
	// на позиции 2 (../ngp.axxon/BL/NativeBL/IpintAddUnit.cpp:86-91, docs/dev-notes/стенд-проверки-находки.md:77).
	resp.Added = append(resp.Added, parent.GetUid()+"/Streaming."+strconv.Itoa(len(camera.Streams)))
	// Новый etag пакета сохраняется камере: чтение после события отдаёт его же.
	for _, event := range s.store.finishCameraChange(cameraIndex, false) {
		s.PublishEvent(event)
	}
	s.PublishEvent(newComponentChangedEvent(streamAccessPoint(*camera, stream), eventspb.ComponentChangedEvent_ADDED))
}

func (s *Server) storageByUID(uid string) (Storage, bool) {
	for _, storage := range s.store.Storages {
		if storage.UID == uid {
			return storage, true
		}
	}
	return Storage{}, false
}

func (s *Server) removeCreationLocked(resp *configpb.ChangeConfigResponse, unit *configpb.Unit) bool {
	// Б2-2: удаление хранилища и тома без права архивов отказывает всему узлу раньше — refuseNodesLocked.
	switch unit.GetType() {
	case "DeviceIpint":
		if !s.removeDeviceLocked(unit.GetUid()) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "MultimediaStorage":
		if s.eraseBreaksStorageRemovalLocked(unit) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
			break
		}
		if !s.removeStorageLocked(unit.GetUid(), removalErasesData(unit)) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "ArchiveVolume":
		if !s.removeVolumeLocked(unit.GetUid(), removalErasesData(unit)) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "ArchiveContext":
		if !s.removeArchiveContextLocked(unit.GetUid()) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "Replication":
		if !s.removeReplicationLocked(unit.GetUid()) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "Streaming":
		if !s.removeStreamLocked(unit.GetUid()) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	case "EmbeddedStorage":
		if !s.removeEmbeddedStorageLocked(unit.GetUid()) {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	default:
		return false
	}
	return true
}

func (s *Server) removeCameraRefs(refs map[string]bool) {
	removedUnits := map[string]bool{}
	cameras := s.store.Cameras[:0]
	for _, camera := range s.store.Cameras {
		if !refs[camera.VideoAP] {
			cameras = append(cameras, camera)
			continue
		}
		removedUnits[camera.UID] = true
		for _, stream := range camera.Streams {
			removedUnits[stream.UID] = true
		}
	}
	s.store.Cameras = cameras
	detectors := s.store.Detectors[:0]
	for _, detector := range s.store.Detectors {
		if refs[detector.CameraRef] {
			removedUnits[detector.UID] = true
		} else {
			detectors = append(detectors, detector)
		}
	}
	s.store.Detectors = detectors
	s.store.Units = filterUnits(s.store.Units, removedUnits)
	for uid := range removedUnits {
		delete(s.store.byUID, uid)
	}
	for node, units := range s.store.byServer {
		s.store.byServer[node] = filterUnits(units, removedUnits)
	}
	memberships := s.store.Memberships[:0]
	for _, membership := range s.store.Memberships {
		if !refs[membership.VideoAP] {
			memberships = append(memberships, membership)
		}
	}
	s.store.Memberships = memberships
	bindings := s.store.Bindings[:0]
	for _, binding := range s.store.Bindings {
		if !refs[binding.CameraRef] {
			bindings = append(bindings, binding)
		}
	}
	s.store.Bindings = bindings
	replications := s.store.Replications[:0]
	for _, replication := range s.store.Replications {
		if !refs[replication.CameraRef] {
			replications = append(replications, replication)
		}
	}
	s.store.Replications = replications
	for uid := range refs {
		delete(s.store.Hidden, uid)
	}
}

func (s *Server) removeDeviceLocked(deviceUID string) bool {
	var removed []Camera
	for _, camera := range s.store.Cameras {
		if camera.DeviceUID == deviceUID {
			removed = append(removed, camera)
		}
	}
	if len(removed) == 0 {
		return s.removePosDeviceLocked(deviceUID)
	}
	if s.nodeUnavailable(removed[0].NodeUID) {
		return false
	}
	var detectors []Detector
	for _, detector := range s.store.Detectors {
		for _, camera := range removed {
			if detector.CameraRef == camera.VideoAP {
				detectors = append(detectors, detector)
			}
		}
	}
	refs := map[string]bool{}
	for _, camera := range removed {
		refs[camera.VideoAP] = true
	}
	embedded, hasEmbedded := s.takeDeviceEmbeddedStorageLocked(deviceUID)
	s.removeCameraRefs(refs)
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1108-1140 — корневой removed помечает весь пакет устройства.
	s.PublishEvent(newConfigChangedEvent(deviceUID, removed[0].NodeUID, eventspb.ConfigChangedEvent_REMOVED, removed[0].ConfigETag))
	for i, camera := range removed {
		s.PublishEvent(newCameraChangedEvent(camera.VideoAP, eventspb.CameraChangedEvent_REMOVED))
		if i == 0 && hasEmbedded {
			// Стенд: docs/dev-notes/работа/stand_edge.out.txt:527-554 — встроенный архив и компонент удаляются с устройством.
			s.PublishEvent(newArchiveChangedEvent(embedded.AccessPoint, eventspb.ArchiveChangedEvent_REMOVED))
		}
		for _, stream := range camera.Streams {
			s.PublishEvent(newComponentChangedEvent(streamAccessPoint(camera, stream), eventspb.ComponentChangedEvent_REMOVED))
		}
		if i == len(removed)-1 && hasEmbedded {
			s.PublishEvent(newComponentChangedEvent(embedded.AccessPoint, eventspb.ComponentChangedEvent_REMOVED))
		}
	}
	// Стенд: stand_edge.out.txt:530-533, stand_e2_events.out.txt:189-208 — удаление устройства снимает
	// кэшируемые состояния всех его точек (камер, встроенного архива).
	s.withdrawActivated(deviceUID, removed[0].NodeUID, true)
	for _, detector := range detectors {
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2633-2739 — серверные детекторы удаляются перехватчиками.
		s.PublishEvent(newConfigChangedEvent(detector.UID, detector.NodeUID, eventspb.ConfigChangedEvent_REMOVED, detector.ConfigETag))
		s.PublishEvent(newComponentChangedEvent(detectorAccessPoint(detector), eventspb.ComponentChangedEvent_REMOVED))
	}
	return true
}

// eraseBreaksStorageRemovalLocked — дефект NGP (Р3-4): удаление object-хранилища с
// erase_volume_data и двумя томами и больше падает. RemoveUnit обходит objectStorageVolumes
// циклом for-range, а RemoveObjectStorageVolume удаляет элемент того же вектора; вторая итерация
// читает пустой volumeId и бросает «Can't remove object storage volume:  from archive»
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1205-1210, :2896-2906; стенд —
// docs/dev-notes/работа/rp03_storage_path_stand.out.txt). Ничего не удаляется.
func (s *Server) eraseBreaksStorageRemovalLocked(unit *configpb.Unit) bool {
	erase := false
	for _, property := range unit.GetProperties() {
		if value, ok := property.GetValue().(*configpb.Property_ValueBool); ok && property.GetId() == "erase_volume_data" {
			erase = value.ValueBool
		}
	}
	storage, ok := s.storageByUID(unit.GetUid())
	if !erase || !ok {
		return false
	}
	if storageType, _ := storage.Props["storage_type"].(string); storageType != "object" {
		return false
	}
	volumes := 0
	for _, volume := range s.store.Volumes {
		if volume.StorageUID == storage.UID {
			volumes++
		}
	}
	return volumes >= 2
}

func removalErasesData(unit *configpb.Unit) bool {
	erase, _ := changeBoolProperty(unit, "erase_volume_data")
	remove, _ := changeBoolProperty(unit, "remove_file")
	return erase || remove
}

func (s *Server) removeStorageLocked(uid string, eraseData bool) bool {
	storage, ok := s.storageByUID(uid)
	if !ok || s.nodeUnavailable(storage.NodeUID) {
		return false
	}
	removed := map[string]bool{uid: true}
	volumes := s.store.Volumes[:0]
	for _, volume := range s.store.Volumes {
		if volume.StorageUID == uid {
			removed[volume.UID] = true
			path, _ := volume.Props[volumePathProp].(string)
			volumeType, _ := volume.Props[volumeTypeProp].(string)
			if eraseData {
				// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1189-1214 — данные стираются только по флагам.
				delete(s.volumeData, volumeKey(storage.NodeUID, path))
				s.forgetFile(storage.NodeUID, path)
			}
			s.adjustVolumeSpace(storage.NodeUID, path, volumeType, false)
		} else {
			volumes = append(volumes, volume)
		}
	}
	s.store.Volumes = volumes
	storages := s.store.Storages[:0]
	for _, item := range s.store.Storages {
		if item.UID != uid {
			storages = append(storages, item)
		}
	}
	s.store.Storages = storages
	bindings := s.store.Bindings[:0]
	for _, binding := range s.store.Bindings {
		if binding.StorageUID != uid {
			bindings = append(bindings, binding)
		}
	}
	s.store.Bindings = bindings
	replications := s.store.Replications[:0]
	for _, replication := range s.store.Replications {
		if replication.StorageUID != uid {
			replications = append(replications, replication)
		}
	}
	s.store.Replications = replications
	s.store.Units = filterUnits(s.store.Units, removed)
	for removedUID := range removed {
		delete(s.store.byUID, removedUID)
	}
	for i := range s.store.Cameras {
		camera := &s.store.Cameras[i]
		if camera.Props["archiveId"] != uid {
			continue
		}
		var alternatives []string
		for _, binding := range s.store.Bindings {
			if binding.CameraRef == camera.VideoAP {
				alternatives = append(alternatives, binding.StorageUID)
			}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1948-2004 — выбирается первая оставшаяся привязка из std::set.
		sort.Strings(alternatives)
		if len(alternatives) > 0 {
			camera.Props["archiveId"] = alternatives[0]
		} else {
			delete(camera.Props, "archiveId")
		}
		s.store.byUID[camera.UID] = camera.Unit
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1139-1177 — пакет хранилища удаляется с томами и привязками, файлы остаются.
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_REMOVED)
	return true
}

func (s *Server) removeVolumeLocked(uid string, eraseData bool) bool {
	for i, volume := range s.store.Volumes {
		if volume.UID != uid {
			continue
		}
		storage, _ := s.storageByUID(volume.StorageUID)
		path, _ := volume.Props[volumePathProp].(string)
		volumeType, _ := volume.Props[volumeTypeProp].(string)
		if eraseData {
			delete(s.volumeData, volumeKey(storage.NodeUID, path))
			s.forgetFile(storage.NodeUID, path)
		}
		s.adjustVolumeSpace(storage.NodeUID, path, volumeType, false)
		s.store.Volumes = append(s.store.Volumes[:i], s.store.Volumes[i+1:]...)
		s.store.Units = filterUnits(s.store.Units, map[string]bool{uid: true})
		delete(s.store.byUID, uid)
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1192-1199,2838-2904 — отдельный том удаляется без ArchiveContext.
		s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
		return true
	}
	return false
}

func (s *Server) removeStreamLocked(uid string) bool {
	for cameraIndex := range s.store.Cameras {
		camera := &s.store.Cameras[cameraIndex]
		for i, stream := range camera.Streams {
			if stream.UID != uid {
				continue
			}
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1188-1202 — только последний неосновной поток.
			if i == 0 || i != len(camera.Streams)-1 {
				return false
			}
			camera.Streams = append(camera.Streams[:i], camera.Streams[i+1:]...)
			s.store.Units = filterUnits(s.store.Units, map[string]bool{uid: true})
			delete(s.store.byUID, uid)
			accessPoint := streamAccessPoint(*camera, stream)
			for bindingIndex := range s.store.Bindings {
				// NGP: ../ngp.axxon/BL/NativeBL/ArchiveInterceptors.cpp:111-171 — источник потока вырезается, привязка остаётся.
				s.store.Bindings[bindingIndex].Props["sources"] = withoutDetectorSources(s.store.Bindings[bindingIndex].Props["sources"], map[string]bool{accessPoint: true})
			}
			for _, event := range s.store.finishCameraChange(cameraIndex, false) {
				s.PublishEvent(event)
			}
			s.PublishEvent(newComponentChangedEvent(accessPoint, eventspb.ComponentChangedEvent_REMOVED))
			return true
		}
	}
	return false
}

// ngpStreamName — имя потока, которое NGP отдаёт по номеру в канале (IpintListUnit.cpp:184-189;
// на стенде — «Main stream», «Second stream», «Third stream»).
func ngpStreamName(position int) string {
	names := []string{"Main stream", "Second stream", "Third stream", "Fourth stream", "Fifth stream",
		"Sixth stream", "Seventh stream", "Eighth stream", "Ninth stream", "Tenth stream"}
	if position >= 0 && position < len(names) {
		return names[position]
	}
	return "Stream " + strconv.Itoa(position+1)
}
