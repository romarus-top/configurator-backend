package index_test

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Б1-1 (решение владельца 2026-11-30): identifier камеры многоканального устройства — ListCameras.display_id
// вида <устройство>.<канал>, а не сырое display_id канала (у регистратора это номер канала 0, 1 …,
// ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:636-658; стенд — docs/dev-notes/работа/stand_z2_multi.out.txt:9-17).
// Свежее чтение одной камеры и обновление по одной камере видят только её, но номер не должен меняться.
func TestMultiChannelCameraIdentifier(t *testing.T) {
	conn, _, ctx := startLoadFake(t, []byte(`{"stand":{"multiChannel":true}}`), fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	var device string
	for uid, d := range idx.Devices() {
		if len(d.Cameras) == 2 {
			device = uid
			break
		}
	}
	if device == "" {
		t.Fatal("в наборе нет устройства с двумя камерами")
	}
	seen := map[string]bool{}
	for _, uid := range idx.Devices()[device].Cameras {
		entry, err := idx.Get(uid)
		if err != nil {
			t.Fatal(err)
		}
		listed, _, _, err := conn.BatchGetCameras(ctx, []string{entry.NGPUID})
		if err != nil || len(listed) != 1 {
			t.Fatalf("BatchGetCameras %s: %v, %v", entry.NGPUID, listed, err)
		}
		id, _ := entry.Properties["identifier"].(string)
		want := listed[0].DisplayID
		if id == "" || id != want {
			t.Fatalf("%s: identifier %q, ждали ListCameras.display_id %q", uid, id, want)
		}
		if seen[id] {
			t.Fatalf("две камеры регистратора с identifier %q", id)
		}
		seen[id] = true

		fresh, err := index.LoadCameras(ctx, conn, idx, []string{uid})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := fresh[uid].Entry.Properties["identifier"].(string); got != want {
			t.Errorf("%s: свежее чтение одной камеры — identifier %q, ждали %q", uid, got, want)
		}
		read, err := index.ReadRefresh(ctx, conn, nil, nil, idx, index.RefreshRequest{Cameras: []string{uid}})
		if err != nil {
			t.Fatal(err)
		}
		patched, changes, err := idx.PatchRefresh(read)
		if err != nil {
			t.Fatal(err)
		}
		if len(changes) != 0 {
			t.Errorf("%s: обновление без правки дало изменения %+v", uid, changes)
		}
		if refreshed, err := patched.Get(uid); err != nil {
			t.Fatal(err)
		} else if got, _ := refreshed.Properties["identifier"].(string); got != want {
			t.Errorf("%s: обновление одной камеры — identifier %q, ждали %q", uid, got, want)
		}
	}
}
