package fakengp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

// UNVERIFIED: пересылка LogicService через управляющий HTTP — транспорт реплик подделки,
// не интерфейс NGP; общий пакет живёт у primary, как модель SecurityService.
func (s *Server) forwardMacros(ctx context.Context, method string, req, resp proto.Message) (bool, error) {
	if securityBypassed(ctx) {
		return false, nil
	}
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, nil
	}
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get(authTokenName); len(values) == 1 {
			ctx = metadata.AppendToOutgoingContext(ctx, authTokenName, values[0])
		}
	}
	if caller, ok := s.callerToken(ctx); ok {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-fakengp-role-ids", strings.Join(caller.roleIDs, ","))
	}
	return true, replicaRPC(ctx, client, peer+"/control/internal/macros/"+method, req, resp)
}

func (s *Server) controlInternalMacros(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if token := r.Header.Get("x-fakengp-auth-token"); token != "" {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(authTokenName, token, "x-fakengp-role-ids", r.Header.Get("x-fakengp-role-ids")))
	}
	ctx = withSecurityBypass(ctx)
	server := logicServer{s: s}
	var req, resp proto.Message
	var err error
	switch r.PathValue("method") {
	case "list":
		req = &logicpb.ListMacrosRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = server.ListMacros(ctx, req.(*logicpb.ListMacrosRequest))
		}
	case "batch-get":
		req = &logicpb.BatchGetMacrosRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = server.BatchGetMacros(ctx, req.(*logicpb.BatchGetMacrosRequest))
		}
	case "change":
		req = &logicpb.ChangeMacrosRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = server.ChangeMacros(ctx, req.(*logicpb.ChangeMacrosRequest))
		}
	case "launch":
		req = &logicpb.LaunchMacroRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = server.LaunchMacro(ctx, req.(*logicpb.LaunchMacroRequest))
		}
	default:
		http.Error(w, "неизвестный RPC макросов", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if resp != nil {
		writeReplicaRPC(w, resp)
	}
}

// UNVERIFIED: реплики подделки передают общее состояние LogicServer через отдельный снимок.
// Ревизии нужны только транспорту подделки. Любая успешная правка зон меняет их ревизию.
type logicSnapshot struct {
	ZoneRevision  uint64                    `json:"zoneRevision"`
	Zones         map[string]*tzpb.TimeZone `json:"zones"`
	MacroRevision uint64                    `json:"macroRevision"`
	Macros        []byte                    `json:"macros"`
}

var logicReplicaClient = &http.Client{Timeout: time.Second}

func (s *Server) scheduleLogicReplicaSync() {
	s.replica.mu.Lock()
	peer, delay, primary := s.replica.peer, s.replica.delay, s.replica.primary
	s.replica.mu.Unlock()
	if peer == "" || !primary {
		return
	}
	s.mu.Lock()
	items := slices.Collect(maps.Values(s.macros))
	macros, err := proto.Marshal(&logicpb.ListMacrosResponse{Items: items})
	snapshot := logicSnapshot{ZoneRevision: s.timezones.revision, Zones: s.timezones.zones, MacroRevision: s.macroRevision, Macros: macros}
	s.mu.Unlock()
	if err != nil {
		slog.Error("fakengp: не удалось собрать снимок LogicServer", "error", err)
		return
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		slog.Error("fakengp: не удалось записать снимок LogicServer", "error", err)
		return
	}
	time.AfterFunc(delay, func() {
		resp, err := logicReplicaClient.Post(peer+"/control/internal/logic-snapshot", "application/json", bytes.NewReader(data))
		if err != nil {
			slog.Warn("fakengp: не удалось доставить снимок LogicServer", "error", err)
			return
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			slog.Warn("fakengp: реплика отклонила снимок LogicServer", "status", resp.Status)
		}
	})
}

func (s *Server) controlLogicSnapshot(w http.ResponseWriter, r *http.Request) {
	var snapshot logicSnapshot
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&snapshot); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var macros logicpb.ListMacrosResponse
	if err := proto.Unmarshal(snapshot.Macros, &macros); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if snapshot.MacroRevision > s.macroReplicated {
		s.macroReplicated = snapshot.MacroRevision
		s.macros = make(map[string]*logicpb.MacroConfig, len(macros.GetItems()))
		for _, macro := range macros.GetItems() {
			s.macros[macro.GetGuid()] = macro
		}
	}
	var events []*eventspb.Event
	if snapshot.ZoneRevision > s.timezones.replicated {
		// Если снимок обогнал предыдущую правку, пропущенный импульс уже покрыт новой доставкой.
		if snapshot.ZoneRevision-s.timezones.replicated > 1 {
			s.timezones.dropNext = false
		}
		s.timezones.replicated = snapshot.ZoneRevision
		s.timezones.zones = snapshot.Zones
		events = s.reloadTimezonesLocked()
	}
	s.mu.Unlock()
	s.relayMacroEvents(events)
	w.WriteHeader(http.StatusNoContent)
}

// Стенд: docs/dev-notes/работа/stand_p34_rewrite.out.txt:15-18 — сосед видит то же
// событие макроса с external=true. Пересылка не исполняет макрос повторно.
func (s *Server) relayMacroEvents(events []*eventspb.Event) {
	if len(events) == 0 || !s.replica.enabled.Load() {
		return
	}
	peer, _, _ := s.replicaWriteTarget()
	if peer == "" {
		return
	}
	err := replicaRPC(context.Background(), logicReplicaClient, peer+"/control/internal/macro-events",
		&eventspb.Events{Items: events}, &emptypb.Empty{})
	if err != nil {
		slog.Warn("fakengp: не удалось доставить событие макроса", "error", err)
	}
}

func (s *Server) controlInternalMacroEvents(w http.ResponseWriter, r *http.Request) {
	var batch eventspb.Events
	if !decodeReplicaRPC(w, r, &batch) {
		return
	}
	for _, event := range batch.GetItems() {
		if event.GetEventType() == eventspb.EEventType_ET_MacroEvent {
			event.External = true
			s.PublishEvent(event)
		}
	}
	writeReplicaRPC(w, &emptypb.Empty{})
}
