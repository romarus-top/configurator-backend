package index

import (
	"context"
	"fmt"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/unitver"
)

// FreshHashes — хэши свежей камеры вместе с группой archive: её полноту берёт индекс, из которого LoadCameras
// перенесла поля архива. FreshCamera.Hashes этой группы не сверяет.
func (i *Index) FreshHashes(uid string, fresh FreshCamera, props map[string]any) (unitver.Hashes, error) {
	meta := fresh.meta
	if old, ok := i.cameraMeta.get(uid); ok {
		meta.archive = old.archive
	}
	return hashCamera(fresh.Entry, meta, props)
}

// LoadCameraArchive читает камеру вместе с её привязками из NGP: хранилища берутся и из индекса, и из самой
// камеры, потому что индекс нового хранилища камеры ещё не знает. Записи SharedKV не читаются и не пишутся.
func LoadCameraArchive(ctx context.Context, src CameraSource, idx *Index, uid string) (Refresh, error) {
	entry, ok := idx.entry(uid)
	if !ok {
		return Refresh{}, fmt.Errorf("%w: %s", ErrNotFound, uid)
	}
	cameras, notFound, unreachable, err := src.BatchGetCameras(ctx, []string{entry.NGPUID})
	if err != nil {
		return Refresh{}, fmt.Errorf("чтение камеры: %w", err)
	}
	if len(unreachable) > 0 {
		return Refresh{}, fmt.Errorf("%w: %v", ErrCameraUnreachable, unreachable)
	}
	if len(notFound) > 0 || len(cameras) != 1 {
		return Refresh{}, fmt.Errorf("%w: %s", ErrNotFound, uid)
	}
	archives := map[string]bool{}
	for _, archiveUID := range entry.Archives {
		archives[archiveUID] = true
	}
	for _, binding := range cameras[0].ArchiveBindings {
		archives[extid.FromNGP(binding.StorageUID)] = true
	}
	req := RefreshRequest{Cameras: []string{uid}}
	for _, archiveUID := range sortedPatchUIDs(archives) {
		archive, ok := idx.entry(archiveUID)
		if !ok || archive.Kind != "archive.local" {
			continue // хранилища ещё нет в индексе: его привязку прочтёт наблюдатель
		}
		info, ok := idx.storageInfo(*archive)
		if !ok {
			continue
		}
		req.Storages = append(req.Storages, RefreshStorage{UID: info.NGPUID, NodeUID: info.NodeUID})
	}
	read, err := ReadRefresh(ctx, src, nil, nil, idx, req)
	if err != nil {
		return Refresh{}, err
	}
	fresh, ok := read.Fresh[uid]
	if !ok {
		return Refresh{}, fmt.Errorf("%w: %s", ErrNotFound, uid)
	}
	// Соседние камеры тех же хранилищ, потоки и детекторы — дело наблюдателя: без их записей SharedKV версии
	// были бы хэшами.
	fresh.Children = false
	return Refresh{Fresh: map[string]FreshCamera{uid: fresh}}, nil
}
