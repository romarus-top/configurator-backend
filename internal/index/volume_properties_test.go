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
	if volume.Properties["volume_id"] != "60000020-0000-4000-8000-000000000000" {
		t.Fatalf("volume_id = %v", volume.Properties["volume_id"])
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
