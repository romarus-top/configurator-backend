package fakengp

import (
	"context"

	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
)

// IsPossibleToLaunch выполняет Probe без резерва лицензии.
// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:557-592.
func (s *Server) IsPossibleToLaunch(_ context.Context, req *licensepb.IsPossibleToLaunchRequest) (*licensepb.IsPossibleToLaunchResponse, error) {
	s.control.mu.Lock()
	limit, limited := s.control.licenseLimits[req.GetServiceName()]
	s.control.mu.Unlock()
	if !limited || req.GetQuantity() <= uint32(limit) {
		return &licensepb.IsPossibleToLaunchResponse{IsPossible: true}, nil
	}
	return &licensepb.IsPossibleToLaunchResponse{
		IsPossible: false,
		Error:      &licensepb.Status{Code: int32(licensepb.Code_LIMIT_EXCEEDED), Message: "license limit exceeded"},
	}, nil
}
