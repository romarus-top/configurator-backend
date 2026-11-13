package fakengp

import (
	"context"
	"crypto/subtle"
	"time"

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
	passOK := subtle.ConstantTimeCompare([]byte(req.GetPassword()), []byte(s.opts.Password)) == 1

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
	exp := now.Add(s.opts.TokenTTL)
	val := newTokenValue()
	s.mu.Lock()
	s.tokens[val] = token{userID: u.ID, expires: exp}
	s.mu.Unlock()

	// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:938-944
	return &authpb.AuthenticateResponseEx{
		TokenName:  authTokenName,
		TokenValue: val,
		ExpiresAt:  exp.Format(expiresAtLayout),
		ExpiresIn:  int64(s.opts.TokenTTL / time.Second),
		UserId:     u.ID,
	}, nil
}

func denied(code authpb.AuthenticateResponseEx_EAuthenticateCode) *authpb.AuthenticateResponseEx {
	return &authpb.AuthenticateResponseEx{ErrorCode: code}
}
