package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/ptz"
)

func ptzHandlers(service *ptz.Service, sessions Sessions, source IndexSource, wr *UnitWriter, hub ChangePublisher) map[string]http.Handler {
	return map[string]http.Handler{
		"putUnitPtz":       putUnitPtz(service, sessions, source),
		"deleteUnitPtz":    deleteUnitPtz(service, sessions, source),
		"putUnitPreset":    putUnitPreset(service, sessions, source, wr, hub),
		"deleteUnitPreset": deleteUnitPreset(service, sessions, source, wr, hub),
	}
}

type ptzMoveRequest struct {
	Pan    *float64 `json:"pan"`
	Tilt   *float64 `json:"tilt"`
	Zoom   *float64 `json:"zoom"`
	Focus  *float64 `json:"focus"`
	Iris   *float64 `json:"iris"`
	TTLSec int      `json:"ttlSec"`
}

func putUnitPtz(service *ptz.Service, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "аренда PTZ не настроена"))
			return
		}
		var req ptzMoveRequest
		if err := decodeWriteBody(r, &req); err != nil {
			writePTZError(w, err)
			return
		}
		for field, value := range map[string]*float64{"pan": req.Pan, "tilt": req.Tilt, "zoom": req.Zoom, "focus": req.Focus, "iris": req.Iris} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0) || *value < -1 || *value > 1) {
				problem.Write(w, invalid("/"+field, "скорость должна быть от -1 до 1"))
				return
			}
		}
		if req.TTLSec < 1 || req.TTLSec > 5 {
			problem.Write(w, invalid("/ttlSec", "ttlSec должен быть от 1 до 5"))
			return
		}
		var lease ptz.Lease
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			camera, err := ptzHTTPCamera(ctx, source, session, r.PathValue("uid"))
			if err != nil {
				return err
			}
			lease, err = service.Lease(ctx, session, ptz.Camera{
				UID: r.PathValue("uid"), AccessPoint: camera.TelemetryAccessPoint, Host: r.Host,
			}, ptz.Speeds{
				Pan: valueOrZero(req.Pan), Tilt: valueOrZero(req.Tilt), Zoom: valueOrZero(req.Zoom),
				Focus: valueOrZero(req.Focus), Iris: valueOrZero(req.Iris),
			}, timeSeconds(req.TTLSec))
			return err
		})
		if err != nil {
			writePTZError(w, err)
			return
		}
		writeHandlerJSON(w, lease)
	})
}

func deleteUnitPtz(service *ptz.Service, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "аренда PTZ не настроена"))
			return
		}
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			camera, err := ptzHTTPCamera(ctx, source, session, r.PathValue("uid"))
			if err != nil {
				return err
			}
			return service.Stop(ctx, session, ptz.Camera{UID: r.PathValue("uid"), AccessPoint: camera.TelemetryAccessPoint, Host: r.Host})
		})
		if err != nil {
			writePTZError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func ptzHTTPCamera(ctx context.Context, source IndexSource, session ngp.Session, uid string) (index.Camera, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return index.Camera{}, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return index.Camera{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "объект не найден")
	}
	if entry.Kind != "camera" {
		return index.Camera{}, notSupported("/kind", "объект не поддерживает PTZ")
	}
	if value, ok := entry.Properties["ptz"].(bool); !ok || !value {
		return index.Camera{}, notSupported("/properties/ptz", "у камеры нет PTZ")
	}
	if value, ok := entry.Properties["ptzEnabled"].(bool); ok && !value {
		return index.Camera{}, notSupported("/properties/ptzEnabled", "PTZ выключен")
	}
	if entry.Status.Link == "offline" {
		return index.Camera{}, problem.New(http.StatusConflict, problem.CodeDeviceOffline, "камера без связи")
	}
	return index.Camera{AccessPoint: entry.NGPUID, TelemetryAccessPoint: entry.TelemetryAccessPoint}, nil
}

func valueOrZero(value *float64) float64 {
	if value == nil {
		return 0
	}
	return *value
}

func timeSeconds(seconds int) time.Duration { return time.Duration(seconds) * time.Second }

func notSupported(field, message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, message)
	p.Field = field
	return p
}

func writePTZError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	if errors.Is(err, ptz.ErrSpeedRange) || errors.Is(err, ptz.ErrTTLRange) {
		problem.Write(w, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, err.Error()))
		return
	}
	var presetError *ptz.PresetError
	if errors.As(err, &presetError) {
		problem.Write(w, problem.New(http.StatusConflict, problem.CodeDeviceRefused, "камера отклонила запись пресета"))
		return
	}
	var sessionError *ptz.SessionError
	if errors.As(err, &sessionError) {
		if errors.Is(err, ptz.ErrSessionUnavailable) {
			p := problem.New(http.StatusConflict, problem.CodeBusy, "PTZ занято другим пользователем")
			p.Params = map[string]any{"reason": "sessionUnavailable"}
			if sessionError.BlockingUser != "" {
				p.Params["user"] = sessionError.BlockingUser
			}
			problem.Write(w, p)
			return
		}
		problem.Write(w, problem.New(http.StatusConflict, problem.CodeDeviceRefused, "камера отклонила команду PTZ"))
		return
	}
	switch status.Code(err) {
	case codes.PermissionDenied:
		problem.Write(w, problem.New(http.StatusForbidden, problem.CodePermissionDenied, "нет права управления PTZ"))
	case codes.NotFound:
		problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "точка PTZ не найдена"))
	case codes.Internal:
		problem.Write(w, problem.New(http.StatusConflict, problem.CodeDeviceRefused, "камера отклонила команду PTZ"))
	default:
		problem.Write(w, ngp.ToProblem(err))
	}
}
