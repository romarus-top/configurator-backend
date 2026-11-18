package fakengp

import (
	"context"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/wrapperspb"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// FormatVolumes ставит block-том в очередь; DONE означает принятие команды, а не MOUNTED.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1103-1181 и ../ngp.axxon/mmss/MMServer/Storage.cpp:1183-1198.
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
				if volume.StorageUID != storage.UID || (volume.UID != requested.GetId() && volume.Props["volume_id"] != requested.GetId()) {
					continue
				}
				result.StatusCode = archivepb.FormatVolumesResponse_DONE
				storageType, _ := storage.Props["storage_type"].(string)
				if storageType == "block" {
					if s.formats == nil {
						s.formats = map[string]time.Time{}
					}
					s.control.mu.Lock()
					duration := s.control.formatDuration
					s.control.mu.Unlock()
					if duration <= 0 {
						duration = 50 * time.Millisecond
					}
					s.formats[volume.UID] = time.Now().Add(duration)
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
		state := &archivepb.VolumeState{State: archivepb.VolumeState_MOUNTED, Progress: wrapperspb.UInt32(100)}
		if until, ok := s.formats[volume.UID]; ok {
			if time.Now().Before(until) {
				state.State = archivepb.VolumeState_FORMATTING
				state.Progress = wrapperspb.UInt32(0)
			} else {
				delete(s.formats, volume.UID)
			}
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:1078-1088 — ключ ответа — имя файла тома (volume_id),
		// то же, по которому том запрошен; uid — только у тома без volume_id.
		key := volume.UID
		if id, _ := volume.Props["volume_id"].(string); id != "" && !wanted[volume.UID] {
			key = id
		}
		resp.VolumesState[key] = state
		matched[volume.UID] = true
		if id, _ := volume.Props["volume_id"].(string); id != "" {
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
	id, _ := volume.Props["volume_id"].(string)
	return id != "" && wanted[id]
}
