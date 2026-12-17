package visibility

import (
	"context"
	"slices"
	"strings"

	"configurator-backend/internal/ngp"
)

// Observe принимает копию события 44, 80 или 21 из живой подписки (live.Options.Observe; план ФВ-1,
// решение 4). Событие 44 с пакетом устройства перечитывает AP его каналов во всех наборах; пакет
// не устройства (хранилище, детектор) ResetDevice пропускает: у него нет каналов. Событие 80 заново
// читает глобальные права и AP всех наборов: NGP не называет в нём роль
// (docs/dev-notes/ngp-ответы-видимость-1.md). Тип 21 обновляет частную охрану.
func (s *Store) Observe(ev ngp.Event) {
	switch {
	case ev.Kind == ngp.KindConfig && ev.Source == ngp.SourceConfig && ev.Name != "":
		s.ResetDevice(ev.Name)
	case ev.Kind == ngp.KindConfig && ev.Source == ngp.SourceShared:
		s.ResetAll()
	case ev.Kind == ngp.KindArm && ev.Name != "":
		s.ArmChanged(ev.Name, ev.Action, ev.Login)
	}
}

// Audit — сверка раз в 10 мин (live.Options.OnAudit, К-14): ловит события, потерянные очередью NGP.
func (s *Store) Audit() { s.ResetAll() }

// Stream возвращает фильтр открытого потока SSE. В отличие от For, у неограниченного набора фильтр
// не пустой: он читает текущее состояние набора на каждом вызове, поэтому после отзыва
// неограниченного права поток начинает отсекать скрытое без переоткрытия.
func (s *Store) Stream(ctx context.Context, session ngp.Session) (func(uid string) bool, error) {
	if _, err := s.For(ctx, session); err != nil {
		return nil, err
	}
	key := setKey(session.RoleIDs)
	return func(uid string) bool { return s.visible(key, session, uid, false) }, nil
}

func setKey(roleIDs []string) string {
	roles := slices.Clone(roleIDs)
	slices.Sort(roles)
	return strings.Join(roles, ",")
}
