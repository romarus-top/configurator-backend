package ngp_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestCameraStreamsFromListCameras(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	cameras, err := c.ListCameras(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	streams, detectors, ptz := 0, 0, 0
	groups := map[string]int{}
	for _, camera := range cameras {
		streams += len(camera.Streams)
		detectors += len(camera.Detectors)
		if camera.Telemetry {
			ptz++
		}
		for _, stream := range camera.Streams {
			if stream.AccessPoint == "" {
				t.Errorf("у потока камеры %s нет точки доступа", camera.AccessPoint)
			}
		}
		for _, detector := range camera.Detectors {
			if detector.AccessPoint == "" {
				t.Errorf("у детектора камеры %s нет точки доступа", camera.AccessPoint)
			}
			for _, group := range detector.Groups {
				groups[group]++
			}
		}
	}
	// Числа набора one-domain: docs/dev-notes/kimi-журнал.md, запись p02-f1.
	if streams != 156 || detectors != 14 || ptz != 2 {
		t.Errorf("потоков %d, детекторов %d, PTZ %d; ожидали 156, 14, 2", streams, detectors, ptz)
	}
	if groups["DG_MOTION_DETECTOR"] != 3 {
		t.Errorf("группы детекторов: %v, ожидали 3 DG_MOTION_DETECTOR", groups)
	}
}

func TestListUnitsByAccessPointsStreams(t *testing.T) {
	c, s, ctx := startAdapterFake(t, nil, fakengp.Options{})

	cameras, err := c.ListCameras(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	var camera ngp.Camera
	for _, item := range cameras {
		if len(item.Streams) > 0 {
			camera = item
			break
		}
	}
	if camera.AccessPoint == "" {
		t.Fatal("нет камеры с потоками")
	}
	before := s.Calls()["/axxonsoft.bl.config.ConfigurationService/ListUnitsByAccessPointsStream"]
	units, notFound, unreachable, err := c.ListUnitsByAccessPointsStream(ctx, []string{camera.AccessPoint, "no/such/ap"}, 0x5)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Calls()["/axxonsoft.bl.config.ConfigurationService/ListUnitsByAccessPointsStream"] - before; got != 1 {
		t.Errorf("ListUnitsByAccessPointsStream вызван %d раз, ожидали 1", got)
	}
	if len(units) != 1 || len(unreachable) != 0 || len(notFound) != 1 || notFound[0] != "no/such/ap" {
		t.Fatalf("units %d, notFound %v, unreachable %v", len(units), notFound, unreachable)
	}
	channel := units[0]
	if channel.AccessPoint != camera.AccessPoint {
		t.Errorf("access_point канала %q, ожидали %q", channel.AccessPoint, camera.AccessPoint)
	}
	byAP := map[string]ngp.Unit{}
	for _, child := range channel.Children {
		byAP[child.AccessPoint] = child
	}
	for _, stream := range camera.Streams {
		child, ok := byAP[stream.AccessPoint]
		if !ok {
			t.Errorf("поток %q из ListCameras не найден среди детей канала", stream.AccessPoint)
			continue
		}
		if child.Properties["resolution"] == nil || child.Properties["videoCodec"] == nil {
			t.Errorf("у потока %q нет разрешения или кодека: %v", stream.AccessPoint, child.Properties)
		}
	}
}

func TestSecretPresenceWithoutValue(t *testing.T) {
	c, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	units, _, _, err := c.ListUnitsStream(ctx, []string{"hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 {
		t.Fatalf("units = %d, ожидали 1", len(units))
	}
	device := units[0]
	if !device.SecretsSet["password"] {
		t.Errorf("SecretsSet = %v, ожидали password = true", device.SecretsSet)
	}
	if dump := fmt.Sprintf("%#v", device); strings.Contains(dump, "fake-camera-secret") {
		t.Error("значение пароля попало в структуру адаптера")
	}
	assertNoSecretProperties(t, device, "user")
}

// Р1-1, В-В5: на точку несуществующего видеоканала и хранилища NGP кладёт в not_found_objects канонический
// uid (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1979-1992, ArchiveConfigurator.cpp:862-894).
// Адаптер сверяет его с точкой запроса и за один круг отдаёт точки в notFound, без лишних кругов.
func TestListUnitsByAccessPointsCanonicalNotFound(t *testing.T) {
	c, s, ctx := startAdapterFake(t, nil, fakengp.Options{})
	videoAP := "hosts/Node1/DeviceIpint.99999/SourceEndpoint.video:0:0"
	storageAP := "hosts/Node1/MultimediaStorage.NoSuch/MultimediaStorage"
	before := s.Calls()["/axxonsoft.bl.config.ConfigurationService/ListUnitsByAccessPointsStream"]
	units, notFound, unreachable, err := c.ListUnitsByAccessPointsStream(ctx, []string{videoAP, storageAP}, 0x5)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Calls()["/axxonsoft.bl.config.ConfigurationService/ListUnitsByAccessPointsStream"] - before; got != 1 {
		t.Errorf("ListUnitsByAccessPointsStream вызван %d раз, ожидали 1", got)
	}
	if len(units) != 0 || len(unreachable) != 0 || !slices.Equal(notFound, []string{videoAP, storageAP}) {
		t.Fatalf("units %d, notFound %v, unreachable %v", len(units), notFound, unreachable)
	}
}

func TestAccessPointCanonicalUID(t *testing.T) {
	cases := map[string]string{
		"hosts/N/DeviceIpint.7/SourceEndpoint.video:2:1":  "hosts/N/DeviceIpint.7/VideoChannel.2",
		"hosts/N/MultimediaStorage.Red/MultimediaStorage": "hosts/N/MultimediaStorage.Red",
		"no/such/ap": "",
	}
	for ap, want := range cases {
		if got := ngp.AccessPointCanonicalUID(ap); got != want {
			t.Errorf("%s: %q, ожидали %q", ap, got, want)
		}
	}
}
