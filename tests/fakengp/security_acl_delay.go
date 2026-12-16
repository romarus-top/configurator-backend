package fakengp

import "time"

type pendingACL struct {
	at    time.Time
	apply func()
}

// NGP: ../ngp.axxon/BL/NativeBL/ConfigSnapshot.cpp:169-219 — распространение ACL можно задержать
// после публикации события пакета. Очередь сохраняет порядок записей и сбрасывается вместе с набором.
func (s *Server) applyACLLocked(apply func()) {
	s.control.mu.Lock()
	delay := s.control.aclDelay
	s.control.mu.Unlock()
	sec := s.security
	if delay == 0 && len(sec.pendingACL) == 0 {
		apply()
		return
	}
	at := time.Now().Add(delay)
	if len(sec.pendingACL) != 0 {
		last := sec.pendingACL[len(sec.pendingACL)-1].at
		if last.After(at) {
			at = last
		}
	}
	sec.pendingACL = append(sec.pendingACL, pendingACL{at: at, apply: apply})
	if len(sec.pendingACL) == 1 {
		s.scheduleACLLocked(sec)
	}
}

func (s *Server) scheduleACLLocked(sec *securityState) {
	time.AfterFunc(time.Until(sec.pendingACL[0].at), func() {
		s.mu.Lock()
		if s.security != sec {
			s.mu.Unlock()
			return
		}
		now := time.Now()
		for len(sec.pendingACL) != 0 && !now.Before(sec.pendingACL[0].at) {
			sec.pendingACL[0].apply()
			sec.pendingACL[0] = pendingACL{}
			sec.pendingACL = sec.pendingACL[1:]
		}
		if len(sec.pendingACL) != 0 {
			s.scheduleACLLocked(sec)
		}
		s.mu.Unlock()
		s.scheduleReplicaSync()
	})
}
