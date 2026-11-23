package fakengp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

const (
	testLineCrossFactory = "linecross"
	testSensitivityProp  = "sensitivity"
)

func addDetectorRequest(parentUID, clientUID, name string) *configpb.ChangeConfigRequest {
	return &configpb.ChangeConfigRequest{
		ForceAddUnits: true,
		Added: []*configpb.Unit{{
			Uid: parentUID, Type: "VideoChannel",
			Units: []*configpb.Unit{{
				Uid: clientUID, Type: "AVDetector",
				Properties: []*configpb.Property{
					stringChangeProperty("detector", testLineCrossFactory),
					stringChangeProperty("display_name", name),
					int32ChangeProperty(testSensitivityProp, 12),
				},
			}},
		}},
	}
}

func addTestDetector(t *testing.T, e *env, token, clientUID, name string) string {
	t.Helper()
	resp, err := e.cfg.ChangeConfig(withToken(token), addDetectorRequest(fakeDeviceUID+"/VideoChannel.0", clientUID, name))
	if err != nil {
		t.Fatalf("ChangeConfig(add): %v", err)
	}
	if len(resp.GetFailed()) != 0 || len(resp.GetAdded()) != 1 || resp.GetAdded()[0] == "" {
		t.Fatalf("ChangeConfig(add) = %v, ожидали один uid без failed", resp)
	}
	return resp.GetAdded()[0]
}

func removeTestDetector(t *testing.T, e *env, token, uid string) (*configpb.ChangeConfigResponse, error) {
	t.Helper()
	return e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{
		Removed: []*configpb.Unit{{Uid: uid, Type: "AVDetector"}},
	})
}

func detectorProperty(unit *configpb.UnitDescriptor, id string) *configpb.PropertyDescriptor {
	for _, property := range unit.GetProperties() {
		if property.GetId() == id {
			return property
		}
	}
	return nil
}

func TestAddDetectorReturnsUID(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := addTestDetector(t, e, token, "", "")
	unit := readChangeUnits(t, e, token, uid)[uid]
	if unit == nil || unit.GetType() != "AVDetector" || unit.GetDisplayName() != "Пересечение линии" {
		t.Fatalf("созданный детектор = %v", unit)
	}
	if property := detectorProperty(unit, "detector"); property == nil || property.GetValueString() != testLineCrossFactory {
		t.Fatalf("detector = %v", property)
	}
	if property := detectorProperty(unit, testSensitivityProp); property == nil || property.GetValueInt32() != 12 {
		t.Fatalf("sensitivity = %v", property)
	}
	channel := readChangeUnits(t, e, token, fakeDeviceUID+"/VideoChannel.0")[fakeDeviceUID+"/VideoChannel.0"]
	if child := fakeChild(channel, uid); child == nil {
		t.Fatalf("созданного детектора нет среди детей канала: %v", channel)
	}
}

func TestAddDetectorIgnoresClientUID(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	clientUID := "hosts/client/AVDetector.999"
	uid := addTestDetector(t, e, token, clientUID, "Свой детектор")
	if uid == clientUID {
		t.Fatalf("NGP принял клиентский uid %q", uid)
	}
	units := readChangeUnits(t, e, token, uid, clientUID)
	if units[uid] == nil || units[clientUID] != nil {
		t.Fatalf("чтение серверного и клиентского uid = %v", units)
	}
}

func TestAddDetectorUnknownFactoryFailsNotFound(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	req := addDetectorRequest(fakeDeviceUID+"/VideoChannel.0", "", "Неизвестный")
	req.Added[0].Units[0].Properties[0] = stringChangeProperty("detector", "not-in-factory")
	resp, err := e.cfg.ChangeConfig(withToken(token), req)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND || len(resp.GetAdded()) != 0 {
		t.Fatalf("неизвестная factory = %v", resp)
	}
}

func TestRemoveDetector(t *testing.T) {
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	st := loadOneDomain(t, nil)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	uid := addTestDetector(t, e, token, "", "Для удаления")
	childUID := uid + "/DetectorEx.1"
	st.Detectors = append(st.Detectors, fakengp.Detector{
		Unit:    fakengp.Unit{UID: childUID, Kind: "det", Name: "Поддетектор", ParentID: uid, Props: map[string]any{"detectorKind": "linecross"}},
		NodeUID: fakeServerUID, CameraRef: cameraUID,
	})
	if len(st.Bindings) == 0 {
		t.Fatal("в наборе нет привязки архива")
	}
	bindingIndex := -1
	for i := range st.Bindings {
		if st.Bindings[i].CameraRef == cameraUID {
			bindingIndex = i
			break
		}
	}
	if bindingIndex < 0 {
		t.Fatal("у первой камеры нет привязки архива")
	}
	st.Bindings[bindingIndex].Props["sources"] = []string{uid + "/EventSupplier", cameraUID}

	resp, err := removeTestDetector(t, e, token, uid)
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig(remove): resp=%v err=%v", resp, err)
	}
	units := readChangeUnits(t, e, token, uid, childUID)
	if units[uid] != nil || units[childUID] != nil {
		t.Fatalf("детектор или поддетектор остался: %v", units)
	}
	if len(st.Bindings) <= bindingIndex || st.Bindings[bindingIndex].CameraRef != cameraUID {
		t.Fatal("удаление детектора убрало привязку камеры к архиву")
	}
	sources, ok := st.Bindings[bindingIndex].Props["sources"].([]string)
	if !ok || !slices.Equal(sources, []string{cameraUID}) {
		t.Fatalf("источники привязки после удаления = %#v", st.Bindings[bindingIndex].Props["sources"])
	}
	if camera := findDomainCamera(t, e, cameraUID); camera == nil {
		t.Fatal("камера исчезла после удаления детектора")
	}
}

func TestRemoveDetectorTwiceFailsUnknown(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := addTestDetector(t, e, token, "", "Удалить дважды")
	if resp, err := removeTestDetector(t, e, token, uid); err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("первое удаление: resp=%v err=%v", resp, err)
	}
	resp, err := removeTestDetector(t, e, token, uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 || resp.GetFailed()[0].GetUid() != uid || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
		resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
		t.Fatalf("повторное удаление = %v", resp)
	}
}

func TestRenameDetectorChangesOwnPackage(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	uid := addTestDetector(t, e, token, "", "До имени")
	before := readChangeUnits(t, e, token, uid, fakeDeviceUID)
	detectorETag := before[uid].GetConfigEtag()
	cameraETag := before[fakeDeviceUID].GetConfigEtag()
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: uid, Type: "AVDetector",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "После имени")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("rename: resp=%v err=%v", resp, err)
	}
	after := readChangeUnits(t, e, token, uid, fakeDeviceUID)
	if after[uid].GetDisplayName() != "После имени" || after[uid].GetConfigEtag() == "" || after[uid].GetConfigEtag() == detectorETag {
		t.Fatalf("пакет детектора после имени = %v, прежний etag %q", after[uid], detectorETag)
	}
	if after[fakeDeviceUID].GetConfigEtag() != cameraETag {
		t.Fatalf("etag камеры изменился: было %q, стало %q", cameraETag, after[fakeDeviceUID].GetConfigEtag())
	}
}

func TestSetMembershipPairs(t *testing.T) {
	e, token := newChangeEnv(t, fakengp.Options{})
	client := groupspb.NewGroupManagerClient(e.conn)
	const (
		firstFolder  = "40000002-0000-4000-8000-000000000000"
		secondFolder = "40000003-0000-4000-8000-000000000000"
		otherFolder  = "40000004-0000-4000-8000-000000000000"
	)
	before, notFound := batchGetFakeCamera(t, e, cameraUID)
	if before == nil || len(notFound) != 0 {
		t.Fatalf("камера до членства = %v, not_found=%v", before, notFound)
	}
	removeExisting := ""
	for _, groupID := range before.GetGroupIds() {
		if groupID != defaultGroupID && groupID != firstFolder && groupID != secondFolder && groupID != otherFolder {
			removeExisting = groupID
			break
		}
	}
	req := &groupspb.SetObjectsMembershipRequest{
		AddedObjects: []*groupspb.Membership{{Object: cameraUID, GroupId: firstFolder}, {Object: cameraUID, GroupId: secondFolder}},
	}
	if removeExisting != "" {
		req.RemovedObjects = []*groupspb.Membership{{Object: cameraUID, GroupId: removeExisting}}
	}
	resp, err := client.SetObjectsMembership(withToken(token), req)
	if err != nil || len(resp.GetFailedAddedObjects()) != 0 || len(resp.GetFailedRemovedObjects()) != 0 {
		t.Fatalf("SetObjectsMembership: resp=%v err=%v", resp, err)
	}
	want := make([]string, 0, len(before.GetGroupIds())+2)
	for _, groupID := range before.GetGroupIds() {
		if groupID != removeExisting {
			want = append(want, groupID)
		}
	}
	want = append(want, firstFolder, secondFolder)
	slices.Sort(want)
	want = slices.Compact(want)
	after, _ := batchGetFakeCamera(t, e, cameraUID)
	if after == nil || !slices.Equal(after.GetGroupIds(), want) {
		t.Fatalf("group_ids после пар = %v, ожидали %v", after.GetGroupIds(), want)
	}

	resp, err = client.SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{
		RemovedObjects: []*groupspb.Membership{{Object: cameraUID, GroupId: firstFolder}},
	})
	if err != nil || len(resp.GetFailedRemovedObjects()) != 0 {
		t.Fatalf("удаление одной пары: resp=%v err=%v", resp, err)
	}
	after, _ = batchGetFakeCamera(t, e, cameraUID)
	if slices.Contains(after.GetGroupIds(), firstFolder) || !slices.Contains(after.GetGroupIds(), secondFolder) ||
		!slices.Contains(after.GetGroupIds(), defaultGroupID) {
		t.Fatalf("удаление пары заменило остальные группы: %v", after.GetGroupIds())
	}
}

func TestChangeSplitByNodePartialFailed(t *testing.T) {
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	st := loadOneDomain(t, nil)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	first := st.Cameras[0]
	secondIndex := -1
	for i := range st.Cameras {
		if st.Cameras[i].NodeUID != first.NodeUID {
			secondIndex = i
			break
		}
	}
	if secondIndex < 0 {
		t.Fatal("в наборе нет камеры на другом узле")
	}
	second := st.Cameras[secondIndex]
	h := server.ControlHandler()
	body := fmt.Sprintf(`{"node":%q,"offline":true}`, second.NodeUID)
	if rec := postControlPath(t, h, "/control/node-offline", body); rec.Code != http.StatusNoContent {
		t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
	}
	firstChange := &configpb.Unit{Uid: first.DeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "Записано на живом узле"),
	}}
	secondChange := &configpb.Unit{Uid: second.DeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "Не должно записаться"),
	}}
	resp, err := changeConfig(t, e, token, firstChange, secondChange)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 || !proto.Equal(resp.GetFailed()[0], secondChange) || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN {
		t.Fatalf("частичный отказ = %v", resp)
	}
	firstUnit := readChangeUnits(t, e, token, firstChange.GetUid())[firstChange.GetUid()]
	if property := fakeProperty(firstUnit, "display_name"); property == nil || property.GetValueString() != "Записано на живом узле" {
		t.Fatalf("живой узел не применил changed: %v", firstUnit)
	}
	if got := findDomainCamera(t, e, second.VideoAP); got != nil {
		t.Fatalf("камера недоступного узла неожиданно читается: %v", got)
	}
	if st.Cameras[secondIndex].Name == "Не должно записаться" {
		t.Fatal("недоступный узел применил changed")
	}
}

func TestNodeOfflineGenericFailure(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/node-offline", `{"node":"`+fakeServerUID+`","offline":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
	}
	change := &configpb.Unit{Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "Не должно записаться"),
	}}
	resp, err := changeConfig(t, e, token, change)
	if err != nil || len(resp.GetFailed()) != 1 || len(resp.GetFailedReason()) != 1 ||
		resp.GetFailedReason()[0].GetCode() != configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN ||
		resp.GetFailedReason()[0].GetDescription() != "fanout request has failed" {
		t.Fatalf("ChangeConfig на offline-узле: resp=%v err=%v", resp, err)
	}
	added := &groupspb.Membership{Object: cameraUID, GroupId: "40000002-0000-4000-8000-000000000000"}
	removed := &groupspb.Membership{Object: cameraUID, GroupId: "40000003-0000-4000-8000-000000000000"}
	membership, err := groupspb.NewGroupManagerClient(e.conn).SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{
		AddedObjects: []*groupspb.Membership{added}, RemovedObjects: []*groupspb.Membership{removed},
	})
	if err != nil || len(membership.GetFailedAddedObjects()) != 1 || !proto.Equal(membership.GetFailedAddedObjects()[0], added) ||
		len(membership.GetFailedRemovedObjects()) != 1 || !proto.Equal(membership.GetFailedRemovedObjects()[0], removed) {
		t.Fatalf("SetObjectsMembership на offline-узле: resp=%v err=%v", membership, err)
	}
}

func newChangeEnvWithServer(t *testing.T) (*env, *fakengp.Server) {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return e, server
}

func TestHeldBeforeApplyAppliesAfterClientDeadline(t *testing.T) {
	testHeldChangeAppliesAfterClientDeadline(t, false)
}

func TestHeldAfterApplyAppliesAfterClientDeadline(t *testing.T) {
	testHeldChangeAppliesAfterClientDeadline(t, true)
}

func testHeldChangeAppliesAfterClientDeadline(t *testing.T, after bool) {
	t.Helper()
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	holdBody := `{"on":true,"after":false}`
	if after {
		holdBody = `{"on":true,"after":true}`
	}
	if rec := postControlPath(t, h, "/control/hold-change", holdBody); rec.Code != http.StatusNoContent {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })
	uid := fakeDeviceUID + "/VideoChannel.0"
	result := make(chan error, 1)
	ctx, cancel := context.WithTimeout(withToken(token), 40*time.Millisecond)
	defer cancel()
	go func() {
		_, err := e.cfg.ChangeConfig(ctx, &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
			Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("display_name", "Запись после deadline")},
		}}})
		result <- err
	}()
	waitForHold(t, h, true)
	if after {
		waitForCameraName(t, e, token, uid, "Запись после deadline")
	} else {
		unit := readChangeUnits(t, e, token, uid)[uid]
		if property := fakeProperty(unit, "display_name"); property != nil && property.GetValueString() == "Запись после deadline" {
			t.Fatal("режим before применил запись до снятия удержания")
		}
	}
	select {
	case err := <-result:
		if status.Code(err) != codes.DeadlineExceeded {
			t.Fatalf("клиентский вызов = %v, ожидали DEADLINE_EXCEEDED", err)
		}
	case <-time.After(time.Second):
		t.Fatal("клиентский вызов не завершился по deadline")
	}
	waitForHold(t, h, true)
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	waitForCameraName(t, e, token, uid, "Запись после deadline")
}

func waitForHold(t *testing.T, h http.Handler, want bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/hold-change", nil))
		var state struct {
			Waiting bool `json:"waiting"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err == nil && rec.Code == http.StatusOK && state.Waiting == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("hold waiting не стало %v: %d %s", want, rec.Code, rec.Body)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForCameraName(t *testing.T, e *env, token, uid, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		unit := readChangeUnits(t, e, token, uid)[uid]
		if property := fakeProperty(unit, "display_name"); property != nil && property.GetValueString() == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("display_name не стал %q: %v", want, unit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestResetConcurrentWithListCamerasNoDeadlock(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	client := domainpb.NewDomainServiceClient(e.conn)
	for i := 0; i < 200; i++ {
		done := make(chan error, 1)
		go func() {
			var wg sync.WaitGroup
			errs := make(chan error, 4)
			wg.Add(4)
			go func() {
				defer wg.Done()
				recorder := httptest.NewRecorder()
				h.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/reset", strings.NewReader(`{"fixture":"one-domain"}`)))
				if recorder.Code != http.StatusOK {
					errs <- fmt.Errorf("reset: %d %s", recorder.Code, recorder.Body)
				}
			}()
			go func() {
				defer wg.Done()
				body := fmt.Sprintf(`{"node":%q,"offline":%t}`, fakeServerUID, i%2 == 0)
				recorder := httptest.NewRecorder()
				h.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/node-offline", strings.NewReader(body)))
				if recorder.Code != http.StatusNoContent {
					errs <- fmt.Errorf("node-offline: %d %s", recorder.Code, recorder.Body)
				}
			}()
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(withToken(token), 2*time.Second)
				defer cancel()
				stream, err := client.ListCameras(ctx, &domainpb.ListCamerasRequest{})
				if err == nil {
					for {
						_, err = stream.Recv()
						if err != nil {
							break
						}
					}
				}
				if err != nil && !errors.Is(err, io.EOF) {
					errs <- fmt.Errorf("ListCameras: %w", err)
				}
			}()
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(withToken(token), 2*time.Second)
				defer cancel()
				stream, err := client.BatchGetCameras(ctx, &domainpb.BatchGetCamerasRequest{Items: []*domainpb.ResourceLocator{{AccessPoint: cameraUID}}})
				if err == nil {
					for {
						_, err = stream.Recv()
						if err != nil {
							break
						}
					}
				}
				if err != nil && !errors.Is(err, io.EOF) {
					errs <- fmt.Errorf("BatchGetCameras: %w", err)
				}
			}()
			wg.Wait()
			close(errs)
			for err := range errs {
				done <- err
				return
			}
			done <- nil
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("сброс и чтение камер взаимно заблокировались")
		}
	}
}

func TestHoldLetsOtherCallsThrough(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold on: %d %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _ = postControlPath(t, h, "/control/hold-change", `{"on":false}`) })
	uid := fakeDeviceUID + "/VideoChannel.0"
	first := make(chan error, 1)
	go func() {
		_, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
			Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("display_name", "Первая после снятия")},
		}}})
		first <- err
	}()
	waitForHold(t, h, true)
	resp, err := changeConfig(t, e, token, &configpb.Unit{
		Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{stringChangeProperty("display_name", "Вторая без удержания")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("второй ChangeConfig: resp=%v err=%v", resp, err)
	}
	waitForCameraName(t, e, token, uid, "Вторая без удержания")
	if rec := postControlPath(t, h, "/control/hold-change", `{"on":false}`); rec.Code != http.StatusNoContent {
		t.Fatalf("hold off: %d %s", rec.Code, rec.Body)
	}
	select {
	case err := <-first:
		if err != nil {
			t.Fatalf("первый ChangeConfig после снятия: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("первый ChangeConfig не вернулся после снятия удержания")
	}
	waitForCameraName(t, e, token, uid, "Первая после снятия")
}

func TestControlTokenTTL(t *testing.T) {
	e, server := newEnvServer(t)
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/token-ttl", `{"seconds":2}`); rec.Code != http.StatusNoContent {
		t.Fatalf("token-ttl: %d %s", rec.Code, rec.Body)
	}
	login := e.login(t)
	if login.GetExpiresIn() != 2 || login.GetExpiresAt() != "20261113T150002" {
		t.Fatalf("срок нового токена = %d, %q", login.GetExpiresIn(), login.GetExpiresAt())
	}
	*e.now = e.now.Add(3 * time.Second)
	_, err := e.cfg.ListUnits(withToken(login.GetTokenValue()), &configpb.ListUnitsRequest{})
	if status.Code(err) != codes.Unauthenticated || status.Convert(err).Message() != "expired auth token" {
		t.Fatalf("истёкший короткий токен = %v", err)
	}
}

func TestReplicaReadLagAndCentralCAS(t *testing.T) {
	envA, serverA := newChangeEnvWithServer(t)
	envB, serverB := newChangeEnvWithServer(t)
	tokenA := envA.login(t).GetTokenValue()
	tokenB := envB.login(t).GetTokenValue()
	controlA := httptest.NewServer(serverA.ControlHandler())
	controlB := httptest.NewServer(serverB.ControlHandler())
	t.Cleanup(controlA.Close)
	t.Cleanup(controlB.Close)
	postReplicaConfig(t, controlA.URL, fmt.Sprintf(`{"peer":%q,"delayMs":200,"primary":true}`, controlB.URL))
	postReplicaConfig(t, controlB.URL, fmt.Sprintf(`{"peer":%q,"delayMs":200}`, controlA.URL))

	kvA := sharedKVEnv{client: configpb.NewSharedKVStorageServiceClient(envA.conn), server: serverA, ctx: withToken(tokenA)}
	kvB := sharedKVEnv{client: configpb.NewSharedKVStorageServiceClient(envB.conn), server: serverB, ctx: withToken(tokenB)}
	created := kvA.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("leases.op", "", "owner-a"),
	}})
	waitForKVValue(t, kvB, "owner-a")
	updated := kvA.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("leases.op", created.GetUpdated()[0].GetRevision(), "owner-a-2"),
	}})
	conflict := kvB.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{
		setRecord("leases.op", created.GetUpdated()[0].GetRevision(), "owner-b"),
	}})
	if conflict.GetErrorCode() != configpb.SharedKVCommitResponse_EConflict {
		t.Fatalf("CAS на B по устаревшей ревизии = %v, ожидали EConflict", conflict)
	}

	uid := fakeDeviceUID + "/VideoChannel.0"
	resp, err := changeConfig(t, envA, tokenA, &configpb.Unit{Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "Видно после репликации"),
	}})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig на A: resp=%v err=%v", resp, err)
	}
	waitForCameraName(t, envA, tokenA, uid, "Видно после репликации")
	unitB := readChangeUnits(t, envB, tokenB, uid)[uid]
	if property := fakeProperty(unitB, "display_name"); property != nil && property.GetValueString() == "Видно после репликации" {
		t.Fatal("B увидел конфигурацию до задержки реплики")
	}
	waitForCameraName(t, envB, tokenB, uid, "Видно после репликации")
	waitForKVValue(t, kvB, "owner-a-2")
	if got := string(oneRecord(t, kvA, "configurator", "leases.op").GetChunkData()); got != "owner-a-2" {
		t.Fatalf("CAS на B всё же записал A: %q; updated=%v", got, updated)
	}

	resp, err = changeConfig(t, envB, tokenB, &configpb.Unit{Uid: uid, Type: "VideoChannel", Properties: []*configpb.Property{
		stringChangeProperty("display_name", "Запись через B"),
	}})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig через B: resp=%v err=%v", resp, err)
	}
	waitForCameraName(t, envA, tokenA, uid, "Запись через B")
}

func postReplicaConfig(t *testing.T, baseURL, body string) {
	t.Helper()
	resp, err := http.Post(baseURL+"/control/replicas", "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		t.Fatalf("/control/replicas: %s %s", resp.Status, bytes.TrimSpace(raw))
	}
}

func waitForKVValue(t *testing.T, e sharedKVEnv, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		got := e.get(t, &configpb.GetRecordsStreamRequest{Prefix: "configurator", Items: []*configpb.SharedKVRecordInfo{{Key: "leases.op"}}})
		if len(got) == 1 && string(got[0].GetChunkData()) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("реплика SharedKV не получила %q: %v", want, got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestControlNodeOfflineRejectsUnknownNode(t *testing.T) {
	_, server := newChangeEnvWithServer(t)
	rec := postControlPath(t, server.ControlHandler(), "/control/node-offline", `{"node":"unknown","offline":true}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("неизвестный узел: %d %s", rec.Code, rec.Body)
	}
}

func TestReplicaDelayedSharedConfigEvent(t *testing.T) {
	envA, serverA := newChangeEnvWithServer(t)
	envB, serverB := newChangeEnvWithServer(t)
	tokenA := envA.login(t).GetTokenValue()
	controlA := httptest.NewServer(serverA.ControlHandler())
	controlB := httptest.NewServer(serverB.ControlHandler())
	t.Cleanup(controlA.Close)
	t.Cleanup(controlB.Close)
	postReplicaConfig(t, controlA.URL, fmt.Sprintf(`{"peer":%q,"delayMs":150,"primary":true}`, controlB.URL))
	postReplicaConfig(t, controlB.URL, fmt.Sprintf(`{"peer":%q,"delayMs":150}`, controlA.URL))

	n := &notifierEnv{env: envB, server: serverB, client: eventspb.NewDomainNotifierClient(envB.conn), token: envB.login(t).GetTokenValue()}
	filters := includeEventTypes(eventspb.EEventType_ET_SharedConfigChangedEvent)
	stream, cancel := n.pull(t, "replica-shared", filters)
	defer cancel()
	n.awaitActive(t, "replica-shared", filters)
	kvA := sharedKVEnv{client: configpb.NewSharedKVStorageServiceClient(envA.conn), server: serverA, ctx: withToken(tokenA)}
	kvA.commit(t, &configpb.SharedKVCommitRequest{Prefix: "configurator", Set: []*configpb.SharedKVRecord{setRecord("leases.op", "", "owner")}})
	result := make(chan *eventspb.Events, 1)
	go func() {
		for {
			packet, err := stream.Recv()
			if err != nil || len(packet.GetItems()) > 0 {
				result <- packet
				return
			}
		}
	}()
	select {
	case packet := <-result:
		t.Fatalf("событие на B пришло до задержки реплики: %v", packet)
	case <-time.After(60 * time.Millisecond):
	}
	select {
	case packet := <-result:
		if packet == nil || len(packet.GetItems()) != 1 {
			t.Fatalf("пакет события реплики = %v", packet)
		}
		body := &eventspb.SharedConfigChangedEvent{}
		if err := packet.GetItems()[0].GetBody().UnmarshalTo(body); err != nil {
			t.Fatal(err)
		}
		if body.GetName() != "roles/configurator/leases.op" || body.GetAction() != eventspb.SharedConfigChangedEvent_ADDED {
			t.Fatalf("событие реплики = %v", body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("событие на B не пришло после задержки реплики")
	}
}
