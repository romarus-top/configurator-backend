package scenarios

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	scenarioDomainUID  = "10000001-0000-4000-8000-000000000000"
	scenarioServerUID  = "20000001-0000-4000-8000-000000000000"
	scenarioArchiveUID = "50000001-0000-4000-8000-000000000000"
)

type createRowResult struct {
	Index  int            `json:"index"`
	Units  []unitView     `json:"units"`
	Code   string         `json:"code"`
	Field  string         `json:"field"`
	Params map[string]any `json:"params"`
}

type createUnitsResult struct {
	Done   []createRowResult `json:"done"`
	Failed []createRowResult `json:"failed"`
}

type listedUnits struct {
	Items      []unitView `json:"items"`
	NextCursor string     `json:"nextCursor"`
}

type scenarioOperationItem struct {
	Index     int     `json:"index"`
	TargetID  string  `json:"targetId"`
	Action    string  `json:"action"`
	State     string  `json:"state"`
	CreatedID string  `json:"createdId"`
	Code      *string `json:"code"`
}

type scenarioOperationRecord struct {
	ID    string                  `json:"id"`
	State string                  `json:"state"`
	Items []scenarioOperationItem `json:"items"`
}

func startRequest(t *testing.T, method, endpoint string, body any, headers map[string]string) <-chan operationResult {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	result := make(chan operationResult, 1)
	go func() {
		started := time.Now()
		resp, err := httpClient.Do(req)
		if err != nil {
			result <- operationResult{err: err, duration: time.Since(started)}
			return
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		result <- operationResult{code: resp.StatusCode, body: out, err: err, duration: time.Since(started)}
	}()
	return result
}

func awaitRequest(t *testing.T, result <-chan operationResult, want ...int) operationResult {
	t.Helper()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatalf("HTTP-запрос: %v", got.err)
		}
		for _, code := range want {
			if got.code == code {
				return got
			}
		}
		t.Fatalf("HTTP-запрос: %d, want %v: %s", got.code, want, got.body)
	case <-time.After(20 * time.Second):
		t.Fatal("HTTP-запрос не завершился за 20 с")
	}
	return operationResult{}
}

func timedRequest(t *testing.T, method, endpoint string, body any, headers map[string]string, want ...int) operationResult {
	t.Helper()
	return awaitRequest(t, startRequest(t, method, endpoint, body, headers), want...)
}

func cameraRow(name, identifier string) map[string]any {
	return map[string]any{
		"kind": "camera", "name": name, "domainId": scenarioDomainUID,
		"properties": map[string]any{
			"identifier": identifier, "archiveId": scenarioArchiveUID,
			"ip": "192.0.2.201", "port": 80, "vendor": "ACME", "model": "Camera1",
			"login": "operator", "password": "camera-secret",
		},
	}
}

func detectorRow(name string) map[string]any {
	return map[string]any{
		"kind": "det", "name": name,
		"properties": map[string]any{"detectorKind": "motion", "sensitivity": 5},
	}
}

// storageRow — block-хранилище с томом-файлом на диске сервера набора. disk — из disks[] сервера
// (корни узла, Т1-2); раздел целиком (part) возможен только на блочном устройстве (Т1-4).
func storageRow(name, disk string) map[string]any {
	return map[string]any{
		"kind": "archive.local", "parentId": scenarioServerUID, "name": name,
		"properties": map[string]any{"storage": "block", "encrypted": false, "retentionDays": 14, "provider": nil},
		"children": []map[string]any{{
			"kind": "volume", "name": disk,
			"properties": map[string]any{"disk": disk, "sizeBytes": 1024, "mode": "file"},
		}},
	}
}

func createUnits(t *testing.T, base, key string, rows ...map[string]any) (createUnitsResult, operationResult) {
	t.Helper()
	body := map[string]any{"items": rows}
	if key != "" {
		body["idempotencyKey"] = key
	}
	result := timedRequest(t, http.MethodPost, base+"/units", body, nil, http.StatusOK)
	var response createUnitsResult
	if err := json.Unmarshal(result.body, &response); err != nil {
		t.Fatalf("ответ POST /units: %v; %s", err, result.body)
	}
	return response, result
}

func mustCreateRow(t *testing.T, base, key string, row map[string]any) createRowResult {
	t.Helper()
	response, _ := createUnits(t, base, key, row)
	if len(response.Done) != 1 || len(response.Failed) != 0 || len(response.Done[0].Units) == 0 {
		t.Fatalf("строка не создана: %+v", response)
	}
	return response.Done[0]
}

func createFolder(t *testing.T, base, name string) unitView {
	t.Helper()
	row := map[string]any{"kind": "folder", "name": name, "domainId": scenarioDomainUID, "properties": map[string]any{}}
	return mustCreateRow(t, base, scenarioName("folder-key"), row).Units[0]
}

func listScenarioUnits(t *testing.T, base, kind string) []unitView {
	t.Helper()
	var result []unitView
	cursor := ""
	for {
		query := url.Values{"kind": {kind}, "limit": {"1000"}}
		if cursor != "" {
			query.Set("cursor", cursor)
		}
		raw := mustDo(t, http.MethodGet, base+"/units?"+query.Encode(), nil, http.StatusOK)
		var page listedUnits
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatalf("список %s: %v; %s", kind, err, raw)
		}
		result = append(result, page.Items...)
		if page.NextCursor == "" {
			return result
		}
		cursor = page.NextCursor
	}
}

func countCamerasByIdentifier(units []unitView, identifier string) int {
	count := 0
	for _, unit := range units {
		if unit.Properties["identifier"] == identifier {
			count++
		}
	}
	return count
}

func waitCameraIdentifierCount(t *testing.T, s stand, identifier string, want int) {
	t.Helper()
	var got []unitView
	eventually(t, 10*time.Second, fmt.Sprintf("число камер с identifier=%s не стало %d", identifier, want), func() bool {
		got = listScenarioUnits(t, s.a, "camera")
		return countCamerasByIdentifier(got, identifier) == want
	})
}

func waitNoNamedUnit(t *testing.T, s stand, kind, name string) {
	t.Helper()
	eventually(t, 10*time.Second, fmt.Sprintf("объект %s %q остался после компенсации", kind, name), func() bool {
		for _, unit := range listScenarioUnits(t, s.a, kind) {
			if unit.Name == name {
				return false
			}
		}
		return true
	})
}

func waitScenarioOperation(t *testing.T, s stand, match func(scenarioOperationRecord) bool) scenarioOperationRecord {
	t.Helper()
	var found scenarioOperationRecord
	eventually(t, 5*time.Second, "запись операции не появилась в SharedKV", func() bool {
		var listing struct {
			Items []kvItem `json:"items"`
		}
		raw := mustDo(t, http.MethodGet, s.control+"/control/kv?prefix=configurator", nil, http.StatusOK)
		if err := json.Unmarshal(raw, &listing); err != nil {
			t.Fatal(err)
		}
		for _, item := range listing.Items {
			if !strings.HasPrefix(scenarioKVKey(item.Key), "ops/") {
				continue
			}
			var op scenarioOperationRecord
			if json.Unmarshal(item.Value, &op) == nil && match(op) {
				found = op
				return true
			}
		}
		return false
	})
	return found
}

type controlCameraState struct {
	DeviceUID  string `json:"deviceUid"`
	ConfigETag string `json:"configEtag"`
}

func controlCameraByIdentifier(t *testing.T, s stand, identifier string) (int, controlCameraState) {
	t.Helper()
	// Точка доступа созданной одноканальной камеры — tests/fakengp/create.go:113,146.
	accessPoint := "hosts/" + scenarioServerUID + "/DeviceIpint." + identifier + "/SourceEndpoint.video:0:0"
	code, raw := do(t, http.MethodGet, s.control+"/control/camera?uid="+url.QueryEscape(accessPoint), nil)
	if code != http.StatusOK {
		return code, controlCameraState{}
	}
	var camera controlCameraState
	if err := json.Unmarshal(raw, &camera); err != nil {
		t.Fatal(err)
	}
	return code, camera
}

func deleteUnit(t *testing.T, base string, unit unitView) operationResult {
	t.Helper()
	return timedRequest(t, http.MethodDelete, base+"/units/"+unit.UID, nil,
		map[string]string{"If-Match": `"` + unit.Version + `"`}, http.StatusNoContent)
}

func failNext(t *testing.T, s stand, method string, n int, after bool) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/fail-next",
		map[string]any{"method": method, "n": n, "after": after}, http.StatusNoContent)
}

func callsSuffix(t *testing.T, s stand, suffix string) int {
	t.Helper()
	total := 0
	for method, count := range callsAt(t, s.control) {
		if strings.HasSuffix(method, "/"+suffix) {
			total += count
		}
	}
	return total
}

func TestCreateConcurrentInstancesReserveIdentifiers(t *testing.T) {
	s := operationStand(t)
	rowsA := make([]map[string]any, 0, 10)
	rowsB := make([]map[string]any, 0, 10)
	for i := 0; i < 10; i++ {
		rowsA = append(rowsA, cameraRow(fmt.Sprintf("Гонка A %02d", i), ""))
		rowsB = append(rowsB, cameraRow(fmt.Sprintf("Гонка B %02d", i), ""))
	}
	resultA := startRequest(t, http.MethodPost, s.a+"/units", map[string]any{"idempotencyKey": scenarioName("race-a"), "items": rowsA}, nil)
	resultB := startRequest(t, http.MethodPost, s.b+"/units", map[string]any{"idempotencyKey": scenarioName("race-b"), "items": rowsB}, nil)
	var responses []createUnitsResult
	for _, result := range []<-chan operationResult{resultA, resultB} {
		raw := awaitRequest(t, result, http.StatusOK)
		var response createUnitsResult
		if err := json.Unmarshal(raw.body, &response); err != nil {
			t.Fatal(err)
		}
		if len(response.Done) != 10 || len(response.Failed) != 0 {
			t.Fatalf("параллельное создание: %s", raw.body)
		}
		responses = append(responses, response)
	}
	identifiers := map[string]string{}
	devices := map[string]string{}
	for _, response := range responses {
		for _, row := range response.Done {
			camera := row.Units[0]
			identifier, _ := camera.Properties["identifier"].(string)
			if identifier == "" {
				t.Fatalf("камера без identifier: %+v", camera)
			}
			if previous := identifiers[identifier]; previous != "" {
				t.Fatalf("identifier %s выдан камерам %s и %s", identifier, previous, camera.UID)
			}
			identifiers[identifier] = camera.UID
			code, state := controlCameraByIdentifier(t, s, identifier)
			if code != http.StatusOK || state.DeviceUID == "" {
				t.Fatalf("DeviceIpint камеры %s не найден: HTTP %d", camera.UID, code)
			}
			if previous := devices[state.DeviceUID]; previous != "" {
				t.Fatalf("DeviceIpint %s перезаписан: камеры %s и %s", state.DeviceUID, previous, camera.UID)
			}
			devices[state.DeviceUID] = camera.UID
		}
	}
	if len(identifiers) != 20 || len(devices) != 20 {
		t.Fatalf("получено identifier=%d DeviceIpint=%d, want 20", len(identifiers), len(devices))
	}
}

func TestCreateTakenIdentifierWithStaleIndex(t *testing.T) {
	s := operationStand(t)
	mustDo(t, http.MethodPost, s.control+"/control/events/break", map[string]any{"ms": 3000}, http.StatusOK)
	const identifier = "990102"
	mustCreateRow(t, s.a, scenarioName("taken-original"), cameraRow("Первая камера номера", identifier))
	if got := countCamerasByIdentifier(listScenarioUnits(t, s.b, "camera"), identifier); got != 0 {
		t.Fatalf("индекс B уже увидел камеру до проверки: %d", got)
	}
	code, before := controlCameraByIdentifier(t, s, identifier)
	if code != http.StatusOK || before.ConfigETag == "" {
		t.Fatalf("исходная камера не найдена в NGP: HTTP %d", code)
	}
	s.resetCalls(t)
	response, _ := createUnits(t, s.b, scenarioName("taken-second"), cameraRow("Вторая камера номера", identifier))
	if len(response.Done) != 0 || len(response.Failed) != 1 || response.Failed[0].Code != "IDENTIFIER_TAKEN" {
		t.Fatalf("занятый номер на отстающем индексе: %+v", response)
	}
	if response.Failed[0].Field != "/properties/identifier" {
		t.Fatalf("поле занятого номера: %+v", response.Failed[0])
	}
	_, after := controlCameraByIdentifier(t, s, identifier)
	if after.ConfigETag != before.ConfigETag {
		t.Fatalf("пакет первой камеры изменился: config_etag %s → %s", before.ConfigETag, after.ConfigETag)
	}
	if got := s.changeCalls(t); got != 0 {
		t.Fatalf("занятый номер дошёл до NGP: ChangeConfig=%d", got)
	}
}

func TestCreateTakeoverAfterDeviceAdded(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	t.Cleanup(func() { s.holdChange(t, false, false) })
	folder := createFolder(t, s.a, "Папка перехвата создания")
	const identifier = "990103"
	row := cameraRow("Камера перехвата создания", identifier)
	row["folders"] = []string{folder.UID}
	s.resetCalls(t)
	s.holdChange(t, true, true)
	startRequest(t, http.MethodPost, s.b+"/units", map[string]any{"idempotencyKey": scenarioName("create-takeover"), "items": []map[string]any{row}}, nil)
	s.waitHold(t)
	op := waitScenarioOperation(t, s, func(op scenarioOperationRecord) bool {
		return op.State == "running" && len(op.Items) >= 2 && op.Items[0].Action == "createUnit" && op.Items[1].Action == "folders"
	})
	s.stopB(t)
	s.holdChange(t, false, false)
	done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+testOpPoll+8*time.Second)
	root := op.Items[0]
	foundRoot := false
	for _, item := range done.Items {
		if item.Index == root.Index {
			root.State = item.State
			root.CreatedID = item.CreatedID
			foundRoot = true
		}
	}
	if !foundRoot {
		t.Fatalf("корневой шаг %d отсутствует в итоге: %+v", root.Index, done)
	}
	want := 0
	if root.State == "ok" {
		want = 1
		if root.CreatedID == "" {
			t.Fatalf("созданный корень без createdId: %+v", done)
		}
		if code, _ := controlCameraByIdentifier(t, s, identifier); code != http.StatusOK {
			t.Fatalf("доведённая камера отсутствует в NGP: HTTP %d, op=%+v", code, done)
		}
	}
	// Считаем по имени: номер новой камеры индекс пока не показывает (П13-21), а проверка — что второго устройства нет.
	eventually(t, 10*time.Second, fmt.Sprintf("камер перехвата не стало %d", want), func() bool {
		count := 0
		for _, unit := range listScenarioUnits(t, s.a, "camera") {
			if unit.Name == "Камера перехвата создания" {
				count++
			}
		}
		return count == want
	})
}

func TestCreateSecondCallFailureCompensates(t *testing.T) {
	t.Run("storage volume", func(t *testing.T) {
		s := operationStand(t)
		name := scenarioName("Хранилище с отказом тома")
		s.resetCalls(t)
		failNext(t, s, "ChangeConfig", 2, false)
		response, _ := createUnits(t, s.a, scenarioName("fail-volume"), storageRow(name, "N:"))
		assertCreateFailure(t, response)
		waitNoNamedUnit(t, s, "archive.local", name)
		if got := s.changeCalls(t); got != 3 {
			t.Fatalf("создание, отказ тома и компенсация: ChangeConfig=%d, want 3", got)
		}
	})

	// Сбой SetObjectsMembership — неизвестный исход, а не отказ: разбор видит прежнее членство
	// и выполняет шаг заново (opstep/creation.go, resolveCreatedFolders; ADR-010, п. 5). Строка — done.
	t.Run("camera folders retry", func(t *testing.T) {
		s := operationStand(t)
		folder := createFolder(t, s.a, "Папка сбоя членства")
		name := scenarioName("Камера со сбоем папок")
		row := cameraRow(name, "990104")
		row["folders"] = []string{folder.UID}
		s.resetCalls(t)
		failNext(t, s, "SetObjectsMembership", 1, false)
		response, _ := createUnits(t, s.a, scenarioName("fail-folders"), row)
		if len(response.Done) != 1 || len(response.Failed) != 0 {
			t.Fatalf("строка после сбоя папок: %+v", response)
		}
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("устройство без компенсации: ChangeConfig=%d, want 1", got)
		}
		if got := callsSuffix(t, s, "SetObjectsMembership"); got < 1 {
			t.Fatalf("папки не вызваны: SetObjectsMembership=%d", got)
		}
	})

	t.Run("camera detector", func(t *testing.T) {
		s := operationStand(t)
		name := scenarioName("Камера с отказом детектора")
		row := cameraRow(name, "990105")
		row["children"] = []map[string]any{detectorRow("Детектор с отказом")}
		s.resetCalls(t)
		failNext(t, s, "ChangeConfig", 2, false)
		response, _ := createUnits(t, s.a, scenarioName("fail-detector"), row)
		assertCreateFailure(t, response)
		waitNoNamedUnit(t, s, "camera", name)
		if got := s.changeCalls(t); got != 3 {
			t.Fatalf("создание, отказ детектора и компенсация: ChangeConfig=%d, want 3", got)
		}
	})
}

func assertCreateFailure(t *testing.T, response createUnitsResult) {
	t.Helper()
	if len(response.Done) != 0 || len(response.Failed) != 1 || response.Failed[0].Code == "" {
		t.Fatalf("строка после отказа второго вызова: %+v", response)
	}
}

func TestDeleteCleansDetectorReferencesAndRecords(t *testing.T) {
	s := operationStand(t)
	other := mustCreateRow(t, s.a, scenarioName("record-reference-other"), cameraRow("Камера со ссылкой", "990106")).Units[0]
	other = s.unit(t, s.a, other.UID)
	row := cameraRow("Камера удаляемого детектора", "990107")
	row["children"] = []map[string]any{detectorRow("Удаляемый детектор")}
	created := mustCreateRow(t, s.a, scenarioName("record-reference-target"), row)
	target := created.Units[0]
	detector := created.Units[1]
	eventually(t, 5*time.Second, "записи версий созданных камеры и детектора не появились", func() bool {
		_, _, rootOK := s.versionRecord(t, target.UID)
		_, _, detectorOK := s.versionRecord(t, detector.UID)
		return rootOK && detectorOK
	})
	patchUnit(t, s.a, other.UID, other.Version, map[string]any{
		"properties": map[string]any{"recordDetectorIds": []string{detector.UID}},
	}, http.StatusOK)
	_, beforeRecord, ok := s.versionRecord(t, other.UID)
	if !ok {
		t.Fatal("запись другой камеры исчезла до удаления")
	}
	beforeN := beforeRecord.N
	deleteUnit(t, s.a, s.unit(t, s.a, target.UID))
	eventually(t, 10*time.Second, "записи удалённых камеры и детектора остались в SharedKV", func() bool {
		_, _, rootOK := s.versionRecord(t, target.UID)
		_, _, detectorOK := s.versionRecord(t, detector.UID)
		return !rootOK && !detectorOK
	})
	eventually(t, 10*time.Second, "recordDetectorIds другой камеры не очищен с ростом версии на 1", func() bool {
		current := s.unit(t, s.a, other.UID)
		ids, _ := current.Properties["recordDetectorIds"].([]any)
		_, record, ok := s.versionRecord(t, other.UID)
		return ok && len(ids) == 0 && record.N == beforeN+1 && current.Version == unitverVersion(record)
	})
}

func unitverVersion(record versionRecord) string {
	return fmt.Sprintf("%s.%d", record.Epoch, record.N)
}

func TestDeleteUnknownOutcomeResolvedWithoutRepeat(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	t.Cleanup(func() { s.holdChange(t, false, false) })
	camera := mustCreateRow(t, s.a, scenarioName("delete-unknown-create"), cameraRow("Камера неизвестного удаления", "990108")).Units[0]
	camera = s.unit(t, s.b, camera.UID)
	s.resetCalls(t)
	s.holdChange(t, true, true)
	startRequest(t, http.MethodDelete, s.b+"/units/"+camera.UID, nil, map[string]string{"If-Match": `"` + camera.Version + `"`})
	s.waitHold(t)
	op := waitScenarioOperation(t, s, func(op scenarioOperationRecord) bool {
		return op.State == "running" && len(op.Items) == 1 && op.Items[0].Action == "delete" && op.Items[0].TargetID == camera.UID
	})
	s.stopB(t)
	s.holdChange(t, false, false)
	done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+testOpPoll+8*time.Second)
	if done.OK != 1 || done.Failed != 0 || done.Items[0].State != "ok" {
		t.Fatalf("разбор удаления: %+v", done)
	}
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("removed повторён после разбора чтением: ChangeConfig=%d, want 1", got)
	}
}

// Включение не входит в 1.3: enabled отсутствует в writable камеры (internal/kinds/kinds.go:34).
func TestCreateLicenseExceeded(t *testing.T) {
	s := operationStand(t)
	mustDo(t, http.MethodPost, s.control+"/control/license-limit", map[string]any{"service": "DeviceIpint", "limit": 0}, http.StatusNoContent)
	s.resetCalls(t)
	response, _ := createUnits(t, s.a, scenarioName("license-create"), cameraRow("Камера сверх лицензии", "990110"))
	if len(response.Done) != 0 || len(response.Failed) != 1 || response.Failed[0].Code != "LICENSE_EXCEEDED" {
		t.Fatalf("создание без лицензии: %+v", response)
	}
	if got := s.changeCalls(t); got != 0 {
		t.Fatalf("создание без лицензии вызвало ChangeConfig=%d", got)
	}
}
