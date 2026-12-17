package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"strings"
	"time"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitver"
)

func listUnits(src IndexSource, sessions Sessions, wr *UnitWriter) http.Handler {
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
			if err == nil && wr != nil && wr.NGP != nil {
				entries := make([]index.Entry, len(page.Items))
				for i, item := range page.Items {
					entries[i] = item.Entry
				}
				// А6-3: диски серверов дописываются к записям уже с состоянием томов, иначе
				// результат readServerDisks затирает state, sizeBytes и usedPercent тома.
				entries = readVolumeStates(ctx, wr.NGP, idx, entries)
				for i, entry := range readServerDisks(ctx, wr.NGP, wr.Disks, idx, entries) {
					page.Items[i].Entry = entry
				}
			}
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		stand := standState(r.Context())
		items := make([]map[string]any, 0, len(page.Items))
		for _, item := range page.Items {
			// В-81 (К-36): на стенде объекты stand.hiddenIds не показываются ни в одном перечне, кроме ids=;
			// страница становится короче limit, total не меняется (../consolem/api/BACKEND.md:474).
			if filter.IDs == nil && stand.hidden[item.Entry.UID] {
				continue
			}
			unit := renderUnitWithSummary(item.Entry, idx, time.Now(), stand)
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
		var driver []drvparams.Field
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			driver = nil
			idx, err = src.Index(ctx, session)
			if err != nil {
				return err
			}
			entry, err = idx.Get(r.PathValue("uid"))
			// Объект общего индекса, скрытый фильтром видимости, — 404 без пересборки домена (ФВ-7):
			// иначе каждый запрос скрытого uid перечитывал бы весь домен.
			_, sharedErr := idx.Shared().Get(r.PathValue("uid"))
			if errors.Is(err, index.ErrNotFound) && sharedErr != nil && wr != nil && wr.NGP != nil && wr.Versions != nil {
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
			// Версия потока и тома — из записи SharedKV, как её сверяют PATCH и DELETE (index.ApplyRecord): после
			// операции (format тома) запись получает эпоху (unitver.PrepareAcquire), и версия индекса уже не та.
			if err == nil && (entry.Kind == "stream" || entry.Kind == "volume") && wr != nil && wr.NGP != nil && wr.Versions != nil {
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
			if err == nil && entry.Kind == "camera" && wr != nil && wr.NGP != nil {
				entry = readRecordDepth(ctx, wr.NGP, idx, entry, time.Now())
				entry = readPresets(ctx, wr.NGP, entry)
				driver = cameraDriverValues(ctx, wr.NGP, idx, entry)
			}
			if err == nil && entry.Kind == "server" && wr != nil && wr.NGP != nil {
				entry = readServerDisks(ctx, wr.NGP, wr.Disks, idx, []index.Entry{entry})[0]
			}
			return err
		})
		if err != nil {
			writeIndexProblem(w, err, "Объект")
			return
		}
		w.Header().Set("ETag", `"`+entry.Version+`"`)
		writeHandlerJSON(w, withDriverValues(renderUnitWithSummary(entry, idx, time.Now(), standState(r.Context())), driver, idx.ReadOnly(entry.UID)))
	})
}

// refreshUnitIndex перечитывает домен потоковыми RPC, когда индекс не знает uid: созданный объект
// мог появиться на другом экземпляре после последней пересборки (В-41). Домен читает системный
// сеанс источника (rebuildIndex), итог сужен областью запроса.
func (wr *UnitWriter) refreshUnitIndex(ctx context.Context, src IndexSource, publisher ChangePublisher,
	session ngp.Session, previous *index.Index) (*index.Index, error) {
	old, next, err := rebuildIndex(ctx, src, session, previous, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
		return index.BuildVersioned(ctx, wr.NGP, wr.NGP, wr.Versions, previous)
	})
	if err != nil {
		return nil, err
	}
	if publisher != nil {
		publisher.Publish(sharedStream, index.Diff(old.Shared(), next.Shared()))
	}
	return next, nil
}

type volumeStateReader interface {
	VolumesState(ctx context.Context, storageAccessPoint string, volumeIDs []string) (map[string]ngp.VolumeState, error)
}

func readVolumeState(ctx context.Context, source any, idx *index.Index, entry index.Entry) (index.Entry, error) {
	if _, ok := source.(volumeStateReader); !ok {
		return entry, nil
	}
	if _, err := idx.Get(entry.ParentID); err != nil {
		return entry, err
	}
	return markKeyRequired(ctx, source, idx, readVolumeStates(ctx, source, idx, []index.Entry{entry})[0]), nil
}

// keyRequiredProperty — служебное свойство тома в ответе: status.observed.keyRequired (vms.volume/1 1.6).
const keyRequiredProperty = "keyRequired"

type volumeKeyProber interface {
	ProbeVolume(ctx context.Context, node, path, key string) (ngp.VolumeProbe, error)
}

// markKeyRequired отмечает object-том без ключа в конфигурации, чьи записи зашифрованы (перенесённый
// диск): ProbeVolume без ключа отвечает ENCRYPTED (стенд-2.1-пробы.md:150). Такой том зашифрован, но
// записи не читаются, пока человек не введёт ключ (../consolem/api/BACKEND.md:166). Только карточка тома:
// список томов ProbeVolume на каждый том не делает. Сбой пробы — том без отметки.
func markKeyRequired(ctx context.Context, source any, idx *index.Index, entry index.Entry) index.Entry {
	prober, ok := source.(volumeKeyProber)
	if !ok || entry.Kind != "volume" || entry.Properties["encrypted"] == true {
		return entry
	}
	storage, err := idx.Get(entry.ParentID)
	if err != nil || storage.Properties["storage"] != "object" {
		return entry
	}
	dir, _ := entry.Properties["dir"].(string)
	server, err := idx.Get(storage.ParentID)
	if err != nil || dir == "" {
		return entry
	}
	node := server.NGPUID
	if node == "" {
		node = server.UID
	}
	probe, err := prober.ProbeVolume(ctx, strings.TrimPrefix(node, "hosts/"), dir, "")
	if err != nil || probe.Status != "ENCRYPTED" {
		return entry
	}
	entry.Properties = maps.Clone(entry.Properties)
	entry.Properties["encrypted"] = true
	entry.Properties[keyRequiredProperty] = true
	return entry
}

// readVolumeStates дописывает томам state и usedPercent из GetVolumesState — один вызов на
// хранилище (Т2-1): список, карточка и ответ создания показывают одно и то же состояние.
// Прочие объекты и тома без найденного хранилища остаются как есть. Свойства записей индекса
// общие с индексом экземпляра: чтение работает с копиями.
func readVolumeStates(ctx context.Context, source any, idx *index.Index, entries []index.Entry) []index.Entry {
	reader, ok := source.(volumeStateReader)
	if !ok {
		return entries
	}
	out := make([]index.Entry, len(entries))
	copy(out, entries)
	type pending struct {
		at       int
		volumeID string
	}
	byStorage := map[string][]pending{}
	object := map[int]bool{}
	var order []string
	for i, entry := range out {
		if entry.Kind != "volume" {
			continue
		}
		storage, err := idx.Get(entry.ParentID)
		if err != nil {
			continue
		}
		entry.Properties = maps.Clone(entry.Properties)
		if entry.Properties == nil {
			entry.Properties = map[string]any{}
		}
		out[i] = entry
		volumeID := entry.NGPUID
		if value, _ := entry.Properties["volume_id"].(string); value != "" {
			volumeID = value
		}
		object[i] = storage.Properties["storage"] == "object"
		ap := storage.NGPUID + "/MultimediaStorage"
		if _, seen := byStorage[ap]; !seen {
			order = append(order, ap)
		}
		byStorage[ap] = append(byStorage[ap], pending{at: i, volumeID: volumeID})
	}
	for _, ap := range order {
		volumes := byStorage[ap]
		ids := make([]string, 0, len(volumes))
		for _, v := range volumes {
			ids = append(ids, v.volumeID)
		}
		states, err := reader.VolumesState(ctx, ap, ids)
		for _, v := range volumes {
			entry := out[v.at]
			if err != nil {
				// Л-2, В-В2: стенд ~0,9 с после создания хранилища и всё время, пока хранилище выключено,
				// отвечает INVALID_ARGUMENT «Can't resolve reference» (stand_lic_volumes.out.txt:106-110,
				// stand_t2_volumes.out.txt:39-41). Том при этом есть: тело без state и usedPercent.
				slog.Warn("состояние тома не прочитано", "volume", entry.NGPUID, "error", err)
				delete(entry.Properties, "state")
				delete(entry.Properties, "usedPercent")
				continue
			}
			state, ok := states[v.volumeID]
			if !ok {
				state, ok = states[entry.NGPUID]
			}
			if !ok {
				continue
			}
			inactive := entry.Properties["state"] == "off"
			entry.Properties["state"] = contractVolumeState(state.State, inactive, object[v.at])
			entry.Properties["writeStopped"] = state.Readonly
			if state.CapacityBytes > 0 {
				// sizeBytes — обязательное поле вида volume; NGP отдаёт объём тома только в
				// GetVolumesState (../ngp.axxon/BL/NativeBL/ArchiveVolumeService.cpp:164), А6-2.
				entry.Properties["sizeBytes"] = state.CapacityBytes
				entry.Properties["usedPercent"] = volumeUsedPercent(state.UsedBytes, state.CapacityBytes)
			} else {
				entry.Properties["usedPercent"] = float64(0)
			}
		}
	}
	return out
}

// volumeUsedPercent — заполненность тома целым процентом: usedPercent в профиле vms.volume —
// integer (../consolem/api/profiles/vms.volume.json:282-285; ПК-5, стенд отдавал 90.949…).
// Вниз, чтобы почти полный том не выглядел полным; ненулевое заполнение меньше 1 % — 1.
// float64 — как прочие числа тела после JSON.
func volumeUsedPercent(used, capacity uint64) float64 {
	if capacity == 0 || used == 0 {
		return 0
	}
	if used >= capacity {
		return 100
	}
	percent := math.Floor(float64(used) * 100 / float64(capacity))
	if percent < 1 {
		return 1
	}
	return percent
}

// createdVolumeStateWait — сколько ответ создания ждёт состояние нового тома. Стенд ~0,9 с после
// создания хранилища отвечает в GetVolumesState INVALID_ARGUMENT (stand_lic_volumes.out.txt:106-110),
// а object-том монтируется сразу (stand_t2i_list.out.txt): без ожидания том в ответе POST /units
// уходил бы без state, хотя через секунду он ready (строка 1.1 «Хранилище: создать локальное с первым томом»).
const createdVolumeStateWait = 2 * time.Second

// readVolumeStatesSettled — readVolumeStates с повтором, пока у томов нет state, но не дольше wait.
func readVolumeStatesSettled(ctx context.Context, source any, idx *index.Index, entries []index.Entry, wait time.Duration) []index.Entry {
	deadline := time.Now().Add(wait)
	for {
		out := readVolumeStates(ctx, source, idx, entries)
		missing := false
		for _, entry := range out {
			if _, ok := entry.Properties["state"]; entry.Kind == "volume" && !ok {
				missing = true
				break
			}
		}
		if !missing || time.Now().After(deadline) || ctx.Err() != nil {
			return out
		}
		select {
		case <-ctx.Done():
			return out
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// contractVolumeState переводит состояние тома NGP в перечень контракта (В-В2, Н-В2:
// docs/dev-notes/ngp-ответы-стенд-отказы.md:83-143). UNMOUNTED — открытый, но не смонтированный том:
// бывает долгим без аренды лицензии, поэтому это open, а не off. off — только том с autoMount=false
// (UNIT_STATUS_INACTIVE в ListUnits, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1958), кроме ошибок.
// unfmt бакенд не отдаёт: у NGP нет состояния «не отформатирован» (П-С-26).
// objectVolume — том object-хранилища: его ERROR_STATE — любая ошибка открытия и монтирования
// (../ngp.axxon/mmss/VideoFileSystem/ObjectStorageVolumeAdaptor.cpp:1015-1023; стенд — пропавший каталог,
// stand_t2_volumes.out.txt:113), а форматировать object-том NGP не умеет, поэтому error, а не
// broken «нужно форматировать» (Т2-4, решение владельца 2026-11-27).
func contractVolumeState(ngpState string, inactive, objectVolume bool) string {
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
		if objectVolume {
			state = "error"
		}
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
