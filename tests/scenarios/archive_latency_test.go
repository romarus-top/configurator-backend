package scenarios

// Замер раздела 5 плана 2.1 (docs/plans/2.1-архивы-и-выгрузки.md) на поддельном NGP, набор one-domain.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// worstGet — худшее время из пяти чтений; first проверяет тело первого ответа.
func worstGet(t *testing.T, address string, first func([]byte)) time.Duration {
	t.Helper()
	var worst time.Duration
	for i := range 5 {
		result := timedRequest(t, http.MethodGet, address, nil, nil, http.StatusOK)
		if i == 0 {
			first(result.body)
		}
		worst = max(worst, result.duration)
	}
	return worst
}

func itemCount(t *testing.T, raw []byte, name string) int {
	t.Helper()
	var body map[string]json.RawMessage
	var items []any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body[name], &items); err != nil {
		t.Fatalf("%s: %v; %s", name, err, raw)
	}
	return len(items)
}

func TestA8Latency(t *testing.T) {
	t.Run("record", func(t *testing.T) {
		s := operationStand(t)
		unit := s.unit(t, s.a, recordCamera)
		result := patchUnit(t, s.a, recordCamera, unit.Version, map[string]any{"properties": map[string]any{
			"archiveId": networkStore, "recordMode": "always", "preRecordSec": 9,
			"extraArchives": []map[string]any{
				{"archiveId": scenarioArchiveUID, "recordMode": "always", "stream": "main"},
				{"archiveId": "50000009-0000-4000-8000-000000000000", "recordMode": "always", "stream": "main"},
			},
		}}, http.StatusOK)
		checkScenarioLatency(t, "PATCH записи камеры, три архива", result.duration, 500*time.Millisecond)
	})

	t.Run("edge", func(t *testing.T) {
		s := operationStand(t)
		s.resetFixture(t, edgeFixture(t, 10))
		storage := edgeStorage(t, s)
		result := patchUnit(t, s.a, storage.UID, storage.Version, edgeModeBody("all"), http.StatusOK)
		replicas := 0
		for _, camera := range listScenarioUnits(t, s.a, "camera") {
			if camera.Properties["recordMode"] == "replica" {
				replicas++
			}
		}
		if replicas != 10 {
			t.Fatalf("камер с репликой %d, want 10", replicas)
		}
		checkScenarioLatency(t, "PATCH storage replication, 10 камер", result.duration, time.Second)
	})

	t.Run("read", func(t *testing.T) {
		s := operationStand(t)
		to := time.Now().UTC().Truncate(time.Hour)
		query := url.Values{"from": {to.Add(-24 * time.Hour).Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}, "limit": {"1000"}}
		worst := worstGet(t, s.a+"/units/"+recordCamera+"/timeline?"+query.Encode(), func(raw []byte) {
			if itemCount(t, raw, "items") == 0 {
				t.Fatal("шкала пуста")
			}
		})
		checkScenarioLatency(t, "GET timeline за сутки, худшее из 5", worst, 300*time.Millisecond)
		days := url.Values{"from": {to.AddDate(0, 0, -30).Format("2006-01-02")}, "to": {to.Format("2006-01-02")}}
		worst = worstGet(t, s.a+"/units/"+recordCamera+"/recording-days?"+days.Encode(), func(raw []byte) {
			if n := itemCount(t, raw, "days"); n != 31 {
				t.Fatalf("суток %d, want 31", n)
			}
		})
		checkScenarioLatency(t, "GET recording-days 31 сутки, худшее из 5", worst, 300*time.Millisecond)
	})

	t.Run("pos", func(t *testing.T) {
		s := operationStand(t)
		sources := listScenarioUnits(t, s.a, "eventsrc")
		if len(sources) != 1 {
			t.Fatalf("касс %d, want 1", len(sources))
		}
		// Точка журнала кассы — tests/fakengp/pos_source.go (seedPosDevices, PosSourceAccessPoint).
		access := "hosts/" + scenarioServerUID + "/DeviceIpint.990001/SourceEndpoint.textEvent:0"
		for i := range 220 {
			mustDo(t, http.MethodPost, s.control+"/control/text-event", map[string]any{"source": access, "text": fmt.Sprintf("строка %d", i)}, http.StatusOK)
		}
		worst := worstGet(t, s.a+"/units/"+sources[0].UID+"/pos/raw?limit=200", func(raw []byte) {
			if n := itemCount(t, raw, "items"); n != 200 {
				t.Fatalf("строк %d, want 200", n)
			}
		})
		checkScenarioLatency(t, "GET pos/raw 200 строк, худшее из 5", worst, 300*time.Millisecond)
	})

	t.Run("fetch", func(t *testing.T) {
		s := operationStand(t)
		replicaCamera(t, s)
		result := awaitRequest(t, startFetch(t, s.a, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), 10), http.StatusOK)
		if view := decodeFetch(t, result); view.Accepted != 7 {
			t.Fatalf("archive-fetch: %+v", view)
		}
		checkScenarioLatency(t, "POST archive-fetch на 10 суток", result.duration, 500*time.Millisecond)
	})

	t.Run("ptz", func(t *testing.T) {
		s := operationStand(t)
		result := timedRequest(t, http.MethodPut, s.a+"/units/"+cameraUID+"/ptz", map[string]any{"pan": 0.3, "ttlSec": 1}, nil, http.StatusOK)
		checkScenarioLatency(t, "PUT ptz", result.duration, 200*time.Millisecond)
	})

	t.Run("export", func(t *testing.T) {
		s := operationStand(t)
		// Не кратно секунде: опрос идёт раз в 1 с от создания сессии, кратный срок дал бы лучший случай.
		const delay = 5100 * time.Millisecond
		s.exportDelay(t, delay)
		streamA, _ := openStream(t, "A", s.a, "", "")
		s.resetCalls(t)
		result := timedRequest(t, http.MethodPost, s.a+"/exports", exportBody(scenarioName("latency-export")), nil, http.StatusAccepted)
		checkScenarioLatency(t, "POST /exports", result.duration, 300*time.Millisecond)
		job := decodeExport(t, result.body)
		eventually(t, 5*time.Second, "сессия выгрузки не начата", func() bool { return callsSuffix(t, s, "StartSession") == 1 })
		// Подделка завершает сессию через delay после StartSession; погрешность — шаг опроса eventually, 20 мс.
		doneAt := time.Now().Add(delay)
		streamA.waitFor(t, doneAt.Add(10*time.Second), "export.finished", exportEvent(job.ID, "export.finished"))
		checkScenarioLatency(t, "от done в NGP до export.finished", max(0, time.Since(doneAt)), 2*time.Second)
	})
}
