package fakengp

import (
	"context"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

type volumeDataKey struct {
	node string
	path string
}

type volumeData struct {
	label    string
	created  time.Time
	capacity uint64
	used     uint64
	key      string
	flushed  bool
}

func volumeKey(node, path string) volumeDataKey {
	return volumeDataKey{node: node, path: normalizeVolumePath(path)}
}

func (s *Server) rememberVolumeData(storage Storage, volume Volume, settings volumeSettings) {
	if volume.Props[volumeTypeProp] != "object" {
		return
	}
	key := volumeKey(storage.NodeUID, settings.path)
	if s.volumeData == nil {
		s.volumeData = map[volumeDataKey]volumeData{}
	}
	if settings.format {
		label := settings.label
		if label == "" {
			label = settings.path
		}
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:147 — label по умолчанию равен пути.
		s.volumeData[key] = volumeData{label: label, created: time.Now(), capacity: settings.size, key: settings.aesKey}
		return
	}
	if saved, ok := s.volumeData[key]; ok {
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:147 — format=false подключает прежние данные без Reindex.
		volume.Props["usedBytes"] = saved.used
		volume.Props["attachedAt"] = time.Now()
		for i := range s.store.Volumes {
			if s.store.Volumes[i].UID == volume.UID {
				s.store.Volumes[i].Props["usedBytes"] = saved.used
				s.store.Volumes[i].Props["attachedAt"] = time.Now()
			}
		}
	}
}

// ProbeVolume проверяет только object-том. Ключ сравнивается с ключом записанных данных только после сброса.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:147-150; NGP: ../ngp.axxon/BL/NativeBL/ArchiveVolumeService.cpp:75-89,138-247.
func (s *Server) ProbeVolume(_ context.Context, req *archivepb.ProbeVolumeRequest) (*archivepb.ProbeVolumeResponse, error) {
	if req.GetVolumeType() != "object" {
		return &archivepb.ProbeVolumeResponse{
			StatusCode: archivepb.ProbeVolumeResponse_NOT_A_VOLUME, ErrorDetails: "ProbeVolume for block storage not implemented",
		}, nil
	}
	path := req.GetConnectionParams()["path"]
	s.mu.Lock()
	defer s.mu.Unlock()
	node := req.GetNodeName()
	if node == "" {
		node = s.currentNodeLocked()
	}
	data, ok := s.volumeData[volumeKey(node, path)]
	if found, seeded := s.foundObjectLocked(node, path); !ok && seeded {
		// Сеяный том с записями: метка по умолчанию — путь (docs/dev-notes/стенд-2.1-пробы.md:147).
		data, ok = volumeData{label: found.Path, created: time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC), capacity: found.Size, used: found.Size / 2}, true
	}
	if !ok {
		return &archivepb.ProbeVolumeResponse{StatusCode: archivepb.ProbeVolumeResponse_NOT_A_VOLUME, ErrorDetails: "not a volume"}, nil
	}
	if data.flushed && data.key != req.GetAesKeyHex() {
		return &archivepb.ProbeVolumeResponse{StatusCode: archivepb.ProbeVolumeResponse_ENCRYPTED}, nil
	}
	return &archivepb.ProbeVolumeResponse{
		StatusCode: archivepb.ProbeVolumeResponse_OK, Label: data.label, CreateTime: timestamppb.New(data.created),
		CapacityBytes: data.capacity, UsedBytes: data.used,
	}, nil
}

func (s *Server) storageHasHistoryLocked(storageUID string) bool {
	prefix := storageUID + "/Sources/"
	for source, intervals := range s.historyIntervals {
		if len(intervals) > 0 && len(source) >= len(prefix) && source[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}
