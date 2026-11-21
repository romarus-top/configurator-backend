package index_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type batchingLoadSource struct {
	*fakeLoadSource
}

func (s *batchingLoadSource) ListUnitsByAccessPointsStream(_ context.Context, accessPoints []string, mask int32) ([]ngp.Unit, []string, []string, error) {
	s.calls = append(s.calls, "access")
	s.accessPoints = append(s.accessPoints, append([]string(nil), accessPoints...))
	s.accessMasks = append(s.accessMasks, mask)
	units := make([]ngp.Unit, 0, len(accessPoints))
	for _, accessPoint := range accessPoints {
		units = append(units, ngp.Unit{UID: accessPoint + "/channel", AccessPoint: accessPoint, Type: "VideoChannel"})
	}
	return units, nil, nil, nil
}

func TestLoadSplitsDevicesIntoBatchesOf2000(t *testing.T) {
	source := newFakeLoadSource()
	nodeChildren := source.unitResponses[1][0].Children
	source.unitResponses[1][0].Children = nodeChildren[:0]
	for i := 0; i < 5001; i++ {
		source.unitResponses[1][0].Children = append(source.unitResponses[1][0].Children,
			ngp.Unit{Type: "DeviceIpint", UID: fmt.Sprintf("device-%04d", i)})
	}

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.deviceUIDs) != 3 {
		t.Fatalf("запросов устройств = %d, ожидали 3", len(source.deviceUIDs))
	}
	for i, want := range []int{2000, 2000, 1001} {
		if len(source.deviceUIDs[i]) != want {
			t.Errorf("пачка устройств %d содержит %d uid, ожидали %d", i, len(source.deviceUIDs[i]), want)
		}
	}
	if len(snapshot.Devices) != 5001 {
		t.Errorf("устройств = %d, ожидали 5001", len(snapshot.Devices))
	}
}

func TestLoadSplitsAccessPointsIntoBatchesOf2000(t *testing.T) {
	source := &batchingLoadSource{fakeLoadSource: newFakeLoadSource()}
	source.cameras = make([]ngp.Camera, 5001)
	for i := range source.cameras {
		source.cameras[i] = ngp.Camera{
			AccessPoint: fmt.Sprintf("camera-%04d", i), DeviceID: "device", DisplayName: "Камера", Enabled: true,
		}
	}
	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(source.accessPoints) != 3 {
		t.Fatalf("запросов = %d, ожидали 3: %v", len(source.accessPoints), source.accessPoints)
	}
	for i, want := range []int{2000, 2000, 1001} {
		if len(source.accessPoints[i]) != want {
			t.Errorf("пачка %d содержит %d точек, ожидали %d", i, len(source.accessPoints[i]), want)
		}
	}
	loaded := 0
	for _, camera := range snapshot.Cameras {
		if camera.ChannelLoaded {
			loaded++
		}
	}
	if loaded != 5001 {
		t.Errorf("загружено каналов = %d, ожидали 5001", loaded)
	}
}
