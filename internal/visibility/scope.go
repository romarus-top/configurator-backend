package visibility

import (
	"slices"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

func (s *Store) visible(key string, session ngp.Session, uid string, readOnly bool) bool {
	idx := s.source.Current()
	if idx == nil {
		return false
	}
	s.mu.RLock()
	set := s.sets[key]
	if set == nil {
		s.mu.RUnlock()
		s.restore(key, session)
		return false
	}
	if set.view == nil {
		s.mu.RUnlock()
		return false
	}
	if set.view.unrestricted {
		s.mu.RUnlock()
		return !readOnly
	}

	visible, readonly, pending := s.objectVisibility(idx, set, session.UserID, uid)
	s.mu.RUnlock()
	if pending {
		s.mu.Lock()
		if s.sets[key] == set {
			s.requestScan(set, idx)
			s.startRead(set)
			if user := set.users[session.UserID]; user != nil {
				session = user.session
			}
			s.readPrivate(set, session)
		}
		s.mu.Unlock()
	}
	if readOnly {
		return readonly
	}
	return visible
}

// objectVisibility проходит по связям индекса под mu. pending запускает чтение неизвестной AP.
func (s *Store) objectVisibility(idx *index.Index, set *roleSet, userID, uid string) (visible, readOnly, pending bool) {
	entry, err := idx.Get(uid)
	if err != nil {
		device := uid
		if catalog := s.catalog.Load(); catalog != nil {
			if raw := catalog.devices[uid]; raw != "" {
				device = raw
			}
		}
		// Устройство правится, если правится хотя бы один его видимый канал; с одними R-каналами
		// оно R (матрица Н-77, docs/dev-notes/ngp-ответы-бд-5.md:36).
		info, _ := idx.Device(device)
		writable := false
		for _, channel := range info.Cameras {
			entry, err := idx.Get(channel)
			if err != nil {
				continue
			}
			form, known := s.cameraForm(set, userID, entry.NGPUID)
			pending = pending || !known
			visible = visible || form == ngp.FormFull || form == ngp.FormReadOnly
			writable = writable || form == ngp.FormFull
		}
		return visible, visible && !writable, pending
	}

	archive := entry.Kind == "storage"
	switch entry.Kind {
	case "domain", "server", "folder":
		return true, false, false
	case "archive.local", "volume":
		return set.view.archives, false, false
	case "storage":
		if !set.view.archives {
			return false, false, false
		}
	}
	// Видеоканал задаёт форму и для своих потомков, включая детекторы нескольких уровней.
	for entry.Kind != "camera" {
		if entry.ParentID == "" {
			return archive, false, false
		}
		entry, err = idx.Get(entry.ParentID)
		if err != nil {
			return archive, false, false
		}
	}
	form, known := s.cameraForm(set, userID, entry.NGPUID)
	return archive || form == ngp.FormFull || form == ngp.FormReadOnly, form == ngp.FormReadOnly, !known
}

func (s *Store) cameraForm(set *roleSet, userID, ap string) (ngp.UnitForm, bool) {
	if arm := s.arms[ap]; arm != nil {
		if user := set.users[userID]; user != nil {
			result := user.forms[ap]
			if result.arm == arm {
				return result.form, true
			}
		}
		return ngp.FormUnknown, false
	}
	return setForm(set, ap)
}

// restore возвращает вытесненный набор для долгоживущего предиката (поток SSE): пока набор
// читается заново, предикат скрывает всё. Чтение идёт последним сеансом пользователя этого набора.
func (s *Store) restore(key string, session ngp.Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sets[key] != nil || s.ctx.Err() != nil {
		return
	}
	set := s.addSet(key, slices.Clone(session.RoleIDs), session)
	slices.Sort(set.roles)
	s.startRead(set)
}
