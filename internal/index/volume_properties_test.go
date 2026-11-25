package index_test

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestVolumePropertiesIncludeDiskAndMode(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	volume, err := idx.Get(extid.FromNGP("60000020-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	if volume.Properties["disk"] != "D:" || volume.Properties["mode"] != "part" {
		t.Fatalf("volume disk/mode = %v/%v, want D:/part", volume.Properties["disk"], volume.Properties["mode"])
	}
	// У block-тома NGP volume_id — путь (stand_t1_volumes.out.txt:41-43).
	if volume.Properties["volume_id"] != "D:" {
		t.Fatalf("volume_id = %v", volume.Properties["volume_id"])
	}
	// Object-том в папке: disk — корень, путь — dir (В-mode).
	object, err := idx.Get(extid.FromNGP("60000001-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	if object.Properties["disk"] != "D:" || object.Properties["mode"] != "dir" || object.Properties["dir"] == nil {
		t.Fatalf("object volume = %v", object.Properties)
	}
	server, err := idx.Get(extid.FromNGP("20000005-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	disks := index.DisksOf(server)
	if len(disks) != 5 || disks[1] != (index.Disk{Path: "D:", Type: index.DiskBlockDevice, SizeBytes: 4398046511104}) {
		t.Fatalf("disks = %+v", disks)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"volume"}}, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Entry.Properties == nil {
			t.Fatalf("volume %s has nil Properties map", item.Entry.UID)
		}
	}
}

func TestVolumePropertiesNonNilWithoutSourceProperties(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "domain"},
		Volumes: []index.Volume{{UID: "volume-without-properties", StorageUID: "missing-storage"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	volume, err := idx.Get(extid.FromNGP("volume-without-properties"))
	if err != nil {
		t.Fatal(err)
	}
	if volume.Properties == nil {
		t.Fatal("volume Properties map is nil without source properties")
	}
}

// Узел домена в корне NGP — hosts/<имя> (../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233),
// как и в EnumerateNodes: состояние узла доходит до status.link, а внешний uid сервера набора
// (имя — канонический UUID) остаётся прежним.
func TestFixtureServerOnlineKeepsUID(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	const serverUID = "20000001-0000-4000-8000-000000000000"
	entry, err := idx.Get(serverUID)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Status.Link != "online" || entry.NGPUID != "hosts/"+serverUID {
		t.Fatalf("сервер набора: link=%q ngp=%q, ожидали online и hosts/%s", entry.Status.Link, entry.NGPUID, serverUID)
	}
}

// Т1и-2: object-том SMB — disk как сетевой путь, наличие пароля из connection_params — в secrets.
func TestNetworkObjectVolumeDiskAndSecret(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	volume, err := idx.Get(extid.FromNGP("60000022-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	if volume.Properties["disk"] != `\\nas01\vms` || volume.Properties["mode"] != nil {
		t.Fatalf("disk/mode = %v/%v", volume.Properties["disk"], volume.Properties["mode"])
	}
	if !volume.Secrets["password"] {
		t.Fatalf("secrets = %v, ждали password", volume.Secrets)
	}
	if _, leaked := volume.Properties["connection_params"].(map[string]any)["password"]; leaked {
		t.Fatal("пароль попал в свойства индекса")
	}
	// ADR-018, правка Т1и: user тома NGP отдаёт открытой строкой — это login тома NAS.
	if volume.Properties["login"] != "fake-user" {
		t.Fatalf("login = %v, ждали fake-user", volume.Properties["login"])
	}
	block, err := idx.Get(extid.FromNGP("60000026-0000-4000-8000-000000000000"))
	if err != nil {
		t.Fatal(err)
	}
	if block.Properties["login"] != "fake-user" || !block.Secrets["password"] {
		t.Fatalf("block NAS: login=%v secrets=%v", block.Properties["login"], block.Secrets)
	}
}
