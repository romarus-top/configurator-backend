package fakengp

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// UNVERIFIED: ручки /control/journal воспроизводят сбои и досылку истории для тестов стенда.
func (s *Server) registerJournalControls(mux *http.ServeMux) {
	mux.HandleFunc("POST /control/journal/insert", s.controlJournalInsert)
	mux.HandleFunc("POST /control/journal/duplicate", s.controlJournalDuplicate)
	mux.HandleFunc("POST /control/journal/node-failure", s.controlJournalNodeFailure)
	mux.HandleFunc("POST /control/journal/stream-failure", s.controlJournalStreamFailure)
	mux.HandleFunc("POST /control/journal/audit-delay", s.controlJournalAuditDelay)
}

func (s *Server) controlJournalInsert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Node  string          `json:"node"`
		At    string          `json:"at"`
		Event json.RawMessage `json:"event"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Node == "" {
		http.Error(w, "нужны node, at и event", http.StatusBadRequest)
		return
	}
	at, ok := parseTextEventTime(body.At)
	if !ok {
		http.Error(w, "некорректное время at", http.StatusBadRequest)
		return
	}
	event := &eventspb.Event{}
	if err := (protojson.UnmarshalOptions{Resolver: journalMessageTypes}).Unmarshal(body.Event, event); err != nil || event.GetEventType() == 0 || event.GetBody() == nil {
		http.Error(w, "нужен Event с event_type и типизированным body", http.StatusBadRequest)
		return
	}
	message, err := anypb.UnmarshalNew(event.GetBody(), journalUnmarshalOptions)
	if err != nil {
		http.Error(w, "некорректное тело события", http.StatusBadRequest)
		return
	}
	at = at.UTC().Truncate(time.Microsecond)
	setJournalString(message, "timestamp", at.Format(journalTimeLayout))
	if err := event.Body.MarshalFrom(message); err != nil {
		http.Error(w, "не удалось упаковать тело события", http.StatusBadRequest)
		return
	}
	event.EventName = string(message.ProtoReflect().Descriptor().FullName())
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.journalNodesLocked()[body.Node] {
		http.Error(w, "узел не найден", http.StatusNotFound)
		return
	}
	s.journal.records = append(s.journal.records, makeJournalRecord(body.Node, at, event, message))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlJournalDuplicate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		GUID string `json:"guid"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.GUID == "" {
		http.Error(w, "нужен guid", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.journal.records, func(row journalRecord) bool { return row.guid == body.GUID })
	if i < 0 {
		http.Error(w, "запись не найдена", http.StatusNotFound)
		return
	}
	// Стенд: docs/dev-notes/работа/stand_p4_late.out.txt:20 — два экземпляра одного тела.
	s.journal.records = append(s.journal.records, s.journal.records[i])
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlJournalNodeFailure(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Node  string `json:"node"`
		After *int   `json:"after"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Node == "" || body.After == nil || *body.After < 0 {
		http.Error(w, "нужны node и неотрицательное after", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.journalNodesLocked()[body.Node] {
		http.Error(w, "узел не найден", http.StatusNotFound)
		return
	}
	// Поток сохраняет свою карту отказов до EOF. Новая настройка меняет следующий вызов.
	failures := make(map[string]int, len(s.journal.nodeFailures)+1)
	maps.Copy(failures, s.journal.nodeFailures)
	failures[body.Node] = *body.After
	s.journal.nodeFailures = failures
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlJournalStreamFailure(w http.ResponseWriter, r *http.Request) {
	var body struct {
		After *int `json:"after"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.After == nil || *body.After < 0 {
		http.Error(w, "нужно неотрицательное after", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.journal.streamFailure = body.After
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) controlJournalAuditDelay(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DelayMS *int `json:"delayMs"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.DelayMS == nil || *body.DelayMS < 0 || *body.DelayMS > 60000 {
		http.Error(w, "delayMs — от 0 до 60000", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.journal.auditDelay = time.Duration(*body.DelayMS) * time.Millisecond
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
