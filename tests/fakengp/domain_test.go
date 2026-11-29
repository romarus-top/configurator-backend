package fakengp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func readCameraPage(t *testing.T, client domainpb.DomainServiceClient, ctx context.Context, req *domainpb.ListCamerasRequest) (
	items []*domainpb.Camera, nextToken string, cameraPackets, tokenPackets int,
) {
	t.Helper()
	stream, err := client.ListCameras(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			return items, nextToken, cameraPackets, tokenPackets
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.GetItems()) > 0 {
			cameraPackets++
			items = append(items, resp.GetItems()...)
		}
		if resp.GetNextPageToken() != "" {
			tokenPackets++
			if len(resp.GetItems()) != 0 {
				t.Fatalf("токен пришёл вместе с %d камерами", len(resp.GetItems()))
			}
			nextToken = resp.GetNextPageToken()
		}
	}
}

func TestFakeListCamerasPagesWithToken(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	var accessPoints []string
	var cameraPackets, tokenPackets int
	pageToken := ""
	for range 20 {
		items, next, cameras, tokens := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
			PageSize:  10,
			PageToken: pageToken,
		})
		cameraPackets += cameras
		tokenPackets += tokens
		for _, camera := range items {
			accessPoints = append(accessPoints, camera.GetAccessPoint())
		}
		if next == "" {
			break
		}
		pageToken = next
	}
	if len(accessPoints) != 78 || cameraPackets != 8 || tokenPackets != 7 {
		t.Fatalf("камер=%d пакетов с камерами=%d с токеном=%d, want 78, 8, 7", len(accessPoints), cameraPackets, tokenPackets)
	}
	if !sort.StringsAreSorted(accessPoints) {
		t.Fatal("камеры не отсортированы по access_point")
	}
	seen := make(map[string]bool, len(accessPoints))
	for _, accessPoint := range accessPoints {
		if seen[accessPoint] {
			t.Fatalf("камера %s повторилась", accessPoint)
		}
		seen[accessPoint] = true
	}
}

func TestFakeListCamerasFullLastPageHasTokenThenEmpty(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, fixtureWith80Cameras(t))); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	pageToken := ""
	for page := 1; page <= 8; page++ {
		items, next, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
			PageSize:  10,
			PageToken: pageToken,
		})
		if len(items) != 10 || next == "" {
			t.Fatalf("страница %d: камер=%d next=%q, want 10 и токен", page, len(items), next)
		}
		pageToken = next
	}
	items, next, cameraPackets, tokenPackets := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
		PageSize:  10,
		PageToken: pageToken,
	})
	if len(items) != 0 || next != "" || cameraPackets != 0 || tokenPackets != 0 {
		t.Fatalf("после полной последней страницы: камер=%d next=%q пакетов=%d/%d", len(items), next, cameraPackets, tokenPackets)
	}
}

func TestFakeListCamerasAcceptsEncodedEmptyToken(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)
	items, next, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
		PageSize:  10,
		PageToken: "CgA", // StringValue со явно закодированным пустым значением.
	})
	if len(items) != 10 || next == "" {
		t.Fatalf("пустое значение токена: камер=%d next=%q", len(items), next)
	}
}

func fixtureWith80Cameras(t *testing.T) []byte {
	t.Helper()
	var fixture struct {
		Units []json.RawMessage `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &fixture); err != nil {
		t.Fatal(err)
	}
	var template json.RawMessage
	for _, raw := range fixture.Units {
		var unit struct {
			UID string `json:"uid"`
		}
		if err := json.Unmarshal(raw, &unit); err != nil {
			t.Fatal(err)
		}
		if unit.UID == cameraUID {
			template = raw
			break
		}
	}
	if template == nil {
		t.Fatal("нет камеры-образца")
	}
	for _, uid := range []string{
		"30000079-0000-4000-8000-000000000000",
		"30000080-0000-4000-8000-000000000000",
	} {
		var unit map[string]any
		if err := json.Unmarshal(template, &unit); err != nil {
			t.Fatal(err)
		}
		unit["uid"] = uid
		unit["name"] = uid
		unit["properties"].(map[string]any)["identifier"] = uid
		raw, err := json.Marshal(unit)
		if err != nil {
			t.Fatal(err)
		}
		fixture.Units = append(fixture.Units, raw)
	}
	patch, err := json.Marshal(map[string]any{"units": fixture.Units})
	if err != nil {
		t.Fatal(err)
	}
	return patch
}

func TestFakeListCamerasFields(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	items, next, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{})
	if next != "" || len(items) != 78 {
		t.Fatalf("камер=%d next=%q, want 78 и пустой токен", len(items), next)
	}
	camera := items[0]
	// Б1-2: у канала набора сырого display_id нет, как на стенде после сброса, и NGP показывает
	// одноканальную камеру номером устройства (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:35-38).
	if camera.GetAccessPoint() != cameraUID ||
		camera.GetDeviceId() != "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1" ||
		camera.GetDisplayName() != "Главный вход" || camera.GetDisplayId() != "1" ||
		camera.GetIpAddress() != "192.168.1.21" || camera.GetPort() != 80 ||
		camera.GetVendor() != "Hikvision" || camera.GetModel() != "DS-2CD2143G2" || !camera.GetEnabled() {
		t.Fatalf("поля первой камеры: %v", camera)
	}
	groups := make(map[string]bool, len(camera.GetGroupIds()))
	for _, groupID := range camera.GetGroupIds() {
		groups[groupID] = true
	}
	if !groups[defaultGroupID] || !groups["40000003-0000-4000-8000-000000000000"] {
		t.Fatalf("group_ids первой камеры: %v", camera.GetGroupIds())
	}
}

func TestFakeListCamerasActivationFromFixture(t *testing.T) {
	e, _ := loadedEnv(t)
	items, _, _, _ := readCameraPage(t, domainpb.NewDomainServiceClient(e.conn), withToken(e.login(t).GetTokenValue()), &domainpb.ListCamerasRequest{})
	offline := 0
	for _, camera := range items {
		if !camera.GetIsActivated() {
			offline++
		}
		if camera.GetAccessPoint() == cameraUID && !camera.GetIsActivated() {
			t.Error("онлайн-камера Главный вход получила is_activated=false")
		}
		if camera.GetAccessPoint() == "30000038-0000-4000-8000-000000000000" && camera.GetIsActivated() {
			t.Error("офлайн-камера Парковка получила is_activated=true")
		}
	}
	if offline != 10 {
		t.Fatalf("камер с is_activated=false = %d, want 10", offline)
	}
}

func TestListCamerasStreams(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	plain, _, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{})
	if len(plain[0].GetVideoStreams()) != 0 || len(plain[0].GetDetectors()) != 0 || len(plain[0].GetPtzs()) != 0 {
		t.Fatal("без VIEW_MODE_FULL камера получила дочерние объекты")
	}

	full, _, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
		View: domainpb.EViewMode_VIEW_MODE_FULL,
	})
	camera := full[0]
	if len(camera.GetVideoStreams()) != 2 {
		t.Fatalf("потоков = %d, want 2", len(camera.GetVideoStreams()))
	}
	for i, stream := range camera.GetVideoStreams() {
		if !stream.GetEnabled() {
			t.Errorf("поток %d выключен", i)
		}
		wantSuffix := fmt.Sprintf(":%d", i)
		if !strings.HasSuffix(stream.GetStreamAcessPoint(), wantSuffix) {
			t.Errorf("точка доступа потока %d = %q, хочу суффикс %q", i, stream.GetStreamAcessPoint(), wantSuffix)
		}
	}
	if camera.GetVideoStreams()[0].GetFps() != 25 || camera.GetVideoStreams()[1].GetFps() != 12 {
		t.Fatalf("fps потоков = %d/%d, want 25/12", camera.GetVideoStreams()[0].GetFps(), camera.GetVideoStreams()[1].GetFps())
	}
	if len(camera.GetPtzs()) != 1 {
		t.Errorf("PTZ у первой камеры = %d, want 1", len(camera.GetPtzs()))
	}
	if len(camera.GetDetectors()) != 13 {
		t.Fatalf("детекторов = %d, want 13", len(camera.GetDetectors()))
	}
	firstDetector := camera.GetDetectors()[0]
	if firstDetector.GetAccessPoint() != "30000016-0000-4000-8000-000000000000/EventSupplier" {
		t.Errorf("access_point детектора = %q", firstDetector.GetAccessPoint())
	}
	groups := firstDetector.GetGroups()
	if len(groups) != 1 || groups[0] != eventspb.EDetectorsGroup_DG_MOTION_DETECTOR {
		t.Errorf("группы motion = %v", groups)
	}
	if len(camera.GetDetectors()[1].GetGroups()) != 0 {
		t.Errorf("группы linecross = %v, want пусто", camera.GetDetectors()[1].GetGroups())
	}
}

func TestFakeListCamerasHidesNoAccess(t *testing.T) {
	const secondCameraUID = "30000038-0000-4000-8000-000000000000"
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, []byte(`{"stand":{"hiddenIds":["`+cameraUID+`","`+secondCameraUID+`"]}}`))); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	items, _, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{})
	if len(items) != 76 {
		t.Fatalf("видимых камер = %d, want 76", len(items))
	}
	for _, camera := range items {
		if camera.GetAccessPoint() == cameraUID || camera.GetAccessPoint() == secondCameraUID {
			t.Fatalf("скрытая камера в ответе: %s", camera.GetAccessPoint())
		}
	}
}

func TestFakeListCamerasBadToken(t *testing.T) {
	e, _ := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)
	stream, err := client.ListCameras(withToken(tok), &domainpb.ListCamerasRequest{PageToken: "broken"})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "Wrong page_token." {
		t.Fatalf("ошибка = %v, want INVALID_ARGUMENT Wrong page_token.", err)
	}
}

func TestFakeListCamerasUnavailableNodeSilent(t *testing.T) {
	const nodeUID = "20000001-0000-4000-8000-000000000000"
	st := loadOneDomain(t, nil)
	e, s := newEnvWithOptions(t, fakengp.Options{
		Users:            []fakengp.User{testUser},
		Password:         testPassword,
		UnavailableNodes: []string{nodeUID},
	})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	unavailable := make(map[string]bool)
	for _, camera := range st.Cameras {
		if camera.NodeUID == nodeUID {
			unavailable[camera.VideoAP] = true
		}
	}
	items, next, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{})
	if next != "" || len(items) != 78-len(unavailable) {
		t.Fatalf("камер=%d next=%q, want %d без ошибки", len(items), next, 78-len(unavailable))
	}
	for _, camera := range items {
		if unavailable[camera.GetAccessPoint()] {
			t.Fatalf("камера недоступного узла в ответе: %s", camera.GetAccessPoint())
		}
	}
}

func TestFakeListCamerasEnabledDefaultsTrue(t *testing.T) {
	patch := patchFixtureUnits(t, func(unit map[string]any) {
		if unit["uid"] == cameraUID {
			delete(unit["properties"].(map[string]any), "enabled")
		}
	})
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, patch)); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	items, _, _, _ := readCameraPage(t, domainpb.NewDomainServiceClient(e.conn), withToken(tok), &domainpb.ListCamerasRequest{})
	for _, camera := range items {
		if camera.GetAccessPoint() == cameraUID {
			if !camera.GetEnabled() {
				t.Fatal("камера без enabled в наборе выключена")
			}
			return
		}
	}
	t.Fatal("первая камера не вернулась")
}

func TestFakeListCamerasUsesOnlyMemberships(t *testing.T) {
	st := loadOneDomain(t, nil)
	memberships := st.Memberships[:0]
	for _, membership := range st.Memberships {
		if membership.VideoAP != cameraUID {
			memberships = append(memberships, membership)
		}
	}
	st.Memberships = memberships
	e, s := newEnvServer(t)
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	items, _, _, _ := readCameraPage(t, domainpb.NewDomainServiceClient(e.conn), withToken(tok), &domainpb.ListCamerasRequest{
		GroupIds: []string{"40000003-0000-4000-8000-000000000000"},
	})
	if len(items) == 0 {
		t.Fatal("в папке не осталось камер для проверки")
	}
	for _, camera := range items {
		if camera.GetAccessPoint() == cameraUID {
			t.Fatal("group_ids взяты из Camera.GroupIDs вместо Memberships")
		}
	}
}

func TestFakeListCamerasGroupFilterUsesAnyGroup(t *testing.T) {
	st := loadOneDomain(t, nil)
	e, s := newEnvServer(t)
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)
	groups := []string{
		"40000003-0000-4000-8000-000000000000",
		"40000021-0000-4000-8000-000000000000",
	}
	want := make(map[string]bool)
	for _, membership := range st.Memberships {
		if membership.GroupID == groups[0] || membership.GroupID == groups[1] {
			want[membership.VideoAP] = true
		}
	}

	items, _, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{GroupIds: groups})
	if len(items) == 0 || len(items) != len(want) {
		t.Fatalf("камер=%d, want %d", len(items), len(want))
	}
	for _, camera := range items {
		if !want[camera.GetAccessPoint()] {
			t.Fatalf("лишняя камера в отборе: %s", camera.GetAccessPoint())
		}
	}
}

func TestFakeListCamerasAfterLoadMissingTokenPositionIsEmpty(t *testing.T) {
	e, s := loadedEnv(t)
	tok := e.login(t).GetTokenValue()
	client := domainpb.NewDomainServiceClient(e.conn)

	items, pageToken, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{PageSize: 10})
	if len(items) != 10 || pageToken == "" {
		t.Fatalf("первая страница: камер=%d token=%q", len(items), pageToken)
	}
	lastAccessPoint := items[len(items)-1].GetAccessPoint()
	if err := s.Load(loadOneDomain(t, withoutFixtureUnits(t, lastAccessPoint))); err != nil {
		t.Fatal(err)
	}
	items, next, _, _ := readCameraPage(t, client, withToken(tok), &domainpb.ListCamerasRequest{
		PageSize:  10,
		PageToken: pageToken,
	})
	if len(items) != 0 || next != "" {
		t.Fatalf("после удаления позиции: камер=%d next=%q, want пустая страница", len(items), next)
	}
}

type cancelCameraStream struct {
	grpc.ServerStream
	ctx     context.Context
	started chan struct{}
	once    sync.Once
}

func (s *cancelCameraStream) Context() context.Context {
	return s.ctx
}

func (s *cancelCameraStream) Send(*domainpb.ListCamerasResponse) error {
	s.once.Do(func() { close(s.started) })
	<-s.ctx.Done()
	return status.FromContextError(s.ctx.Err()).Err()
}

func TestFakeListCamerasContextCancelStopsHandler(t *testing.T) {
	_, s := loadedEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	stream := &cancelCameraStream{ctx: ctx, started: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- s.ListCameras(&domainpb.ListCamerasRequest{PageSize: 10}, stream)
	}()

	select {
	case <-stream.started:
	case err := <-done:
		t.Fatalf("обработчик завершился до отправки: %v", err)
	case <-time.After(time.Second):
		t.Fatal("обработчик не начал отправку")
	}
	cancel()
	select {
	case err := <-done:
		if status.Code(err) != codes.Canceled {
			t.Fatalf("ошибка обработчика = %v, want Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("обработчик не завершился после отмены")
	}
}
