package fakengp

import (
	"context"
	"strconv"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// ListDirectory перечисляет корневые каталоги и неразмеченные устройства узла.
// NGP: ../ngp.axxon/CIS/InfraServer/FileBrowser.cpp:200-224,2408-2499.
func (s *Server) ListDirectory(_ context.Context, req *configpb.ListDirectoryRequest) (*configpb.ListDirectoryResponse, error) {
	entries := []*configpb.FileInfo{
		{Path: "/var/lib/ngp", Name: "ngp", Type: configpb.EFileType_DIRECTORY, Perms: configpb.EFSPermissions_READ_WRITE, SizeBytes: 4 << 30},
		{Path: "/dev/sdb", Name: "sdb", Type: configpb.EFileType_BLOCK_DEVICE, Perms: configpb.EFSPermissions_READ_WRITE, SizeBytes: 2 << 40},
	}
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
