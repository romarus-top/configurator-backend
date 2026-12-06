package scenarios

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// Сценарии A13 (план 3.2, разделы 4.3 и 5): права и пользователи на двух экземплярах, протокол
// applyAccess ADR-030 и пороги времени ответа. Каркас волны 1: имена, помощники и шаги; тела
// пишутся, когда готовы снимок (X14), applyAccess (X15) и политика (X16). Ручки подделки —
// /control/security (F11): raceNext, holdBetweenCommits, bypassEdit; недоступный узел —
// /control/node-offline.

// a13Pending — пометка шага, тело которого ждёт задачи плана.
func a13Pending(t *testing.T, task string) {
	t.Helper()
	t.Skipf("A13: каркас, ждёт %s (план 3.2, раздел 6.4)", task)
}

// accessView — то, что сценарии читают из GET /access.
type accessView struct {
	Version string `json:"version"`
	Roles   []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"roles"`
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

// securityControl вызывает ручку модели безопасности подделки (F11).
func (s stand) securityControl(t *testing.T, body map[string]any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/security", body, http.StatusOK)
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

// applyAccess на A, GET /access на B — новая версия, entity.changed {kind: access} в обоих потоках
// не позже 3 с (ADR-030, ADR-024).
func TestAccessApplyReachesBothInstances(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. Потоки событий A и B; версия v0 = GET /access на A.
	// 2. applyAccess на A: правка комментария роли с version v0 — 200, версия v1 != v0.
	// 3. GET /access на B — v1; оба потока — entity.changed kind=access, version v1, ≤ 3 с.
}

// Два applyAccess с одной версией на A и B одновременно — один 200, второй 412 с current
// (захват ADR-030, шаг 4).
func TestAccessConcurrentApplyOneWins(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. v0 = GET /access; startOperation-образно два пакета с v0 на A и B.
	// 2. Статусы {200, 412}; у 412 — current, равный версии после 200.
}

// Правка роли мимо бакенда (bypassEdit подделки), затем applyAccess со старой версией — 412
// (хэш снимка, ADR-030, шаги 2 и 5).
func TestAccessBypassEditRefusesStaleVersion(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X14, X15")
	s.reset(t)
	// 1. v0 = GET /access на A.
	// 2. securityControl {bypassEdit: правка комментария роли}.
	// 3. applyAccess с v0 — 412, current != v0.
}

// Узел подделки недоступен при SetObjectPermissions — notApplied с serverId, spread: pending;
// узел вернулся, retryClusters — spread пуст (план 3.2, раздел 3.2, шаг 6; В-133).
func TestAccessNodeOfflineNotAppliedThenRetry(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. /control/node-offline для узла камеры роли.
	// 2. applyAccess с objectAccess камеры на этом узле — 200, notApplied {cluster, serverId, roleId, code: SERVER_OFFLINE}, spread роли pending.
	// 3. Узел вернулся; applyAccess {retryClusters} без changes — 200, spread пуст, notApplied пуст.
}

// Пароль после снимка: длину и сложность бакенд проверяет до записи (422 PASSWORD_POLICY без записи);
// тихий отказ NGP по истории паролей — applied:true, снимок записан (В-132 пересмотр, В-137, Н-146).
func TestAccessPasswordAfterSnapshot(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. Политика с длиной 8; applyAccess с паролем длины 3 и правкой роли — 422 PASSWORD_POLICY, версия прежняя.
	// 2. Пароль из истории (подделка отказывает тихо) и правка роли — 200 applied:true, правка роли видна.
}

// Экземпляр остановлен между шагами снимка и итога — захват истекает, следующий читатель поднимает n
// (ADR-030, неизвестный исход).
func TestAccessAbandonedLockExpires(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. securityControl {holdBetweenCommits: true}; applyAccess на A с коротким сроком захвата (тестовый режим).
	// 2. Остановить A (как в TestT04, replicas_test.go) или оборвать запрос; снять удержание.
	// 3. После срока захвата GET /access на B — n больше, захвата нет; applyAccess со свежей версией — 200.
}

// Пакет «снять право + дать назначение»: читатель между шагами не видит повышения (В-134).
func TestAccessRevokeBeforeGrant(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. Пакет: у роли R снять право на камеру C, пользователю U дать роль R.
	// 2. holdBetweenCommits: между шагами доступ U к C через /control/camera или вход actAs — запрещён.
	// 3. После пакета — U с ролью R, C недоступна.
}

// Камера добавлена в папку с правами роли — пользователь роли видит камеру (раздел 3.4).
func TestAccessCameraInheritsFolder(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X14, F12")
	s.reset(t)
	// 1. Роль R с folderAccess папки F, без objectAccess камеры C; C вне F — вход actAs пользователем R: C не видна.
	// 2. Добавить C в F (PATCH членства) — C видна тому же пользователю.
}

// В истории и ответах нет паролей и их производных (П-32-5).
func TestAccessNoPasswordsInHistoryOrResponses(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X15")
	s.reset(t)
	// 1. applyAccess с паролем-меткой.
	// 2. Ни ответ, ни GET /access, /access/users, /access/history, ни журналы экземпляров не содержат метку.
}

// Пороги раздела 5 на поддельном NGP, one-domain.
func TestAccessLatency(t *testing.T) {
	s := standFromEnv(t)
	a13Pending(t, "X14, X15")
	s.reset(t)
	timed(t, "GET /access", 300*time.Millisecond, func() { getAccess(t, s.a) })
	// GET /access/users?limit=100 ≤ 300 мс; GET /access/roles/{id}/objects ≤ 300 мс;
	// applyAccess 5 изменений без паролей и объектов ≤ 1 с; dryRun ≤ 500 мс;
	// от applyAccess на A до entity.changed в потоке B ≤ 3 с.
}
