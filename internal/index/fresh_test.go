package index_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// Свежее чтение камер для записи (W1) собирает ту же запись и те же хэши групп, что индекс:
// иначе писатель на шаге 2 поднимал бы n без изменения (ADR-008, шаг 2).
func TestLoadCamerasMatchesIndex(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	idx := buildFrom(t, ctx, conn)
	cameras := byKind(t, idx, "camera")
	uids := make([]string, 0, len(cameras))
	for _, c := range cameras {
		uids = append(uids, c.UID)
	}
	fresh, err := index.LoadCameras(ctx, conn, idx, uids)
	if err != nil {
		t.Fatal(err)
	}
	want, err := idx.HashGroups(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cameras {
		f, ok := fresh[c.UID]
		if !ok {
			t.Fatalf("%s: свежей камеры нет", c.UID)
		}
		got := f.Entry
		got.Version, c.Version = "", ""
		got.Status, c.Status = index.Status{}, index.Status{}
		if !reflect.DeepEqual(got, c) {
			t.Errorf("%s: свежая запись\n%+v\nиндекс\n%+v", c.UID, got, c)
		}
		h, err := f.Hashes(nil)
		if err != nil {
			t.Fatal(err)
		}
		w := want[c.UID]
		if h.Core != w.Core || h.Device != w.Device || h.Channel != w.Channel || h.Archive != "" {
			t.Errorf("%s: хэши %+v, индекс %+v (archive свежего чтения должен быть пуст)", c.UID, h, w)
		}
		if f.DeviceUID == "" || f.ChannelUID == "" || f.Access != ngp.CameraAccessFull {
			t.Errorf("%s: device %q channel %q access %d", c.UID, f.DeviceUID, f.ChannelUID, f.Access)
		}
		devCams := idx.DeviceCameras(c.UID)
		if len(devCams) == 0 {
			t.Errorf("%s: нет камер устройства", c.UID)
		}
	}
	if _, err := index.LoadCameras(ctx, conn, idx, []string{"нет-такой"}); !errors.Is(err, index.ErrNotFound) {
		t.Fatalf("неизвестная камера: %v, ожидали ErrNotFound", err)
	}
}

// Захват по устройству (ADR-008, шаг 5) берётся на все камеры одного DeviceIpint.
func TestDeviceCameras(t *testing.T) {
	snapshot := index.Snapshot{
		Domain:  index.Domain{UID: "domain", Name: "Домен"},
		Nodes:   []index.Node{{UID: "node", Name: "Сервер", Allocated: true}},
		Devices: []index.Device{{UID: "hosts/node/DeviceIpint.1", NodeUID: "node"}, {UID: "hosts/node/DeviceIpint.2", NodeUID: "node"}},
		Cameras: []index.Camera{
			{AccessPoint: "cam-a", DeviceID: "hosts/node/DeviceIpint.1", Name: "A"},
			{AccessPoint: "cam-b", DeviceID: "hosts/node/DeviceIpint.1", Name: "B"},
			{AccessPoint: "cam-c", DeviceID: "hosts/node/DeviceIpint.2", Name: "C"},
		},
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := idx.ByNGP("cam-a")
	b, _ := idx.ByNGP("cam-b")
	c, _ := idx.ByNGP("cam-c")
	want := []string{a.UID, b.UID}
	if a.UID > b.UID {
		want = []string{b.UID, a.UID}
	}
	if got := idx.DeviceCameras(b.UID); !reflect.DeepEqual(got, want) {
		t.Fatalf("камеры устройства: %v, ожидали %v", got, want)
	}
	if got := idx.DeviceCameras(c.UID); !reflect.DeepEqual(got, []string{c.UID}) {
		t.Fatalf("одиночная камера: %v", got)
	}
	if got := idx.DeviceCameras("нет"); got != nil {
		t.Fatalf("неизвестная камера: %v", got)
	}
}
