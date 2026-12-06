package scenarios

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

// Сценарии A11 (план 3.1, разделы 4.3 и 5): поиск устройств на двух экземплярах, переименование
// домена, уровень журнала и опрос адресов сервера. Подделка: run2.sh, сторож поиска 100 мс,
// уход читателя 50 мс; бакенд в тестовом режиме ждёт INTERRUPTED 250 мс и не дольше 4 с.

const (
	discoveryNode1 = "20000001-0000-4000-8000-000000000000"
	discoveryNode2 = "20000004-0000-4000-8000-000000000000"
	// 20000005 и 20000028 в one-domain без grpc_endpoints: их ход бакенд не читает (503 X10), сторож подделки
	// прерывает поиск — для сценария на трёх узлах берём 20000006.
	discoveryNode3 = "20000006-0000-4000-8000-000000000000"
)

// Адреса NativeBL серверов набора (C/api/fixtures/one-domain.json, properties.ip и port): бакенд их не
// отдаёт, а probe подделки узнаёт сервер по адресу (как api-domains.js:211).
var discoveryNodeAddr = map[string]string{
	discoveryNode1: "10.20.1.10", discoveryNode2: "10.20.1.11",
}

type discoveryCandidateView struct {
	ID       string `json:"id"`
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	ServerID string `json:"serverId"`
}

type discoveryView struct {
	State      string                   `json:"state"`
	Progress   int                      `json:"progress"`
	Candidates []discoveryCandidateView `json:"candidates"`
	Total      int                      `json:"total"`
}

type discoveryNodeControl struct {
	State   string `json:"state"`
	Devices int    `json:"devices"`
	Readers int    `json:"readers"`
}

// discoveryNetwork — сеть набора: по perVendor устройств у каждого вендора на каждом узле.
// Подделка заводит один инструмент поиска на вендора, инструменты кончаются по очереди через toolMs.
func discoveryNetwork(nodes []string, vendors, perVendor int) []map[string]any {
	rows := []map[string]any{}
	for n, node := range nodes {
		for v := 0; v < vendors; v++ {
			for d := 0; d < perVendor; d++ {
				rows = append(rows, map[string]any{
					"domainIds": []string{scenarioDomainUID}, "serverIds": []string{node},
					"ip": fmt.Sprintf("192.0.%d.%d", 100+n, v*50+d+1), "port": 80,
					"mac": fmt.Sprintf("02:A1:%02X:%02X:%02X:01", n, v, d),
					"vendor": fmt.Sprintf("Vendor%d", v), "model": "Model", "support": "ok",
				})
			}
		}
	}
	return rows
}

// discoveryStand сбрасывает стенд с сетью и задаёт длительность инструмента подделки; после теста —
// прежние настройки поиска и сброс.
func discoveryStand(t *testing.T, network []map[string]any, toolMs int) stand {
	t.Helper()
	s := standFromEnv(t)
	s.resetFixture(t, map[string]any{"network": network})
	s.discoveryControl(t, map[string]any{"toolMs": toolMs})
	t.Cleanup(func() {
		s.discoveryControl(t, map[string]any{"toolMs": 1000})
		for _, node := range []string{discoveryNode1, discoveryNode2, discoveryNode3} {
			s.discoveryControl(t, map[string]any{"otherReader": map[string]any{"node": node, "on": false}})
		}
		s.reset(t)
	})
	return s
}

func (s stand) discoveryControl(t *testing.T, body map[string]any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/discovery", body, http.StatusNoContent)
}

func (s stand) discoveryNodes(t *testing.T) map[string]discoveryNodeControl {
	t.Helper()
	var state struct {
		Nodes map[string]discoveryNodeControl `json:"nodes"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/discovery", nil, http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	return state.Nodes
}

func discoveryURL(base string) string { return base + "/units/" + scenarioDomainUID + "/discovery" }

func timedDo(t *testing.T, method, url string, body any) (int, []byte, time.Duration) {
	t.Helper()
	started := time.Now()
	code, raw := do(t, method, url, body)
	return code, raw, time.Since(started)
}

func decodeDiscovery(t *testing.T, raw []byte) discoveryView {
	t.Helper()
	var view discoveryView
	if err := json.Unmarshal(raw, &view); err != nil {
		t.Fatalf("документ поиска: %v: %s", err, raw)
	}
	return view
}

func getDiscovery(t *testing.T, base string) discoveryView {
	t.Helper()
	return decodeDiscovery(t, mustDo(t, http.MethodGet, discoveryURL(base), nil, http.StatusOK))
}

func startDiscovery(t *testing.T, base string, body any) (discoveryView, time.Duration) {
	t.Helper()
	code, raw, elapsed := timedDo(t, http.MethodPost, discoveryURL(base), body)
	if code != http.StatusAccepted {
		t.Fatalf("POST discovery на %s: %d %s", base, code, raw)
	}
	return decodeDiscovery(t, raw), elapsed
}

func waitDiscovery(t *testing.T, base, what string, timeout time.Duration, match func(discoveryView) bool) discoveryView {
	t.Helper()
	var last discoveryView
	deadline := time.Now().Add(timeout)
	for {
		last = getDiscovery(t, base)
		if match(last) {
			return last
		}
		if time.Now().After(deadline) {
			_, nodes := do(t, http.MethodGet, standFromEnv(t).control+"/control/discovery", nil)
			_, rawA := do(t, http.MethodGet, discoveryURL(standFromEnv(t).a)+"?limit=1", nil)
			t.Fatalf("%s: за %s нет; последний документ: state %s, progress %d, total %d\nузлы подделки: %s\nна A: %s", what, timeout, last.State, last.Progress, last.Total, nodes, rawA)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func candidateIDs(view discoveryView) []string {
	ids := make([]string, 0, len(view.Candidates))
	for _, candidate := range view.Candidates {
		ids = append(ids, candidate.ID)
	}
	return ids
}

func discoveryEvent(typ string) func(message) bool {
	return func(m message) bool { return m.Type() == typ && m.Data["entityId"] == scenarioDomainUID }
}

// Поиск, запущенный на A, виден на B тем же документом; ход каждого узла читает один экземпляр.
// Замер: POST (202) по трём узлам и путь от находки в NGP до discovery.progress в потоке B.
func TestA11DiscoverySharedAcrossInstances(t *testing.T) {
	nodes := []string{discoveryNode1, discoveryNode2, discoveryNode3}
	s := discoveryStand(t, discoveryNetwork(nodes, 2, 2), 1500)
	streamB, _ := openStream(t, "B", s.b, "", "")

	started, elapsed := startDiscovery(t, s.a, map[string]any{})
	checkScenarioLatency(t, "POST /units/{домен}/discovery (202), 3 узла", elapsed, 500*time.Millisecond)
	if started.State != "searching" {
		t.Fatalf("ответ POST: state %q, want searching", started.State)
	}
	if onB := getDiscovery(t, s.b); onB.State != "searching" {
		t.Fatalf("GET на B во время поиска: state %q, want searching", onB.State)
	}

	var foundAt time.Time
	eventually(t, 10*time.Second, "первая находка в поддельном NGP", func() bool {
		for node, state := range s.discoveryNodes(t) {
			if state.Readers > 1 {
				t.Fatalf("ход узла %s читают %d потоков, want не больше одного (аренда ADR-029)", node, state.Readers)
			}
			if state.Devices > 0 {
				foundAt = time.Now()
				return true
			}
		}
		return false
	})
	streamB.waitFor(t, foundAt.Add(3*time.Second+time.Second), "discovery.progress на B", discoveryEvent("discovery.progress"))
	checkScenarioLatency(t, "находка в NGP → discovery.progress на B", time.Since(foundAt), 3*time.Second)

	done := waitDiscovery(t, s.b, "итог поиска на B", 20*time.Second, func(v discoveryView) bool { return v.State == "done" })
	onA := getDiscovery(t, s.a)
	if done.Total != 12 || !slices.Equal(candidateIDs(done), candidateIDs(onA)) {
		t.Fatalf("итог: на B %d находок %v, на A %v; want 12 одинаковых", done.Total, candidateIDs(done), candidateIDs(onA))
	}
	for node, state := range s.discoveryNodes(t) {
		if state.Readers > 1 {
			t.Fatalf("после поиска ход узла %s читают %d потоков", node, state.Readers)
		}
	}
	streamB.waitFor(t, time.Now().Add(3*time.Second), "discovery.finished на B", discoveryEvent("discovery.finished"))
}

// DELETE на B останавливает поиск, запущенный на A: ответ после INTERRUPTED, stopped, находки целы.
// Новый поиск — список заново, без повторов.
func TestA11DiscoveryStopOnOtherInstance(t *testing.T) {
	s := discoveryStand(t, discoveryNetwork([]string{discoveryNode1}, 3, 2), 2000)
	startDiscovery(t, s.a, map[string]any{"serverId": discoveryNode1})
	before := waitDiscovery(t, s.b, "первые находки на B", 10*time.Second, func(v discoveryView) bool { return len(v.Candidates) > 0 })

	code, raw, elapsed := timedDo(t, http.MethodDelete, discoveryURL(s.b), nil)
	if code != http.StatusOK {
		t.Fatalf("DELETE на B: %d %s", code, raw)
	}
	checkScenarioLatency(t, "DELETE /units/{домен}/discovery", elapsed, 5*time.Second)
	stopped := decodeDiscovery(t, raw)
	if stopped.State != "stopped" || len(stopped.Candidates) < len(before.Candidates) || len(stopped.Candidates) == 6 {
		t.Fatalf("ответ DELETE: state %q, находок %d (до остановки %d, всего в сети 6)", stopped.State, len(stopped.Candidates), len(before.Candidates))
	}
	if state := s.discoveryNodes(t)[discoveryNode1].State; state != "INTERRUPTED" {
		t.Fatalf("узел после DELETE: %s, want INTERRUPTED", state)
	}
	if onA := getDiscovery(t, s.a); onA.State != "stopped" || !slices.Equal(candidateIDs(onA), candidateIDs(stopped)) {
		t.Fatalf("на A после DELETE: state %q, находки %v; want stopped и %v", onA.State, candidateIDs(onA), candidateIDs(stopped))
	}

	s.discoveryControl(t, map[string]any{"toolMs": 100})
	startDiscovery(t, s.a, map[string]any{"serverId": discoveryNode1})
	again := waitDiscovery(t, s.b, "второй поиск", 10*time.Second, func(v discoveryView) bool { return v.State == "done" })
	ids := candidateIDs(again)
	unique := slices.Clone(ids)
	slices.Sort(unique)
	if len(slices.Compact(unique)) != 6 || len(ids) != 6 {
		t.Fatalf("второй поиск: %d находок %v, want 6 без повторов", len(ids), ids)
	}
}

// Ход узла держит другой читатель (клиент AxxonNext): сторож NGP не срабатывает, DELETE за ≤5 с
// отвечает 409 BUSY с reason otherClient (П-31-1).
func TestA11DiscoveryStopOtherClient(t *testing.T) {
	s := discoveryStand(t, discoveryNetwork([]string{discoveryNode1}, 2, 1), 20000)
	s.discoveryControl(t, map[string]any{"otherReader": map[string]any{"node": discoveryNode1, "on": true}})
	startDiscovery(t, s.a, map[string]any{"serverId": discoveryNode1})
	code, raw, elapsed := timedDo(t, http.MethodDelete, discoveryURL(s.a), nil)
	checkScenarioLatency(t, "DELETE при чужом читателе", elapsed, 5*time.Second)
	if code != http.StatusConflict {
		t.Fatalf("DELETE при чужом читателе: %d %s, want 409", code, raw)
	}
	problem := problemOf(t, raw)
	var body struct {
		Params map[string]any `json:"params"`
	}
	_ = json.Unmarshal(raw, &body)
	if problem.Code != "BUSY" || body.Params["reason"] != "otherClient" {
		t.Fatalf("тело 409: %s, want BUSY и params.reason otherClient", raw)
	}
}

// Владелец аренды (B) остановлен посреди поиска: A забирает аренду, документ stopped с находками,
// discovery.finished в потоке A — один раз.
func TestA11DiscoveryHolderLost(t *testing.T) {
	s := discoveryStand(t, discoveryNetwork([]string{discoveryNode1}, 3, 2), 3000)
	if s.alternator == "" {
		t.Skip("нужен SCENARIO_ALTERNATOR: остановка B")
	}
	t.Cleanup(func() { s.startB(t) })
	streamA, _ := openStream(t, "A", s.a, "", "")
	startDiscovery(t, s.b, map[string]any{"serverId": discoveryNode1})
	before := waitDiscovery(t, s.a, "первые находки на A", 10*time.Second, func(v discoveryView) bool { return len(v.Candidates) > 0 })
	s.stopB(t)
	lost := time.Now()
	final := waitDiscovery(t, s.a, "A закрывает поиск пропавшего владельца", 30*time.Second, func(v discoveryView) bool { return v.State != "searching" })
	t.Logf("поиск закрыт через %s после остановки B: %s, находок %d", time.Since(lost).Round(time.Millisecond), final.State, len(final.Candidates))
	if final.State != "stopped" || len(final.Candidates) < len(before.Candidates) {
		t.Fatalf("после пропажи владельца: state %q, находок %d (было %d); want stopped с находками", final.State, len(final.Candidates), len(before.Candidates))
	}
	streamA.waitFor(t, time.Now().Add(3*time.Second), "discovery.finished на A", discoveryEvent("discovery.finished"))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case m, ok := <-streamA.messages:
			if ok && discoveryEvent("discovery.finished")(m) {
				t.Fatalf("второй discovery.finished в потоке A: %s", m)
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Камера из находки, добавленная на A: на B находки больше нет, у камеры MAC находки.
func TestA11CandidateTakenAcrossInstances(t *testing.T) {
	s := discoveryStand(t, discoveryNetwork([]string{discoveryNode1}, 1, 2), 100)
	startDiscovery(t, s.a, map[string]any{"serverId": discoveryNode1})
	done := waitDiscovery(t, s.a, "итог поиска", 10*time.Second, func(v discoveryView) bool { return v.State == "done" })
	if len(done.Candidates) != 2 {
		t.Fatalf("находок %d, want 2", len(done.Candidates))
	}
	candidate := done.Candidates[0]
	row := cameraRow(scenarioName("Камера из поиска"), "990311")
	row["candidateId"] = candidate.ID
	properties := row["properties"].(map[string]any)
	properties["ip"], properties["mac"] = candidate.IP, candidate.MAC
	created := mustCreateRow(t, s.a, scenarioName("discovery-take"), row)
	onB := waitDiscovery(t, s.b, "находка ушла на B", 5*time.Second, func(v discoveryView) bool {
		return !slices.Contains(candidateIDs(v), candidate.ID)
	})
	if len(onB.Candidates) != 1 {
		t.Fatalf("на B осталось %d находок, want 1", len(onB.Candidates))
	}
	camera := s.unit(t, s.b, created.Units[0].UID)
	if !strings.EqualFold(fmt.Sprint(camera.Properties["mac"]), candidate.MAC) {
		t.Fatalf("MAC камеры на B: %v, want %s", camera.Properties["mac"], candidate.MAC)
	}
}

// Замер раздела 5: страница 100 находок и GET /licenses.
func TestA11DiscoveryPageAndLicensesLatency(t *testing.T) {
	s := discoveryStand(t, discoveryNetwork([]string{discoveryNode1}, 2, 50), 100)
	startDiscovery(t, s.a, map[string]any{"serverId": discoveryNode1})
	waitDiscovery(t, s.a, "итог 100 находок", 10*time.Second, func(v discoveryView) bool { return v.State == "done" && v.Total == 100 })
	page := worstGet(t, discoveryURL(s.b)+"?limit=100", func(raw []byte) {
		if view := decodeDiscovery(t, raw); len(view.Candidates) != 100 {
			t.Fatalf("страница: %d находок, want 100", len(view.Candidates))
		}
	})
	checkScenarioLatency(t, "GET /units/{домен}/discovery, 100 находок", page, 200*time.Millisecond)
	licenses := worstGet(t, s.b+"/licenses", func([]byte) {})
	checkScenarioLatency(t, "GET /licenses", licenses, 500*time.Millisecond)
}

// Переименование домена на A видно на B и после перезапуска B; пустое и длинное имя — 422.
func TestA11DomainRename(t *testing.T) {
	s := operationStand(t)
	before := s.unit(t, s.a, scenarioDomainUID)
	name := scenarioName("Домен A11")
	result := patchUnit(t, s.a, scenarioDomainUID, before.Version, map[string]any{"name": "  " + name + "  "}, http.StatusOK)
	checkScenarioLatency(t, "PATCH имени домена", result.duration, 500*time.Millisecond)
	eventually(t, 5*time.Second, "имя домена на B", func() bool { return s.unitName(t, s.b, scenarioDomainUID) == name })
	// ПП-3: первое имя после сброса B мог взять пересборкой по переподключению подписки; второе приходит
	// только точечным перечитыванием по событию DOMAIN/COMMON.CFG.
	renamed := s.unit(t, s.a, scenarioDomainUID)
	second := scenarioName("Домен A11, второе имя")
	patchUnit(t, s.a, scenarioDomainUID, renamed.Version, map[string]any{"name": second}, http.StatusOK)
	eventually(t, 5*time.Second, "второе имя домена на B", func() bool { return s.unitName(t, s.b, scenarioDomainUID) == second })
	name = second
	current := s.unit(t, s.a, scenarioDomainUID)
	for _, bad := range []string{"   ", strings.Repeat("д", 101)} {
		rejected := patchUnit(t, s.a, scenarioDomainUID, current.Version, map[string]any{"name": bad}, http.StatusUnprocessableEntity)
		if problemOf(t, rejected.body).Field != "/name" {
			t.Fatalf("отказ имени %q: %s, want field /name", bad, rejected.body)
		}
	}
	if s.alternator == "" {
		t.Log("без SCENARIO_ALTERNATOR перезапуск B не проверен")
		return
	}
	s.stopB(t)
	s.startB(t)
	eventually(t, 15*time.Second, "имя домена на B после перезапуска", func() bool {
		code, raw := do(t, http.MethodGet, s.b+"/units/"+scenarioDomainUID, nil)
		var unit unitView
		return code == http.StatusOK && json.Unmarshal(raw, &unit) == nil && unit.Name == name
	})
}

// setLogLevel на A: logLevel на B, версия сервера новая. Замер — команда с контрольным чтением.
func TestA11SetLogLevel(t *testing.T) {
	s := operationStand(t)
	before := s.unit(t, s.b, discoveryNode1)
	level := "DEBUG"
	if before.Properties["logLevel"] == level {
		level = "TRACE"
	}
	code, raw, elapsed := timedDo(t, http.MethodPost, s.a+"/units/"+discoveryNode1+"/actions/setLogLevel", map[string]any{"params": map[string]any{"level": level}})
	if code != http.StatusOK {
		t.Fatalf("setLogLevel: %d %s", code, raw)
	}
	checkScenarioLatency(t, "setLogLevel с контрольным чтением", elapsed, 2*time.Second)
	eventually(t, 5*time.Second, "logLevel на B", func() bool {
		after := s.unit(t, s.b, discoveryNode1)
		return after.Properties["logLevel"] == level && after.Version != before.Version
	})
}

// probe 40 адресов: 2 сервера домена и 38 молчащих (TEST-NET-3 подделки ждёт срока вызова).
// Предел 1,5 с на адрес и 64 параллельных опроса укладывают ответ в 3 с.
func TestA11ProbeLatency(t *testing.T) {
	s := operationStand(t)
	targets := []map[string]any{}
	for _, uid := range []string{discoveryNode1, discoveryNode2} {
		targets = append(targets, map[string]any{"ip": discoveryNodeAddr[uid], "port": 20111})
	}
	for i := 1; i <= 38; i++ {
		targets = append(targets, map[string]any{"ip": fmt.Sprintf("203.0.113.%d", i), "port": 20111})
	}
	code, raw, elapsed := timedDo(t, http.MethodPost, s.a+"/units/"+discoveryNode1+"/actions/probe", map[string]any{"params": map[string]any{"targets": targets}})
	if code != http.StatusOK {
		t.Fatalf("probe: %d %s", code, raw)
	}
	checkScenarioLatency(t, "probe 40 адресов, 38 молчат", elapsed, 3*time.Second)
	var body struct {
		Result struct {
			Items []struct {
				Status   string  `json:"status"`
				ServerID *string `json:"serverId"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || len(body.Result.Items) != 40 {
		t.Fatalf("ответ probe: %v: %s", err, raw)
	}
	for i, item := range body.Result.Items {
		want := "dead"
		if i < 2 {
			want = "in-domain"
		}
		if item.Status != want {
			t.Fatalf("адрес %d: %s, want %s: %s", i, item.Status, want, raw)
		}
	}
}
