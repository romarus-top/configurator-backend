package fakengp

import (
	"context"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	discoverypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

// Probe возвращает описание устройства; неизвестный производитель не является ошибкой RPC.
// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:88-139,348-396.
func (s *Server) Probe(_ context.Context, req *discoverypb.ProbeRequest) (*discoverypb.ProbeResponse, error) {
	if req.GetConnectionInfo() == "" {
		return nil, status.Error(codes.InvalidArgument, "connection_info is empty")
	}
	vendor := req.GetBrand()
	if vendor == "" {
		if _, suffix, ok := strings.Cut(req.GetConnectionInfo(), "|"); ok {
			vendor = suffix
		}
	}
	address, _, _ := strings.Cut(req.GetConnectionInfo(), ":")
	port := uint32(80)
	if rest, ok := strings.CutPrefix(req.GetConnectionInfo(), address+":"); ok {
		if value, _, ok := strings.Cut(rest, ":"); ok {
			if parsed, err := strconv.ParseUint(value, 10, 32); err == nil {
				port = uint32(parsed)
			}
		}
	}
	support := discoverypb.ESupportMode_UNSUPPORTED
	if vendor == "ACME" {
		support = discoverypb.ESupportMode_FULL_SUPPORT
	}
	model := ""
	if models := s.store.DeviceModels[vendor]; len(models) > 0 {
		model = models[0]
	} else if vendor == "ACME" {
		model = "Camera1"
	}
	return &discoverypb.ProbeResponse{DeviceDescription: []*discoverypb.DeviceDescription{{
		IpAddress: address, IpPort: port, Vendor: vendor, Model: model, SupportMode: support,
	}}}, nil
}
