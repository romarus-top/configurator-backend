package scenarios

// Сценарии A8 плана 2.1 (docs/plans/2.1-архивы-и-выгрузки.md, раздел 4.3): запись камеры, edge, шкала,
// дозапись, PTZ и тома на двух экземплярах и поддельном NGP. Выгрузки — export_test.go.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"configurator-backend/tests/fakengp/data"
)

const (
	recordCamera = "30000041-0000-4000-8000-000000000000" // «always», архив scenarioArchiveUID
	edgeSecond   = "30000038-0000-4000-8000-000000000000" // второй канал регистратора при stand.channels
	networkStore = "50000012-0000-4000-8000-000000000000" // uid больше, чем у scenarioArchiveUID
)

type archiveContextView struct {
	Storage string         `json:"storage"`
	Default bool           `json:"default"`
	Props   map[string]any `json:"props"`
}

// archiveContexts — набор ArchiveContext камеры в NGP. Отсутствующее свойство равно нулевому: так их читает бакенд.
func (s stand) archiveContexts(t *testing.T, camera string) []archiveContextView {
	t.Helper()
	var all []archiveContextView
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/archive-contexts?camera="+url.QueryEscape(camera), nil, http.StatusOK), &all); err != nil {
		t.Fatal(err)
	}
	for i, item := range all {
		props := map[string]any{}
		for key, value := range item.Props {
			if value != nil && value != false && value != float64(0) && value != "" {
				props[key] = value
			}
		}
		all[i].Props = props
	}
	return all
}

func recordView(unit unitView) map[string]any {
	view := map[string]any{}
	for _, name := range []string{"archiveId", "recordMode", "replicaFrom", "extraArchives", "preRecordSec", "retentionDays", "decimation"} {
		value := unit.Properties[name]
		// depthDays строк вычисляет сервер по истории и часам: в набор записи не входит.
		if rows, ok := value.([]any); ok {
			for _, raw := range rows {
				if row, ok := raw.(map[string]any); ok {
					delete(row, "depthDays")
				}
			}
		}
		view[name] = value
	}
	return view
}

func waitRecord(t *testing.T, s stand, base, label, uid string, want map[string]any) {
	t.Helper()
	var got map[string]any
	deadline := time.Now().Add(eventDeadline)
	for {
		got = recordView(s.unit(t, base, uid))
		if reflect.DeepEqual(got, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: запись камеры %v, want %v", label, got, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func replaceMainArchive() map[string]any {
	return map[string]any{"properties": map[string]any{
		"archiveId": networkStore, "recordMode": "always", "preRecordSec": 9, "retentionDays": 20,
		"extraArchives": []map[string]any{{"archiveId": scenarioArchiveUID, "recordMode": "always", "stream": "main"}},
	}}
}

// Правка записи на A видна на B; основной архив — по is_default, а не по наименьшему uid; откат на B
// возвращает прежний набор ArchiveContext (разделы 3.3, ADR-024). own — у камеры свои срок, предзапись и поток;
// inherited — полей нет, действует умолчание хранилища (../consolem/api/BACKEND.md:220).
func TestA8RecordPatchReadOnOtherInstanceAndRevert(t *testing.T) {
	for _, name := range []string{"own", "inherited"} {
		t.Run(name, func(t *testing.T) {
			s := operationStand(t)
			seen := map[string]bool{}
			if name == "own" {
				unit := s.unit(t, s.a, recordCamera)
				patchUnit(t, s.a, recordCamera, unit.Version, map[string]any{"properties": map[string]any{
					"retentionDays": 40, "preRecordSec": 5, "stream": "main",
				}}, http.StatusOK)
				seen[operationFor(t, s, recordCamera, "patch").ID] = true
			}
			before := s.unit(t, s.a, recordCamera)
			beforeContexts := s.archiveContexts(t, recordCamera)
			patched := patchUnit(t, s.a, recordCamera, before.Version, replaceMainArchive(), http.StatusOK)
			want := recordView(patched.unit(t))
			if want["archiveId"] != networkStore || want["preRecordSec"] != float64(9) || want["retentionDays"] != float64(20) {
				t.Fatalf("ответ PATCH: %v", want)
			}
			waitRecord(t, s, s.a, "A", recordCamera, want)
			waitRecord(t, s, s.b, "B", recordCamera, want)
			contexts := s.archiveContexts(t, recordCamera)
			if len(contexts) != 2 || !slices.ContainsFunc(contexts, func(c archiveContextView) bool { return c.Storage == networkStore && c.Default }) {
				t.Fatalf("набор ArchiveContext после правки: %+v", contexts)
			}
			fetch := func(base, archive string, want int) {
				t.Helper()
				mustDo(t, http.MethodPost, base+"/units/"+recordCamera+"/archive-fetch",
					map[string]any{"archiveId": archive, "from": "2026-10-01T00:00:00Z", "to": "2026-10-02T00:00:00Z"}, want)
			}
			for _, base := range []string{s.a, s.b} {
				fetch(base, networkStore, http.StatusOK)
				fetch(base, scenarioArchiveUID, http.StatusConflict)
			}

			op := waitScenarioOperation(t, s, func(op scenarioOperationRecord) bool {
				return len(op.Items) == 1 && op.Items[0].TargetID == recordCamera && op.Items[0].Action == "patch" && !seen[op.ID]
			})
			back := revertOn(t, s.b, op.ID)
			if back.OK != 1 || back.Failed != 0 {
				t.Fatalf("откат записи: %+v", back)
			}
			waitRecord(t, s, s.a, "A после отката", recordCamera, recordView(before))
			waitRecord(t, s, s.b, "B после отката", recordCamera, recordView(before))
			if got := s.archiveContexts(t, recordCamera); !reflect.DeepEqual(got, beforeContexts) {
				t.Fatalf("набор ArchiveContext после отката: %+v, want %+v", got, beforeContexts)
			}
		})
	}
}

// Экземпляр заморожен после ChangeConfig записи — другой разбирает исход чтением контекстов, второго
// вызова нет (ADR-010).
func TestA8RecordPatchUnknownOutcomeOtherInstance(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() {
		s.resumeB(t)
		s.stopB(t)
		s.startB(t)
	})
	before := s.unit(t, s.b, recordCamera)
	s.resetCalls(t)
	s.holdChange(t, true, true)
	t.Cleanup(func() { s.holdChange(t, false, false) })
	_ = startPatch(t, s.b, recordCamera, before.Version, replaceMainArchive())
	s.waitHold(t)
	op := operationFor(t, s, recordCamera, "patch")
	s.pauseB(t)
	s.holdChange(t, false, false)
	done := waitOperation(t, s.a, op.ID, testOpLease+testOpSkew+testOpPoll+testOpResolve+5*time.Second)
	if done.State != "done" || done.OK != 1 || done.Failed != 0 {
		t.Fatalf("итог правки записи после перехвата: %+v", done)
	}
	if got := s.changeCalls(t); got != 1 {
		t.Fatalf("правка записи повторена: ChangeConfig=%d, want 1", got)
	}
	if got := s.unit(t, s.a, recordCamera).Properties["archiveId"]; got != networkStore {
		t.Fatalf("архив камеры после перехвата: %v", got)
	}
	if contexts := s.archiveContexts(t, recordCamera); len(contexts) != 2 {
		t.Fatalf("набор ArchiveContext: %+v", contexts)
	}
}

// edgeFixture — набор, где первые count камер стоят на одном регистраторе Virtual со встроенным хранилищем.
func edgeFixture(t *testing.T, count int) map[string]any {
	t.Helper()
	var document struct {
		Units []map[string]any `json:"units"`
	}
	if err := json.Unmarshal(data.OneDomain, &document); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, unit := range document.Units {
		if unit["kind"] != "camera" || seen == count {
			continue
		}
		seen++
		properties := unit["properties"].(map[string]any)
		properties["vendor"], properties["model"] = "Virtual", "Virtual"
		properties["serverId"] = scenarioServerUID
		properties["archiveId"], properties["recordMode"] = scenarioArchiveUID, "always"
		delete(properties, "extraArchives")
		unit["status"].(map[string]any)["link"] = "online"
	}
	return map[string]any{"units": document.Units, "stand": map[string]any{"channels": count}}
}

func edgeStorage(t *testing.T, s stand) unitView {
	t.Helper()
	storages := listScenarioUnits(t, s.a, "storage")
	if len(storages) != 1 {
		t.Fatalf("встроенных хранилищ %d, want 1: %+v", len(storages), storages)
	}
	return s.unit(t, s.a, storages[0].UID)
}

func edgeModeBody(mode string) map[string]any {
	return map[string]any{"properties": map[string]any{"replication": map[string]any{"mode": mode}}}
}

// mode: all на B → перезапуск B → off: камеры возвращаются к прежним режимам, память в SharedKV
// переживает перезапуск (раздел 3.4).
func TestA8EdgeMemorySurvivesRestart(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	fixture := edgeFixture(t, 2)
	for _, unit := range fixture["units"].([]map[string]any) {
		if unit["uid"] == edgeSecond {
			properties := unit["properties"].(map[string]any)
			// Свой срок: закрепление унаследованного срока проверяет TestA8RecordPatch…/inherited.
			properties["recordMode"], properties["retentionDays"] = "none", 25
		}
	}
	s.resetFixture(t, fixture)
	storage := edgeStorage(t, s)
	modes := map[string]string{cameraUID: "always", edgeSecond: "none"}
	before := map[string][]archiveContextView{}
	for uid := range modes {
		before[uid] = s.archiveContexts(t, uid)
	}
	wait := func(base, label, uid, mode string) {
		t.Helper()
		eventually(t, eventDeadline, label+": режим камеры "+uid+" не стал "+mode, func() bool {
			return s.unit(t, base, uid).Properties["recordMode"] == mode
		})
	}
	wait(s.b, "B", edgeSecond, "none")

	patchUnit(t, s.b, storage.UID, s.unit(t, s.b, storage.UID).Version, edgeModeBody("all"), http.StatusOK)
	for uid := range modes {
		wait(s.a, "A", uid, "replica")
		wait(s.b, "B", uid, "replica")
	}
	item, _, ok := s.versionRecord(t, storage.UID)
	if !ok || !strings.Contains(string(item.Value), `"edgeMemory"`) {
		t.Fatalf("память прежних режимов не в SharedKV: %s", item.Value)
	}

	s.stopB(t)
	s.startB(t)
	s.warm(t)
	patchUnit(t, s.b, storage.UID, s.unit(t, s.b, storage.UID).Version, edgeModeBody("off"), http.StatusOK)
	for uid, mode := range modes {
		wait(s.a, "A", uid, mode)
		wait(s.b, "B", uid, mode)
		if got := s.archiveContexts(t, uid); !reflect.DeepEqual(got, before[uid]) {
			t.Errorf("ArchiveContext %s после off: %+v, want %+v", uid, got, before[uid])
		}
	}
}

// Правка одного канала регистратора на A и сразу mode: all на B: забор включается на всех каналах,
// а ответ и NGP совпадают (раздел 3.4, ADR-024).
func TestA8EdgeAllAfterChannelPatchOtherInstance(t *testing.T) {
	s := operationStand(t)
	s.resetFixture(t, edgeFixture(t, 2))
	storage := edgeStorage(t, s)
	second := s.unit(t, s.a, edgeSecond)
	patchUnit(t, s.a, edgeSecond, second.Version, map[string]any{"properties": map[string]any{"recordMode": "none"}}, http.StatusOK)
	eventually(t, eventDeadline, "B не увидел правку канала", func() bool {
		return s.unit(t, s.b, edgeSecond).Properties["recordMode"] == "none"
	})
	patched := patchUnit(t, s.b, storage.UID, s.unit(t, s.b, storage.UID).Version, edgeModeBody("all"), http.StatusOK).unit(t)
	for _, uid := range []string{cameraUID, edgeSecond} {
		contexts := s.archiveContexts(t, uid)
		if len(contexts) != 1 || contexts[0].Props["replicaSrc"] != true {
			t.Errorf("камера %s не переведена на забор: %+v", uid, contexts)
		}
	}
	replication, _ := patched.Properties["replication"].(map[string]any)
	if replication["mode"] != "all" {
		t.Errorf("ответ 200 с mode=%v, want all", replication["mode"])
	}
}

type spanView struct {
	SpanID string    `json:"spanId"`
	Start  time.Time `json:"start"`
	End    time.Time `json:"end"`
}

func timeline(t *testing.T, base, uid string, from, to time.Time) []spanView {
	t.Helper()
	query := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}, "limit": {"1000"}}
	var page struct {
		Items       []spanView `json:"items"`
		Unavailable []any      `json:"unavailable"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+uid+"/timeline?"+query.Encode(), nil, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Unavailable) != 0 {
		t.Fatalf("недоступные дорожки: %v", page.Unavailable)
	}
	return page.Items
}

func spanIDs(spans []spanView) []string {
	ids := make([]string, 0, len(spans))
	for _, span := range spans {
		ids = append(ids, span.SpanID)
	}
	return ids
}

// spanId одного спана одинаков на A и B, в другом окне и после перезапуска B (ADR-028).
func TestA8SpanIDSameOnInstancesAndAfterRestart(t *testing.T) {
	s := operationStand(t)
	t.Cleanup(func() { s.startB(t) })
	to := time.Now().UTC().Truncate(time.Hour)
	from := to.Add(-24 * time.Hour)
	want := timeline(t, s.a, recordCamera, from, to)
	if len(want) < 2 || len(slices.Compact(slices.Sorted(slices.Values(spanIDs(want))))) != len(want) {
		t.Fatalf("спаны A: %+v", want)
	}
	if got := timeline(t, s.b, recordCamera, from, to); !reflect.DeepEqual(got, want) {
		t.Fatalf("спаны B: %+v, want %+v", got, want)
	}
	// Окно начинается внутри первого спана: границы подрезаны, id прежний.
	inside := want[0].Start.Add(want[0].End.Sub(want[0].Start) / 2).Truncate(time.Second)
	if got := timeline(t, s.b, recordCamera, inside, to); got[0].SpanID != want[0].SpanID {
		t.Fatalf("id подрезанного спана: %s, want %s", got[0].SpanID, want[0].SpanID)
	}
	s.stopB(t)
	s.startB(t)
	s.warm(t)
	if got := timeline(t, s.b, recordCamera, from, to); !reflect.DeepEqual(got, want) {
		t.Fatalf("спаны B после перезапуска: %+v, want %+v", got, want)
	}
}

type fetchResult struct {
	Accepted int `json:"accepted"`
	Refused  []struct {
		Reason string `json:"reason"`
	} `json:"refused"`
}

func decodeFetch(t *testing.T, result operationResult) fetchResult {
	t.Helper()
	var view fetchResult
	if err := json.Unmarshal(result.body, &view); err != nil {
		t.Fatalf("archive-fetch: %v; %s", err, result.body)
	}
	for _, refusal := range view.Refused {
		if refusal.Reason != "per_person" {
			t.Fatalf("причина отказа: %s", result.body)
		}
	}
	return view
}

func startFetch(t *testing.T, base string, from time.Time, days int) <-chan operationResult {
	t.Helper()
	return startRequest(t, http.MethodPost, base+"/units/"+recordCamera+"/archive-fetch", map[string]any{
		"archiveId": networkStore, "from": from.Format(time.RFC3339), "to": from.AddDate(0, 0, days).Format(time.RFC3339),
	}, nil)
}

// replicaCamera переводит камеру на реплику из другого архива: у основного архива появляется BackupSource.
func replicaCamera(t *testing.T, s stand) {
	t.Helper()
	unit := s.unit(t, s.a, recordCamera)
	patchUnit(t, s.a, recordCamera, unit.Version, map[string]any{"properties": map[string]any{
		"archiveId": networkStore, "recordMode": "replica", "replicaFrom": scenarioArchiveUID,
		"extraArchives": []map[string]any{{"archiveId": scenarioArchiveUID, "recordMode": "always", "stream": "main"}},
	}}, http.StatusOK)
	eventually(t, eventDeadline, "B не увидел реплику", func() bool {
		return s.unit(t, s.b, recordCamera).Properties["recordMode"] == "replica"
	})
}

type fetchIntent struct {
	From  time.Time `json:"from"`
	State string    `json:"state"`
}

func fetchIntents(t *testing.T, s stand) []fetchIntent {
	t.Helper()
	for _, item := range s.kvItems(t) {
		if !strings.HasPrefix(scenarioKVKey(item.Key), "fetch/") {
			continue
		}
		var record struct {
			Intents []fetchIntent `json:"intents"`
		}
		if err := json.Unmarshal(item.Value, &record); err != nil {
			t.Fatal(err)
		}
		return record.Intents
	}
	return nil
}

func (s stand) kvItems(t *testing.T) []kvItem {
	t.Helper()
	var listing struct {
		Items []kvItem `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/kv?prefix=configurator", nil, http.StatusOK), &listing); err != nil {
		t.Fatal(err)
	}
	return listing.Items
}

// archive-fetch одновременно с A и B на 5 и 5 суток: принято ровно 7 (ADR-027).
func TestA8ArchiveFetchQuotaAcrossInstances(t *testing.T) {
	s := operationStand(t)
	replicaCamera(t, s)
	s.resetCalls(t)
	first := startFetch(t, s.a, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), 5)
	second := startFetch(t, s.b, time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC), 5)
	a := decodeFetch(t, awaitRequest(t, first, http.StatusOK))
	b := decodeFetch(t, awaitRequest(t, second, http.StatusOK))
	t.Logf("A принято %d, B принято %d", a.Accepted, b.Accepted)
	if a.Accepted+b.Accepted != 7 || len(a.Refused)+len(b.Refused) != 3 {
		t.Fatalf("A %+v, B %+v", a, b)
	}
	if got := callsSuffix(t, s, "MakeBackup"); got != 7 {
		t.Fatalf("MakeBackup=%d, want 7", got)
	}
	if intents := fetchIntents(t, s); len(intents) != 7 {
		t.Fatalf("намерения в SharedKV: %+v", intents)
	}
}

// Потерянный ответ MakeBackup держит квоту: сутки не подаются повторно, и другой экземпляр считает их занятыми.
// Смену суток доказывает модульный тест internal/archfetch — часы экземпляров стенда не управляются.
func TestA8ArchiveFetchLostReplyHoldsQuota(t *testing.T) {
	s := operationStand(t)
	replicaCamera(t, s)
	mustDo(t, http.MethodPost, s.control+"/control/backup-lost-reply", map[string]any{"on": true}, http.StatusNoContent)
	s.resetCalls(t)
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	lost := decodeFetch(t, awaitRequest(t, startFetch(t, s.a, day, 1), http.StatusOK))
	if lost.Accepted != 0 || len(lost.Refused) != 0 {
		t.Fatalf("потерянный ответ: %+v", lost)
	}
	if intents := fetchIntents(t, s); len(intents) != 1 || intents[0].State != "unknown" {
		t.Fatalf("намерение потерянного ответа: %+v", intents)
	}
	repeat := decodeFetch(t, awaitRequest(t, startFetch(t, s.b, day, 1), http.StatusOK))
	if repeat.Accepted != 1 || callsSuffix(t, s, "MakeBackup") != 1 {
		t.Fatalf("повтор суток: %+v, MakeBackup=%d, want 1", repeat, callsSuffix(t, s, "MakeBackup"))
	}
	rest := decodeFetch(t, awaitRequest(t, startFetch(t, s.b, day.AddDate(0, 0, 10), 8), http.StatusOK))
	if rest.Accepted != 6 || len(rest.Refused) != 2 {
		t.Fatalf("квота после потерянного ответа: %+v", rest)
	}
	if got := callsSuffix(t, s, "MakeBackup"); got != 7 {
		t.Fatalf("MakeBackup=%d, want 7", got)
	}
}

type telemetryView struct {
	Sessions map[string]int `json:"sessions"`
	Moves    map[string]struct {
		Pan  float64 `json:"pan"`
		Tilt float64 `json:"tilt"`
	} `json:"moves"`
}

func (s stand) telemetry(t *testing.T) telemetryView {
	t.Helper()
	var view telemetryView
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/telemetry", nil, http.StatusOK), &view); err != nil {
		t.Fatal(err)
	}
	return view
}

func (v telemetryView) moving() bool {
	for _, move := range v.Moves {
		if move.Pan != 0 || move.Tilt != 0 {
			return true
		}
	}
	return false
}

// Аренда PTZ ttlSec: 2 без продления: через 2 с движение остановлено, сессия NGP освобождена (раздел 3.8).
func TestA8PtzLeaseExpires(t *testing.T) {
	s := operationStand(t)
	body := map[string]any{"pan": 0.4, "tilt": -0.2, "ttlSec": 2}
	started := time.Now()
	mustDo(t, http.MethodPut, s.a+"/units/"+cameraUID+"/ptz", body, http.StatusOK)
	if state := s.telemetry(t); !state.moving() || len(state.Sessions) != 1 {
		t.Fatalf("движение не началось: %+v", state)
	}
	eventually(t, 3*time.Second, "аренда не остановила движение и не сняла сессию", func() bool {
		state := s.telemetry(t)
		return !state.moving() && len(state.Sessions) == 0
	})
	elapsed := time.Since(started)
	t.Logf("движение остановлено через %s", elapsed.Round(time.Millisecond))
	if elapsed < 1900*time.Millisecond {
		t.Fatalf("аренда кончилась раньше срока: %s", elapsed)
	}
	// Камера свободна и для другого экземпляра.
	mustDo(t, http.MethodPut, s.b+"/units/"+cameraUID+"/ptz", map[string]any{"pan": 0.1, "ttlSec": 1}, http.StatusOK)
	mustDo(t, http.MethodDelete, s.b+"/units/"+cameraUID+"/ptz", nil, http.StatusNoContent)
	if state := s.telemetry(t); state.moving() || len(state.Sessions) != 0 {
		t.Fatalf("после DELETE: %+v", state)
	}
}

type deleteView struct {
	Done   []string `json:"done"`
	Failed []struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	} `json:"failed"`
}

func deleteGroup(t *testing.T, base, key string, units ...unitView) deleteView {
	t.Helper()
	items := make([]map[string]any, 0, len(units))
	for _, unit := range units {
		items = append(items, map[string]any{"id": unit.UID, "version": unit.Version})
	}
	var view deleteView
	if err := json.Unmarshal(mustDo(t, http.MethodPost, base+"/objects/delete", map[string]any{"idempotencyKey": key, "items": items}, http.StatusOK), &view); err != nil {
		t.Fatal(err)
	}
	return view
}

// waitUnit ждёт объект, созданный на A, в чтении другого экземпляра.
func waitUnit(t *testing.T, s stand, base, uid string) unitView {
	t.Helper()
	eventually(t, eventDeadline, "объект "+uid+" не виден", func() bool {
		code, _ := do(t, http.MethodGet, base+"/units/"+uid, nil)
		return code == http.StatusOK
	})
	return s.unit(t, base, uid)
}

// LAST_VOLUME группой: хранилище создано на A, группа удаляется на B (раздел 3.2).
func TestA8LastVolumeGroupOtherInstance(t *testing.T) {
	s := operationStand(t)
	created := mustCreateRow(t, s.a, scenarioName("last-volume"), storageRow("Хранилище A8", "O:"))
	archive, volume := waitUnit(t, s, s.b, created.Units[0].UID), waitUnit(t, s, s.b, created.Units[1].UID)
	mustDo(t, http.MethodGet, s.b+"/units/"+volume.UID, nil, http.StatusOK)

	alone := deleteGroup(t, s.b, scenarioName("last-volume-alone"), volume)
	if len(alone.Done) != 0 || len(alone.Failed) != 1 || alone.Failed[0].Code != "LAST_VOLUME" {
		t.Fatalf("последний том без хранилища: %+v", alone)
	}
	stale := archive
	stale.Version += "x"
	refused := deleteGroup(t, s.b, scenarioName("last-volume-stale"), volume, stale)
	codes := map[string]string{}
	for _, row := range refused.Failed {
		codes[row.ID] = row.Code
	}
	if len(refused.Done) != 0 || codes[volume.UID] != "LAST_VOLUME" || codes[archive.UID] != "VERSION_MISMATCH" {
		t.Fatalf("группа с устаревшим хранилищем: %+v", refused)
	}
	done := deleteGroup(t, s.b, scenarioName("last-volume-group"), volume, archive)
	if len(done.Done) != 2 || len(done.Failed) != 0 {
		t.Fatalf("группа том и хранилище: %+v", done)
	}
	waitNoNamedUnit(t, s, "archive.local", "Хранилище A8")
}

// Хранилище удалено с keepFiles на A — том найден и подключён без форматирования на B (раздел 3.2).
func TestA8KeepFilesAndAttachOtherInstance(t *testing.T) {
	s := operationStand(t)
	const dir = `O:\A8`
	row := storageRow("Хранилище с файлами", "O:")
	row["children"].([]map[string]any)[0]["properties"] = map[string]any{"disk": "O:", "sizeBytes": gib, "mode": "file", "dir": dir, "file": "a8.afs"}
	created := mustCreateRow(t, s.a, scenarioName("keep-files"), row)
	archive := s.unit(t, s.a, created.Units[0].UID)
	mustDo(t, http.MethodGet, s.a+"/units/"+created.Units[1].UID, nil, http.StatusOK)

	find := func() []map[string]any {
		t.Helper()
		var out struct {
			Result struct {
				Items []map[string]any `json:"items"`
			} `json:"result"`
		}
		raw := mustDo(t, http.MethodPost, s.b+"/kinds/archive.local/actions/findVolumes",
			map[string]any{"params": map[string]any{"serverId": scenarioServerUID, "path": dir}}, http.StatusOK)
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		return out.Result.Items
	}
	waitUnit(t, s, s.b, created.Units[1].UID)
	eventually(t, eventDeadline, "подключённый том остался в findVolumes на B", func() bool { return len(find()) == 0 })
	timedRequest(t, http.MethodDelete, s.a+"/units/"+archive.UID+"?keepFiles=true", nil,
		map[string]string{"If-Match": `"` + archive.Version + `"`}, http.StatusNoContent)
	var found map[string]any
	eventually(t, eventDeadline, "оставленный том не найден на B", func() bool {
		if items := find(); len(items) == 1 {
			found = items[0]
		}
		return found != nil
	})
	if found["file"] != "a8.afs" {
		t.Fatalf("найденный том: %v", found)
	}
	attach := storageRow("Хранилище подключено", "O:")
	attach["children"].([]map[string]any)[0]["properties"] = map[string]any{
		"disk": "O:", "sizeBytes": found["sizeBytes"], "mode": "file", "dir": dir, "file": "a8.afs", "attachExisting": true,
	}
	again := mustCreateRow(t, s.b, scenarioName("attach"), attach)
	waitUnit(t, s, s.a, again.Units[1].UID)
	if items := find(); len(items) != 0 {
		t.Fatalf("подключённый том снова в findVolumes: %v", items)
	}
}
