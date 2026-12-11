package fakengp

import (
	"context"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

// Отдельные типы нужны, потому что SecurityService и ConfigurationService имеют
// одноимённые методы (ChangeConfig): в одном Server они дали бы неоднозначный селектор.
type securityServer struct {
	securitypb.UnimplementedSecurityServiceServer
	s *Server
}

type tzServer struct {
	tzpb.UnimplementedTimeZoneManagerServer
	s *Server
}

// callerUser находит учётку владельца токена вызова.
func (s *Server) callerUser(ctx context.Context) (User, bool) {
	md, _ := metadata.FromIncomingContext(ctx)
	vs := md.Get(authTokenName)
	if len(vs) != 1 {
		return User{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[vs[0]]
	if !ok {
		return User{}, false
	}
	for _, u := range s.users {
		if u.ID == t.userID {
			return u, true
		}
	}
	return User{}, false
}

// GetRestrictedConfig отдаёт текущего пользователя и доступные ему перечни.
// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3815-3870,4641-4667.
func (ss securityServer) GetRestrictedConfig(ctx context.Context, req *securitypb.GetRestrictedConfigRequest) (*securitypb.GetRestrictedConfigResponse, error) {
	resp := &securitypb.GetRestrictedConfigResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "restricted-config", req, resp); forwarded {
		return resp, err
	}
	caller, ok := ss.s.callerToken(ctx)
	if !ok {
		return &securitypb.GetRestrictedConfigResponse{}, nil
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	sec := ss.s.security
	resp.PwdPolicy = []*securitypb.PasswordPolicy{cloneProto(sec.Policy)}
	if user := sec.Users[caller.userID]; user != nil {
		resp.CurrentUser = cloneProto(user)
	}
	showAdmin := sec.unrestricted(caller.roleIDs)
	for _, id := range caller.roleIDs {
		if role := sec.Roles[id]; role != nil {
			resp.CurrentRoles = append(resp.CurrentRoles, cloneProto(role.Descriptor))
		}
	}
	for _, id := range sec.RoleOrder {
		if id == builtinAdminRole && !showAdmin {
			continue
		}
		role := sec.Roles[id].Descriptor
		resp.AllRoles = append(resp.AllRoles, &securitypb.RoleMeta{Index: role.GetIndex(), Name: role.GetName()})
	}
	for _, id := range sec.UserOrder {
		if !showAdmin && sec.userHasUnrestricted(id) {
			continue
		}
		user := sec.Users[id]
		resp.AllUsers = append(resp.AllUsers, &securitypb.UserMeta{Index: user.GetIndex(), Login: user.GetLogin()})
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4008-4031 — ответ содержит GlobalPermissions активных ролей.
func (ss securityServer) ListUserGlobalPermissions(ctx context.Context, req *emptypb.Empty) (*securitypb.ListUserGlobalPermissionsResponse, error) {
	resp := &securitypb.ListUserGlobalPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "list-user-global", req, resp); forwarded {
		return resp, err
	}
	roles := ss.s.callerRoles(ctx)
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	resp.Permissions = map[string]*securitypb.GlobalPermissions{}
	for _, id := range roles {
		if role := ss.s.security.Roles[id]; role != nil {
			permissions := effectiveGlobal(role)
			if ss.s.opts.NoDeviceSetup || ss.s.opts.NoArchiveSetup || ss.s.opts.NoSettingsSetup {
				permissions.UnrestrictedAccess = securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO
			}
			removeFeature(permissions, securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP, ss.s.opts.NoDeviceSetup)
			removeFeature(permissions, securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP, ss.s.opts.NoArchiveSetup)
			removeFeature(permissions, securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP, ss.s.opts.NoSettingsSetup)
			resp.Permissions[id] = permissions
		}
	}
	return resp, nil
}

func (ss securityServer) ListUsers(ctx context.Context, req *securitypb.ListUsersRequest) (*securitypb.ListUsersResponse, error) {
	return ss.s.ListUsers(ctx, req)
}

// GetTimeZone отдаёт пояс из набора (Store.Timezone, с учётом патча набора).
// NGP: ../ngp.axxon/BL/NativeBL/TimeZonesManager.cpp:215-237 (Linux: timezone_id — IANA,
// timezone_name — «UTC+03:00»). UNVERIFIED: timezone_name не вычисляется из пояса, не заполняется.
func (ts tzServer) GetTimeZone(_ context.Context, _ *tzpb.GetTimeZoneRequest) (*tzpb.GetTimeZoneResponse, error) {
	s := ts.s
	s.mu.Lock()
	st := s.store
	s.mu.Unlock()
	if st == nil {
		return nil, status.Error(codes.Unavailable, "набор не загружен")
	}
	return &tzpb.GetTimeZoneResponse{
		CurrentTimezone: &tzpb.GetTimeZoneResponse_Timezone{TimezoneId: st.Timezone},
	}, nil
}

// CheckLogin: TAKEN — логин есть среди учёток набора без учёта регистра, FREE — нет,
// пустой логин — INVALID. NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3155-3200
// (CheckLogin с отключённым учётом регистра; ошибка разбора политики — INVALID).
// UNVERIFIED: что NGP отвечает на пустой логин именно INVALID, а не UNSPECIFIED.
func (ss securityServer) CheckLogin(ctx context.Context, req *securitypb.CheckLoginRequest) (*securitypb.CheckLoginResponse, error) {
	forwardedResp := &securitypb.CheckLoginResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "check-login", req, forwardedResp); forwarded {
		return forwardedResp, err
	}
	if req.GetLogin() == "" {
		return &securitypb.CheckLoginResponse{Result: securitypb.CheckLoginResponse_INVALID}, nil
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	for _, u := range ss.s.users {
		if strings.EqualFold(u.Login, req.GetLogin()) {
			return &securitypb.CheckLoginResponse{Result: securitypb.CheckLoginResponse_TAKEN}, nil
		}
	}
	return &securitypb.CheckLoginResponse{Result: securitypb.CheckLoginResponse_FREE}, nil
}
