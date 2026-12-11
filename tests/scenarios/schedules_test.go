package scenarios

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Сценарии T-13 и T-14 плана 3.4 (раздел 4.3): исполнитель расписаний на двух экземплярах
// make run2 и затвор правил в поддельном NGP. Сроки исполнителя короткие: их задаёт run2
// (CONFIGURATOR_TEST_SCHED_*); сценарий читает те же переменные с теми же значениями по умолчанию.

// modeService — встроенный режим «Обслуживание» набора one-domain: off.all выключает все правила.
const modeService = "f0000001-0003-4000-8000-000000000000"

func schedTiming(key string, def time.Duration) time.Duration {
	if raw := os.Getenv(key); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil {
			return d
		}
	}
	return def
}

var (
	schedLease     = schedTiming("CONFIGURATOR_TEST_SCHED_LEASE", 4*time.Second)
	schedSkew      = schedTiming("CONFIGURATOR_TEST_SCHED_SKEW", time.Second)
	schedHold      = schedTiming("CONFIGURATOR_TEST_SCHED_HOLD", 10*time.Second)
	schedReconcile = schedTiming("CONFIGURATOR_TEST_SCHED_RECONCILE", 5*time.Second)
)

// schedLeader — запись configurator/sched/leader (internal/schedexec/types.go, LeaderRecord).
type schedLeader struct {
	Owner  string `json:"owner"`
	Gen    uint64 `json:"gen"`
	Intent *struct {
		Gen uint64    `json:"gen"`
		At  time.Time `json:"at"`
	} `json:"intent"`
	AppliedAt time.Time `json:"appliedAt"`
}

func (s stand) schedLeader(t *testing.T) (schedLeader, bool) {
	t.Helper()
	var out struct {
		Items []struct {
			Key   string `json:"key"`
			Value []byte `json:"value"`
		} `json:"items"`
	}
	raw := mustDo(t, http.MethodGet, s.control+"/control/kv?prefix="+url.QueryEscape("configurator"), nil, http.StatusOK)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, item := range out.Items {
		// Ключ подделки — «k.» и экранированное имя (tests/fakengp/sharedkv.go).
		if key, err := url.PathUnescape(strings.TrimPrefix(item.Key, "k.")); err == nil && key == "sched/leader" {
			var rec schedLeader
			if err := json.Unmarshal(item.Value, &rec); err != nil {
				t.Fatalf("запись ведущего: %v; %s", err, item.Value)
			}
			return rec, true
		}
	}
	return schedLeader{}, false
}

// zones — снимок временных зон подделки (GET /control/timezones) с листьями по id: порядок
// листьев в зоне зависит от истории правок, а не от содержания (удалённый и добавленный лист — в конце).
func (s stand) zones(t *testing.T) string {
	t.Helper()
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/timezones", nil, http.StatusOK), &out); err != nil {
		t.Fatal(err)
	}
	for _, zone := range out.Items {
		if leaves, ok := zone["intervals"].([]any); ok {
			sort.Slice(leaves, func(i, j int) bool {
				return fmt.Sprint(leaves[i].(map[string]any)["id"]) < fmt.Sprint(leaves[j].(map[string]any)["id"])
			})
		}
	}
	raw, err := json.Marshal(out.Items)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (s stand) holdTimeZones(t *testing.T, on bool) {
	t.Helper()
	body := map[string]any{"on": on}
	if on {
		body["method"] = "ChangeTimeZones"
	}
	mustDo(t, http.MethodPost, s.control+"/control/hold-change", body, http.StatusNoContent)
}

var ssPID = regexp.MustCompile(`pid=(\d+)`)

// pidBySS возвращает процесс единственного сокета, который выбирает фильтр ss.
func pidBySS(t *testing.T, args ...string) int {
	t.Helper()
	out, err := exec.Command("ss", append([]string{"-Hnp"}, args...)...).Output()
	if err != nil {
		t.Fatalf("ss %v: %v", args, err)
	}
	pids := map[string]bool{}
	for _, m := range ssPID.FindAllStringSubmatch(string(out), -1) {
		pids[m[1]] = true
	}
	if len(pids) != 1 {
		t.Fatalf("ss %v: процессы %v, ждали один; вывод %q", args, pids, out)
	}
	for raw := range pids {
		pid, _ := strconv.Atoi(raw)
		return pid
	}
	return 0
}

func listenerPID(t *testing.T, base string) int {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	return pidBySS(t, "-lt", "sport", "=", ":"+u.Port())
}

// T-13: ведущий записал намерение и завис в ChangeTimeZones (пауза процесса). Второй экземпляр
// перехватывает аренду после deadline + S, держит запись до intent.at + Q, затем сверяет зоны.
// Поздняя запись старого ведущего портит зоны — следующая сверка за R их исправляет (К-50).
// Поведение затвора за горизонтом без экземпляров (В-154) проверяют модульные тесты
// internal/schedule (TestTailOpenClosed): на подделке горизонт N = 7 суток не дождаться.
func TestT13LeaderPauseTakeoverHoldLateWrite(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "T1", "setModeCurrent")
	t.Cleanup(func() { s.reset(t) })

	var rec schedLeader
	eventually(t, 15*time.Second, "исполнитель не применил набор после сброса", func() bool {
		var ok bool
		rec, ok = s.schedLeader(t)
		return ok && rec.Intent == nil && !rec.AppliedAt.IsZero()
	})
	initial := s.zones(t)
	appliedBefore := rec.AppliedAt

	s.holdTimeZones(t, true)
	t.Cleanup(func() { s.holdTimeZones(t, false) })
	// Запрос может прийти на ведущего, который будет остановлен: ответ не ждём.
	_ = startRequest(t, http.MethodPost, s.a+"/modes/current", map[string]any{"modeId": modeService}, nil)

	var hold struct {
		Waiting bool   `json:"waiting"`
		Peer    string `json:"peer"`
	}
	eventually(t, 10*time.Second, "ведущий не дошёл до ChangeTimeZones", func() bool {
		if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/hold-change", nil, http.StatusOK), &hold); err != nil {
			t.Fatal(err)
		}
		return hold.Waiting
	})
	pid := pidBySS(t, "-t", "src", hold.Peer)
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatalf("SIGSTOP %d: %v", pid, err)
	}
	stopped := true
	resume := func() {
		if stopped {
			_ = syscall.Kill(pid, syscall.SIGCONT)
			stopped = false
		}
	}
	t.Cleanup(resume)
	live := s.a
	if listenerPID(t, s.a) == pid {
		live = s.b
	}
	t.Logf("ведущий остановлен: PID %d; живой экземпляр %s", pid, live)

	rec, _ = s.schedLeader(t)
	if rec.Intent == nil || rec.Intent.Gen != rec.Gen {
		t.Fatalf("запись ведущего без своего намерения: %+v", rec)
	}
	oldOwner, oldGen, intentAt := rec.Owner, rec.Gen, rec.Intent.At

	// Вход возвращается к исходному: желаемые зоны снова равны initial, а поздняя запись — нет.
	mustDo(t, http.MethodPost, live+"/modes/current", map[string]any{"modeId": nil}, http.StatusOK)

	eventually(t, schedLease+schedSkew+5*time.Second, fmt.Sprintf("перехват не случился за L + S (стенд без коротких CONFIGURATOR_TEST_SCHED_*?): %+v", rec), func() bool {
		rec, _ = s.schedLeader(t)
		return rec.Owner != oldOwner
	})
	if rec.Gen != oldGen+1 {
		t.Fatalf("поколение после перехвата %d, want %d", rec.Gen, oldGen+1)
	}
	t.Logf("перехват: %s → %s через %s после намерения", oldOwner, rec.Owner, time.Since(intentAt).Round(time.Millisecond))

	// Удержание Q: новый ведущий не пишет своё намерение и не двигает appliedAt.
	for time.Now().Before(intentAt.Add(schedHold - 500*time.Millisecond)) {
		rec, _ = s.schedLeader(t)
		if rec.Intent == nil || rec.Intent.Gen != oldGen || !rec.AppliedAt.Equal(appliedBefore) {
			t.Fatalf("запись до intent.at + Q (%s): %+v", intentAt.Add(schedHold).Format(time.RFC3339Nano), rec)
		}
		time.Sleep(200 * time.Millisecond)
	}
	eventually(t, 5*time.Second+schedReconcile, "после Q новый ведущий не сверил зоны", func() bool {
		rec, _ = s.schedLeader(t)
		return rec.Intent == nil && rec.AppliedAt.After(appliedBefore)
	})
	if got := s.zones(t); got != initial {
		t.Fatalf("зоны после сверки нового ведущего не равны исходным:\n%s\nисходные:\n%s", got, initial)
	}

	// Поздняя запись старого ведущего применяется после снятия удержания.
	s.holdTimeZones(t, false)
	eventually(t, 2*time.Second, "поздняя запись не изменила зоны", func() bool { return s.zones(t) != initial })
	late := time.Now()
	eventually(t, schedReconcile+3*time.Second, "сверка не исправила позднюю запись за R", func() bool { return s.zones(t) == initial })
	t.Logf("поздняя запись исправлена за %s (R = %s)", time.Since(late).Round(time.Millisecond), schedReconcile)

	resume()
	time.Sleep(schedLease)
	if rec, _ = s.schedLeader(t); rec.Owner == oldOwner {
		t.Fatalf("старый ведущий после возобновления вернул аренду без перехвата: %+v", rec)
	}
}

// armZone ищет зону охраны в условиях макроса (protojson MacroConfig: conditions.N.arm.zone).
func armZone(v any) string {
	switch value := v.(type) {
	case map[string]any:
		if arm, ok := value["arm"].(map[string]any); ok {
			if zone, ok := arm["zone"].(string); ok {
				return zone
			}
		}
		for _, inner := range value {
			if zone := armZone(inner); zone != "" {
				return zone
			}
		}
	case []any:
		for _, inner := range value {
			if zone := armZone(inner); zone != "" {
				return zone
			}
		}
	}
	return ""
}

func (s stand) launched(t *testing.T, guid string) int {
	t.Helper()
	n := 0
	for _, launch := range s.macros(t).Launches {
		if launch.GUID == guid {
			n++
		}
	}
	return n
}

func (s stand) armCamera(t *testing.T, accessPoint string) {
	t.Helper()
	for _, armed := range []bool{false, true} {
		mustDo(t, http.MethodPost, s.control+"/control/events", map[string]any{"type": "camera.arm", "accessPoint": accessPoint, "armed": armed}, http.StatusOK)
	}
}

// T-14: режим «Обслуживание» выключил правило — событие его не запускает, ручной runRule запускает;
// режим снят — событие снова запускает (затвор time_zone, ADR-032, п. 1).
func TestT14ModeTurnsRuleOff(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needRuleOps(t, s.a, "T1", "createRule", "runRule", "setModeCurrent")
	t.Cleanup(func() { s.reset(t) })

	r0, _ := getRule(t, s.a, ruleNight)
	target := map[string]any{"include": []any{map[string]any{"uid": cameraUID}}, "exclude": []any{}, "gone": []any{}, "fromEvent": false}
	body := r0.body(map[string]any{
		"name": "T-14: охрана входа", "start": "event", "runMode": "always", "conditions": []any{},
		"triggers": []any{map[string]any{"source": "unit", "kinds": []any{"camera"}, "event": "arm.on", "target": target, "match": map[string]any{}}},
	})
	made := decodeRule(t, mustDo(t, http.MethodPost, s.a+"/rules", body, http.StatusCreated))
	macro := s.macros(t).byGUID(made.id())
	zone := armZone(macro["conditions"])
	if zone == "" {
		t.Fatalf("в макросе правила нет условия охраны: %v", macro)
	}
	if mode, _ := macro["mode"].(map[string]any); mode["timeZone"] == nil {
		t.Fatalf("макрос автоматического правила без затвора time_zone: %v", macro["mode"])
	}

	eventually(t, 10*time.Second, "событие охраны не запустило правило при открытом затворе", func() bool {
		s.armCamera(t, zone)
		return s.launched(t, made.id()) > 0
	})

	mustDo(t, http.MethodPost, s.b+"/modes/current", map[string]any{"modeId": modeService}, http.StatusOK)
	rule, _ := getRule(t, s.a, made.id())
	if status, _ := rule["status"].(map[string]any); status["state"] != "off" {
		t.Errorf("статус правила в режиме «Обслуживание»: %v, want state off", rule["status"])
	}
	before := s.launched(t, made.id())
	s.armCamera(t, zone)
	time.Sleep(time.Second)
	if got := s.launched(t, made.id()); got != before {
		t.Fatalf("событие запустило правило при закрытом затворе: запусков %d, было %d", got, before)
	}
	code, out := do(t, http.MethodPost, s.a+"/rules/"+made.id()+"/run", map[string]any{"idempotencyKey": "t14-manual"})
	if code != http.StatusCreated {
		t.Fatalf("ручной runRule в режиме «Обслуживание»: %d %s", code, out)
	}
	eventually(t, 3*time.Second, "ручной runRule не запустил макрос", func() bool { return s.launched(t, made.id()) > before })

	mustDo(t, http.MethodPost, s.a+"/modes/current", map[string]any{"modeId": nil}, http.StatusOK)
	before = s.launched(t, made.id())
	eventually(t, 10*time.Second, "после снятия режима событие не запускает правило", func() bool {
		s.armCamera(t, zone)
		return s.launched(t, made.id()) > before
	})
}
