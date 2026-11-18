package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/kinds"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/unitver"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

type createCommitSpy struct {
	oprec.KV
	commits   int
	conflicts int
}

func (s *createCommitSpy) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	s.commits++
	result, err := s.KV.KVCommit(ctx, set)
	if result.Conflict {
		s.conflicts++
	}
	return result, err
}

func TestDeleteObjectsReadsWholeSubtreeRecords(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	child := firstChildOfKind(t, idx, patchCamera, "det")
	_, _ = e.get(t, child.UID)
	_, version := e.get(t, patchCamera)
	spy := &createCommitSpy{KV: e.conn}
	e.operations.KV = spy
	body := `{"idempotencyKey":"delete-subtree-records","items":[{"id":"` + patchCamera + `","version":"` + version + `"}]}`
	rec := doReq(e.h, http.MethodPost, "/objects/delete", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("deleteObjects: %d %s", rec.Code, rec.Body)
	}
	if spy.commits != 1 || spy.conflicts != 0 {
		t.Fatalf("Commit создания = %d, конфликтов = %d; ожидали один без повтора", spy.commits, spy.conflicts)
	}
}

type conflictAfterBumpKV struct {
	oprec.KV
	store *unitver.Store
	uid   string
	read  map[string]unitver.Record
	once  bool
}

func (k *conflictAfterBumpKV) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	if !k.once {
		k.once = true
		seen := map[string]unitver.Hashes{k.uid: {Core: "changed-after-version-check"}}
		if _, err := k.store.Observe(ctx, k.KV, k.read, seen); err != nil {
			return ngp.KVCommitResult{}, err
		}
		return ngp.KVCommitResult{Conflict: true}, nil
	}
	return k.KV.KVCommit(ctx, set)
}

func TestDeleteUnitVersionChangedBeforeCreate(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	read := map[string]unitver.Record{patchCamera: e.record(t, patchCamera)}
	e.operations.KV = &conflictAfterBumpKV{KV: e.conn, store: e.versions, uid: patchCamera, read: read}
	rec := deleteWithVersion(e.h, patchCamera, version)
	wantProblem(t, rec, http.StatusPreconditionFailed, "VERSION_MISMATCH")
	if got := doReq(e.h, http.MethodGet, "/units/"+patchCamera, ""); got.Code != http.StatusOK {
		t.Fatalf("объект удалён после конфликта версии: %d %s", got.Code, got.Body)
	}
}

func TestCreateUnitsSameNameReturnsNewCamera(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	seen := map[string]bool{}
	for i, key := range []string{"same-name-1", "same-name-2", "same-name-3"} {
		body := cameraCreateBody(key, "")
		body = strings.Replace(body, "HTTP камера", "Одинаковое имя", 1)
		rec := doReq(e.h, http.MethodPost, "/units", body)
		if rec.Code != http.StatusOK {
			t.Fatalf("создание %d: %d %s", i, rec.Code, rec.Body)
		}
		var response struct {
			Done []struct {
				Units []map[string]any `json:"units"`
			} `json:"done"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 {
			t.Fatalf("ответ %d: %s", i, rec.Body)
		}
		uid, _ := response.Done[0].Units[0]["uid"].(string)
		if uid == "" || seen[uid] {
			t.Fatalf("создание %d вернуло чужую камеру %q: %s", i, uid, rec.Body)
		}
		seen[uid] = true
	}
}

func TestRunKindProbeWithoutCameras(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: writeDomain, Name: "Домен"},
		Nodes:  []index.Node{{UID: writeServer, Name: "Сервер", Allocated: true, State: "STARTED"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	source := staticIndexSource{idx: idx}
	e.operations.Source = source
	e.operations.Stepper.Source = source
	body := `{"params":{"ip":"192.0.2.201","port":80,"vendor":"ACME","serverId":"` + writeServer + `"}}`
	rec := doReq(e.h, http.MethodPost, "/kinds/camera/actions/probe", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result"`) {
		t.Fatalf("probe без камер: %d %s", rec.Code, rec.Body)
	}
}

func TestMoveUnitNonServerWithCapability(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	var document map[string]any
	if err := json.Unmarshal(e.operations.Catalog.List(), &document); err != nil {
		t.Fatal(err)
	}
	for _, item := range document["items"].([]any) {
		kind := item.(map[string]any)
		if kind["kind"] == "camera" {
			kind["capabilities"] = append(kind["capabilities"].([]any), "move")
		}
	}
	raw, _ := json.Marshal(document)
	catalog, err := kinds.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	e.operations.Catalog = catalog
	_, version := e.get(t, patchCamera)
	rec := moveWithVersion(e.h, patchCamera, version, `{"parentId":null}`)
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
}

func TestSubtreeIDsRejectsTruncatedIndex(t *testing.T) {
	const cameraAP = "camera/access"
	detectors := make([]index.Detector, 10001)
	for i := range detectors {
		detectors[i] = index.Detector{UID: "detector-" + strconv.Itoa(i), CameraAP: cameraAP}
	}
	idx, err := index.Build(index.Snapshot{
		Domain:    index.Domain{UID: writeDomain},
		Cameras:   []index.Camera{{AccessPoint: cameraAP, DeviceID: "device", DisplayID: "1", ChannelLoaded: true}},
		Detectors: detectors,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = childrenByParent(idx)
	if err == nil {
		t.Fatal("поддерево за пределом List принято без ошибки")
	}
}

// Дочерний объект под существующей камерой: шаг создания отпускает захват камеры в unitver
// (opstep/detector.go, unitRelease), поэтому POST /units обязан захватить цель при создании
// операции, как POST /operations. Иначе итог шага — ErrLost и 503 (приёмка 1.1–1.3, api-devices.js:63).
func TestCreateUnitsChildUnderVersionedCamera(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, patchCamera)
	if rec := e.patch(patchCamera, version, `{"name":"Камера с версией"}`); rec.Code != http.StatusOK {
		t.Fatalf("PATCH камеры: %d %s", rec.Code, rec.Body)
	}
	if e.record(t, patchCamera).Epoch == "" {
		t.Fatal("у камеры нет записи unitver: тест ничего не проверяет")
	}
	body := `{"idempotencyKey":"child-under-camera","items":[{"kind":"det","name":"Детектор — тест","parentId":"` + patchCamera + `","properties":{"detectorKind":"motion"}}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /units: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done []struct {
			Units []map[string]any `json:"units"`
		} `json:"done"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Failed) != 0 {
		t.Fatalf("ответ: %s", rec.Body)
	}
	if parent, _ := response.Done[0].Units[0]["parentId"].(string); parent != patchCamera {
		t.Fatalf("parentId = %q, ожидали камеру: %s", parent, rec.Body)
	}
	if pending := e.record(t, patchCamera).Pending; pending != nil {
		t.Fatalf("захват камеры не отпущен: %#v", pending)
	}
	again := doReq(e.h, http.MethodPost, "/units", body)
	if again.Code != http.StatusOK || again.Body.String() != rec.Body.String() {
		t.Fatalf("повтор с тем же ключом: %d %s, ожидали тот же ответ %s", again.Code, again.Body, rec.Body)
	}
}

// В-64: камера без archiveId отклоняется при проверке, до операции и ChangeConfig.
// Ожидание Resolve на стенде — 4 с (scripts/run2.sh, CONFIGURATOR_TEST_OP_RESOLVE).
func TestCreateUnitsCameraWithoutArchiveFailsAtOnce(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"idempotencyKey":"camera-without-node","items":[{"kind":"camera","name":"Без сервера","domainId":"` + writeDomain + `","properties":{"ip":"10.9.9.9","port":80,"vendor":"ACME","model":"Camera1","login":"admin","password":"x"}}]}`
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- doReq(e.h, http.MethodPost, "/units", body) }()
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("POST /units ждёт Resolve: ошибка до ChangeConfig принята за неизвестный исход")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /units: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done   []any `json:"done"`
		Failed []struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 0 || len(response.Failed) != 1 {
		t.Fatalf("ответ: %s", rec.Body)
	}
	if got := response.Failed[0]; got.Code != "VALIDATION_FAILED" || got.Params["reason"] == "unknownOutcome" {
		t.Fatalf("отказ строки = %#v, ожидали VALIDATION_FAILED без unknownOutcome", got)
	}
}

// Поток под существующей камерой создаётся через её VideoChannel, без ожидания Resolve.
func TestCreateUnitsStreamUnderExistingCameraSucceedsAtOnce(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	body := `{"idempotencyKey":"stream-under-camera","items":[{"kind":"stream","name":"Для облака","parentId":"` + patchCamera + `","properties":{"res":"1280x720","fps":10}}]}`
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- doReq(e.h, http.MethodPost, "/units", body) }()
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("POST /units ждёт Resolve: шаг потока не отправлен в NGP, но исход принят за неизвестный")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /units: %d %s", rec.Code, rec.Body)
	}
	var response struct {
		Done   []any `json:"done"`
		Failed []struct {
			Code   string         `json:"code"`
			Params map[string]any `json:"params"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || len(response.Done) != 1 || len(response.Failed) != 0 {
		t.Fatalf("ответ: %s", rec.Body)
	}
}
