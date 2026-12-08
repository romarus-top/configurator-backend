package fakengp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	macroID1 = "10000000-0000-4000-8000-000000000001"
	macroID2 = "10000000-0000-4000-8000-000000000002"
	macroID3 = "10000000-0000-4000-8000-000000000003"
)

func newMacrosEnv(t *testing.T, opts fakengp.Options) (*env, *fakengp.Server, logicpb.LogicServiceClient, securitypb.SecurityServiceClient, string) {
	t.Helper()
	e, server, security, token := securityEnv(t, opts)
	return e, server, logicpb.NewLogicServiceClient(e.conn), security, token
}

func testMacro(id, name string) *logicpb.MacroConfig {
	return &logicpb.MacroConfig{
		Guid: id,
		Name: name,
		Mode: &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}},
		Conditions: map[int32]*logicpb.MacroCondition{
			1: {Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "MotionDetected", SourceAp: "detector-ap"}}},
		},
		Rules: map[int32]*logicpb.MacroRule{
			1: {Type: &logicpb.MacroRule_Timeout{Timeout: &logicpb.MacroTimeoutRule{TimeoutMs: 1000}}},
		},
		CameraBindings: []string{"camera-ap"},
	}
}

func addTestMacro(t *testing.T, client logicpb.LogicServiceClient, token string, macro *logicpb.MacroConfig) {
	t.Helper()
	if _, err := client.ChangeMacros(withToken(token), &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{macro}}); err != nil {
		t.Fatal(err)
	}
}

func TestListMacrosPaged(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	for _, id := range []string{macroID3, macroID1, macroID2} {
		addTestMacro(t, client, token, testMacro(id, "macro-"+id[len(id)-1:]))
	}

	first, err := client.ListMacros(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.GetItems()) != 2 || first.GetItems()[0].GetGuid() != macroID1 || first.GetItems()[1].GetGuid() != macroID2 || first.GetNextPageToken() == "" {
		t.Fatalf("первая страница: %v, next=%q", first.GetItems(), first.GetNextPageToken())
	}
	for _, macro := range first.GetItems() {
		if len(macro.GetConditions()) != 0 || len(macro.GetRules()) != 0 || macro.GetName() == "" || macro.GetMode() == nil {
			t.Fatalf("STRIPPED макрос: %v", macro)
		}
	}
	second, err := client.ListMacros(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL, PageSize: 2, PageToken: first.GetNextPageToken()})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.GetItems()) != 1 || second.GetItems()[0].GetGuid() != macroID3 || second.GetNextPageToken() != "" || len(second.GetItems()[0].GetRules()) != 1 {
		t.Fatalf("вторая FULL-страница: %v, next=%q", second.GetItems(), second.GetNextPageToken())
	}

	stream, err := client.ListMacrosV2(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	var streamed []*logicpb.MacroConfig
	for {
		page, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		streamed = append(streamed, page.GetItems()...)
		if page.GetNextPageToken() == "" {
			break
		}
	}
	if len(streamed) != 3 || streamed[0].GetGuid() != macroID1 || streamed[2].GetGuid() != macroID3 {
		t.Fatalf("ListMacrosV2: %v", streamed)
	}
}

func TestBatchGetNotFoundAndNoAccess(t *testing.T) {
	e, _, client, security, adminToken := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, adminToken, testMacro(macroID1, "hidden"))
	roleID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	limitedToken := limitedSecurityUser(t, e, security, adminToken, roleID, "macro.limited")
	missingID := "10000000-0000-4000-8000-000000000099"

	resp, err := client.BatchGetMacros(withToken(limitedToken), &logicpb.BatchGetMacrosRequest{MacrosIds: []string{macroID1, missingID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetItems()) != 0 || len(resp.GetNotFoundMacros()) != 2 {
		t.Fatalf("без FULL: items=%v not_found=%v", resp.GetItems(), resp.GetNotFoundMacros())
	}
	list, err := client.ListMacros(withToken(limitedToken), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	if err != nil || len(list.GetItems()) != 0 {
		t.Fatalf("ListMacros без FULL: %v, err=%v", list, err)
	}

	if _, err := security.SetMacrosPermissions(withToken(adminToken), &securitypb.SetMacrosPermissionsRequest{
		RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{macroID1: securitypb.EMacrosAccess_MACROS_ACCESS_FULL},
	}); err != nil {
		t.Fatal(err)
	}
	resp, err = client.BatchGetMacros(withToken(limitedToken), &logicpb.BatchGetMacrosRequest{MacrosIds: []string{macroID1, missingID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetItems()) != 1 || resp.GetItems()[0].GetGuid() != macroID1 || len(resp.GetNotFoundMacros()) != 1 || resp.GetNotFoundMacros()[0] != missingID {
		t.Fatalf("с FULL: items=%v not_found=%v", resp.GetItems(), resp.GetNotFoundMacros())
	}
}

func TestReadFormStable(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, token, testMacro(macroID1, "stable"))
	read := func() []byte {
		t.Helper()
		resp, err := client.BatchGetMacros(withToken(token), &logicpb.BatchGetMacrosRequest{MacrosIds: []string{macroID1}})
		if err != nil || len(resp.GetItems()) != 1 {
			t.Fatalf("BatchGetMacros: %v, err=%v", resp, err)
		}
		raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(resp.GetItems()[0])
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	first := read()
	second := read()
	if !bytes.Equal(first, second) {
		t.Fatalf("два чтения различаются: %x != %x", first, second)
	}
	list, err := client.ListMacros(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	if err != nil || len(list.GetItems()) != 1 {
		t.Fatalf("ListMacros FULL: %v, err=%v", list, err)
	}
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(list.GetItems()[0])
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, raw) {
		t.Fatal("ListMacros FULL и BatchGetMacros вернули разную форму")
	}
}

func getTestMacro(t *testing.T, client logicpb.LogicServiceClient, token, id string) *logicpb.MacroConfig {
	t.Helper()
	resp, err := client.BatchGetMacros(withToken(token), &logicpb.BatchGetMacrosRequest{MacrosIds: []string{id}})
	if err != nil || len(resp.GetItems()) != 1 {
		t.Fatalf("BatchGetMacros(%s): %v, err=%v", id, resp, err)
	}
	return resp.GetItems()[0]
}

func changeTestMacro(t *testing.T, client logicpb.LogicServiceClient, token string, req *logicpb.ChangeMacrosRequest) error {
	t.Helper()
	_, err := client.ChangeMacros(withToken(token), req)
	return err
}

func TestChangeMacrosMapKeys(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	initial := testMacro(macroID1, "before")
	initial.Conditions[2] = &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "keep-condition"}}}
	initial.Rules[2] = &logicpb.MacroRule{Type: &logicpb.MacroRule_Abort{Abort: &logicpb.MacroAbortRule{}}}
	addTestMacro(t, client, token, initial)

	replacement := &logicpb.MacroRule{Type: &logicpb.MacroRule_Abort{Abort: &logicpb.MacroAbortRule{}}}
	condition := &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "new-condition"}}}
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{
		Guid: macroID1, Name: "after", Mode: &logicpb.MacroMode{Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: condition}, Rules: map[int32]*logicpb.MacroRule{1: replacement},
		CameraBindings: []string{"new-binding"},
	}}}); err != nil {
		t.Fatal(err)
	}
	got := getTestMacro(t, client, token, macroID1)
	if got.GetName() != "after" || got.GetMode().GetEnabled() || len(got.GetCameraBindings()) != 1 || got.GetCameraBindings()[0] != "new-binding" {
		t.Fatalf("scalar/mode/bindings после modified: %v", got)
	}
	if len(got.GetRules()) != 2 || !proto.Equal(got.GetRules()[1], replacement) || !proto.Equal(got.GetRules()[2], initial.GetRules()[2]) {
		t.Fatalf("rules после слияния: %v", got.GetRules())
	}
	if len(got.GetConditions()) != 2 || !proto.Equal(got.GetConditions()[1], condition) || !proto.Equal(got.GetConditions()[2], initial.GetConditions()[2]) {
		t.Fatalf("conditions после слияния: %v", got.GetConditions())
	}
}

func TestChangeMacrosRemoveKey(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	initial := testMacro(macroID1, "tombstones")
	initial.Conditions[2] = &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "remove-condition"}}}
	initial.Rules[2] = &logicpb.MacroRule{Type: &logicpb.MacroRule_Abort{Abort: &logicpb.MacroAbortRule{}}}
	addTestMacro(t, client, token, initial)
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{
		Guid: macroID1, Name: initial.GetName(), Mode: initial.GetMode(),
		Conditions: map[int32]*logicpb.MacroCondition{2: {}}, Rules: map[int32]*logicpb.MacroRule{2: {}},
	}}}); err != nil {
		t.Fatal(err)
	}
	got := getTestMacro(t, client, token, macroID1)
	if len(got.GetRules()) != 1 || got.GetRules()[1] == nil || got.GetRules()[2] != nil || len(got.GetConditions()) != 1 || got.GetConditions()[2] != nil {
		t.Fatalf("надгробия не удалили ключи: %v", got)
	}
}

func TestChangeMacrosEmptyMapKeepsKeys(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, token, testMacro(macroID1, "empty-maps"))
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{
		Guid: macroID1, Name: "empty-maps", Mode: testMacro(macroID1, "").GetMode(),
		Conditions: map[int32]*logicpb.MacroCondition{}, Rules: map[int32]*logicpb.MacroRule{}, CameraBindings: []string{},
	}}}); err != nil {
		t.Fatal(err)
	}
	got := getTestMacro(t, client, token, macroID1)
	if len(got.GetRules()) != 1 || len(got.GetConditions()) != 1 || len(got.GetCameraBindings()) != 0 {
		t.Fatalf("пустые map/bindings: %v", got)
	}
}

func TestChangeMacrosCreateAndReplace(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	created := testMacro(macroID1, "created-by-modified")
	created.Rules = nil
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{created}}); err != nil {
		t.Fatal(err)
	}
	if got := getTestMacro(t, client, token, macroID1); got.GetName() != created.GetName() {
		t.Fatalf("modified несуществующего: %v", got)
	}
	replacement := testMacro(macroID1, "replaced-by-added")
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{replacement}}); err != nil {
		t.Fatal(err)
	}
	if got := getTestMacro(t, client, token, macroID1); !proto.Equal(got, replacement) {
		t.Fatalf("added существующего: got=%v want=%v", got, replacement)
	}
}

func TestChangeMacrosRemovedUnknownInvalidArgument(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, token, testMacro(macroID1, "must-stay"))
	err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{
		RemovedMacros:  []string{macroID2},
		ModifiedMacros: []*logicpb.MacroConfig{{Guid: macroID1, Name: "must-not-write", Mode: testMacro(macroID1, "").GetMode()}},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("removed несуществующего = %v", err)
	}
	if got := getTestMacro(t, client, token, macroID1); got.GetName() != "must-stay" {
		t.Fatalf("отказ removed изменил другой макрос: %v", got)
	}
}

func TestChangeMacrosCheckWithoutTypeInternal(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	macro := testMacro(macroID1, "bad-check")
	macro.Rules[1] = &logicpb.MacroRule{Type: &logicpb.MacroRule_Check{Check: &logicpb.MacroCheckRule{}}}
	err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{macro}})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
		t.Fatalf("check без record/arming = %v", err)
	}
}

func TestChangeMacrosWithoutModeInternal(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	macro := testMacro(macroID1, "without-mode")
	macro.Mode = nil
	err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{macro}})
	if status.Code(err) != codes.Internal {
		t.Fatalf("макрос без mode = %v", err)
	}
}

func TestMacrosAccessFull(t *testing.T) {
	e, _, client, security, adminToken := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, adminToken, testMacro(macroID1, "existing"))
	roleID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2"
	limitedToken := limitedSecurityUser(t, e, security, adminToken, roleID, "macro.writer")

	err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{Guid: macroID1, Mode: testMacro(macroID1, "").GetMode()}}})
	if status.Code(err) != codes.NotFound {
		t.Fatalf("modified без FULL = %v", err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{RemovedMacros: []string{macroID1}}); status.Code(err) != codes.NotFound {
		t.Fatalf("removed без FULL = %v", err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{testMacro(macroID2, "new-by-modified")}}); status.Code(err) != codes.NotFound {
		t.Fatalf("modified нового без FULL = %v", err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{testMacro(macroID2, "new-by-added")}}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("added без FULL = %v", err)
	}

	if _, err := security.SetMacrosPermissions(withToken(adminToken), &securitypb.SetMacrosPermissionsRequest{
		RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{macroID1: securitypb.EMacrosAccess_MACROS_ACCESS_FULL},
	}); err != nil {
		t.Fatal(err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{Guid: macroID1, Name: "full", Mode: testMacro(macroID1, "").GetMode()}}}); err != nil {
		t.Fatalf("modified с FULL: %v", err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{RemovedMacros: []string{macroID1}}); err != nil {
		t.Fatalf("removed с FULL: %v", err)
	}
	if _, err := security.SetMacrosPermissions(withToken(adminToken), &securitypb.SetMacrosPermissionsRequest{
		RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{macroID2: securitypb.EMacrosAccess_MACROS_ACCESS_FULL},
	}); err != nil {
		t.Fatal(err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{testMacro(macroID2, "added-full")}}); err != nil {
		t.Fatalf("added с объектным FULL: %v", err)
	}
	if _, err := security.SetGlobalPermissions(withToken(adminToken), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		roleID: {DefaultMacrosAccess: securitypb.EMacrosAccess_MACROS_ACCESS_FULL},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := changeTestMacro(t, client, limitedToken, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{testMacro(macroID3, "default-full")}}); err != nil {
		t.Fatalf("added с default_macros_access FULL: %v", err)
	}
}

func TestChangeMacrosEventAndNoop(t *testing.T) {
	e, server, client, _, token := newMacrosEnv(t, fakengp.Options{})
	n := &notifierEnv{env: e, server: server, client: eventspb.NewDomainNotifierClient(e.conn), token: token}
	filters := includeEventTypes(eventspb.EEventType_ET_MacroConfigEvent)
	stream, cancel := n.pull(t, "macro-config", filters)
	defer cancel()
	n.awaitActive(t, "macro-config", filters)
	type recvResult struct {
		event *eventspb.Event
		err   error
	}
	received := make(chan recvResult, 10)
	go func() {
		for {
			packet, err := stream.Recv()
			if err != nil {
				received <- recvResult{err: err}
				return
			}
			for _, event := range packet.GetItems() {
				received <- recvResult{event: event}
			}
		}
	}()
	expectEvent := func(id string, incident logicpb.MacroConfigEvent_EventCase) {
		t.Helper()
		select {
		case result := <-received:
			if result.err != nil {
				t.Fatal(result.err)
			}
			body := &logicpb.MacroConfigEvent{}
			if err := result.event.GetBody().UnmarshalTo(body); err != nil {
				t.Fatal(err)
			}
			if body.GetMacro() != id || body.GetIncident() != incident || body.GetEtag() == "" {
				t.Fatalf("MacroConfigEvent: %v", body)
			}
		case <-time.After(time.Second):
			t.Fatal("нет MacroConfigEvent")
		}
	}

	addTestMacro(t, client, token, testMacro(macroID1, "event"))
	expectEvent(macroID1, logicpb.MacroConfigEvent_ADDED)
	unchanged := getTestMacro(t, client, token, macroID1)
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{unchanged}}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-received:
		t.Fatalf("no-op дал событие: %v", result.event)
	case <-time.After(100 * time.Millisecond):
	}
	unchanged.Name = "changed"
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{unchanged}}); err != nil {
		t.Fatal(err)
	}
	expectEvent(macroID1, logicpb.MacroConfigEvent_CHANGED)
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{RemovedMacros: []string{macroID1}}); err != nil {
		t.Fatal(err)
	}
	expectEvent(macroID1, logicpb.MacroConfigEvent_REMOVED)
}

func TestLaunchDisabledMacro(t *testing.T) {
	_, server, client, _, token := newMacrosEnv(t, fakengp.Options{})
	macro := testMacro(macroID1, "disabled")
	macro.Mode.Enabled = false
	addTestMacro(t, client, token, macro)
	resp, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1})
	if err != nil || !proto.Equal(resp, &logicpb.LaunchMacroResponse{}) {
		t.Fatalf("LaunchMacro выключенного: resp=%v err=%v", resp, err)
	}

	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/macros", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /control/macros: %d %s", rec.Code, rec.Body)
	}
	var state struct {
		Launches []struct {
			GUID  string `json:"guid"`
			Login string `json:"login"`
			At    string `json:"at"`
		} `json:"launches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Launches) != 1 || state.Launches[0].GUID != macroID1 || state.Launches[0].Login != "root" {
		t.Fatalf("журнал запусков: %v", state.Launches)
	}
	if _, err := time.Parse(time.RFC3339Nano, state.Launches[0].At); err != nil {
		t.Fatalf("время запуска: %q, %v", state.Launches[0].At, err)
	}
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", `{"clearLaunchLog":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("clearLaunchLog: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/macros", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || len(state.Launches) != 0 {
		t.Fatalf("журнал после clearLaunchLog: %v, err=%v", state.Launches, err)
	}
	if got := getTestMacro(t, client, token, macroID1); got.GetName() != "disabled" {
		t.Fatalf("clearLaunchLog изменил пакет: %v", got)
	}
}

func TestLaunchBeforeTriggersInternal(t *testing.T) {
	_, server, client, _, token := newMacrosEnv(t, fakengp.Options{})
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", `{"launchWindowMs":150}`); rec.Code != http.StatusNoContent {
		t.Fatalf("launchWindowMs: %d %s", rec.Code, rec.Body)
	}
	addTestMacro(t, client, token, testMacro(macroID1, "window"))
	if _, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1}); status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
		t.Fatalf("запуск до триггеров после added = %v", err)
	}
	changed := getTestMacro(t, client, token, macroID1)
	changed.Name = "window-changed"
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{changed}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1}); status.Code(err) != codes.Internal {
		t.Fatalf("запуск до триггеров после modified = %v", err)
	}
	time.Sleep(180 * time.Millisecond)
	if _, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1}); err != nil {
		t.Fatalf("запуск после окна: %v", err)
	}
}

func TestLaunchUnknownInternal(t *testing.T) {
	_, _, client, _, token := newMacrosEnv(t, fakengp.Options{})
	_, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "Operation failed" {
		t.Fatalf("запуск несуществующего = %v", err)
	}
}

func TestLaunchNoAccessDenied(t *testing.T) {
	e, _, client, security, adminToken := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, adminToken, testMacro(macroID1, "denied"))
	limitedToken := limitedSecurityUser(t, e, security, adminToken, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3", "macro.launcher")
	_, err := client.LaunchMacro(withToken(limitedToken), &logicpb.LaunchMacroRequest{MacroId: macroID1})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("запуск без FULL = %v", err)
	}
}

func TestControlMacrosForeignAndAutorule(t *testing.T) {
	_, server, client, _, token := newMacrosEnv(t, fakengp.Options{})
	foreign := testMacro(macroID1, "foreign")
	raw, err := protojson.Marshal(foreign)
	if err != nil {
		t.Fatal(err)
	}
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", `{"foreign":`+string(raw)+`}`); rec.Code != http.StatusNoContent {
		t.Fatalf("foreign: %d %s", rec.Code, rec.Body)
	}
	if got := getTestMacro(t, client, token, macroID1); !proto.Equal(got, foreign) {
		t.Fatalf("чужой макрос: got=%v want=%v", got, foreign)
	}

	store := loadOneDomain(t, nil)
	cameraRef := store.Cameras[0].VideoAP
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", `{"autorule":{"cameraRef":`+fmt.Sprintf("%q", cameraRef)+`}}`); rec.Code != http.StatusNoContent {
		t.Fatalf("autorule: %d %s", rec.Code, rec.Body)
	}
	list, err := client.ListMacros(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	if err != nil {
		t.Fatal(err)
	}
	var autorule *logicpb.MacroConfig
	for _, macro := range list.GetItems() {
		if macro.GetMode().GetAutorule() != nil {
			autorule = macro
		}
	}
	if autorule == nil || autorule.GetMode().GetAutorule().GetZoneAp() != cameraRef || !autorule.GetMode().GetEnabled() {
		t.Fatalf("режим autorule: %v", autorule)
	}
	condition := autorule.GetConditions()[0].GetDetector()
	if condition.GetEventType() != "MotionDetected" || condition.GetState() != eventspb.DetectorEvent_BEGAN || condition.GetSourceAp() == "" {
		t.Fatalf("условие autorule: %v", condition)
	}
	action := autorule.GetRules()[0].GetAction()
	write := action.GetAction().GetWriteArchive()
	cancel := action.GetCancelConditions()[0].GetDetector()
	if write.GetCamera() != cameraRef || write.GetArchive() == "" || write.GetMinPrerecordMs() != 3000 || cancel.GetState() != eventspb.DetectorEvent_ENDED || cancel.GetSourceAp() != condition.GetSourceAp() {
		t.Fatalf("действие autorule: %v, cancel=%v", write, cancel)
	}
}

func TestControlMacrosBypassEdit(t *testing.T) {
	e, server, client, _, token := newMacrosEnv(t, fakengp.Options{})
	addTestMacro(t, client, token, testMacro(macroID1, "before-external"))
	n := &notifierEnv{env: e, server: server, client: eventspb.NewDomainNotifierClient(e.conn), token: token}
	filters := includeEventTypes(eventspb.EEventType_ET_MacroConfigEvent)
	stream, cancel := n.pull(t, "macro-bypass", filters)
	defer cancel()
	n.awaitActive(t, "macro-bypass", filters)

	external := testMacro("", "external")
	external.Rules = nil
	raw, err := protojson.Marshal(external)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"bypassEdit":{"guid":"` + macroID1 + `","macro":` + string(raw) + `}}`
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", body); rec.Code != http.StatusNoContent {
		t.Fatalf("bypassEdit: %d %s", rec.Code, rec.Body)
	}
	if got := getTestMacro(t, client, token, macroID1); got.GetName() != "external" || len(got.GetRules()) != 1 {
		t.Fatalf("внешняя правка: %v", got)
	}
	event := nextEvent(t, stream)
	configEvent := &logicpb.MacroConfigEvent{}
	if err := event.GetBody().UnmarshalTo(configEvent); err != nil {
		t.Fatal(err)
	}
	if configEvent.GetMacro() != macroID1 || configEvent.GetIncident() != logicpb.MacroConfigEvent_CHANGED {
		t.Fatalf("событие внешней правки: %v", configEvent)
	}
}

func TestMacrosSharedByReplicas(t *testing.T) {
	key := []byte("macros-replica-token-key")
	_, primary, clientA, _, tokenA := newMacrosEnv(t, fakengp.Options{TokenKey: key})
	_, secondary, clientB, _, tokenB := newMacrosEnv(t, fakengp.Options{TokenKey: key})
	controlA := httptest.NewServer(primary.ControlHandler())
	controlB := httptest.NewServer(secondary.ControlHandler())
	t.Cleanup(controlA.Close)
	t.Cleanup(controlB.Close)
	postReplicaConfig(t, controlA.URL, fmt.Sprintf(`{"peer":%q,"primary":true}`, controlB.URL))
	postReplicaConfig(t, controlB.URL, fmt.Sprintf(`{"peer":%q}`, controlA.URL))

	addTestMacro(t, clientB, tokenB, testMacro(macroID1, "through-secondary"))
	if got := getTestMacro(t, clientA, tokenA, macroID1); got.GetName() != "through-secondary" {
		t.Fatalf("primary не видит запись secondary: %v", got)
	}
	addTestMacro(t, clientA, tokenA, testMacro(macroID2, "through-primary"))
	if got := getTestMacro(t, clientB, tokenB, macroID2); got.GetName() != "through-primary" {
		t.Fatalf("secondary не видит запись primary: %v", got)
	}
	resp, err := http.Get(controlB.URL + "/control/macros")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var control struct {
		Macros []json.RawMessage `json:"macros"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&control); err != nil || len(control.Macros) != 2 {
		t.Fatalf("GET /control/macros secondary: macros=%d err=%v", len(control.Macros), err)
	}
}

func TestResetRestoresLoadedMacros(t *testing.T) {
	seed := testMacro(macroID1, "from-fixture")
	_, server, client, _, token := newMacrosEnv(t, fakengp.Options{Macros: []*logicpb.MacroConfig{seed}})
	if got := getTestMacro(t, client, token, macroID1); !proto.Equal(got, seed) {
		t.Fatalf("загруженный макрос: got=%v want=%v", got, seed)
	}
	changed := proto.Clone(seed).(*logicpb.MacroConfig)
	changed.Name = "changed-after-load"
	if err := changeTestMacro(t, client, token, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{changed}}); err != nil {
		t.Fatal(err)
	}
	addTestMacro(t, client, token, testMacro(macroID2, "extra"))
	if _, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1}); err != nil {
		t.Fatal(err)
	}
	if rec := postControlPath(t, server.ControlHandler(), "/control/macros", `{"launchWindowMs":10000}`); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body.String())
	}
	if rec := postControlPath(t, server.ControlHandler(), "/control/reset", `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	list, err := client.ListMacros(withToken(token), &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	if err != nil || len(list.GetItems()) != 1 || !proto.Equal(list.GetItems()[0], seed) {
		t.Fatalf("пакет после reset: %v, err=%v", list.GetItems(), err)
	}
	if _, err := client.LaunchMacro(withToken(token), &logicpb.LaunchMacroRequest{MacroId: macroID1}); err != nil {
		t.Fatalf("reset не сбросил окно триггеров: %v", err)
	}
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/macros", nil))
	var state struct {
		Launches []json.RawMessage `json:"launches"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || len(state.Launches) != 1 {
		t.Fatalf("журнал после reset и нового запуска: %v, err=%v", state.Launches, err)
	}
}
