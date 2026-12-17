package live

import (
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
)

// observed собирает копии событий из Options.Observe.
type observed struct {
	mu     sync.Mutex
	events []ngp.Event
	audits int
}

func (o *observed) observe(ev ngp.Event) { o.mu.Lock(); o.events = append(o.events, ev); o.mu.Unlock() }
func (o *observed) audit()               { o.mu.Lock(); o.audits++; o.mu.Unlock() }

func (o *observed) take() []ngp.Event {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.events
	o.events = nil
	return out
}

func (o *observed) auditCount() int { o.mu.Lock(); defer o.mu.Unlock(); return o.audits }

func newObservedRig(t *testing.T) (*rig, *observed) {
	obs := &observed{}
	r := newRigWith(t, 1, func(o *Options) {
		o.Observe = obs.observe
		o.OnAudit = obs.audit
		o.Silence = time.Hour // часы двигаются минутами без пульса
	})
	r.send(ngp.Event{Kind: ngp.KindResync})
	r.waitRebuilds(2)
	return r, obs
}

// ФВ-6: фильтру видимости уходят копии 44, 80 и 21, остальные события — нет.
func TestObserveGetsConfigSharedAndArm(t *testing.T) {
	r, obs := newObservedRig(t)
	sent := []ngp.Event{
		{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "hosts/Node1/DeviceIpint.1", Action: ngp.ActionChanged},
		{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "security", Action: ngp.ActionChanged},
		{Kind: ngp.KindArm, Source: ngp.SourceArm, Name: cameraAP, Action: ngp.ArmPrivate, Login: "owner"},
	}
	r.send(ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: cameraAP, Link: "offline"})
	r.send(ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: cameraAP, Action: ngp.ActionChanged})
	for _, ev := range sent {
		r.send(ev)
	}
	r.settle()
	got := obs.take()
	if len(got) != len(sent) {
		t.Fatalf("Observe получил %+v, ожидали %+v", got, sent)
	}
	for i := range sent {
		if got[i].Source != sent[i].Source || got[i].Name != sent[i].Name || got[i].Login != sent[i].Login {
			t.Fatalf("событие %d: %+v, ожидали %+v", i, got[i], sent[i])
		}
	}
}

// ФВ-6, К-14: сверка видимости — раз в Audit, даже если пересборки сбрасывают таймер наблюдателя.
func TestOnAuditEveryAuditDespiteRebuilds(t *testing.T) {
	r, obs := newObservedRig(t)
	rebuilds := 2
	for range 3 {
		// Событие вне Refresh — пересборка после Debounce; она переставляет таймер сверки индекса.
		r.clock.Advance(4 * time.Minute)
		r.send(ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Action: ngp.ActionChanged})
		r.settle()
		r.clock.Advance(DefaultDebounce)
		rebuilds++
		r.waitRebuilds(rebuilds)
	}
	// Прошло 12 мин 0,9 с: сверка видимости должна была сработать один раз.
	waitFor3s(t, func() bool { return obs.auditCount() == 1 })
	// Поддельные часы срабатывают на Advance, поэтому следующий срок — 10 мин от сработавшего Advance.
	r.clock.Advance(DefaultAudit)
	waitFor3s(t, func() bool { return obs.auditCount() == 2 })
}
