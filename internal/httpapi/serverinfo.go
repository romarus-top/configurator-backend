package httpapi

import (
	"context"
	"net/http"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/serverinfo"
)

func (s *OperationService) probeServer(ctx context.Context, params map[string]any) (any, int, error) {
	if s.ServerInfo == nil {
		return nil, 0, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "Опрос серверов не настроен")
	}
	targets, err := serverinfo.ParseTargets(params, s.ServerInfo.IPScanMax)
	if err != nil {
		return nil, 0, err
	}
	result, err := s.ServerInfo.Probe(ctx, targets)
	if err != nil {
		return nil, 0, err
	}
	return map[string]any{"result": result}, http.StatusOK, nil
}
