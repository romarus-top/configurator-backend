package fakengp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

// UNVERIFIED: внутренние вызовы соединяют экземпляры подделки; общее состояние узла живёт у primary,
// потому что у настоящего NGP оно общее для всех клиентов (DiscoveryService.cpp:25-29,266-318).
type discoveryInternalRequest struct {
	Op      string          `json:"op"`
	Node    string          `json:"node"`
	Control json.RawMessage `json:"control,omitempty"`
}

type discoveryInternalResponse struct {
	Packet   *discoverypb.GetDiscoveryProgressResponse `json:"packet,omitempty"`
	Nodes    map[string]discoveryControlNodeState      `json:"nodes,omitempty"`
	Terminal bool                                      `json:"terminal,omitempty"`
}

func (s *Server) forwardDiscovery(ctx context.Context, req discoveryInternalRequest) (bool, discoveryInternalResponse, error) {
	peer, client, forward := s.replicaWriteTarget()
	if !forward {
		return false, discoveryInternalResponse{}, nil
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return true, discoveryInternalResponse{}, status.Error(codes.Internal, err.Error())
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, peer+"/control/internal/discovery", bytes.NewReader(raw))
	if err != nil {
		return true, discoveryInternalResponse{}, status.Error(codes.Internal, err.Error())
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpResp, err := client.Do(httpReq)
	if err != nil {
		return true, discoveryInternalResponse{}, status.Error(codes.Unavailable, err.Error())
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusOK {
		return true, discoveryInternalResponse{}, status.Error(codes.Unavailable, "первичная реплика поиска недоступна")
	}
	var resp discoveryInternalResponse
	if err := json.NewDecoder(io.LimitReader(httpResp.Body, 16<<20)).Decode(&resp); err != nil {
		return true, discoveryInternalResponse{}, status.Error(codes.Unavailable, err.Error())
	}
	return true, resp, nil
}

func (s *Server) controlInternalDiscovery(w http.ResponseWriter, r *http.Request) {
	var req discoveryInternalRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	resp := discoveryInternalResponse{}
	switch req.Op {
	case "probe":
		if s.nodeUnavailable(req.Node) || !s.knownDiscoveryNode(req.Node) {
			http.Error(w, "узел поиска недоступен", http.StatusServiceUnavailable)
			return
		}
	case "start":
		if s.nodeUnavailable(req.Node) || !s.knownDiscoveryNode(req.Node) {
			http.Error(w, "узел поиска недоступен", http.StatusServiceUnavailable)
			return
		}
		s.startDiscovery(req.Node, s.discoveryTools(req.Node))
	case "open":
		if s.nodeUnavailable(req.Node) || !s.knownDiscoveryNode(req.Node) {
			http.Error(w, "узел поиска недоступен", http.StatusServiceUnavailable)
			return
		}
		s.discovery.open(req.Node)
	case "read":
		resp.Packet = s.discovery.snapshot(req.Node, true)
		s.discovery.mu.Lock()
		state := s.discovery.nodeLocked(req.Node).state
		s.discovery.mu.Unlock()
		resp.Terminal = state == discoveryCompleted || state == discoveryInterrupted
	case "close":
		s.discovery.close(req.Node)
	case "state":
		resp.Nodes = s.discoveryControlState()
	case "reset":
		if req.Node == "" {
			s.resetDiscovery()
		} else {
			s.resetDiscoveryNode(req.Node)
		}
	case "config":
		if err := s.applyDiscoveryControl(req.Control); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	default:
		http.Error(w, "неизвестная операция поиска", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) controlDiscoveryNodes(ctx context.Context) (map[string]discoveryControlNodeState, error) {
	if forwarded, resp, err := s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "state"}); forwarded {
		return resp.Nodes, err
	}
	return s.discoveryControlState(), nil
}

func (s *Server) discoverNode(ctx context.Context, node string) error {
	if s.nodeUnavailable(node) || !s.knownDiscoveryNode(node) {
		return status.Error(codes.Unavailable, "Node hasn't been started or crashed")
	}
	if forwarded, _, err := s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "start", Node: node}); forwarded {
		return err
	}
	s.startDiscovery(node, s.discoveryTools(node))
	return nil
}

func (s *Server) replicaDiscoveryProgress(node string, stream discoverypb.DiscoveryService_GetNodeDiscoveryProgressServer) error {
	ctx := stream.Context()
	if forwarded, _, err := s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "open", Node: node}); forwarded {
		if err != nil {
			return err
		}
	} else {
		return status.Error(codes.Internal, "поиск реплики без первичного экземпляра")
	}
	closed := false
	defer func() {
		if !closed {
			_, _, _ = s.forwardDiscovery(context.WithoutCancel(ctx), discoveryInternalRequest{Op: "close", Node: node})
		}
	}()
	for {
		_, resp, err := s.forwardDiscovery(ctx, discoveryInternalRequest{Op: "read", Node: node})
		if err != nil {
			return err
		}
		packet := resp.Packet
		if packet == nil {
			return status.Error(codes.Internal, "первичная реплика не отдала ход поиска")
		}
		if err := stream.Send(packet); err != nil {
			return err
		}
		if resp.Terminal {
			closed = true
			_, _, _ = s.forwardDiscovery(context.WithoutCancel(ctx), discoveryInternalRequest{Op: "close", Node: node})
			return nil
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
