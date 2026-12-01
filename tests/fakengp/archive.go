package fakengp

import (
	"context"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/wrapperspb"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// blockVolumePending держит block-том UNMOUNTED progress=100 на время formatDuration после
// окна formatting (FORMATTING progress=50). Л-2: UNMOUNTED видно и после создания, и после
// FormatVolumes (docs/dev-notes/работа/stand_lic_volumes.out.txt:32-41). FORMATTING стенд
// отдаёт только во время FormatVolumes исправного тома, меньше 100 мс; при создании с format=true
// — нет (Т2-4, stand_t2_volumes.out.txt:6, :13-15).
func (s *Server) blockVolumePending(uid string, formatting time.Duration) {
	if s.formats == nil {
		s.formats = map[string]time.Time{}
	}
	if s.formatting == nil {
		s.formatting = map[string]time.Time{}
	}
	s.control.mu.Lock()
	duration := s.control.formatDuration
	s.control.mu.Unlock()
	if duration <= 0 {
		duration = 50 * time.Millisecond
	}
	now := time.Now()
	if formatting > 0 {
		s.formatting[uid] = now.Add(formatting)
	} else {
		delete(s.formatting, uid)
	}
	s.formats[uid] = now.Add(formatting + duration)
}

func (s *Server) rememberVolumeCreated(volume Volume) {
	if volume.Props[volumeTypeProp] == "block" {
		s.blockVolumePending(volume.UID, 0)
	}
}

func (s *Server) remountBlockVolume(uid string) {
	s.control.mu.Lock()
	duration := s.control.volumeRemount
	s.control.mu.Unlock()
	if s.volumeRemounts == nil {
		s.volumeRemounts = map[string]time.Time{}
	}
	if duration <= 0 {
		delete(s.volumeRemounts, uid)
		return
	}
	s.volumeRemounts[uid] = time.Now().Add(duration)
}

func (s *Server) rememberStorageCreated(storage Storage) {
	// Л-2: ссылка на MultimediaStorage нового хранилища некоторое время не разрешается
	// (stand_lic_volumes.out.txt:106-110). Нулевая задержка отключает окно.
	if s.opts.StorageResolveDelay <= 0 {
		return
	}
	if s.storageCreated == nil {
		s.storageCreated = map[string]time.Time{}
	}
	s.storageCreated[storage.UID] = time.Now()
}

// FormatVolumes ставит block-том в очередь; DONE означает принятие команды, а не MOUNTED.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1103-1181 и ../ngp.axxon/mmss/MMServer/Storage.cpp:1218-1233.
func (s *Server) FormatVolumes(_ context.Context, req *archivepb.FormatVolumesRequest) (*archivepb.FormatVolumesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &archivepb.FormatVolumesResponse{}
	storageUID := strings.TrimSuffix(req.GetAccessPoint(), "/MultimediaStorage")
	storage, found := s.storageByUID(storageUID)
	for _, requested := range req.GetVolumes() {
		result := &archivepb.FormatVolumesResponse_Result{VolumeId: requested.GetId(), StatusCode: archivepb.FormatVolumesResponse_NOT_FOUND}
		if found {
			for _, volume := range s.store.Volumes {
				if volume.StorageUID != storage.UID || (volume.UID != requested.GetId() && fakeVolumeID(volume) != requested.GetId()) {
					continue
				}
				result.StatusCode = archivepb.FormatVolumesResponse_DONE
				storageType, _ := storage.Props["storage_type"].(string)
				if storageType == "block" {
					s.blockVolumePending(volume.UID, s.opts.FormattingDuration)
				}
				break
			}
		}
		resp.Results = append(resp.Results, result)
	}
	return resp, nil
}

// GetVolumesState возвращает состояние томов хранилища и не найденные id отдельно.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1017-1100.
func (s *Server) GetVolumesState(_ context.Context, req *archivepb.GetVolumesStateRequest) (*archivepb.GetVolumesStateResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &archivepb.GetVolumesStateResponse{VolumesState: map[string]*archivepb.VolumeState{}}
	storageUID := strings.TrimSuffix(req.GetAccessPoint(), "/MultimediaStorage")
	if created, ok := s.storageCreated[storageUID]; ok {
		// Л-2: стенд ~0,9 с отвечает InvalidArgument вместо состояния томов нового хранилища
		// (stand_lic_volumes.out.txt:106-110).
		if time.Now().Before(created.Add(s.opts.StorageResolveDelay)) {
			return nil, status.Errorf(codes.InvalidArgument, "Can't resolve reference to %s/MultimediaStorage", storageUID)
		}
		delete(s.storageCreated, storageUID)
	}
	if storage, ok := s.storageByUID(storageUID); ok && !enabled(storage.Props) {
		// Т2-5: выключенное хранилище стенд не разрешает всё время выключения (stand_t2_volumes.out.txt:39-41).
		return nil, status.Errorf(codes.InvalidArgument, "Can't resolve reference to %s/MultimediaStorage", storageUID)
	}
	wanted := map[string]bool{}
	for _, id := range req.GetVolumeIds() {
		wanted[id] = true
	}
	matched := map[string]bool{}
	for _, volume := range s.store.Volumes {
		if volume.StorageUID != storageUID {
			continue
		}
		if len(wanted) > 0 && !wanted[volume.UID] && !matchesVolumeID(volume, wanted) {
			continue
		}
		capacity := uint64(0)
		switch value := volume.Props["sizeBytes"].(type) {
		case uint64:
			capacity = value
		case float64:
			capacity = uint64(value)
		case int:
			capacity = uint64(value)
		}
		state := &archivepb.VolumeState{
			State: archivepb.VolumeState_MOUNTED, Progress: wrapperspb.UInt32(100),
			Readonly: boolValue("readonly", volume.Props["readonly"]), CapacityBytes: capacity,
			// Стенд: docs/dev-notes/стенд-2.1-пробы.md:150 — validKey всегда false, encrypted зависит от наличия ключа.
			IsEncrypted: volume.Props["aes_key_hex"] != "", IsValidEncryptedKey: false,
		}
		// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:69,84 — новый block занимает
		// 4 МиБ, object отдаёт used_bytes=0; capacity — логическая квота. У старых томов набора
		// служебного usedBytes нет, поэтому их прежняя нулевая статистика не меняется.
		state.UsedBytes = diskNumber(volume.Props["usedBytes"])
		if !volumeAutoMount(volume.Props) {
			// Т2-2: object-том с auto_mount=false — UNMOUNTED без progress (stand_t2_volumes.out.txt:18-19).
			state = &archivepb.VolumeState{State: archivepb.VolumeState_UNMOUNTED}
		}
		if until, ok := s.formatting[volume.UID]; ok {
			if time.Now().Before(until) {
				state.State = archivepb.VolumeState_FORMATTING
				state.Progress = wrapperspb.UInt32(50)
			} else {
				delete(s.formatting, volume.UID)
			}
		}
		if until, ok := s.formats[volume.UID]; ok && state.State != archivepb.VolumeState_FORMATTING {
			if time.Now().Before(until) {
				state.State = archivepb.VolumeState_UNMOUNTED
				state.Progress = wrapperspb.UInt32(100)
			} else {
				delete(s.formats, volume.UID)
			}
		}
		if until, ok := s.volumeRemounts[volume.UID]; ok {
			if time.Now().Before(until) {
				state.State = archivepb.VolumeState_UNMOUNTED
				state.Progress = wrapperspb.UInt32(100)
			} else {
				delete(s.volumeRemounts, volume.UID)
			}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1078-1088 — ключ ответа — имя файла тома (volume_id),
		// то же, по которому том запрошен; uid — только у тома без volume_id.
		key := volume.UID
		if id := fakeVolumeID(volume); id != "" && !wanted[volume.UID] {
			key = id
		}
		resp.VolumesState[key] = state
		matched[volume.UID] = true
		if id := fakeVolumeID(volume); id != "" {
			matched[id] = true
		}
	}
	for _, id := range req.GetVolumeIds() {
		if !matched[id] {
			resp.NotFoundVolumes = append(resp.NotFoundVolumes, id)
		}
	}
	return resp, nil
}

func matchesVolumeID(volume Volume, wanted map[string]bool) bool {
	id := fakeVolumeID(volume)
	return id != "" && wanted[id]
}
