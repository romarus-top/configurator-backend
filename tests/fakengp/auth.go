package fakengp

import (
	"context"
	"crypto/subtle"
	"time"

	"google.golang.org/grpc/metadata"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
)

// expiresAtLayout — базовый формат ISO 8601 без зоны и разделителей, время в UTC.
// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:942 (boost::posix_time::to_iso_string);
// формат — Н-2 в docs/dev-notes/ngp-ответы-0.0.md. На стенде не проверен (П0-2).
const expiresAtLayout = "20060102T150405"

func (s *Server) findUser(login string) (User, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, u := range s.users {
		if u.Login == login {
			return u, true
		}
	}
	return User{}, false
}

// AuthenticateEx2 проверяет пароль и выдаёт токен. Отказ приходит в error_code при статусе gRPC OK
// (Н-2, NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:72-122).
func (s *Server) AuthenticateEx2(_ context.Context, req *authpb.AuthenticateRequest) (*authpb.AuthenticateResponseEx, error) {
	u, ok := s.findUser(req.GetUserName())
	want := s.opts.Password
	if own, set := s.opts.Passwords[req.GetUserName()]; set {
		want = own
	}
	passOK := subtle.ConstantTimeCompare([]byte(req.GetPassword()), []byte(want)) == 1

	switch {
	case !ok:
		// Неизвестный логин — как неверный пароль.
		// NGP: ../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:1476-1479, :848-849
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS), nil
	case !u.Enabled:
		// UNVERIFIED: выключенная учётка отвечает кодом блокировки (4); в C++ отдельного «выключен» не найдено.
		// Заблокированному пользователю пароль не проверяют: NGP: ../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:851-855
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED), nil
	case !passOK:
		// NGP: ../ngp.axxon/CIS/InfraServer/SecurityManager.cpp:948-956, :973-977
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS), nil
	}

	now := s.opts.Now().UTC().Truncate(time.Second)
	ttl := s.tokenTTL()
	exp := now.Add(ttl)
	s.mu.Lock()
	val := newTokenValue(s.tokenKey, s.currentNodeLocked(), u.ID, exp)
	s.tokens[val] = token{userID: u.ID, expires: exp}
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
	if !u.Enabled {
		s.mu.Unlock()
		// NGP: ../ngp.axxon/CIS/SecurityManager/SecurityManagerImpl.cpp:844-848,
		// ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:793-797
		return denied(authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED), nil
	}

	now := s.opts.Now().UTC().Truncate(time.Second)
	ttl := s.opts.TokenTTL
	exp := now.Add(ttl)
	val := newTokenValue(s.tokenKey, s.currentNodeLocked(), u.ID, exp)
	// UNVERIFIED: П1-9 — старый токен не отзывается и действует до собственного срока.
	s.tokens[val] = token{userID: u.ID, expires: exp}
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

func (s *Server) tokenTTL() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.opts.TokenTTL
}

func denied(code authpb.AuthenticateResponseEx_EAuthenticateCode) *authpb.AuthenticateResponseEx {
	return &authpb.AuthenticateResponseEx{ErrorCode: code}
}
