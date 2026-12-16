package visibility

import (
	"context"
	"slices"

	"configurator-backend/internal/ngp"
)

// Ссылка на состояние охраны позволяет отсеять ответ на чтение до смены охраны.
type privateArm struct {
	login string
}

type privateForm struct {
	arm  *privateArm
	form ngp.UnitForm
}

type privateUser struct {
	session ngp.Session
	forms   map[string]privateForm
	stop    context.CancelFunc
}

// ArmChanged обновляет частную охрану камеры. NGP определяет форму отдельно для каждого логина.
func (s *Store) ArmChanged(ap, state, login string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.arms[ap]
	if state == ngp.ArmPrivate {
		if previous != nil && previous.login == login {
			return
		}
		s.arms[ap] = &privateArm{login: login}
	} else {
		if previous == nil {
			return
		}
		delete(s.arms, ap)
	}
	for _, set := range s.sets {
		if set.view == nil || !set.view.unrestricted {
			if set.view != nil {
				delete(set.view.forms, ap)
			}
			if state != ngp.ArmPrivate {
				s.markDirty(set, []string{ap})
				s.startRead(set)
				for _, user := range set.users {
					delete(user.forms, ap)
				}
				if len(s.arms) == 0 {
					s.clearPrivate(set)
				}
			}
			s.refreshPrivate(set)
		}
	}
}

func (s *Store) clearPrivate(set *roleSet) {
	for _, user := range set.users {
		if user.stop != nil {
			user.stop()
		}
	}
	set.users = nil
}

func (s *Store) invalidatePrivate(set *roleSet) {
	users := set.users
	s.clearPrivate(set)
	for _, user := range users {
		s.readPrivate(set, user.session)
	}
}

func (s *Store) refreshPrivate(set *roleSet) {
	for _, user := range set.users {
		s.readPrivate(set, user.session)
	}
}

// readPrivate вызывается под mu. У каждого пользователя своё чтение и свои формы.
func (s *Store) readPrivate(set *roleSet, session ngp.Session) {
	if session.UserID == "" || len(s.arms) == 0 || set.view == nil || set.view.unrestricted || s.ctx.Err() != nil {
		return
	}
	idx := s.source.Current()
	if idx == nil {
		return
	}
	user := set.users[session.UserID]
	if user == nil {
		user = &privateUser{forms: make(map[string]privateForm)}
		if set.users == nil {
			set.users = make(map[string]*privateUser)
		}
		set.users[session.UserID] = user
	}
	if user.session.ExpiresAt.Compare(session.ExpiresAt) <= 0 {
		user.session = session
	}
	if user.stop != nil {
		return
	}
	var aps []string
	arms := make(map[string]*privateArm)
	for ap, arm := range s.arms {
		if user.forms[ap].arm == arm {
			continue
		}
		if camera, ok := idx.ByNGP(ap); !ok || camera.Kind != "camera" {
			continue
		}
		aps = append(aps, ap)
		arms[ap] = arm
	}
	if len(aps) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	user.stop = cancel
	userID := session.UserID
	go func() {
		defer cancel()
		forms := s.readForms(ctx, aps, func(batch []string) ([]string, string) {
			s.mu.RLock()
			defer s.mu.RUnlock()
			batch = slices.DeleteFunc(batch, func(ap string) bool { return s.arms[ap] != arms[ap] })
			return batch, user.session.Token
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		user.stop = nil
		if ctx.Err() != nil || s.sets[set.key] != set || set.users[userID] != user {
			return
		}
		for ap, form := range forms {
			if s.arms[ap] == arms[ap] {
				user.forms[ap] = privateForm{arm: arms[ap], form: form}
			}
		}
		s.readPrivate(set, user.session)
	}()
}
