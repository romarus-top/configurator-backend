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

// Сценарии A13 (план 3.2, разделы 4.3 и 5): права и пользователи на двух экземплярах, протокол
// applyAccess ADR-030 и пороги времени ответа. Сценарии записи пропускаются, пока экземпляр не
// объявил applyAccess (X15). Ручки подделки — /control/security (F11): raceNext, holdBetweenCommits,
// bypassEdit; недоступный узел — /control/node-offline.

// a13Pending — пометка шага, тело которого ждёт задачи плана.
func a13Pending(t *testing.T, task string) {
	t.Helper()
	t.Skipf("A13: каркас, ждёт %s (план 3.2, раздел 6.4)", task)
}

// Роли набора one-domain (tests/fakengp/data/one-domain.json): «Аудитор» — без папок и объектов,
// «Оператор» — с папками и объектами.
const (
	roleAuditor  = "80000007-0000-4000-8000-000000000000"
	roleOperator = "80000003-0000-4000-8000-000000000000"
)

// needApply пропускает сценарий записи, пока экземпляр не объявил applyAccess (X15).
func needApply(t *testing.T, base string) {
	t.Helper()
	var ref struct {
		Capabilities struct {
			Operations []string `json:"operations"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/reference", nil, http.StatusOK), &ref); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ref.Capabilities.Operations, "applyAccess") {
		a13Pending(t, "X15 (applyAccess не объявлен)")
	}
}

// accessView — то, что сценарии читают из GET /access. Роли — как есть: их строки уходят в пакет.
type accessView struct {
	Version string           `json:"version"`
	Roles   []map[string]any `json:"roles"`
}

func (v accessView) role(t *testing.T, id string) map[string]any {
	t.Helper()
	for _, role := range v.Roles {
		if role["id"] == id {
			return role
		}
	}
	t.Fatalf("роли %s нет в GET /access", id)
	return nil
}

// getAccess читает модель прав и ETag экземпляра.
func getAccess(t *testing.T, base string) (accessView, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, base+"/access", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET /access: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /access: статус %d", resp.StatusCode)
	}
	var view accessView
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		t.Fatalf("GET /access: %v", err)
	}
	return view, resp.Header.Get("ETag")
}

// applyAccess отправляет пакет и возвращает статус и тело.
func applyAccess(t *testing.T, base string, body map[string]any) (int, []byte) {
	t.Helper()
	return do(t, http.MethodPost, base+"/access/apply", body)
}

// applyResult — ответ applyAccess.
type applyResult struct {
	Applied    bool        `json:"applied"`
	Access     *accessView `json:"access"`
	Clusters   int         `json:"clusters"`
	NotApplied []struct {
		Cluster  string `json:"cluster"`
		ServerID string `json:"serverId"`
		RoleID   string `json:"roleId"`
		Code     string `json:"code"`
	} `json:"notApplied"`
}

func mustApply(t *testing.T, base string, body map[string]any) applyResult {
	t.Helper()
	code, raw := applyAccess(t, base, body)
	if code != http.StatusOK {
		t.Fatalf("POST /access/apply: %d %s", code, raw)
	}
	var out applyResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("POST /access/apply: %v", err)
	}
	return out
}

// pack — тело applyAccess без истории ячеек.
func pack(version, text string, changes ...map[string]any) map[string]any {
	if changes == nil {
		changes = []map[string]any{}
	}
	return map[string]any{
		"version":     version,
		"changes":     changes,
		"history":     []map[string]any{{"text": text}},
		"cellHistory": []map[string]any{},
	}
}

// roleComment — правка комментария роли строкой снимка.
func roleComment(t *testing.T, view accessView, roleID, comment string) map[string]any {
	t.Helper()
	row := map[string]any{}
	for k, v := range view.role(t, roleID) {
		row[k] = v
	}
	row["comment"] = comment
	return map[string]any{"kind": "role", "id": roleID, "op": "set", "value": row}
}

// problemBody — код и current из тела ошибки.
func problemBody(t *testing.T, raw []byte) (string, string) {
	t.Helper()
	var p struct {
		Code    string `json:"code"`
		Current *struct {
			Version string `json:"version"`
		} `json:"current"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("тело ошибки: %v: %s", err, raw)
	}
	if p.Current == nil {
		return p.Code, ""
	}
	return p.Code, p.Current.Version
}

// securityControl вызывает ручку модели безопасности подделки (F11).
func (s stand) securityControl(t *testing.T, body map[string]any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/security", body, http.StatusNoContent)
}

func (s stand) nodeOffline(t *testing.T, node string, offline bool) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/node-offline", map[string]any{"node": node, "offline": offline}, http.StatusNoContent)
}

// timed меряет вызов и сравнивает с порогом раздела 5.
func timed(t *testing.T, what string, limit time.Duration, fn func()) {
	t.Helper()
	started := time.Now()
	fn()
	if took := time.Since(started); took > limit {
		t.Errorf("%s: %v, порог %v (план 3.2, раздел 5)", what, took.Round(time.Millisecond), limit)
	}
}

func accessChanged(version string) func(message) bool {
	return func(m message) bool {
		return m.Type() == "entity.changed" && m.Data["kind"] == "access" && m.Data["version"] == version
	}
}

// applyAccess на A, GET /access на B — новая версия, entity.changed {kind: access} в обоих потоках
// не позже 3 с (ADR-030, ADR-024).
func TestAccessApplyReachesBothInstances(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	streamA, _ := openStream(t, "A", s.a, "", "")
	streamB, _ := openStream(t, "B", s.b, "", "")
	v0, _ := getAccess(t, s.a)
	out := mustApply(t, s.a, pack(v0.Version, "A13: комментарий роли", roleComment(t, v0, roleAuditor, "A13: оба экземпляра")))
	if !out.Applied || out.Access == nil || out.Access.Version == v0.Version {
		t.Fatalf("applyAccess: applied=%v, версия %v (была %s)", out.Applied, out.Access, v0.Version)
	}
	v1 := out.Access.Version
	viewB, etagB := getAccess(t, s.b)
	if viewB.Version != v1 || etagB != `"`+v1+`"` {
		t.Fatalf("B: версия %s, ETag %s, want %s", viewB.Version, etagB, v1)
	}
	if got := viewB.role(t, roleAuditor)["comment"]; got != "A13: оба экземпляра" {
		t.Fatalf("B: комментарий роли %v", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	streamA.waitFor(t, deadline, "entity.changed access на A", accessChanged(v1))
	streamB.waitFor(t, deadline, "entity.changed access на B", accessChanged(v1))
}

// Два applyAccess с одной версией на A и B одновременно — один 200, второй 412 с current
// (захват ADR-030, шаг 4).
func TestAccessConcurrentApplyOneWins(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	v0, _ := getAccess(t, s.a)
	first := startRequest(t, http.MethodPost, s.a+"/access/apply", pack(v0.Version, "A13: A", roleComment(t, v0, roleAuditor, "A13: A")), nil)
	second := startRequest(t, http.MethodPost, s.b+"/access/apply", pack(v0.Version, "A13: B", roleComment(t, v0, roleAuditor, "A13: B")), nil)
	results := []operationResult{<-first, <-second}
	var won applyResult
	var lost []byte
	for _, r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		switch r.code {
		case http.StatusOK:
			if won.Access != nil {
				t.Fatalf("оба пакета с версией %s приняты", v0.Version)
			}
			if err := json.Unmarshal(r.body, &won); err != nil {
				t.Fatal(err)
			}
		case http.StatusPreconditionFailed:
			lost = r.body
		default:
			t.Fatalf("статус %d: %s", r.code, r.body)
		}
	}
	if won.Access == nil || lost == nil {
		t.Fatalf("ожидались 200 и 412: %d, %d", results[0].code, results[1].code)
	}
	code, current := problemBody(t, lost)
	if code != "VERSION_MISMATCH" || current != won.Access.Version {
		t.Fatalf("412: код %s, current %q, want VERSION_MISMATCH и %s", code, current, won.Access.Version)
	}
}

// Правка роли мимо бакенда (bypassEdit подделки), затем applyAccess со старой версией — 412
// (хэш снимка, ADR-030, шаги 2 и 5).
func TestAccessBypassEditRefusesStaleVersion(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	v0, _ := getAccess(t, s.a)
	s.securityControl(t, map[string]any{"bypassEdit": map[string]any{
		"modifiedRoles": []map[string]any{{"index": roleAuditor, "name": "Аудитор", "comment": "A13: внешний клиент"}},
	}})
	code, raw := applyAccess(t, s.a, pack(v0.Version, "A13: старая версия", roleComment(t, v0, roleAuditor, "A13: не должно лечь")))
	if code != http.StatusPreconditionFailed {
		t.Fatalf("applyAccess со старой версией: %d %s", code, raw)
	}
	if problem, current := problemBody(t, raw); problem != "VERSION_MISMATCH" || current == "" || current == v0.Version {
		t.Fatalf("412: код %s, current %q (была %s)", problem, current, v0.Version)
	}
	v1, _ := getAccess(t, s.b)
	if got := v1.role(t, roleAuditor)["comment"]; got != "A13: внешний клиент" {
		t.Fatalf("комментарий роли %v: правка внешнего клиента потеряна или пакет записан", got)
	}
}

// Узел подделки недоступен при SetObjectPermissions — notApplied с serverId, spread: pending;
// узел вернулся, retryClusters — notApplied пуст (план 3.2, раздел 3.2, шаг 6; В-133).
func TestAccessNodeOfflineNotAppliedThenRetry(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	camera, server := cameraWithServer(t, s.a)
	v0, _ := getAccess(t, s.a)
	// Камера недоступного узла выпадает из индекса, и пакет получил бы 422 до записи. Поэтому узел
	// гаснет между снимком (ChangeConfig держит удержание подделки) и правами ролей.
	s.securityControl(t, map[string]any{"holdBetweenCommits": true})
	t.Cleanup(func() { s.securityControl(t, map[string]any{"holdBetweenCommits": false}) })
	grant := map[string]any{"kind": "roleObject", "id": roleAuditor, "op": "set",
		"value": map[string]any{"objectId": camera, "levels": map[string]any{"cam": "MON"}}}
	pending := startRequest(t, http.MethodPost, s.a+"/access/apply",
		pack(v0.Version, "A13: право на камеру", roleComment(t, v0, roleAuditor, "A13: узел гаснет"), grant), nil)
	eventually(t, 5*time.Second, "applyAccess не дошёл до удержания после снимка", func() bool {
		var state struct {
			HoldWaiting bool `json:"holdWaiting"`
		}
		_ = json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/security", nil, http.StatusOK), &state)
		return state.HoldWaiting
	})
	s.nodeOffline(t, server, true)
	t.Cleanup(func() { s.nodeOffline(t, server, false) })
	s.securityControl(t, map[string]any{"holdBetweenCommits": false})
	r := <-pending
	if r.err != nil || r.code != http.StatusOK {
		t.Fatalf("applyAccess: %d %v %s", r.code, r.err, r.body)
	}
	var out applyResult
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatal(err)
	}
	if !out.Applied || len(out.NotApplied) != 1 {
		t.Fatalf("узел недоступен: applied=%v, notApplied=%+v", out.Applied, out.NotApplied)
	}
	if n := out.NotApplied[0]; n.ServerID != server || n.RoleID != roleAuditor || n.Code != "SERVER_OFFLINE" {
		t.Fatalf("notApplied: %+v, want serverId %s, roleId %s, SERVER_OFFLINE", n, server, roleAuditor)
	}
	if spread, _ := out.Access.role(t, roleAuditor)["spread"].([]any); len(spread) != 1 || spread[0].(map[string]any)["state"] != "pending" {
		t.Fatalf("spread роли: %v, want одна строка state pending", spread)
	}
	s.nodeOffline(t, server, false)
	// Объекты недоступного узла выпадают из хэша прав, поэтому версия меняется вместе с доступностью
	// узла: клиент перечитывает снимок перед повтором.
	back, _ := getAccess(t, s.b)
	retry := pack(back.Version, "A13: повтор")
	retry["retryClusters"] = []string{out.NotApplied[0].Cluster}
	again := mustApply(t, s.b, retry)
	if len(again.NotApplied) != 0 {
		t.Fatalf("после возврата узла notApplied: %+v", again.NotApplied)
	}
	if spread, _ := again.Access.role(t, roleAuditor)["spread"].([]any); len(spread) != 0 {
		t.Fatalf("spread роли после повтора: %v", spread)
	}
	// Индекс экземпляра возвращает камеры узла после его пересборки по node-online: ждём схождения.
	eventually(t, 5*time.Second, "после повтора у роли нет права на камеру "+camera, func() bool {
		var objects struct {
			Items []struct {
				ObjectID string `json:"objectId"`
			} `json:"items"`
		}
		_ = json.Unmarshal(mustDo(t, http.MethodGet, s.a+"/access/roles/"+roleAuditor+"/objects", nil, http.StatusOK), &objects)
		for _, item := range objects.Items {
			if item.ObjectID == camera {
				return true
			}
		}
		return false
	})
}

// cameraWithServer — камера набора и uid её сервера (узла подделки).
func cameraWithServer(t *testing.T, base string) (string, string) {
	t.Helper()
	var page struct {
		Items []struct {
			UID        string `json:"uid"`
			Properties struct {
				ServerID string `json:"serverId"`
			} `json:"properties"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units?kind=camera&limit=50", nil, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Properties.ServerID != "" {
			return item.UID, item.Properties.ServerID
		}
	}
	t.Fatal("нет камеры с serverId")
	return "", ""
}

// accessUser — пользователь набора как строка записи applyAccess.
func accessUser(t *testing.T, base string) map[string]any {
	t.Helper()
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/access/users?limit=50", nil, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	for _, user := range page.Items {
		roles, _ := user["roleIds"].([]any)
		if len(roles) == 1 && roles[0] == roleOperator {
			row := map[string]any{}
			for _, k := range []string{"id", "login", "name", "email", "enabled", "roleIds", "expiresDate", "webSessions", "mobileSessions", "catalogId"} {
				row[k] = user[k]
			}
			row["roleUntil"] = map[string]any{}
			return row
		}
	}
	t.Fatal("нет пользователя только с ролью «Оператор»")
	return nil
}

// Пароль после снимка: длину и сложность бакенд проверяет до записи (422 PASSWORD_POLICY без записи).
// С пина 0.90.0 pwdHistory нет в reference.access.policyFields (Т7): PATCH pwdHistory: 3 — 422 NOT_SUPPORTED,
// история паролей остаётся 0, и повтор пароля проходит. Тихий отказ NGP по истории (В-132 пересмотр, В-137)
// через API больше не включить: прежняя половина сценария снята вместе с полем.
func TestAccessPasswordAfterSnapshot(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	var policy struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.a+"/access/policy", nil, http.StatusOK), &policy); err != nil {
		t.Fatal(err)
	}
	ifMatch := map[string]string{"If-Match": `"` + policy.Version + `"`}
	code, raw := doWithHeaders(t, http.MethodPatch, s.a+"/access/policy", map[string]any{"pwdHistory": 3}, ifMatch)
	if problem, _ := problemBody(t, raw); code != http.StatusUnprocessableEntity || problem != "NOT_SUPPORTED" {
		t.Fatalf("pwdHistory вне policyFields: %d %s", code, raw)
	}
	code, raw = doWithHeaders(t, http.MethodPatch, s.a+"/access/policy", map[string]any{"pwdMinLength": 8}, ifMatch)
	if code != http.StatusOK {
		t.Fatalf("PATCH /access/policy: %d %s", code, raw)
	}
	v0, _ := getAccess(t, s.a)
	user := accessUser(t, s.a)
	user["password"] = "a1b"
	code, raw = applyAccess(t, s.a, pack(v0.Version, "A13: короткий пароль", roleComment(t, v0, roleAuditor, "A13: не должно лечь"), map[string]any{"kind": "user", "id": user["id"], "op": "set", "value": user}))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("короткий пароль: %d %s", code, raw)
	}
	if problem, _ := problemBody(t, raw); problem != "PASSWORD_POLICY" {
		t.Fatalf("короткий пароль: код %s", problem)
	}
	v1, _ := getAccess(t, s.b)
	if v1.Version != v0.Version || v1.role(t, roleAuditor)["comment"] == "A13: не должно лечь" {
		t.Fatalf("отказ 422 записал пакет: версия %s (была %s)", v1.Version, v0.Version)
	}
	// Дважды один пароль: при pwdHistory 0 оба пакета применяются.
	for i, comment := range []string{"A13: пароль 1", "A13: пароль 2"} {
		view, _ := getAccess(t, s.a)
		user["password"] = "Repeat2026x"
		out := mustApply(t, s.a, pack(view.Version, "A13: пароль", roleComment(t, view, roleAuditor, comment), map[string]any{"kind": "user", "id": user["id"], "op": "set", "value": user}))
		if !out.Applied || out.Access.role(t, roleAuditor)["comment"] != comment {
			t.Fatalf("пакет %d с паролем: applied=%v", i+1, out.Applied)
		}
	}
}

// doWithHeaders — do с заголовками.
func doWithHeaders(t *testing.T, method, url string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	r := <-startRequest(t, method, url, body, headers)
	if r.err != nil {
		t.Fatalf("%s %s: %v", method, url, r.err)
	}
	return r.code, r.body
}

// Экземпляр пропал между шагами снимка и итога — захват истекает, следующий читатель поднимает n
// (ADR-030, неизвестный исход). Останавливать экземпляр сценарии не умеют, поэтому пропавший писатель
// моделируется прямо: чужой pending в access/version и его частичная запись мимо бакенда.
func TestAccessAbandonedLockExpires(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	v0, _ := getAccess(t, s.a)
	item, record := s.accessVersionRecord(t)
	record["pending"] = map[string]any{"owner": "a13-пропал/1", "expected": record["n"], "deadline": time.Now().Add(2 * time.Second).UTC().Format(time.RFC3339Nano)}
	s.kvCommit(t, item, record)
	s.securityControl(t, map[string]any{"bypassEdit": map[string]any{
		"modifiedRoles": []map[string]any{{"index": roleAuditor, "name": "Аудитор", "comment": "A13: частичная запись"}},
	}})
	if during, _ := getAccess(t, s.b); during.Version != v0.Version {
		t.Fatalf("при действующем захвате версия %s → %s: наблюдатель не должен поднимать n", v0.Version, during.Version)
	}
	// Пакет со старой версией ждёт конца захвата (до 3 с) и получает 412: прежняя версия не прикрывает
	// частичную запись.
	code, raw := applyAccess(t, s.a, pack(v0.Version, "A13: старая версия", roleComment(t, v0, roleAuditor, "A13: не должно лечь")))
	if code != http.StatusPreconditionFailed {
		t.Fatalf("после брошенного захвата: %d %s, want 412", code, raw)
	}
	after, _ := getAccess(t, s.b)
	if after.Version == v0.Version {
		t.Fatalf("версия после истёкшего захвата не изменилась: %s", after.Version)
	}
	if _, rec := s.accessVersionRecord(t); rec["pending"] != nil {
		// ADR-030 разрешает наблюдателю оставить просроченный захват: он больше ничего не держит.
		pending, _ := rec["pending"].(map[string]any)
		deadline, err := time.Parse(time.RFC3339Nano, fmt.Sprint(pending["deadline"]))
		if err != nil || deadline.After(time.Now()) {
			t.Fatalf("захват действует: %v", rec["pending"])
		}
	}
	out := mustApply(t, s.b, pack(after.Version, "A13: свежая версия", roleComment(t, after, roleAuditor, "A13: после захвата")))
	if !out.Applied {
		t.Fatal("пакет со свежей версией не применён")
	}
}

// accessVersionRecord — сырая запись configurator/access/version поддельного NGP.
func (s stand) accessVersionRecord(t *testing.T) (kvItem, map[string]any) {
	t.Helper()
	var listing struct {
		Items []kvItem `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/kv?prefix=configurator", nil, http.StatusOK), &listing); err != nil {
		t.Fatal(err)
	}
	for _, item := range listing.Items {
		if scenarioKVKey(item.Key) == "access/version" {
			var record map[string]any
			if err := json.Unmarshal(item.Value, &record); err != nil {
				t.Fatal(err)
			}
			return item, record
		}
	}
	t.Fatal("записи access/version нет")
	return kvItem{}, nil
}

// kvCommit пишет запись SharedKV подделки CAS-ом по ревизии item.
func (s stand) kvCommit(t *testing.T, item kvItem, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	mustDo(t, http.MethodPost, s.control+"/control/internal/shared-kv-commit", map[string]any{
		"prefix": "configurator", "set": []map[string]any{{"key": item.Key, "revision": item.Revision, "value": raw}},
	}, http.StatusOK)
}

// Пакет «снять право + дать назначение»: когда пользователь получает роль, право роли уже снято (В-134).
func TestAccessRevokeBeforeGrant(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	camera, _ := cameraWithServer(t, s.a)
	v0, _ := getAccess(t, s.a)
	grant := map[string]any{"kind": "roleObject", "id": roleAuditor, "op": "set",
		"value": map[string]any{"objectId": camera, "levels": map[string]any{"cam": "FULL"}}}
	v1 := mustApply(t, s.a, pack(v0.Version, "A13: право на камеру", grant)).Access.Version
	if level := s.cameraACL(t, roleAuditor, camera); level != "CAMERA_ACCESS_FULL" {
		t.Fatalf("право роли на камеру после выдачи: %q", level)
	}
	user := accessUser(t, s.a)
	user["roleIds"] = []string{roleOperator, roleAuditor}
	revoke := map[string]any{"kind": "roleObject", "id": roleAuditor, "op": "delete",
		"value": map[string]any{"objectId": camera, "levels": nil}}
	s.securityControl(t, map[string]any{"holdBetweenCommits": true})
	t.Cleanup(func() { s.securityControl(t, map[string]any{"holdBetweenCommits": false}) })
	pending := startRequest(t, http.MethodPost, s.a+"/access/apply", pack(v1, "A13: снять и дать", revoke,
		map[string]any{"kind": "user", "id": user["id"], "op": "set", "value": user}), nil)
	// Удержание срабатывает на ChangeConfig назначения: к этому моменту право роли уже должно быть снято.
	eventually(t, 5*time.Second, "applyAccess не дошёл до ChangeConfig назначения", func() bool {
		var state struct {
			HoldWaiting bool `json:"holdWaiting"`
		}
		_ = json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/security", nil, http.StatusOK), &state)
		return state.HoldWaiting
	})
	if !slices.Contains(s.userRoles(t, user["login"].(string)), roleAuditor) {
		t.Errorf("удержание сработало до ChangeConfig назначения: лишний ChangeConfig в пакете без правки ролей и пользователей")
	} else if level := s.cameraACL(t, roleAuditor, camera); level == "CAMERA_ACCESS_FULL" {
		t.Errorf("назначение записано, а право роли на камеру ещё FULL: временное повышение (В-134)")
	}
	s.securityControl(t, map[string]any{"holdBetweenCommits": false})
	if r := <-pending; r.err != nil || r.code != http.StatusOK {
		t.Fatalf("applyAccess: %d %v %s", r.code, r.err, r.body)
	}
	if level := s.cameraACL(t, roleAuditor, camera); level == "CAMERA_ACCESS_FULL" {
		t.Fatalf("после пакета право роли на камеру осталось: %q", level)
	}
}

// userRoles — роли пользователя по GET /access/users (NGP читается заново).
func (s stand) userRoles(t *testing.T, login string) []string {
	t.Helper()
	var page struct {
		Items []struct {
			Login   string   `json:"login"`
			RoleIDs []string `json:"roleIds"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.b+"/access/users?limit=50&q="+login, nil, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Login == login {
			return item.RoleIDs
		}
	}
	t.Fatalf("пользователя %s нет", login)
	return nil
}

// cameraACL — собственный уровень роли на камеру в подделке (ListObjectPermissions мимо бакенда).
func (s stand) cameraACL(t *testing.T, role, camera string) string {
	t.Helper()
	var resp struct {
		Permissions struct {
			CameraAccess map[string]string `json:"cameraAccess"`
		} `json:"permissions"`
	}
	raw := mustDo(t, http.MethodPost, s.control+"/control/internal/security/list-object", map[string]any{"roleId": role, "cameraIds": []string{camera}}, http.StatusOK)
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("list-object: %v: %s", err, raw)
	}
	return resp.Permissions.CameraAccess[camera]
}

// Камера добавлена в папку с правами роли — пользователь роли видит камеру (раздел 3.4).
// Видимость через бакенд не проверить: фильтр видимости — заглушка «все видят всё» (К-32).
// Наследование доступа NGP проверяет подделка (tests/fakengp/security_rights_test.go,
// TestCameraAccessInheritedFromFolder); сценарий проверяет, что бакенд права при этом не копирует.
func TestAccessCameraInheritsFolder(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	v0, _ := getAccess(t, s.a)
	operator := v0.role(t, roleOperator)
	folders, _ := operator["folderAccess"].(map[string]any)
	if _, ok := folders[folderEntrance]; !ok {
		t.Fatalf("у «Оператора» нет прав папки «Входная группа»: %v", folders)
	}
	count := operator["objectAccessCount"]
	camera, member := cameraOutside(t, s.a, folderEntrance)
	unit := s.unit(t, s.a, camera)
	awaitOperation(t, startOperation(t, s.a, map[string]any{
		"idempotencyKey": scenarioName("a13-folder"), "wait": true,
		"items":            []map[string]any{{"uid": camera, "folders": append(member, folderEntrance)}},
		"expectedVersions": map[string]string{camera: unit.Version},
	}), http.StatusOK)
	eventually(t, 5*time.Second, "камера не попала во «Входную группу» на B", func() bool {
		var view struct {
			Folders []string `json:"folders"`
		}
		_ = json.Unmarshal(mustDo(t, http.MethodGet, s.b+"/units/"+camera, nil, http.StatusOK), &view)
		return slices.Contains(view.Folders, folderEntrance)
	})
	v1, _ := getAccess(t, s.b)
	if v1.Version != v0.Version {
		t.Errorf("версия прав %s → %s: членство папки не входит в хэш прав (ADR-030)", v0.Version, v1.Version)
	}
	if got := v1.role(t, roleOperator)["objectAccessCount"]; got != count {
		t.Errorf("objectAccessCount «Оператора» %v → %v: бакенд скопировал права папки на камеру", count, got)
	}
}

// cameraOutside — камера набора вне папки folder и её папки.
func cameraOutside(t *testing.T, base, folder string) (string, []string) {
	t.Helper()
	var page struct {
		Items []struct {
			UID string `json:"uid"`
		} `json:"items"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units?kind=camera&limit=50", nil, http.StatusOK), &page); err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		var view struct {
			Folders []string `json:"folders"`
		}
		if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+item.UID, nil, http.StatusOK), &view); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(view.Folders, folder) {
			return item.UID, view.Folders
		}
	}
	t.Fatalf("все камеры в папке %s", folder)
	return "", nil
}

// В истории и ответах нет паролей и их производных (П-32-5).
func TestAccessNoPasswordsInHistoryOrResponses(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	needApply(t, s.a)
	const marker = "A13mark3r2026"
	v0, _ := getAccess(t, s.a)
	user := accessUser(t, s.a)
	user["password"] = marker
	code, raw := applyAccess(t, s.a, pack(v0.Version, "A13: пароль-метка", map[string]any{"kind": "user", "id": user["id"], "op": "set", "value": user}))
	if code != http.StatusOK {
		t.Fatalf("applyAccess: %d %s", code, raw)
	}
	reads := map[string][]byte{"ответ applyAccess": raw}
	for _, base := range []string{s.a, s.b} {
		for _, path := range []string{"/access", "/access/users?limit=500", "/access/history?limit=500", "/access/cell-history?limit=500"} {
			reads[base+path] = mustDo(t, http.MethodGet, base+path, nil, http.StatusOK)
		}
	}
	reads["SharedKV подделки"] = mustDo(t, http.MethodGet, s.control+"/control/kv", nil, http.StatusOK)
	for where, body := range reads {
		if strings.Contains(string(body), marker) {
			t.Errorf("%s содержит пароль", where)
		}
	}
	// Журналы экземпляров проверяет scripts/scenarios.sh после прогона (grep метки в .run/*.log).
}

// Пороги раздела 5 на поддельном NGP, one-domain.
func TestAccessLatency(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	getAccess(t, s.a) // первое чтение заводит запись версии
	timed(t, "GET /access", 300*time.Millisecond, func() { getAccess(t, s.a) })
	timed(t, "GET /access/users?limit=100", 300*time.Millisecond, func() {
		mustDo(t, http.MethodGet, s.a+"/access/users?limit=100", nil, http.StatusOK)
	})
	timed(t, "GET /access/roles/{id}/objects", 300*time.Millisecond, func() {
		mustDo(t, http.MethodGet, s.a+"/access/roles/"+roleOperator+"/objects", nil, http.StatusOK)
	})
	needApply(t, s.a)
	v0, _ := getAccess(t, s.a)
	dry := pack(v0.Version, "A13: dryRun", roleComment(t, v0, roleAuditor, "A13: dry"))
	dry["dryRun"] = true
	timed(t, "applyAccess dryRun", 500*time.Millisecond, func() { mustApply(t, s.a, dry) })
	changes := []map[string]any{}
	for i, role := range []string{roleAuditor, roleOperator, "80000004-0000-4000-8000-000000000000", "80000006-0000-4000-8000-000000000000", "80000008-0000-4000-8000-000000000000"} {
		changes = append(changes, roleComment(t, v0, role, "A13: замер "+string(rune('1'+i))))
	}
	streamB, _ := openStream(t, "B", s.b, "", "")
	var out applyResult
	s.resetCalls(t)
	started := time.Now()
	timed(t, "applyAccess 5 изменений", time.Second, func() { out = mustApply(t, s.a, pack(v0.Version, "A13: замер", changes...)) })
	calls := callsAt(t, s.control)
	t.Logf("вызовы NGP за applyAccess: %v", calls)
	// Правка комментариев прав не меняет: ни одного Set*Permissions, права папок на месте.
	for method, n := range calls {
		if strings.Contains(method, "/Set") && strings.Contains(method, "Permissions") {
			t.Errorf("правка комментариев вызвала %s ×%d", method, n)
		}
	}
	for _, role := range []string{roleOperator, "80000004-0000-4000-8000-000000000000"} {
		if was, now := fmt.Sprint(v0.role(t, role)["folderAccess"]), fmt.Sprint(out.Access.role(t, role)["folderAccess"]); was != now {
			t.Errorf("права папок роли %s после правки комментария: %s → %s", role, was, now)
		}
	}
	streamB.waitFor(t, started.Add(3*time.Second), "entity.changed access на B за 3 с", accessChanged(out.Access.Version))
}
