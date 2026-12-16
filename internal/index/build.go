package index

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/kinds"
)

// NGP: ../ngp.axxon/BL/NativeBL/ConfiguratorUtils.cpp:22, ../ngp.axxon/BL/NativeBL/GroupManager.cpp:88-89.
const defaultGroupUID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"

var (
	ErrNotFound  = errors.New("объект не найден")
	ErrBadLayout = errors.New("неизвестная раскладка")
	ErrBadCursor = errors.New("некорректный курсор")
)

// Index — неизменяемый после Build индекс, безопасный для параллельного чтения.
// Записи неизменяемы и хранятся по указателю; большие карты — из частей (partMap), большие
// упорядоченные наборы — B-деревья: правка копирует только затронутые части (план «Большой домен», 3.1).
type Index struct {
	byUID           partMap[*Entry]
	byKind          map[string]*entryTree
	children        partMap[[]*Entry]
	folderMembers   partMap[[]*Entry]
	serverCameras   partMap[[]*Entry]
	archiveCameras  partMap[[]*Entry]
	cameraDetectors partMap[[]*Entry]
	cameraServer    partMap[string]
	byNGP           partMap[string]
	dangling        []Dangling

	// B5: порядок обхода и обратный индекс ссылок для List.
	ordered *entryTree
	byRef   partMap[[]*Entry]
	summary *summaryCache

	// 1.1: полнота групп хэша версии камер и ревизии записей SharedKV (versions.go).
	cameraMeta partMap[cameraMeta]
	kvRev      partMap[string]
	// БД-4: камеры устройства NGP (uid DeviceIpint → uid камер по возрастанию). Без неё событие пакета
	// устройства и захват записи (DeviceCameras) обходили все камеры: 130 мс на 250 000.
	deviceCameras partMap[[]string]
	// БД-4б: ревизия пакета хранилища и обратная связь точки доступа ArchiveChangedEvent.
	storageMeta         partMap[storageMeta]
	storageByAP         partMap[string]
	serverByName        partMap[string]
	archiveBindingProps partMap[map[string]any]
	detectorAP          partMap[string]
	detectorByAP        partMap[string]

	// БД-6: фильтр видимости копии For и её сводка; у индекса кэша оба nil (visible.go).
	visible        Visible
	readOnly       func(uid string) bool
	visibleSummary *summaryCache
}

// Build переводит идентификаторы NGP во внешние и строит связи объектов.
func Build(snapshot Snapshot) (*Index, error) {
	return Rebuild(snapshot, nil)
}

func serverUIDsByName(prev *Index) map[string]string {
	if prev == nil {
		return nil
	}
	byName := make(map[string]string, prev.kindLen("server"))
	for entry := range prev.kindAll("server") {
		if entry.Kind == "server" {
			byName[entry.Name] = entry.UID
		}
	}
	return byName
}

// Rebuild строит индекс, как Build, и переносит из prev то, чего снимок не знает (B4, план 0.3, раздел 3.3):
//   - состояние записи, если в снимке оно unknown, а в prev известно. is_activated=false в ответе NGP
//     может значить «состояния ещё нет» (план 0.3, раздел 3.6), а связь, выставленная событием, иначе
//     терялась бы при каждой пересборке;
//   - кэш итога домена: итог отстаёт на круг и не пересчитывается от пересборки (раздел 3.6).
//
// prev == nil — то же, что Build.
func Rebuild(snapshot Snapshot, prev *Index) (*Index, error) {
	if err := validateSnapshot(snapshot); err != nil {
		return nil, err
	}
	b := builder{
		byUID:        make(map[string]Entry),
		cameraServer: make(map[string]string),
		dangling:     make(map[Dangling]struct{}),
		cameraMeta:   make(map[string]cameraMeta),
	}
	domainID := extid.FromNGP(snapshot.Domain.UID)
	if err := b.add("Domain", Entry{
		UID:        domainID,
		NGPUID:     snapshot.Domain.UID,
		Name:       snapshot.Domain.Name,
		Properties: map[string]any{},
	}); err != nil {
		return nil, err
	}

	missingNodes := make(map[string]bool, len(snapshot.MissingNodes))
	for _, uid := range snapshot.MissingNodes {
		missingNodes[uid] = true
	}
	nodeIDs := make(map[string]string, len(snapshot.Nodes))
	previousServerUIDs := serverUIDsByName(prev)
	for _, node := range snapshot.Nodes {
		uid := nodeExternalUID(node.UID)
		// В-65: у свободного узла поддельного NGP имя — id набора; живой NGP использует имена хостов.
		if !node.Allocated && node.ID != "" && extid.FromNGP(node.ID) == node.ID {
			uid = node.ID
		}
		// При приёме свободный узел меняет NGP uid; внешний uid сохраняем по имени прежнего сервера.
		if previousUID := previousServerUIDs[node.Name]; previousUID != "" {
			uid = previousUID
		}
		nodeIDs[node.UID] = uid
		properties := nodeProperties(node)
		if node.Properties == nil {
			keepServerInfoProperties(properties, prev, uid)
		}
		if err := b.add("Node", Entry{
			UID:         uid,
			NGPUID:      node.UID,
			Name:        node.Name,
			DomainID:    domainID,
			Properties:  properties,
			Unreachable: missingNodes[node.UID],
			Status:      Status{Link: nodeLink(node.State)},
		}); err != nil {
			return nil, err
		}
	}

	deviceNodes := make(map[string]string, len(snapshot.Devices))
	deviceProperties := make(map[string]map[string]any, len(snapshot.Devices))
	deviceSecrets := make(map[string]map[string]bool, len(snapshot.Devices))
	deviceFull := make(map[string]bool, len(snapshot.Devices))
	deviceETags := make(map[string]string, len(snapshot.Devices))
	for _, device := range snapshot.Devices {
		deviceETags[device.UID] = device.ETag
		deviceFull[device.UID] = device.Full
		deviceNodes[device.UID] = device.NodeUID
		deviceProperties[device.UID] = device.Properties
		deviceSecrets[device.UID] = device.SecretsSet
	}

	groupIDs := make(map[string]string, len(snapshot.Groups))
	for _, group := range snapshot.Groups {
		if group.UID != defaultGroupUID {
			groupIDs[group.UID] = extid.FromNGP(group.UID)
		}
	}
	if err := checkGroupCycles(snapshot.Groups); err != nil {
		return nil, err
	}
	for _, group := range snapshot.Groups {
		if group.UID == defaultGroupUID {
			continue
		}
		entry := Entry{
			UID:        groupIDs[group.UID],
			NGPUID:     group.UID,
			Name:       group.Name,
			DomainID:   domainID,
			Properties: map[string]any{},
		}
		parentMissing := false
		if group.ParentID != "" && group.ParentID != defaultGroupUID {
			parentID, ok := groupIDs[group.ParentID]
			if ok {
				entry.ParentID = parentID
			} else {
				parentMissing = true
			}
		}
		if err := b.add("Group", entry); err != nil {
			return nil, err
		}
		if parentMissing {
			if err := b.noteDangling("Group", group.UID, group.ParentID); err != nil {
				return nil, err
			}
		}
	}

	storageIDs := make(map[string]string, len(snapshot.Storages))
	for _, storage := range snapshot.Storages {
		storageIDs[storage.UID] = extid.FromNGP(storage.UID)
	}
	for _, storage := range snapshot.Storages {
		entry := Entry{
			UID:        storageIDs[storage.UID],
			NGPUID:     storage.UID,
			Name:       storage.Name,
			DomainID:   domainID,
			Properties: map[string]any{"retentionDays": storage.RetentionDays, "storage": storage.Storage, "encrypted": storage.Encrypted},
		}
		nodeMissing := false
		if storage.NodeUID != "" {
			parentID, ok := nodeIDs[storage.NodeUID]
			if ok {
				entry.ParentID = parentID
			} else {
				nodeMissing = true
			}
		}
		if err := b.add("MultimediaStorage", entry); err != nil {
			return nil, err
		}
		if nodeMissing {
			if err := b.noteDangling("MultimediaStorage", storage.UID, storage.NodeUID); err != nil {
				return nil, err
			}
		}
	}

	storageDisks := make(map[string][]Disk, len(snapshot.Storages))
	nodeDisks := make(map[string][]Disk, len(snapshot.Nodes))
	for _, node := range snapshot.Nodes {
		nodeDisks[node.UID] = node.Disks
	}
	for _, storage := range snapshot.Storages {
		storageDisks[storage.UID] = nodeDisks[storage.NodeUID]
	}
	for _, volume := range snapshot.Volumes {
		properties := cloneProperties(volume.Properties)
		if path, _ := properties[volumePathProperty].(string); path != "" {
			volumeType, _ := properties[volumeTypeProperty].(string)
			for name, value := range volumeLayout(path, volumeType, storageDisks[volume.StorageUID]) {
				properties[name] = value
			}
		}
		if properties == nil {
			properties = map[string]any{}
		}
		// План 2.1, X4: ключ AES object-тома NGP не отдаёт (адаптер отсеивает aes_key_hex), есть только
		// признак непустого значения — том зашифрован (стенд-2.1-пробы.md:150).
		if volume.SecretsSet[aesKeyProperty] {
			properties["encrypted"] = true
		}
		entry := Entry{
			UID:        extid.FromNGP(volume.UID),
			NGPUID:     volume.UID,
			Name:       volume.Name,
			DomainID:   domainID,
			Properties: properties,
			Secrets:    secretPresence("volume", volumeSecretNames(volume.SecretsSet)),
		}
		parentID, ok := storageIDs[volume.StorageUID]
		if ok {
			entry.ParentID = parentID
		}
		if err := b.add("ArchiveVolume", entry); err != nil {
			return nil, err
		}
		if !ok {
			if err := b.noteDangling("ArchiveVolume", volume.UID, volume.StorageUID); err != nil {
				return nil, err
			}
		}
	}

	cameraIDs := make(map[string]string, len(snapshot.Cameras))
	for _, camera := range snapshot.Cameras {
		cameraIDs[camera.AccessPoint] = extid.FromNGP(camera.AccessPoint)
	}
	bindingProperties := make(map[string]map[string]map[string]any)
	defaultArchives := map[string]string{}
	archiveStates := map[string]map[string]ArchiveBindingState{}
	for _, camera := range snapshot.Cameras {
		if camera.DefaultArchive != "" {
			defaultArchives[camera.AccessPoint] = camera.DefaultArchive
		}
		if len(camera.ArchiveBindings) > 0 {
			archiveStates[camera.AccessPoint] = map[string]ArchiveBindingState{}
			for _, state := range camera.ArchiveBindings {
				archiveStates[camera.AccessPoint][state.StorageUID] = state
			}
		}
	}
	var brokenBindings []Binding
	for _, binding := range snapshot.Bindings {
		_, cameraOK := cameraIDs[binding.CameraRef]
		storageID, storageOK := storageIDs[binding.StorageUID]
		if !cameraOK || !storageOK {
			brokenBindings = append(brokenBindings, binding)
			continue
		}
		if bindingProperties[binding.CameraRef] == nil {
			bindingProperties[binding.CameraRef] = map[string]map[string]any{}
		}
		bindingProperties[binding.CameraRef][storageID] = binding.Properties
	}
	knownStorages := make(map[string]bool, len(storageIDs))
	for _, uid := range storageIDs {
		knownStorages[uid] = true
	}
	for _, uid := range snapshot.KnownArchives {
		knownStorages[uid] = true
	}
	// Неполный снимок хранилищ не доказывает, что источника реплики нет.
	sourceExists := func(uid string) bool { return knownStorages[uid] || !snapshot.ArchivesComplete }
	for _, camera := range snapshot.Cameras {
		properties := map[string]any{
			"identifier": camera.DisplayID,
			"ip":         camera.IPAddress,
			"port":       camera.Port,
			"vendor":     camera.Vendor,
			"model":      camera.Model,
			"enabled":    camera.Enabled,
		}
		cameraID := cameraIDs[camera.AccessPoint]
		// К-20, поправка Б1-2 (решение владельца 2026-11-30): identifier — всегда ListCameras.display_id.
		// У одноканальной камеры это display_id устройства, у регистратора — <устройство>.<канал>
		// (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:30-41). Сырое display_id видеоканала
		// создание и сброс не пишут, на стенде оно пустое (docs/dev-notes/работа/b12_rp03_expand_stand.out.txt:2-9).
		meta := cameraMeta{
			listDisplayID: camera.DisplayID, channel: camera.ChannelLoaded, archive: snapshot.ArchivesComplete,
			deviceUID: camera.DeviceID, channelUID: camera.ChannelUID, privacyMasks: camera.PrivacyMasks,
			deviceETag: deviceETags[camera.DeviceID],
		}
		if camera.ChannelLoaded {
			meta.rawDisplayID, _ = camera.ChannelProperties["display_id"].(string)
		}
		if camera.DisplayID == "" {
			delete(properties, "identifier")
		}
		if nodeUID, ok := deviceNodes[camera.DeviceID]; ok && !missingNodes[nodeUID] && deviceFull[camera.DeviceID] {
			meta.device = true
		}
		b.cameraMeta[cameraID] = meta
		danglingTarget := ""
		serverMissing := false
		if nodeUID, ok := deviceNodes[camera.DeviceID]; !ok {
			danglingTarget = camera.DeviceID
			serverMissing = true
		} else if serverID, ok := nodeIDs[nodeUID]; ok {
			properties["serverId"] = serverID
			b.cameraServer[cameraID] = serverID
		} else {
			danglingTarget = nodeUID
			serverMissing = true
		}
		defaultArchive := defaultArchives[camera.AccessPoint]
		if storageID, ok := storageIDs[defaultArchive]; ok {
			defaultArchive = storageID
		} else if defaultArchive != "" {
			defaultArchive = extid.FromNGP(defaultArchive)
		}
		archives, extraArchives := applyArchiveBindings(properties, bindingProperties[camera.AccessPoint], defaultArchive, sourceExists)
		if len(extraArchives) > 0 {
			properties["extraArchives"] = extraArchives
		}
		for _, prop := range []string{"firmware", "mac", "lat", "lon", "azimuth", "login"} {
			addSourcedProperty(properties, "camera", prop, kinds.SourceDevice, deviceProperties[camera.DeviceID])
		}
		addSourcedProperty(properties, "camera", "videoChannel", kinds.SourceVideoChannel, camera.ChannelProperties)
		if len(camera.PrivacyMasks) > 0 {
			addSourcedValue(properties, "camera", "privacyMasks", kinds.SourcePrivacyMask, privacyMasksProperty(camera.PrivacyMasks))
		}
		if len(camera.Streams) > 0 {
			values := streamNGPProperties(camera.Streams[0])
			for _, prop := range []string{"fps", "res", "codec"} {
				addSourcedProperty(properties, "camera", prop, kinds.SourceStream, values)
			}
		}
		if camera.Telemetry {
			addSourcedValue(properties, "camera", "ptz", kinds.SourceTelemetry, true)
			addSourcedValue(properties, "camera", "ptzEnabled", kinds.SourceTelemetry, camera.TelemetryEnabled)
			if camera.PresetMax > 0 {
				addSourcedValue(properties, "camera", "presetMax", kinds.SourceTelemetry, camera.PresetMax)
			}
		}

		folders := make([]string, 0, len(camera.GroupIDs))
		var missingGroups []string
		for _, groupUID := range camera.GroupIDs {
			if groupUID == defaultGroupUID {
				continue
			}
			folderID, ok := groupIDs[groupUID]
			if !ok {
				missingGroups = append(missingGroups, groupUID)
				continue
			}
			if !contains(folders, folderID) {
				folders = append(folders, folderID)
			}
		}
		sort.Strings(folders)
		if err := b.add("domain.Camera", Entry{
			UID:                  cameraID,
			NGPUID:               camera.AccessPoint,
			Name:                 camera.Name,
			DomainID:             domainID,
			Folders:              folders,
			Archives:             append([]string(nil), archives...),
			Properties:           properties,
			Secrets:              secretPresence("camera", deviceSecrets[camera.DeviceID]),
			Status:               Status{Link: cameraLink(camera.Activated)},
			TelemetryAccessPoint: camera.TelemetryAccessPoint,
		}); err != nil {
			return nil, err
		}
		if serverMissing {
			if err := b.noteDangling("domain.Camera", camera.AccessPoint, danglingTarget); err != nil {
				return nil, err
			}
		}
		for _, groupUID := range missingGroups {
			if err := b.noteDangling("domain.Camera", camera.AccessPoint, groupUID); err != nil {
				return nil, err
			}
		}
		for _, stream := range camera.Streams {
			values := streamNGPProperties(stream)
			streamProperties := map[string]any{}
			for _, prop := range []string{"streamId", "fps", "res", "codec", "width", "height"} {
				addSourcedProperty(streamProperties, "stream", prop, kinds.SourceStream, values)
			}
			streamUID := stream.UID
			if streamUID == "" {
				streamUID = streamUIDFromAccessPoint(stream.AccessPoint)
			}
			if err := b.add("Streaming", Entry{
				UID:        extid.FromNGP(streamUID),
				NGPUID:     stream.AccessPoint,
				WriteUID:   streamUID,
				Name:       stream.DisplayName,
				ParentID:   cameraID,
				DomainID:   domainID,
				Properties: streamProperties,
				Order:      stream.Number,
			}); err != nil {
				return nil, err
			}
		}
	}

	camerasByDevice := make(map[string][]Camera, len(snapshot.Devices))
	for _, camera := range snapshot.Cameras {
		camerasByDevice[camera.DeviceID] = append(camerasByDevice[camera.DeviceID], camera)
	}
	for _, device := range snapshot.Devices {
		cameras := camerasByDevice[device.UID]
		sort.Slice(cameras, func(i, j int) bool { return cameras[i].AccessPoint < cameras[j].AccessPoint })
		if len(cameras) == 0 {
			continue
		}
		cameraIDs := make([]string, len(cameras))
		for i := range cameras {
			cameraIDs[i] = extid.FromNGP(cameras[i].AccessPoint)
		}
		for _, embedded := range device.Embedded {
			active := edgeActiveArchives(cameras, archiveStates, sourceExists, embedded.AccessPoint)
			properties := map[string]any{
				"replication":  edgeProjection(cameraIDs, active),
				"ngpDeviceUID": device.UID, "edgeCameraUIDs": cameraIDs,
				"edgeActiveArchives": active,
			}
			addSourcedProperty(properties, "storage", "enabled", kinds.SourceIndex, embedded.Properties)
			name := embedded.Name
			if name == "" {
				name = "Встроенное хранилище"
			}
			if err := b.add("EmbeddedStorage", Entry{
				UID: extid.FromNGP(embedded.UID), NGPUID: embedded.UID, WriteUID: embedded.UID, ArchiveAccessPoint: embedded.AccessPoint,
				Name: name, ParentID: cameraIDs[0], DomainID: domainID, Properties: properties,
				Status: Status{Link: cameraLink(cameras[0].Activated)},
			}); err != nil {
				return nil, err
			}
		}
	}

	for _, binding := range brokenBindings {
		_, cameraOK := cameraIDs[binding.CameraRef]
		_, storageOK := storageIDs[binding.StorageUID]
		if !storageOK {
			if err := b.noteDangling("domain.Camera", binding.CameraRef, binding.StorageUID); err != nil {
				return nil, err
			}
		} else if !cameraOK {
			if err := b.noteDangling("MultimediaStorage", binding.StorageUID, binding.CameraRef); err != nil {
				return nil, err
			}
		}
	}

	for _, detector := range snapshot.Detectors {
		cameraID, ok := cameraIDs[detector.CameraAP]
		if !ok {
			continue
		}
		properties := map[string]any{"enabled": detector.Enabled}
		kind := detector.Kind
		if kind == "" {
			kind = "other"
		}
		// Код вида нужен отбору noDetector=<код>.
		properties["detectorKind"] = kind
		if serverID := b.cameraServer[cameraID]; serverID != "" {
			properties["serverId"] = serverID
		}
		if err := b.add("AVDetector", Entry{
			UID:        extid.FromNGP(detector.UID),
			NGPUID:     detector.UID,
			Name:       detector.Name,
			ParentID:   cameraID,
			DomainID:   domainID,
			Properties: properties,
		}); err != nil {
			return nil, err
		}
	}

	for _, source := range snapshot.TextSources {
		accessPoint := textSourceAccessPoint(source.UID)
		if accessPoint == "" {
			continue
		}
		properties := map[string]any{"enabled": source.Enabled}
		if serverID := nodeIDs[source.NodeUID]; serverID != "" {
			properties["serverId"] = serverID
		}
		link := "online"
		if missingNodes[source.NodeUID] {
			link = "unknown"
		}
		if err := b.add("TextEventSource", Entry{
			UID:        extid.FromNGP(source.UID),
			NGPUID:     accessPoint,
			Name:       source.Name,
			DomainID:   domainID,
			Properties: properties,
			Status:     Status{Link: link},
		}); err != nil {
			return nil, err
		}
	}

	for uid, entry := range b.byUID {
		if prev != nil && entry.Status.Link == "unknown" {
			if old, ok := prev.entry(uid); ok && old.Status.Link != "" && old.Status.Link != "unknown" {
				entry.Status = old.Status
			}
		}
		version, err := versionEntry(entry)
		if err != nil {
			return nil, fmt.Errorf("версия объекта %q: %w", uid, err)
		}
		entry.Version = version
		b.byUID[uid] = entry
	}
	idx := newIndex(b.byUID, b.cameraServer, b.danglingList())
	if prev != nil {
		idx.summary = prev.summary
	}
	idx.cameraMeta = newPartMapSized[cameraMeta](len(b.cameraMeta))
	byDevice := make(map[string][]string)
	for uid, meta := range b.cameraMeta {
		idx.cameraMeta.put(uid, meta)
		if meta.deviceUID != "" {
			byDevice[meta.deviceUID] = append(byDevice[meta.deviceUID], uid)
		}
	}
	idx.deviceCameras = newPartMapSized[[]string](len(byDevice))
	for device, cameras := range byDevice {
		slices.Sort(cameras)
		idx.deviceCameras.put(device, cameras)
	}
	idx.serverByName = newPartMapSized[string](len(snapshot.Nodes))
	for _, node := range snapshot.Nodes {
		uid := nodeIDs[node.UID]
		idx.serverByName.put(node.Name, uid)
		if node.ID != "" {
			idx.serverByName.put(node.ID, uid)
		}
	}
	idx.archiveBindingProps = newPartMap[map[string]any]()
	for cameraUID, bindings := range bindingProperties {
		for archiveUID, properties := range bindings {
			idx.archiveBindingProps.put(archiveBindingKey(cameraUID, archiveUID), properties)
		}
	}
	idx.detectorAP = newPartMapSized[string](len(snapshot.Detectors))
	idx.detectorByAP = newPartMapSized[string](len(snapshot.Detectors))
	for _, detector := range snapshot.Detectors {
		if detector.AccessPoint != "" {
			uid := extid.FromNGP(detector.UID)
			idx.detectorAP.put(uid, detector.AccessPoint)
			idx.detectorByAP.put(detector.AccessPoint, uid)
		}
	}
	idx.storageMeta = newPartMapSized[storageMeta](len(snapshot.Storages))
	idx.storageByAP = newPartMapSized[string](len(snapshot.Storages))
	for _, storage := range snapshot.Storages {
		uid := storageIDs[storage.UID]
		idx.storageMeta.put(uid, storageMeta{accessPoint: storage.AccessPoint, etag: storage.ETag})
		if storage.AccessPoint != "" {
			idx.storageByAP.put(storage.AccessPoint, uid)
		}
	}
	sortCameraChildren(idx)
	return idx, nil
}

// sortCameraChildren ставит потоки камеры первыми по номеру, остальных детей — по имени.
func sortCameraChildren(idx *Index) {
	for cameraID := range idx.cameraMeta.all() {
		children, _ := idx.children.get(cameraID)
		sort.SliceStable(children, func(a, b int) bool {
			if children[a].Kind == "stream" && children[b].Kind == "stream" {
				return children[a].Order < children[b].Order
			}
			if children[a].Kind == "stream" {
				return true
			}
			if children[b].Kind == "stream" {
				return false
			}
			return nameKey(*children[a]) < nameKey(*children[b])
		})
	}
}

// ByNGP находит запись по идентификатору NGP: точке доступа камеры, uid узла, группы и т. п.
// Нужен событиям состояния, которые называют объект на языке NGP. Потоки ByNGP не находит:
// у главного потока та же точка доступа, что у камеры (И2-2), — их ищет StreamByAP.
func (i *Index) ByNGP(ngpUID string) (Entry, bool) {
	return i.byNGPKey(ngpUID)
}

// StreamByAP находит поток по его точке доступа.
func (i *Index) StreamByAP(accessPoint string) (Entry, bool) {
	return i.byNGPKey(streamKeyPrefix + accessPoint)
}

// streamKeyPrefix отделяет ключи потоков в byNGP от ключей камер: точка доступа главного
// потока совпадает с точкой камеры (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:604-605, :712-714),
// и одна карта «uid NGP → запись» отдавала то камеру, то поток по порядку обхода (И2-2).
const streamKeyPrefix = "\x00stream\x00"

// ngpKey — ключ записи в byNGP.
func ngpKey(entry *Entry) string {
	if entry.Kind == "stream" {
		return streamKeyPrefix + entry.NGPUID
	}
	return entry.NGPUID
}

func (i *Index) byNGPKey(key string) (Entry, bool) {
	uid, ok := i.byNGP.get(key)
	if !ok {
		return Entry{}, false
	}
	entry, ok := i.entry(uid)
	if !ok {
		return Entry{}, false
	}
	return *entry, true
}

// Identifier возвращает номер камеры из сырого канала или подставленный NGP ListCameras.
func (i *Index) Identifier(entry Entry) string {
	value, _ := entry.Properties["identifier"].(string)
	if value == "" {
		meta, _ := i.cameraMeta.get(entry.UID)
		value = meta.listDisplayID
	}
	return value
}

// ByIdentifierAndServer находит созданную камеру по зарезервированному номеру и узлу шага.
func (i *Index) ByIdentifierAndServer(identifier, serverUID string) (Entry, bool) {
	for stored := range i.kindAll("camera") {
		value := i.Identifier(*stored)
		server, _ := stored.Properties["serverId"].(string)
		if value == identifier && value != "" && server == serverUID {
			entry := cloneEntry(*stored)
			if _, exists := entry.Properties["identifier"]; !exists {
				entry.Properties["identifier"] = value
			}
			return entry, true
		}
	}
	return Entry{}, false
}

// Has — есть ли объект uid в индексе, без фильтра видимости. Ожиданию индекса при промахе
// (ADR-024) важно, дошёл ли объект до экземпляра, а не видит ли его пользователь.
func (i *Index) Has(uid string) bool {
	_, ok := i.entry(uid)
	return ok
}

// Get возвращает независимую копию объекта по внешнему uid.
func (i *Index) Get(uid string) (Entry, error) {
	entry, ok := i.entry(uid)
	if !ok || !i.sees(uid) {
		return Entry{}, fmt.Errorf("%w: %s", ErrNotFound, uid)
	}
	return cloneEntry(*entry), nil
}

// nodeExternalUID — внешний uid узла. Узел NGP — hosts/<имя> (../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233);
// имя-UUID (набор поддельного NGP) остаётся внешним uid как есть, как у свободного узла (В-65).
// Имена хостов живого NGP — не UUID, их uid по-прежнему выводится из hosts/<имя>.
func nodeExternalUID(ngpUID string) string {
	if name, ok := strings.CutPrefix(ngpUID, "hosts/"); ok && extid.FromNGP(name) == name {
		return name
	}
	return extid.FromNGP(ngpUID)
}

func nodeLink(state string) string {
	switch state {
	case "STARTED":
		return "online"
	case "STOPPED", "CRASHED":
		return "offline"
	default:
		return "unknown"
	}
}

func cameraLink(activated bool) string {
	if activated {
		return "online"
	}
	return "unknown"
}

// edgeReplica — реплика именно из этого встроенного хранилища: у реплики из другого архива источник другой
// (стенд: docs/dev-notes/стенд-2.1-пробы.md:83).
func edgeReplica(state ArchiveBindingState, embeddedAP string) bool {
	return state.Replica && state.Origin == embeddedAP
}

// edgeActiveArchives — архивы, куда камеры забирают запись встроенного хранилища. Архив, которого нет в полном
// снимке хранилищ, — пустая строка; частичное чтение хранилищ не читает и архив не проверяет.
func edgeActiveArchives(cameras []Camera, states map[string]map[string]ArchiveBindingState, archiveExists func(string) bool, embeddedAP string) map[string]string {
	result := map[string]string{}
	for _, camera := range cameras {
		for storageUID, state := range states[camera.AccessPoint] {
			if !edgeReplica(state, embeddedAP) {
				continue
			}
			archiveID := extid.FromNGP(storageUID)
			if !archiveExists(archiveID) {
				archiveID = ""
			}
			result[extid.FromNGP(camera.AccessPoint)] = archiveID
		}
	}
	return result
}

func edgeProjection(cameraUIDs []string, active map[string]string) map[string]any {
	archiveID := ""
	for _, uid := range cameraUIDs {
		if archiveID = active[uid]; archiveID != "" {
			break
		}
	}
	mode := "off"
	if archiveID != "" && !slices.ContainsFunc(cameraUIDs, func(uid string) bool { return active[uid] != archiveID }) {
		mode = "all"
	}
	result := map[string]any{"mode": mode, "excludedCameras": []string{}}
	if archiveID != "" {
		result["archiveId"] = archiveID
	}
	return result
}

func bindingRecordMode(properties map[string]any) (string, bool) {
	if replica, _ := properties["replicaSrc"].(bool); replica {
		return "replica", true
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:586 — constant_recording различает постоянную запись и её отсутствие.
	constant, ok := properties["constant_recording"].(bool)
	if !ok {
		return "", false
	}
	if constant {
		return "always", true
	}
	return "none", true
}

func versionEntry(entry Entry) (string, error) {
	if entry.Kind == "server" {
		entry = cloneEntry(entry)
		delete(entry.Properties, "state")
		delete(entry.Properties, "stateText")
	}
	data, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16], nil
}

type builder struct {
	byUID        map[string]Entry
	cameraServer map[string]string
	dangling     map[Dangling]struct{}
	cameraMeta   map[string]cameraMeta
}

func (b *builder) add(ngpType string, entry Entry) error {
	if entry.Status.Link == "" {
		entry.Status.Link = "unknown"
	}
	kind, err := consoleKind(ngpType)
	if err != nil {
		return err
	}
	entry.Kind = kind
	if previous, exists := b.byUID[entry.UID]; exists {
		return fmt.Errorf("совпадение внешнего uid %q: %q и %q", entry.UID, previous.NGPUID, entry.NGPUID)
	}
	b.byUID[entry.UID] = entry
	return nil
}

func (b *builder) noteDangling(ngpType, ngpUID, target string) error {
	kind, err := consoleKind(ngpType)
	if err != nil {
		return err
	}
	b.dangling[Dangling{Kind: kind, NGPUID: ngpUID, Target: target}] = struct{}{}
	return nil
}

func (b *builder) danglingList() []Dangling {
	result := make([]Dangling, 0, len(b.dangling))
	for dangling := range b.dangling {
		result = append(result, dangling)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		if result[i].NGPUID != result[j].NGPUID {
			return result[i].NGPUID < result[j].NGPUID
		}
		return result[i].Target < result[j].Target
	})
	return result
}

func streamNGPProperties(stream Stream) map[string]any {
	values := make(map[string]any, len(stream.Properties)+2)
	values["fps"] = stream.FPS
	values["stream_index"] = stream.DisplayID // запасное значение, пока канал не прочитан; NGP: VideoStreaming.display_id (СП-2)
	for name, value := range stream.Properties {
		values[name] = value
	}
	return values
}

func privacyMasksProperty(masks []PrivacyMask) []any {
	result := make([]any, 0, len(masks))
	for _, mask := range masks {
		points := make([]any, 0, len(mask.Points))
		for _, point := range mask.Points {
			points = append(points, []any{point[0], point[1]})
		}
		result = append(result, map[string]any{"points": points})
	}
	return result
}

func addSourcedProperty(properties map[string]any, kind, prop, from string, values map[string]any) {
	source, ok := kinds.Source(kind, prop)
	if !ok || source.SecretPresence || source.From != from {
		return
	}
	if value, ok := values[source.Name]; ok {
		properties[prop] = value
	}
}

func addSourcedValue(properties map[string]any, kind, prop, from string, value any) {
	source, ok := kinds.Source(kind, prop)
	if !ok || source.SecretPresence || source.From != from || value == nil {
		return
	}
	properties[prop] = value
}

// aesKeyProperty — ключ шифрования object-тома в NGP (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:83).
const aesKeyProperty = "aes_key_hex"

// volumeSecretNames переводит имена секретов NGP тома в имена свойств контракта: aes_key_hex —
// encryptionKey (vms.volume/1 1.6).
func volumeSecretNames(set map[string]bool) map[string]bool {
	if !set[aesKeyProperty] {
		return set
	}
	result := make(map[string]bool, len(set))
	for name, present := range set {
		if name != aesKeyProperty {
			result[name] = present
		}
	}
	result["encryptionKey"] = true
	return result
}

func secretPresence(kind string, values map[string]bool) map[string]bool {
	var result map[string]bool
	for prop, present := range values {
		source, ok := kinds.Source(kind, prop)
		if !ok || !source.SecretPresence || !present {
			continue
		}
		if result == nil {
			result = map[string]bool{}
		}
		result[prop] = true
	}
	return result
}

func consoleKind(ngpType string) (string, error) {
	kind, ok := kinds.Of(ngpType)
	if !ok {
		return "", fmt.Errorf("неизвестный тип NGP %q", ngpType)
	}
	return kind, nil
}

func validateSnapshot(snapshot Snapshot) error {
	if err := validateNGPUID("Domain", snapshot.Domain.UID); err != nil {
		return err
	}
	for _, node := range snapshot.Nodes {
		if err := validateNGPUID("Node", node.UID); err != nil {
			return err
		}
	}
	for _, device := range snapshot.Devices {
		if err := validateNGPUID("DeviceIpint", device.UID); err != nil {
			return err
		}
	}
	for _, camera := range snapshot.Cameras {
		if err := validateNGPUID("domain.Camera", camera.AccessPoint); err != nil {
			return err
		}
		for _, stream := range camera.Streams {
			if err := validateNGPUID("Streaming", stream.AccessPoint); err != nil {
				return err
			}
		}
	}
	for _, group := range snapshot.Groups {
		if err := validateNGPUID("Group", group.UID); err != nil {
			return err
		}
	}
	for _, storage := range snapshot.Storages {
		if err := validateNGPUID("MultimediaStorage", storage.UID); err != nil {
			return err
		}
	}
	for _, volume := range snapshot.Volumes {
		if err := validateNGPUID("ArchiveVolume", volume.UID); err != nil {
			return err
		}
	}
	for _, detector := range snapshot.Detectors {
		if err := validateNGPUID("AVDetector", detector.UID); err != nil {
			return err
		}
	}
	return nil
}

func validateNGPUID(ngpType, uid string) error {
	if uid == "" {
		return fmt.Errorf("пустой uid NGP у %s", ngpType)
	}
	return nil
}

func checkGroupCycles(groups []Group) error {
	parents := make(map[string]string, len(groups))
	for _, group := range groups {
		if group.UID != defaultGroupUID {
			parents[group.UID] = group.ParentID
		}
	}
	state := make(map[string]uint8, len(parents))
	var visit func(string) error
	visit = func(uid string) error {
		switch state[uid] {
		case 1:
			return fmt.Errorf("цикл родителей групп: %q", uid)
		case 2:
			return nil
		}
		state[uid] = 1
		parent := parents[uid]
		if _, ok := parents[parent]; ok {
			if err := visit(parent); err != nil {
				return err
			}
		}
		state[uid] = 2
		return nil
	}
	for _, group := range groups {
		if group.UID == defaultGroupUID {
			continue
		}
		if err := visit(group.UID); err != nil {
			return err
		}
	}
	return nil
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func cloneEntry(entry Entry) Entry {
	entry.Folders = append([]string(nil), entry.Folders...)
	entry.Archives = append([]string(nil), entry.Archives...)
	entry.Properties = cloneProperties(entry.Properties)
	if entry.Secrets != nil {
		secrets := entry.Secrets
		entry.Secrets = make(map[string]bool, len(secrets))
		for name, present := range secrets {
			entry.Secrets[name] = present
		}
	}
	return entry
}

func cloneProperties(properties map[string]any) map[string]any {
	if properties == nil {
		return nil
	}
	cloned := make(map[string]any, len(properties))
	for name, value := range properties {
		cloned[name] = cloneProperty(value)
	}
	return cloned
}

func cloneProperty(value any) any {
	switch value := value.(type) {
	case map[string]any:
		return cloneProperties(value)
	case []any:
		cloned := make([]any, len(value))
		for i, item := range value {
			cloned[i] = cloneProperty(item)
		}
		return cloned
	case []string:
		return append([]string(nil), value...)
	default:
		return value
	}
}

// ServerOffline сообщает, что сервер камеры недоступен, даже если его свойства скрыты правами или связью.
func (i *Index) ServerOffline(uid string) bool {
	serverID, _ := i.cameraServer.get(uid)
	if serverID == "" {
		return false
	}
	server, ok := i.entry(serverID)
	if ok && server.Status.Link == "offline" {
		return true
	}
	entry, hasEntry := i.entry(uid)
	for _, dangling := range i.dangling {
		if hasEntry && dangling.Kind == "camera" && dangling.NGPUID == entry.NGPUID {
			server, ok := i.entry(dangling.Target)
			if ok && server.Status.Link == "offline" {
				return true
			}
		}
	}
	return false
}

// WithStatus возвращает копию индекса с новым состоянием одной записи.
// Копируются только затронутые части карт, пути B-деревьев и малые срезы корзин записи;
// остальное новый индекс делит со старым (план «Большой домен», раздел 3.1).
func (i *Index) WithStatus(uid string, status Status) *Index {
	old, ok := i.entry(uid)
	if !ok || old.Status == status {
		return i
	}
	entry := *old
	entry.Status = status
	return i.withReplaced([]replacement{{old: old, new: &entry}})
}

// replacement — замена записи индекса новой с тем же uid.
type replacement struct {
	old, new *Entry
}

// withReplaced заменяет записи новыми. Ключи корзин (вид, родитель, папки, архивы, ссылки, сервер,
// имя и uid) у замены обязаны совпадать с прежней записью: меняется только содержимое.
// Все корзины держат один указатель записи, поэтому прежняя запись ищется сравнением указателей.
func (i *Index) withReplaced(replacements []replacement) *Index {
	updated := *i
	byUID := i.byUID.edit()
	children := newSliceEdit(i.children)
	folderMembers := newSliceEdit(i.folderMembers)
	serverCameras := newSliceEdit(i.serverCameras)
	archiveCameras := newSliceEdit(i.archiveCameras)
	cameraDetectors := newSliceEdit(i.cameraDetectors)
	byRef := newSliceEdit(i.byRef)
	updated.ordered = i.ordered.Clone()
	updated.byKind = make(map[string]*entryTree, len(i.byKind))
	for kind, tree := range i.byKind {
		updated.byKind[kind] = tree
	}
	clonedKinds := make(map[string]bool)
	for _, r := range replacements {
		entry := r.new
		byUID.put(entry.UID, entry)
		updated.ordered.ReplaceOrInsert(entry)
		if tree := updated.byKind[entry.Kind]; tree != nil {
			if !clonedKinds[entry.Kind] {
				tree = tree.Clone()
				updated.byKind[entry.Kind] = tree
				clonedKinds[entry.Kind] = true
			}
			tree.ReplaceOrInsert(entry)
		}
		children.replace(entry.ParentID, r)
		for _, folderID := range entry.Folders {
			folderMembers.replace(folderID, r)
		}
		if serverID, _ := i.cameraServer.get(entry.UID); serverID != "" {
			serverCameras.replace(serverID, r)
		}
		for _, archiveID := range entry.Archives {
			archiveCameras.replace(archiveID, r)
		}
		if entry.Kind == "det" && entry.ParentID != "" {
			cameraDetectors.replace(entry.ParentID, r)
		}
		for _, ref := range entryReferences(*entry) {
			byRef.replace(ref, r)
		}
	}
	updated.byUID = byUID.done()
	updated.children = children.done()
	updated.folderMembers = folderMembers.done()
	updated.serverCameras = serverCameras.done()
	updated.archiveCameras = archiveCameras.done()
	updated.cameraDetectors = cameraDetectors.done()
	updated.byRef = byRef.done()
	return &updated
}

// sliceEdit — правка карты корзин: срез корзины копируется один раз за правку.
type sliceEdit struct {
	parts *partEdit[[]*Entry]
	owned map[string]bool
}

func newSliceEdit(m partMap[[]*Entry]) *sliceEdit {
	return &sliceEdit{parts: m.edit(), owned: make(map[string]bool)}
}

func (e *sliceEdit) replace(key string, r replacement) {
	entries, ok := e.parts.get(key)
	if !ok {
		return
	}
	for n, entry := range entries {
		if entry != r.old {
			continue
		}
		if !e.owned[key] {
			entries = append([]*Entry(nil), entries...)
			e.parts.put(key, entries)
			e.owned[key] = true
		}
		entries[n] = r.new
		return
	}
}

func (e *sliceEdit) done() partMap[[]*Entry] {
	return e.parts.done()
}

// streamUIDFromAccessPoint выводит uid Streaming из точки доступа потока, когда канал не прочитан.
// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:285-286 — точка доступа <устройство>/SourceEndpoint.video:<канал>:<поток>,
// у потока 0 она совпадает с точкой доступа камеры; :716 — uid потока <канал>/Streaming.<поток>.
// Нестандартная точка доступа остаётся uid как есть.
func streamUIDFromAccessPoint(accessPoint string) string {
	device, endpoint, ok := strings.Cut(accessPoint, "/SourceEndpoint.video:")
	if !ok {
		return accessPoint
	}
	channel, stream, ok := strings.Cut(endpoint, ":")
	if !ok || !allDigits(channel) || !allDigits(stream) {
		return accessPoint
	}
	return device + "/VideoChannel." + channel + "/Streaming." + stream
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

const nodeNameProperty = "nodeName"

// NodeNameOf возвращает имя узла NGP из EnumerateNodes, а не отображаемое имя сервера.
func NodeNameOf(entry Entry) string {
	if name, _ := entry.Properties[nodeNameProperty].(string); name != "" {
		return name
	}
	return entry.Name
}

var serverInfoPropertyNames = []string{
	"version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "logLevel",
}

func nodeProperties(node Node) map[string]any {
	properties := map[string]any{"allocated": node.Allocated}
	for _, name := range serverInfoPropertyNames {
		properties[name] = ""
	}
	for name, value := range node.Properties {
		properties[name] = value
	}
	properties["state"], properties["stateText"] = ServerState(node.State)
	if node.ID != "" {
		properties[nodeNameProperty] = node.ID
	}
	if node.Disks != nil {
		properties[diskProperty] = node.Disks
	}
	return properties
}

// ServerState проецирует состояние узла NGP в vms.server/1 1.4 (план 3.1, раздел 3.5).
func ServerState(state string) (string, string) {
	switch state {
	case "STARTED":
		return "active", "Работает"
	case "STOPPED":
		return "stopped", "Остановлен"
	default:
		return "noLink", "Нет связи"
	}
}

// keepServerInfoProperties сохраняет кэш, когда пересборка идёт без serverinfo.Source.
func keepServerInfoProperties(properties map[string]any, prev *Index, uid string) {
	if prev == nil {
		return
	}
	old, err := prev.Get(uid)
	if err != nil {
		return
	}
	for _, name := range serverInfoPropertyNames {
		if value, ok := old.Properties[name]; ok {
			properties[name] = value
		}
	}
}

// textSourceAccessPoint — точка журнала TextEvent источника кассы: последний шаг uid
// TextEventSource.<id> NGP заменяет на SourceEndpoint.textEvent:<id>
// (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:1670, IpintConfiguratorHelper.cpp:1836-1838, :1856-1861).
// Её ждут ReadTextEvents и TextEvent.text_source. "" — uid не источника.
func textSourceAccessPoint(uid string) string {
	cut := strings.LastIndex(uid, "/TextEventSource.")
	if cut < 0 {
		return ""
	}
	return uid[:cut] + "/SourceEndpoint.textEvent:" + uid[cut+len("/TextEventSource."):]
}
