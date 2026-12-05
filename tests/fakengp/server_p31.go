package fakengp

import (
	"context"
	"net"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// GetHostPlatformInfo возвращает версии и имя компьютера выбранного узла.
// NGP: ../ngp.axxon/BL/NativeBL/DomainService.cpp:429-461.
// Стенд: docs/dev-notes/работа/stand_p31_srv.out.txt:64-66 — версия и дополнения; computer_name у разных
// процессов подделки различается нарочно, чтобы тесты не приняли ответ соседнего узла.
func (s *Server) GetHostPlatformInfo(_ context.Context, req *domainpb.GetHostPlatformInfoRequest) (*domainpb.GetHostPlatformInfoResponse, error) {
	node := req.GetNodeName()
	if node == "" {
		s.mu.Lock()
		node = s.currentNodeLocked()
		s.mu.Unlock()
	}
	unit, known := s.serverUnit(node)
	if !known || s.nodeUnavailable(node) || s.nodeState(unit) != domainpb.NodeStateEnum_STARTED {
		return nil, status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	return &domainpb.GetHostPlatformInfoResponse{
		ServerVersion: "5.8.0.129-e10b8d3028",
		ComputerName:  "fake-" + node,
		AdditionalInfo: map[string]string{
			"addon__IPDriverPack": "3.94.571",
			"addon__DetectorPack": "3.17.2.2",
		},
	}, nil
}

func unitGRPCEndpoint(unit Unit) string {
	host, _ := unit.Props["ip"].(string)
	var port int
	switch value := unit.Props["port"].(type) {
	case float64:
		port = int(value)
	case int:
		port = value
	case int32:
		port = int(value)
	case uint32:
		port = int(value)
	}
	if host == "" || port == 0 {
		return ""
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (s *Server) nodeByEndpoint(target string) (Unit, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return Unit{}, false, false
	}
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unitGRPCEndpoint(unit) == target {
			allocated, _ := unit.Props["allocated"].(bool)
			return unit, allocated, true
		}
	}
	return Unit{}, false, false
}

type nodeService struct {
	domainpb.UnimplementedNgpNodeServiceServer
	server *Server
}

func (n nodeService) GetSelfInfo(ctx context.Context, req *domainpb.GetSelfInfoRequest) (*domainpb.GetSelfInfoResponse, error) {
	return n.server.GetSelfInfo(ctx, req)
}

// GetSelfInfo отвечает за текущий узел или за цель x-fakengp-target. Метаданные — способ
// тестового NodeDialer обратиться к разным адресам через один bufconn.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:1711-1743.
// Стенд: docs/dev-notes/работа/stand_p31_self.out.txt:5-18.
func (s *Server) GetSelfInfo(ctx context.Context, _ *domainpb.GetSelfInfoRequest) (*domainpb.GetSelfInfoResponse, error) {
	target := ""
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get("x-fakengp-target"); len(values) == 1 {
			target = values[0]
		}
	}
	unit, allocated, known := s.nodeByEndpoint(target)
	if target == "" {
		s.mu.Lock()
		node := s.currentNodeLocked()
		s.mu.Unlock()
		unit, known = s.serverUnit(node)
		allocated = true
	}
	if known && !allocated {
		// Стенд: свободный узел не принимает токен домена (stand_p31_self.out.txt:5-18).
		return nil, status.Error(codes.Unauthenticated, "invalid auth token")
	}
	if !known {
		if strings.HasPrefix(target, "203.0.113.") {
			// UNVERIFIED: TEST-NET-3 (RFC 5737) — адрес, который молчит: ответа нет до срока вызова клиента.
			// Так сценарий A11 меряет предел probe на адрес (1,5 с), а не мгновенный отказ соединения.
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		if target != "" && !strings.HasPrefix(target, "198.51.100.") {
			if host, _, err := net.SplitHostPort(target); err == nil {
				if ip := net.ParseIP(host); ip != nil && ip.To4() != nil && ip.To4()[3]%2 == 0 {
					// UNVERIFIED: чётный последний октет означает живой чужой NativeBL, нечётный — молчание;
					// это правило тестовых адресов для api-domains.js:211-227, а не поведение NGP. Проверка — П-С-85, допущение — П-С-91.
					return nil, status.Error(codes.Unauthenticated, "invalid auth token")
				}
			}
		}
		return nil, status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	if s.nodeUnavailable(unit.UID) || s.nodeState(unit) != domainpb.NodeStateEnum_STARTED {
		return nil, status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	s.mu.Lock()
	_, domainUID := s.domainNames(s.store)
	displayName := ""
	if s.store != nil {
		displayName = s.store.DomainDisplayName
	}
	s.mu.Unlock()
	return &domainpb.GetSelfInfoResponse{
		Status: &eventspb.HostStatus{
			NodeName: unit.UID, NodeDisplayName: unit.Name, Domain: trimDomainPrefix(domainUID),
			NativeBlEndpoints: unitGRPCEndpoint(unit), Status: eventspb.HostStatus_HOST_STARTED,
		},
		NodeDisplayName: unit.Name, DomainDisplayName: displayName,
	}, nil
}
