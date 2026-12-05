package fakengp

// Крючки для тестов гонок хода поиска: вызываются только из *_test.go.

// SetDiscoveryAfterSnapshot вызывает fn после снимка, который поток хода отправит клиенту.
func SetDiscoveryAfterSnapshot(s *Server, fn func(node string)) {
	s.discovery.mu.Lock()
	defer s.discovery.mu.Unlock()
	s.discovery.afterSnapshot = fn
}

// FinishDiscoveryNow завершает ход узла как предел: COMPLETED без новых находок.
func FinishDiscoveryNow(s *Server, node string) {
	s.discovery.mu.Lock()
	generation := s.discovery.nodeLocked(node).generation
	s.discovery.mu.Unlock()
	s.discovery.finishLimit(node, generation)
}
