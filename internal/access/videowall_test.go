package access_test

import (
	"context"
	"slices"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// ПС-3: NGP разбирает id объекта как CObjectName (../ngp.axxon/BL/NativeBL/SecurityService.cpp:1540-1543),
// и «hosts/Node1» без объекта даёт «Can not parse name». Видеостена узла — координатор
// hosts/<узел>/VideowallCoordinator.0/Coordinator (../ngp.axxon/BL/NativeBL/VideowallService.cpp:27-30).
// Свободный узел (не в домене) права домена не отдаёт: стенд отвечает UNAUTHORIZED.
func TestRoleObjectsVideowallUsesCoordinatorAndSkipsFreeNode(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "10000000-0000-4000-8000-000000000000", Name: "Домен"},
		Nodes: []index.Node{
			{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true},
			{UID: "hosts/Node3", ID: "Node3", Name: "Node3", Allocated: false},
		},
		Devices: []index.Device{{UID: "hosts/Node1/DeviceIpint.1", NodeUID: "hosts/Node1"}},
		Cameras: []index.Camera{{AccessPoint: cameraID, DeviceID: "hosts/Node1/DeviceIpint.1", Name: "Камера", Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	const coordinator = "hosts/Node1/VideowallCoordinator.0/Coordinator"
	f := newFake()
	f.objects[roleID] = ngp.ObjectsPermissions{
		CameraAccess:    map[string]ngp.CameraAccess{cameraID: ngp.CameraOnlyArchive},
		VideowallAccess: map[string]ngp.VideowallAccess{coordinator: ngp.VideowallFull},
	}
	page, err := f.service().RoleObjects(context.Background(), ngp.Session{}, roleID, idx, access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.objectReqs["Node3"]; ok {
		t.Fatalf("права запрошены у свободного узла Node3: %+v", f.objectReqs)
	}
	if got := f.objectReqs["Node1"].VideowallIDs; !slices.Equal(got, []string{coordinator}) {
		t.Fatalf("VideowallIDs = %v, нужен координатор %s", got, coordinator)
	}
	server, ok := idx.ByNGP("hosts/Node1")
	if !ok {
		t.Fatal("в индексе нет сервера Node1")
	}
	want := "vw:" + server.UID
	found := false
	for _, item := range page.Items {
		if item.ObjectID == want {
			found = item.Levels["vw"] == "FULL"
		}
	}
	if !found {
		t.Fatalf("нет %s с vw=FULL: %+v (uid по extid: %s)", want, page.Items, extid.FromNGP("hosts/Node1"))
	}
}
