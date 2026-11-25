package scenarios

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func checkScenarioLatency(t *testing.T, name string, elapsed, threshold time.Duration) {
	t.Helper()
	t.Logf("%s: %s (порог %s, двойной порог %s)", name, elapsed.Round(time.Millisecond), threshold, 2*threshold)
	if elapsed > 2*threshold {
		t.Errorf("%s = %s, больше двойного порога %s", name, elapsed, 2*threshold)
	}
}

func TestCreateDeleteAndFormatLatency(t *testing.T) {
	t.Run("camera with folder and detector", func(t *testing.T) {
		s := operationStand(t)
		folder := createFolder(t, s.a, "Папка замера создания")
		row := cameraRow("Камера замера создания", "990111")
		row["folders"] = []string{folder.UID}
		row["children"] = []map[string]any{detectorRow("Детектор замера создания")}
		response, result := createUnits(t, s.a, scenarioName("latency-camera"), row)
		if len(response.Done) != 1 || len(response.Failed) != 0 {
			t.Fatalf("создание для замера: %+v", response)
		}
		checkScenarioLatency(t, "POST /units: камера с папкой и детектором", result.duration, time.Second)
	})

	t.Run("storage with first volume", func(t *testing.T) {
		s := operationStand(t)
		response, result := createUnits(t, s.a, scenarioName("latency-storage"), storageRow("Хранилище замера", "O:"))
		if len(response.Done) != 1 || len(response.Failed) != 0 || len(response.Done[0].Units) != 2 {
			t.Fatalf("хранилище для замера: %+v", response)
		}
		checkScenarioLatency(t, "POST /units: хранилище с первым томом", result.duration, time.Second)
	})

	t.Run("delete camera with children", func(t *testing.T) {
		s := operationStand(t)
		row := cameraRow("Камера замера удаления", "990112")
		row["children"] = []map[string]any{detectorRow("Детектор замера удаления")}
		camera := mustCreateRow(t, s.a, scenarioName("latency-delete-one"), row).Units[0]
		camera = s.unit(t, s.a, camera.UID)
		result := deleteUnit(t, s.a, camera)
		checkScenarioLatency(t, "DELETE камеры с детьми", result.duration, 500*time.Millisecond)
	})

	t.Run("delete twenty objects", func(t *testing.T) {
		s := operationStand(t)
		rows := make([]map[string]any, 0, 20)
		for i := 0; i < 20; i++ {
			rows = append(rows, cameraRow(fmt.Sprintf("Камера массового удаления %02d", i), ""))
		}
		created, _ := createUnits(t, s.a, scenarioName("latency-delete-twenty-create"), rows...)
		if len(created.Done) != 20 || len(created.Failed) != 0 {
			t.Fatalf("камеры для массового удаления: done=%d failed=%d", len(created.Done), len(created.Failed))
		}
		items := make([]map[string]any, 0, 20)
		for _, row := range created.Done {
			camera := s.unit(t, s.a, row.Units[0].UID)
			items = append(items, map[string]any{"id": camera.UID, "version": camera.Version})
		}
		result := timedRequest(t, http.MethodPost, s.a+"/objects/delete", map[string]any{
			"idempotencyKey": scenarioName("latency-delete-twenty"), "items": items,
		}, nil, http.StatusOK)
		var response struct {
			Done   []string `json:"done"`
			Failed []any    `json:"failed"`
		}
		if err := json.Unmarshal(result.body, &response); err != nil || len(response.Done) != 20 || len(response.Failed) != 0 {
			t.Fatalf("массовое удаление: %v; %s", err, result.body)
		}
		checkScenarioLatency(t, "POST /objects/delete: 20 объектов", result.duration, 3*time.Second)
	})

	t.Run("format volume", func(t *testing.T) {
		s := operationStand(t)
		created := mustCreateRow(t, s.a, scenarioName("latency-format-create"), storageRow("Хранилище замера форматирования", "P:"))
		volume := created.Units[1]
		mustDo(t, http.MethodPost, s.control+"/control/format-duration", map[string]any{"ms": 1500}, http.StatusNoContent)
		started := time.Now()
		result := awaitRequest(t, startRequest(t, http.MethodPost, s.a+"/units/"+volume.UID+"/actions/format", map[string]any{}, nil), http.StatusAccepted)
		op := decodeOperationResult(t, result)
		t.Logf("format: ответ 202: %s", result.duration.Round(time.Millisecond))
		eventually(t, 5*time.Second, "том не получил state=format", func() bool {
			current := s.unit(t, s.a, volume.UID)
			return current.Properties["state"] == "format"
		})
		formatAt := time.Now()
		t.Logf("format: state=format: %s", time.Since(started).Round(time.Millisecond))
		done := waitOperation(t, s.a, op.ID, 10*time.Second)
		operationAt := time.Now()
		t.Logf("format: конец шага в GET /operations/{id}: %s (state=%s ok=%d failed=%d), после state=format %s",
			time.Since(started).Round(time.Millisecond), done.State, done.OK, done.Failed, operationAt.Sub(formatAt).Round(time.Millisecond))
		eventually(t, 10*time.Second, "том не стал ready после format", func() bool {
			current := s.unit(t, s.a, volume.UID)
			return current.Properties["state"] == "ready"
		})
		readyAt := time.Now()
		t.Logf("format: state=ready в GET /units/{uid}: %s, после конца шага %s",
			time.Since(started).Round(time.Millisecond), readyAt.Sub(operationAt).Round(time.Millisecond))
		checkScenarioLatency(t, "format тома до ready (ожидание NGP 1,5 с)", time.Since(started), 2*time.Second)
	})
}
