package ngp

import (
	"context"
	"errors"
	"io"

	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
)

// ErrLicenseInactive — служба лицензий NGP не работает: IsPossibleToLaunch отвечает is_possible=false
// с кодом INACTIVE («License service out of work», docs/dev-notes/работа/stand_z3_licread.out.txt:7-10).
// Это не исчерпание лицензии (З3-2).
var ErrLicenseInactive = errors.New("ngp: служба лицензий не работает (INACTIVE)")

// IsPossibleToLaunch выполняет предварительную проверку без резерва лицензии.
// NGP: ../ngp.axxon/BL/NativeBL/LicenseService.cpp:557-592 — Probe, но не Acquire.
func (c *Conn) IsPossibleToLaunch(ctx context.Context, service string, n int) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, ToProblem(err)
	}
	client := licensepb.NewLicenseServiceClient(c.cc)
	resp, err := client.IsPossibleToLaunch(ctx, &licensepb.IsPossibleToLaunchRequest{
		ServiceName: service, Quantity: uint32(n),
	})
	if err != nil {
		return false, ToProblem(err)
	}
	if !resp.GetIsPossible() && resp.GetError().GetCode() == int32(licensepb.Code_INACTIVE) {
		return false, ErrLicenseInactive
	}
	return resp.GetIsPossible(), nil
}

// LicenseCount — ограничение или занятая лицензия feature/count.
type LicenseCount struct {
	Feature string
	Count   int32
}

// RPCFailure — отказ одного узла внутри потокового ответа NGP.
type RPCFailure struct {
	Code    int32
	Message string
}

// NodeRestrictions — ограничения одного узла; Failure не является ошибкой всего вызова.
type NodeRestrictions struct {
	Node         string
	FriendlyName string
	Acquired     []LicenseCount
	Total        []LicenseCount
	Failure      *RPCFailure
}

// GlobalRestrictions читает глобальные ограничения текущего домена.
func (c *Conn) GlobalRestrictions(ctx context.Context) ([]LicenseCount, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	resp, err := licensepb.NewLicenseServiceClient(c.cc).GetGlobalRestrictions(ctx, &licensepb.GetGlobalRestrictionsRequest{})
	if err != nil {
		return nil, ToProblem(err)
	}
	var result []LicenseCount
	for _, constraint := range resp.GetConstraints().GetConstraints() {
		result = append(result, LicenseCount{Feature: constraint.GetFeature(), Count: constraint.GetCount()})
	}
	return result, nil
}

// NodeRestrictions читает узлы до конца потока; rpc_failure сохраняется в элементе ответа.
func (c *Conn) NodeRestrictions(ctx context.Context, nodes []string) ([]NodeRestrictions, error) {
	if err := ctx.Err(); err != nil {
		return nil, ToProblem(err)
	}
	req := &licensepb.GetNodeRestrictionsRequest{}
	for _, node := range nodes {
		req.Nodes = append(req.Nodes, &licensepb.Node{Name: node})
	}
	stream, err := licensepb.NewLicenseServiceClient(c.cc).GetNodeRestrictions(ctx, req)
	if err != nil {
		return nil, ToProblem(err)
	}
	var result []NodeRestrictions
	for {
		packet, err := stream.Recv()
		if err == io.EOF {
			return result, nil
		}
		if err != nil {
			return nil, ToProblem(err)
		}
		item := NodeRestrictions{Node: packet.GetNodeRef().GetName(), FriendlyName: packet.GetNodeRef().GetFriendlyName()}
		if failure := packet.GetRpcFailure(); failure != nil {
			item.Failure = &RPCFailure{Code: failure.GetCode(), Message: failure.GetMessage()}
		}
		for _, lease := range packet.GetRestrictions().GetAcquired().GetLeasesInfo() {
			item.Acquired = append(item.Acquired, LicenseCount{Feature: lease.GetFeature(), Count: lease.GetCount()})
		}
		for _, constraint := range packet.GetRestrictions().GetTotal().GetConstraints() {
			item.Total = append(item.Total, LicenseCount{Feature: constraint.GetFeature(), Count: constraint.GetCount()})
		}
		result = append(result, item)
	}
}
