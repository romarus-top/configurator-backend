package ptz

import (
	"context"
	"errors"
	"fmt"

	"configurator-backend/internal/ngp"
)

// PresetNGP — вызовы пресетов TelemetryService; *ngp.Conn подходит.
type PresetNGP interface {
	TelemetryPresets(context.Context, string) ([]ngp.TelemetryPresetInfo, error)
	TelemetrySetPreset(context.Context, string, int32, int32, string) (string, error)
	TelemetryConfigurePreset(context.Context, string, int32, ngp.TelemetryPreset) error
	TelemetryRemovePreset(context.Context, string, int32, int32) error
}

// PresetError — отказ устройства в EErrorCode успешного ответа SetPreset2.
type PresetError struct{ Code string }

func (e *PresetError) Error() string { return "NGP Telemetry preset: " + e.Code }

func (s *Service) presetClient() (PresetNGP, error) {
	client, ok := s.ngp.(PresetNGP)
	if !ok {
		return nil, errors.New("ptz: пресеты не настроены")
	}
	return client, nil
}

// Presets читает сохранённые пресеты камеры по номеру.
func (s *Service) Presets(ctx context.Context, camera Camera) ([]ngp.TelemetryPresetInfo, error) {
	client, err := s.presetClient()
	if err != nil {
		return nil, err
	}
	return client.TelemetryPresets(ctx, camera.AccessPoint)
}

// SetPreset сохраняет текущее положение. Пустая подпись сохраняет прежнее имя пресета.
func (s *Service) SetPreset(ctx context.Context, camera Camera, position int32, label string) error {
	client, err := s.presetClient()
	if err != nil {
		return err
	}
	if label == "" {
		presets, err := client.TelemetryPresets(ctx, camera.AccessPoint)
		if err != nil {
			return err
		}
		for _, item := range presets {
			if item.Position == position {
				label = item.Preset.Label
				break
			}
		}
	}
	code, err := client.TelemetrySetPreset(ctx, camera.AccessPoint, 0, position, label)
	if err != nil {
		return err
	}
	if code != "" && code != "NotError" {
		return &PresetError{Code: code}
	}
	return nil
}

// RenamePreset меняет только подпись и сохраняет положение, прочитанное из NGP.
func (s *Service) RenamePreset(ctx context.Context, camera Camera, position int32, label string) error {
	client, err := s.presetClient()
	if err != nil {
		return err
	}
	presets, err := client.TelemetryPresets(ctx, camera.AccessPoint)
	if err != nil {
		return err
	}
	preset := ngp.TelemetryPreset{Label: label}
	for _, item := range presets {
		if item.Position == position {
			preset = item.Preset
			preset.Label = label
			break
		}
	}
	return client.TelemetryConfigurePreset(ctx, camera.AccessPoint, position, preset)
}

// RemovePreset снимает запись; отсутствующий номер — успешный no-op.
func (s *Service) RemovePreset(ctx context.Context, camera Camera, position int32) error {
	client, err := s.presetClient()
	if err != nil {
		return err
	}
	presets, err := client.TelemetryPresets(ctx, camera.AccessPoint)
	if err != nil {
		return err
	}
	found := false
	for _, item := range presets {
		found = found || item.Position == position
	}
	if !found {
		return nil
	}
	if err := client.TelemetryRemovePreset(ctx, camera.AccessPoint, 0, position); err != nil {
		return fmt.Errorf("ptz: удаление пресета: %w", err)
	}
	return nil
}
