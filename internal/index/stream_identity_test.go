package index_test

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
)

func TestCameraAndPrimaryStreamShareAccessPoint(t *testing.T) {
	const (
		cameraAP  = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:0"
		streamUID = "hosts/node/DeviceIpint.1/VideoChannel.0/Streaming.0"
	)
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "domain"},
		Cameras: []index.Camera{{
			AccessPoint: cameraAP, DeviceID: "hosts/node/DeviceIpint.1",
			Streams: []index.Stream{{AccessPoint: cameraAP, UID: streamUID, Number: 1}},
		}},
	})
	if err != nil {
		t.Fatalf("camera and primary stream share access point: %v", err)
	}
	if _, err := idx.Get(extid.FromNGP(cameraAP)); err != nil {
		t.Fatalf("camera missing: %v", err)
	}
	if _, err := idx.Get(extid.FromNGP(streamUID)); err != nil {
		t.Fatalf("stream missing by NGP uid: %v", err)
	}
}

// Канал не прочитан (нет права, тайм-аут, камеру удалили между чтениями): UID потока нет. Uid потока
// выводится из точки доступа так же, как его строит NGP (../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:285-286, :716),
// а не равен точке доступа: у потока 0 она та же, что у камеры, и сборка падала на совпадении uid.
func TestPrimaryStreamWithoutChannelGetsDerivedUID(t *testing.T) {
	const (
		cameraAP  = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:0"
		secondAP  = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:1"
		streamUID = "hosts/node/DeviceIpint.1/VideoChannel.0/Streaming.0"
		secondUID = "hosts/node/DeviceIpint.1/VideoChannel.0/Streaming.1"
	)
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "domain"},
		Cameras: []index.Camera{{
			AccessPoint: cameraAP, DeviceID: "hosts/node/DeviceIpint.1",
			Streams: []index.Stream{{AccessPoint: cameraAP, Number: 1}, {AccessPoint: secondAP, Number: 2}},
		}},
	})
	if err != nil {
		t.Fatalf("поток 0 без канала: %v", err)
	}
	for _, uid := range []string{streamUID, secondUID} {
		if _, err := idx.Get(extid.FromNGP(uid)); err != nil {
			t.Fatalf("поток %s: %v", uid, err)
		}
	}
}

// И2-2: у камеры и главного потока одна точка доступа. ByNGP по ней — всегда камера,
// ByComponent — всегда поток, StreamByAP — поток; ни сборка (обход карты), ни правка
// статуса (patchBuilder) не должны менять, какая запись отвечает на ключ.
func TestSharedAccessPointLookupsAreStable(t *testing.T) {
	const (
		cameraAP  = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:0"
		secondAP  = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:1"
		streamUID = "hosts/node/DeviceIpint.1/VideoChannel.0/Streaming.0"
		secondUID = "hosts/node/DeviceIpint.1/VideoChannel.0/Streaming.1"
	)
	check := func(t *testing.T, idx *index.Index, stage string) {
		t.Helper()
		if entry, ok := idx.ByNGP(cameraAP); !ok || entry.Kind != "camera" {
			t.Fatalf("%s: ByNGP(точка камеры) = %q, %v; ждали камеру", stage, entry.Kind, ok)
		}
		if entry, ok := idx.ByComponent(cameraAP); !ok || entry.Kind != "stream" || entry.UID != extid.FromNGP(streamUID) {
			t.Fatalf("%s: ByComponent(точка камеры) = %q %q, %v; ждали главный поток", stage, entry.Kind, entry.UID, ok)
		}
		if entry, ok := idx.StreamByAP(cameraAP); !ok || entry.UID != extid.FromNGP(streamUID) {
			t.Fatalf("%s: StreamByAP(точка камеры) = %q, %v", stage, entry.UID, ok)
		}
		if entry, ok := idx.ByComponent(secondAP); !ok || entry.UID != extid.FromNGP(secondUID) {
			t.Fatalf("%s: ByComponent(второй поток) = %q, %v", stage, entry.UID, ok)
		}
	}
	for n := 0; n < 30; n++ {
		idx, err := index.Build(index.Snapshot{
			Domain: index.Domain{UID: "domain"},
			Cameras: []index.Camera{{
				AccessPoint: cameraAP, DeviceID: "hosts/node/DeviceIpint.1",
				Streams: []index.Stream{
					{AccessPoint: cameraAP, UID: streamUID, Number: 1},
					{AccessPoint: secondAP, UID: secondUID, Number: 2},
				},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		check(t, idx, "сборка")
		// Правка статуса заменяет записи через patchBuilder: сначала поток, затем камера, и наоборот.
		stream, _ := idx.StreamByAP(cameraAP)
		camera, _ := idx.ByNGP(cameraAP)
		patched, _ := idx.ApplyStatus([]index.StatusUpdate{{UID: stream.UID, Status: index.Status{Link: "online"}}})
		check(t, patched, "статус потока")
		patched, _ = patched.ApplyStatus([]index.StatusUpdate{{UID: camera.UID, Status: index.Status{Link: "offline"}}})
		check(t, patched, "статус камеры")
	}
}
