package discovery

import (
	"slices"
	"time"

	"configurator-backend/internal/sse"
)

func startedKey(doc document) string {
	if doc.StartedAt == nil {
		return ""
	}
	return doc.StartedAt.UTC().Format(time.RFC3339Nano)
}

func finalState(state string) bool { return state == "done" || state == "stopped" }

func (s *Service) primeStarted(doc document) {
	key := domainKey(Domain{UID: doc.DomainID, NGPUID: doc.DomainNGP})
	s.mu.Lock()
	s.primed = true
	s.events[key] = eventState{
		present: true, startedAt: startedKey(doc), state: doc.State,
		candidates: map[string]bool{}, finished: false,
	}
	s.mu.Unlock()
}

// publishDocument — единственный путь событий поиска: владелец зовёт его после CAS,
// остальные экземпляры — после чтения разницы документа.
func (s *Service) publishDocument(domain Domain, doc document, initial bool) {
	key := domainKey(domain)
	messages := []sse.Message{}
	s.mu.Lock()
	previous, exists := s.events[key]
	newRun := exists && doc.State == "searching" &&
		(finalState(previous.state) || previous.startedAt != startedKey(doc))
	if !exists || newRun {
		previous = eventState{present: true, candidates: map[string]bool{}}
	}
	if previous.candidates == nil {
		previous.candidates = map[string]bool{}
	}
	baseline := initial && !exists && finalState(doc.State)
	if baseline {
		for _, candidate := range doc.Candidates {
			previous.candidates[candidate.ID] = true
		}
		previous.finished = true
	} else {
		for _, stored := range doc.Candidates {
			if previous.candidates[stored.ID] {
				continue
			}
			previous.candidates[stored.ID] = true
			if slices.Contains(doc.Taken, stored.ID) {
				continue
			}
			candidate := stored.Candidate
			candidate.Node = ""
			messages = append(messages, sse.Message{
				"type": "discovery.progress", "kind": "discovery", "entityId": domain.UID,
				"payload": map[string]any{"progress": doc.Progress, "candidate": candidate},
			})
		}
		if finalState(doc.State) && !previous.finished {
			previous.finished = true
			messages = append(messages, sse.Message{
				"type": "discovery.finished", "kind": "discovery", "entityId": domain.UID,
				"payload": map[string]any{"state": doc.State, "progress": doc.Progress},
			})
		}
	}
	previous.present = true
	previous.startedAt = startedKey(doc)
	previous.state = doc.State
	s.events[key] = previous
	s.mu.Unlock()
	for _, msg := range messages {
		s.publish("", msg)
	}
}
