package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/ptz"
)

type presetChange struct {
	N int32 `json:"n"`
}

type presetFields struct {
	Presets []ptz.PresetView `json:"presets"`
}

// PresetItem — шаг одиночной операции пресета: правка properties.presets, как у мок-сервера
// (../consolem/api/server.js:1311-1318). Откат и повтор исполняет Stepper.
func PresetItem(uid string, n int32, before, after []ptz.PresetView) oprec.Item {
	return oprec.Item{
		TargetID: uid, Action: "patch", State: "ok",
		Req:  rawJSON(map[string]any{"properties": presetFields{after}, "preset": presetChange{N: n}}),
		Undo: oprec.Undo{Before: rawJSON(presetFields{before}), After: rawJSON(presetFields{after})},
	}
}

func parsePresetItem(item oprec.Item) (change presetChange, before, after []ptz.PresetView, ok bool) {
	var req struct {
		Preset *presetChange `json:"preset"`
	}
	var from, to presetFields
	if item.Action != "patch" || json.Unmarshal(item.Req, &req) != nil || req.Preset == nil ||
		json.Unmarshal(item.Undo.Before, &from) != nil || json.Unmarshal(item.Undo.After, &to) != nil {
		return presetChange{}, nil, nil, false
	}
	return *req.Preset, from.Presets, to.Presets, true
}

// execPreset откатывает создание пресета удалением. Остальное — NOT_SUPPORTED: каждая запись пресета
// пишет положение (В-112), а прежнее положение GetPresetsInfo не отдаёт
// (../ngp.axxon/BL/NativeBL/TelemetryService.cpp:1212-1218). from — состав, который должен быть у камеры сейчас.
func (s *Stepper) execPreset(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, change presetChange, from, to []ptz.PresetView) oprun.StepResult {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return refused(ctx, conn, op, failResult(item, "NOT_FOUND", nil))
	}
	_, had := ptz.FindPreset(from, change.N)
	_, has := ptz.FindPreset(to, change.N)
	if entry.TelemetryAccessPoint == "" || op.RevertOf == nil || !had || has {
		return refused(ctx, conn, op, unsupported(item, "presets"))
	}
	current, err := conn.TelemetryPresets(ctx, entry.TelemetryAccessPoint)
	if err != nil {
		return unknownResult(item)
	}
	if !slices.Equal(ptz.PresetViews(current), from) {
		return refused(ctx, conn, op, failResult(item, "VERSION_MISMATCH", nil))
	}
	err = conn.TelemetryRemovePreset(ctx, entry.TelemetryAccessPoint, 0, change.N)
	if err != nil {
		if code, ok := presetRefusal(err); ok {
			return refused(ctx, conn, op, failResult(item, code, nil))
		}
		return unknownResult(item)
	}
	return s.finishPreset(ctx, conn, op, item)
}

// presetRefusal — отказ NGP, после которого состав пресетов прежний: нет права или драйвер ответил ошибкой.
func presetRefusal(err error) (string, bool) {
	switch {
	case status.Code(err) == codes.PermissionDenied:
		return problem.CodePermissionDenied, true
	case status.Code(err) == codes.Internal:
		return problem.CodeDeviceRefused, true
	case errors.Is(err, ngp.ErrNotSent):
		return problem.CodeUpstreamUnavailable, true
	}
	return "", false
}

func (s *Stepper) finishPreset(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	read, err := s.readCamera(ctx, conn, item.TargetID)
	if err != nil {
		return unknownResult(item)
	}
	result := s.finishCamera(item, read, patchSpec{}, true, true)
	if result.Item.State == "ok" {
		result.Item.Undo.Reverted = op.RevertOf != nil
	}
	return result
}

// resolvePreset разбирает неизвестный исход отката или повтора по составу пресетов камеры.
func (s *Stepper) resolvePreset(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, from, to []ptz.PresetView, now, waitUntil time.Time) oprun.StepResult {
	entry, err := s.idx.Get(item.TargetID)
	if err == nil {
		var current []ngp.TelemetryPresetInfo
		if current, err = conn.TelemetryPresets(ctx, entry.TelemetryAccessPoint); err == nil {
			views := ptz.PresetViews(current)
			if slices.Equal(views, to) {
				return s.finishPreset(ctx, conn, op, item)
			}
			if !slices.Equal(views, from) {
				return refused(ctx, conn, op, failResult(item, "VERSION_MISMATCH", nil))
			}
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return refused(ctx, conn, op, failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"}))
}
