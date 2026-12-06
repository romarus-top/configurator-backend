package fakengp

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/grpc/metadata"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type bypassSecurityRights struct{}

func withSecurityBypass(ctx context.Context) context.Context {
	return context.WithValue(ctx, bypassSecurityRights{}, true)
}

func securityBypassed(ctx context.Context) bool {
	value, _ := ctx.Value(bypassSecurityRights{}).(bool)
	return value
}

// UNVERIFIED: вторая реплика пересылает SecurityService первичной через управляющий HTTP,
// как уже пересылает ChangeConfig; это транспорт подделки, а не интерфейс NGP.
func (s *Server) forwardSecurity(ctx context.Context, method string, req, resp proto.Message) (bool, error) {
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
	return true, replicaRPC(ctx, client, peer+"/control/internal/security/"+method, req, resp)
}

func (s *Server) controlInternalSecurity(w http.ResponseWriter, r *http.Request) {
	method := r.PathValue("method")
	ss := securityServer{s: s}
	ctx := r.Context()
	if token := r.Header.Get("x-fakengp-auth-token"); token != "" {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs(authTokenName, token, "x-fakengp-role-ids", r.Header.Get("x-fakengp-role-ids")))
	}
	ctx = withSecurityBypass(ctx)
	var req, resp proto.Message
	var err error
	switch method {
	case "list-roles":
		req = &securitypb.ListRolesRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListRoles(ctx, req.(*securitypb.ListRolesRequest))
		}
	case "list-users":
		req = &securitypb.ListUsersRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListUsers(ctx, req.(*securitypb.ListUsersRequest))
		}
	case "get-policies":
		req = &securitypb.GetPoliciesRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.GetPolicies(ctx, req.(*securitypb.GetPoliciesRequest))
		}
	case "list-global":
		req = &securitypb.ListGlobalPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListGlobalPermissions(ctx, req.(*securitypb.ListGlobalPermissionsRequest))
		}
	case "list-groups":
		req = &securitypb.ListGroupsPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListGroupsPermissions(ctx, req.(*securitypb.ListGroupsPermissionsRequest))
		}
	case "list-object":
		req = &securitypb.ListObjectPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListObjectPermissions(ctx, req.(*securitypb.ListObjectPermissionsRequest))
		}
	case "list-macros":
		req = &securitypb.ListMacrosPermissionsPagedRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListMacrosPermissionsPaged(ctx, req.(*securitypb.ListMacrosPermissionsPagedRequest))
		}
	case "list-user-global":
		req = &emptypb.Empty{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ListUserGlobalPermissions(ctx, req.(*emptypb.Empty))
		}
	case "restricted-config":
		req = &securitypb.GetRestrictedConfigRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.GetRestrictedConfig(ctx, req.(*securitypb.GetRestrictedConfigRequest))
		}
	case "check-login":
		req = &securitypb.CheckLoginRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.CheckLogin(ctx, req.(*securitypb.CheckLoginRequest))
		}
	case "change-config":
		req = &securitypb.ChangeConfigRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.ChangeConfig(ctx, req.(*securitypb.ChangeConfigRequest))
		}
	case "set-global":
		req = &securitypb.SetGlobalPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.SetGlobalPermissions(ctx, req.(*securitypb.SetGlobalPermissionsRequest))
		}
	case "set-groups":
		req = &securitypb.SetGroupsPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.SetGroupsPermissions(ctx, req.(*securitypb.SetGroupsPermissionsRequest))
		}
	case "set-object":
		req = &securitypb.SetObjectPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.SetObjectPermissions(ctx, req.(*securitypb.SetObjectPermissionsRequest))
		}
	case "set-macros":
		req = &securitypb.SetMacrosPermissionsRequest{}
		if decodeReplicaRPC(w, r, req) {
			resp, err = ss.SetMacrosPermissions(ctx, req.(*securitypb.SetMacrosPermissionsRequest))
		}
	default:
		http.Error(w, "неизвестный RPC безопасности", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if resp == nil {
		return
	}
	writeReplicaRPC(w, resp)
}

type securitySnapshot struct {
	Roles            map[string]*Role            `json:"roles"`
	RoleOrder        []string                    `json:"roleOrder"`
	Users            map[string]*securitypb.User `json:"users"`
	UserOrder        []string                    `json:"userOrder"`
	Assignments      map[string]map[string]bool  `json:"assignments"`
	Policy           *securitypb.PasswordPolicy  `json:"policy"`
	IPFilters        []*securitypb.IPFilter      `json:"ipFilters"`
	TrustedIPFilters []*securitypb.IPFilter      `json:"trustedIpFilters"`
	Passwords        map[string]passwordRecord   `json:"passwords"`
	FailedLogins     map[string]int64            `json:"failedLogins"`
	AdminFixtureUID  string                      `json:"adminFixtureUid"`
}

func snapshotSecurity(sec *securityState) *securitySnapshot {
	if sec == nil {
		return nil
	}
	return &securitySnapshot{
		Roles: sec.Roles, RoleOrder: sec.RoleOrder, Users: sec.Users, UserOrder: sec.UserOrder,
		Assignments: sec.Assignments, Policy: sec.Policy, IPFilters: sec.IPFilters, TrustedIPFilters: sec.TrustedIPFilters,
		Passwords: sec.Passwords, FailedLogins: sec.FailedLogins, AdminFixtureUID: sec.AdminFixtureUID,
	}
}

func (snapshot *securitySnapshot) state() *securityState {
	if snapshot == nil {
		return newSecurityState()
	}
	return &securityState{
		Roles: snapshot.Roles, RoleOrder: snapshot.RoleOrder, Users: snapshot.Users, UserOrder: snapshot.UserOrder,
		Assignments: snapshot.Assignments, Policy: snapshot.Policy, IPFilters: snapshot.IPFilters, TrustedIPFilters: snapshot.TrustedIPFilters,
		Passwords: snapshot.Passwords, FailedLogins: snapshot.FailedLogins, AdminFixtureUID: snapshot.AdminFixtureUID,
	}
}

func securityDigest(sec *securityState) string {
	snapshot := snapshotSecurity(sec)
	if snapshot != nil {
		snapshot.Passwords = nil
		snapshot.FailedLogins = nil
	}
	raw, _ := json.Marshal(snapshot)
	return string(raw)
}

func securityPasswordDigest(sec *securityState) string {
	raw, _ := json.Marshal(sec.Passwords)
	return string(raw)
}
