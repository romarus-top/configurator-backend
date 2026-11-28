package fakengp_test

import (
	"net/http"
	"testing"
	"time"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// В1 (docs/plans/С-ADR-024.md, раздел 2.1): задержка событий подписки — средство сценариев гонки
// «записал на A — проверил на B», а не поведение NGP. Пульс не задерживается, порядок сохраняется.
func TestEventDelayHoldsEventsButNotHeartbeat(t *testing.T) {
	const delay = 150 * time.Millisecond
	n := newNotifierEnvWithOptions(t, fakengp.Options{EventDelay: delay})
	stream, _ := n.pull(t, "delay", includeConfig())
	n.awaitActive(t, "delay", includeConfig())

	published := time.Now()
	n.server.PublishEvent(testEvent("first", eventspb.EEventType_ET_ConfigChangedEvent))
	n.server.PublishEvent(testEvent("second", eventspb.EEventType_ET_ConfigChangedEvent))

	heartbeats := 0
	var names []string
	for len(names) < 2 {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if len(packet.GetItems()) == 0 {
			if len(names) == 0 {
				heartbeats++
			}
			continue
		}
		if len(names) == 0 {
			if elapsed := time.Since(published); elapsed < delay {
				t.Fatalf("первое событие через %v, ждали не раньше %v", elapsed, delay)
			}
		}
		names = append(names, packet.GetItems()[0].GetEventName())
	}
	if names[0] != "first" || names[1] != "second" {
		t.Fatalf("порядок событий = %v, want [first second]", names)
	}
	// Пульс 15 мс: за 150 мс задержки должно прийти несколько пустых пакетов.
	if heartbeats < 2 {
		t.Fatalf("пульсов до события = %d, ждали не меньше 2: пульс задерживается", heartbeats)
	}
}

// POST /control/events/delay {"delayMs": 0…60000} задаёт задержку; POST /control/reset сбрасывает её в 0.
func TestControlEventsDelayAndReset(t *testing.T) {
	n := loadedNotifierEnv(t)
	h := n.server.ControlHandler()
	for _, body := range []string{`{}`, `{"delayMs":-1}`, `{"delayMs":60001}`, `не json`} {
		if rec := postControlPath(t, h, "/control/events/delay", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("delay %s: %d, want 400", body, rec.Code)
		}
	}
	const delay = 200 * time.Millisecond
	if rec := postControlPath(t, h, "/control/events/delay", `{"delayMs":200}`); rec.Code != http.StatusOK {
		t.Fatalf("delay: %d %s", rec.Code, rec.Body)
	}
	stream, _ := n.pull(t, "delay-control", includeConfig())
	n.awaitActive(t, "delay-control", includeConfig())
	published := time.Now()
	n.server.PublishEvent(testEvent("late", eventspb.EEventType_ET_ConfigChangedEvent))
	if ev := nextEvent(t, stream); ev.GetEventName() != "late" {
		t.Fatalf("событие = %q, want late", ev.GetEventName())
	}
	if elapsed := time.Since(published); elapsed < delay {
		t.Fatalf("событие через %v, ждали не раньше %v", elapsed, delay)
	}

	if rec := postControlPath(t, h, "/control/reset", `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	stream, _ = n.pull(t, "delay-after-reset", includeConfig())
	n.awaitActive(t, "delay-after-reset", includeConfig())
	published = time.Now()
	n.server.PublishEvent(testEvent("prompt", eventspb.EEventType_ET_ConfigChangedEvent))
	if ev := nextEvent(t, stream); ev.GetEventName() != "prompt" {
		t.Fatalf("событие = %q, want prompt", ev.GetEventName())
	}
	if elapsed := time.Since(published); elapsed >= delay {
		t.Fatalf("после сброса событие через %v: задержка не сброшена", elapsed)
	}
}

// Ноль — прежнее поведение: событие уходит сразу, без ожидания пульса.
func TestControlEventsDelayZeroAccepted(t *testing.T) {
	n := loadedNotifierEnv(t)
	if rec := postControlPath(t, n.server.ControlHandler(), "/control/events/delay", `{"delayMs":0}`); rec.Code != http.StatusOK {
		t.Fatalf("delay 0: %d %s", rec.Code, rec.Body)
	}
}
