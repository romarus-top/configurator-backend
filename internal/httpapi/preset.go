package httpapi

import (
	"context"
	"maps"
	"net/http"
	"sort"
	"strconv"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/ptz"
)

type presetWriteRequest struct {
	Name *string `json:"name"`
}

func putUnitPreset(service *ptz.Service, sessions Sessions, source IndexSource) http.Handler {
	return presetHandler(service, sessions, source, false)
}

func deleteUnitPreset(service *ptz.Service, sessions Sessions, source IndexSource) http.Handler {
	return presetHandler(service, sessions, source, true)
}

func presetHandler(service *ptz.Service, sessions Sessions, source IndexSource, remove bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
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
		var response index.Entry
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			entry, err := presetHTTPCamera(ctx, source, session, r.PathValue("uid"), position)
			if err != nil {
				return err
			}
			camera := ptz.Camera{UID: entry.UID, AccessPoint: entry.TelemetryAccessPoint}
			switch {
			case remove:
				err = service.RemovePreset(ctx, camera, int32(position))
			case req.Name != nil:
				err = service.RenamePreset(ctx, camera, int32(position), *req.Name)
			default:
				if err := requirePresetPosition(entry); err != nil {
					return err
				}
				err = service.SetPreset(ctx, camera, int32(position), "")
			}
			if err != nil {
				return err
			}
			presets, err := service.Presets(ctx, camera)
			if err != nil {
				return err
			}
			entry.Properties = maps.Clone(entry.Properties)
			entry.Properties["presets"] = renderPresets(presets)
			response = entry
			return nil
		})
		if err != nil {
			writePTZError(w, err)
			return
		}
		w.Header().Set("ETag", `"`+response.Version+`"`)
		writeHandlerJSON(w, renderUnit(response))
	})
}

func presetHTTPCamera(ctx context.Context, source IndexSource, session ngp.Session, uid string, position int) (index.Entry, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return index.Entry{}, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return index.Entry{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "объект не найден")
	}
	if entry.Kind != "camera" {
		return index.Entry{}, notSupported("/kind", "объект не поддерживает пресеты PTZ")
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
			return index.Entry{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "пресет не найден")
		}
	}
	return entry, nil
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

func renderPresets(presets []ngp.TelemetryPresetInfo) []map[string]any {
	sort.Slice(presets, func(i, j int) bool { return presets[i].Position < presets[j].Position })
	out := make([]map[string]any, 0, len(presets))
	for _, item := range presets {
		out = append(out, map[string]any{"n": item.Position, "name": item.Preset.Label})
	}
	return out
}
