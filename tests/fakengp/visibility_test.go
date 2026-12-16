package fakengp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
)

const visibilityRole = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbc1"
const visibilitySecondAP = "30000038-0000-4000-8000-000000000000"

func visibilityConn(t *testing.T, server *fakengp.Server) *ngp.Conn {
	t.Helper()
	dial, stop := fakengp.ServeBufconn(server)
	t.Cleanup(stop)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithContextDialer(dial), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func visibilitySession(t *testing.T, conn *ngp.Conn, login, password string) ngp.Session {
	t.Helper()
	session, err := conn.Authenticate(t.Context(), login, password)
	if err != nil {
		t.Fatal(err)
	}
	return session
}

func visibilityControl(t *testing.T, server *fakengp.Server, path, body string) {
	t.Helper()
	resp := postControlPath(t, server.ControlHandler(), path, body)
	if resp.Code != http.StatusNoContent && resp.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, resp.Code, resp.Body)
	}
}

func setVisibilityACL(t *testing.T, client securitypb.SecurityServiceClient, admin, ap string, access securitypb.ECameraAccess) {
	t.Helper()
	resp, err := client.SetObjectPermissions(withToken(admin), &securitypb.SetObjectPermissionsRequest{
		RoleId: visibilityRole,
		Permissions: &securitypb.ObjectsPermissions{
			CameraAccess: map[string]securitypb.ECameraAccess{ap: access},
		},
	})
	if err != nil || len(resp.GetFailed()) > 0 {
		t.Fatalf("SetObjectPermissions: %v, %v", resp, err)
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:938-955, :778-789 — права и роли нового сеанса.
func TestVisibilitySessionRoles(t *testing.T) {
	e, server, client, admin := securityEnv(t, fakengp.Options{})
	const login = "visibility"
	limitedSecurityUser(t, e, client, admin, visibilityRole, login)
	conn := visibilityConn(t, server)
	session := visibilitySession(t, conn, login, "Limited-pass-1")
	if !slices.Equal(session.RoleIDs, []string{visibilityRole}) {
		t.Errorf("роли при входе: %v", session.RoleIDs)
	}
	limited, err := e.auth.AuthenticateEx2(t.Context(), &authpb.AuthenticateRequest{
		UserName: login, Password: "Limited-pass-1",
	})
	if err != nil || limited.GetIsUnrestricted() {
		t.Errorf("is_unrestricted у ограниченного сеанса: %v, %v", limited.GetIsUnrestricted(), err)
	}
	if !e.login(t).GetIsUnrestricted() {
		t.Error("у администратора нет is_unrestricted")
	}
	_, err = client.ChangeConfig(withToken(admin), &securitypb.ChangeConfigRequest{
		RemovedUsersAssignments: []*securitypb.UserAssignment{{UserId: session.UserID, RoleId: visibilityRole}},
		AddedUsersAssignments:   []*securitypb.UserAssignment{{UserId: session.UserID, RoleId: builtinAdminRoleID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := conn.Renew(t.Context(), session, *e.now)
	if err != nil || !slices.Equal(renewed.RoleIDs, []string{builtinAdminRoleID}) {
		t.Errorf("роли после продления: %v, ошибка %v", renewed.RoleIDs, err)
	}
	raw, err := e.auth.RenewSession2(withToken(session.Token), &authpb.RenewSessionRequest{})
	if err != nil || !raw.GetIsUnrestricted() {
		t.Errorf("is_unrestricted после продления: %v, ошибка %v", raw.GetIsUnrestricted(), err)
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:601-621,
// ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2090-2129,
// ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:710-726, :1412-1421.
func TestVisibilityForms(t *testing.T) {
	e, server, client, admin := securityEnv(t, fakengp.Options{})
	const login = "visibility"
	token := limitedSecurityUser(t, e, client, admin, visibilityRole, login)
	grantDevices(t, client, admin, visibilityRole)
	conn := visibilityConn(t, server)
	ctx := withToken(token)
	const channel = fakeDeviceUID + "/VideoChannel.0"
	for _, tc := range []struct {
		name   string
		access securitypb.ECameraAccess
		armed  bool
		owner  string
		form   ngp.UnitForm
	}{
		{"запрещено", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID, false, "", ngp.FormOpaque},
		{"архив", securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE, false, "", ngp.FormReadOnly},
		{"наблюдение", securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING, false, "", ngp.FormReadOnly},
		{"без охраны", securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION, false, "", ngp.FormOpaque},
		{"общая охрана", securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION, true, "", ngp.FormReadOnly},
		{"своя охрана", securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION, true, login, ngp.FormReadOnly},
		{"чужая охрана", securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION, true, "other", ngp.FormOpaque},
		{"полный", securitypb.ECameraAccess_CAMERA_ACCESS_FULL, false, "", ngp.FormFull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setVisibilityACL(t, client, admin, cameraUID, tc.access)
			if tc.access == securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION {
				visibilityControl(t, server, "/control/events", fmt.Sprintf(
					`{"type":"camera.arm","accessPoint":%q,"armed":%t,"login":%q}`, cameraUID, tc.armed, tc.owner))
			}
			ap, err := conn.ListUnitsByAccessPointsComplete(ctx, []string{cameraUID}, 5)
			if err != nil || len(ap.Units) != 1 || ap.Units[0].Form != tc.form {
				t.Errorf("по AP: %v, ошибка %v, ожидалась форма %v", ap, err, tc.form)
			}
			units, notFound, _, err := conn.ListUnitsStream(ctx, []string{channel, fakeDeviceUID}, 5)
			if err != nil || len(units) != 2 || len(notFound) != 0 {
				t.Fatalf("по uid: %d объектов, not_found=%v, ошибка %v", len(units), notFound, err)
			}
			for _, unit := range units {
				if unit.Form != tc.form {
					t.Errorf("%s: форма %v, ожидалась %v", unit.UID, unit.Form, tc.form)
				}
				if unit.UID == channel && tc.form == ngp.FormOpaque {
					if len(unit.Children) == 0 {
						t.Error("у непрозрачного канала пропали дети")
					}
					for _, child := range unit.Children {
						if child.Form != ngp.FormOpaque {
							t.Errorf("форма ребёнка %s: %v", child.UID, child.Form)
						}
					}
				}
			}
			raw := listFakeUnits(t, e, token, 0, fakeDeviceUID, channel)
			device, video := raw.GetUnits()[0], raw.GetUnits()[1]
			deviceChannel := fakeChild(device, channel)
			if deviceChannel == nil || !deviceChannel.GetStripped() {
				t.Fatal("у устройства нет укороченного видеоканала")
			}
			if tc.form == ngp.FormOpaque {
				assertOpaqueDescriptor(t, deviceChannel)
				assertOpaqueDescriptor(t, video)
			}
			if tc.form == ngp.FormReadOnly {
				password := fakeProperty(device, "password")
				if !password.GetReadonly() || password.GetValueString() == "" ||
					strings.Trim(password.GetValueString(), "*") != "" {
					t.Error("пароль устройства должен быть замаскирован и доступен только для чтения")
				}
				for _, child := range video.GetUnits() {
					for _, prop := range child.GetProperties() {
						if !prop.GetReadonly() {
							t.Errorf("%s: свойство %s доступно на запись", child.GetUid(), prop.GetId())
						}
					}
				}
			}
			if tc.form == ngp.FormFull {
				mic := fakeChild(video, fakeDeviceUID+"/Microphone.0")
				if mic == nil {
					t.Fatal("в полном видеоканале нет микрофона")
				}
				assertOpaqueDescriptor(t, mic)
			}
		})
	}
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	root, err := conn.ListUnitsByAccessPointsComplete(withToken(admin), []string{cameraUID}, 5)
	if err != nil || len(root.Units) != 1 || root.Units[0].Form != ngp.FormFull {
		t.Errorf("неограниченная роль: %v, %v", root, err)
	}
}

func assertOpaqueDescriptor(t *testing.T, unit *configpb.UnitDescriptor) {
	t.Helper()
	if unit.GetUid() == "" || unit.GetType() == "" || len(unit.GetProperties()) != 0 || len(unit.GetTraits()) != 0 ||
		unit.GetDisplayName() != "" || unit.GetDisplayId() != "" || len(unit.GetFactory()) != 0 ||
		len(unit.GetResetOperations()) != 0 || unit.GetStatus() != configpb.EUnitStatus_UNIT_STATUS_UNSPECIFIED {
		t.Errorf("непрозрачная форма %s: %v", unit.GetUid(), unit)
	}
	for _, child := range unit.GetUnits() {
		assertOpaqueDescriptor(t, child)
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:155-178 — весь путь DeviceIpint требует DEVICES_SETUP.
// ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:689-704 — отдельный AVDetector обслуживает свой конфигуратор.
func TestVisibilityDevicesSetupBarrier(t *testing.T) {
	e, _, client, admin := securityEnv(t, fakengp.Options{})
	token := limitedSecurityUser(t, e, client, admin, visibilityRole, "visibility")
	channel := fakeDeviceUID + "/VideoChannel.0"
	stream := channel + "/Streaming.0"
	assertHidden(t, e, token, fakeDeviceUID, channel, stream)
	resp, err := e.cfg.ListUnitsByAccessPoints(withToken(token), &configpb.ListUnitsByAccessPointsRequest{AccessPoints: []string{cameraUID}})
	if err != nil || !slices.Equal(resp.GetNotFoundObjects(), []string{cameraUID}) {
		t.Errorf("барьер по AP: %v, %v", resp, err)
	}
	detector := loadOneDomain(t, nil).Detectors[0].UID
	if resp := listFakeUnits(t, e, token, 5, "hosts/"+fakeServerUID, detector); len(resp.GetUnits()) != 2 {
		t.Errorf("узел или детектор пропал: %v", resp.GetNotFoundObjects())
	}
	if resp := listFakeUnits(t, e, admin, 5, fakeDeviceUID, channel, stream); len(resp.GetUnits()) != 3 {
		t.Errorf("с DEVICES_SETUP: %v", resp.GetNotFoundObjects())
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1935-1938, :1978-2009 — AP порции и отдельный список отказов.
func TestVisibilityAPStreamFaults(t *testing.T) {
	e, server := loadedEnv(t)
	admin := e.login(t).GetTokenValue()
	conn := visibilityConn(t, server)
	aps := []string{cameraUID, visibilitySecondAP}
	ctx := withToken(admin)
	t.Run("отказ второй порции", func(t *testing.T) {
		visibilityControl(t, server, "/control/ap-stream", `{"unreachablePortion":2}`)
		stream, err := e.cfg.ListUnitsByAccessPointsStream(ctx, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: aps, PortionSize: 1})
		if err != nil {
			t.Fatal(err)
		}
		first, err := stream.Recv()
		if err != nil || len(first.GetUnits()) != 1 || !first.GetMoreData() {
			t.Fatalf("первая порция: %v, %v", first, err)
		}
		second, err := stream.Recv()
		if err != nil || !slices.Equal(second.GetUnreachableObjects(), aps[1:]) || second.GetMoreData() {
			t.Errorf("вторая порция: %v, %v", second, err)
		}
	})
	t.Run("обрыв", func(t *testing.T) {
		visibilityControl(t, server, "/control/ap-stream", `{"breakAfterPortion":1}`)
		stream, err := e.cfg.ListUnitsByAccessPointsStream(ctx, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: aps, PortionSize: 1})
		if err != nil {
			t.Fatal(err)
		}
		if first, err := stream.Recv(); err != nil || len(first.GetUnits()) != 1 || !first.GetMoreData() {
			t.Fatalf("первая порция: %v, %v", first, err)
		}
		if _, err := stream.Recv(); status.Code(err) != codes.Unavailable {
			t.Errorf("после обрыва: %v", err)
		}
	})
	t.Run("итог адаптера и счётчик", func(t *testing.T) {
		server.ResetCalls()
		visibilityControl(t, server, "/control/ap-stream", `{"unreachablePortion":1}`)
		result, err := conn.ListUnitsByAccessPointsComplete(ctx, aps, 5)
		if err != nil || !slices.Equal(result.Unresolved, aps) || len(result.NotFound) != 0 {
			t.Errorf("итог AP: %v, %v", result, err)
		}
		resp := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/control/calls?details=1", nil))
		var calls struct {
			APStreamByLogin map[string]int `json:"apStreamByLogin"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &calls); err != nil || calls.APStreamByLogin["root"] < 2 {
			t.Fatalf("счётчик по логину: %v, %v", calls, err)
		}
		count := calls.APStreamByLogin["root"]
		if got := server.APStreamCallsByLogin("root"); got != count {
			t.Errorf("вызовы логина root: %d, ожидали %d", got, count)
		}
		if got := server.APStreamCallsByToken(admin); got != count {
			t.Errorf("вызовы токена: %d, ожидали %d", got, count)
		}
		if got := server.APStreamCallsByToken(e.login(t).GetTokenValue()); got != 0 {
			t.Errorf("у нового токена %d вызовов", got)
		}
	})
}

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4450-4479,
// ../ngp.axxon/BL/NativeBL/ConfigSnapshot.cpp:169-219 — запись пакета и перечитывание ACL разнесены.
func TestVisibilityDelayedACL(t *testing.T) {
	e, server, client, admin := securityEnv(t, fakengp.Options{})
	token := limitedSecurityUser(t, e, client, admin, visibilityRole, "visibility")
	grantDevices(t, client, admin, visibilityRole)
	conn := visibilityConn(t, server)
	ctx := withToken(token)
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	visibilityControl(t, server, "/control/acl-delay", `{"millis":300}`)
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	read := func() ngp.UnitForm {
		t.Helper()
		result, err := conn.ListUnitsByAccessPointsComplete(ctx, []string{cameraUID}, 5)
		if err != nil || len(result.Units) != 1 {
			t.Fatalf("AP: %v, %v", result, err)
		}
		return result.Units[0].Form
	}
	if got := read(); got != ngp.FormFull {
		t.Errorf("сразу после записи: %v", got)
	}
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		if read() == ngp.FormOpaque {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("ACL не применился")
}

func visibilityEvent(t *testing.T, events <-chan ngp.Event, match func(ngp.Event) bool) ngp.Event {
	t.Helper()
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case event, ok := <-events:
			if !ok {
				t.Fatal("подписка закрылась")
			}
			if match(event) {
				return event
			}
		case <-timeout.C:
			t.Fatal("ожидаемое событие не пришло")
		}
	}
}

func visibilitySubscribe(t *testing.T, conn *ngp.Conn, e *env, id string) <-chan ngp.Event {
	t.Helper()
	session := visibilitySession(t, conn, "root", testPassword)
	events, err := conn.Subscribe(t.Context(), ngp.SubscribeOptions{ID: id, Session: session, Now: func() time.Time { return *e.now }})
	if err != nil {
		t.Fatal(err)
	}
	visibilityEvent(t, events, func(ev ngp.Event) bool { return ev.Kind == ngp.KindResync })
	return events
}

// NGP: ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1728-1777,
// ../ngp.axxon/BL/NativeBL/SecurityService.cpp:2576-2605, :3949-3964, :4450-4479;
// ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:259-272.
func TestVisibilityACLEvents(t *testing.T) {
	e, server, client, admin := securityEnv(t, fakengp.Options{EventHeartbeat: 10 * time.Millisecond})
	newSecurityRole(t, client, admin, visibilityRole, "visibility-role")
	conn := visibilityConn(t, server)
	events := visibilitySubscribe(t, conn, e, "visibility-acl")
	local := func(ev ngp.Event) bool {
		return ev.Kind == ngp.KindConfig && ev.Source == ngp.SourceConfig && ev.Name == fakeDeviceUID
	}
	shared := func(ev ngp.Event) bool { return ev.Kind == ngp.KindConfig && ev.Source == ngp.SourceShared }
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	if ev := visibilityEvent(t, events, local); ev.Type != "DeviceIpint" || ev.Node != fakeServerUID || ev.Etag == "" || ev.Action != ngp.ActionChanged {
		t.Errorf("событие 44: %+v", ev)
	}
	grantFolder(t, client, admin, visibilityRole, loadOneDomain(t, nil).Folders[0].UID, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	if ev := visibilityEvent(t, events, shared); ev.Name == "" || ev.Etag == "" {
		t.Errorf("событие 80 группы: %+v", ev)
	}
	grantDevices(t, client, admin, visibilityRole)
	if ev := visibilityEvent(t, events, shared); ev.Name != "security/SecurityManager.0" {
		t.Errorf("событие 80 глобальных прав: %+v", ev)
	}
	newSecurityRole(t, client, admin, "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbc2", "next-role")
	if ev := visibilityEvent(t, events, shared); ev.Name != "security/SecurityManager.0" {
		t.Errorf("событие 80 ролей: %+v", ev)
	}
	visibilityControl(t, server, "/control/events/drop-next", `{"type":44}`)
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	setVisibilityACL(t, client, admin, cameraUID, securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
	grantDevices(t, client, admin, visibilityRole)
	count := 0
	visibilityEvent(t, events, func(ev ngp.Event) bool {
		if local(ev) {
			count++
		}
		return shared(ev)
	})
	if count != 1 {
		t.Errorf("после потери одного из двух событий 44 пришло %d", count)
	}
}

// NGP: ../ngp.axxon/BL/LogicServer/Zone.cpp:52-69, :109-130;
// ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1511-1538 — состояние зоны и инициатор частной охраны.
func TestVisibilityArmEvents(t *testing.T) {
	e, server := loadedEnv(t)
	conn := visibilityConn(t, server)
	visibilityControl(t, server, "/control/events", fmt.Sprintf(`{"type":"camera.arm","accessPoint":%q,"armed":true,"login":"visibility"}`, cameraUID))
	events := visibilitySubscribe(t, conn, e, "visibility-arm")
	pick := func(ap string) func(ngp.Event) bool {
		return func(ev ngp.Event) bool { return ev.Kind == ngp.KindArm && ev.Name == ap }
	}
	cameraCount := len(loadOneDomain(t, nil).Cameras)
	seen := map[string]ngp.Event{}
	visibilityEvent(t, events, func(ev ngp.Event) bool {
		if ev.Kind == ngp.KindArm {
			seen[ev.Name] = ev
		}
		return len(seen) == cameraCount
	})
	if ev := seen[cameraUID]; ev.Action != ngp.ArmPrivate || ev.Login != "visibility" {
		t.Errorf("частная охрана в снимке: %+v", ev)
	}
	if ev := seen[visibilitySecondAP]; ev.Action != ngp.Disarm || ev.Login != "" {
		t.Errorf("начальное состояние другой камеры: %+v", ev)
	}
	visibilityControl(t, server, "/control/events", fmt.Sprintf(`{"type":"camera.arm","accessPoint":%q,"armed":false}`, cameraUID))
	if ev := visibilityEvent(t, events, pick(cameraUID)); ev.Action != ngp.Disarm || ev.Login != "" {
		t.Errorf("снятие охраны: %+v", ev)
	}
}
