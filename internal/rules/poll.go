package rules

import (
	"context"
	"sort"
	"sync"

	"configurator-backend/internal/index"
	"configurator-backend/internal/sse"
)

type eventLog struct {
	mu     sync.Mutex
	primed bool
	seen   map[string]string
	// mark — метка сброса стенда (ResetMarkKey) при последнем опросе.
	mark string
}

func newEventLog() *eventLog { return &eventLog{seen: map[string]string{}} }

// Poll поднимает версии после внешних правок и публикует разницу записей SharedKV между экземплярами.
func (s *Service) Poll(ctx context.Context, idx *index.Index) error {
	if err := s.SyncCatalog(ctx); err != nil {
		return err
	}
	records, macros, mark, err := s.snapshotMark(ctx, idx)
	if err != nil {
		return err
	}
	current := map[string]string{}
	for id, record := range records {
		if macros[id] != nil {
			current[id] = record.Version()
		}
	}
	type event struct {
		typeName string
		id       string
		version  string
	}
	events := []event{}
	s.events.mu.Lock()
	// Сменилась метка — разницу дал сброс стенда (очистка SharedKV или запись набора): журнал
	// грунтуется заново молча. Потокам сброс и так шлёт test.reset, и клиент перечитывает всё.
	if s.events.primed && mark == s.events.mark {
		for id, version := range s.events.seen {
			if _, ok := current[id]; !ok {
				events = append(events, event{typeName: "entity.deleted", id: id})
			} else if version != current[id] {
				events = append(events, event{typeName: "entity.changed", id: id, version: current[id]})
			}
		}
		for id, version := range current {
			if _, ok := s.events.seen[id]; !ok {
				events = append(events, event{typeName: "entity.created", id: id, version: version})
			}
		}
	}
	s.events.seen = current
	s.events.mark = mark
	s.events.primed = true
	s.events.mu.Unlock()
	if s.Publisher == nil {
		return nil
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].id != events[j].id {
			return events[i].id < events[j].id
		}
		return events[i].typeName < events[j].typeName
	})
	for _, event := range events {
		message := sse.Message{"type": event.typeName, "kind": "rule", "entityId": event.id}
		if event.version != "" {
			message["version"] = event.version
		}
		s.Publisher.PublishAll(message)
	}
	return nil
}
