package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

func listUnits(src IndexSource, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		params, p := parseListParams(r.URL.Query())
		if p != nil {
			problem.Write(w, p)
			return
		}
		filter := index.Filter{
			Q: params.Q, Fields: params.Fields, Kinds: params.Kind, Implements: params.Implements,
			Statuses: params.Status, DomainID: params.DomainID, ParentID: params.ParentID,
			ArchiveID: params.ArchiveID, ServerID: params.ServerID, FolderID: params.FolderID,
			Ref: params.Ref, IDs: params.IDs, NoFolder: params.NoFolder, NoRecord: params.NoRecord,
			NoDetector: params.NoDetector,
		}
		if _, present := r.URL.Query()["ids"]; !present {
			filter.IDs = nil
		}
		var page index.ListPage
		var idx *index.Index
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			page, err = idx.List(filter, params.Cursor, params.Limit)
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		items := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			unit := renderUnitWithSummary(item.Entry, idx, time.Now(), standState(r.Context()))
			if params.Q != "" && item.Match != "" {
				unit["match"] = map[string]any{"field": item.Match}
			}
			items = append(items, unit)
		}
		body := map[string]any{"items": items}
		if page.NextCursor != "" {
			body["nextCursor"] = page.NextCursor
		}
		if page.Total != nil {
			body["total"] = *page.Total
		}
		writeHandlerJSON(w, body)
	})
}

// getUnit читает объект из индекса. Камеру при настроенной записи сверяет с записью SharedKV
// (UnitWriter.catchUp): правка через другой экземпляр видна сразу, а не после события NGP.
func getUnit(src IndexSource, sessions Sessions, wr *UnitWriter, hub ChangePublisher) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var entry index.Entry
		var idx *index.Index
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err = idx.Get(r.PathValue("uid"))
			if errors.Is(err, index.ErrNotFound) && wr != nil && wr.NGP != nil && wr.Versions != nil {
				idx, err = wr.refreshUnitIndex(ctx, src, hub, session, idx)
				if err == nil {
					entry, err = idx.Get(r.PathValue("uid"))
				}
			}
			if err == nil && entry.Kind == "camera" && wr != nil && wr.NGP != nil && wr.Versions != nil {
				publisher := wr.Publisher
				if publisher == nil {
					publisher = hub
				}
				entry, idx = wr.catchUp(ctx, src, publisher, session, idx, entry)
			}
			if err == nil && entry.Kind == "stream" && wr != nil && wr.NGP != nil && wr.Versions != nil &&
				cameraBehind(ctx, wr, idx, entry.ParentID) {
				// Правку камеры через другой экземпляр (fps основного потока) свой индекс ещё не видел.
				refreshed, refreshErr := wr.refreshUnitIndex(ctx, src, hub, session, idx)
				if refreshErr == nil {
					if fresh, getErr := refreshed.Get(entry.UID); getErr == nil {
						idx, entry = refreshed, fresh
					}
				}
			}
			if err == nil && entry.Kind == "stream" && wr != nil && wr.NGP != nil && wr.Versions != nil {
				records, readErr := wr.Versions.ReadKeys(ctx, wr.NGP, []string{entry.UID})
				if readErr == nil {
					if version := unitver.Version(records[entry.UID]); version != "" {
						entry.Version = version
					}
				}
			}
			if err == nil && entry.Kind == "volume" && wr != nil && wr.NGP != nil {
				entry, err = readVolumeState(ctx, wr.NGP, idx, entry)
				if err == nil && wr.Versions != nil && wr.Operations != nil && formatRunning(ctx, wr, entry.UID) {
					entry.Properties["state"] = "format"
				}
			}
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		w.Header().Set("ETag", `"`+entry.Version+`"`)
		writeHandlerJSON(w, renderUnitWithSummary(entry, idx, time.Now(), standState(r.Context())))
	})
}

// refreshUnitIndex перечитывает домен потоковыми RPC, когда индекс не знает uid: созданный объект
// мог появиться на другом экземпляре после последней пересборки (В-41).
func (wr *UnitWriter) refreshUnitIndex(ctx context.Context, src IndexSource, publisher ChangePublisher,
	session ngp.Session, previous *index.Index) (*index.Index, error) {
	updated, err := index.BuildVersioned(ctx, wr.NGP, wr.NGP, wr.Versions, previous)
	if err != nil {
		return nil, err
	}
	updater, ok := src.(IndexUpdater)
	if !ok {
		return updated, nil
	}
	old, next, err := updater.Update(ctx, session, func(*index.Index) *index.Index { return updated })
	if err != nil {
		return nil, err
	}
	if publisher != nil {
		publisher.Publish(sharedStream, index.Diff(old, next))
	}
	return next, nil
}

type volumeStateReader interface {
	VolumesState(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]ngp.VolumeState, error)
}

func readVolumeState(ctx context.Context, source any, idx *index.Index, entry index.Entry) (index.Entry, error) {
	// Свойства записи индекса общие с индексом экземпляра: чтение их не меняет.
	entry.Properties = maps.Clone(entry.Properties)
	if entry.Properties == nil {
		entry.Properties = map[string]any{}
	}
	reader, ok := source.(volumeStateReader)
	if !ok {
		return entry, nil
	}
	storage, err := idx.Get(entry.ParentID)
	if err != nil {
		return entry, err
	}
	volumeID := entry.NGPUID
	if value, _ := entry.Properties["volume_id"].(string); value != "" {
		volumeID = value
	}
	states, err := reader.VolumesState(ctx, storage.NGPUID+"/MultimediaStorage", []string{volumeID})
	if err != nil {
		// Л-2, В-В2: стенд ~0,9 с после создания хранилища отвечает INVALID_ARGUMENT «Can't resolve
		// reference» (stand_lic_volumes.out.txt:106-110). Том при этом есть: тело без state и usedPercent.
		slog.Warn("состояние тома не прочитано", "volume", entry.NGPUID, "error", err)
		delete(entry.Properties, "state")
		delete(entry.Properties, "usedPercent")
		return entry, nil
	}
	state, ok := states[volumeID]
	if !ok {
		state, ok = states[entry.NGPUID]
	}
	if !ok {
		return entry, nil
	}
	inactive := entry.Properties["state"] == "off"
	entry.Properties["state"] = contractVolumeState(state.State, inactive)
	if state.CapacityBytes > 0 {
		entry.Properties["usedPercent"] = float64(state.UsedBytes) * 100 / float64(state.CapacityBytes)
	} else {
		entry.Properties["usedPercent"] = float64(0)
	}
	return entry, nil
}

// contractVolumeState переводит состояние тома NGP в перечень контракта (В-В2, Н-В2:
// docs/dev-notes/ngp-ответы-стенд-отказы.md:83-143). UNMOUNTED — открытый, но не смонтированный том:
// бывает долгим без аренды лицензии, поэтому это open, а не off. off — только том с autoMount=false
// (UNIT_STATUS_INACTIVE в ListUnits, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1958), кроме ошибок.
// unfmt бакенд не отдаёт: у NGP нет состояния «не отформатирован» (П-С-26).
func contractVolumeState(ngpState string, inactive bool) string {
	var state string
	switch ngpState {
	case "OPENING", "UNMOUNTED":
		state = "open"
	case "FORMATTING":
		state = "format"
	case "MOUNTED":
		state = "ready"
	case "ERROR_STATE":
		state = "broken"
	case "IN_MAINTENANCE":
		state = "maint"
	default: // FILE_ERROR_STATE, STATE_UNSPECIFIED и неизвестные значения
		state = "error"
	}
	if inactive && state != "broken" && state != "error" {
		return "off"
	}
	return state
}

// formatRunning сообщает, держит ли том идущая операция команды format. Захват записи версии
// лежит в SharedKV, поэтому состояние видно на любом экземпляре, а не только на принявшем 202.
// Ошибка чтения не меняет ответ: состояние берётся из NGP.
func formatRunning(ctx context.Context, wr *UnitWriter, uid string) bool {
	records, err := wr.Versions.ReadKeys(ctx, wr.NGP, []string{uid})
	if err != nil {
		return false
	}
	pending := records[uid].Pending
	if pending == nil || !strings.HasPrefix(pending.Owner, "op/") {
		return false
	}
	op, err := wr.Operations.Read(ctx, wr.NGP, strings.TrimPrefix(pending.Owner, "op/"))
	if err != nil || op.State != "running" {
		return false
	}
	for _, item := range op.Items {
		if item.TargetID != uid || item.Action != "action" {
			continue
		}
		var req struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(item.Req, &req) == nil && req.ID == "format" {
			return true
		}
	}
	return false
}

// cameraBehind сообщает, что версия камеры в SharedKV ушла вперёд от индекса экземпляра.
// Захваченную запись не считаем: правка ещё идёт, итог прочитается после неё.
func cameraBehind(ctx context.Context, wr *UnitWriter, idx *index.Index, uid string) bool {
	camera, err := idx.Get(uid)
	if err != nil || camera.Kind != "camera" {
		return false
	}
	records, err := wr.Versions.ReadKeys(ctx, wr.NGP, []string{uid})
	if err != nil {
		return false
	}
	rec, ok := records[uid]
	version := unitver.Version(rec)
	return ok && !rec.Unknown && rec.Pending == nil && version != "" && version != camera.Version
}
