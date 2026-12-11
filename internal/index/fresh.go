package index

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
)

// ErrCameraUnreachable — NGP назвал камеру недоступной: узел камеры выпал (план 1.1, раздел 3.4: 502).
var ErrCameraUnreachable = errors.New("узел камеры недоступен")

// CameraSource — вызовы NGP для свежего чтения камер под записью (ADR-008, шаги 2 и 8); *ngp.Conn подходит.
type CameraSource interface {
	BatchGetCameras(ctx context.Context, accessPoints []string) (cameras []ngp.Camera, notFound, unreachable []string, err error)
	ListUnitsStream(ctx context.Context, uids []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
	ListGroups(ctx context.Context) ([]ngp.Group, error)
	ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) (units []ngp.Unit, notFound []string, unreachable []string, err error)
}

// FreshCamera — камера, только что прочитанная из NGP, в том же виде, что запись индекса.
// Entry.Version — хэш ADR-005; версию записи SharedKV подставляет ApplyRecord.
type FreshCamera struct {
	Entry Entry
	// Access — Camera.camera_access текущей сессии (ngp.CameraAccessFull — право записи).
	Access int32
	// DeviceUID и ChannelUID — объекты NGP, в которые пишутся поля камеры (план 1.1, раздел 3.2).
	// ChannelUID пуст, если пакет видеоканалов не прочитан.
	DeviceUID  string
	ChannelUID string
	// SingleChannel — у устройства камеры в индексе ровно одна камера (видеоканал). Тогда NGP
	// называет камеру именем устройства, если имя канала пустое
	// (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170, ComponentModel.cpp:2144-2147),
	// и правка имени пишет имя в устройство (Р-ПП-2).
	SingleChannel bool
	PrivacyMasks  []PrivacyMask
	// Streams — потоки камеры из того же мини-снимка, с версиями-хэшами Rebuild; их подставляет
	// точечное перечитывание (PatchCameras), WithCameras оставляет потоки индекса.
	Streams []Entry
	// Detectors и Children использует пакетный точечный путь БД-4б: Children=true означает,
	// что потоки и детекторы прочитаны и отсутствующие дети удаляются.
	Detectors       []Entry
	Storages        []Entry
	Children        bool
	Added           bool
	archiveBindings map[string]map[string]any
	defaultArchive  string
	detectorAP      map[string]string
	meta            cameraMeta
}

// Hashes считает хэши групп свежей камеры тем же кодом, что HashGroups индекса. props — props записи
// SharedKV (после правки — новые). Группа archive пуста, если мини-снимок не читал хранилища.
func (f FreshCamera) Hashes(props map[string]any) (unitver.Hashes, error) {
	return hashCamera(f.Entry, f.meta, props)
}

// DeviceCameras — камеры индекса на том же устройстве NGP, что uid, включая её саму; по ним берётся
// захват для login и password (ADR-008, шаг 5). Камеры нет в индексе — nil.
func (i *Index) DeviceCameras(uid string) []string {
	meta, ok := i.cameraMeta.get(uid)
	if !ok {
		return nil
	}
	if meta.deviceUID == "" {
		return []string{uid}
	}
	cameras, _ := i.deviceCameras.get(meta.deviceUID)
	return slices.Clone(cameras)
}

// CameraObjects — объекты NGP камеры uid: устройство DeviceIpint и видеоканал VideoChannel. Пустой uid —
// индекс объекта не знает (узел выпал, пакет видеоканалов не прочитан); ok=false — uid не камера индекса.
func (i *Index) CameraObjects(uid string) (deviceUID, channelUID string, ok bool) {
	meta, ok := i.cameraMeta.get(uid)
	if !ok {
		return "", "", false
	}
	return meta.deviceUID, meta.channelUID, true
}

// LoadCameras свежо читает камеры uids из NGP мини-снимком: BatchGetCameras, дети узлов камер
// (устройства), группы и пакет видеоканалов — и собирает их тем же Rebuild, что индекс (план 1.1,
// раздел 3.1: не пересборка индекса). Домен и узлы берутся из idx. Хранилища не читаются: поля
// архива и Archives переносятся из idx, группа archive хэша — «неизвестно».
// Камеры нет в idx или NGP её не нашёл — ErrNotFound; узел камеры недоступен — ErrCameraUnreachable.
// Ctx несёт токен пользователя.
func LoadCameras(ctx context.Context, src CameraSource, idx *Index, uids []string) (map[string]FreshCamera, error) {
	snapshot := Snapshot{}
	known := make(map[string]Entry, len(uids))
	accessPoints := make([]string, 0, len(uids))
	nodeSet := map[string]Node{}
	for _, uid := range uids {
		stored, ok := idx.entry(uid)
		if _, camera := idx.cameraMeta.get(uid); !ok || !camera {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, uid)
		}
		entry := *stored
		known[uid] = entry
		accessPoints = append(accessPoints, entry.NGPUID)
		if snapshot.Domain.UID == "" {
			if domain, ok := idx.entry(entry.DomainID); ok {
				snapshot.Domain = Domain{UID: domain.NGPUID, Name: domain.Name}
			}
		}
		serverID, _ := idx.cameraServer.get(uid)
		if node, ok := idx.entry(serverID); ok {
			allocated, _ := node.Properties["allocated"].(bool)
			nodeSet[node.NGPUID] = Node{UID: node.NGPUID, Name: node.Name, Allocated: allocated}
		}
	}

	cameras, notFound, unreachable, err := src.BatchGetCameras(ctx, accessPoints)
	if err != nil {
		return nil, fmt.Errorf("чтение камер: %w", err)
	}
	if len(unreachable) > 0 {
		return nil, fmt.Errorf("%w: %v", ErrCameraUnreachable, unreachable)
	}
	if len(notFound) > 0 {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, notFound)
	}
	access := make(map[string]int32, len(cameras))
	for _, camera := range cameras {
		snapshot.Cameras = append(snapshot.Cameras, snapshotCamera(camera))
		access[camera.AccessPoint] = camera.Access
	}

	nodeUIDs := slices.Sorted(maps.Keys(nodeSet))
	for _, uid := range nodeUIDs {
		snapshot.Nodes = append(snapshot.Nodes, nodeSet[uid])
	}
	if len(nodeUIDs) > 0 {
		devices := make(map[string]bool, len(cameras))
		for _, camera := range cameras {
			devices[camera.DeviceID] = true
		}
		nodeUnits, _, unreachableNodes, err := src.ListUnitsStream(ctx, nodeUIDs, 5)
		if err != nil {
			return nil, fmt.Errorf("чтение устройств: %w", err)
		}
		missing := make(map[string]bool, len(nodeUIDs))
		for _, uid := range nodeUIDs {
			missing[uid] = true
		}
		for _, node := range nodeUnits {
			delete(missing, node.UID)
			for _, child := range node.Children {
				if child.Type == "DeviceIpint" && devices[child.UID] {
					snapshot.Devices = append(snapshot.Devices, snapshotDevice(node.UID, child))
				}
			}
		}
		for _, uid := range unreachableNodes {
			missing[uid] = true
		}
		snapshot.MissingNodes = slices.Sorted(maps.Keys(missing))
		loadFullDevices(ctx, src, snapshot.Devices)
	}

	groups, err := src.ListGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("чтение групп: %w", err)
	}
	for _, group := range groups {
		snapshot.Groups = append(snapshot.Groups, Group{UID: group.UID, Name: group.Name, ParentID: group.ParentID})
	}
	loadChannelBatch(ctx, src, &snapshot)

	built, err := Rebuild(snapshot, idx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]FreshCamera, len(uids))
	for _, uid := range uids {
		stored, ok := built.entry(uid)
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, uid)
		}
		entry := withArchiveFields(*stored, known[uid])
		meta, _ := built.cameraMeta.get(uid)
		var streams []Entry
		for _, child := range built.childrenOf(uid) {
			if child.Kind == "stream" {
				streams = append(streams, cloneEntry(*child))
			}
		}
		out[uid] = FreshCamera{
			Streams:       streams,
			Storages:      embeddedStoragesOf(built, uid),
			Entry:         cloneEntry(entry),
			Access:        access[entry.NGPUID],
			DeviceUID:     meta.deviceUID,
			ChannelUID:    meta.channelUID,
			SingleChannel: meta.deviceUID != "" && len(idx.DeviceCameras(uid)) == 1,
			PrivacyMasks:  slices.Clone(meta.privacyMasks),
			meta:          meta,
		}
	}
	return out, nil
}

func embeddedStoragesOf(idx *Index, cameraUID string) []Entry {
	var result []Entry
	for entry := range idx.kindAll("storage") {
		ids, _ := entry.Properties["edgeCameraUIDs"].([]string)
		if slices.Contains(ids, cameraUID) {
			result = append(result, cloneEntry(*entry))
		}
	}
	return result
}

// mergeEmbeddedStorage вливает в pending встроенное хранилище из чтения части камер устройства (А8-1). Чтение
// знает только свои камеры, поэтому остальные каналы и их забор берутся из записи индекса, а версия и поля
// бакенда — из неё же. fresh — камеры правки, deleted — uid, которые правка удаляет.
func (i *Index) mergeEmbeddedStorage(pending map[string]Entry, storage Entry, fresh map[string]FreshCamera, deleted []string) error {
	base, ok := pending[storage.UID]
	if !ok {
		if stored, exists := i.entry(storage.UID); exists {
			base, ok = cloneEntry(*stored), true
		}
	}
	merged := cloneEntry(storage)
	if ok {
		accessPoint := func(uid string) string {
			if camera, ok := fresh[uid]; ok {
				return camera.Entry.NGPUID
			}
			if camera, ok := i.entry(uid); ok {
				return camera.NGPUID
			}
			return ""
		}
		cameras, _ := storage.Properties["edgeCameraUIDs"].([]string)
		active, _ := storage.Properties["edgeActiveArchives"].(map[string]string)
		baseCameras, _ := base.Properties["edgeCameraUIDs"].([]string)
		baseActive, _ := base.Properties["edgeActiveArchives"].(map[string]string)
		read := slices.Clone(cameras)
		cameras, active = slices.Clone(cameras), maps.Clone(active)
		for _, uid := range baseCameras {
			if slices.Contains(read, uid) || slices.Contains(deleted, uid) || accessPoint(uid) == "" {
				continue
			}
			cameras = append(cameras, uid)
			if archiveID, ok := baseActive[uid]; ok {
				active[uid] = archiveID
			}
		}
		slices.SortFunc(cameras, func(a, b string) int { return strings.Compare(accessPoint(a), accessPoint(b)) })
		merged.ParentID = cameras[0]
		if !slices.Contains(read, cameras[0]) || merged.Status.Link == "unknown" {
			merged.Status = base.Status
		}
		merged.Properties["edgeCameraUIDs"] = cameras
		merged.Properties["edgeActiveArchives"] = active
		merged.Properties["replication"] = edgeProjection(cameras, active)
		if stored, ok := base.Properties[edgeStoredProperty].(map[string]any); ok {
			merged.Properties["replication"] = edgeReplicationView(merged, stored)
			merged.Properties[edgeStoredProperty] = stored
		}
		merged.Version = base.Version
	}
	if _, _, recorded := unitver.ParseVersion(merged.Version); !recorded {
		version, err := hashVersion(merged)
		if err != nil {
			return fmt.Errorf("версия storage %q: %w", storage.UID, err)
		}
		merged.Version = version
	}
	pending[storage.UID] = merged
	return nil
}

// withArchiveFields переносит в свежую камеру поля архива из индекса: свежее чтение хранилищ не читает.
func withArchiveFields(fresh, indexed Entry) Entry {
	properties := cloneProperties(fresh.Properties)
	for name := range properties {
		if cameraGroup(name) == groupArchive {
			delete(properties, name)
		}
	}
	for name, value := range indexed.Properties {
		if cameraGroup(name) == groupArchive {
			properties[name] = cloneProperty(value)
		}
	}
	fresh.Properties = properties
	fresh.Archives = slices.Clone(indexed.Archives)
	return fresh
}

// WithCameras подставляет свежие камеры в индекс: писатель показывает своё содержимое сразу после
// записи, не дожидаясь события NGP (ADR-008, «Протокол записи»). Полнота группы archive и потоки
// камеры остаются от индекса. Версии подставляет следующий WithVersions.
func (i *Index) WithCameras(fresh map[string]FreshCamera) *Index {
	if len(fresh) == 0 {
		return i
	}
	delta := Delta{cameraMeta: make(map[string]cameraMeta, len(fresh))}
	storages := map[string]Entry{}
	for uid, f := range fresh {
		old, ok := i.entry(uid)
		if !ok {
			continue
		}
		entry := f.Entry
		entry.ParentID = old.ParentID
		entry.Order = old.Order
		entry.Version = old.Version
		delta.Entries = append(delta.Entries, entry)
		for _, storage := range f.Storages {
			if err := i.mergeEmbeddedStorage(storages, storage, fresh, nil); err != nil {
				panic(fmt.Errorf("точечная правка свежих камер: %w", err))
			}
		}
		meta := f.meta
		oldMeta, _ := i.cameraMeta.get(uid)
		meta.archive = oldMeta.archive
		delta.cameraMeta[uid] = meta
	}
	delta.Entries = slices.AppendSeq(delta.Entries, maps.Values(storages))
	idx, _, err := Patch(i, delta)
	if err != nil {
		panic(fmt.Errorf("точечная правка свежих камер: %w", err))
	}
	return idx
}
