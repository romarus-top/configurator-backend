package unitpatch_test

import (
	"encoding/json"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitpatch"
)

type recordUnits map[string]index.Entry

func (u recordUnits) Exists(uid string, _ unitpatch.Ref) bool {
	_, ok := u[uid]
	return ok
}

func (u recordUnits) Unit(uid string) (index.Entry, bool) {
	entry, ok := u[uid]
	return entry, ok
}

func recordFixture() (index.Entry, recordUnits) {
	units := recordUnits{
		"50000001-0000-4000-8000-000000000001": {UID: "50000001-0000-4000-8000-000000000001", Kind: "archive.local"},
		"50000001-0000-4000-8000-000000000002": {UID: "50000001-0000-4000-8000-000000000002", Kind: "archive.local"},
		"50000001-0000-4000-8000-000000000003": {UID: "50000001-0000-4000-8000-000000000003", Kind: "backup"},
	}
	camera := index.Entry{UID: "camera", Kind: "camera", Properties: map[string]any{
		"archiveId": "50000001-0000-4000-8000-000000000001", "recordMode": "always", "stream": "main",
		"extraArchives": []index.ExtraArchive{{
			ArchiveID: "50000001-0000-4000-8000-000000000002", RecordMode: "always", Stream: "main",
			Server: map[string]any{"depthDays": 12.5},
		}},
	}}
	return camera, units
}

func recordPatch(t *testing.T, current index.Entry, units recordUnits, properties map[string]any) (index.Entry, *unitpatch.Patch, *problem.Problem) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"properties": properties})
	if err != nil {
		t.Fatal(err)
	}
	kind, _ := kinds.Default().Kind("camera")
	patch, validation := unitpatch.Validate(kind, kinds.Writable("camera"), nil, current.Properties, raw, units)
	if validation != nil {
		return index.Entry{}, nil, validation
	}
	merged, _ := unitpatch.Merge(current, patch)
	return merged, &patch, unitpatch.ValidateRecording(merged, units)
}

func TestBackupOnlyAsExtra(t *testing.T) {
	camera, units := recordFixture()
	if _, _, validation := recordPatch(t, camera, units, map[string]any{"recordMode": "backup"}); validation == nil || validation.Code != "NOT_SUPPORTED" || validation.Field != "/properties/recordMode" {
		t.Fatalf("backup основной записи: %+v", validation)
	}

	_, _, validation := recordPatch(t, camera, units, map[string]any{
		"extraArchives": []any{map[string]any{"archiveId": "50000001-0000-4000-8000-000000000003", "recordMode": "backup", "stream": "main"}},
	})
	if validation != nil {
		t.Fatalf("backup дополнительной записи: %+v", validation)
	}
}

func TestReplicaFromEmbeddedMainStreamOnly(t *testing.T) {
	camera, units := recordFixture()
	_, _, validation := recordPatch(t, camera, units, map[string]any{"recordMode": "replica", "replicaFrom": nil, "stream": "sub"})
	if validation == nil || validation.Code != "NOT_SUPPORTED" || validation.Field != "/properties/stream" {
		t.Fatalf("sub со встроенного: %+v", validation)
	}

	_, _, validation = recordPatch(t, camera, units, map[string]any{"recordMode": "replica", "replicaFrom": nil, "stream": "main"})
	if validation != nil {
		t.Fatalf("main со встроенного: %+v", validation)
	}
}

func TestDepthDaysIgnoredFromClient(t *testing.T) {
	camera, units := recordFixture()
	merged, _, validation := recordPatch(t, camera, units, map[string]any{
		"decimation": "keyframes",
		"extraArchives": []any{map[string]any{
			"archiveId": "50000001-0000-4000-8000-000000000002", "recordMode": "always", "stream": "main", "depthDays": 999,
		}},
	})
	if validation != nil {
		t.Fatalf("правка decimation/depthDays: %+v", validation)
	}
	rows := index.ExtraArchivesOf(merged)
	if len(rows) != 1 {
		t.Fatalf("extraArchives = %#v", index.ExtraArchivesOf(merged))
	}
	if got := rows[0].Server["depthDays"]; got != 12.5 {
		t.Fatalf("depthDays = %#v, ожидали прежние 12.5", got)
	}
	if merged.Properties["decimation"] != "keyframes" {
		t.Fatalf("decimation = %#v", merged.Properties["decimation"])
	}
}
