package visibility_test

import (
	"context"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

// ФВ-6, решение 4: событие 44 с пакетом устройства перечитывает только AP каналов этого устройства.
func TestObserveConfigReadsOnlyDeviceChannels(t *testing.T) {
	calls := make(chan []string, 8)
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		calls <- slices.Clone(aps)
		return full(ctx, aps, mask)
	}}, testIndex(t), 64)
	for _, user := range []ngp.Session{session("a", "role-a"), session("b", "role-b")} {
		ready(t, store, user)
		receive(t, calls)
	}
	store.Observe(ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "hosts/Node1/MultimediaStorage.A", Action: ngp.ActionChanged})
	store.Observe(ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "device-b", Action: ngp.ActionChanged})
	for range 2 {
		aps := receive(t, calls)
		slices.Sort(aps)
		if !slices.Equal(aps, []string{apB, apC}) {
			t.Fatalf("по 44 перечитаны AP %v", aps)
		}
	}
	select {
	case aps := <-calls:
		t.Fatalf("лишнее чтение AP %v", aps)
	case <-time.After(50 * time.Millisecond):
	}
}

// ФВ-6, решение 4: событие 80 заново читает глобальные права всех наборов; прежняя область действует (В-180).
func TestObserveSharedRereadsAllSets(t *testing.T) {
	var globals, reads atomic.Int32
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			globals.Add(1)
			return nil, nil
		},
		units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
			reads.Add(1)
			return full(ctx, aps, mask)
		},
	}, testIndex(t), 64)
	a, b := session("a", "role-a"), session("b", "role-b")
	ready(t, store, a)
	ready(t, store, b)
	waitFor(t, func() bool { return reads.Load() == 2 })
	store.Observe(ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "security", Action: ngp.ActionChanged})
	waitFor(t, func() bool { return globals.Load() == 4 && reads.Load() == 4 })
	for _, user := range []ngp.Session{a, b} {
		if _, err := store.For(t.Context(), user); err != nil {
			t.Fatalf("после 80 набор %s ответил %v, ожидали прежнюю область", user.UserID, err)
		}
	}
}

// ФВ-6: сверка (OnAudit) делает то же, что 80, — для всех наборов.
func TestAuditRereadsAllSets(t *testing.T) {
	var globals atomic.Int32
	store := newStore(t, readers{
		global: func(context.Context, []string) (map[string]ngp.GlobalPermissions, error) {
			globals.Add(1)
			return nil, nil
		},
		units: full,
	}, testIndex(t), 64)
	ready(t, store, session("a", "role-a"))
	ready(t, store, session("b", "role-b"))
	store.Audit()
	waitFor(t, func() bool { return globals.Load() == 4 })
}

// ФВ-6: частная охрана из типа 21 доходит до Store — камера видна только владельцу.
func TestObserveArmPrivate(t *testing.T) {
	// Как NGP при MONITORING_ON_PROTECTION: форма зависит от логина только под частной охраной.
	var private atomic.Bool
	store := newStore(t, readers{global: restricted, units: func(ctx context.Context, aps []string, mask int32) (ngp.APResult, error) {
		return result(aps, func(ap string) ngp.UnitForm {
			if ap == apA && private.Load() && token(ctx) != "owner" {
				return ngp.FormOpaque
			}
			return ngp.FormFull
		}), nil
	}}, testIndex(t), 64)
	owner := ready(t, store, session("owner", "operator"))
	other := ready(t, store, session("other", "operator"))
	camera := extid.FromNGP(apA)
	waitFor(t, func() bool { return owner.Visible(camera) && other.Visible(camera) })
	private.Store(true)
	store.Observe(ngp.Event{Kind: ngp.KindArm, Source: ngp.SourceArm, Name: apA, Action: ngp.ArmPrivate, Login: "owner"})
	waitFor(t, func() bool { return owner.Visible(camera) && !other.Visible(camera) })
	private.Store(false)
	store.Observe(ngp.Event{Kind: ngp.KindArm, Source: ngp.SourceArm, Name: apA, Action: ngp.Disarm})
	waitFor(t, func() bool { return other.Visible(camera) })
}

// ФВ-6: поток SSE неограниченного набора после отзыва права фильтрует по новому набору.
func TestStreamFollowsUnrestrictedRevocation(t *testing.T) {
	var unrestricted atomic.Bool
	unrestricted.Store(true)
	store := newStore(t, readers{
		global: func(_ context.Context, roles []string) (map[string]ngp.GlobalPermissions, error) {
			if unrestricted.Load() {
				return map[string]ngp.GlobalPermissions{roles[0]: {UnrestrictedAccess: ngp.UnrestrictedYes}}, nil
			}
			return nil, nil
		},
		units: func(_ context.Context, aps []string, _ int32) (ngp.APResult, error) {
			return result(aps, func(ap string) ngp.UnitForm {
				if ap == apA {
					return ngp.FormOpaque
				}
				return ngp.FormFull
			}), nil
		},
	}, testIndex(t), 64)
	user := session("a", "role")
	var visible func(string) bool
	waitFor(t, func() bool {
		var err error
		visible, err = store.Stream(t.Context(), user)
		if err != nil {
			checkUnavailable(t, err)
		}
		return err == nil
	})
	camera, other := extid.FromNGP(apA), extid.FromNGP(apB)
	if visible == nil || !visible(camera) || !visible(other) {
		t.Fatal("поток неограниченного набора должен видеть все камеры")
	}
	unrestricted.Store(false)
	store.ResetAll()
	waitFor(t, func() bool { return !visible(camera) && visible(other) })
}

// ФВ-6: поток переживает вытеснение своего набора — предикат возвращает набор и дожидается чтения.
func TestStreamSurvivesEviction(t *testing.T) {
	store := newStore(t, readers{global: restricted, units: full}, testIndex(t), 1)
	a := session("a", "role-a")
	var visible func(string) bool
	waitFor(t, func() bool {
		var err error
		visible, err = store.Stream(t.Context(), a)
		return err == nil
	})
	camera := extid.FromNGP(apA)
	waitFor(t, func() bool { return visible(camera) })
	ready(t, store, session("b", "role-b")) // предел 1 вытесняет набор потока
	waitFor(t, func() bool { return visible(camera) })
}
