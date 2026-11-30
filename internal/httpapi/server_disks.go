package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"

	"configurator-backend/internal/index"
	"configurator-backend/internal/serverdisks"
)

const (
	serverDiskFreeProperty = "serverDiskFreeBytes"
	serverDiskSizeProperty = "serverDiskSizeBytes"
)

func readServerDisks(ctx context.Context, source any, cache *serverdisks.Cache, idx *index.Index, entries []index.Entry) []index.Entry {
	reader, ok := source.(volumeStateReader)
	if !ok || cache == nil {
		return entries
	}
	out := make([]index.Entry, len(entries))
	copy(out, entries)
	for i, entry := range out {
		if entry.Kind != "server" {
			continue
		}
		entry.Properties = maps.Clone(entry.Properties)
		if entry.Properties == nil {
			entry.Properties = map[string]any{}
		}
		free, sizes := serverDiskSpace(ctx, reader, cache, idx, entry)
		entry.Properties[serverDiskFreeProperty] = free
		entry.Properties[serverDiskSizeProperty] = sizes
		out[i] = entry
	}
	return out
}

func serverDiskSpace(ctx context.Context, reader volumeStateReader, cache *serverdisks.Cache, idx *index.Index, server index.Entry) (map[string]uint64, map[string]uint64) {
	result := map[string]uint64{}
	sizes := map[string]uint64{}
	quotas := map[string][]serverdisks.VolumeQuota{}
	partitions := map[string]bool{}
	for _, storage := range listChildrenOfKind(idx, server.UID, "archive.local") {
		volumes := listChildrenOfKind(idx, storage.UID, "volume")
		ids := make([]string, 0, len(volumes))
		for _, volume := range volumes {
			ids = append(ids, serverVolumeID(volume))
		}
		states, err := reader.VolumesState(ctx, storage.NGPUID+"/MultimediaStorage", ids)
		if err != nil {
			slog.Warn("место томов не прочитано", "storage", storage.NGPUID, "error", err)
		}
		for _, volume := range volumes {
			disk, _ := volume.Properties["disk"].(string)
			if disk == "" {
				continue
			}
			state, found := states[serverVolumeID(volume)]
			if !found {
				state, found = states[volume.NGPUID]
			}
			used := uint64(0)
			if found {
				used = state.UsedBytes
			}
			quota := volumeQuotaBytes(volume.Properties)
			if quota == 0 {
				quota = state.CapacityBytes
			}
			quotas[disk] = append(quotas[disk], serverdisks.VolumeQuota{SizeBytes: quota, UsedBytes: used})
			if volume.Properties["mode"] == "part" {
				partitions[disk] = true
			}
		}
	}
	for _, disk := range index.DisksOf(server) {
		if partitions[disk.Path] {
			result[disk.Path] = 0
			continue
		}
		physical, total, err := cache.Get(ctx, index.NodeNameOf(server), spaceRootPath(disk.Path))
		if err != nil {
			continue
		}
		size := disk.SizeBytes
		if size == 0 {
			size = total
			sizes[disk.Path] = total
		}
		result[disk.Path] = serverdisks.Free(serverdisks.Disk{SizeBytes: size}, physical, quotas[disk.Path])
	}
	return result, sizes
}

func listChildrenOfKind(idx *index.Index, parentID, kind string) []index.Entry {
	var result []index.Entry
	cursor := ""
	for {
		page, err := idx.List(index.Filter{ParentID: parentID, Kinds: []string{kind}}, cursor, 500)
		if err != nil {
			return result
		}
		for _, item := range page.Items {
			result = append(result, item.Entry)
		}
		if page.NextCursor == "" {
			return result
		}
		cursor = page.NextCursor
	}
}

func spaceRootPath(path string) string {
	if len(path) == 2 && path[1] == ':' {
		return path + `\`
	}
	return path
}

func serverVolumeID(volume index.Entry) string {
	if value, _ := volume.Properties["volume_id"].(string); value != "" {
		return value
	}
	return volume.NGPUID
}

func volumeQuotaBytes(properties map[string]any) uint64 {
	for _, name := range []string{"sizeBytes", "volume_size", "MaxVolumeSizeBytes"} {
		if value, ok := properties[name]; ok {
			return bytesProperty(value)
		}
	}
	return 0
}

func bytesProperty(value any) uint64 {
	switch value := value.(type) {
	case uint64:
		return value
	case uint32:
		return uint64(value)
	case int:
		return uint64(value)
	case int64:
		return uint64(value)
	case float64:
		return uint64(value)
	case json.Number:
		parsed, _ := value.Int64()
		return uint64(parsed)
	default:
		return 0
	}
}
