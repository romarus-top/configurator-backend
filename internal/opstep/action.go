package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
)

type actionSpec struct {
	ID     string         `json:"id"`
	Params map[string]any `json:"params"`
}

func parseAction(item oprec.Item) (actionSpec, error) {
	var spec actionSpec
	if err := json.Unmarshal(item.Req, &spec); err != nil {
		return actionSpec{}, err
	}
	return spec, nil
}

func (s *Stepper) prepareAction(item oprec.Item) (oprun.Prepared, error) {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if s.entryOffline(entry) {
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	return oprun.Prepared{}, nil
}

func (s *Stepper) execAction(ctx context.Context, conn *ngp.Conn, item oprec.Item) oprun.StepResult {
	spec, err := parseAction(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	switch spec.ID {
	case "format":
		return s.execFormat(ctx, conn, item)
	case "probe":
		connectionInfo, _ := spec.Params["connectionInfo"].(string)
		brand, _ := spec.Params["brand"].(string)
		node, _ := spec.Params["node"].(string)
		descriptions, err := conn.Probe(ctx, connectionInfo, brand, node)
		if err != nil {
			// Probe только читает: сбой и срок вызова — отказ, а не неизвестный исход. Иначе шаг ждал
			// Resolve и перезапускался без конца (Г-4: на стенде Probe недоступной камеры — Internal через 10 с).
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "probeFailed"})
		}
		result := make([]any, 0, len(descriptions))
		for _, description := range descriptions {
			result = append(result, map[string]any{
				"vendor": description.Vendor, "model": description.Model, "supportMode": description.SupportMode,
				"ip": description.IPAddress, "port": description.IPPort, "mac": description.MACAddress,
			})
		}
		item.Params = map[string]any{"result": result}
		finished := okResult(item)
		finished.Item.Params = item.Params
		return finished
	case "setLogLevel":
		level, _ := spec.Params["level"].(string)
		if s.serverInfo == nil {
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "serverInfoUnavailable"})
		}
		if err := s.serverInfo.SetLogLevel(ctx, item.TargetID, level); err != nil {
			return actionError(item, err)
		}
		item.Params = map[string]any{"result": map[string]any{"level": level}}
		finished := okResult(item)
		finished.Item.Params = item.Params
		finished.Unit = unitRelease(ctx, conn, item.TargetID, true)
		if update, ok := finished.Unit[item.TargetID]; ok {
			update.Update.SetProps = true
			update.Update.Props = map[string]any{"logLevel": level}
			finished.Unit[item.TargetID] = update
		}
		return finished
	default:
		return unsupported(item, spec.ID)
	}
}

func actionError(item oprec.Item, err error) oprun.StepResult {
	var p *problem.Problem
	if errors.As(err, &p) {
		params := make(map[string]any, len(p.Params)+1)
		for name, value := range p.Params {
			params[name] = value
		}
		if p.Field != "" {
			params["field"] = p.Field
		}
		return failResult(item, p.Code, params)
	}
	return failResult(item, "UPSTREAM_UNAVAILABLE", nil)
}

func (s *Stepper) execFormat(ctx context.Context, conn *ngp.Conn, item oprec.Item) oprun.StepResult {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return failResult(item, "NOT_FOUND", nil)
	}
	storage, err := s.idx.Get(entry.ParentID)
	if err != nil {
		return failResult(item, "PARENT_MISMATCH", nil)
	}
	if storage.Properties["storage"] == "object" {
		return unsupported(item, "formatObject")
	}
	volumeID := entry.NGPUID
	if value, _ := entry.Properties["volume_id"].(string); value != "" {
		volumeID = value
	}
	accessPoint := storage.NGPUID + "/MultimediaStorage"
	result, err := conn.FormatVolumes(ctx, accessPoint, []string{volumeID})
	if err != nil {
		return unknownResult(item)
	}
	if result[volumeID] != "DONE" {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": result[volumeID]})
	}
	return s.waitVolumeMounted(ctx, conn, item, accessPoint, volumeID)
}

const volumePollInterval = 250 * time.Millisecond

func (s *Stepper) waitVolumeMounted(ctx context.Context, conn *ngp.Conn, item oprec.Item, accessPoint, volumeID string) oprun.StepResult {
	for {
		states, err := conn.VolumesState(ctx, accessPoint, []string{volumeID})
		if err == nil {
			state := states[volumeID].State
			switch state {
			case "MOUNTED":
				return okResult(item)
			case "ERROR_STATE", "FILE_ERROR_STATE":
				return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"state": state})
			}
		}
		// Опрос чаще срока вызова шага: при секундном шаге конец форматирования терялся в неизвестном исходе
		// и том становился ready только разбором через Q (сценарий A4, замер format).
		timer := time.NewTimer(volumePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return unknownResult(item)
		case <-timer.C:
		}
	}
}

func (s *Stepper) resolveVolumeMounted(ctx context.Context, conn *ngp.Conn, item oprec.Item, accessPoint, volumeID string, now, waitUntil time.Time) oprun.StepResult {
	states, err := conn.VolumesState(ctx, accessPoint, []string{volumeID})
	if err == nil {
		switch states[volumeID].State {
		case "MOUNTED":
			return okResult(item)
		case "ERROR_STATE", "FILE_ERROR_STATE":
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"state": states[volumeID].State})
		}
	}
	if now.Before(waitUntil) {
		next := now.Add(time.Second)
		if next.After(waitUntil) {
			next = waitUntil
		}
		return waitResult(item, next)
	}
	// DONE только ставит форматирование в очередь: после Q читаем исход, а не форматируем повторно.
	return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
}

func (s *Stepper) resolveAction(ctx context.Context, conn *ngp.Conn, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	spec, err := parseAction(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	if spec.ID == "probe" {
		// Повтор чтения безопасен: ждать исхода прежнего вызова незачем.
		return reexecResult()
	}
	if spec.ID != "format" {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return reexecResult()
	}
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	storage, err := s.idx.Get(entry.ParentID)
	if err != nil {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	volumeID := entry.NGPUID
	if value, _ := entry.Properties["volume_id"].(string); value != "" {
		volumeID = value
	}
	return s.resolveVolumeMounted(ctx, conn, item, storage.NGPUID+"/MultimediaStorage", volumeID, now, waitUntil)
}
