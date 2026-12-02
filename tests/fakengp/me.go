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

// GetRestrictedConfig отдаёт current_user владельца токена; all_users и all_roles пусты (Н-3).
// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3815-3866 (current_user через fillUser,
// index, login и name — :580-591).
func (ss securityServer) GetRestrictedConfig(ctx context.Context, _ *securitypb.GetRestrictedConfigRequest) (*securitypb.GetRestrictedConfigResponse, error) {
	u, ok := ss.s.callerUser(ctx)
	if !ok {
		// UNVERIFIED: ответ без current_user для токена, чьей учётки нет в наборе; токен без
		// записи отсекает перехватчик (UNAUTHENTICATED), сюда такой вызов не доходит.
		return &securitypb.GetRestrictedConfigResponse{}, nil
	}
	return &securitypb.GetRestrictedConfigResponse{
		CurrentUser: &securitypb.User{Index: u.ID, Login: u.Login, Name: u.Name, Enabled: u.Enabled},
	}, nil
}

// ListUserGlobalPermissions отдаёт глобальные права настройки устройств и архивов по выключателям
// стенда NoDeviceSetup и NoArchiveSetup (В-Б2).
// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4012-4035 — ответ содержит GlobalPermissions активных ролей.
func (ss securityServer) ListUserGlobalPermissions(_ context.Context, _ *emptypb.Empty) (*securitypb.ListUserGlobalPermissionsResponse, error) {
	ss.s.mu.Lock()
	noDeviceSetup := ss.s.opts.NoDeviceSetup
	noArchiveSetup := ss.s.opts.NoArchiveSetup
	ss.s.mu.Unlock()
	permissions := &securitypb.GlobalPermissions{FeatureAccess: []securitypb.EFeatureAccess{
		securitypb.EFeatureAccess_FEATURE_ACCESS_EXPORT,
		securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_UNPROTECTED_EXPORT,
		securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_SHOW_PRIVACY_VIDEO_IN_ARCHIVE,
	}}
	if !noDeviceSetup {
		permissions.FeatureAccess = append(permissions.FeatureAccess, securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP)
	}
	if !noArchiveSetup {
		permissions.FeatureAccess = append(permissions.FeatureAccess, securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP)
	}
	// UNVERIFIED: в наборе нет ролей, поэтому единственная запись имеет служебный идентификатор fake-role.
	return &securitypb.ListUserGlobalPermissionsResponse{Permissions: map[string]*securitypb.GlobalPermissions{
		"fake-role": permissions,
	}}, nil
}

// ListUsers отдаёт учётки набора одной страницей.
// UNVERIFIED: права USER_RIGHTS_SETUP_ACCESS_ALL и разбивка на страницы в подделке не моделируются.
func (ss securityServer) ListUsers(_ context.Context, _ *securitypb.ListUsersRequest) (*securitypb.ListUsersResponse, error) {
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	resp := &securitypb.ListUsersResponse{}
	for _, user := range ss.s.users {
		resp.Users = append(resp.Users, &securitypb.User{Index: user.ID, Login: user.Login, Name: user.Name, Enabled: user.Enabled})
	}
	return resp, nil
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
func (ss securityServer) CheckLogin(_ context.Context, req *securitypb.CheckLoginRequest) (*securitypb.CheckLoginResponse, error) {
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
