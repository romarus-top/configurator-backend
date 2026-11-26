package fakengp

import (
	"context"
	"strconv"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	discoverypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/discovery"
)

// Probe возвращает описание отвечающего устройства с известным brand.
// З3-4: неизвестный или неизвлечённый brand и адрес без устройства дают Internal
// (docs/dev-notes/работа/stand_z3_lic.out.txt:152-167).
// NGP: ../ngp.axxon/BL/NativeBL/DiscoveryService.cpp:348-396.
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
	// З3-4: неизвестный или пустой brand — Internal «Internal errors occurred» через 5–7 с, адрес без
	// устройства — Internal «Failed to execute Probe command.» через 10 с
	// (docs/dev-notes/работа/stand_z3_lic.out.txt:152-167). Задержки подделка не повторяет.
	if !fakeProbeBrands[vendor] {
		return nil, status.Error(codes.Internal, "Internal errors occurred")
	}
	if !probeDeviceAnswers(address) {
		return nil, status.Error(codes.Internal, "Failed to execute Probe command.")
	}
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

// fakeProbeBrands — brand, для которых у подделки есть драйвер Probe.
var fakeProbeBrands = map[string]bool{"ACME": true, "Axis": true, "Virtual": true}

// probeDeviceAnswers — отвечает ли устройство по адресу. Адреса без устройства — сеть TEST-NET-2
// 198.51.100.0/24 (RFC 5737): так тест задаёт «не отвечает», не завися от адресов набора.
func probeDeviceAnswers(address string) bool {
	return !strings.HasPrefix(address, "198.51.100.")
}
