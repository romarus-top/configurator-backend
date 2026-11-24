package opstep_test

import (
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/oprun"
)

// Р-ПП-2: шаг patch с именем камеры с одним каналом пишет имя в DeviceIpint и очищает имя
// VideoChannel — как PATCH /units/{uid} и как создание камеры (решение владельца 2026-11-24).
func TestPatchStepRenameSingleChannelWritesDevice(t *testing.T) {
	e := newStepEnv(t)
	item := stepItem(t, "patch", map[string]any{"name": "Имя шага"})
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	device := stepChannel[:len(stepChannel)-len("/VideoChannel.0")]
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{device, stepChannel}, 5)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]any{}
	for _, unit := range units {
		names[unit.Type] = unit.Properties["display_name"]
	}
	if names["DeviceIpint"] != "Имя шага" || names["VideoChannel"] != "" {
		t.Fatalf("имена в NGP: %v, ожидали DeviceIpint=«Имя шага», VideoChannel=«»", names)
	}
	if got := e.cameraName(t); got != "Имя шага" {
		t.Fatalf("имя камеры после шага: %q", got)
	}
}
