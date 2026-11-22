package index

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

// RefreshDevice — новый пакет устройства; NodeUID нужен для той же связи с сервером, что в Rebuild.
type RefreshDevice struct {
	UID     string
	NodeUID string
}

// RefreshStorage — хранилище, которое читается по uid либо по точке доступа.
type RefreshStorage struct {
	UID           string
	AccessPoint   string
	NodeUID       string
	Added         bool
	ByAccessPoint bool
}

// RefreshRequest — план одной пачки событий. Изменённые камеры называются внешним uid,
// новые камеры — точкой доступа, удаления выполняются без чтения NGP.
type RefreshRequest struct {
	Cameras         []string
	AddedCameras    []string
	AddedDevices    []RefreshDevice
	RemovedCameras  []string
	RemovedDevices  []string
	Storages        []RefreshStorage
	RemovedStorages []string
	// Components — события потоков и детекторов, которые должна поглотить эта же пачка.
	Components []string
}

// FreshStorage — хранилище, его тома и привязки из одного свежего поддерева NGP.
type FreshStorage struct {
	Entry    Entry
	Volumes  []Entry
	Bindings []Binding
	Added    bool
	meta     storageMeta
}

// Refresh — результат чтения одной пачки, готовый к применению к актуальному индексу.
type Refresh struct {
	Fresh    map[string]FreshCamera
	Storages map[string]FreshStorage
	Records  map[string]unitver.Record
	Delete   []string
	Dangling []Dangling

	removedNGP map[string]bool
}

// ReadRefresh читает затронутые камеры и хранилища одним мини-снимком. Для новых камер дополнительно
// читаются хранилища их серверов: привязка создаётся вместе с камерой без события хранилища.
func ReadRefresh(ctx context.Context, src CameraSource, kv unitver.KV, versions *unitver.Store, idx *Index, req RefreshRequest) (Refresh, error) {
	out := Refresh{Fresh: map[string]FreshCamera{}, Storages: map[string]FreshStorage{}, removedNGP: map[string]bool{}}
	removedCameras := map[string]bool{}
	for _, uid := range req.RemovedCameras {
		removedCameras[uid] = true
	}
	for _, deviceUID := range req.RemovedDevices {
		if device, ok := idx.Device(deviceUID); ok {
			for _, uid := range device.Cameras {
				removedCameras[uid] = true
			}
		}
		out.removedNGP[deviceUID] = true
	}
	for uid := range removedCameras {
		entry, ok := idx.entry(uid)
		if !ok {
			return Refresh{}, fmt.Errorf("%w: удаляемая камера %s", ErrNotFound, uid)
		}
		out.Delete = append(out.Delete, uid)
		out.removedNGP[entry.NGPUID] = true
		for _, child := range idx.childrenOf(uid) {
			if child.Kind == "stream" || child.Kind == "det" {
				out.Delete = append(out.Delete, child.UID)
				out.removedNGP[child.NGPUID] = true
			}
		}
	}

	existing := map[string]bool{}
	for _, uid := range req.Cameras {
		if !removedCameras[uid] {
			existing[uid] = true
		}
	}
	addedAPs := map[string]bool{}
	for _, ap := range req.AddedCameras {
		addedAPs[ap] = true
	}
	deviceNodes := map[string]string{}
	var deviceUIDs []string
	for _, device := range req.AddedDevices {
		deviceNodes[device.UID] = device.NodeUID
		deviceUIDs = append(deviceUIDs, device.UID)
	}
	if len(deviceUIDs) > 0 {
		units, notFound, unreachable, err := src.ListUnitsStream(ctx, deviceUIDs, 5)
		if err != nil {
			return Refresh{}, fmt.Errorf("чтение новых устройств: %w", err)
		}
		if len(notFound) > 0 || len(unreachable) > 0 {
			return Refresh{}, fmt.Errorf("%w: новые устройства %v %v", ErrNotFound, notFound, unreachable)
		}
		for _, unit := range units {
			for _, child := range unit.Children {
				if child.Type == "VideoChannel" && child.AccessPoint != "" {
					addedAPs[child.AccessPoint] = true
				}
			}
		}
	}

	storageCameras := map[string]bool{}
	for _, storage := range req.Storages {
		if info, ok := storageInfoForRefresh(idx, storage); ok {
			entries, _ := idx.archiveCameras.get(info.UID)
			for _, camera := range entries {
				storageCameras[camera.UID] = true
			}
		}
	}
	for _, storageUID := range req.RemovedStorages {
		info, ok := idx.StorageByUID(storageUID)
		if !ok {
			return Refresh{}, fmt.Errorf("%w: удаляемое хранилище %s", ErrNotFound, storageUID)
		}
		out.Delete = append(out.Delete, info.UID)
		out.removedNGP[info.NGPUID] = true
		out.removedNGP[info.AccessPoint] = true
		for _, child := range idx.childrenOf(info.UID) {
			if child.Kind == "volume" {
				out.Delete = append(out.Delete, child.UID)
				out.removedNGP[child.NGPUID] = true
			}
		}
		entries, _ := idx.archiveCameras.get(info.UID)
		for _, camera := range entries {
			storageCameras[camera.UID] = true
		}
	}

	recordUIDs := slices.Sorted(maps.Keys(existing))
	for uid := range existing {
		for _, detector := range idx.detectorsOf(uid) {
			recordUIDs = append(recordUIDs, detector.UID)
		}
	}
	for uid := range storageCameras {
		recordUIDs = append(recordUIDs, uid)
	}
	for ap := range addedAPs {
		recordUIDs = append(recordUIDs, extid.FromNGP(ap))
	}
	recordUIDs = sortedPatchUIDs(mapFromSlice(recordUIDs))
	var read map[string]unitver.Record
	var err error
	if kv != nil && versions != nil && len(recordUIDs) > 0 {
		if read, err = versions.ReadKeys(ctx, kv, recordUIDs); err != nil {
			return Refresh{}, fmt.Errorf("записи SharedKV: %w", err)
		}
	}

	accessPoints := make([]string, 0, len(existing)+len(addedAPs))
	for _, uid := range slices.Sorted(maps.Keys(existing)) {
		entry, ok := idx.entry(uid)
		if !ok {
			return Refresh{}, fmt.Errorf("%w: камера %s", ErrNotFound, uid)
		}
		accessPoints = append(accessPoints, entry.NGPUID)
	}
	for _, ap := range slices.Sorted(maps.Keys(addedAPs)) {
		if entry, ok := idx.ByNGP(ap); ok && entry.Kind == "camera" {
			existing[entry.UID] = true
			delete(addedAPs, ap)
			accessPoints = append(accessPoints, ap)
			continue
		}
		accessPoints = append(accessPoints, ap)
	}
	if len(accessPoints) == 0 {
		read, err = readStorageRefresh(ctx, src, kv, versions, idx, req, &out, read)
		if err != nil {
			return Refresh{}, err
		}
		if err := observeRefresh(ctx, kv, versions, read, &out); err != nil {
			return Refresh{}, err
		}
		if err := refreshComponentsCovered(out, req.Components); err != nil {
			return Refresh{}, err
		}
		out.Delete = sortedPatchUIDs(mapFromSlice(out.Delete))
		out.Dangling = refreshDangling(idx, nil, out.removedNGP, refreshSources(out))
		return out, nil
	}

	cameras, notFound, unreachable, err := src.BatchGetCameras(ctx, accessPoints)
	if err != nil {
		return Refresh{}, fmt.Errorf("чтение камер: %w", err)
	}
	if len(notFound) > 0 || len(unreachable) > 0 {
		return Refresh{}, fmt.Errorf("%w: камеры %v %v", ErrNotFound, notFound, unreachable)
	}
	cameraByAP := make(map[string]ngp.Camera, len(cameras))
	for _, camera := range cameras {
		cameraByAP[camera.AccessPoint] = camera
	}

	snapshot := Snapshot{}
	nodeSet := map[string]Node{}
	deviceSet := map[string]bool{}
	for _, camera := range cameras {
		deviceSet[camera.DeviceID] = true
		uid := extid.FromNGP(camera.AccessPoint)
		if domain, ok := cameraDomain(idx, uid); ok {
			snapshot.Domain = domain
		}
	}
	for uid := range existing {
		serverID, _ := idx.cameraServer.get(uid)
		if node, ok := idx.entry(serverID); ok {
			allocated, _ := node.Properties["allocated"].(bool)
			nodeSet[node.NGPUID] = Node{UID: node.NGPUID, Name: node.Name, Allocated: allocated, State: node.Status.Link}
		}
	}
	for _, camera := range cameras {
		uid := extid.FromNGP(camera.AccessPoint)
		if _, ok := idx.cameraMeta.get(uid); ok {
			continue
		}
		nodeUID := deviceNodes[camera.DeviceID]
		if nodeUID == "" {
			if device, ok := idx.Device(camera.DeviceID); ok && len(device.Cameras) > 0 {
				serverID, _ := idx.cameraServer.get(device.Cameras[0])
				if server, ok := idx.entry(serverID); ok {
					nodeUID = server.NGPUID
				}
			}
		}
		if nodeUID == "" {
			return Refresh{}, fmt.Errorf("%w: узел нового устройства %s", ErrNotFound, camera.DeviceID)
		}
		node, ok := refreshServer(idx, nodeUID)
		if !ok || node.Kind != "server" {
			return Refresh{}, fmt.Errorf("%w: сервер %s", ErrNotFound, nodeUID)
		}
		allocated, _ := node.Properties["allocated"].(bool)
		nodeSet[node.NGPUID] = Node{UID: node.NGPUID, Name: node.Name, Allocated: allocated}
		if snapshot.Domain.UID == "" {
			if domain, ok := idx.entry(node.DomainID); ok {
				snapshot.Domain = Domain{UID: domain.NGPUID, Name: domain.Name}
			}
		}
	}
	if snapshot.Domain.UID == "" && len(req.Cameras) > 0 {
		entry, _ := idx.entry(req.Cameras[0])
		if domain, ok := idx.entry(entry.DomainID); ok {
			snapshot.Domain = Domain{UID: domain.NGPUID, Name: domain.Name}
		}
	}

	nodeUIDs := slices.Sorted(maps.Keys(nodeSet))
	for _, uid := range nodeUIDs {
		snapshot.Nodes = append(snapshot.Nodes, nodeSet[uid])
	}
	selectedAPs := map[string]bool{}
	for _, camera := range cameras {
		snapshot.Cameras = append(snapshot.Cameras, snapshotCamera(camera))
		selectedAPs[camera.AccessPoint] = true
	}
	storageNodes := map[string]string{}
	if len(nodeUIDs) > 0 {
		nodeUnits, _, unreachableNodes, err := src.ListUnitsStream(ctx, nodeUIDs, 5)
		if err != nil {
			return Refresh{}, fmt.Errorf("чтение устройств: %w", err)
		}
		if len(unreachableNodes) > 0 {
			return Refresh{}, fmt.Errorf("%w: %v", ErrCameraUnreachable, unreachableNodes)
		}
		for _, node := range nodeUnits {
			for _, child := range node.Children {
				switch child.Type {
				case "DeviceIpint":
					if deviceSet[child.UID] {
						snapshot.Devices = append(snapshot.Devices, Device{
							UID: child.UID, NodeUID: node.UID, Properties: child.Properties,
							SecretsSet: child.SecretsSet, ETag: child.ConfigETag,
						})
					}
				case "AVDetector":
					cameraAP, _ := child.Traits["camera_ref"].(string)
					if selectedAPs[cameraAP] {
						snapshot.Detectors = append(snapshot.Detectors, Detector{
							UID: child.UID, Name: child.DisplayName, CameraAP: cameraAP, AccessPoint: child.AccessPoint,
							Enabled: child.Status == "UNIT_STATUS_ACTIVE", Kind: "other",
						})
					}
				case "MultimediaStorage":
					if len(addedAPs) > 0 {
						storageNodes[child.UID] = node.UID
					}
				}
			}
		}
		loadFullDevices(ctx, src, snapshot.Devices)
	}

	groups, err := src.ListGroups(ctx)
	if err != nil {
		return Refresh{}, fmt.Errorf("чтение групп: %w", err)
	}
	for _, group := range groups {
		snapshot.Groups = append(snapshot.Groups, Group{UID: group.UID, Name: group.Name, ParentID: group.ParentID})
	}
	loadChannelBatch(ctx, src, &snapshot)
	if len(storageNodes) > 0 {
		storageUIDs := slices.Sorted(maps.Keys(storageNodes))
		units, notFound, unreachable, err := src.ListUnitsStream(ctx, storageUIDs, 5)
		if err != nil {
			return Refresh{}, fmt.Errorf("чтение хранилищ новых камер: %w", err)
		}
		if len(notFound) > 0 || len(unreachable) > 0 {
			return Refresh{}, fmt.Errorf("%w: хранилища %v %v", ErrNotFound, notFound, unreachable)
		}
		appendStorageSnapshot(&snapshot, units, storageNodes)
		snapshot.ArchivesComplete = indexArchivesComplete(idx)
	}
	applyDetectorGroups(&snapshot, cameras)
	built, err := Rebuild(snapshot, idx)
	if err != nil {
		return Refresh{}, err
	}

	for _, camera := range cameras {
		uid := extid.FromNGP(camera.AccessPoint)
		stored, ok := built.entry(uid)
		if !ok {
			return Refresh{}, fmt.Errorf("%w: камера %s", ErrNotFound, uid)
		}
		entry := cloneEntry(*stored)
		meta, _ := built.cameraMeta.get(uid)
		_, added := addedAPs[camera.AccessPoint]
		if !added {
			old, ok := idx.entry(uid)
			if !ok {
				return Refresh{}, fmt.Errorf("%w: изменённая камера %s", ErrNotFound, uid)
			}
			entry = withArchiveFields(entry, *old)
			oldMeta, _ := idx.cameraMeta.get(uid)
			meta.archive = oldMeta.archive
		}
		fresh := FreshCamera{
			Entry: entry, Access: cameraByAP[camera.AccessPoint].Access, DeviceUID: meta.deviceUID,
			ChannelUID: meta.channelUID, PrivacyMasks: slices.Clone(meta.privacyMasks), Children: true, Added: added, meta: meta,
		}
		if added {
			fresh.archiveBindings = built.archiveBindingsFor(entry)
		}
		for _, child := range built.childrenOf(uid) {
			switch child.Kind {
			case "stream":
				fresh.Streams = append(fresh.Streams, cloneEntry(*child))
			case "det":
				fresh.Detectors = append(fresh.Detectors, cloneEntry(*child))
			}
		}
		out.Fresh[uid] = fresh
	}
	read, err = readStorageRefresh(ctx, src, kv, versions, idx, req, &out, read)
	if err != nil {
		return Refresh{}, err
	}
	if kv != nil && versions != nil {
		var newDetectors []string
		for _, fresh := range out.Fresh {
			for _, detector := range fresh.Detectors {
				if _, ok := read[detector.UID]; !ok {
					newDetectors = append(newDetectors, detector.UID)
				}
			}
		}
		if len(newDetectors) > 0 {
			extra, err := versions.ReadKeys(ctx, kv, newDetectors)
			if err != nil {
				return Refresh{}, err
			}
			if read == nil {
				read = map[string]unitver.Record{}
			}
			maps.Copy(read, extra)
		}
		seen := make(map[string]unitver.Hashes, len(out.Fresh))
		for uid, fresh := range out.Fresh {
			if seen[uid], err = fresh.Hashes(read[uid].Props); err != nil {
				return Refresh{}, err
			}
			for _, detector := range fresh.Detectors {
				var sum string
				sum, err = versionEntry(detector)
				if err != nil {
					return Refresh{}, err
				}
				seen[detector.UID] = unitver.Hashes{Core: sum}
			}
		}
		observed, err := versions.Observe(ctx, kv, read, seen)
		if err != nil {
			return Refresh{}, fmt.Errorf("сверка записей SharedKV: %w", err)
		}
		out.Records = observed.Records
	}
	if err := refreshComponentsCovered(out, req.Components); err != nil {
		return Refresh{}, err
	}
	out.Delete = sortedPatchUIDs(mapFromSlice(out.Delete))
	out.Dangling = refreshDangling(idx, built, out.removedNGP, refreshSources(out))
	return out, nil
}

// storageInfoForRefresh находит сохранённые идентификаторы хранилища по uid или точке доступа.
func storageInfoForRefresh(idx *Index, storage RefreshStorage) (StorageInfo, bool) {
	if storage.UID != "" {
		return idx.StorageByUID(storage.UID)
	}
	if storage.AccessPoint != "" {
		return idx.StorageByAccessPoint(storage.AccessPoint)
	}
	return StorageInfo{}, false
}

// readStorageRefresh читает поддеревья хранилищ и пересчитывает только камеры с затронутыми привязками.
// Записи новых для плана камер дочитываются одним вызовом после NGP, потому что их uid заранее неизвестны.
func readStorageRefresh(ctx context.Context, src CameraSource, kv unitver.KV, versions *unitver.Store, idx *Index, req RefreshRequest, out *Refresh, read map[string]unitver.Record) (map[string]unitver.Record, error) {
	if len(req.Storages) == 0 && len(req.RemovedStorages) == 0 {
		return read, nil
	}
	snapshot := Snapshot{}
	nodeSet := map[string]Node{}
	storageNodes := map[string]string{}
	var uids, accessPoints []string
	for _, storage := range req.Storages {
		info, known := storageInfoForRefresh(idx, storage)
		nodeUID := storage.NodeUID
		if known {
			if nodeUID == "" {
				nodeUID = info.NodeUID
			}
			if storage.UID == "" {
				storage.UID = info.NGPUID
			}
		}
		if nodeUID != "" {
			node, ok := refreshServer(idx, nodeUID)
			if !ok || node.Kind != "server" {
				return nil, fmt.Errorf("%w: сервер хранилища %s", ErrNotFound, nodeUID)
			}
			allocated, _ := node.Properties["allocated"].(bool)
			nodeSet[node.NGPUID] = Node{UID: node.NGPUID, Name: node.Name, Allocated: allocated}
			if domain, ok := idx.entry(node.DomainID); ok {
				snapshot.Domain = Domain{UID: domain.NGPUID, Name: domain.Name}
			}
			if storage.UID != "" {
				storageNodes[storage.UID] = nodeUID
			}
		}
		if storage.ByAccessPoint && storage.AccessPoint != "" {
			accessPoints = append(accessPoints, storage.AccessPoint)
		} else if storage.UID != "" {
			uids = append(uids, storage.UID)
		} else if storage.AccessPoint != "" {
			accessPoints = append(accessPoints, storage.AccessPoint)
		}
	}
	var units []ngp.Unit
	if len(uids) > 0 {
		loaded, notFound, unreachable, err := src.ListUnitsStream(ctx, slices.Sorted(maps.Keys(mapFromSlice(uids))), 5)
		if err != nil {
			return nil, fmt.Errorf("чтение хранилищ: %w", err)
		}
		if len(notFound) > 0 || len(unreachable) > 0 {
			return nil, fmt.Errorf("%w: хранилища %v %v", ErrNotFound, notFound, unreachable)
		}
		units = append(units, loaded...)
	}
	if len(accessPoints) > 0 {
		loaded, notFound, unreachable, err := src.ListUnitsByAccessPointsStream(ctx, accessPoints, 5)
		if err != nil {
			return nil, fmt.Errorf("чтение хранилищ по точкам доступа: %w", err)
		}
		if len(notFound) > 0 || len(unreachable) > 0 {
			return nil, fmt.Errorf("%w: хранилища %v %v", ErrNotFound, notFound, unreachable)
		}
		units = append(units, loaded...)
	}
	for _, unit := range units {
		if _, ok := storageNodes[unit.UID]; !ok {
			for _, requested := range req.Storages {
				if requested.UID == unit.UID && requested.NodeUID != "" {
					storageNodes[unit.UID] = requested.NodeUID
				}
			}
		}
	}
	for _, uid := range slices.Sorted(maps.Keys(nodeSet)) {
		snapshot.Nodes = append(snapshot.Nodes, nodeSet[uid])
	}
	appendStorageSnapshot(&snapshot, units, storageNodes)
	built, err := Rebuild(snapshot, idx)
	if err != nil && len(snapshot.Storages) > 0 {
		return nil, err
	}
	for _, storage := range snapshot.Storages {
		uid := extid.FromNGP(storage.UID)
		entry, ok := built.entry(uid)
		if !ok {
			return nil, fmt.Errorf("%w: хранилище %s", ErrNotFound, uid)
		}
		fresh := FreshStorage{Entry: cloneEntry(*entry), meta: storageMeta{accessPoint: storage.AccessPoint, etag: storage.ETag}}
		for _, requested := range req.Storages {
			if requested.UID == storage.UID {
				fresh.Added = requested.Added
			}
		}
		for _, child := range built.childrenOf(uid) {
			if child.Kind == "volume" {
				fresh.Volumes = append(fresh.Volumes, cloneEntry(*child))
			}
		}
		for _, binding := range snapshot.Bindings {
			if binding.StorageUID == storage.UID {
				fresh.Bindings = append(fresh.Bindings, binding)
			}
		}
		out.Storages[uid] = fresh
	}

	affected := map[string]bool{}
	for _, requested := range req.Storages {
		if info, ok := storageInfoForRefresh(idx, requested); ok {
			entries, _ := idx.archiveCameras.get(info.UID)
			for _, camera := range entries {
				affected[camera.UID] = true
			}
		}
	}
	for _, storage := range out.Storages {
		for _, binding := range storage.Bindings {
			uid := extid.FromNGP(binding.CameraRef)
			if _, ok := out.Fresh[uid]; ok {
				affected[uid] = true
			} else if _, ok := idx.entry(uid); ok {
				affected[uid] = true
			}
		}
	}
	for _, storageUID := range req.RemovedStorages {
		if info, ok := idx.StorageByUID(storageUID); ok {
			entries, _ := idx.archiveCameras.get(info.UID)
			for _, camera := range entries {
				affected[camera.UID] = true
			}
		}
	}
	for uid := range affected {
		fresh, ok := out.Fresh[uid]
		if !ok {
			old, exists := idx.entry(uid)
			if !exists {
				return nil, fmt.Errorf("%w: камера привязки %s", ErrNotFound, uid)
			}
			meta, _ := idx.cameraMeta.get(uid)
			fresh = FreshCamera{Entry: cloneEntry(*old), meta: meta}
		}
		bindings := cloneArchiveBindings(fresh.archiveBindings)
		if bindings == nil {
			bindings = idx.archiveBindingsFor(fresh.Entry)
		}
		for _, storageUID := range req.RemovedStorages {
			delete(bindings, extid.FromNGP(storageUID))
		}
		for storageUID, storage := range out.Storages {
			delete(bindings, storageUID)
			for _, binding := range storage.Bindings {
				if binding.CameraRef == fresh.Entry.NGPUID {
					bindings[storageUID] = cloneProperties(binding.Properties)
				}
			}
		}
		fresh.Entry.Properties = cloneProperties(fresh.Entry.Properties)
		fresh.Entry.Archives = applyArchiveBindings(fresh.Entry.Properties, bindings)
		fresh.archiveBindings = bindings
		out.Fresh[uid] = fresh
	}
	if kv != nil && versions != nil {
		var extraUIDs []string
		for uid := range out.Fresh {
			if _, ok := read[uid]; !ok {
				extraUIDs = append(extraUIDs, uid)
			}
		}
		if len(extraUIDs) > 0 {
			extra, err := versions.ReadKeys(ctx, kv, extraUIDs)
			if err != nil {
				return nil, err
			}
			if read == nil {
				read = map[string]unitver.Record{}
			}
			maps.Copy(read, extra)
		}
	}
	return read, nil
}

// observeRefresh сверяет все хэши пачки одним Observe, чтобы версии совпали с BuildVersioned.
func observeRefresh(ctx context.Context, kv unitver.KV, versions *unitver.Store, read map[string]unitver.Record, out *Refresh) error {
	if kv == nil || versions == nil {
		return nil
	}
	seen := make(map[string]unitver.Hashes, len(out.Fresh))
	for uid, fresh := range out.Fresh {
		hashes, err := fresh.Hashes(read[uid].Props)
		if err != nil {
			return err
		}
		seen[uid] = hashes
		for _, detector := range fresh.Detectors {
			sum, err := versionEntry(detector)
			if err != nil {
				return err
			}
			seen[detector.UID] = unitver.Hashes{Core: sum}
		}
	}
	observed, err := versions.Observe(ctx, kv, read, seen)
	if err != nil {
		return fmt.Errorf("сверка записей SharedKV: %w", err)
	}
	out.Records = observed.Records
	return nil
}

// refreshComponentsCovered не даёт отбросить событие чужого компонента при склейке с камерой.
func refreshComponentsCovered(out Refresh, components []string) error {
	for _, component := range components {
		covered := out.removedNGP[component]
		for _, camera := range out.Fresh {
			for _, stream := range camera.Streams {
				covered = covered || stream.NGPUID == component
			}
			for _, detector := range camera.Detectors {
				covered = covered || detector.NGPUID == component
			}
		}
		if !covered {
			return fmt.Errorf("%w: компонент %s не принадлежит камерам пачки", ErrNotFound, component)
		}
	}
	return nil
}

// refreshSources собирает идентификаторы NGP, чьи старые оборванные ссылки заменяет эта правка.
func refreshSources(out Refresh) map[string]bool {
	result := map[string]bool{}
	for _, fresh := range out.Fresh {
		result[fresh.Entry.NGPUID] = true
		result[fresh.DeviceUID] = true
	}
	for _, storage := range out.Storages {
		result[storage.Entry.NGPUID] = true
		result[storage.meta.accessPoint] = true
		for _, volume := range storage.Volumes {
			result[volume.NGPUID] = true
		}
	}
	return result
}

// PatchRefresh применяет одну пачку к актуальному индексу и подставляет версии SharedKV.
func (i *Index) PatchRefresh(r Refresh) (*Index, []Change, error) {
	delta := Delta{Delete: slices.Clone(r.Delete), CameraServer: map[string]string{}, cameraMeta: map[string]cameraMeta{},
		archiveBindings: map[string]map[string]map[string]any{}}
	if r.Dangling != nil {
		delta.Dangling = slices.Clone(r.Dangling)
	}
	affected := map[string]bool{}
	for _, uid := range r.Delete {
		if _, ok := i.entry(uid); !ok {
			return nil, nil, fmt.Errorf("%w: удаляемая запись %s", ErrNotFound, uid)
		}
		affected[uid] = true
	}
	for _, uid := range slices.Sorted(maps.Keys(r.Fresh)) {
		fresh := r.Fresh[uid]
		old, exists := i.entry(uid)
		if fresh.Added && exists {
			return nil, nil, fmt.Errorf("новая камера %q уже появилась в индексе", uid)
		}
		if !fresh.Added && !exists {
			return nil, nil, fmt.Errorf("%w: камера %s", ErrNotFound, uid)
		}
		entry := cloneEntry(fresh.Entry)
		if exists {
			entry.ParentID = old.ParentID
			entry.Order = old.Order
			if entry.Status.Link == "" || entry.Status.Link == "unknown" {
				entry.Status = old.Status
			}
		}
		version, err := hashVersion(entry)
		if err != nil {
			return nil, nil, err
		}
		entry.Version = version
		delta.Entries = append(delta.Entries, entry)
		delta.cameraMeta[uid] = fresh.meta
		if fresh.archiveBindings != nil {
			delta.archiveBindings[uid] = fresh.archiveBindings
		}
		serverID, _ := entry.Properties["serverId"].(string)
		delta.CameraServer[uid] = serverID
		affected[uid] = true
		if !fresh.Children {
			continue
		}
		children := map[string]bool{}
		for _, child := range append(slices.Clone(fresh.Streams), fresh.Detectors...) {
			child = cloneEntry(child)
			if prior, ok := i.entry(child.UID); ok && child.Status.Link == "unknown" {
				child.Status = prior.Status
			}
			if child.Version, err = hashVersion(child); err != nil {
				return nil, nil, err
			}
			delta.Entries = append(delta.Entries, child)
			children[child.UID] = true
			affected[child.UID] = true
		}
		if exists {
			for _, child := range i.childrenOf(uid) {
				if (child.Kind == "stream" || child.Kind == "det") && !children[child.UID] {
					delta.Delete = append(delta.Delete, child.UID)
					affected[child.UID] = true
				}
			}
		}
	}
	delta.storageMeta = map[string]storageMeta{}
	for _, uid := range slices.Sorted(maps.Keys(r.Storages)) {
		fresh := r.Storages[uid]
		_, exists := i.entry(uid)
		if fresh.Added && exists {
			return nil, nil, fmt.Errorf("новое хранилище %q уже появилось в индексе", uid)
		}
		if !fresh.Added && !exists {
			return nil, nil, fmt.Errorf("%w: хранилище %s", ErrNotFound, uid)
		}
		entry := cloneEntry(fresh.Entry)
		version, err := hashVersion(entry)
		if err != nil {
			return nil, nil, err
		}
		entry.Version = version
		delta.Entries = append(delta.Entries, entry)
		delta.storageMeta[uid] = fresh.meta
		affected[uid] = true
		volumes := map[string]bool{}
		for _, volume := range fresh.Volumes {
			volume = cloneEntry(volume)
			if volume.Version, err = hashVersion(volume); err != nil {
				return nil, nil, err
			}
			delta.Entries = append(delta.Entries, volume)
			volumes[volume.UID] = true
			affected[volume.UID] = true
		}
		if exists {
			for _, child := range i.childrenOf(uid) {
				if child.Kind == "volume" && !volumes[child.UID] {
					delta.Delete = append(delta.Delete, child.UID)
					affected[child.UID] = true
				}
			}
		}
	}
	if len(delta.Entries) == 0 && len(delta.Delete) == 0 {
		return i, nil, nil
	}
	next, _, err := Patch(i, delta)
	if err != nil {
		return nil, nil, err
	}
	if len(r.Records) > 0 {
		recs := map[string]unitver.Record{}
		for uid, rec := range r.Records {
			if affected[uid] {
				recs[uid] = rec
			}
		}
		next, _ = next.WithVersions(recs, i)
	}
	return next, patchChanges(i, next, affected), nil
}

func refreshServer(idx *Index, reference string) (Entry, bool) {
	if entry, ok := idx.ByNGP(reference); ok && entry.Kind == "server" {
		return entry, true
	}
	if uid, ok := idx.serverByName.get(reference); ok {
		entry, found := idx.entry(uid)
		return *entry, found
	}
	entry, ok := idx.entry(extid.FromNGP(reference))
	if ok && entry.Kind == "server" {
		return *entry, true
	}
	return Entry{}, false
}

func cameraDomain(idx *Index, uid string) (Domain, bool) {
	entry, ok := idx.entry(uid)
	if !ok {
		return Domain{}, false
	}
	domain, ok := idx.entry(entry.DomainID)
	if !ok {
		return Domain{}, false
	}
	return Domain{UID: domain.NGPUID, Name: domain.Name}, true
}

// indexArchivesComplete возвращает доменный признак полноты архивов из любой известной камеры.
func indexArchivesComplete(idx *Index) bool {
	for _, meta := range idx.cameraMeta.all() {
		return meta.archive
	}
	return false
}

// appendStorageSnapshot переводит поддеревья NGP в хранилища, тома и привязки общим для Load и Refresh кодом.
func appendStorageSnapshot(snapshot *Snapshot, units []ngp.Unit, nodes map[string]string) int {
	seen := 0
	for _, storage := range units {
		if storage.Type != "MultimediaStorage" {
			continue
		}
		retentionDays, _ := storage.Properties["day_depth"].(int32)
		storageType, _ := storage.Properties["storage_type"].(string)
		encrypted, _ := storage.Properties["encrypted"].(bool)
		seen++
		snapshot.Storages = append(snapshot.Storages, Storage{
			UID: storage.UID, NodeUID: nodes[storage.UID], Name: storage.DisplayName,
			RetentionDays: int(retentionDays), Storage: storageType, Encrypted: encrypted,
			AccessPoint: storage.AccessPoint, ETag: storage.ConfigETag,
		})
		for _, child := range storage.Children {
			switch child.Type {
			case "ArchiveVolume":
				name := child.DisplayName
				if name == "" {
					name = child.DisplayID
				}
				snapshot.Volumes = append(snapshot.Volumes, Volume{
					UID: child.UID, StorageUID: storage.UID, Name: name,
					Properties: volumeProperties(child), SecretsSet: child.SecretsSet,
				})
			case "ArchiveContext":
				cameraRef, _ := child.Properties["camera_ref"].(string)
				snapshot.Bindings = append(snapshot.Bindings, Binding{
					StorageUID: storage.UID, CameraRef: cameraRef, Properties: child.Properties,
				})
			}
		}
	}
	return seen
}

// refreshDangling сохраняет чужие оборванные ссылки и заменяет только ссылки затронутых объектов.
func refreshDangling(prev, built *Index, removed, refreshed map[string]bool) []Dangling {
	set := map[Dangling]bool{}
	for _, item := range prev.dangling {
		if !removed[item.NGPUID] && !removed[item.Target] && !refreshed[item.NGPUID] && !refreshed[item.Target] {
			set[item] = true
		}
	}
	if built != nil {
		for _, item := range built.dangling {
			if refreshed[item.NGPUID] || refreshed[item.Target] {
				set[item] = true
			}
		}
	}
	out := make([]Dangling, 0, len(set))
	for item := range set {
		out = append(out, item)
	}
	slices.SortFunc(out, func(a, b Dangling) int {
		if a.NGPUID != b.NGPUID {
			return cmpString(a.NGPUID, b.NGPUID)
		}
		return cmpString(a.Target, b.Target)
	})
	return out
}

func cmpString(a, b string) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

func mapFromSlice(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}
