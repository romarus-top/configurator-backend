package scenarios

// Сценарии фильтра видимости ФВ-1 (план docs/plans/ФВ-1-фильтр-видимости.md, раздел 4.3):
// visibility_two_sets — два набора ролей на обоих экземплярах (скрыт / только чтение / запись);
// visibility_revoke — сброс по событиям 44 и 80 при открытом потоке SSE на двух экземплярах.
// Права меняют внутренние ручки безопасности подделки (/control/internal/security/*): они вызывают
// те же методы SecurityService, что и gRPC, и шлют события 44 и 80 (ФВ-3). Учётку запроса меняет
// POST /test/act-as: её читают оба экземпляра из состояния стенда.

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	roleGuardID   = "80000004-0000-4000-8000-000000000000" // «Охрана» набора one-domain: guard1
	cameraArchive = "30000041-0000-4000-8000-000000000000" // ONLY_ARCHIVE у «Охраны» после grantGuard — только чтение
	cameraMeeting = "30000043-0000-4000-8000-000000000000" // «Переговорная» — запись
	detectorMain  = "30000016-0000-4000-8000-000000000000" // детектор камеры cameraUID
	// revokeDeadline — порог раздела 5 плана: сброс по 44 до первого чтения с новым ACL ≤ 5 с.
	revokeDeadline = 5 * time.Second
)

// securityRPC вызывает метод SecurityService подделки в обход проверки прав (тело — protojson).
func (s stand) securityRPC(t *testing.T, method string, body any) []byte {
	t.Helper()
	return mustDo(t, http.MethodPost, s.control+"/control/internal/security/"+method, body, http.StatusOK)
}

// grantGuard даёт «Охране» барьер DEVICES_SETUP и доступ по умолчанию FULL, затем объектные
// права: cameraUID — FORBID, cameraArchive — ONLY_ARCHIVE, cameraMeeting — FULL. Без DEVICES_SETUP
// NGP не отдаёт каналов вовсе (docs/dev-notes/ngp-ответы-бд-5.md:232).
func (s stand) grantGuard(t *testing.T) {
	t.Helper()
	var current struct {
		Permissions map[string]map[string]any `json:"permissions"`
	}
	raw := s.securityRPC(t, "list-global", map[string]any{"roleIds": []string{roleGuardID}})
	if err := json.Unmarshal(raw, &current); err != nil {
		t.Fatalf("list-global: %v: %s", err, raw)
	}
	global := current.Permissions[roleGuardID]
	if global == nil {
		t.Fatalf("list-global: нет прав «Охраны»: %s", raw)
	}
	features, _ := global["featureAccess"].([]any)
	if !slices.Contains(features, any("FEATURE_ACCESS_DEVICES_SETUP")) {
		features = append(features, "FEATURE_ACCESS_DEVICES_SETUP")
	}
	s.securityRPC(t, "set-global", map[string]any{"permissions": map[string]any{roleGuardID: map[string]any{
		"featureAccess": features, "defaultCameraAccess": "CAMERA_ACCESS_FULL",
	}}})
	s.setCameraAccess(t, map[string]string{
		cameraUID: "CAMERA_ACCESS_FORBID", cameraArchive: "CAMERA_ACCESS_ONLY_ARCHIVE", cameraMeeting: "CAMERA_ACCESS_FULL",
	})
}

// setCameraAccess пишет объектные права «Охраны» на камеры (точка доступа камеры подделки — её uid).
func (s stand) setCameraAccess(t *testing.T, access map[string]string) {
	t.Helper()
	s.securityRPC(t, "set-object", map[string]any{"roleToPermissions": map[string]any{
		roleGuardID: map[string]any{"cameraAccess": access},
	}})
}

func (s stand) actAs(t *testing.T, login string) {
	t.Helper()
	mustDo(t, http.MethodPost, s.a+"/test/act-as", map[string]any{"login": login}, http.StatusOK)
}

// unitStatus читает GET /units/{uid}; 503 (набор ролей ещё читается) повторяет до 10 с.
func unitStatus(t *testing.T, base, uid string) (int, unitView) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, raw := do(t, http.MethodGet, base+"/units/"+uid, nil)
		if code == http.StatusServiceUnavailable && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		var unit unitView
		if code == http.StatusOK {
			if err := json.Unmarshal(raw, &unit); err != nil {
				t.Fatalf("GET /units/%s: %v", uid, err)
			}
		}
		return code, unit
	}
}

type visibilityWant struct {
	uid      string
	code     int
	writable bool // при 200: непустой writable
}

// mentions — сообщение потока называет uid в любом поле.
func mentions(uid string) func(message) bool {
	return func(m message) bool {
		raw, _ := json.Marshal(m.Data)
		return strings.Contains(string(raw), uid)
	}
}

// none — за d в поток не приходит сообщение, подходящее под match.
func (s *stream) none(t *testing.T, d time.Duration, what string, match func(message) bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return
		}
		select {
		case m, ok := <-s.messages:
			if !ok {
				t.Fatalf("поток %s закрыт", s.name)
			}
			if match(m) {
				t.Fatalf("поток %s: %s: %s", s.name, what, m)
			}
		case <-time.After(left):
			return
		}
	}
}

func checkVisibility(t *testing.T, label, base string, wants []visibilityWant) {
	t.Helper()
	for _, w := range wants {
		code, unit := unitStatus(t, base, w.uid)
		if code != w.code {
			t.Errorf("%s: GET /units/%s = %d, ожидали %d", label, w.uid, code, w.code)
			continue
		}
		if code == http.StatusOK && (len(unit.Writable) > 0) != w.writable {
			t.Errorf("%s: /units/%s writable=%v, ожидали непустой=%v", label, w.uid, unit.Writable, w.writable)
		}
	}
}

// visibility_two_sets: «Охрана» (guard1) и «Пусконаладчик» (commissioning) — два набора ролей
// на обоих экземплярах. У «Охраны» камера cameraUID и её детектор скрыты, cameraArchive видна
// без записи, cameraMeeting — с записью; «Пусконаладчик» видит cameraUID.
func TestVisibilityTwoSets(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	s.grantGuard(t)

	s.actAs(t, "guard1")
	operator := []visibilityWant{
		{uid: cameraUID, code: http.StatusNotFound},
		{uid: detectorMain, code: http.StatusNotFound},
		{uid: cameraArchive, code: http.StatusOK, writable: false},
		{uid: cameraMeeting, code: http.StatusOK, writable: true},
	}
	for base, label := range map[string]string{s.a: "A guard1", s.b: "B guard1"} {
		checkVisibility(t, label, base, operator)
	}
	// Чтение скрытого uid не пересобирает общий индекс токеном пользователя: раньше промах GET /units/{uid}
	// перечитывал домен сеансом запроса, и через ~1 с общий индекс терял камеры вне ListCameras guard1.
	time.Sleep(1500 * time.Millisecond)
	for base, label := range map[string]string{s.a: "A guard1 повторно", s.b: "B guard1 повторно"} {
		checkVisibility(t, label, base, operator)
	}

	s.actAs(t, "commissioning")
	for base, label := range map[string]string{s.a: "A commissioning", s.b: "B commissioning"} {
		checkVisibility(t, label, base, []visibilityWant{{uid: cameraUID, code: http.StatusOK, writable: true}})
	}
}

// visibility_revoke: открытый поток на обоих экземплярах; запрет камеры событием 44 скрывает её
// в чтении обоих экземпляров за 5 с, и правка скрытой камеры в поток не попадает; возврат права
// показывает её снова. Затем событие 80 (снят барьер DEVICES_SETUP) скрывает все камеры.
func TestVisibilityRevoke(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })
	s.grantGuard(t)
	s.actAs(t, "guard1")
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, revokeDeadline, label+": камера не видна после выдачи прав", func() bool {
			code, unit := unitStatus(t, base, cameraMeeting)
			return code == http.StatusOK && len(unit.Writable) > 0
		})
	}
	streamA, _ := openStream(t, "A", s.a, "watch="+cameraMeeting, "")
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraMeeting, "")

	// Событие 44: запрет камеры.
	start := time.Now()
	s.setCameraAccess(t, map[string]string{cameraMeeting: "CAMERA_ACCESS_FORBID"})
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, revokeDeadline, label+": камера не скрылась после запрета (событие 44)", func() bool {
			code, _ := unitStatus(t, base, cameraMeeting)
			return code == http.StatusNotFound
		})
		t.Logf("%s: камера скрыта через %s", label, time.Since(start).Round(time.Millisecond))
	}
	s.edit(t, map[string]any{"op": "rename", "uid": cameraMeeting, "name": "Переговорная скрытая " + time.Now().Format("150405.000")})
	// Сообщение о скрытой камере не доходит; tree.changed её папок без uid камеры — допустимо (К-65).
	for _, st := range []*stream{streamA, streamB} {
		st.none(t, 2*time.Second, "сообщение о скрытой камере", mentions(cameraMeeting))
	}

	// Событие 44: право возвращено.
	start = time.Now()
	s.setCameraAccess(t, map[string]string{cameraMeeting: "CAMERA_ACCESS_FULL"})
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, revokeDeadline, label+": камера не показалась после возврата права (событие 44)", func() bool {
			code, _ := unitStatus(t, base, cameraMeeting)
			return code == http.StatusOK
		})
		t.Logf("%s: камера видна через %s", label, time.Since(start).Round(time.Millisecond))
	}
	name := "Переговорная видимая " + time.Now().Format("150405.000")
	s.edit(t, map[string]any{"op": "rename", "uid": cameraMeeting, "name": name})
	deadline := time.Now().Add(eventDeadline)
	streamA.waitFor(t, deadline, "entity.changed видимой камеры", entityChanged(cameraMeeting))
	streamB.waitFor(t, deadline, "entity.changed видимой камеры", entityChanged(cameraMeeting))

	// Событие 80: снят барьер DEVICES_SETUP — «Охрана» не видит ни одной камеры (как NGP).
	s.securityRPC(t, "set-global", map[string]any{"permissions": map[string]any{roleGuardID: map[string]any{
		"featureAccess": []string{"FEATURE_ACCESS_WEB_UI_LOGIN"},
	}}})
	start = time.Now()
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		eventually(t, revokeDeadline, label+": камеры видны после снятия DEVICES_SETUP (событие 80)", func() bool {
			code, _ := unitStatus(t, base, cameraMeeting)
			return code == http.StatusNotFound
		})
		t.Logf("%s: камеры скрыты через %s после события 80", label, time.Since(start).Round(time.Millisecond))
	}
}
