package opstep_test

import (
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

var reviewAt = time.Date(2026, 11, 16, 13, 0, 0, 0, time.UTC)

func TestResolveFoldersAfterQRequestsReexec(t *testing.T) {
	e := newStepEnv(t)
	before, err := e.conn.GroupIDs(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	desired := append(append([]string(nil), before...), "40000002-0000-4000-8000-000000000000")
	item := stepItem(t, "folders", desired)
	item.Undo.Before = rawStep(t, map[string]any{"folders": before})
	item.Undo.After = rawStep(t, map[string]any{"folders": desired})
	e.server.ResetCalls()
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, nil), reviewAt.Add(2*time.Minute))
	if !result.Reexec {
		t.Fatalf("folders после Q не запросили Reexec: %+v", result)
	}
	calls := e.server.Calls()
	if calls[groupspb.GroupManager_SetObjectsMembership_FullMethodName] != 0 || calls[configpb.ConfigurationService_ChangeConfig_FullMethodName] != 0 {
		t.Fatalf("Resolve сам повторил запись папок: %v", calls)
	}
}

func TestResolveRemovedAfterQRequestsReexec(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Повтор удаления через Runner")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	created := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, created, "ok", "")
	revertOf := "old"
	op.RevertOf = &revertOf
	e.server.ResetCalls()
	result := stepper.Resolve(e.ctx, e.conn, op, created.Item, intentAt(reviewAt, nil), reviewAt.Add(2*time.Minute))
	if !result.Reexec {
		t.Fatalf("removed после Q не запросил Reexec: %+v", result)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("Resolve сам повторил removed %d раз", calls)
	}
}

func TestResolvePasswordAfterQRequestsReexec(t *testing.T) {
	e := newStepEnv(t)
	item := stepItem(t, "patch", map[string]any{"properties": map[string]any{"password": "new-secret"}})
	e.server.ResetCalls()
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, nil), reviewAt.Add(2*time.Minute))
	if !result.Reexec {
		t.Fatalf("password после Q не запросил Reexec: %+v", result)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("Resolve сам повторил password %d раз", calls)
	}
}

func TestResolvePatchThirdHolds(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "Третье"})
	item := patchResolveItem(t, "До", "После")
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, nil), reviewAt.Add(time.Second))
	assertStepCode(t, result, "fail", "VERSION_MISMATCH")
	if !result.Hold {
		t.Fatal("третье значение patch не сохранило Hold")
	}
}

func TestResolveFoldersAppliedReleasesHold(t *testing.T) {
	e := newStepEnv(t)
	before, err := e.conn.GroupIDs(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	const add = "40000002-0000-4000-8000-000000000000"
	failed, err := e.conn.SetMembership(e.ctx, stepCamera, []string{add}, nil)
	if err != nil || failed {
		t.Fatalf("подготовка папок: failed=%v err=%v", failed, err)
	}
	after := append(append([]string(nil), before...), add)
	item := stepItem(t, "folders", after)
	item.Undo.Before = rawStep(t, map[string]any{"folders": before})
	item.Undo.After = rawStep(t, map[string]any{"folders": after})
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, nil), reviewAt.Add(time.Second))
	assertStepCode(t, result, "ok", "")
	if result.Hold {
		t.Fatal("папки равны после, но Hold не снят")
	}
}

func TestResolveFoldersThirdHolds(t *testing.T) {
	e := newStepEnv(t)
	before, err := e.conn.GroupIDs(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	const afterFolder = "40000002-0000-4000-8000-000000000000"
	const foreignFolder = "40000004-0000-4000-8000-000000000000"
	failed, err := e.conn.SetMembership(e.ctx, stepCamera, []string{foreignFolder}, nil)
	if err != nil || failed {
		t.Fatalf("чужая папка: failed=%v err=%v", failed, err)
	}
	after := append(append([]string(nil), before...), afterFolder)
	item := stepItem(t, "folders", after)
	item.Undo.Before = rawStep(t, map[string]any{"folders": before})
	item.Undo.After = rawStep(t, map[string]any{"folders": after})
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, nil), reviewAt.Add(time.Second))
	assertStepCode(t, result, "fail", "VERSION_MISMATCH")
	if !result.Hold {
		t.Fatal("третье значение folders не сохранило Hold")
	}
}

func TestResolveCreateAppliedReleasesHold(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Найденный при разборе")
	prepared, err := stepper.Prepare(e.ctx, e.conn, stepOp(item), item)
	if err != nil {
		t.Fatal(err)
	}
	e.createDirect(t, "Найденный при разборе")
	result := stepper.Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(reviewAt, prepared.Before), reviewAt.Add(time.Second))
	assertStepCode(t, result, "ok", "")
	if result.Hold {
		t.Fatal("найден один ребёнок, но Hold не снят")
	}
}

func TestResolveRemovedAbsentHolds(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Отсутствующий при разборе удаления")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	created := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, created, "ok", "")
	var internal string
	for uid, external := range createdChildren(t, e) {
		if external == *created.Item.CreatedID {
			internal = uid
		}
	}
	e.removeDirect(t, internal)
	revertOf := "old"
	op.RevertOf = &revertOf
	e.server.ResetCalls()
	result := stepper.Resolve(e.ctx, e.conn, op, created.Item, intentAt(reviewAt, nil), reviewAt.Add(time.Second))
	assertStepCode(t, result, "ok", "")
	if !result.Hold {
		t.Fatal("отсутствующий removed не сохранил Hold")
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("отсутствующий removed вызван %d раз", calls)
	}
}
