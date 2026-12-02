package opstep_test

import (
	"testing"
	"time"

	"configurator-backend/internal/oprec"
	"configurator-backend/internal/opstep"
	"configurator-backend/internal/ptz"
)

// Неизвестный исход отката пресета разбирается по составу пресетов камеры, а не повтором вызова.
func TestResolvePresetRevert(t *testing.T) {
	created := []ptz.PresetView{{N: 9, Name: "Склад"}}
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, label string
		now         time.Time
		state, code string
	}{
		{"откат применился", "", at.Add(time.Second), "ok", ""},
		{"чужая правка", "Чужое", at.Add(time.Second), "fail", "VERSION_MISMATCH"},
		{"рано судить", "Склад", at.Add(time.Second), "", ""},
		{"срок вышел", "Склад", at.Add(2 * time.Minute), "fail", "UPSTREAM_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newStepEnv(t)
			camera, err := e.idx.Get(stepCamera)
			if err != nil {
				t.Fatal(err)
			}
			if tc.label != "" {
				if _, err := e.conn.TelemetrySetPreset(e.ctx, camera.TelemetryAccessPoint, 0, 9, tc.label); err != nil {
					t.Fatal(err)
				}
			}
			item := opstep.PresetItem(stepCamera, 9, []ptz.PresetView{}, created)
			item.State = "wait"
			revertOf := "op-preset"
			result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, oprec.Op{ID: "revert", RevertOf: &revertOf}, item, intentAt(at, nil), tc.now)
			if tc.state == "" {
				if !result.Unknown {
					t.Fatalf("исход решён раньше срока: %+v", result)
				}
				return
			}
			assertStepCode(t, result, tc.state, tc.code)
		})
	}
}
