package opstep_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/opstep"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	stepPassword = "test-pass-not-a-secret"
	stepCamera   = "30000013-0000-4000-8000-000000000000"
	stepChannel  = "hosts/20000001-0000-4000-8000-000000000000/DeviceIpint.1/VideoChannel.0"
	stepServer   = "20000001-0000-4000-8000-000000000000"
	stepArchive  = "50000001-0000-4000-8000-000000000000"
)

type stepEnv struct {
	conn         *ngp.Conn
	server       *fakengp.Server
	ctx          context.Context
	idx          *index.Index
	membership   *groupspb.SetObjectsMembershipRequest
	groupChanges []*groupspb.ChangeGroupsRequest
	commits      []*configpb.SharedKVCommitRequest
	denyGroups   bool
}

func newStepEnv(t *testing.T) *stepEnv {
	t.Helper()
	return newStepEnvFixture(t, data.OneDomain)
}

// newStepEnvFixture поднимает поддельный NGP на заданном наборе.
func newStepEnvFixture(t *testing.T, fixture []byte) *stepEnv {
	t.Helper()
	return newStepEnvOptions(t, fixture, fakengp.Options{})
}

// newStepEnvOptions — как newStepEnvFixture, но со своими настройками поддельного NGP; пароль подставляется.
func newStepEnvOptions(t *testing.T, fixture []byte, opts fakengp.Options) *stepEnv {
	t.Helper()
	return newStepEnvNode(t, fixture, opts, "")
}

// newStepEnvNode — как newStepEnvOptions, но соединение знает свой узел NGP (ngp.Config.Node).
func newStepEnvNode(t *testing.T, fixture []byte, opts fakengp.Options, node string) *stepEnv {
	t.Helper()
	st, err := fakengp.LoadFixture(fixture, nil)
	if err != nil {
		t.Fatal(err)
	}
	opts.Password = stepPassword
	server := fakengp.New(opts)
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	e := &stepEnv{server: server}
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet", Node: node},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dial(ctx, "bufnet") }),
		grpc.WithChainUnaryInterceptor(func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
			if change, ok := req.(*groupspb.ChangeGroupsRequest); ok && len(change.GetChangedGroupsInfo()) > 0 {
				e.groupChanges = append(e.groupChanges, proto.Clone(change).(*groupspb.ChangeGroupsRequest))
				if e.denyGroups {
					return status.Error(codes.PermissionDenied, "нет права администратора")
				}
			}
			if membership, ok := req.(*groupspb.SetObjectsMembershipRequest); ok {
				e.membership = proto.Clone(membership).(*groupspb.SetObjectsMembershipRequest)
			}
			if commit, ok := req.(*configpb.SharedKVCommitRequest); ok {
				e.commits = append(e.commits, proto.Clone(commit).(*configpb.SharedKVCommitRequest))
			}
			return invoker(ctx, method, req, reply, cc, opts...)
		}))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", stepPassword)
	if err != nil {
		t.Fatal(err)
	}
	e.conn = conn
	e.ctx = ngp.WithToken(t.Context(), session.Token)
	snapshot, err := index.Load(e.ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	e.idx, err = index.Build(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *stepEnv) stepper(resolve time.Duration) *opstep.Stepper {
	return opstep.New(e.idx, resolve)
}

func rawStep(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func stepItem(t *testing.T, action string, req any) oprec.Item {
	t.Helper()
	return oprec.Item{Index: 0, TargetID: stepCamera, Action: action, Req: rawStep(t, req)}
}

func createStep(t *testing.T, name string) oprec.Item {
	t.Helper()
	if name == "" {
		name = "Детектор шага"
	}
	return stepItem(t, "createUnit", map[string]any{
		"kind": "det", "name": name,
		"properties": map[string]any{"detectorKind": "linecross", "sensitivity": 12},
	})
}

func stepOp(item oprec.Item) oprec.Op {
	return oprec.Op{V: 1, ID: "op-1", State: "running", Items: []oprec.Item{item}}
}

func patchResolveItem(t *testing.T, before, after string) oprec.Item {
	t.Helper()
	item := stepItem(t, "patch", map[string]any{"name": after})
	item.Undo.Before = rawStep(t, map[string]any{"name": before})
	item.Undo.After = rawStep(t, map[string]any{"name": after})
	return item
}

func (e *stepEnv) change(t *testing.T, uid, unitType string, props map[string]any) {
	t.Helper()
	result, err := e.conn.ChangeConfig(e.ctx, nil, []ngp.UnitChange{{UID: uid, Type: unitType, Props: props}}, nil)
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("ChangeConfig: result=%+v err=%v", result, err)
	}
}

// createDirect заводит пересечение линии, как шаг createUnit: трекер SceneDescription и поддетектор
// CrossOneLine под ним (П-С-137). Возвращает uid трекера.
func (e *stepEnv) createDirect(t *testing.T, name string) string {
	t.Helper()
	result, err := e.conn.ChangeConfig(e.ctx, []ngp.UnitAdd{{
		ParentUID: stepChannel, Type: "AVDetector",
		Props: map[string]any{"detector": "SceneDescription", "display_name": name},
	}}, nil, nil)
	if err != nil || len(result.Failed) != 0 || len(result.Added) != 1 {
		t.Fatalf("создание трекера: result=%+v err=%v", result, err)
	}
	tracker := result.Added[0].UID
	sub, err := e.conn.ChangeConfig(e.ctx, []ngp.UnitAdd{{
		ParentUID: tracker, ParentType: "AVDetector", Type: "AppDataDetector",
		Props: map[string]any{"detector": "CrossOneLine", "display_name": name},
	}}, nil, nil)
	if err != nil || len(sub.Failed) != 0 || len(sub.Added) != 1 {
		t.Fatalf("создание поддетектора: result=%+v err=%v", sub, err)
	}
	return tracker
}

// subDetectors — поддетекторы трекера по чтению NGP.
func (e *stepEnv) subDetectors(t *testing.T, tracker string) []ngp.Unit {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{tracker}, 0x5)
	if err != nil || len(units) != 1 {
		t.Fatalf("трекер %s: units=%v err=%v", tracker, units, err)
	}
	var result []ngp.Unit
	for _, child := range units[0].Children {
		if child.Type == "AppDataDetector" {
			result = append(result, child)
		}
	}
	return result
}

func (e *stepEnv) removeDirect(t *testing.T, uid string) {
	t.Helper()
	result, err := e.conn.ChangeConfig(e.ctx, nil, nil, []ngp.UnitRemove{{UID: uid, Type: "AVDetector"}})
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("удаление детектора: result=%+v err=%v", result, err)
	}
}

func (e *stepEnv) detector(t *testing.T, uid string) ngp.Unit {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{uid}, 0)
	if err != nil || len(units) != 1 {
		t.Fatalf("детектор %s: units=%v err=%v", uid, units, err)
	}
	return units[0]
}

func (e *stepEnv) cameraName(t *testing.T) string {
	t.Helper()
	cameras, err := e.conn.ListCameras(e.ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, camera := range cameras {
		if camera.AccessPoint == stepCamera {
			return camera.DisplayName
		}
	}
	return ""
}

func (e *stepEnv) setHold(t *testing.T, on bool) {
	t.Helper()
	body := `{"on":false}`
	if on {
		body = `{"on":true}`
	}
	recorder := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/hold-change", bytes.NewBufferString(body)))
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("hold-change: %d %s", recorder.Code, recorder.Body)
	}
}

func (e *stepEnv) waitHold(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		recorder := httptest.NewRecorder()
		e.server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/control/hold-change", nil))
		var state struct {
			Waiting bool `json:"waiting"`
		}
		_ = json.Unmarshal(recorder.Body.Bytes(), &state)
		if state.Waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("ChangeConfig не дошёл до удержания")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func intentAt(at time.Time, before []string) oprec.Intent {
	return oprec.Intent{Index: 0, Gen: 1, At: at, Before: before}
}

func assertStepCode(t *testing.T, result oprun.StepResult, state, code string) {
	t.Helper()
	if result.Item.State != state {
		t.Fatalf("state=%q, ожидали %q; result=%+v", result.Item.State, state, result)
	}
	if code == "" {
		if result.Item.Code != nil {
			t.Fatalf("code=%q, ожидали nil", *result.Item.Code)
		}
		return
	}
	if result.Item.Code == nil || *result.Item.Code != code {
		t.Fatalf("code=%v, ожидали %q", result.Item.Code, code)
	}
}

func TestPatchNoopNoChangeConfig(t *testing.T) {
	e := newStepEnv(t)
	name := e.cameraName(t)
	item := stepItem(t, "patch", map[string]any{"name": name})
	e.server.ResetCalls()
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("no-op вызвал ChangeConfig %d раз", calls)
	}
}

func TestPatchReadsUnitsThroughStreams(t *testing.T) {
	e := newStepEnv(t)
	item := stepItem(t, "patch", map[string]any{"name": "Потоковое чтение"})
	e.server.ResetCalls()
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	calls := e.server.Calls()
	if calls[configpb.ConfigurationService_ListUnits_FullMethodName] != 0 || calls[configpb.ConfigurationService_ListUnitsByAccessPoints_FullMethodName] != 0 {
		t.Fatalf("шаг использовал устаревшие унарные ListUnits: %v", calls)
	}
	if calls[configpb.ConfigurationService_ListUnitsStream_FullMethodName] == 0 || calls[configpb.ConfigurationService_ListUnitsByAccessPointsStream_FullMethodName] == 0 {
		t.Fatalf("не оба потоковых чтения вызваны: %v", calls)
	}
}

func TestResolveIntentApplied(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "После"})
	item := patchResolveItem(t, "До", "После")
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	result := e.stepper(time.Minute).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(at, nil), at.Add(time.Second))
	assertStepCode(t, result, "ok", "")
	if result.Unknown || result.Hold || !result.WaitUntil.IsZero() {
		t.Fatalf("применённый intent не разобран: %+v", result)
	}
}

func TestResolveIntentBeforeWaitsQ(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "До"})
	item := patchResolveItem(t, "До", "После")
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	q := 2 * time.Minute
	result := e.stepper(q).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(at, nil), at.Add(time.Minute))
	if !result.Unknown || !result.WaitUntil.Equal(at.Add(q)) || result.Item.State == "ok" || result.Item.State == "fail" {
		t.Fatalf("значение до не ждёт Q: %+v", result)
	}
}

func TestResolveIntentBeforeAfterQReexecutes(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "До"})
	item := patchResolveItem(t, "До", "После")
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	q := time.Minute
	e.server.ResetCalls()
	result := e.stepper(q).Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(at, nil), at.Add(q+time.Second))
	if !result.Reexec || result.Item.State == "ok" || result.Item.State == "fail" {
		t.Fatalf("после Q ожидали Reexec без итога: %+v", result)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("Resolve сам выполнил ChangeConfig %d раз", calls)
	}
	if got := e.cameraName(t); got != "До" {
		t.Fatalf("Resolve изменил имя без нового intent: %q", got)
	}
}

func TestResolveCreateUnknownNoRetry(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Потерянный")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	wait := stepper.Resolve(e.ctx, e.conn, op, item, intentAt(at, prepared.Before), at.Add(time.Second))
	if !wait.Unknown || wait.WaitUntil.IsZero() {
		t.Fatalf("нет ребёнка: ожидали wait, получили %+v", wait)
	}
	e.server.ResetCalls()
	result := stepper.Resolve(e.ctx, e.conn, op, item, intentAt(at, prepared.Before), at.Add(2*time.Minute))
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "unknownOutcome" || !result.Hold {
		t.Fatalf("params=%v Hold=%v", result.Item.Params, result.Hold)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("создание повторено %d раз", calls)
	}
}

// Р-П0-4: консольный motion создаёт MotionDetection, чувствительность — contrastSensitivity, как на стенде.
func TestExecCreateMotionDetection(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := stepItem(t, "createUnit", map[string]any{
		"kind": "det", "properties": map[string]any{"detectorKind": "motion", "sensitivity": 12},
	})
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	result := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, result, "ok", "")
	if result.Item.CreatedID == nil {
		t.Fatalf("createdId пуст: %+v", result.Item)
	}
	channels, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepChannel}, 0x5)
	if err != nil || len(channels) != 1 {
		t.Fatalf("видеоканал: %v %v", channels, err)
	}
	var created ngp.Unit
	for _, child := range channels[0].Children {
		if extid.FromNGP(child.UID) == *result.Item.CreatedID {
			created = e.detector(t, child.UID)
		}
	}
	if created.Properties["detector"] != "MotionDetection" || created.DisplayName != "Детектор движения" ||
		created.Properties["contrastSensitivity"] != int32(12) {
		t.Fatalf("создан не тот детектор: name=%q props=%v", created.DisplayName, created.Properties)
	}
}

// С-Н4 (П1-6): linecross — пара объектов, как на стенде (П-С-137): трекер SceneDescription под видеоканалом
// и CrossOneLine под ним; det шага — трекер. Чувствительность не пишется: у CrossOneLine её нет.
// Откат удаляет трекер, и NGP уносит поддетектор.
func TestExecCreateLineCrossPair(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Линия парой")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	created := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, created, "ok", "")
	var tracker string
	for uid, external := range createdChildren(t, e) {
		if external == *created.Item.CreatedID {
			tracker = uid
		}
	}
	if tracker == "" {
		t.Fatal("созданный трекер не найден среди детей видеоканала")
	}
	unit := e.detector(t, tracker)
	if unit.Properties["detector"] != "SceneDescription" || unit.DisplayName != "Линия парой" {
		t.Fatalf("трекер: name=%q props=%v", unit.DisplayName, unit.Properties)
	}
	subs := e.subDetectors(t, tracker)
	if len(subs) != 1 || subs[0].Properties["detector"] != "CrossOneLine" || subs[0].DisplayName != "Линия парой" {
		t.Fatalf("поддетекторы трекера: %+v", subs)
	}
	revertOf := "op-1"
	result := stepper.Exec(e.ctx, e.conn, oprec.Op{ID: "revert", RevertOf: &revertOf}, created.Item, prepared)
	assertStepCode(t, result, "ok", "")
	units, missing, _, err := e.conn.ListUnitsStream(e.ctx, []string{tracker, subs[0].UID}, 0)
	if err != nil || len(units) != 0 || len(missing) != 2 {
		t.Fatalf("после отката: units=%v missing=%v err=%v", units, missing, err)
	}
}

// С-Н4: отказ второго ChangeConfig (поддетектора) — шаг fail, трекер без поддетектора не остаётся.
func TestExecCreateLineCrossSubRefusedRemovesTracker(t *testing.T) {
	e := newStepEnvOptions(t, data.OneDomain, fakengp.Options{DetectorFactories: []string{"MotionDetection", "SceneDescription"}})
	stepper := e.stepper(time.Minute)
	before := createdChildren(t, e)
	item := createStep(t, "Линия без поддетектора")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	result := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	if result.Unknown {
		t.Fatalf("определённый отказ стал неизвестным исходом: %+v", result)
	}
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "CONFIG_ERROR_NOT_FOUND" {
		t.Fatalf("params=%v", result.Item.Params)
	}
	if after := createdChildren(t, e); len(after) != len(before) {
		t.Fatalf("трекер остался: было %d детекторов, стало %d", len(before), len(after))
	}
}

// Р-П0-4: определённый отказ NGP (failed с кодом, кроме CONFIG_ERROR_UNKNOWN) завершает шаг сразу,
// без ожидания исхода: на стенде шаг ждал 120 с и отвечал UPSTREAM_UNAVAILABLE unknownOutcome.
func TestExecCreateDefiniteFailureNoWait(t *testing.T) {
	e := newStepEnvOptions(t, data.OneDomain, fakengp.Options{DetectorFactories: []string{"MotionDetection"}})
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Линия без factory")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	result := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	if result.Unknown {
		t.Fatalf("определённый отказ стал неизвестным исходом: %+v", result)
	}
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "CONFIG_ERROR_NOT_FOUND" {
		t.Fatalf("params=%v", result.Item.Params)
	}
}

func TestResolveCreateAmbiguousNoRetry(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Двойной")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	e.createDirect(t, "Двойной")
	e.createDirect(t, "Двойной")
	e.server.ResetCalls()
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	result := stepper.Resolve(e.ctx, e.conn, op, item, intentAt(at, prepared.Before), at.Add(time.Second))
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if !result.Hold {
		t.Fatal("неоднозначное создание не сохранило Hold")
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("неоднозначное создание повторено %d раз", calls)
	}
}

func TestRevertCreatedAlreadyRemovedNoCall(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Уже удалён")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	created := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, created, "ok", "")
	createdID := *created.Item.CreatedID
	children := createdChildren(t, e)
	var internal string
	for uid, external := range children {
		if external == createdID {
			internal = uid
		}
	}
	if internal == "" {
		t.Fatal("созданный детектор не найден")
	}
	e.removeDirect(t, internal)
	revertOf := "op-1"
	item = created.Item
	e.server.ResetCalls()
	result := stepper.Exec(e.ctx, e.conn, oprec.Op{ID: "revert", RevertOf: &revertOf}, item, prepared)
	assertStepCode(t, result, "ok", "")
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("повторный removed вызван %d раз", calls)
	}
}

func createdChildren(t *testing.T, e *stepEnv) map[string]string {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{stepChannel}, 0x5)
	if err != nil || len(units) != 1 {
		t.Fatalf("канал: units=%v err=%v", units, err)
	}
	result := map[string]string{}
	for _, child := range units[0].Children {
		if child.Type == "AVDetector" {
			result[child.UID] = extid.FromNGP(child.UID)
		}
	}
	return result
}

func TestStepServerOfflineWithoutServerProperty(t *testing.T) {
	e := newStepEnv(t)
	camera, err := e.idx.Get(stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	delete(camera.Properties, "serverId")
	withoutProperty := e.idx.WithCameras(map[string]index.FreshCamera{stepCamera: {Entry: camera}})
	e.idx = withoutProperty.WithStatus(stepServer, index.Status{Link: "offline"})
	stepper := e.stepper(time.Minute)
	item := stepItem(t, "patch", map[string]any{"name": "x"})
	prepared, err := stepper.Prepare(e.ctx, e.conn, stepOp(item), item)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Final == nil {
		t.Fatal("offline-узел без serverId не дал итог Prepare")
	}
	assertStepCode(t, *prepared.Final, "fail", "SERVER_OFFLINE")
}

func TestStepServerOfflineByNodeState(t *testing.T) {
	e := newStepEnv(t)
	e.idx = e.idx.WithStatus(stepServer, index.Status{Link: "offline"})
	stepper := e.stepper(time.Minute)
	item := stepItem(t, "patch", map[string]any{"properties": map[string]any{"short": "текст"}})
	op := stepOp(item)
	e.server.ResetCalls()
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Final == nil {
		t.Fatal("offline-узел не дал итог Prepare")
	}
	assertStepCode(t, *prepared.Final, "fail", "SERVER_OFFLINE")
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("вызов при offline-узле: %d", calls)
	}
}

func TestFoldersDiffPairs(t *testing.T) {
	e := newStepEnv(t)
	before, err := e.conn.GroupIDs(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	const add = "40000002-0000-4000-8000-000000000000"
	const remove = "40000003-0000-4000-8000-000000000000"
	desired := []string{add}
	for _, id := range before {
		if id != remove && id != "e2f20843-7ce5-d04c-8a4f-826e8b16d39c" {
			desired = append(desired, id)
		}
	}
	item := stepItem(t, "folders", desired)
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if e.membership == nil || len(e.membership.GetAddedObjects()) != 1 || e.membership.GetAddedObjects()[0].GetGroupId() != add ||
		len(e.membership.GetRemovedObjects()) != 1 || e.membership.GetRemovedObjects()[0].GetGroupId() != remove {
		t.Fatalf("разница пар = %v", e.membership)
	}
}

func TestRetryCreateFindsOrphan(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Найденный при повторе")
	prepared, err := stepper.Prepare(e.ctx, e.conn, stepOp(item), item)
	if err != nil {
		t.Fatal(err)
	}
	item.Undo.Before = rawStep(t, prepared.Before)
	internal := e.createDirect(t, "Найденный при повторе")
	retryOf := "old-op"
	op := stepOp(item)
	op.RetryOf = &retryOf
	e.server.ResetCalls()
	again, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	if again.Final == nil || again.Final.Item.CreatedID == nil || *again.Final.Item.CreatedID != extid.FromNGP(internal) {
		t.Fatalf("orphan не найден: %+v", again.Final)
	}
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("retry создал ещё один объект: %d вызовов", calls)
	}
}

func TestHoldNotReleasedBeforeQ(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(500 * time.Millisecond)
	item := stepItem(t, "patch", map[string]any{"name": "После удержания"})
	op := stepOp(item)
	e.setHold(t, true)
	t.Cleanup(func() { e.setHold(t, false) })
	ctx, cancel := context.WithTimeout(e.ctx, 40*time.Millisecond)
	defer cancel()
	result := stepper.Exec(ctx, e.conn, op, item, oprun.Prepared{})
	if !result.Unknown {
		t.Fatalf("deadline не дал Unknown: %+v", result)
	}
	at := time.Now()
	resolved := stepper.Resolve(e.ctx, e.conn, op, item, intentAt(at, nil), at.Add(50*time.Millisecond))
	if !resolved.Unknown || !resolved.WaitUntil.Equal(at.Add(500*time.Millisecond)) {
		t.Fatalf("удержание снято до Q: %+v", resolved)
	}
}

func TestFoldersUnreadableWaitsThenUnknown(t *testing.T) {
	e := newStepEnv(t)
	before, err := e.conn.GroupIDs(e.ctx, stepCamera)
	if err != nil {
		t.Fatal(err)
	}
	item := stepItem(t, "folders", before)
	item.Undo.Before = rawStep(t, map[string]any{"folders": before})
	item.Undo.After = rawStep(t, map[string]any{"folders": []string{"40000002-0000-4000-8000-000000000000"}})
	recorder := httptest.NewRecorder()
	e.server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/node-offline", bytes.NewBufferString(`{"node":"`+stepServer+`","offline":true}`)))
	if recorder.Code != http.StatusNoContent {
		t.Fatal(recorder.Body.String())
	}
	at := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	stepper := e.stepper(time.Minute)
	wait := stepper.Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(at, nil), at.Add(time.Second))
	if !wait.Unknown || wait.WaitUntil.IsZero() {
		t.Fatalf("нечитаемые папки получили итог до Q: %+v", wait)
	}
	result := stepper.Resolve(e.ctx, e.conn, stepOp(item), item, intentAt(at, nil), at.Add(2*time.Minute))
	assertStepCode(t, result, "fail", "UPSTREAM_UNAVAILABLE")
	if result.Item.Params["reason"] != "unknownOutcome" || !result.Hold {
		t.Fatalf("params=%v Hold=%v", result.Item.Params, result.Hold)
	}
}

func TestCancelDuringWaitKeepsHold(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := stepItem(t, "patch", map[string]any{"name": "После отмены"})
	op := stepOp(item)
	e.setHold(t, true)
	t.Cleanup(func() { e.setHold(t, false) })
	ctx, cancel := context.WithCancel(e.ctx)
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	result := stepper.Exec(ctx, e.conn, op, item, oprun.Prepared{})
	if !result.Unknown {
		t.Fatalf("отмена не дала Unknown: %+v", result)
	}
	cancel()
	at := time.Now()
	resolved := stepper.Resolve(ctx, e.conn, op, item, intentAt(at, nil), at.Add(time.Second))
	if !resolved.Unknown || resolved.WaitUntil.IsZero() {
		t.Fatalf("отмена во время ожидания сняла hold: %+v", resolved)
	}
}

func TestRevertForeignSameFieldMismatch(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "Чужое"})
	item := patchResolveItem(t, "До", "После")
	item.Req = rawStep(t, map[string]any{"name": "До"})
	revertOf := "old"
	op := stepOp(item)
	op.RevertOf = &revertOf
	e.server.ResetCalls()
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, op, item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "VERSION_MISMATCH")
	if calls := e.server.Calls()[configpb.ConfigurationService_ChangeConfig_FullMethodName]; calls != 0 {
		t.Fatalf("чужое поле перезаписано: %d вызовов", calls)
	}
}

func TestRevertForeignOtherFieldOK(t *testing.T) {
	e := newStepEnv(t)
	e.change(t, stepChannel, "VideoChannel", map[string]any{"display_name": "После", "display_id": "чужой-id"})
	item := patchResolveItem(t, "До", "После")
	item.Req = rawStep(t, map[string]any{"name": "До"})
	revertOf := "old"
	op := stepOp(item)
	op.RevertOf = &revertOf
	result := e.stepper(time.Minute).Exec(e.ctx, e.conn, op, item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
	if got := e.cameraName(t); got != "До" {
		t.Fatalf("имя после отката = %q", got)
	}
}

func TestRevertModifiedCreatedNotSupported(t *testing.T) {
	e := newStepEnv(t)
	stepper := e.stepper(time.Minute)
	item := createStep(t, "Изменённый созданный")
	op := stepOp(item)
	prepared, err := stepper.Prepare(e.ctx, e.conn, op, item)
	if err != nil {
		t.Fatal(err)
	}
	created := stepper.Exec(e.ctx, e.conn, op, item, prepared)
	assertStepCode(t, created, "ok", "")
	if created.Item.Undo.CreatedVersion == nil {
		t.Fatal("созданный не получил CreatedVersion")
	}
	children := createdChildren(t, e)
	var internal string
	for uid, external := range children {
		if external == *created.Item.CreatedID {
			internal = uid
		}
	}
	e.change(t, internal, "AVDetector", map[string]any{"display_name": "Чужое имя"})
	revertOf := "old"
	op.RevertOf = &revertOf
	result := stepper.Exec(e.ctx, e.conn, op, created.Item, prepared)
	assertStepCode(t, result, "fail", "NOT_SUPPORTED")
	if got := e.detector(t, internal); got.DisplayName != "Чужое имя" {
		t.Fatalf("изменённый созданный затёрт: %v", got)
	}
}

var _ oprun.Stepper = (*opstep.Stepper)(nil)
