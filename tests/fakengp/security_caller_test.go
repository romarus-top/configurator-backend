package fakengp

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func TestCallerTokenIgnoresForeignRoleHeader(t *testing.T) {
	s := New(Options{Password: "test-password"})
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(authTokenName, "unknown", "x-fakengp-role-ids", builtinAdminRole))
	if caller, ok := s.callerToken(ctx); ok || len(caller.roleIDs) != 0 {
		t.Fatalf("callerToken принял роли из заголовка клиента: ok=%v roles=%v", ok, caller.roleIDs)
	}
	if caller, ok := s.callerToken(withSecurityBypass(ctx)); !ok || len(caller.roleIDs) != 1 {
		t.Fatalf("пересылка реплики потеряла роли: ok=%v roles=%v", ok, caller.roleIDs)
	}
}

func TestSecuritySelfChangesRefused(t *testing.T) {
	s := New(Options{Password: "test-password"})
	const role = "r-self"
	ctx := withSecurityBypass(metadata.NewIncomingContext(context.Background(),
		metadata.Pairs(authTokenName, "unknown", "x-fakengp-role-ids", role)))
	if err := s.checkSelfRoles(ctx, "global", func(r string) bool { return r == role }); status.Code(err) != codes.InvalidArgument {
		t.Errorf("своя роль в SetGlobalPermissions: %v, ожидали InvalidArgument", err)
	}
	if err := s.checkSelfRoles(ctx, "global", func(r string) bool { return r == "other" }); err != nil {
		t.Errorf("чужая роль отклонена: %v", err)
	}
	if err := s.checkSelfChangeConfig(ctx, &securitypb.ChangeConfigRequest{RemovedRoles: []string{role}}); status.Code(err) != codes.PermissionDenied {
		t.Errorf("удаление своей активной роли: %v, ожидали PermissionDenied", err)
	}
}
