package opstep_test

import (
	"testing"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

func volumePatchItem(t *testing.T, stopped bool) oprec.Item {
	t.Helper()
	return withItemTarget(stepItem(t, "patch", map[string]any{"properties": map[string]any{"writeStopped": stopped}}), extid.FromNGP(stepBlockVolume))
}

func volumeReadonly(t *testing.T, e *stepEnv) bool {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepBlockVolume}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("чтение тома: units=%v err=%v", units, err)
	}
	readonly, _ := units[0].Properties["readonly"].(bool)
	return readonly
}

func TestPatchVolumeWriteStopped(t *testing.T) {
	e := newStepEnv(t)
	item := volumePatchItem(t, true)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if !volumeReadonly(t, e) {
		t.Fatal("readonly не записан")
	}
	var before, after map[string]any
	if err := jsonUnmarshal(result.Item.Undo.Before, &before); err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshal(result.Item.Undo.After, &after); err != nil {
		t.Fatal(err)
	}
	if before["writeStopped"] != false || after["writeStopped"] != true {
		t.Fatalf("undo: before=%v after=%v", before, after)
	}
	states, err := e.conn.VolumesState(e.ctx, stepBlockStorage+"/MultimediaStorage", []string{stepBlockVolume})
	if err != nil || states[stepBlockVolume].State != "MOUNTED" {
		t.Fatalf("состояние после ответа шага: %+v, %v", states, err)
	}
}

func TestRevertWriteStopped(t *testing.T) {
	e := newStepEnv(t)
	item := volumePatchItem(t, true)
	stepper := e.stepper(time.Minute)
	changed := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, changed, "ok", "")
	original := "original"
	op := stepOp(changed.Item)
	op.RevertOf = &original
	reverted := stepper.Exec(e.ctx, e.conn, op, changed.Item, oprun.Prepared{})
	assertStepCode(t, reverted, "ok", "")
	if volumeReadonly(t, e) || !reverted.Item.Undo.Reverted {
		t.Fatalf("readonly=%v undo=%+v", volumeReadonly(t, e), reverted.Item.Undo)
	}
}

func TestPatchVolumeWriteStoppedUnknownOutcome(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeConfig","n":1,"after":true}`)
	item := volumePatchItem(t, true)
	stepper := e.stepper(time.Minute)
	result := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	if !result.Unknown {
		t.Fatalf("ожидали неизвестный исход: %+v", result)
	}
	intent := oprec.Intent{Index: 0, Gen: 1, At: time.Now().Add(-time.Second)}
	var resolved oprun.StepResult
	for range 100 {
		resolved = stepper.Resolve(e.ctx, e.conn, stepOp(result.Item), result.Item, intent, time.Now())
		if !resolved.Unknown {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertStepCode(t, resolved, "ok", "")
	if !volumeReadonly(t, e) {
		t.Fatal("применённый readonly не найден при разборе")
	}
	if got := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; got != 1 {
		t.Fatalf("ChangeConfig повторился вслепую: %d", got)
	}
}
