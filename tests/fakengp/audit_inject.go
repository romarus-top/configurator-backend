package fakengp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

const (
	originAddressHeader      = "x-ngp-request-origin-address"
	defaultJournalAuditDelay = 50 * time.Millisecond
)

// NGP: ../ngp.axxon/BL/NativeBL/AuditInjectionService.cpp:98-107,
// audit/src/AuditController.cpp:322-331, :469-498, :521-541 — постановка аудита
// в очередь, пользователь из сессии, параметры диапазона без разбора.
func (s *Server) InjectNgpJournalExportEvent(ctx context.Context, req *auditpb.InjectNgpJournalExportEventRequest) (*auditpb.AuditClientResponse, error) {
	caller, ok := s.callerToken(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "сессия аудита не найдена")
	}
	ip := requestOriginAddress(ctx)
	if p, ok := peer.FromContext(ctx); ip == "" && ok && p.Addr != nil {
		ip = p.Addr.String()
	}
	now := s.opts.Now()
	at := now.UTC().Truncate(time.Microsecond)

	s.mu.Lock()
	defer s.mu.Unlock()
	user := s.security.Users[caller.userID]
	if user == nil {
		return nil, status.Error(codes.Unauthenticated, "пользователь аудита не найден")
	}
	node := s.currentNodeLocked()
	nodeInfo := &eventspb.NodeRef{Name: node, FriendlyName: node}
	if s.store != nil {
		if unit, ok := s.store.byUID[node]; ok {
			nodeInfo.FriendlyName = unit.Name
		}
	}
	author := &eventspb.AuditEvent_UserInfo{Name: user.GetLogin(), FriendlyName: user.GetName()}
	if len(caller.roleIDs) > 0 {
		if role := s.security.Roles[caller.roleIDs[0]]; role != nil {
			author.RoleName = role.Descriptor.GetName()
		}
	}
	body := &eventspb.AuditEvent{
		Guid: newUUID(), Timestamp: at.Format(journalTimeLayout), NodeInfo: nodeInfo, User: author,
		IpAddress: ip, Operation: eventspb.AuditEvent_AE_JOURNAL_EXPORT,
		Params: []*eventspb.AuditEvent_Parameter{{Name: "start", Value: req.GetStart()}, {Name: "end", Value: req.GetEnd()}},
	}
	event := packEvent(eventspb.EEventType_ET_Audit, body, node)
	event.Localization = &eventspb.Localization{Text: fmt.Sprintf("Выгрузка журнала с %s по %s", req.GetStart(), req.GetEnd())}
	record := makeJournalRecord(node, at, event, body)
	// NGP: ../ngp.axxon/Notification/EventDatabase/CEventWriter.cpp:172-180, :246 — запись видна после фиксации.
	// Задержка видимости моделируется без таймера, поэтому сброс сразу удаляет и ожидающие записи.
	record.visibleAt = now.Add(s.journal.auditDelay)
	s.journal.records = append(s.journal.records, record)
	return &auditpb.AuditClientResponse{}, nil
}

func requestOriginAddress(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	// Все значения через запятую: тест бакенда ловит задвоенный адрес (G1).
	return strings.Join(md.Get(originAddressHeader), ",")
}
