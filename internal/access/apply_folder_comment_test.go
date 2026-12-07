package access_test

import (
	"context"
	"encoding/json"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

func folderTestIndex(t *testing.T, folderIDs ...string) *index.Index {
	t.Helper()
	groups := make([]index.Group, 0, len(folderIDs))
	for _, id := range folderIDs {
		groups = append(groups, index.Group{UID: id, Name: id, ParentID: "10000000-0000-4000-8000-000000000000"})
	}
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "10000000-0000-4000-8000-000000000000", Name: "Домен"},
		Nodes:  []index.Node{{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true}},
		Groups: groups,
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func applyRoleFromSnapshot(t *testing.T, snapshot access.Snapshot, id string, edit func(map[string]any)) access.Change {
	t.Helper()
	for _, role := range snapshot.Roles {
		if role.ID != id {
			continue
		}
		raw, err := json.Marshal(role)
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		edit(doc)
		return access.Change{Kind: "role", ID: id, Op: "set", Value: rawJSON(t, doc)}
	}
	t.Fatalf("роль %s не найдена", id)
	return access.Change{}
}

func TestApplyCommentKeepsFoldersAndDoesNotWritePermissions(t *testing.T) {
	f, s, _, _ := applyFixture(t)
	f.groups[roleID] = map[string]ngp.GroupPermissions{
		"40000003-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraFull, MicrophoneAccess: ngp.MicrophoneMonitoring},
		"40000020-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraArchive},
		"40000028-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraArchive},
	}
	idx := folderTestIndex(t, "40000003-0000-4000-8000-000000000000", "40000020-0000-4000-8000-000000000000", "40000028-0000-4000-8000-000000000000")
	snapshot, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	f.resetWrites()
	change := applyRoleFromSnapshot(t, snapshot, roleID, func(doc map[string]any) { doc["comment"] = "только комментарий" })
	result, err := s.Apply(context.Background(), applySession(), applyBody(snapshot.Version, change), idx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("группы после комментария: %#v", f.groups)
	if calls := applyCalls(f); len(calls) != 1 || calls[0] != "change:addAssign=0" {
		t.Fatalf("комментарий вызвал запись прав: %v", calls)
	}
	for _, role := range result.Access.Roles {
		if role.ID == roleID && len(role.FolderAccess) != 3 {
			t.Fatalf("папки после комментария: %+v", role.FolderAccess)
		}
	}
}

func TestApplyFolderChangeWritesWholeGroupRow(t *testing.T) {
	f, s, _, _ := applyFixture(t)
	f.groups[roleID] = map[string]ngp.GroupPermissions{
		"40000003-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraFull, MicrophoneAccess: ngp.MicrophoneMonitoring},
		"40000020-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraArchive},
		"40000028-0000-4000-8000-000000000000": {CameraAccess: ngp.CameraArchive},
	}
	idx := folderTestIndex(t, "40000003-0000-4000-8000-000000000000", "40000020-0000-4000-8000-000000000000", "40000028-0000-4000-8000-000000000000")
	snapshot, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	f.resetWrites()
	change := applyRoleFromSnapshot(t, snapshot, roleID, func(doc map[string]any) {
		doc["folderAccess"].(map[string]any)["40000003-0000-4000-8000-000000000000"].(map[string]any)["cam"] = "MON"
	})
	result, err := s.Apply(context.Background(), applySession(), applyBody(snapshot.Version, change), idx)
	if err != nil {
		t.Fatal(err)
	}
	if calls := applyCalls(f); len(calls) != 2 || calls[0] != "change:addAssign=0" || calls[1] != "groups" {
		t.Fatalf("ожидали один SetGroupsPermissions: %v", calls)
	}
	row := f.groups[roleID]["40000003-0000-4000-8000-000000000000"]
	if row.CameraAccess != ngp.CameraMonitoring || row.MicrophoneAccess != ngp.MicrophoneMonitoring {
		t.Fatalf("строка папки потеряла mic: %+v", row)
	}
	for _, role := range result.Access.Roles {
		if role.ID == roleID && len(role.FolderAccess) != 3 {
			t.Fatalf("папки после смены cam: %+v", role.FolderAccess)
		}
	}
}
