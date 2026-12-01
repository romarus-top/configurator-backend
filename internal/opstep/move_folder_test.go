package opstep_test

import (
	"encoding/json"
	"testing"
	"time"

	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

const (
	stepFolder       = "40000002-0000-4000-8000-000000000000"
	stepFolderParent = "40000001-0000-4000-8000-000000000000"
	stepFolderTarget = "40000006-0000-4000-8000-000000000000"
	stepFolderGate   = "40000007-0000-4000-8000-000000000000"
)

func moveFolderItem(t *testing.T, target, parent string) oprec.Item {
	t.Helper()
	var req any
	if parent == "" {
		req = map[string]any{"parentId": nil}
	} else {
		req = map[string]any{"parentId": parent}
	}
	return withItemTarget(stepItem(t, "move", req), target)
}

func folderGroup(t *testing.T, e *stepEnv, uid string) groupspb.Group {
	t.Helper()
	groups, err := e.conn.ListGroups(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := e.idx.Get(uid)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range groups {
		if group.UID == entry.NGPUID {
			return groupspb.Group{GroupId: group.UID, Name: group.Name, Description: group.Description, Parent: group.ParentID}
		}
	}
	t.Fatalf("папка %s не найдена", uid)
	return groupspb.Group{}
}

func TestMoveFolderKeepsName(t *testing.T) {
	e := newStepEnv(t)
	before := folderGroup(t, e, stepFolder)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	after := folderGroup(t, e, stepFolder)
	if after.Name != before.Name || after.Description != before.Description {
		t.Fatalf("имя или описание потеряны: до=%q/%q после=%q/%q", before.Name, before.Description, after.Name, after.Description)
	}
	if len(e.groupChanges) != 1 || len(e.groupChanges[0].GetChangedGroupsInfo()) != 1 {
		t.Fatalf("ChangeGroups: %+v", e.groupChanges)
	}
	sent := e.groupChanges[0].GetChangedGroupsInfo()[0]
	if sent.GetName() != before.Name || sent.GetDescription() != before.Description {
		t.Fatalf("в ChangeGroups переданы name=%q description=%q", sent.GetName(), sent.GetDescription())
	}
	var undoBefore, undoAfter map[string]any
	if err := jsonUnmarshal(result.Item.Undo.Before, &undoBefore); err != nil {
		t.Fatal(err)
	}
	if err := jsonUnmarshal(result.Item.Undo.After, &undoAfter); err != nil {
		t.Fatal(err)
	}
	if undoBefore["parentId"] != stepFolderParent || undoAfter["parentId"] != stepFolderTarget {
		t.Fatalf("undo: before=%v after=%v", undoBefore, undoAfter)
	}
}

func TestMoveFolderUnderDescendantParentMismatch(t *testing.T) {
	e := newStepEnv(t)
	item := moveFolderItem(t, stepFolderParent, stepFolder)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "PARENT_MISMATCH")
	if result.Item.Params["field"] != "/parentId" || len(e.groupChanges) != 0 {
		t.Fatalf("result=%+v calls=%d", result, len(e.groupChanges))
	}
}

func TestMoveFolderOtherDomainRejected(t *testing.T) {
	e := newStepEnv(t)
	var err error
	e.idx, _, err = index.Patch(e.idx, index.Delta{Entries: []index.Entry{
		{UID: "other-domain", Kind: "domain", Name: "Другой домен", Properties: map[string]any{}, Version: "1"},
		{UID: "other-folder", NGPUID: "other-folder-ngp", Kind: "folder", Name: "Чужая", DomainID: "other-domain", Properties: map[string]any{}, Version: "1"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	item := moveFolderItem(t, stepFolder, "other-folder")
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "VALIDATION_FAILED")
	if result.Item.Params["field"] != "/parentId" || len(e.groupChanges) != 0 {
		t.Fatalf("result=%+v calls=%d", result, len(e.groupChanges))
	}
}

func TestMoveFolderUnknownOutcomeReadsGroups(t *testing.T) {
	e := newStepEnv(t)
	postStepControl(t, e, "/control/fail-next", `{"method":"ChangeGroups","n":1,"after":true}`)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	stepper := e.stepper(time.Minute)
	result := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	if !result.Unknown {
		t.Fatalf("после неизвестного исхода: %+v", result)
	}
	now := time.Now()
	resolved := stepper.Resolve(e.ctx, e.conn, stepOp(result.Item), result.Item, oprec.Intent{Index: 0, Gen: 1, At: now.Add(-time.Second)}, now)
	assertStepCode(t, resolved, "ok", "")
	if len(e.groupChanges) != 1 {
		t.Fatalf("перенос повторился вслепую: %d вызова", len(e.groupChanges))
	}
}

func TestRevertMoveFolderMovesBack(t *testing.T) {
	e := newStepEnv(t)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	stepper := e.stepper(time.Minute)
	moved := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, moved, "ok", "")
	snapshot, err := index.Load(e.ctx, e.conn)
	if err != nil {
		t.Fatal(err)
	}
	e.idx, err = index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	stepper = e.stepper(time.Minute)
	original := "original"
	op := stepOp(moved.Item)
	op.RevertOf = &original
	reverted := stepper.Exec(e.ctx, e.conn, op, moved.Item, oprun.Prepared{})
	assertStepCode(t, reverted, "ok", "")
	if !reverted.Item.Undo.Reverted {
		t.Fatalf("откат не отмечен: %+v", reverted.Item.Undo)
	}
	entry, err := e.idx.Get(stepFolderParent)
	if err != nil {
		t.Fatal(err)
	}
	if got := folderGroup(t, e, stepFolder).Parent; got != entry.NGPUID {
		t.Fatalf("родитель после отката %q, ожидали %q", got, entry.NGPUID)
	}
}

func TestMoveFolderNotAdminDenied(t *testing.T) {
	e := newStepEnv(t)
	e.denyGroups = true
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "PERMISSION_DENIED")
	if result.Unknown {
		t.Fatalf("отказ права стал неизвестным исходом: %+v", result)
	}
}

func jsonUnmarshal(raw []byte, target any) error {
	return json.Unmarshal(raw, target)
}

// moveGroupInNGP переносит группу прямо в NGP, минуя индекс шага: так выглядит перенос другим экземпляром.
func moveGroupInNGP(t *testing.T, e *stepEnv, uid, parentUID string) {
	t.Helper()
	group := folderGroup(t, e, uid)
	parent, err := e.idx.Get(parentUID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.conn.ChangeGroup(e.ctx, ngp.Group{UID: group.GetGroupId(), Name: group.GetName(), Description: group.GetDescription(), ParentID: parent.NGPUID}); err != nil {
		t.Fatal(err)
	}
	e.groupChanges = nil
}

// А6-1: другой экземпляр уже перенёс цель под переносимую папку, индекс операции этого не знает.
func TestMoveFolderStaleIndexCycleParentMismatch(t *testing.T) {
	e := newStepEnv(t)
	moveGroupInNGP(t, e, stepFolderTarget, stepFolder)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "PARENT_MISMATCH")
	if result.Unknown || len(e.groupChanges) != 0 {
		t.Fatalf("result=%+v ChangeGroups=%d", result, len(e.groupChanges))
	}
}

// А6-1: разбор неизвестного исхода видит цикл в свежих группах и не ждёт срока и повтора.
func TestResolveMoveFolderCycleParentMismatch(t *testing.T) {
	e := newStepEnv(t)
	moveGroupInNGP(t, e, stepFolderTarget, stepFolder)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	now := time.Now()
	resolved := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, oprec.Intent{Index: 0, Gen: 1, At: now}, now)
	assertStepCode(t, resolved, "fail", "PARENT_MISMATCH")
	if len(e.groupChanges) != 0 {
		t.Fatalf("ChangeGroups=%d", len(e.groupChanges))
	}
}

// А6-4: откат на экземпляре, чей индекс ещё не видел перенос, сверяет родителя по группам NGP,
// а не по индексу: папка возвращается, отказа VERSION_MISMATCH нет.
func TestRevertMoveFolderStaleIndex(t *testing.T) {
	e := newStepEnv(t)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	stepper := e.stepper(time.Minute)
	moved := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, moved, "ok", "")
	e.groupChanges = nil
	original := "original"
	op := stepOp(moved.Item)
	op.RevertOf = &original
	reverted := stepper.Exec(e.ctx, e.conn, op, moved.Item, oprun.Prepared{})
	assertStepCode(t, reverted, "ok", "")
	if !reverted.Item.Undo.Reverted || len(e.groupChanges) != 1 {
		t.Fatalf("откат: %+v, ChangeGroups=%d", reverted.Item.Undo, len(e.groupChanges))
	}
	entry, err := e.idx.Get(stepFolderParent)
	if err != nil {
		t.Fatal(err)
	}
	if got := folderGroup(t, e, stepFolder).Parent; got != entry.NGPUID {
		t.Fatalf("родитель после отката %q, ожидали %q", got, entry.NGPUID)
	}
}

// А6-4: откат после того, как папку перенёс кто-то ещё, — VERSION_MISMATCH по группам NGP.
func TestRevertMoveFolderMovedElsewhere(t *testing.T) {
	e := newStepEnv(t)
	item := moveFolderItem(t, stepFolder, stepFolderTarget)
	stepper := e.stepper(time.Minute)
	moved := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, moved, "ok", "")
	moveGroupInNGP(t, e, stepFolder, stepFolderGate)
	original := "original"
	op := stepOp(moved.Item)
	op.RevertOf = &original
	reverted := stepper.Exec(e.ctx, e.conn, op, moved.Item, oprun.Prepared{})
	assertStepCode(t, reverted, "fail", "VERSION_MISMATCH")
	if len(e.groupChanges) != 0 {
		t.Fatalf("ChangeGroups=%d", len(e.groupChanges))
	}
}

// А6-4: прежний родитель для отката берётся из групп NGP, а не из устаревшего индекса.
func TestMoveFolderStaleIndexRecordsNGPParent(t *testing.T) {
	e := newStepEnv(t)
	moveGroupInNGP(t, e, stepFolder, stepFolderTarget)
	item := moveFolderItem(t, stepFolder, stepFolderGate)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	var before struct {
		ParentID *string `json:"parentId"`
	}
	if err := jsonUnmarshal(result.Item.Undo.Before, &before); err != nil {
		t.Fatal(err)
	}
	if before.ParentID == nil || *before.ParentID != stepFolderTarget {
		t.Fatalf("Undo.Before=%s, ожидали родителя %s", result.Item.Undo.Before, stepFolderTarget)
	}
}
