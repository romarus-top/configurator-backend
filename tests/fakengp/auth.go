package fakengp

import (
	"context"
	"crypto/subtle"
	"time"

	"google.golang.org/grpc/metadata"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
)

// expiresAtLayout — базовый формат ISO 8601 без зоны и разделителей, время в UTC.
// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:942 (boost::posix_time::to_iso_string);
// формат — Н-2 в docs/dev-notes/ngp-ответы-0.0.md. На стенде не проверен (П0-2).
const expiresAtLayout = "20060102T150405"

// AuthenticateEx2 проверяет пароль и выдаёт токен. Отказ приходит в error_code при статусе gRPC OK
// (Н-2, NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:72-122).
func (s *Server) AuthenticateEx2(_ context.Context, req *authpb.AuthenticateRequest) (*authpb.AuthenticateResponseEx, error) {
	now := s.opts.Now().UTC().Truncate(time.Second)
	s.mu.Lock()
	var u User
	userOK := false
	var record passwordRecord
	for _, candidate := range s.users {
		if candidate.Login == req.GetUserName() {
			u = candidate
			record = s.security.Passwords[candidate.ID]
			userOK = true
			break
		}
	}
	locked := !u.Enabled
	if lockedTill, err := time.ParseInLocation(expiresAtLayout, u.LockedTill, time.UTC); err == nil && lockedTill.After(now) {
		locked = true
	}
	passOK := userOK && subtle.ConstantTimeCompare([]byte(record.Digest), []byte(passwordDigest(req.GetPassword()))) == 1
	code := authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK
	switch {
	case !userOK:
		// Неизвестный логин — как неверный пароль.
		// NGP: ../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:1476-1479, :848-849
		code = authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS
	case locked:
		// NGP: ../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:1571-1580 —
		// блокируют enabled=false и будущий lockedTill.
		code = authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED
	case !passOK:
		code = authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS
		s.security.FailedLogins[u.ID]++
		policy := s.security.Policy
		if policy.GetMaximumFailedLogonAttempts() > 0 && s.security.FailedLogins[u.ID] >= policy.GetMaximumFailedLogonAttempts() {
			code = authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED
			if policy.GetAccountLockoutDurationMinutes() == 0 {
				// Стенд: docs/dev-notes/стенд-3.2-пробы.md:13 — нулевая длительность выключает учётку.
				s.security.Users[u.ID].Enabled = false
				s.security.Users[u.ID].LockedTill = ""
			} else {
				s.security.Users[u.ID].LockedTill = now.Add(time.Duration(policy.GetAccountLockoutDurationMinutes()) * time.Minute).Format(expiresAtLayout)
			}
			s.syncLegacyUsersLocked()
			s.publishSecurityEventLocked(securityPacket)
		}
	default:
		s.security.FailedLogins[u.ID] = 0
	}
	if code != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		s.mu.Unlock()
		return denied(code), nil
	}

	ttl := s.opts.TokenTTL
	exp := now.Add(ttl)
	val := newTokenValue(s.tokenKey, s.currentNodeLocked(), u.ID, exp)
	s.tokens[val] = token{userID: u.ID, roleIDs: s.security.roleIDs(u.ID), expires: exp}
	s.mu.Unlock()

	// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:938-944
	return &authpb.AuthenticateResponseEx{
		TokenName:  authTokenName,
		TokenValue: val,
		ExpiresAt:  exp.Format(expiresAtLayout),
		ExpiresIn:  int64(ttl / time.Second),
		UserId:     u.ID,
	}, nil
}

// RenewSession2 выдаёт новый токен владельца живого токена из метаданных.
// Истёкший токен отклоняет перехватчик до входа в обработчик.
// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:755-823
func (s *Server) RenewSession2(ctx context.Context, _ *authpb.RenewSessionRequest) (*authpb.AuthenticateResponseEx, error) {
	// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:765
	var value string
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if values := md.Get(authTokenName); len(values) == 1 {
			value = values[0]
		}
	}

	s.mu.Lock()
	current, tokenOK := s.tokenLocked(value)
	var u User
	userOK := false
	for _, candidate := range s.users {
		if candidate.ID == current.userID {
			u = candidate
			userOK = true
			break
		}
	}
	if !tokenOK || !userOK {
		s.mu.Unlock()
		// Удалённая учётка — GENERAL_ERROR при статусе OK.
		// NGP: ../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:840-842,
		// ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:815-822
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR), nil
	}
	now := s.opts.Now().UTC().Truncate(time.Second)
	lockedTill, lockedErr := time.ParseInLocation(expiresAtLayout, u.LockedTill, time.UTC)
	if !u.Enabled || (lockedErr == nil && lockedTill.After(now)) {
		s.mu.Unlock()
		// NGP: ../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:844-848,
		// ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:793-797
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED), nil
	}

	ttl := s.opts.TokenTTL
	exp := now.Add(ttl)
	val := newTokenValue(s.tokenKey, s.currentNodeLocked(), u.ID, exp)
	// UNVERIFIED: П1-9 — старый токен не отзывается и действует до собственного срока.
	s.tokens[val] = token{userID: u.ID, roleIDs: s.security.roleIDs(u.ID), expires: exp}
	s.mu.Unlock()

	// NGP: ../ngp.axxon/CIS/SecurityManager/TokenManager.cpp:52-53,
	// ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:938-945
	return &authpb.AuthenticateResponseEx{
		TokenName:  authTokenName,
		TokenValue: val,
		ExpiresAt:  exp.Format(expiresAtLayout),
		ExpiresIn:  int64(ttl / time.Second),
		UserId:     u.ID,
	}, nil
}

func denied(code authpb.AuthenticateResponseEx_EAuthenticateCode) *authpb.AuthenticateResponseEx {
	return &authpb.AuthenticateResponseEx{ErrorCode: code}
}
