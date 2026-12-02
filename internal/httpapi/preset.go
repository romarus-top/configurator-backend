package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opstep"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/ptz"
	"configurator-backend/internal/unitver"
)

// Что делает запрос с пресетом.
const (
	presetName     = "name"
	presetPosition = "position"
	presetDelete   = "delete"
)

type presetWriteRequest struct {
	Name *string `json:"name"`
}

func putUnitPreset(service *ptz.Service, sessions Sessions, source IndexSource, wr *UnitWriter, hub ChangePublisher) http.Handler {
	return presetHandler(service, sessions, source, wr, hub, false)
}

func deleteUnitPreset(service *ptz.Service, sessions Sessions, source IndexSource, wr *UnitWriter, hub ChangePublisher) http.Handler {
	return presetHandler(service, sessions, source, wr, hub, true)
}

func presetHandler(service *ptz.Service, sessions Sessions, source IndexSource, wr *UnitWriter, hub ChangePublisher, remove bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil || wr == nil || wr.NGP == nil || wr.Versions == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "пресеты PTZ не настроены"))
			return
		}
		position, err := strconv.Atoi(r.PathValue("n"))
		if err != nil || position < 1 {
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "пресет не найден"))
			return
		}
		var req presetWriteRequest
		if !remove {
			if err := decodeWriteBody(r, &req); err != nil {
				writePTZError(w, err)
				return
			}
		}
		op := presetPosition
		switch {
		case remove:
			op = presetDelete
		case req.Name != nil:
			op = presetName
		}
		publisher := wr.Publisher
		if publisher == nil {
			publisher = hub
		}
		owner := wr.Instance + "/" + requestID()
		var response index.Entry
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			entry, idx, err := presetHTTPCamera(ctx, source, session, r.PathValue("uid"), position)
			if err != nil {
				return err
			}
			if op == presetPosition {
				if err := requirePresetPosition(entry); err != nil {
					return err
				}
			}
			run := &presetRun{
				patchRun: patchRun{w: wr, src: source, publisher: publisher, session: session, uid: entry.UID, owner: owner},
				service:  service, idx: idx,
				camera: ptz.Camera{UID: entry.UID, AccessPoint: entry.TelemetryAccessPoint},
				n:      int32(position), op: op, name: req.Name,
			}
			response, err = run.run(ctx)
			return err
		})
		if err != nil {
			writePTZError(w, err)
			return
		}
		w.Header().Set("ETag", `"`+response.Version+`"`)
		writeHandlerJSON(w, renderUnit(response))
	})
}

// presetRun — запись пресета по протоколу ADR-008: захват камеры, вызов NGP, рост версии и одиночная
// операция в стопке отката (../consolem/api/server.js:1311-1318).
type presetRun struct {
	patchRun
	service *ptz.Service
	idx     *index.Index
	camera  ptz.Camera
	n       int32
	op      string
	name    *string
}

func (p *presetRun) run(ctx context.Context) (index.Entry, error) {
	busyUntil := time.Now().Add(p.w.Versions.Options().BusyWait)
	for attempt := 0; ; attempt++ {
		recs, fresh, stale, err := p.readFresh(ctx, p.idx, []string{p.uid})
		if err != nil {
			return index.Entry{}, err
		}
		if recs[p.uid].Unknown {
			return index.Entry{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "запись версии камеры в незнакомом формате")
		}
		foreign, err := p.foreignPending(ctx, recs, []string{p.uid})
		if err != nil {
			return index.Entry{}, err
		}
		if !stale && !foreign {
			held, conflict, err := p.w.Versions.Acquire(ctx, p.w.NGP, recs, []string{p.uid}, p.owner)
			if errors.Is(err, unitver.ErrUnknownFormat) {
				return index.Entry{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, err.Error())
			}
			if err != nil {
				return index.Entry{}, err
			}
			if !conflict {
				return p.write(ctx, held, fresh[p.uid])
			}
		}
		if time.Now().After(busyUntil) || attempt > 50 {
			pr := problem.New(http.StatusConflict, problem.CodeBusy, "Объект правит другой запрос, повторите")
			pr.Params = map[string]any{"targetId": p.uid}
			return index.Entry{}, pr
		}
		select {
		case <-ctx.Done():
			return index.Entry{}, ngp.ToProblem(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// write — запись под захватом. Захват снимается при любом исходе; версия растёт, если состав
// пресетов изменился, записано положение или исход неизвестен.
func (p *presetRun) write(ctx context.Context, held map[string]unitver.Record, fresh index.FreshCamera) (index.Entry, error) {
	callCtx, cancel := context.WithTimeout(ctx, p.w.Versions.CallBudget(held[p.uid].Pending))
	defer cancel()
	hashes, err := fresh.Hashes(held[p.uid].Props)
	var before []ptz.PresetView
	if err == nil {
		before, err = p.presets(callCtx)
	}
	if err != nil {
		_, finishErr := p.finish(ctx, held, fresh, false, nil)
		return index.Entry{}, errors.Join(err, finishErr)
	}
	had, found := ptz.FindPreset(before, p.n)
	if p.op == presetDelete && !found || p.op == presetName && found && had.Name == *p.name {
		return p.finish(ctx, held, fresh, false, before)
	}
	switch p.op {
	case presetDelete:
		err = p.service.RemovePreset(callCtx, p.camera, p.n)
	case presetName:
		err = p.service.NamePreset(callCtx, p.camera, p.n, *p.name)
	default:
		err = p.service.SetPreset(callCtx, p.camera, p.n)
	}
	after, readErr := p.presets(callCtx)
	if err == nil {
		err = readErr
	}
	if err != nil {
		// SetPreset2 сначала снимает прежний пресет (../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1092),
		// поэтому и отказ мог изменить камеру. Операции нет, но версия показывает правку.
		_, finishErr := p.finish(ctx, held, fresh, readErr != nil || !slices.Equal(before, after), nil)
		return index.Entry{}, errors.Join(err, finishErr)
	}
	recs, err := p.finishItem(ctx, held, map[string]unitver.Update{p.uid: {Hashes: hashes, Bump: true}},
		opstep.PresetItem(p.uid, p.n, before, after))
	if err != nil {
		return index.Entry{}, p.lost(err)
	}
	return p.done(ctx, fresh, recs, after), nil
}

// finish снимает захват без операции.
func (p *presetRun) finish(ctx context.Context, held map[string]unitver.Record, fresh index.FreshCamera, bump bool, presets []ptz.PresetView) (index.Entry, error) {
	recs, err := p.w.Versions.Finish(ctx, p.w.NGP, held, p.owner, map[string]unitver.Update{p.uid: {Bump: bump}})
	if err != nil {
		return index.Entry{}, p.lost(err)
	}
	return p.done(ctx, fresh, recs, presets), nil
}

func (p *presetRun) lost(err error) error {
	slog.Warn("итог записи пресета не записан", "uid", p.uid, "error", err)
	return problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "исход записи неизвестен, повторите")
}

func (p *presetRun) done(ctx context.Context, fresh index.FreshCamera, recs map[string]unitver.Record, presets []ptz.PresetView) index.Entry {
	applyToIndex(ctx, p.src, p.publisher, p.session, p.idx, map[string]index.FreshCamera{p.uid: fresh}, recs)
	return withPresets(index.ApplyRecord(fresh.Entry, recs[p.uid]), presets)
}

func (p *presetRun) presets(ctx context.Context) ([]ptz.PresetView, error) {
	presets, err := p.service.Presets(ctx, p.camera)
	if err != nil {
		return nil, err
	}
	return ptz.PresetViews(presets), nil
}

// presetReadBudget ограничивает чтение пресетов: карточка камеры не ждёт занятое устройство дольше.
const presetReadBudget = time.Second

type presetReader interface {
	TelemetryPresets(ctx context.Context, accessPoint string) ([]ngp.TelemetryPresetInfo, error)
}

// readPresets дописывает камере с PTZ её пресеты (vms.ptz/1 1.1). Только карточка и ответы правок: список
// вызвал бы GetPresetsInfo на каждую камеру. Сбой чтения — поля нет.
func readPresets(ctx context.Context, source presetReader, entry index.Entry) index.Entry {
	if entry.Kind != "camera" || entry.TelemetryAccessPoint == "" {
		return entry
	}
	ctx, cancel := context.WithTimeout(ctx, presetReadBudget)
	defer cancel()
	presets, err := source.TelemetryPresets(ctx, entry.TelemetryAccessPoint)
	if err != nil {
		slog.Warn("пресеты камеры не прочитаны", "uid", entry.UID, "error", err)
		return entry
	}
	return withPresets(entry, ptz.PresetViews(presets))
}

func withPresets(entry index.Entry, presets []ptz.PresetView) index.Entry {
	entry.Properties = maps.Clone(entry.Properties)
	entry.Properties["presets"] = presets
	return entry
}

func presetHTTPCamera(ctx context.Context, source IndexSource, session ngp.Session, uid string, position int) (index.Entry, *index.Index, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return index.Entry{}, nil, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return index.Entry{}, nil, problem.New(http.StatusNotFound, problem.CodeNotFound, "объект не найден")
	}
	if entry.Kind != "camera" {
		return index.Entry{}, nil, notSupported("/kind", "объект не поддерживает пресеты PTZ")
	}
	if maximum, ok := entry.Properties["presetMax"]; ok {
		var limit int64
		switch value := maximum.(type) {
		case int32:
			limit = int64(value)
		case int:
			limit = int64(value)
		case float64:
			limit = int64(value)
		}
		if limit > 0 && int64(position) > limit {
			return index.Entry{}, nil, problem.New(http.StatusNotFound, problem.CodeNotFound, "пресет не найден")
		}
	}
	return entry, idx, nil
}

func requirePresetPosition(entry index.Entry) error {
	if value, ok := entry.Properties["ptz"].(bool); !ok || !value {
		return notSupported("/properties/ptz", "у камеры нет PTZ")
	}
	if value, ok := entry.Properties["ptzEnabled"].(bool); ok && !value {
		return notSupported("/properties/ptzEnabled", "PTZ выключен")
	}
	if entry.Status.Link == "offline" {
		return problem.New(http.StatusConflict, problem.CodeDeviceOffline, "камера без связи")
	}
	return nil
}
