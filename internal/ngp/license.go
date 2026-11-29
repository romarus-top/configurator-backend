package ngp

import (
	"context"
	"errors"

	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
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
