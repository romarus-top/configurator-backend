package scenarios

import (
	"encoding/json"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func replicaStand(t *testing.T) stand {
	t.Helper()
	s := standFromEnv(t)
	if s.replicaControl == "" {
		t.Skip("нужен стенд реплик: SCENARIO_REPLICAS=1 make scenarios")
	}
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	waitReplicaConverged(t, s)
	return s
}

// waitReplicaConverged ждёт, пока записи configurator на первичной и реплике совпадут и
// простоят без перемен дольше задержки снимка (6 с). После сброса экземпляры переписывают
// записи объектов, а B читает реплику и сверяет CAS с первичной: без ожидания захват
// операции получает EConflict на каждой попытке и 409 BUSY без targetId.
func waitReplicaConverged(t *testing.T, s stand) {
	t.Helper()
	snapshot := func(control string) string {
		raw := mustDo(t, http.MethodGet, control+"/control/kv?prefix=configurator", nil, http.StatusOK)
		var listing struct {
			Items []kvItem `json:"items"`
		}
		if err := json.Unmarshal(raw, &listing); err != nil {
			t.Fatal(err)
		}
		revs := make([]string, 0, len(listing.Items))
		for _, item := range listing.Items {
			revs = append(revs, item.Key+"="+item.Revision)
		}
		slices.Sort(revs)
		return strings.Join(revs, ",")
	}
	last, since := "", time.Now()
	eventually(t, 60*time.Second, "реплика не догнала первичную после сброса", func() bool {
		primary, replica := snapshot(s.control), snapshot(s.replicaControl)
		if primary != replica || primary != last {
			last, since = primary, time.Now()
			return false
		}
		return time.Since(since) > 7*time.Second
	})
}

func holdChangeAt(t *testing.T, control string, on, after bool) {
	t.Helper()
	mustDo(t, http.MethodPost, control+"/control/hold-change", map[string]any{"on": on, "after": after}, http.StatusNoContent)
}

func waitHoldAt(t *testing.T, control string) {
	t.Helper()
	eventually(t, 20*time.Second, "ChangeConfig не дошёл до удержания реплики", func() bool {
		var state struct {
			Waiting bool `json:"waiting"`
		}
		raw := mustDo(t, http.MethodGet, control+"/control/hold-change", nil, http.StatusOK)
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatal(err)
		}
		return state.Waiting
	})
}

func TestReplicaLagStaleLeaseConflict(t *testing.T) {
	if os.Getenv("SCENARIO_REPLICA_LONG_Q") != "1" {
		t.Skip("нужен CONFIGURATOR_TEST_OP_RESOLVE=30s и SCENARIO_REPLICA_LONG_Q=1: иначе операция завершается до снимка реплики")
	}
	s := replicaStand(t)
	body := patchOperationBody(t, s, s.a, scenarioName("replica-stale-key"), "Устаревшая аренда", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	op := createOperation(t, s.a, body, http.StatusAccepted)
	s.waitHold(t)
	var stale storedOperation
	eventually(t, 10*time.Second, "B не получил запись операции с задержкой", func() bool {
		_, record, ok := storedOperationAt(t, s.replicaControl, op.ID)
		stale = record
		return ok && record.Lease != nil
	})
	_, current, ok := s.storedOperation(t, op.ID)
	if !ok || current.Lease == nil || stale.Lease == nil {
		t.Fatalf("аренды реплик: stale=%+v current=%+v", stale.Lease, current.Lease)
	}
	if stale.Lease.Gen != 1 || current.Lease.Gen != 1 {
		t.Fatalf("устаревший CAS изменил поколение: stale=%d current=%d", stale.Lease.Gen, current.Lease.Gen)
	}
	eventually(t, 10*time.Second, "аренда на B не стала просроченной", func() bool {
		return time.Now().After(stale.Lease.Deadline.Add(testOpSkew))
	})
	eventually(t, 5*time.Second, "A не продлил аренду после устаревшего чтения B", func() bool {
		_, record, _ := s.storedOperation(t, op.ID)
		return record.Lease != nil && record.Lease.Gen == 1 && record.Lease.Deadline.After(stale.Lease.Deadline)
	})
	done := waitOperation(t, s.a, op.ID, 70*time.Second)
	if done.OK != 1 {
		t.Fatalf("операция после конфликта устаревшей аренды: %+v", done)
	}
	if got := s.changeCalls(t); got != 2 {
		t.Fatalf("ChangeConfig=%d, want 2 (удержанный и повтор после Q)", got)
	}
	s.holdChange(t, false, false)
}

func TestReplicaLagNoDoubleWrite(t *testing.T) {
	s := replicaStand(t)
	t.Cleanup(func() { s.resumeB(t) })
	body := patchOperationBody(t, s, s.b, scenarioName("replica-write-key"), "Одна запись реплики", operationCameraUIDs[:1], false)
	mustDo(t, http.MethodPost, s.replicaControl+"/control/calls/reset", nil, http.StatusNoContent)
	holdChangeAt(t, s.replicaControl, true, true)
	op := createOperation(t, s.b, body, http.StatusAccepted)
	waitHoldAt(t, s.replicaControl)
	s.pauseB(t)
	holdChangeAt(t, s.replicaControl, false, false)
	done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+5*time.Second)
	if done.OK != 1 {
		t.Fatalf("операция после перехвата отстающей реплики: %+v", done)
	}
	if got := callsAt(t, s.replicaControl)[changeConfigMethod]; got != 1 {
		t.Fatalf("применённый шаг записан повторно: ChangeConfig=%d, want 1", got)
	}
	// Проснувшийся B держит аренду gen=1: его CAS отклоняется («oprec: конфликт CAS»),
	// и он останавливается до вызова NGP (ADR-010, протокол шага, п. 1 и 3).
	s.resumeB(t)
	time.Sleep(testOpLease)
	if got := callsAt(t, s.replicaControl)[changeConfigMethod]; got != 1 {
		t.Fatalf("B после пробуждения повторил запись: ChangeConfig=%d, want 1", got)
	}
}

func TestReplicaLagHoldVisible(t *testing.T) {
	s := replicaStand(t)
	before := s.unit(t, s.a, cameraUID)
	body := patchOperationBody(t, s, s.a, scenarioName("replica-hold-key"), "Удержание реплики", operationCameraUIDs[:1], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	createOperation(t, s.a, body, http.StatusAccepted)
	s.waitHold(t)
	result := patchUnit(t, s.b, cameraUID, before.Version, map[string]any{"name": scenarioName("PATCH реплики")},
		http.StatusConflict, http.StatusPreconditionFailed)
	if result.code == http.StatusConflict {
		var problem struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(result.body, &problem); err != nil || problem.Code != "BUSY" {
			t.Fatalf("PATCH на B: %d %s", result.code, result.body)
		}
	}
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("PATCH на отстающей реплике прошёл: ChangeConfig=%d, want 1", got)
	}
	s.holdChange(t, false, false)
}

func TestT07StopsBeforeLeaseDeadlineWithoutSharedKV(t *testing.T) {
	s := operationStand(t)
	body := patchOperationBody(t, s, s.b, scenarioName("t07-key"), "Потеря SharedKV", operationCameraUIDs[1:2], false)
	s.resetCalls(t)
	s.holdChange(t, true, false)
	op := createOperation(t, s.b, body, http.StatusAccepted)
	s.waitHold(t)
	_, before, ok := s.storedOperation(t, op.ID)
	if !ok || before.Lease == nil {
		t.Fatalf("нет аренды перед потерей SharedKV: %+v", before)
	}
	mustDo(t, http.MethodPost, s.control+"/control/kv/offline", map[string]any{"offline": true}, http.StatusNoContent)
	t.Cleanup(func() {
		mustDo(t, http.MethodPost, s.control+"/control/kv/offline", map[string]any{"offline": false}, http.StatusNoContent)
	})
	eventually(t, 6*time.Second, "не наступил срок аренды T-07", func() bool {
		return time.Now().After(before.Lease.Deadline.Add(500 * time.Millisecond))
	})
	_, after, ok := s.storedOperation(t, op.ID)
	if !ok || after.Lease == nil {
		t.Fatalf("аренда после потери SharedKV: %+v", after)
	}
	if after.Lease.Gen != before.Lease.Gen || !after.Lease.Deadline.Equal(before.Lease.Deadline) {
		t.Fatalf("исполнитель без SharedKV продлил или перехватил аренду: %+v → %+v", before.Lease, after.Lease)
	}
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("после потери SharedKV исполнитель вызвал NGP: ChangeConfig=%d, want 1", got)
	}
	s.holdChange(t, false, false)
}
