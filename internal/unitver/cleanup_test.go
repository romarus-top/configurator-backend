package unitver_test

import (
	"reflect"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/unitver"
)

func TestDeletedDetectorRemovedFromRecordProps(t *testing.T) {
	owner := "op/delete"
	deleted := []string{"camera-root", "detector-gone", "stream-gone"}
	recs := map[string]unitver.Record{
		"camera-root":   {V: unitver.FormatV, Epoch: "aaaaaaa1", N: 4, Revision: "r1", Pending: &unitver.Pending{Owner: owner}},
		"detector-gone": {V: unitver.FormatV, Epoch: "aaaaaaa2", N: 2, Revision: "r2", Pending: &unitver.Pending{Owner: owner}},
		"stream-gone":   {V: unitver.FormatV, Epoch: "aaaaaaa3", N: 1, Revision: "r3", Pending: &unitver.Pending{Owner: owner}},
		"camera-other": {V: unitver.FormatV, Epoch: "aaaaaaa4", N: 7, Revision: "r4", Props: map[string]any{
			"recordDetectorIds": []any{"detector-kept", "detector-gone"},
		}},
		"camera-untouched": {V: unitver.FormatV, Epoch: "aaaaaaa5", N: 3, Revision: "r5", Props: map[string]any{
			"recordDetectorIds": []any{"detector-kept"},
		}},
	}

	cleanup, err := unitver.New(unitver.Options{}).PrepareCleanup(recs, deleted, owner)
	if err != nil {
		t.Fatal(err)
	}
	wantRemove := []string{"units/camera-root", "units/detector-gone", "units/stream-gone"}
	if !reflect.DeepEqual(cleanup.Remove, wantRemove) {
		t.Fatalf("Remove = %v, ожидали %v", cleanup.Remove, wantRemove)
	}
	if len(cleanup.Set) != 1 || cleanup.Set[0].Key != "units/camera-other" || cleanup.Set[0].Revision != "r4" {
		t.Fatalf("Set = %+v, ожидали один CAS camera-other", cleanup.Set)
	}
	changed := cleanup.Records["camera-other"]
	if changed.N != 8 || changed.Epoch != "aaaaaaa4" || changed.Writer != owner {
		t.Fatalf("запись другой камеры = %+v, ожидали n+1 и writer", changed)
	}
	if want := []any{"detector-kept"}; !reflect.DeepEqual(changed.Props["recordDetectorIds"], want) {
		t.Fatalf("recordDetectorIds = %#v, ожидали %#v", changed.Props["recordDetectorIds"], want)
	}
	if _, exists := cleanup.Records["camera-untouched"]; exists {
		t.Fatal("неизменённая камера попала в итог чистки")
	}
}

func TestPrepareCleanupWithoutAffectedCameraReturnsOnlyRemovals(t *testing.T) {
	recs := map[string]unitver.Record{
		"detector": {V: unitver.FormatV, Epoch: "aaaaaaa1", N: 1, Revision: "r1"},
		"camera": {V: unitver.FormatV, Epoch: "aaaaaaa2", N: 2, Revision: "r2", Props: map[string]any{
			"recordDetectorIds": []any{"other"},
		}},
	}
	cleanup, err := unitver.New(unitver.Options{}).PrepareCleanup(recs, []string{"detector"}, "op/delete")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cleanup.Remove, []string{"units/detector"}) || len(cleanup.Set) != 0 || len(cleanup.Records) != 0 {
		t.Fatalf("cleanup = %+v, ожидали только удаление записи детектора", cleanup)
	}
}
