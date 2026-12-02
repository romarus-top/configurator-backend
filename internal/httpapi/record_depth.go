package httpapi

import (
	"context"
	"log/slog"
	"maps"
	"math"
	"slices"
	"time"

	"configurator-backend/internal/index"
)

// recordDepthBudget ограничивает чтение истории: карточка камеры не ждёт архив дольше.
const recordDepthBudget = time.Second

type recordDepthReader interface {
	ArchiveSources(ctx context.Context, cameraUID string) (map[string][]string, error)
	RecordStart(ctx context.Context, source string, now time.Time) (time.Time, bool, error)
}

// readRecordDepth дописывает камере depthDays основного архива и строк extraArchives: от самой старой
// записи до текущего момента (vms.camera/1 1.3, Н-122). Только карточка и ответ правки: список на каждую камеру
// историю не читает. Сбой чтения — поля нет, «сервер этого не знает».
func readRecordDepth(ctx context.Context, source any, idx *index.Index, entry index.Entry, now time.Time) index.Entry {
	reader, ok := source.(recordDepthReader)
	if !ok || entry.Kind != "camera" || len(entry.Archives) == 0 {
		return entry
	}
	ctx, cancel := context.WithTimeout(ctx, recordDepthBudget)
	defer cancel()
	sources, err := reader.ArchiveSources(ctx, entry.NGPUID)
	if err != nil {
		slog.Warn("источники записи камеры не прочитаны", "uid", entry.UID, "error", err)
		return entry
	}
	depth := func(archiveUID string) (float64, bool) {
		archive, err := idx.Get(archiveUID)
		if err != nil {
			return 0, false
		}
		var oldest time.Time
		for _, accessPoint := range sources[archive.NGPUID] {
			begin, found, err := reader.RecordStart(ctx, accessPoint, now)
			if err != nil {
				slog.Warn("начало записи источника не прочитано", "source", accessPoint, "error", err)
				return 0, false
			}
			if found && (oldest.IsZero() || begin.Before(oldest)) {
				oldest = begin
			}
		}
		if oldest.IsZero() {
			return 0, false
		}
		// Десятая суток: значение не меняется между соседними ответами.
		return math.Max(0, math.Round(now.Sub(oldest).Hours()/24*10)/10), true
	}
	properties := maps.Clone(entry.Properties)
	if uid, _ := properties["archiveId"].(string); uid != "" {
		if days, ok := depth(uid); ok {
			properties[depthDaysProperty] = days
		}
	}
	if rows := slices.Clone(index.ExtraArchivesOf(entry)); len(rows) > 0 {
		for i := range rows {
			if days, ok := depth(rows[i].ArchiveID); ok {
				rows[i].Server = maps.Clone(rows[i].Server)
				if rows[i].Server == nil {
					rows[i].Server = map[string]any{}
				}
				rows[i].Server["depthDays"] = days
			}
		}
		properties["extraArchives"] = rows
	}
	entry.Properties = properties
	return entry
}

// depthDaysProperty — служебное свойство камеры в ответе: status.observed.depthDays.
const depthDaysProperty = "depthDays"
