package fakengp

import (
	"context"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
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
	resp := &domainpb.EnumerateNodesResponse{
		Domain: &domainpb.Domain{Name: domainName, DisplayName: domainName, Activated: true},
	}
	if s.store == nil {
		for _, name := range s.opts.Nodes {
			resp.Nodes = append(resp.Nodes, enumerateNode(name, name))
		}
		return resp, nil
	}
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unit.Props["allocated"] == true {
			resp.Nodes = append(resp.Nodes, enumerateNode(unit.UID, unit.Name))
		}
	}
	for _, unit := range s.store.FreeNodes {
		resp.FreeNodes = append(resp.FreeNodes, enumerateNode(unit.UID, unit.Name))
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/DomainManager.proto:46-54,85-97
func enumerateNode(name, displayName string) *domainpb.Node {
	return &domainpb.Node{Name: name, DisplayName: displayName, State: domainpb.NodeStateEnum_STARTED}
}
