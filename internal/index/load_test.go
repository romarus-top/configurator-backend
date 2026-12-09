package index_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	loadPassword      = "test-password"
	loadHiddenCamera  = "30000013-0000-4000-8000-000000000000"
	loadHiddenCamera2 = "30000038-0000-4000-8000-000000000000"
	loadNodeUID       = "20000001-0000-4000-8000-000000000000"
)

func TestIndexBuildRPCCount(t *testing.T) {
	conn, server, ctx := startLoadFake(t, nil, fakengp.Options{})
	server.ResetCalls()

	// Первая сборка читает корни каждого распределённого узла (Т1-2): 12 узлов — 12 ListDirectory.
	if _, err := index.Load(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if got := server.Calls()[configpb.FileSystemBrowser_ListDirectory_FullMethodName]; got != 12 {
		t.Errorf("ListDirectory первой сборки = %d, ожидали 12", got)
	}
	// Сборка на прогретом кэше корней (ngp.RootsTTL) укладывается в прежний бюджет.
	server.ResetCalls()
	_, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	calls := server.Calls()
	total := 0
	for _, count := range calls {
		total += count
	}
	// Семь шагов ADR-005, дочитывание устройств по uid (план 1.1, W1: login и secrets.password)
	// и дочитывание привязок ArchiveContext по uid (СП-1: ребёнок хранилища у NGP укорочен). Источники
	// кассы (X9) и EmbeddedStorage (X6) приходят детьми в том же чтении устройств — отдельного RPC нет.
	if total != 9 {
		t.Errorf("всего RPC = %d, ожидали 9; вызовы: %v", total, calls)
	}
	if got := calls[configpb.ConfigurationService_ListUnitsStream_FullMethodName]; got != 5 {
		t.Errorf("ListUnitsStream = %d, ожидали 5", got)
	}
	if got := calls[domainpb.DomainManager_EnumerateNodes_FullMethodName]; got != 1 {
		t.Errorf("EnumerateNodes = %d, ожидали 1", got)
	}
	if got := calls[groupspb.GroupManager_ListGroups_FullMethodName]; got != 1 {
		t.Errorf("ListGroups = %d, ожидали 1", got)
	}
	if got := calls[domainpb.DomainService_ListCameras_FullMethodName]; got != 1 {
		t.Errorf("ListCameras = %d, ожидали 1", got)
	}
	if got := calls[configpb.ConfigurationService_ListUnitsByAccessPointsStream_FullMethodName]; got != 1 {
		t.Errorf("ListUnitsByAccessPointsStream = %d, ожидали 1", got)
	}
}

func TestLoadSkipsHiddenCameras(t *testing.T) {
	patch := []byte(`{"stand":{"hiddenIds":["` + loadHiddenCamera + `","` + loadHiddenCamera2 + `"]}}`)
	conn, _, ctx := startLoadFake(t, patch, fakengp.Options{})

	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Cameras) != 79 {
		t.Errorf("видимых камер = %d, ожидали 79", len(snapshot.Cameras))
	}
	// 81 устройство камер и касса подделки (tests/fakengp/pos_source.go).
	if len(snapshot.Devices) != 82 {
		t.Errorf("устройств = %d, ожидали 82: скрытие камеры не удаляет устройство", len(snapshot.Devices))
	}
	if len(snapshot.TextSources) != 1 {
		t.Errorf("источников кассы = %d, ожидали 1", len(snapshot.TextSources))
	}
	for _, camera := range snapshot.Cameras {
		if camera.AccessPoint == loadHiddenCamera || camera.AccessPoint == loadHiddenCamera2 {
			t.Errorf("скрытая камера попала в снимок: %s", camera.AccessPoint)
		}
	}
}

func TestLoadNoSecrets(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})

	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "fake-volume-secret") {
		t.Fatal("секрет сетевого тома попал в снимок")
	}
}

func TestLoadUnavailableNodeIsMissing(t *testing.T) {
	logs := captureLoadLogs(t)
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{UnavailableNodes: []string{loadNodeUID}})

	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	// Узел в снимке — NGP uid hosts/<имя> (../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233).
	if want := []string{"hosts/" + loadNodeUID}; !reflect.DeepEqual(snapshot.MissingNodes, want) {
		t.Errorf("MissingNodes = %v, ожидали %v", snapshot.MissingNodes, want)
	}
	if got := strings.Count(logs.String(), "при построении снимка выпали узлы NGP"); got != 1 {
		t.Errorf("строк WARN о выпавших узлах = %d, ожидали 1; журнал: %s", got, logs.String())
	}
	if !strings.Contains(logs.String(), loadNodeUID) {
		t.Errorf("в журнале нет uid выпавшего узла: %s", logs.String())
	}
}

func TestLoadBuildsIndex(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})

	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"camera"}}, "", 1000)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 81 || len(snapshot.Cameras) != 81 {
		t.Errorf("камер в индексе/снимке = %d/%d, ожидали 81 видимых", len(page.Items), len(snapshot.Cameras))
	}
}

func TestCameraCardProperties(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	// Полное устройство не входит в семь RPC: присутствие секрета проверяем на явной отметке адаптера.
	snapshot.Devices[0].SecretsSet = map[string]bool{"password": true}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := idx.Get(loadHiddenCamera)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"identifier": "1",
		"ip":         "192.168.1.21",
		"port":       int32(80),
		"vendor":     "Hikvision",
		"model":      "DS-2CD2143G2",
		"enabled":    true,
		"serverId":   loadNodeUID,
		"fps":        int32(25),
		"res":        "1920x1080",
		"codec":      "H.264",
		"ptz":        true,
		"ptzEnabled": true,
		"presetMax":  int32(16),
		"archiveId":  "50000001-0000-4000-8000-000000000000",
		// ArchiveContext.constant_recording=true привязки (recordMode=always набора, задача F2).
		"recordMode": "always",
		// ArchiveContext.day_depth привязки к основному хранилищу (retentionDays камеры набора).
		"retentionDays": int32(45),
		// Набор предзапись и поток не задаёт, NGP отдаёт их всегда: 0 и основной поток.
		"stream":       "main",
		"preRecordSec": int32(0),
		// DeviceIpint.user полного устройства (план 1.1, раздел 3.2); подделка по умолчанию — fake-camera-login.
		"login": "fake-camera-login",
		// DeviceIpint.mac_address (IpintConfigurator_DeviceProperties.cpp:113).
		"mac": "00:11:22:33:44:55",
	}
	if !reflect.DeepEqual(entry.Properties, want) {
		t.Errorf("свойства камеры:\n got %#v\nwant %#v", entry.Properties, want)
	}
	if _, ok := entry.Properties["password"]; ok {
		t.Error("password попал в свойства камеры")
	}
	if !entry.Secrets["password"] || len(entry.Secrets) != 1 {
		t.Errorf("secrets = %v, ожидали только password", entry.Secrets)
	}
}

func TestLoadCallsStepsInADROrder(t *testing.T) {
	source := newFakeLoadSource()

	_, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := source.calls, []string{"units", "free", "units", "devices", "units", "groups", "cameras", "access"}; !reflect.DeepEqual(got, want) {
		t.Errorf("порядок = %v, ожидали %v", got, want)
	}
	if got, want := source.masks, []int32{0, 5, 5}; !reflect.DeepEqual(got, want) {
		t.Errorf("маски = %v, ожидали %v", got, want)
	}
	if got, want := source.uids[1], []string{"node"}; !reflect.DeepEqual(got, want) {
		t.Errorf("uid шага 2 = %v, ожидали %v", got, want)
	}
	if len(source.uids[2]) != 0 {
		t.Errorf("uid шага 3 = %v, ожидали пустой список без хранилищ", source.uids[2])
	}
	if source.pageSize != 1000 {
		t.Errorf("page_size = %d, ожидали 1000", source.pageSize)
	}
	if got, want := source.accessPoints, [][]string{{"camera"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("точки доступа каналов = %v, ожидали %v", got, want)
	}
	if got, want := source.accessMasks, []int32{5}; !reflect.DeepEqual(got, want) {
		t.Errorf("маски каналов = %v, ожидали %v", got, want)
	}
}

func TestLoadDeduplicatesCameraAccessPoints(t *testing.T) {
	source := newFakeLoadSource()
	source.cameras = append(source.cameras, source.cameras[0])

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Cameras) != 1 {
		t.Errorf("камер = %d, ожидали 1 без повтора точки доступа", len(snapshot.Cameras))
	}
}

func TestDetectorKindFromGroups(t *testing.T) {
	for _, tc := range []struct {
		name   string
		groups []string
		want   string
	}{
		{name: "motion", groups: []string{"DG_MOTION_DETECTOR"}, want: "motion"},
		{name: "lpr", groups: []string{"DG_LPR_DETECTOR"}, want: "lpr"},
		{name: "другая группа", groups: []string{"DG_FACE_DETECTOR"}, want: "other"},
		{name: "без групп", want: "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := newFakeLoadSource()
			const accessPoint = "detector-access-point"
			source.unitResponses[1][0].Children[1].AccessPoint = accessPoint
			source.cameras[0].Detectors = []ngp.Detector{{AccessPoint: accessPoint, Groups: tc.groups}}

			snapshot, err := index.Load(t.Context(), source)
			if err != nil {
				t.Fatal(err)
			}
			idx, err := index.Build(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := idx.Get(snapshot.Detectors[0].UID)
			if err != nil {
				t.Fatal(err)
			}
			if got := entry.Properties["detectorKind"]; got != tc.want {
				t.Errorf("detectorKind = %v, ожидали %s", got, tc.want)
			}
		})
	}
}

func TestIndexWithoutChannelBatch(t *testing.T) {
	logs := captureLoadLogs(t)
	source := newFakeLoadSource()
	source.cameras[0].Streams = []ngp.VideoStream{{AccessPoint: "stream-0", DisplayName: "Основной", FPS: 25}}
	source.channelErr = errors.New("канал недоступен")

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	page, err := idx.List(index.Filter{Kinds: []string{"camera"}}, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("камер = %d, ожидали 1", len(page.Items))
	}
	entry := page.Items[0].Entry
	if entry.Properties["fps"] != int32(25) {
		t.Errorf("fps = %v, ожидали значение из ListCameras", entry.Properties["fps"])
	}
	for _, name := range []string{"res", "codec"} {
		if _, ok := entry.Properties[name]; ok {
			t.Errorf("%s появился после ошибки пакетного RPC", name)
		}
	}
	if !strings.Contains(logs.String(), "outcome=error") || !strings.Contains(logs.String(), "access_points=1") {
		t.Errorf("нет WARN с итогом и числом точек доступа: %s", logs.String())
	}
}

func TestLoadWarnsWhenDevicesExistWithoutCameras(t *testing.T) {
	logs := captureLoadLogs(t)
	source := newFakeLoadSource()
	source.cameras = nil

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Devices) != 1 || len(snapshot.Cameras) != 0 {
		t.Fatalf("устройств/камер = %d/%d, ожидали 1/0", len(snapshot.Devices), len(snapshot.Cameras))
	}
	if got := strings.Count(logs.String(), "камер нет, устройства есть"); got != 1 {
		t.Errorf("строк WARN «камер нет, устройства есть» = %d, ожидали 1; журнал: %s", got, logs.String())
	}
}

func TestLoadCopiesNodeAndCameraState(t *testing.T) {
	source := newFakeLoadSource()
	source.nodes[0].State = "STOPPED"
	source.cameras[0].Activated = true

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if got := snapshot.Nodes[0].State; got != "STOPPED" {
		t.Errorf("Node.State = %q, ожидали STOPPED", got)
	}
	if !snapshot.Cameras[0].Activated {
		t.Error("Camera.Activated = false, ожидали true из адаптера")
	}
}

func TestLoadAddsFreeNodes(t *testing.T) {
	source := newFakeLoadSource()
	source.freeNodes = []ngp.FreeNode{
		{Name: "free-node", DisplayName: "Свободный узел", State: "STOPPED"},
		{Name: "unnamed-node"},
	}

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	want := []index.Node{
		{UID: "node", ID: "node", Name: "Узел", Allocated: true, State: "STARTED"},
		{UID: "hosts/free-node", ID: "free-node", Name: "Свободный узел", Allocated: false, State: "STOPPED"},
		{UID: "hosts/unnamed-node", ID: "unnamed-node", Name: "unnamed-node", Allocated: false},
	}
	if !reflect.DeepEqual(snapshot.Nodes, want) {
		t.Errorf("Nodes = %+v, ожидали %+v", snapshot.Nodes, want)
	}
	if got, want := source.uids[1], []string{"node"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ListUnits детей получил uid %v, ожидали только %v", got, want)
	}
	for _, node := range snapshot.Nodes[1:] {
		for _, missing := range snapshot.MissingNodes {
			if node.UID == missing {
				t.Errorf("свободный узел %q попал в MissingNodes", node.UID)
			}
		}
	}
}

func TestLoadSkipsFreeNodeAlreadyInDomain(t *testing.T) {
	source := newFakeLoadSource()
	source.unitResponses[0][0].Children[0].Children[0].UID = "hosts/node"
	source.unitResponses[1][0].UID = "hosts/node"
	source.nodes[0].UID = "hosts/node"
	source.freeNodes = []ngp.FreeNode{{Name: "node", DisplayName: "Повтор"}}

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	want := []index.Node{{UID: "hosts/node", ID: "node", Name: "Узел", Allocated: true, State: "STARTED"}}
	if !reflect.DeepEqual(snapshot.Nodes, want) {
		t.Errorf("Nodes = %+v, ожидали %+v без повтора", snapshot.Nodes, want)
	}
}

func TestLoadFreeNodesError(t *testing.T) {
	source := newFakeLoadSource()
	source.freeErr = errors.New("EnumerateNodes failed")

	_, err := index.Load(t.Context(), source)
	if err == nil || !strings.Contains(err.Error(), "загрузка свободных узлов") || !errors.Is(err, source.freeErr) {
		t.Fatalf("err = %v, ожидали ошибку загрузки свободных узлов", err)
	}
	if got, want := source.calls, []string{"units", "free"}; !reflect.DeepEqual(got, want) {
		t.Errorf("вызовы = %v, ожидали останов после %v", got, want)
	}
}

type fakeLoadSource struct {
	unitResponses   [][]ngp.Unit
	unitUnreachable [][]string
	nodes           []ngp.NodeInfo
	freeNodes       []ngp.FreeNode
	freeErr         error
	groups          []ngp.Group
	cameras         []ngp.Camera
	calls           []string
	uids            [][]string
	masks           []int32
	pageSize        int32
	channelUnits    []ngp.Unit
	deviceUIDs      [][]string
	channelNotFound []string
	channelErr      error
	accessPoints    [][]string
	accessMasks     []int32
}

func newFakeLoadSource() *fakeLoadSource {
	return &fakeLoadSource{
		unitResponses: [][]ngp.Unit{
			{{Type: "root", Children: []ngp.Unit{{
				Type: "Domain", UID: "domain", DisplayName: "Домен",
				Children: []ngp.Unit{{Type: "Node", UID: "node", DisplayName: "Узел"}},
			}}}},
			{{Type: "Node", UID: "node", Children: []ngp.Unit{
				{Type: "DeviceIpint", UID: "device"},
				{Type: "AVDetector", UID: "70000000-0000-4000-8000-000000000000", Status: "UNIT_STATUS_ACTIVE", Properties: map[string]any{}, Traits: map[string]any{"camera_ref": "camera"}},
			}}},
			{},
		},
		nodes:  []ngp.NodeInfo{{UID: "node", Name: "node", DisplayName: "Узел", State: "STARTED", Allocated: true}},
		groups: []ngp.Group{{UID: "e2f20843-7ce5-d04c-8a4f-826e8b16d39c", Name: "Домен"}},
		cameras: []ngp.Camera{{
			AccessPoint: "camera", DeviceID: "device", DisplayName: "Камера", Enabled: true,
			GroupIDs: []string{"e2f20843-7ce5-d04c-8a4f-826e8b16d39c"},
		}},
	}
}

func (s *fakeLoadSource) ListUnitsStream(_ context.Context, uids []string, mask int32) ([]ngp.Unit, []string, []string, error) {
	if mask == 1 || mask == 5 && len(uids) > 0 && strings.HasPrefix(uids[0], "device") {
		// Дочитывание полного устройства: свойства, каналы, EmbeddedStorage (X6) и TextEventSource (X9).
		s.calls = append(s.calls, "devices")
		s.deviceUIDs = append(s.deviceUIDs, append([]string(nil), uids...))
		units := make([]ngp.Unit, 0, len(uids))
		for _, uid := range uids {
			units = append(units, ngp.Unit{Type: "DeviceIpint", UID: uid, Properties: map[string]any{"user": "admin"}})
		}
		return units, nil, nil, nil
	}
	call := len(s.uids)
	s.calls = append(s.calls, "units")
	s.uids = append(s.uids, append([]string(nil), uids...))
	s.masks = append(s.masks, mask)
	var unreachable []string
	if call < len(s.unitUnreachable) {
		unreachable = s.unitUnreachable[call]
	}
	return s.unitResponses[call], nil, unreachable, nil
}

func (s *fakeLoadSource) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	s.calls = append(s.calls, "free")
	nodes := append([]ngp.NodeInfo(nil), s.nodes...)
	for _, free := range s.freeNodes {
		nodes = append(nodes, ngp.NodeInfo{
			UID: "hosts/" + free.Name, Name: free.Name, DisplayName: free.DisplayName, State: free.State,
		})
	}
	return nodes, s.freeErr
}

func (s *fakeLoadSource) ListGroups(context.Context) ([]ngp.Group, error) {
	s.calls = append(s.calls, "groups")
	return s.groups, nil
}

func (s *fakeLoadSource) ListCameras(_ context.Context, pageSize int32) ([]ngp.Camera, error) {
	s.calls = append(s.calls, "cameras")
	s.pageSize = pageSize
	return s.cameras, nil
}

func (s *fakeLoadSource) ListUnitsByAccessPointsStream(_ context.Context, accessPoints []string, mask int32) ([]ngp.Unit, []string, []string, error) {
	s.calls = append(s.calls, "access")
	s.accessPoints = append(s.accessPoints, append([]string(nil), accessPoints...))
	s.accessMasks = append(s.accessMasks, mask)
	return s.channelUnits, s.channelNotFound, nil, s.channelErr
}

func startLoadFake(t *testing.T, patch []byte, opts fakengp.Options) (*ngp.Conn, *fakengp.Server, context.Context) {
	t.Helper()
	store, err := fakengp.LoadFixture(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	opts.Password = loadPassword
	server := fakengp.New(opts)
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return dialBuf(ctx, addr)
		}))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		stop()
	})
	session, err := conn.Authenticate(t.Context(), "root", loadPassword)
	if err != nil {
		t.Fatal(err)
	}
	return conn, server, ngp.WithToken(t.Context(), session.Token)
}

func captureLoadLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	previous := slog.Default()
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

// Узел без видимых пользователю камер (архивный сервер, камеры без права) — не выпавший.
func TestLoadNodeWithoutVisibleCamerasIsNotMissing(t *testing.T) {
	logs := captureLoadLogs(t)
	source := newFakeLoadSource()
	source.unitResponses[0][0].Children[0].Children = append(source.unitResponses[0][0].Children[0].Children,
		ngp.Unit{Type: "Node", UID: "archive-node", DisplayName: "Архивный узел"})
	source.unitResponses[1] = append(source.unitResponses[1], ngp.Unit{Type: "Node", UID: "archive-node"})

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.MissingNodes) != 0 {
		t.Errorf("MissingNodes = %v, ожидали пусто", snapshot.MissingNodes)
	}
	if strings.Contains(logs.String(), "выпали узлы") {
		t.Errorf("лишний WARN о выпавших узлах: %s", logs.String())
	}
}

// Узел, который NGP не вернул на шаге 2 и не назвал недоступным, тоже выпавший.
func TestLoadNodeAbsentFromStepTwoIsMissing(t *testing.T) {
	source := newFakeLoadSource()
	source.unitResponses[0][0].Children[0].Children = append(source.unitResponses[0][0].Children[0].Children,
		ngp.Unit{Type: "Node", UID: "silent-node", DisplayName: "Молчащий узел"})

	snapshot, err := index.Load(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.MissingNodes) != 1 || snapshot.MissingNodes[0] != "silent-node" {
		t.Errorf("MissingNodes = %v, ожидали [silent-node]", snapshot.MissingNodes)
	}
}

func TestLoadOneDomainMapsDetectorGroups(t *testing.T) {
	conn, _, ctx := startLoadFake(t, nil, fakengp.Options{})
	snapshot, err := index.Load(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, detector := range snapshot.Detectors {
		got[detector.Kind]++
	}
	want := map[string]int{"lpr": 1, "motion": 5, "other": 15}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("коды детекторов = %v, ожидали %v", got, want)
	}
}

// Реальный NGP отдаёт корень потоком только по явному uid "root": пустой список даёт
// пустой поток (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1765-1770).
func TestLoadRequestsRootByExplicitUID(t *testing.T) {
	source := newFakeLoadSource()
	if _, err := index.Load(t.Context(), source); err != nil {
		t.Fatal(err)
	}
	if len(source.uids) == 0 || len(source.uids[0]) != 1 || source.uids[0][0] != "root" {
		t.Fatalf("первый запрос корня: uid %v, ожидали [root]", source.uids)
	}
}
