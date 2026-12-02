package ptz_test

import (
	"context"
	"errors"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/ptz"
)

func TestPresetSetRemove(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, _ := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if err := env.service.NamePreset(ctx, camera, 9, "Ворота"); err != nil {
		t.Fatal(err)
	}
	presets, err := env.conn.TelemetryPresets(ctx, telemetryAP)
	if err != nil || len(presets) != 1 || presets[0].Position != 9 || presets[0].Preset.Label != "Ворота" || !presets[0].Preset.SavedOnDevice {
		t.Fatalf("пресеты после SetPreset2 = %+v, %v", presets, err)
	}
	if err := env.service.RemovePreset(ctx, camera, 9); err != nil {
		t.Fatal(err)
	}
	presets, err = env.conn.TelemetryPresets(ctx, telemetryAP)
	if err != nil || len(presets) != 0 {
		t.Fatalf("пресеты после RemovePreset = %+v, %v", presets, err)
	}
}

func TestPresetRename(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, _ := env.login(t, "root")
	camera := ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}
	if err := env.service.NamePreset(ctx, camera, 9, "Старое"); err != nil {
		t.Fatal(err)
	}
	if err := env.service.NamePreset(ctx, camera, 9, "Новое"); err != nil {
		t.Fatal(err)
	}
	// Запись положения подпись не меняет.
	if err := env.service.SetPreset(ctx, camera, 9); err != nil {
		t.Fatal(err)
	}
	presets, err := env.conn.TelemetryPresets(ctx, telemetryAP)
	if err != nil || len(presets) != 1 || presets[0].Preset.Label != "Новое" {
		t.Fatalf("пресет после переименования = %+v, %v", presets, err)
	}
}

type presetErrorConn struct{ *ngp.Conn }

func (presetErrorConn) TelemetrySetPreset(context.Context, string, int32, int32, string) (string, error) {
	return "PresetError", nil
}

func TestPresetErrorCode(t *testing.T) {
	env := newLeaseEnv(t)
	ctx, _ := env.login(t, "root")
	service := ptz.New(presetErrorConn{env.conn}, env.conn, env.clock)
	defer service.Close()
	err := service.SetPreset(ctx, ptz.Camera{UID: testCamera, AccessPoint: telemetryAP}, 9)
	var presetErr *ptz.PresetError
	if !errors.As(err, &presetErr) || presetErr.Code != "PresetError" {
		t.Fatalf("SetPreset: %v, want PresetError", err)
	}
}
