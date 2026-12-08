package rules

import (
	"testing"

	"configurator-backend/internal/index"
	"configurator-backend/internal/rulecomp"
)

func TestIndexAdapter(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain:    index.Domain{UID: "10000001-0000-4000-8000-000000000001"},
		Nodes:     []index.Node{{UID: "hosts/Node1", Name: "Node1", ID: "Node1", Allocated: true}},
		Devices:   []index.Device{{UID: "hosts/Node1/DeviceIpint.1", NodeUID: "hosts/Node1"}},
		Cameras:   []index.Camera{{AccessPoint: "30000001-0000-4000-8000-000000000001", DeviceID: "hosts/Node1/DeviceIpint.1", TelemetryAccessPoint: "telemetry/camera"}},
		Detectors: []index.Detector{{UID: "40000001-0000-4000-8000-000000000001", AccessPoint: "detectors/one", CameraAP: "30000001-0000-4000-8000-000000000001", Kind: "motion"}},
		Groups:    []index.Group{{UID: "50000001-0000-4000-8000-000000000001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var adapter rulecomp.Index = NewIndexAdapter(idx)
	camera, ok := adapter.Object("30000001-0000-4000-8000-000000000001")
	if !ok || camera.AccessPoint != "30000001-0000-4000-8000-000000000001" || camera.DeviceAccessPoint != "hosts/Node1/DeviceIpint.1" || camera.TelemetryAccessPoint != "telemetry/camera" {
		t.Fatalf("camera=%+v ok=%v", camera, ok)
	}
	detectors := adapter.Detectors("30000001-0000-4000-8000-000000000001")
	if len(detectors) != 1 || detectors[0].AccessPoint != "detectors/one" || detectors[0].Type != "motion" {
		t.Fatalf("detectors=%+v", detectors)
	}
}
