package opstep_test

import (
	"testing"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

func otherStepArchive(t *testing.T, e *stepEnv) index.Entry {
	t.Helper()
	page, err := e.idx.List(index.Filter{Kinds: []string{"archive.local"}}, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Entry.UID != stepArchive {
			return item.Entry
		}
	}
	t.Fatal("в наборе нет второго хранилища")
	return index.Entry{}
}

func archiveContextFor(t *testing.T, e *stepEnv, archive index.Entry) ngp.ArchiveContext {
	t.Helper()
	contexts, err := e.conn.ArchiveContexts(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range contexts {
		if item.StorageUID == archive.NGPUID {
			return item
		}
	}
	t.Fatalf("нет ArchiveContext для %s", archive.UID)
	return ngp.ArchiveContext{}
}

func TestRevertRecordPlan(t *testing.T) {
	e := newStepEnv(t)
	extra := otherStepArchive(t, e)
	item := stepItem(t, "patch", map[string]any{"properties": map[string]any{
		"preRecordSec": 7, "retentionDays": 10,
		"extraArchives": []any{map[string]any{
			"archiveId": extra.UID, "recordMode": "always", "stream": "0", "preRecordSec": 12,
		}},
	}})
	stepper := e.stepper(time.Minute)
	changed := stepper.Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	if changed.Item.State != "ok" {
		code := ""
		if changed.Item.Code != nil {
			code = *changed.Item.Code
		}
		t.Fatalf("запись: code=%s params=%v", code, changed.Item.Params)
	}
	assertStepCode(t, changed, "ok", "")
	mainArchive, err := e.idx.Get(stepArchive)
	if err != nil {
		t.Fatal(err)
	}
	main := archiveContextFor(t, e, mainArchive)
	if main.PrerecordSec != 7 || main.DayDepth != 10 {
		t.Fatalf("основной ArchiveContext: %+v", main)
	}
	if got := archiveContextFor(t, e, extra); got.PrerecordSec != 12 || !got.ConstantRecording {
		t.Fatalf("дополнительный ArchiveContext: %+v", got)
	}

	original := "op-original"
	op := stepOp(changed.Item)
	op.RevertOf = &original
	reverted := stepper.Exec(e.ctx, e.conn, op, changed.Item, oprun.Prepared{})
	if reverted.Item.State != "ok" {
		code := ""
		if reverted.Item.Code != nil {
			code = *reverted.Item.Code
		}
		t.Fatalf("откат: code=%s params=%v", code, reverted.Item.Params)
	}
	assertStepCode(t, reverted, "ok", "")
	main = archiveContextFor(t, e, mainArchive)
	if main.PrerecordSec == 7 || main.DayDepth == 10 {
		t.Fatalf("основная запись не откачена: %+v", main)
	}
	contexts, err := e.conn.ArchiveContexts(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range contexts {
		if item.StorageUID == extra.NGPUID {
			t.Fatal("дополнительная привязка осталась после отката")
		}
	}
}

func TestRecordPlanExecutesWhole(t *testing.T) {
	e := newStepEnv(t)
	extra := otherStepArchive(t, e)
	requests := []map[string]any{
		{"properties": map[string]any{"extraArchives": []any{map[string]any{"archiveId": extra.UID, "recordMode": "always", "stream": "0"}}}},
		{"properties": map[string]any{"recordMode": "replica"}},
		{"properties": map[string]any{"replicaFrom": extra.UID}},
	}
	items := make([]oprec.Item, 0, len(requests))
	for i, request := range requests {
		item := stepItem(t, "patch", request)
		item.Index = i
		items = append(items, item)
	}
	op := stepOp(items[0])
	op.Items = items
	stepper := e.stepper(time.Minute)
	for _, item := range items {
		result := stepper.Exec(e.ctx, e.conn, op, item, oprun.Prepared{})
		if result.Item.State != "ok" {
			code := ""
			if result.Item.Code != nil {
				code = *result.Item.Code
			}
			t.Fatalf("шаг %d: code=%s params=%v", item.Index, code, result.Item.Params)
		}
		assertStepCode(t, result, "ok", "")
	}
	replications, err := e.conn.Replications(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	if len(replications) != 1 || replications[0].Origin != extra.NGPUID+"/MultimediaStorage" {
		t.Fatalf("итоговые репликации: %+v", replications)
	}
	full, err := index.BuildVersioned(e.ctx, e.conn, nil, nil, e.idx)
	if err != nil {
		t.Fatal(err)
	}
	camera, err := full.Get(stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	if camera.Properties["recordMode"] != "replica" || camera.Properties["replicaFrom"] != extra.UID {
		t.Fatalf("чтение после перестроения: %#v", camera.Properties)
	}
}

// Смена основного архива камеры: канал для default_archive берётся из чтения камеры, а не выводится из точки.
func TestPatchSwitchesPrimaryArchive(t *testing.T) {
	e := newStepEnv(t)
	other := otherStepArchive(t, e)
	item := stepItem(t, "patch", map[string]any{"properties": map[string]any{
		"archiveId": other.UID, "recordMode": "always",
	}})
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if got := archiveContextFor(t, e, other); !got.IsDefault || !got.ConstantRecording {
		t.Fatalf("новый основной ArchiveContext: %+v", got)
	}
}
