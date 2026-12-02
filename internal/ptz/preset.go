package ptz

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"configurator-backend/internal/ngp"
)

// PresetNGP — вызовы пресетов TelemetryService; *ngp.Conn подходит.
type PresetNGP interface {
	TelemetryPresets(context.Context, string) ([]ngp.TelemetryPresetInfo, error)
	TelemetrySetPreset(context.Context, string, int32, int32, string) (string, error)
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

// SetPreset сохраняет текущее положение; прежняя подпись пресета остаётся.
func (s *Service) SetPreset(ctx context.Context, camera Camera, position int32) error {
	presets, err := s.Presets(ctx, camera)
	if err != nil {
		return err
	}
	label := ""
	for _, item := range presets {
		if item.Position == position {
			label = item.Preset.Label
			break
		}
	}
	return s.setPreset(ctx, camera, position, label)
}

// NamePreset пишет пресет с новой подписью и текущим положением камеры, как AxxonNext (В-112): отдельной
// правки подписи нет. ConfigurePreset с тем, что отдаёт GetPresetsInfo, стирает положение (П3-1,
// docs/dev-notes/приёмка-2.1-находки.md).
func (s *Service) NamePreset(ctx context.Context, camera Camera, position int32, label string) error {
	return s.setPreset(ctx, camera, position, label)
}

func (s *Service) setPreset(ctx context.Context, camera Camera, position int32, label string) error {
	client, err := s.presetClient()
	if err != nil {
		return err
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

// PresetView — пресет контракта (vms.ptz/1 1.1).
type PresetView struct {
	N    int32  `json:"n"`
	Name string `json:"name"`
}

// PresetViews переводит пресеты NGP в вид контракта, по номерам; пустой список — не nil.
func PresetViews(presets []ngp.TelemetryPresetInfo) []PresetView {
	out := make([]PresetView, 0, len(presets))
	for _, item := range presets {
		out = append(out, PresetView{N: item.Position, Name: item.Preset.Label})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

// FindPreset ищет пресет по номеру.
func FindPreset(presets []PresetView, n int32) (PresetView, bool) {
	for _, preset := range presets {
		if preset.N == n {
			return preset, true
		}
	}
	return PresetView{}, false
}
