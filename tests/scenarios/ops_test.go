package scenarios

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"testing"
	"time"
)

// Камеры на серверах набора не offline: шаг patch отвергает камеру выключенного сервера (opstep/stepper.go).
var operationCameraUIDs = []string{
	"30000013-0000-4000-8000-000000000000",
	"30000041-0000-4000-8000-000000000000",
	"30000043-0000-4000-8000-000000000000",
	"30000044-0000-4000-8000-000000000000",
	"30000151-0000-4000-8000-000000000000",
	"30000152-0000-4000-8000-000000000000",
	"30000153-0000-4000-8000-000000000000",
	"30000155-0000-4000-8000-000000000000",
	"30000156-0000-4000-8000-000000000000",
	"30000158-0000-4000-8000-000000000000",
	"30000160-0000-4000-8000-000000000000",
	"30000161-0000-4000-8000-000000000000",
	"30000162-0000-4000-8000-000000000000",
	"30000165-0000-4000-8000-000000000000",
	"30000180-0000-4000-8000-000000000000",
	"30000181-0000-4000-8000-000000000000",
	"30000182-0000-4000-8000-000000000000",
	"30000183-0000-4000-8000-000000000000",
	"30000185-0000-4000-8000-000000000000",
	"30000186-0000-4000-8000-000000000000",
}

const (
	testOpLease   = 3 * time.Second
	testOpSkew    = time.Second
	testOpResolve = 4 * time.Second
	testOpPoll    = 2 * time.Second // опрос ops/ в cmd/configurator
)

func operationStand(t *testing.T) stand {
	t.Helper()
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	return s
}

func TestOpTakeoverAfterStop(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	body := patchOperationBody(t, s, s.b, scenarioName("takeover-key"), "Перехват", operationCameraUIDs, false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	started := time.Now()
	result := startOperation(t, s.b, body)
	s.waitHold(t)
	op := decodeOperationResult(t, awaitOperation(t, result, http.StatusAccepted))
	s.stopB(t)
	stopped := time.Now()
	s.holdChange(t, false, false)
	lease := s.waitLeaseGeneration(t, op.ID, 2, testOpLease+testOpSkew+testOpPoll+2*time.Second)
	t.Logf("перехват 20 шагов после остановки B: %s, state=%s lease=%+v", time.Since(stopped).Round(time.Millisecond), lease.State, lease.Lease)
	done := waitOperation(t, s.a, op.ID, 3*testOpResolve+5*time.Second)
	if done.Total != 20 || done.OK != 20 || done.Failed != 0 || len(done.Items) != 20 {
		t.Fatalf("итог после перехвата: %+v", done)
	}
	for i, item := range done.Items {
		if item.Index != i || item.State != "ok" {
			t.Errorf("шаг %d после перехвата: %+v", i, item)
		}
	}
	t.Logf("20 шагов после остановки B завершены за %s, ChangeConfig=%d", time.Since(started).Round(time.Millisecond), s.changeCalls(t))
}

func TestT05AppliedStepIsNotRepeated(t *testing.T) {
	t.Run("patch", func(t *testing.T) {
		s := operationStand(t)
		t.Cleanup(func() { s.startB(t) })
		body := patchOperationBody(t, s, s.b, scenarioName("t05-patch-key"), "T-05 patch", operationCameraUIDs[:1], false)
		s.resetCalls(t)
		s.holdChange(t, true, true)
		result := startOperation(t, s.b, body)
		s.waitHold(t)
		op := decodeOperationResult(t, awaitOperation(t, result, http.StatusAccepted))
		s.stopB(t)
		s.holdChange(t, false, false)
		lease := s.waitLeaseGeneration(t, op.ID, 2, testOpLease+testOpSkew+testOpPoll+2*time.Second)
		t.Logf("запись T-05 после перехвата: lease=%+v intent=%+v holds=%v", lease.Lease, lease.Intent, lease.Holds)
		done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+5*time.Second)
		if done.OK != 1 || done.Failed != 0 || done.Items[0].State != "ok" {
			t.Fatalf("итог T-05 patch: %+v", done)
		}
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("применённый patch повторён: ChangeConfig=%d, want 1", got)
		}
	})

	t.Run("createUnit", func(t *testing.T) {
		s := operationStand(t)
		t.Cleanup(func() { s.startB(t) })
		before := s.unit(t, s.b, cameraUID)
		body := map[string]any{
			"idempotencyKey": scenarioName("t05-create-key"),
			"items": []map[string]any{{
				"uid": cameraUID,
				"createUnit": map[string]any{
					"kind": "det", "name": scenarioName("T-05 детектор"),
					"properties": map[string]any{"detectorKind": "motion", "sensitivity": 5},
				},
			}},
			"expectedVersions": map[string]string{cameraUID: before.Version},
		}
		s.resetCalls(t)
		s.holdChange(t, true, true)
		result := startOperation(t, s.b, body)
		s.waitHold(t)
		op := decodeOperationResult(t, awaitOperation(t, result, http.StatusAccepted))
		s.stopB(t)
		s.holdChange(t, false, false)
		done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+5*time.Second)
		if done.OK != 1 || done.Items[0].CreatedID == "" {
			t.Fatalf("итог T-05 createUnit: %+v", done)
		}
		mustDo(t, http.MethodGet, s.a+"/units/"+done.Items[0].CreatedID, nil, http.StatusOK)
		if got := s.changeCalls(t); got != 1 {
			t.Fatalf("создан второй детектор: ChangeConfig=%d, want 1", got)
		}
	})
}

func TestT06OldOwnerCannotCommitAfterResume(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.resumeB(t) })
	body := patchOperationBody(t, s, s.b, scenarioName("t06-key"), "T-06", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	result := startOperation(t, s.b, body)
	s.waitHold(t)
	op := decodeOperationResult(t, awaitOperation(t, result, http.StatusAccepted))
	s.pauseB(t)
	// Худший случай перехвата: продление перед паузой + Lease + Skew + период опроса A,
	// затем чтение и CAS. Прежний срок Lease+Skew+2 с совпадал с этой границей без запаса.
	s.waitLeaseGeneration(t, op.ID, 2, testOpLease+testOpSkew+testOpPoll+2*time.Second)
	done := waitOperation(t, s.a, op.ID, 2*testOpResolve+5*time.Second)
	if done.OK != 1 {
		t.Fatalf("A не завершил шаг после перехвата: %+v", done)
	}
	if got := s.changeCalls(t); got != 2 {
		t.Fatalf("до SIGCONT ChangeConfig=%d, want 2 (удержанный и повтор A)", got)
	}
	beforeItem, beforeRecord, ok := s.storedOperation(t, op.ID)
	if !ok || beforeRecord.State != "done" {
		t.Fatalf("запись после перехвата: ok=%v %+v", ok, beforeRecord)
	}
	s.holdChange(t, false, false)
	s.resumeB(t)
	stableUntil := time.Now().Add(time.Second)
	for time.Now().Before(stableUntil) {
		if got := s.changeCalls(t); got != 2 {
			t.Fatalf("после SIGCONT старый исполнитель вызвал NGP: ChangeConfig=%d", got)
		}
		item, record, ok := s.storedOperation(t, op.ID)
		if !ok || item.Revision != beforeItem.Revision || record.Lease != nil {
			t.Fatalf("старый исполнитель изменил запись операции: revision %q → %q, lease %+v",
				beforeItem.Revision, item.Revision, record.Lease)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestT06bHoldUntilQ(t *testing.T) {
	s := operationStand(t)
	before := s.unit(t, s.a, cameraUID)
	body := patchOperationBody(t, s, s.b, scenarioName("t06b-key"), "T-06б", operationCameraUIDs[:1], false)
	s.holdChange(t, true, false)
	result := startOperation(t, s.b, body)
	s.waitHold(t)
	op := decodeOperationResult(t, awaitOperation(t, result, http.StatusAccepted))
	_, record, ok := s.storedOperation(t, op.ID)
	if !ok || record.Intent == nil {
		t.Fatalf("нет intent удержанного шага: %+v", record)
	}
	intentAt := record.Intent.At
	patchUnit(t, s.a, cameraUID, before.Version, map[string]any{"name": scenarioName("До Q")}, http.StatusConflict)
	done := waitOperation(t, s.a, op.ID, 2*testOpResolve+4*time.Second)
	elapsed := time.Since(intentAt)
	t.Logf("разбор intent с значением «до»: %s после intent.at, Q=%s", elapsed.Round(time.Millisecond), testOpResolve)
	if elapsed < testOpResolve-200*time.Millisecond {
		t.Errorf("шаг разобран раньше intent.at+Q: %s", elapsed)
	}
	if elapsed > testOpResolve+2*time.Second+300*time.Millisecond {
		t.Errorf("шаг разобран позже intent.at+Q+2с: %s", elapsed)
	}
	if done.OK != 1 {
		t.Fatalf("итог T-06б: %+v", done)
	}
	patchUnit(t, s.a, cameraUID, done.Items[0].Version, map[string]any{"name": scenarioName("После Q")}, http.StatusOK)
	s.holdChange(t, false, false)
}

func TestT08OneStaleVersionPreventsAllWrites(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("t08-key"), "T-08", operationCameraUIDs, false)
	versions := body["expectedVersions"].(map[string]string)
	versions[operationCameraUIDs[10]] = "stale-version"
	s.resetCalls(t)
	result := awaitOperation(t, startOperation(t, s.a, body), http.StatusPreconditionFailed)
	if code := operationProblemCode(t, result); code != "VERSION_MISMATCH" {
		t.Fatalf("код отказа T-08 = %q, want VERSION_MISMATCH", code)
	}
	if got := s.changeCalls(t); got != 0 {
		t.Fatalf("одна устаревшая версия из 20 дала %d ChangeConfig, want 0", got)
	}
}

func TestIdemOtherInstance(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("idem-other-key"), "Идемпотентность", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	first := createOperation(t, s.a, body, http.StatusAccepted)
	s.waitHold(t)
	second := createOperation(t, s.b, body, http.StatusAccepted)
	if second.ID != first.ID {
		t.Fatalf("повтор на B создал другую операцию: %q → %q", first.ID, second.ID)
	}
	s.holdChange(t, false, false)
	waitOperation(t, s.a, first.ID, 10*time.Second)
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("повтор на другом экземпляре дал ChangeConfig=%d, want 1", got)
	}
}

func TestIdemConcurrent(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("idem-concurrent-key"), "Одновременный ключ", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	start := make(chan struct{})
	resultA := startOperationAfter(t, s.a, body, start)
	resultB := startOperationAfter(t, s.b, body, start)
	close(start)
	s.waitHold(t)
	first := decodeOperationResult(t, awaitOperation(t, resultA, http.StatusAccepted))
	second := decodeOperationResult(t, awaitOperation(t, resultB, http.StatusAccepted))
	if first.ID != second.ID {
		t.Fatalf("одновременные запросы создали %q и %q", first.ID, second.ID)
	}
	s.holdChange(t, false, false)
	waitOperation(t, s.a, first.ID, 10*time.Second)
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("одновременные повторы дали ChangeConfig=%d, want 1", got)
	}
}

func TestOpBusyCrossInstance(t *testing.T) {
	s := operationStand(t)
	before := s.unit(t, s.b, cameraUID)
	body := patchOperationBody(t, s, s.a, scenarioName("busy-first-key"), "Занято операцией", operationCameraUIDs[:1], false)
	s.holdChange(t, true, false)
	first := createOperation(t, s.a, body, http.StatusAccepted)
	s.waitHold(t)
	otherBody := patchOperationBody(t, s, s.b, scenarioName("busy-second-key"), "Вторая операция", operationCameraUIDs[:1], false)
	second := awaitOperation(t, startOperation(t, s.b, otherBody), http.StatusConflict)
	if code := operationProblemCode(t, second); code != "BUSY" {
		t.Fatalf("вторая операция: код %q, want BUSY", code)
	}
	patchUnit(t, s.b, cameraUID, before.Version, map[string]any{"name": scenarioName("PATCH занятого")}, http.StatusConflict)
	s.holdChange(t, false, false)
	waitOperation(t, s.a, first.ID, 10*time.Second)
}

func TestConcurrentRevertOneWins(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("revert-race-key"), "Гонка отката", operationCameraUIDs[:1], true)
	original := createOperation(t, s.a, body, http.StatusOK)
	start := make(chan struct{})
	resultA := startOperationActionAfter(t, s.a, original.ID, "revert", start)
	resultB := startOperationActionAfter(t, s.b, original.ID, "revert", start)
	close(start)
	a := awaitOperation(t, resultA, http.StatusAccepted, http.StatusConflict)
	b := awaitOperation(t, resultB, http.StatusAccepted, http.StatusConflict)
	codes := []int{a.code, b.code}
	sort.Ints(codes)
	if codes[0] != http.StatusAccepted || codes[1] != http.StatusConflict {
		t.Fatalf("два отката: статусы %d и %d; A=%s B=%s", a.code, b.code, a.body, b.body)
	}
	loser := a
	if b.code == http.StatusConflict {
		loser = b
	}
	if code := operationProblemCode(t, loser); code != "NOT_REVERTIBLE" {
		t.Fatalf("проигравший откат: код %q, want NOT_REVERTIBLE", code)
	}
}

func TestProgressOnOtherInstance(t *testing.T) {
	s := operationStand(t)
	streamB, _ := openStream(t, "B", s.b, "", "")
	uids := operationCameraUIDs[:5]
	body := patchOperationBody(t, s, s.a, scenarioName("progress-key"), "Ход на B", uids, false)
	started := time.Now()
	op := createOperation(t, s.a, body, http.StatusAccepted)
	progress := 0
	for {
		msg := streamB.next(t, 3*time.Second)
		if msg.Data["kind"] != "operation" || msg.Data["entityId"] != op.ID {
			continue
		}
		switch msg.Type() {
		case "operation.progress":
			progress++
			t.Logf("operation.progress %d/%d на B: %s", progress, len(uids), time.Since(started).Round(time.Millisecond))
		case "operation.finished":
			if progress != len(uids) {
				t.Fatalf("на B %d operation.progress, want %d", progress, len(uids))
			}
			waitOperation(t, s.a, op.ID, time.Second)
			return
		}
	}
}

func TestOpLongerThanToken(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	mustDo(t, http.MethodPost, s.control+"/control/token-ttl", map[string]any{"seconds": 2}, http.StatusNoContent)
	t.Cleanup(func() {
		mustDo(t, http.MethodPost, s.control+"/control/token-ttl", map[string]any{"seconds": 300}, http.StatusNoContent)
	})
	s.stopB(t)
	s.startB(t)
	s.warm(t)
	body := patchOperationBody(t, s, s.b, scenarioName("token-key"), "Дольше токена", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	started := time.Now()
	op := createOperation(t, s.b, body, http.StatusAccepted)
	s.waitHold(t)
	const renewMethod = "/axxonsoft.bl.auth.AuthenticationService/RenewSession2"
	eventually(t, 12*time.Second, "операция не прожила дольше токена и не продлила его дважды", func() bool {
		return time.Since(started) > 2500*time.Millisecond && callsAt(t, s.control)[renewMethod] >= 2
	})
	s.holdChange(t, false, false)
	done := waitOperation(t, s.a, op.ID, 2*testOpResolve+5*time.Second)
	if done.OK != 1 {
		t.Fatalf("операция дольше токена: %+v", done)
	}
	elapsed := time.Since(started)
	if elapsed <= 2*time.Second {
		t.Fatalf("операция завершилась за %s, короткий токен не проверен", elapsed)
	}
	renews := callsAt(t, s.control)[renewMethod]
	t.Logf("операция длиннее токена 2 с: %s, RenewSession2=%d", elapsed.Round(time.Millisecond), renews)
	// Токен 2 с продлевается на половине срока: около раза в секунду на подписку и сессию входа.
	// Сотни и тысячи вызовов — шторм продления (было ~26 тыс. за 4 с).
	if renews > 100 {
		t.Fatalf("шторм продления токена: RenewSession2=%d за %s", renews, elapsed.Round(time.Millisecond))
	}
}

func TestOperationCreateLatency(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("create-latency-key"), "Замер POST", operationCameraUIDs, false)
	result := awaitOperation(t, startOperation(t, s.a, body), http.StatusAccepted)
	op := decodeOperationResult(t, result)
	t.Logf("POST /operations, 20 шагов, ответ 202: %s", result.duration.Round(time.Millisecond))
	if result.duration > 500*time.Millisecond {
		t.Errorf("POST /operations 20 шагов = %s, порог 500 мс", result.duration)
	}
	done := waitOperation(t, s.a, op.ID, 20*time.Second)
	if done.OK != 20 {
		t.Fatalf("операция замера: ok=%d failed=%d", done.OK, done.Failed)
	}
}

func TestOperationPatchStepLatency(t *testing.T) {
	s := operationStand(t)
	version := s.unit(t, s.a, cameraUID).Version
	durations := make([]time.Duration, 0, 20)
	for i := 0; i < 20; i++ {
		body := map[string]any{
			"idempotencyKey": fmt.Sprintf("step-latency-%d-%d", time.Now().UnixNano(), i),
			"items": []map[string]any{{
				"uid": cameraUID, "patch": map[string]any{"name": fmt.Sprintf("Замер шага %02d", i+1)},
			}},
			"expectedVersions": map[string]string{cameraUID: version}, "wait": true,
		}
		result := awaitOperation(t, startOperation(t, s.a, body), http.StatusOK)
		op := decodeOperationResult(t, result)
		if op.OK != 1 {
			t.Fatalf("шаг замера %d: %+v", i, op)
		}
		version = op.Items[0].Version
		durations = append(durations, result.duration)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50, p95, max := durations[9], durations[18], durations[19]
	t.Logf("шаг patch камеры, 20 шагов: p50=%s p95=%s max=%s", p50.Round(time.Millisecond), p95.Round(time.Millisecond), max.Round(time.Millisecond))
	if max > 300*time.Millisecond {
		t.Errorf("max шага patch = %s, порог 300 мс", max)
	}
}

func TestOperationWaitLatency(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("wait-latency-key"), "Замер wait", operationCameraUIDs[:3], true)
	result := awaitOperation(t, startOperation(t, s.a, body), http.StatusOK)
	op := decodeOperationResult(t, result)
	if op.State != "done" || op.OK != 3 {
		t.Fatalf("wait:true: %+v", op)
	}
	t.Logf("POST /operations wait:true, 3 шага, ответ 200: %s", result.duration.Round(time.Millisecond))
	if result.duration > 1500*time.Millisecond {
		t.Errorf("wait:true 3 шага = %s, порог 1,5 с", result.duration)
	}
}

func startOperationAfter(t *testing.T, base string, body any, start <-chan struct{}) <-chan operationResult {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan operationResult, 1)
	go func() {
		<-start
		req, err := http.NewRequest(http.MethodPost, base+"/operations", bytes.NewReader(raw))
		if err != nil {
			result <- operationResult{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			result <- operationResult{err: err}
			return
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		result <- operationResult{code: resp.StatusCode, body: out, err: err}
	}()
	return result
}

func startOperationActionAfter(t *testing.T, base, id, action string, start <-chan struct{}) <-chan operationResult {
	t.Helper()
	result := make(chan operationResult, 1)
	go func() {
		<-start
		req, err := http.NewRequest(http.MethodPost, base+"/operations/"+id+"/"+action, nil)
		if err != nil {
			result <- operationResult{err: err}
			return
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			result <- operationResult{err: err}
			return
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		result <- operationResult{code: resp.StatusCode, body: out, err: err}
	}()
	return result
}
