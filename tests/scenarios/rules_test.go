package scenarios

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"
)

// Сценарии A15 (план 3.3, разделы 4.3 и 5): правила на двух экземплярах, протокол записи ADR-031,
// видимость П-33-1, окно m_triggers и права автора. Каркас: сценарий пропускается, пока экземпляр
// не объявил нужную операцию (X19 — запись, X20 — runRule и права автора). Ручка подделки —
// /control/macros (F13): bypassEdit, foreign, autorule, launchWindowMs, журнал запусков.

// a15Pending — пометка шага, тело которого ждёт задачи плана.
func a15Pending(t *testing.T, task string) {
	t.Helper()
	t.Skipf("A15: каркас, ждёт %s (план 3.3, раздел 6.4)", task)
}

// Правило набора one-domain (tests/fakengp/data/one-domain.json) «Охрана входа ночью»: включено,
// в справочнике, с историей из четырёх строк.
const ruleNight = "70000001-0000-4000-8000-000000000000"

// ruleContentFields — поля RuleWrite, как их собирает контракт (../consolem/tests/api-rules.js:12-14).
var ruleContentFields = []string{"name", "enabled", "logOnly", "logOnlySince", "start", "runMode", "operatorMenu",
	"ratePerMinute", "windowSec", "runAt", "repeat", "triggers", "conditions", "steps", "owner", "purpose",
	"serverId", "runAsRoleId", "allowChain"}

// needRuleOps пропускает сценарий, пока экземпляр не объявил все операции ops.
func needRuleOps(t *testing.T, base, task string, ops ...string) {
	t.Helper()
	var ref struct {
		Capabilities struct {
			Operations []string `json:"operations"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/reference", nil, http.StatusOK), &ref); err != nil {
		t.Fatal(err)
	}
	for _, op := range ops {
		if !slices.Contains(ref.Capabilities.Operations, op) {
			a15Pending(t, task+" ("+op+" не объявлен)")
		}
	}
}

type ruleView map[string]any

func (r ruleView) version() string { s, _ := r["version"].(string); return s }
func (r ruleView) id() string      { s, _ := r["id"].(string); return s }

// body возвращает RuleWrite правила с заменами over.
func (r ruleView) body(over map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range ruleContentFields {
		out[k] = r[k]
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

func getRule(t *testing.T, base, id string) (ruleView, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+"/rules/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /rules/%s: %d", id, resp.StatusCode)
	}
	var rule ruleView
	if err := json.NewDecoder(resp.Body).Decode(&rule); err != nil {
		t.Fatal(err)
	}
	return rule, resp.Header.Get("ETag")
}

func listRules(t *testing.T, base string) []ruleView {
	t.Helper()
	var out struct {
		Items []ruleView `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/rules", nil, http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

func startPutRule(t *testing.T, base string, rule ruleView, over map[string]any) <-chan operationResult {
	t.Helper()
	return startRequest(t, http.MethodPut, base+"/rules/"+rule.id(), rule.body(over), map[string]string{"If-Match": `"` + rule.version() + `"`})
}

func putRule(t *testing.T, base string, rule ruleView, over map[string]any, want int) operationResult {
	t.Helper()
	select {
	case got := <-startPutRule(t, base, rule, over):
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.code != want {
			t.Fatalf("PUT /rules/%s: %d, want %d: %s", rule.id(), got.code, want, got.body)
		}
		return got
	case <-time.After(15 * time.Second):
		t.Fatalf("PUT /rules/%s не завершился за 15 с", rule.id())
	}
	return operationResult{}
}

func decodeRule(t *testing.T, raw []byte) ruleView {
	t.Helper()
	var rule ruleView
	if err := json.Unmarshal(raw, &rule); err != nil {
		t.Fatalf("Rule: %v; %s", err, raw)
	}
	return rule
}

// macrosControl вызывает ручку макросов подделки (F13).
func (s stand) macrosControl(t *testing.T, body map[string]any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/macros", body, http.StatusNoContent)
}

type fakeMacros struct {
	Macros   []map[string]any `json:"macros"`
	Launches []struct {
		GUID string `json:"guid"`
	} `json:"launches"`
}

func (s stand) macros(t *testing.T) fakeMacros {
	t.Helper()
	var out fakeMacros
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/macros", nil, http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func (m fakeMacros) byGUID(guid string) map[string]any {
	for _, macro := range m.Macros {
		if macro["guid"] == guid {
			return macro
		}
	}
	return nil
}

// ruleChanged ждёт новую версию правила в потоке. entity.created тоже годится: сброс подделки
// очищает SharedKV, и опрос экземпляра, который не застал засев до PUT, видит правило впервые
// уже с новой версией (internal/rules/poll.go).
func ruleChanged(id, version string) func(message) bool {
	return func(m message) bool {
		return (m.Type() == "entity.changed" || m.Type() == "entity.created") && m.Data["kind"] == "rule" && (m.Data["id"] == id || m.Data["entityId"] == id) &&
			(version == "" || m.Data["version"] == version)
	}
}

// PUT на A, GET на B — новая версия, entity.changed {kind: rule} в обоих потоках не позже 3 с (ADR-031, ADR-024).
func TestRulePutReachesBothInstances(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "getRule", "putRule")
	streamA, _ := openStream(t, "A", s.a, "", "")
	streamB, _ := openStream(t, "B", s.b, "", "")
	r0, _ := getRule(t, s.a, ruleNight)
	r1 := decodeRule(t, putRule(t, s.a, r0, map[string]any{"name": "A15: оба экземпляра"}, http.StatusOK).body)
	if r1.version() == r0.version() {
		t.Fatalf("версия не изменилась: %s", r1.version())
	}
	rb, etag := getRule(t, s.b, ruleNight)
	if rb.version() != r1.version() || etag != `"`+r1.version()+`"` || rb["name"] != "A15: оба экземпляра" {
		t.Fatalf("B: версия %s, ETag %s, имя %v; want %s", rb.version(), etag, rb["name"], r1.version())
	}
	deadline := time.Now().Add(3 * time.Second)
	streamA.waitFor(t, deadline, "entity.changed rule на A", ruleChanged(ruleNight, r1.version()))
	streamB.waitFor(t, deadline, "entity.changed rule на B", ruleChanged(ruleNight, r1.version()))
}

// Два PUT с одной версией на A и B одновременно — один 200, второй 412 (или 409 BUSY при захвате).
func TestRuleConcurrentPutOneWins(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "getRule", "putRule")
	r0, _ := getRule(t, s.a, ruleNight)
	first := startPutRule(t, s.a, r0, map[string]any{"name": "A15: A"})
	second := startPutRule(t, s.b, r0, map[string]any{"name": "A15: B"})
	codes := []int{}
	for _, ch := range []<-chan operationResult{first, second} {
		r := <-ch
		if r.err != nil {
			t.Fatal(r.err)
		}
		codes = append(codes, r.code)
	}
	slices.Sort(codes)
	if codes[0] != http.StatusOK || (codes[1] != http.StatusPreconditionFailed && codes[1] != http.StatusConflict) {
		t.Fatalf("ожидались 200 и 412 (или 409 BUSY): %v", codes)
	}
}

// Правка макроса ручкой подделки мимо бакенда — версия растёт, статус refused; PUT со старой версией — 412
// (хэш макроса, П-33-4, В-147).
func TestRuleBypassEditBumpsVersion(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "getRule", "putRule")
	r0, _ := getRule(t, s.a, ruleNight)
	macro := s.macros(t).byGUID(ruleNight)
	if macro == nil {
		t.Fatal("в подделке нет макроса правила набора: сброс правил (X22) не сработал")
	}
	macro["name"] = "A15: правка мимо бакенда"
	s.macrosControl(t, map[string]any{"bypassEdit": map[string]any{"guid": ruleNight, "macro": macro}})
	var r1 ruleView
	eventually(t, 5*time.Second, "версия правила после правки мимо бакенда", func() bool {
		r1, _ = getRule(t, s.b, ruleNight)
		return r1.version() != r0.version()
	})
	status, _ := r1["status"].(map[string]any)
	if status["state"] != "refused" {
		t.Fatalf("статус после правки мимо бакенда: %v", r1["status"])
	}
	putRule(t, s.a, r0, map[string]any{"name": "A15: со старой версией"}, http.StatusPreconditionFailed)
}

// Чужой макрос и автоправило записи не видны в GET /rules; deleteObjects с их guid — NOT_FOUND (П-33-1).
func TestRuleForeignMacrosHidden(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "listRules")
	foreign := "10000000-0000-4000-8000-0000000000a5"
	s.macrosControl(t, map[string]any{
		"foreign": map[string]any{"guid": foreign, "name": "A15: чужой", "mode": map[string]any{"enabled": true, "common": map[string]any{}}},
	})
	for _, r := range listRules(t, s.a) {
		if r.id() == foreign {
			t.Fatal("чужой макрос виден в GET /rules")
		}
	}
	a15Pending(t, "X19: автоправило записи (cameraRef — VideoAP камеры набора) и deleteObjects с guid чужого макроса")
}

// ChangeMacros с ключами шагов, которых нет в новом макросе: после PUT старых шагов в макросе нет (надгробия).
func TestRulePutDropsOldStepKeys(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "getRule", "putRule")
	r0, _ := getRule(t, s.a, ruleNight)
	before, _ := json.Marshal(s.macros(t).byGUID(ruleNight)["rules"])
	steps := []any{map[string]any{"control": "wait", "sec": 5}}
	steps = append(steps, r0["steps"].([]any)...)
	r1 := decodeRule(t, putRule(t, s.a, r0, map[string]any{"steps": steps}, http.StatusOK).body)
	grown, _ := json.Marshal(s.macros(t).byGUID(ruleNight)["rules"])
	if string(grown) == string(before) {
		t.Fatal("PUT с wait не изменил rules макроса")
	}
	putRule(t, s.a, r1, map[string]any{"steps": r0["steps"]}, http.StatusOK)
	after, _ := json.Marshal(s.macros(t).byGUID(ruleNight)["rules"])
	if string(after) != string(before) {
		t.Fatalf("rules макроса после возврата шагов:\n%s\nдо правки:\n%s — надгробия не убрали шаг wait", after, before)
	}
}

// Экземпляр остановлен между ChangeMacros и Commit — захват истекает, следующий читатель поднимает n.
func TestRuleLeaseExpiresAfterStoppedWriter(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "putRule")
	a15Pending(t, "X19: остановка экземпляра между ChangeMacros и Commit (короткий срок захвата флагом, как A13)")
}

// runRule сразу после createRule — 201 или 503, не 500 (окно m_triggers).
func TestRuleRunRightAfterCreate(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X20", "createRule", "runRule")
	// Окно m_triggers подделки — как на стенде (П-С-116: 26–29 мс), с запасом.
	s.macrosControl(t, map[string]any{"launchWindowMs": 40})
	r0, _ := getRule(t, s.a, ruleNight)
	body := r0.body(map[string]any{"name": "A15: запуск сразу после создания", "start": "manual", "runMode": "manual", "triggers": []any{}})
	made := decodeRule(t, mustDo(t, http.MethodPost, s.a+"/rules", body, http.StatusCreated))
	code, out := do(t, http.MethodPost, s.a+"/rules/"+made.id()+"/run", map[string]any{"idempotencyKey": "a15-run-after-create"})
	if code != http.StatusCreated && code != http.StatusServiceUnavailable {
		t.Fatalf("runRule сразу после createRule: %d, ожидали 201 или 503: %s", code, out)
	}
	if code == http.StatusCreated {
		var fire map[string]any
		if err := json.Unmarshal(out, &fire); err != nil || fire["by"] != "manual" || fire["result"] != "waiting" {
			t.Fatalf("RuleFire: %s", out)
		}
	}
}

// Автор без права на камеру цели — 403, в NGP макроса нет.
func TestRuleAuthorWithoutRight403(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X20", "createRule")
	a15Pending(t, "X20: actAs роли без права на камеру цели (fixturePatch access), createRule — 403 PERMISSION_DENIED с params.target")
}

// Перезапуск обоих экземпляров — правила, история и порядок те же (ADR-007).
func TestRulesSurviveRestart(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "X19", "listRules", "listRuleVersions")
	a15Pending(t, "X19: перезапуск экземпляров (как сценарии ПЗ: make run2 с перезапуском)")
}
