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
