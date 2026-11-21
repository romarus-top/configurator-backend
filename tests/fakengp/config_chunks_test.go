package fakengp

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
)

type recordingUnitStream struct {
	messages []*configpb.ListUnitsResponse
}

func (s *recordingUnitStream) Send(resp *configpb.ListUnitsResponse) error {
	s.messages = append(s.messages, resp)
	return nil
}

func TestSendListUnitsSplits2500NodesBySizeWithoutSplittingChildren(t *testing.T) {
	resp := &configpb.ListUnitsResponse{}
	for node := 0; node < 2500; node++ {
		unit := &configpb.UnitDescriptor{Uid: fmt.Sprintf("node-%04d", node), Type: "Node"}
		for device := 0; device < 100; device++ {
			unit.Units = append(unit.Units, &configpb.UnitDescriptor{
				Uid: fmt.Sprintf("node-%04d/device-%03d", node, device), Type: "DeviceIpint", DisplayName: "Камера",
			})
		}
		resp.Units = append(resp.Units, unit)
	}
	stream := &recordingUnitStream{}
	if err := sendListUnits(stream, resp, 1000); err != nil {
		t.Fatal(err)
	}
	if len(stream.messages) < 2 {
		t.Fatalf("сообщений = %d, ожидали несколько", len(stream.messages))
	}
	units := 0
	for i, message := range stream.messages {
		if size := proto.Size(message); size > 4<<20 {
			t.Errorf("сообщение %d: %d байт, больше 4 МиБ", i, size)
		}
		if got, want := message.GetMoreData(), i < len(stream.messages)-1; got != want {
			t.Errorf("сообщение %d: more_data=%v, ожидали %v", i, got, want)
		}
		for _, unit := range message.GetUnits() {
			if len(unit.GetUnits()) != 100 {
				t.Fatalf("у %s детей = %d, ожидали 100", unit.GetUid(), len(unit.GetUnits()))
			}
			units++
		}
	}
	if units != 2500 {
		t.Errorf("верхних объектов = %d, ожидали 2500", units)
	}
}

func TestSendListUnitsKeepsSingleUnitOver4MiBWhole(t *testing.T) {
	large := &configpb.UnitDescriptor{Uid: "large", Type: "Node", DisplayName: strings.Repeat("x", 4<<20)}
	stream := &recordingUnitStream{}
	if err := sendListUnits(stream, &configpb.ListUnitsResponse{Units: []*configpb.UnitDescriptor{
		large, {Uid: "small", Type: "Node"},
	}}, 1000); err != nil {
		t.Fatal(err)
	}
	if len(stream.messages) != 2 || len(stream.messages[0].GetUnits()) != 1 || stream.messages[0].GetUnits()[0].GetUid() != "large" {
		t.Fatalf("большой объект разрезан или потерян: сообщений=%d", len(stream.messages))
	}
}

type recordingCameraStream struct {
	grpc.ServerStream
	messages []*domainpb.ListCamerasResponse
}

func (s *recordingCameraStream) Context() context.Context { return context.Background() }

func (s *recordingCameraStream) Send(resp *domainpb.ListCamerasResponse) error {
	s.messages = append(s.messages, resp)
	return nil
}

func TestListCamerasLargeStoreBuildsOnlyPage(t *testing.T) {
	const count = 250000
	store := &Store{byUID: map[string]Unit{}, Hidden: map[string]bool{}}
	for i := 0; i < count; i++ {
		accessPoint := fmt.Sprintf("%08x-0000-4000-8000-%012x", 0x30000000, i)
		store.Cameras = append(store.Cameras, Camera{
			Unit:      Unit{UID: accessPoint, Kind: "camera", Name: "Камера", Props: map[string]any{}},
			DeviceUID: fmt.Sprintf("hosts/node/DeviceIpint.%d", i), VideoAP: accessPoint, NodeUID: "node",
		})
	}
	server := New(Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	stream := &recordingCameraStream{}
	start := time.Now()
	err := server.ListCameras(&domainpb.ListCamerasRequest{
		PageSize: 1000, View: domainpb.EViewMode_VIEW_MODE_FULL,
	}, stream)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(stream.messages) == 0 || len(stream.messages[0].GetItems()) != 1000 {
		t.Fatalf("страница камер неверна: сообщений=%d", len(stream.messages))
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("страница 1000 камер из %d строилась %v: нельзя создавать описания всего домена на каждую страницу", count, elapsed)
	}
}

func TestListUnitsLargeStoreAnswersBeforeMessageTimeout(t *testing.T) {
	const count = 10000
	store := &Store{byUID: map[string]Unit{}, Hidden: map[string]bool{}}
	uids := make([]string, 0, count)
	accessPoints := make([]string, 0, count)
	for i := 0; i < count; i++ {
		deviceUID := fmt.Sprintf("hosts/node/DeviceIpint.%d", i)
		accessPoint := fmt.Sprintf("%s/SourceEndpoint.video:0:0", deviceUID)
		store.Cameras = append(store.Cameras, Camera{
			Unit:      Unit{UID: accessPoint, Kind: "camera", Name: "Камера", Props: map[string]any{}},
			DeviceUID: deviceUID, VideoAP: accessPoint, NodeUID: "node",
		})
		uids = append(uids, deviceUID)
		accessPoints = append(accessPoints, accessPoint)
	}
	const storageCount = 2500
	storageUIDs := make([]string, 0, storageCount)
	for i := 0; i < storageCount; i++ {
		uid := fmt.Sprintf("storage-%04d", i)
		storageUIDs = append(storageUIDs, uid)
		store.Storages = append(store.Storages, Storage{
			Unit: Unit{UID: uid, Kind: "archive.local", Name: "Хранилище", Props: map[string]any{
				"storage_type": "object", "day_depth": 30,
			}}, NodeUID: "node",
		})
	}
	for i, camera := range store.Cameras {
		store.Bindings = append(store.Bindings, Binding{
			StorageUID: storageUIDs[i%storageCount], CameraRef: camera.VideoAP, Props: map[string]any{"constant_recording": true},
		})
	}
	server := New(Options{Password: "secret"})
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	resp, err := server.ListUnits(context.Background(), &configpb.ListUnitsRequest{UnitUids: uids, DisplayMode: 1})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != count {
		t.Fatalf("объектов = %d, ожидали %d", len(resp.GetUnits()), count)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("чтение %d устройств заняло %v: линейный поиск по набору не даст ответа за срок сообщения", count, elapsed)
	}

	start = time.Now()
	resp, err = server.ListUnitsByAccessPoints(context.Background(), &configpb.ListUnitsByAccessPointsRequest{AccessPoints: accessPoints, DisplayMode: 5})
	elapsed = time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != count {
		t.Fatalf("каналов = %d, ожидали %d", len(resp.GetUnits()), count)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("чтение %d каналов заняло %v: линейный поиск по набору не даст ответа за срок сообщения", count, elapsed)
	}

	start = time.Now()
	resp, err = server.ListUnits(context.Background(), &configpb.ListUnitsRequest{UnitUids: storageUIDs, DisplayMode: 5})
	elapsed = time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetUnits()) != storageCount {
		t.Fatalf("хранилищ = %d, ожидали %d", len(resp.GetUnits()), storageCount)
	}
	if elapsed >= time.Second {
		t.Fatalf("чтение %d хранилищ заняло %v: обход всех привязок на хранилище не даст ответа за срок сообщения", storageCount, elapsed)
	}
}
