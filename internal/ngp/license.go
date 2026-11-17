package ngp

import (
	"context"

	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
)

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
	return resp.GetIsPossible(), nil
}
