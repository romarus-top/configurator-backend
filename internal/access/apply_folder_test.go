package access_test

import (
	"context"
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

func TestApplyFolderDeleteUsesInherited(t *testing.T) {
	const folderID = "40000001-0000-4000-8000-000000000000"
	f, s, version, _ := applyFixture(t)
	f.groups[roleID] = map[string]ngp.GroupPermissions{folderID: {CameraAccess: ngp.CameraFull}}
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "10000000-0000-4000-8000-000000000000", Name: "Домен"},
		Nodes:  []index.Node{{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true}},
		Groups: []index.Group{{UID: folderID, Name: "Папка", ParentID: "10000000-0000-4000-8000-000000000000"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	version = snapshot.Version
	f.resetWrites()
	result, err := s.Apply(context.Background(), applySession(), applyBody(version, changedRole(t, roleID, func(doc map[string]any) {
		doc["folderAccess"] = map[string]map[string]string{}
	})), idx)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range result.Access.Roles {
		if role.ID == roleID && len(role.FolderAccess) != 0 {
			t.Fatalf("пустое исключение папки осталось: %+v", role.FolderAccess)
		}
	}
}
