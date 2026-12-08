package fakengp

import (
	"context"
	"net/http"
	"strings"

	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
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
