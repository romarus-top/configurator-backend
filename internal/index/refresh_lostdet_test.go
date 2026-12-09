package index_test

import (
	"reflect"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

// К2 (заметка контракт-пин-c7fa9de-fail, Р6, С8, С10): детектор удалён мимо бакенда. Точечное
// перечитывание камер, что писали по нему, убирает его из recordDetectorIds с ростом их версии —
// как полная сборка (withoutLostDetectors, В-48) и как эталон ../consolem/api/server.js:1388-1390.
func TestRefreshDropsLostDetectorFromOtherCamera(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	versions := unitver.New(unitver.Options{})
	idx := buildRefreshBase(t, ctx, conn, versions)
	detector := byKind(t, idx, "det")[0]
	other := ""
	for _, camera := range byKind(t, idx, "camera") {
		if camera.UID != detector.ParentID {
			other = camera.UID
			break
		}
	}
	if other == "" {
		t.Fatal("в наборе одна камера")
	}
	keep := byKind(t, idx, "det")[1].UID
	held, conflict, err := versions.Acquire(ctx, conn, mustReadKeys(t, ctx, versions, conn, other), []string{other}, "w/1")
	if err != nil || conflict {
		t.Fatalf("захват записи камеры: conflict=%v err=%v", conflict, err)
	}
	props := map[string]any{"recordDetectorIds": []string{keep, detector.UID}}
	hashes, err := idx.HashGroups(map[string]map[string]any{other: props})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := versions.Finish(ctx, conn, held, "w/1", map[string]unitver.Update{other: {
		Hashes: hashes[other], Props: props, SetProps: true, Bump: true,
	}}); err != nil {
		t.Fatal(err)
	}
	idx, err = index.BuildVersioned(ctx, conn, conn, versions, idx)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := idx.Get(other)
	_, oldN, _ := unitver.ParseVersion(before.Version)

	result, err := conn.Remove(ctx, []ngp.UnitRemove{{UID: detector.NGPUID, Type: "AVDetector"}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("Remove detector: %+v, %v", result, err)
	}
	if got := idx.CamerasRecording(detector.UID); !reflect.DeepEqual(got, []string{other}) {
		t.Fatalf("камеры, что пишут по детектору: %v, ожидали [%s]", got, other)
	}
	req := index.RefreshRequest{Cameras: append([]string{detector.ParentID}, idx.CamerasRecording(detector.UID)...)}
	camera, _ := idx.Get(detector.ParentID)
	for _, archiveUID := range camera.Archives {
		archive, _ := idx.Get(archiveUID)
		req.Storages = append(req.Storages, index.RefreshStorage{UID: archive.NGPUID})
	}
	patched := checkRefreshAgainstRebuild(t, ctx, conn, versions, idx, req)
	after, _ := patched.Get(other)
	if !reflect.DeepEqual(after.Properties["recordDetectorIds"], []any{keep}) {
		t.Fatalf("recordDetectorIds после пропажи: %#v", after.Properties["recordDetectorIds"])
	}
	if _, n, _ := unitver.ParseVersion(after.Version); n != oldN+1 {
		t.Fatalf("версия камеры: %q → %q", before.Version, after.Version)
	}
	stored := mustReadKeys(t, ctx, versions, conn, other)[other]
	if !reflect.DeepEqual(stored.Props["recordDetectorIds"], []any{keep}) {
		t.Fatalf("props в SharedKV: %#v", stored.Props["recordDetectorIds"])
	}
}
