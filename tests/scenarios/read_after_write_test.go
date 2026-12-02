package scenarios

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

// Сценарии ADR-024, п. 2 Confirmation (docs/plans/С-ADR-024.md, раздел 2.4): запись на A, проверка на B
// при задержке событий подписки в поддельном NGP (POST /control/events/delay, волна В1).

// missWait — CONFIGURATOR_MISS_WAIT по умолчанию; make run2 его не задаёт.
const missWait = time.Second

// readAfterWriteStand — стенд make run2 с одним поддельным NGP. В режиме реплик B ходит в другой
// поддельный NGP, и правки A доходят туда снимком через 6 с, а не событием подписки: гонку ADR-024
// там не поставить.
func readAfterWriteStand(t *testing.T) stand {
	t.Helper()
	s := standFromEnv(t)
	if s.replicaControl != "" {
		t.Skip("сценарии ADR-024 — на одном поддельном NGP: make scenarios без SCENARIO_REPLICAS")
	}
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	t.Cleanup(func() { s.eventDelay(t, 0) })
	return s
}

func (s stand) eventDelay(t *testing.T, d time.Duration) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/events/delay", map[string]any{"delayMs": d.Milliseconds()}, http.StatusOK)
}

func scenarioVolumeRow(parent string) map[string]any {
	return map[string]any{
		"kind": "volume", "parentId": parent, "name": "E",
		"properties": map[string]any{"disk": "E:", "sizeBytes": 1024, "mode": "file"},
	}
}

func scenarioStorageRow(name string) map[string]any {
	return map[string]any{
		"kind": "archive.local", "parentId": scenarioServerUID, "name": name,
		"properties": map[string]any{"storage": "block", "encrypted": false, "retentionDays": 14, "provider": nil},
	}
}

// failedOnly — единственная отклонённая строка ответа POST /units.
func failedOnly(t *testing.T, response createUnitsResult) createRowResult {
	t.Helper()
	if len(response.Done) != 0 || len(response.Failed) != 1 {
		t.Fatalf("ожидали одну отклонённую строку: %+v", response)
	}
	return response.Failed[0]
}

func uidsOf(response createUnitsResult) []string {
	var ids []string
	for _, row := range response.Done {
		for _, unit := range row.Units {
			ids = append(ids, unit.UID)
		}
	}
	return ids
}

// Сценарий 1 (симптом 1): A создаёт хранилище, B сразу создаёт том под ним. Событие идёт 0,5 с —
// меньше MissWait, и B дожидается родителя: NOT_SUPPORTED /kind (том создаётся только с хранилищем),
// а не VALIDATION_FAILED /parentId.
func TestReadAfterWriteParentOnOtherInstance(t *testing.T) {
	s := readAfterWriteStand(t)
	const delay = 500 * time.Millisecond
	s.eventDelay(t, delay)
	storage := mustCreateRow(t, s.a, "", scenarioStorageRow(scenarioName("Хранилище ADR-024"))).Units[0].UID

	response, result := createUnits(t, s.b, "", scenarioVolumeRow(storage))
	row := failedOnly(t, response)
	if row.Code != "NOT_SUPPORTED" || row.Field != "/kind" {
		t.Fatalf("том на B: %s %s, ожидали NOT_SUPPORTED /kind", row.Code, row.Field)
	}
	if limit := missWait + delay; result.duration >= limit {
		t.Fatalf("том на B ответил за %v, ожидали меньше %v", result.duration, limit)
	}
	t.Logf("том на B: %s за %v", row.Code, result.duration)
}

// Граница решения: событие идёт дольше MissWait — B не дожидается родителя и даёт прежний отказ
// VALIDATION_FAILED /parentId, не раньше MissWait и без пересборки индекса.
func TestReadAfterWriteParentDelayLongerThanMissWait(t *testing.T) {
	s := readAfterWriteStand(t)
	const delay = 2 * time.Second
	s.eventDelay(t, delay)
	storage := mustCreateRow(t, s.a, "", scenarioStorageRow(scenarioName("Хранилище ADR-024"))).Units[0].UID

	response, result := createUnits(t, s.b, "", scenarioVolumeRow(storage))
	row := failedOnly(t, response)
	if row.Code != "VALIDATION_FAILED" || row.Field != "/parentId" {
		t.Fatalf("том на B: %s %s, ожидали VALIDATION_FAILED /parentId", row.Code, row.Field)
	}
	if result.duration < missWait-100*time.Millisecond || result.duration >= delay {
		t.Fatalf("отказ на B за %v, ожидали от %v до %v", result.duration, missWait, delay)
	}
	t.Logf("том на B: %s за %v", row.Code, result.duration)
}

// Сценарий 2 (симптом 5): A переводит запись камеры на новый поток, B сразу удаляет этот поток.
// Индекс B ещё пишет старый поток, но шаг удаления читает привязку ArchiveContext свежо (В3):
// VALIDATION_FAILED /properties/stream.
func TestReadAfterWriteRecordedStreamOnOtherInstance(t *testing.T) {
	s := readAfterWriteStand(t)
	created := mustCreateRow(t, s.a, "", map[string]any{
		"kind": "stream", "parentId": cameraUID, "name": scenarioName("Поток ADR-024"),
		"properties": map[string]any{"res": "640x480", "fps": 5},
	}).Units[0]
	code, _ := created.Properties["streamId"].(string)
	if code == "" {
		t.Fatalf("у потока нет streamId: %+v", created)
	}
	var onB unitView
	eventually(t, 5*time.Second, "B не увидел новый поток", func() bool {
		status, raw := do(t, http.MethodGet, s.b+"/units/"+created.UID, nil)
		return status == http.StatusOK && json.Unmarshal(raw, &onB) == nil
	})

	s.eventDelay(t, 2*time.Second)
	camera := s.unit(t, s.a, cameraUID)
	patchUnit(t, s.a, cameraUID, camera.Version, map[string]any{"properties": map[string]any{"stream": code}}, http.StatusOK)
	// GET камеры на B подтянул бы правку (catchUp, ПП-1), список отдаёт индекс как есть.
	stale := false
	for _, unit := range listScenarioUnits(t, s.b, "camera") {
		stale = stale || unit.UID == cameraUID && unit.Properties["stream"] != nil && unit.Properties["stream"] != code
	}
	if !stale {
		t.Fatalf("индекс B уже знает правку A: сценарий не воспроизводит устаревшее поле")
	}

	result := timedRequest(t, http.MethodDelete, s.b+"/units/"+created.UID, nil,
		map[string]string{"If-Match": `"` + onB.Version + `"`}, http.StatusUnprocessableEntity)
	var problem struct{ Code, Field string }
	if err := json.Unmarshal(result.body, &problem); err != nil {
		t.Fatalf("Problem: %v; %s", err, result.body)
	}
	if problem.Code != "VALIDATION_FAILED" || problem.Field != "/properties/stream" {
		t.Fatalf("удаление записываемого потока на B: %s", result.body)
	}
}

// Сценарий 3 (симптом 3): повтор POST /units с тем же idempotencyKey на B сразу после записи на A —
// 200 с теми же uid, а не 502 (повтор не находил createdId в индексе B).
func TestReadAfterWriteRepeatCreateOnOtherInstance(t *testing.T) {
	s := readAfterWriteStand(t)
	s.eventDelay(t, 500*time.Millisecond)
	key := scenarioName("adr024-repeat")
	row := cameraRow(scenarioName("Камера ADR-024"), "")
	row["children"] = []map[string]any{detectorRow("Детектор ADR-024")}

	first, _ := createUnits(t, s.a, key, row)
	want := uidsOf(first)
	if len(first.Failed) != 0 || len(want) != 2 {
		t.Fatalf("создание на A: %+v", first)
	}
	repeat, result := createUnits(t, s.b, key, row)
	if len(repeat.Failed) != 0 {
		t.Fatalf("повтор на B: %+v", repeat)
	}
	if got := uidsOf(repeat); !slices.Equal(got, want) {
		t.Fatalf("повтор на B: uid %v, ожидали %v", got, want)
	}
	t.Logf("повтор на B: 200 за %v", result.duration)
}

// Сценарий 4 (окно Д): список на B сразу после создания на A может ещё не содержать объекта;
// через 1 с после конца задержки событий содержит. Это проверка объявленного окна, а не гарантии.
func TestReadAfterWriteListWindowOnOtherInstance(t *testing.T) {
	s := readAfterWriteStand(t)
	const delay = 2 * time.Second
	s.eventDelay(t, delay)
	created := time.Now()
	folder := createFolder(t, s.a, scenarioName("Папка ADR-024"))
	contains := func() bool {
		return slices.ContainsFunc(listScenarioUnits(t, s.b, "folder"), func(u unitView) bool { return u.UID == folder.UID })
	}
	t.Logf("список на B сразу после создания содержит папку: %v", contains())
	time.Sleep(time.Until(created.Add(delay + time.Second)))
	if !contains() {
		t.Fatalf("через %v после создания на A список на B без папки %s", time.Since(created), folder.UID)
	}
}
