// Пакет scenarios — проверки плана 0.3 (раздел 4.3), которых нет в consolem: T-09, T-10 и разрыв
// подписки. Ходит к экземплярам A и B стенда make run2 напрямую, минуя чередователь: реестр
// clientId у каждого экземпляра свой (ADR-019). Запуск — make scenarios.
package scenarios

import (
	"net/http"
	"testing"
	"time"
)

// cameraUID — камера «Главный вход» набора one-domain; у поддельного NGP её точка доступа — тот же uid.
const cameraUID = "30000013-0000-4000-8000-000000000000"

// eventDeadline — порог T-09: событие NGP видно в потоке обоих экземпляров за 3 с (В-30).
const eventDeadline = 3 * time.Second

// heartbeat — пульс подписки поддельного NGP по умолчанию (tests/fakengp, Options.EventHeartbeat).
const heartbeat = 5 * time.Second

// T-09: правка через управление поддельного NGP видна в потоке обоих экземпляров за 3 с, а затем
// и в чтении. Экземпляры сообщениями не обмениваются: у каждого своя подписка.
func TestT09EditReachesBothInstances(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	streamA, _ := openStream(t, "A", s.a, "watch="+cameraUID, "")
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraUID, "")

	name := "Главный вход T-09 " + time.Now().Format("150405.000")
	start := time.Now()
	s.edit(t, map[string]any{"op": "rename", "uid": cameraUID, "name": name})
	deadline := start.Add(eventDeadline)
	streamA.waitFor(t, deadline, "entity.changed камеры", entityChanged(cameraUID))
	t.Logf("A: entity.changed через %s", time.Since(start).Round(time.Millisecond))
	streamB.waitFor(t, deadline, "entity.changed камеры", entityChanged(cameraUID))
	t.Logf("B: entity.changed через %s", time.Since(start).Round(time.Millisecond))

	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		if got := s.unitName(t, base, cameraUID); got != name {
			t.Errorf("%s: имя после события %q, want %q", label, got, name)
		}
	}
}

// T-10: clientId живёт только на своём экземпляре, а id сообщений одного экземпляра другой
// не понимает: PUT watch чужому экземпляру — 404, поток с чужим Last-Event-ID — stream.hello,
// затем stream.reset, досылки нет.
func TestT10ForeignClientIDAndLastEventID(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)

	streamA, helloA := openStream(t, "A", s.a, "", "")
	clientID, _ := helloA.Data["clientId"].(string)
	if clientID == "" {
		t.Fatalf("stream.hello без clientId: %s", helloA)
	}
	watch := map[string]any{"ids": []string{cameraUID}}
	mustDo(t, http.MethodPut, s.a+"/stream/"+clientID+"/watch", watch, http.StatusNoContent)
	mustDo(t, http.MethodPut, s.b+"/stream/"+clientID+"/watch", watch, http.StatusNotFound)
	streamA.cancel()

	streamB, helloB := openStream(t, "B", s.b, "", helloA.ID)
	if helloB.ID == helloA.ID {
		t.Fatalf("id сообщений экземпляров совпали (%s): чужой Last-Event-ID неотличим", helloA.ID)
	}
	reset := streamB.next(t, 2*time.Second)
	if reset.Type() != "stream.reset" {
		t.Fatalf("после stream.hello с чужим Last-Event-ID: %s, want stream.reset", reset)
	}
	streamB.quiet(t, time.Second)
}

// Разрыв подписки: правка, сделанная, пока события NGP недоступны, видна в потоке обоих экземпляров
// после переподключения — адаптер шлёт resync, живой индекс пересобирается и сверяет разницу.
func TestEditDuringSubscriptionBreak(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	streamA, _ := openStream(t, "A", s.a, "watch="+cameraUID, "")
	streamB, _ := openStream(t, "B", s.b, "watch="+cameraUID, "")

	const pause = 1500 * time.Millisecond
	mustDo(t, http.MethodPost, s.control+"/control/events/break", map[string]any{"ms": pause.Milliseconds()}, http.StatusOK)
	name := "Главный вход разрыв " + time.Now().Format("150405.000")
	start := time.Now()
	s.edit(t, map[string]any{"op": "rename", "uid": cameraUID, "name": name})
	if subs := s.subscriptions(t); len(subs) != 0 {
		t.Fatalf("правка ушла при живой подписке %v: разрыв не проверен", subs)
	}

	// Переподключение: задержка адаптера 0,5…30 с растёт вдвое, за паузу 1,5 с — до 4 с. resync
	// адаптер шлёт с первым пакетом открытого канала, а без кэшированных состояний это пульс —
	// до 5 с (у NGP тоже, ../ngp.axxon/BL/NativeBL/EventSupplier.cpp:127-130).
	deadline := start.Add(pause + 4*time.Second + heartbeat + eventDeadline)
	streamA.waitFor(t, deadline, "entity.changed после разрыва", entityChanged(cameraUID))
	t.Logf("A: entity.changed через %s после правки", time.Since(start).Round(time.Millisecond))
	streamB.waitFor(t, deadline, "entity.changed после разрыва", entityChanged(cameraUID))
	t.Logf("B: entity.changed через %s после правки", time.Since(start).Round(time.Millisecond))
	for base, label := range map[string]string{s.a: "A", s.b: "B"} {
		if got := s.unitName(t, base, cameraUID); got != name {
			t.Errorf("%s: имя после разрыва %q, want %q", label, got, name)
		}
	}
}
