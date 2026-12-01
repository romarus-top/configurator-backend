package fakengp

import (
	"context"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// ListDirectory перечисляет корни или один известный каталог без рекурсии и нормализации регистра.
// NGP: ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2149-2174,2199-2240,2408-2499.
func (s *Server) ListDirectory(_ context.Context, req *configpb.ListDirectoryRequest) (*configpb.ListDirectoryResponse, error) {
	s.mu.Lock()
	path := req.GetPath()
	if smbServerOnly(path) {
		s.mu.Unlock()
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:148 — gRPC OK, PERMISSIONS_ERROR в теле.
		return &configpb.ListDirectoryResponse{Error: &configpb.FSError{Status: configpb.FSError_PERMISSIONS_ERROR}}, nil
	}
	var entries []*configpb.FileInfo
	if path == "" {
		entries = s.store.fakeRoots(req.GetNodeName())
	} else {
		path = normalizeVolumePath(path)
		if !absoluteSpacePath(path) {
			s.mu.Unlock()
			return &configpb.ListDirectoryResponse{Error: &configpb.FSError{Status: configpb.FSError_INVALID_PATH}}, nil
		}
		if !s.directoryKnownLocked(req.GetNodeName(), path) {
			s.mu.Unlock()
			// Стенд: docs/dev-notes/стенд-2.1-пробы.md:149 — регистр различается, несуществующий путь даёт NOT_FOUND.
			return &configpb.ListDirectoryResponse{Error: &configpb.FSError{Status: configpb.FSError_NOT_FOUND}}, nil
		}
		entries = s.childrenLocked(req.GetNodeName(), path)
	}
	s.mu.Unlock()
	filtered := entries[:0]
	for _, entry := range entries {
		if req.GetType() == configpb.EFileType_FILE_TYPE_UNSPECIFIED || req.GetType() == entry.GetType() {
			filtered = append(filtered, entry)
		}
	}
	start := 0
	if req.GetPageToken() != "" {
		start, _ = strconv.Atoi(req.GetPageToken())
		if start < 0 || start > len(filtered) {
			start = len(filtered)
		}
	}
	pageSize := int(req.GetPageSize())
	if pageSize <= 0 {
		pageSize = 100
	}
	end := min(start+pageSize, len(filtered))
	resp := &configpb.ListDirectoryResponse{Entries: filtered[start:end]}
	if end < len(filtered) {
		resp.NextPageToken = strconv.Itoa(end)
	}
	return resp, nil
}

func smbServerOnly(path string) bool {
	if strings.HasPrefix(path, `\\`) {
		_, share, _ := splitUNC(path)
		return share == ""
	}
	if rest, ok := strings.CutPrefix(strings.ToLower(path), "smb://"); ok {
		return rest != "" && !strings.Contains(rest, "/")
	}
	return false
}

func (s *Server) directoryKnownLocked(node, path string) bool {
	node = strings.TrimPrefix(node, "hosts/")
	for _, root := range s.store.fakeRoots(node) {
		if root.GetType() == configpb.EFileType_DIRECTORY && strings.TrimRight(root.GetPath(), `/\`) == strings.TrimRight(path, `/\`) {
			return true
		}
	}
	for _, volume := range s.store.Volumes {
		storage, ok := s.storageByUID(volume.StorageUID)
		volumePath, _ := volume.Props[volumePathProp].(string)
		if ok && storage.NodeUID == node && normalizeVolumePath(volumePath) == path {
			return true
		}
	}
	if s.knownAncestorLocked(node, path) {
		return true
	}
	s.control.mu.Lock()
	defer s.control.mu.Unlock()
	for key := range s.control.disks {
		if key.node == node && normalizeVolumePath(key.path) == path {
			return true
		}
	}
	return false
}

type diskSpaceKey struct {
	node string
	path string
}

type diskSpace struct {
	capacity uint64
	free     uint64
}

// GetSpace читает место каталога на указанном узле. Ошибки ФС находятся в ответе при gRPC OK.
// NGP: ../ngp.axxon/BL/NativeBL/FileSystemBrowser.cpp:264-315 и
// ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:2381-2413.
func (s *Server) GetSpace(_ context.Context, req *configpb.GetSpaceRequest) (*configpb.GetSpaceResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	node := strings.TrimPrefix(req.GetNodeName(), "hosts/")
	if node == "" {
		node = s.currentNodeLocked()
	}
	if !s.spaceNodeKnownLocked(node) {
		// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:32.
		return nil, status.Error(codes.Unavailable, "Can't get connection channel!")
	}
	if s.opts.NoDeviceSetup || s.opts.NoArchiveSetup {
		// NGP: ../ngp.axxon/BL/NativeBL/FileSystemBrowser.cpp:120-129,278-285.
		return nil, status.Error(codes.PermissionDenied, "Insufficient privileges to access file system browser")
	}
	path := req.GetPath()
	if !absoluteSpacePath(path) {
		// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:29-30.
		return nil, status.Error(codes.Internal, "Operation failed")
	}
	_, space, ok := s.spaceAtLocked(node, path)
	if !ok {
		// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:25 — нет каталога: NOT_FOUND при OK.
		return &configpb.GetSpaceResponse{Error: &configpb.FSError{Status: configpb.FSError_NOT_FOUND}}, nil
	}
	return &configpb.GetSpaceResponse{SpaceInfo: &configpb.SpaceInfo{CapacityBytes: space.capacity, FreeBytes: space.free}}, nil
}

func (s *Server) spaceNodeKnownLocked(node string) bool {
	if s.store == nil {
		return slicesContains(s.opts.Nodes, node)
	}
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unit.UID == node && unit.Props["allocated"] == true {
			return true
		}
	}
	return false
}

func slicesContains(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func absoluteSpacePath(path string) bool {
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\\`) {
		return true
	}
	return len(path) >= 3 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) &&
		path[1] == ':' && (path[2] == '\\' || path[2] == '/')
}

func pathWithinRoot(path, root string) bool {
	if path == root {
		return true
	}
	root = strings.TrimRight(root, `/\`)
	if root == "" {
		return strings.HasPrefix(path, "/")
	}
	return strings.HasPrefix(path, root+"/") || strings.HasPrefix(path, root+`\`)
}

// spaceAtLocked выбирает самый длинный корень узла, содержащий каталог. Вызывается под s.mu.
func (s *Server) spaceAtLocked(node, path string) (diskSpaceKey, diskSpace, bool) {
	spaces := s.defaultDiskSpacesLocked(node)
	s.control.mu.Lock()
	for key, space := range s.control.disks {
		if key.node == node {
			spaces[key.path] = space
		}
	}
	s.control.mu.Unlock()
	var best diskSpaceKey
	var result diskSpace
	found := false
	for root, space := range spaces {
		if pathWithinRoot(path, root) && (!found || len(root) > len(best.path)) {
			best = diskSpaceKey{node: node, path: root}
			result = space
			found = true
		}
	}
	return best, result, found
}

func (s *Server) defaultDiskSpacesLocked(node string) map[string]diskSpace {
	result := map[string]diskSpace{}
	if s.store == nil {
		return result
	}
	server, ok := s.store.byUID[node]
	if !ok {
		server, ok = s.store.byUID["hosts/"+node]
	}
	raw, _ := server.Props[serverDisksProp].([]any)
	if ok && len(raw) > 0 {
		for _, item := range raw {
			disk, _ := item.(map[string]any)
			path, _ := disk["disk"].(string)
			capacity := diskNumber(disk["sizeBytes"])
			free := capacity
			if value, exists := disk["freeBytes"]; exists {
				free = diskNumber(value)
			}
			if path != "" {
				result[path] = diskSpace{capacity: capacity, free: free}
			}
		}
		return result
	}
	for _, root := range s.store.fakeRoots(node) {
		if root.GetType() == configpb.EFileType_DIRECTORY {
			result[root.GetPath()] = diskSpace{capacity: root.GetSizeBytes(), free: root.GetSizeBytes()}
		}
	}
	return result
}

func diskNumber(value any) uint64 {
	switch value := value.(type) {
	case float64:
		return uint64(value)
	case uint64:
		return value
	case int:
		return uint64(value)
	case int64:
		return uint64(value)
	}
	return 0
}

// adjustVolumeSpace учитывает только фактически занятые метаданные, а не квоту тома.
// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:63-83,139-146.
func (s *Server) adjustVolumeSpace(node, path, volumeType string, create bool) {
	key, space, ok := s.spaceAtLocked(node, path)
	if !ok {
		return
	}
	used := uint64(20_480)
	if volumeType == "block" {
		used = 4_194_304
	}
	if create {
		space.free -= min(space.free, used)
	} else {
		available := uint64(0)
		if space.capacity > space.free {
			available = space.capacity - space.free
		}
		space.free += min(available, used)
	}
	s.control.mu.Lock()
	if s.control.disks == nil {
		s.control.disks = map[diskSpaceKey]diskSpace{}
	}
	s.control.disks[key] = space
	s.control.mu.Unlock()
}
