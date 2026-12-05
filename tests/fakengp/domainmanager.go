package fakengp

import (
	"context"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// EnumerateNodes раскладывает узлы по членству в домене; отдельных прав для чтения не требует.
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:104-127,201-212
func (s *Server) EnumerateNodes(_ context.Context, _ *domainpb.EnumerateNodesRequest) (*domainpb.EnumerateNodesResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	domainName := s.opts.DomainName
	if s.store != nil && s.store.Domain != "" {
		domainName = s.store.Domain
	}
	displayName := domainName
	if s.store != nil && s.store.DomainDisplayName != "" {
		displayName = s.store.DomainDisplayName
	}
	resp := &domainpb.EnumerateNodesResponse{
		Domain: &domainpb.Domain{Name: domainName, DisplayName: displayName, Activated: true},
	}
	if s.store == nil {
		for _, name := range s.opts.Nodes {
			resp.Nodes = append(resp.Nodes, enumerateNode(name, name))
		}
		return resp, nil
	}
	// Д1-2: узел в переходе — домен «<домен>-TRANSIENT» (../ngp.axxon/CIS/InfraServer/DomainImpl.cpp:499-507),
	// и fillResponse кладёт его в other_nodes (../ngp.axxon/BL/NativeBL/DomainManager.cpp:104-127).
	for _, unit := range s.store.Units {
		if unit.Kind != "server" {
			continue
		}
		switch {
		case s.nodeInTransitionLocked(unit.UID):
			resp.OtherNodes = append(resp.OtherNodes, s.enumerateFixtureNode(unit))
		case unit.Props["allocated"] == true:
			resp.Nodes = append(resp.Nodes, s.enumerateFixtureNode(unit))
		}
	}
	for _, unit := range s.store.FreeNodes {
		if !s.nodeInTransitionLocked(unit.UID) {
			resp.FreeNodes = append(resp.FreeNodes, s.enumerateFixtureNode(unit))
		}
	}
	return resp, nil
}

// enumerateFixtureNode зовётся под s.mu; состояние после /control/node-offline важнее набора.
func (s *Server) enumerateFixtureNode(unit Unit) *domainpb.Node {
	node := enumerateNode(unit.UID, unit.Name)
	node.State = s.nodeState(unit)
	if endpoint := unitGRPCEndpoint(unit); endpoint != "" {
		node.GrpcEndpoints = []string{endpoint}
	}
	return node
}

// nodeState — состояние узла для EnumerateNodes: после node-offline — из управления (О1-1), иначе из набора.
func (s *Server) nodeState(unit Unit) domainpb.NodeStateEnum_NodeState {
	s.control.mu.Lock()
	state, ok := s.control.nodeStates[unit.UID]
	s.control.mu.Unlock()
	if ok {
		return state
	}
	// UNVERIFIED: status.link=offline набора отображается в STOPPED; состояния живого NGP проверяются в П3-5.
	if unit.Link == "offline" {
		return domainpb.NodeStateEnum_STOPPED
	}
	return domainpb.NodeStateEnum_STARTED
}

// serverUnit ищет узел набора по uid.
func (s *Server) serverUnit(uid string) (Unit, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store != nil {
		for _, unit := range s.store.Units {
			if unit.Kind == "server" && unit.UID == uid {
				return unit, true
			}
		}
	}
	return Unit{}, false
}

// setNodeOffline — /control/node-offline: отказ и возврат узла по прогону с лицензией (О1-1, В-А1):
// отказ — HOST_STOPPED и STOPPED (stand_lic_o1_cameras.out.txt:237); возврат — HOST_FORBIDDEN и FORBIDDEN
// (:83, :238-239), через Options.NodeReturnForbidden — событие без status (HOST_STARTED) и STARTED (:240-242).
// Задержку отказа (~2 с на стенде) подделка не повторяет: тест сам решает, когда звать node-offline.
// Ночной путь без лицензии (HOST_CRASHED, затем HOST_STOPPED) подделка не повторяет.
// Повтор того же состояния событий не даёт. Чтения недоступного узла (offlineNodes) меняются сразу.
func (s *Server) setNodeOffline(node string, offline bool) {
	unit, _ := s.serverUnit(node)
	s.mu.Lock()
	_, domainUID := s.domainNames(s.store)
	forbidden := s.opts.NodeReturnForbidden
	s.mu.Unlock()
	domain := strings.TrimPrefix(domainUID, "domains/")
	publish := func(st eventspb.HostStatus_EHostState) {
		s.PublishEvent(newHostStatusChangedEvent(node, unit.Name, domain, st))
	}

	current := s.nodeState(unit)
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.offlineNodes == nil {
		state.offlineNodes = map[string]bool{}
		state.nodeStates = map[string]domainpb.NodeStateEnum_NodeState{}
		state.nodeLast = map[string]uint64{}
	}
	state.offlineNodes[node] = offline
	if !offline {
		// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CDiscovery.cpp:500-521,548-551 — новый процесс
		// начинает с EP_NEVER_RAN и пустого кэша.
		s.resetDiscoveryNode(node)
		s.logLevels.resetNode(node)
	}
	switch {
	case offline && current != domainpb.NodeStateEnum_STOPPED:
		state.nodeSeq++
		state.nodeLast[node] = state.nodeSeq
		state.nodeStates[node] = domainpb.NodeStateEnum_STOPPED
		publish(eventspb.HostStatus_HOST_STOPPED)
	case !offline && current == domainpb.NodeStateEnum_STOPPED:
		state.nodeSeq++
		seq := state.nodeSeq
		state.nodeLast[node] = seq
		state.nodeStates[node] = domainpb.NodeStateEnum_FORBIDDEN
		publish(eventspb.HostStatus_HOST_FORBIDDEN)
		finish := func() {
			state.nodeStates[node] = domainpb.NodeStateEnum_STARTED
			publish(eventspb.HostStatus_HOST_STARTED)
		}
		if forbidden <= 0 {
			finish()
			return
		}
		time.AfterFunc(forbidden, func() {
			state.mu.Lock()
			defer state.mu.Unlock()
			if state.nodeLast[node] == seq {
				finish()
			}
		})
	}
}

// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:46-54,85-97
func enumerateNode(name, displayName string) *domainpb.Node {
	return &domainpb.Node{Name: name, DisplayName: displayName, State: domainpb.NodeStateEnum_STARTED}
}

// errNoDomainManage — отказ без FEATURE_ACCESS_DOMAIN_MANAGING_OPS (Д1-3).
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:629-635.
func (s *Server) errNoDomainManage() error {
	if s.opts.NoDomainManage {
		return status.Error(codes.PermissionDenied, "Insufficient privileges to manage domain")
	}
	return nil
}

// AddNode принимает только известный свободный узел.
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:215-368 — право домена, адреса, HostName, DomainName и adding-ticket.
// Д1-3 (stand_d1_domain.out.txt:22-30, :218-220): неизвестное имя без адресов — INVALID_ARGUMENT
// «Unknown endpoints» (:255-259); адреса, за которыми нет узла, — FAILED (:283-286); повтор —
// NODE_IS_NOT_FREE без node_name (:308-313; имя NGP ставит только при успехе, :367).
func (s *Server) AddNode(_ context.Context, req *domainpb.AddNodeRequest) (*domainpb.AddNodeResponse, error) {
	if err := s.errNoDomainManage(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return &domainpb.AddNodeResponse{Status: domainpb.AddNodeResponse_FAILED}, nil
	}
	for i := range s.store.Units {
		unit := &s.store.Units[i]
		if unit.Kind != "server" || unit.UID != req.GetNodeName() {
			continue
		}
		if allocated, _ := unit.Props["allocated"].(bool); allocated {
			// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:295-313 — повторный приём не является no-op.
			return &domainpb.AddNodeResponse{Status: domainpb.AddNodeResponse_NODE_IS_NOT_FREE}, nil
		}
		if unit.Props == nil {
			unit.Props = map[string]any{}
		}
		unit.Props["allocated"] = true
		stored := s.store.byUID[unit.UID]
		stored.Props = unit.Props
		s.store.byUID[unit.UID] = stored
		s.refreshFreeNodesLocked()
		s.startNodeTransitionLocked(unit.UID)
		s.publishMembershipLocked(unit.UID, unit.Name, true)
		return &domainpb.AddNodeResponse{Status: domainpb.AddNodeResponse_OK, NodeName: unit.UID}, nil
	}
	if len(req.GetCorbaInterface().GetEndpoints()) == 0 {
		return nil, status.Error(codes.InvalidArgument, "Unknown endpoints")
	}
	return &domainpb.AddNodeResponse{Status: domainpb.AddNodeResponse_FAILED}, nil
}

// DropNode исключает члена текущего домена обратно в свободные узлы.
// NGP: ../ngp.axxon/BL/NativeBL/DomainManager.cpp:370-463 — removing-ticket и обновление снимка.
func (s *Server) DropNode(_ context.Context, req *domainpb.DropNodeRequest) (*domainpb.DropNodeResponse, error) {
	if err := s.errNoDomainManage(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return &domainpb.DropNodeResponse{Status: domainpb.DropNodeResponse_FAILED}, nil
	}
	for i := range s.store.Units {
		unit := &s.store.Units[i]
		if unit.Kind != "server" || unit.UID != req.GetNodeName() {
			continue
		}
		if allocated, _ := unit.Props["allocated"].(bool); !allocated {
			return &domainpb.DropNodeResponse{Status: domainpb.DropNodeResponse_FAILED}, nil
		}
		unit.Props["allocated"] = false
		stored := s.store.byUID[unit.UID]
		stored.Props = unit.Props
		s.store.byUID[unit.UID] = stored
		s.refreshFreeNodesLocked()
		s.startNodeTransitionLocked(unit.UID)
		s.publishMembershipLocked(unit.UID, unit.Name, false)
		return &domainpb.DropNodeResponse{Status: domainpb.DropNodeResponse_OK}, nil
	}
	return &domainpb.DropNodeResponse{Status: domainpb.DropNodeResponse_FAILED}, nil
}

// publishMembershipLocked шлёт события типа 18 о смене членства узла, как watchdog NGP:
// перед новым domain — прежний с HOST_STOPPED (../ngp.axxon/BL/NativeBL/NodeStatesWatchdog.cpp:513-530),
// между ними — промежуточный «<домен>-TRANSIENT». Последовательности — со стенда
// (stand_d1_domain.out.txt:297-335): приём — как у входного узла (пустой STOPPED, -TRANSIENT,
// затем -TRANSIENT STOPPED и домен), исключение — как у второго узла (домен STOPPED,
// -TRANSIENT STOPPED, затем пустой domain). Окончательное событие
// подделка шлёт в конце Options.NodeTransition, когда EnumerateNodes снова видит узел.
// UNVERIFIED: кэшируемые пары типа 50 (InternalHostStatus) подделка не шлёт.
func (s *Server) publishMembershipLocked(node, displayName string, added bool) {
	_, domainUID := s.domainNames(s.store)
	domain := strings.TrimPrefix(domainUID, "domains/")
	ev := func(d string, st eventspb.HostStatus_EHostState) *eventspb.Event {
		return newHostStatusChangedEvent(node, displayName, d, st)
	}
	var first, last []*eventspb.Event
	if added {
		first = []*eventspb.Event{ev("", eventspb.HostStatus_HOST_STOPPED), ev(domain+ngpTransientSuffix, eventspb.HostStatus_HOST_STARTED)}
		last = []*eventspb.Event{ev(domain+ngpTransientSuffix, eventspb.HostStatus_HOST_STOPPED), ev(domain, eventspb.HostStatus_HOST_STARTED)}
	} else {
		first = []*eventspb.Event{ev(domain, eventspb.HostStatus_HOST_STOPPED), ev(domain+ngpTransientSuffix, eventspb.HostStatus_HOST_STOPPED)}
		last = []*eventspb.Event{ev("", eventspb.HostStatus_HOST_STARTED)}
	}
	for _, e := range first {
		s.PublishEvent(e)
	}
	if s.opts.NodeTransition <= 0 {
		for _, e := range last {
			s.PublishEvent(e)
		}
		return
	}
	time.AfterFunc(s.opts.NodeTransition, func() {
		for _, e := range last {
			s.PublishEvent(e)
		}
	})
}

// ngpTransientSuffix — суффикс промежуточного домена (stand_d1_domain.out.txt:297-335).
const ngpTransientSuffix = "-TRANSIENT"

// startNodeTransitionLocked переводит узел в other_nodes на Options.NodeTransition после смены членства.
// Стенд (Г-1, волна С2): AddNode вернул OK, а EnumerateNodes и корень ListUnits ~3 с не знают узла.
func (s *Server) startNodeTransitionLocked(node string) {
	if s.opts.NodeTransition <= 0 {
		return
	}
	if s.nodeHiddenUntil == nil {
		s.nodeHiddenUntil = map[string]time.Time{}
	}
	s.nodeHiddenUntil[node] = time.Now().Add(s.opts.NodeTransition)
}

func (s *Server) nodeInTransitionLocked(node string) bool {
	until, ok := s.nodeHiddenUntil[node]
	return ok && time.Now().Before(until)
}

func (s *Server) refreshFreeNodesLocked() {
	s.store.FreeNodes = s.store.FreeNodes[:0]
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unit.Props["allocated"] != true {
			s.store.FreeNodes = append(s.store.FreeNodes, unit)
		}
	}
}
