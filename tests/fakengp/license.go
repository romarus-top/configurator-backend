package fakengp

import (
	"context"
	"time"

	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
)

// License — строка раздела licenses набора consolem.
type License struct {
	Kind  string
	Used  int32
	Total int32
}

// IsPossibleToLaunch выполняет Probe без резерва лицензии.
// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:557-592.
func (s *Server) IsPossibleToLaunch(_ context.Context, req *licensepb.IsPossibleToLaunchRequest) (*licensepb.IsPossibleToLaunchResponse, error) {
	s.control.mu.Lock()
	limit, limited := s.control.licenseLimits[req.GetServiceName()]
	inactive := s.control.licenseInactive
	s.control.mu.Unlock()
	if inactive {
		// Стенд после конца демо-режима: is_possible=false, INACTIVE для любой службы и количества
		// (docs/dev-notes/работа/stand_z3_licread.out.txt:7-10).
		return &licensepb.IsPossibleToLaunchResponse{
			IsPossible: false,
			Error:      &licensepb.Status{Code: int32(licensepb.Code_INACTIVE), Message: "License service out of work"},
		}, nil
	}
	if !limited || req.GetQuantity() <= uint32(limit) {
		return &licensepb.IsPossibleToLaunchResponse{IsPossible: true}, nil
	}
	return &licensepb.IsPossibleToLaunchResponse{
		IsPossible: false,
		Error:      &licensepb.Status{Code: int32(licensepb.Code_LIMIT_EXCEEDED), Message: "license limit exceeded"},
	}, nil
}

func licenseFeature(kind string) string {
	if kind == "cameras" {
		return "DeviceIpint"
	}
	return kind
}

// UNVERIFIED: used раздела licenses целиком относится к первому узлу домена; набор не описывает
// распределение по узлам. Проверка — П-С-84, тестовое допущение — П-С-91.
func (s *Server) licenseSnapshot() ([]License, map[string][]License) {
	s.mu.Lock()
	var global []License
	acquired := map[string][]License{}
	if s.store != nil {
		firstNode := ""
		for _, unit := range s.store.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true {
				firstNode = unit.UID
				break
			}
		}
		if len(s.store.Licenses) > 0 {
			for _, license := range s.store.Licenses {
				feature := licenseFeature(license.Kind)
				global = append(global, License{Kind: feature, Total: license.Total})
				for i := int32(0); i < license.Used; i++ {
					acquired[firstNode] = append(acquired[firstNode], License{Kind: feature, Used: 1})
				}
			}
		} else {
			global = append(global, License{Kind: "DeviceIpint", Total: 64})
			for _, camera := range s.store.Cameras {
				if enabled, _ := camera.Props["enabled"].(bool); enabled {
					acquired[camera.NodeUID] = append(acquired[camera.NodeUID], License{Kind: "DeviceIpint", Used: 1})
				}
			}
		}
	}
	s.mu.Unlock()
	s.control.mu.Lock()
	defer s.control.mu.Unlock()
	if s.control.licenseCustom {
		global = append([]License(nil), s.control.licenseGlobal...)
		acquired = map[string][]License{}
		for node, leases := range s.control.licenseAcquired {
			acquired[node] = append([]License(nil), leases...)
		}
	}
	return global, acquired
}

// GetGlobalRestrictions возвращает глобальные ограничения, не смешивая их с узловыми.
// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:310-340.
func (s *Server) GetGlobalRestrictions(_ context.Context, _ *licensepb.GetGlobalRestrictionsRequest) (*licensepb.GetGlobalRestrictionsResponse, error) {
	global, _ := s.licenseSnapshot()
	resp := &licensepb.GetGlobalRestrictionsResponse{Constraints: &licensepb.Constraints{}}
	for _, constraint := range global {
		resp.Constraints.Constraints = append(resp.Constraints.Constraints, &licensepb.Constraint{Feature: constraint.Kind, Count: constraint.Total})
	}
	return resp, nil
}

// GetNodeRestrictions отдаёт по одной порции на узел; отказ узла находится внутри порции.
// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:343-459.
// Стенд: docs/dev-notes/работа/stand_p31_lic.out.txt:80-82 — узловой total пуст,
// acquired содержит отдельные строки count:1.
func (s *Server) GetNodeRestrictions(req *licensepb.GetNodeRestrictionsRequest, stream licensepb.LicenseService_GetNodeRestrictionsServer) error {
	nodes := make([]string, 0, len(req.GetNodes()))
	for _, node := range req.GetNodes() {
		nodes = append(nodes, node.GetName())
	}
	if len(nodes) == 0 {
		s.mu.Lock()
		nodes = append(nodes, s.currentNodeLocked())
		s.mu.Unlock()
	}
	_, acquired := s.licenseSnapshot()
	for _, node := range nodes {
		unit, known := s.serverUnit(node)
		if !known || s.nodeUnavailable(node) || s.nodeState(unit) != domainpb.NodeStateEnum_STARTED {
			if err := stream.Send(licenseRPCFailure(node, unit.Name)); err != nil {
				return err
			}
			continue
		}
		resp := &licensepb.GetNodeRestrictionsResponse{
			NodeRef: &licensepb.NodeRef{Name: node, FriendlyName: unit.Name},
			Response: &licensepb.GetNodeRestrictionsResponse_Restrictions{Restrictions: &licensepb.NodeRestrictions{
				Acquired: &licensepb.LeasesInfo{}, Total: &licensepb.Constraints{},
			}},
		}
		for _, lease := range acquired[node] {
			resp.GetRestrictions().Acquired.LeasesInfo = append(resp.GetRestrictions().Acquired.LeasesInfo,
				&licensepb.LeaseInfo{Feature: lease.Kind, Count: lease.Used})
		}
		if err := stream.Send(resp); err != nil {
			return err
		}
	}
	return nil
}

func licenseRPCFailure(node, friendlyName string) *licensepb.GetNodeRestrictionsResponse {
	return &licensepb.GetNodeRestrictionsResponse{
		NodeRef: &licensepb.NodeRef{Name: node, FriendlyName: friendlyName},
		Response: &licensepb.GetNodeRestrictionsResponse_RpcFailure{RpcFailure: &statuspb.Status{
			Code: 14, Message: "Node hasn't been started or crashed",
		}},
	}
}

// Стенд: docs/dev-notes/работа/stand_p31_lic.out.txt:4-16 — тип 13, LS_OK, OEM и срок.
// UNVERIFIED: серийный номер стенда в вывод не попал; подделка использует постоянный тестовый (П-С-91).
func fakeLicenseKeyInfo() *licensepb.LicenseKeyInfoResponse {
	return &licensepb.LicenseKeyInfoResponse{
		SerialNumber: "FAKE-LICENSE", Type: 13, ProductType: 13, OemName: "Интеллект X QA",
		LsStatus: licensepb.LicenseServiceStatus_LS_OK,
		ValidPeriod: &licensepb.ValidPeriod{
			SinceTime: timestamppb.New(time.Date(2026, 5, 18, 0, 0, 0, 0, time.UTC)),
			TillTime:  timestamppb.New(time.Date(2126, 5, 18, 0, 0, 0, 0, time.UTC)),
		},
		ConstraintAttributes: map[string]*licensepb.AttributesMap{},
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:595-641.
func (s *Server) LicenseKeyInfo(_ context.Context, _ *licensepb.LicenseKeyInfoRequest) (*licensepb.LicenseKeyInfoResponse, error) {
	return fakeLicenseKeyInfo(), nil
}

// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:644-716 — ответ по каждому узлу,
// неработающий узел содержит rpc_failure вместо key_info.
func (s *Server) GetDomainLicenseKeyInfo(_ context.Context, _ *licensepb.GetDomainLicenseKeyInfoRequest) (*licensepb.GetDomainLicenseKeyInfoResponse, error) {
	s.mu.Lock()
	var nodes []Unit
	if s.store != nil {
		for _, unit := range s.store.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true {
				nodes = append(nodes, unit)
			}
		}
	}
	s.mu.Unlock()
	resp := &licensepb.GetDomainLicenseKeyInfoResponse{}
	for _, node := range nodes {
		item := &licensepb.GetDomainLicenseKeyInfoResponse_NodeResponse{Node: node.UID}
		if s.nodeUnavailable(node.UID) || s.nodeState(node) != domainpb.NodeStateEnum_STARTED {
			item.Response = &licensepb.GetDomainLicenseKeyInfoResponse_NodeResponse_RpcFailure{RpcFailure: &statuspb.Status{
				Code: 14, Message: "Node hasn't been started or crashed",
			}}
		} else {
			item.Response = &licensepb.GetDomainLicenseKeyInfoResponse_NodeResponse_KeyInfo{KeyInfo: fakeLicenseKeyInfo()}
		}
		resp.Responses = append(resp.Responses, item)
	}
	return resp, nil
}
