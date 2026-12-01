package index

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"configurator-backend/internal/unitver"
)

// CameraRefresh — свежие камеры и записи SharedKV для точечного перечитывания по событию NGP
// (план «Большой домен», 3.3; БД-4). Читается вне Store.Update, применяется к актуальному индексу.
type CameraRefresh struct {
	Fresh map[string]FreshCamera
	// Records — записи SharedKV после сверки наблюдателя (unitver.Observe); nil — версии-хэши ADR-005.
	Records map[string]unitver.Record
}

// ReadCameraRefresh читает камеры uids так же, как писатель на шаге 2 (internal/httpapi/patch.go,
// readFresh), и тем же порядком, что BuildVersioned: записи SharedKV до NGP, затем LoadCameras,
// хэши и unitver.Observe. Так точечный путь даёт ту же Version, что Rebuild: при содержимом,
// изменённом мимо бакенда, Observe поднимает n, как наблюдатель пересборки. kv == nil — без записей.
// Ctx несёт токен системного аккаунта.
func ReadCameraRefresh(ctx context.Context, src CameraSource, kv unitver.KV, versions *unitver.Store, idx *Index, uids []string) (CameraRefresh, error) {
	var read map[string]unitver.Record
	if kv != nil && versions != nil {
		var err error
		if read, err = versions.ReadKeys(ctx, kv, uids); err != nil {
			return CameraRefresh{}, fmt.Errorf("записи SharedKV: %w", err)
		}
	}
	fresh, err := LoadCameras(ctx, src, idx, uids)
	if err != nil {
		return CameraRefresh{}, err
	}
	if read == nil {
		return CameraRefresh{Fresh: fresh}, nil
	}
	seen := make(map[string]unitver.Hashes, len(fresh))
	for uid, f := range fresh {
		// Группа archive свежего чтения пуста («неизвестно»): Observe её не сверяет.
		if seen[uid], err = f.Hashes(read[uid].Props); err != nil {
			return CameraRefresh{}, err
		}
	}
	observed, err := versions.Observe(ctx, kv, read, seen)
	if err != nil {
		return CameraRefresh{}, fmt.Errorf("сверка записей SharedKV: %w", err)
	}
	return CameraRefresh{Fresh: fresh, Records: observed.Records}, nil
}

// PatchCameras подставляет свежие камеры и их потоки в индекс одной точечной правкой и отдаёт
// изменения (БД-4). В отличие от WithCameras, версия записи — как у Rebuild: хэш итоговой записи
// (ADR-005) или, если есть запись SharedKV, <epoch>.<n> (WithVersions с полом i).
// Поля архива, родитель и порядок камеры берутся из i: свежее чтение хранилищ не читает.
// Камеры, которой уже нет в i, пропускаются: её удаление — дело пересборки.
func (i *Index) PatchCameras(r CameraRefresh) (*Index, []Change, error) {
	if len(r.Fresh) == 0 {
		return i, nil, nil
	}
	delta := Delta{cameraMeta: make(map[string]cameraMeta, len(r.Fresh))}
	affected := make(map[string]bool, len(r.Fresh)*3)
	for _, uid := range slices.Sorted(maps.Keys(r.Fresh)) {
		f := r.Fresh[uid]
		old, ok := i.entry(uid)
		if !ok {
			continue
		}
		entry := withArchiveFields(cloneEntry(f.Entry), *old)
		entry.ParentID = old.ParentID
		entry.Order = old.Order
		if entry.Status.Link == "" || entry.Status.Link == "unknown" {
			entry.Status = old.Status // как Rebuild: связь из события не теряется
		}
		version, err := hashVersion(entry)
		if err != nil {
			return nil, nil, fmt.Errorf("версия камеры %q: %w", uid, err)
		}
		entry.Version = version
		delta.Entries = append(delta.Entries, entry)
		affected[uid] = true
		meta := f.meta
		oldMeta, _ := i.cameraMeta.get(uid)
		meta.archive = oldMeta.archive
		delta.cameraMeta[uid] = meta

		fresh := make(map[string]bool, len(f.Streams))
		for _, stream := range f.Streams {
			stream = cloneEntry(stream)
			if prior, ok := i.entry(stream.UID); ok && stream.Status.Link == "unknown" {
				stream.Status = prior.Status
			}
			if version, err = hashVersion(stream); err != nil {
				return nil, nil, fmt.Errorf("версия потока %q: %w", stream.UID, err)
			}
			stream.Version = version
			delta.Entries = append(delta.Entries, stream)
			fresh[stream.UID] = true
			affected[stream.UID] = true
		}
		for _, storage := range f.Storages {
			storage = cloneEntry(storage)
			if version, err = hashVersion(storage); err != nil {
				return nil, nil, fmt.Errorf("версия storage %q: %w", storage.UID, err)
			}
			storage.Version = version
			delta.Entries = append(delta.Entries, storage)
			fresh[storage.UID] = true
			affected[storage.UID] = true
		}
		for _, child := range i.childrenOf(uid) {
			if (child.Kind == "stream" || child.Kind == "storage") && !fresh[child.UID] {
				delta.Delete = append(delta.Delete, child.UID)
				affected[child.UID] = true
			}
		}
	}
	if len(delta.Entries) == 0 {
		return i, nil, nil
	}
	next, _, err := Patch(i, delta)
	if err != nil {
		return nil, nil, err
	}
	if len(r.Records) > 0 {
		recs := make(map[string]unitver.Record, len(r.Records))
		for uid, rec := range r.Records {
			if affected[uid] {
				recs[uid] = rec
				continue
			}
		}
		next, _ = next.WithVersions(recs, i)
	}
	return next, patchChanges(i, next, affected), nil
}

func hashVersion(entry Entry) (string, error) {
	entry.Version = ""
	return versionEntry(entry)
}

// DeviceInfo — камеры индекса на устройстве NGP (DeviceIpint) и ревизия его пакета.
type DeviceInfo struct {
	Cameras []string
	ETag    string
}

// Devices — все устройства с камерами в индексе по uid пакета (для тестов и отладки: обходит все устройства).
func (i *Index) Devices() map[string]DeviceInfo {
	out := map[string]DeviceInfo{}
	for uid := range i.deviceCameras.all() {
		out[uid], _ = i.Device(uid)
	}
	return out
}

// Device — камеры и ревизия одного устройства без обхода индекса; устройства с камерами нет — ok == false.
func (i *Index) Device(deviceUID string) (DeviceInfo, bool) {
	cameras, ok := i.deviceCameras.get(deviceUID)
	if !ok || len(cameras) == 0 {
		return DeviceInfo{}, false
	}
	meta, _ := i.cameraMeta.get(cameras[0])
	return DeviceInfo{Cameras: slices.Clone(cameras), ETag: meta.deviceETag}, true
}

// ByComponent находит поток по AP, иной объект через ByNGP либо детектор через обратную AP-карту.
func (i *Index) ByComponent(accessPoint string) (Entry, bool) {
	if entry, ok := i.StreamByAP(accessPoint); ok {
		return entry, true
	}
	if entry, ok := i.ByNGP(accessPoint); ok {
		return entry, true
	}
	if uid, ok := i.detectorByAP.get(accessPoint); ok {
		if entry, found := i.entry(uid); found {
			return *entry, true
		}
	}
	return Entry{}, false
}

// StorageInfo — идентификаторы и подтверждённая ревизия пакета хранилища.
type StorageInfo struct {
	UID         string
	NGPUID      string
	AccessPoint string
	ETag        string
	NodeUID     string
}

// StorageByUID находит хранилище по uid пакета NGP.
func (i *Index) StorageByUID(uid string) (StorageInfo, bool) {
	entry, ok := i.ByNGP(uid)
	if !ok || entry.Kind != "archive.local" {
		return StorageInfo{}, false
	}
	return i.storageInfo(entry)
}

// StorageByAccessPoint находит хранилище по id из ArchiveChangedEvent.
func (i *Index) StorageByAccessPoint(accessPoint string) (StorageInfo, bool) {
	uid, ok := i.storageByAP.get(accessPoint)
	if !ok {
		return StorageInfo{}, false
	}
	entry, ok := i.entry(uid)
	if !ok {
		return StorageInfo{}, false
	}
	return i.storageInfo(*entry)
}

func (i *Index) storageInfo(entry Entry) (StorageInfo, bool) {
	meta, ok := i.storageMeta.get(entry.UID)
	if !ok {
		return StorageInfo{}, false
	}
	info := StorageInfo{UID: entry.UID, NGPUID: entry.NGPUID, AccessPoint: meta.accessPoint, ETag: meta.etag}
	if parent, ok := i.entry(entry.ParentID); ok {
		info.NodeUID = parent.NGPUID
	}
	return info, true
}
