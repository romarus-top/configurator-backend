package ngp

import (
	"context"
	"time"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
)

// expiresAtLayout — формат expires_at: YYYYMMDDTHHMMSS в UTC без зоны (Н-2).
// NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:942
const expiresAtLayout = "20060102T150405"

// Session — результат успешного входа.
type Session struct {
	Token  string
	UserID string
	Login  string
	// ExpiresAt — срок токена; нулевое время — срок неизвестен.
	ExpiresAt time.Time
	// RoleIDs — роли из ответа NGP в исходном порядке.
	RoleIDs []string
}

// Authenticate входит в NGP через AuthenticateEx2. Ошибка всегда *problem.Problem.
// Успех проверяется по error_code == 0 и непустому token_value, а не по статусу gRPC (Н-2).
func (c *Conn) Authenticate(ctx context.Context, login, password string) (Session, error) {
	resp, err := c.auth.AuthenticateEx2(ctx, &authpb.AuthenticateRequest{UserName: login, Password: password})
	if err != nil {
		return Session{}, ToProblem(err)
	}
	if resp.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		return Session{}, loginProblem(resp)
	}
	if resp.GetTokenValue() == "" {
		return Session{}, loginProblem(&authpb.AuthenticateResponseEx{
			ErrorCode: authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR})
	}
	return Session{
		Token:     resp.GetTokenValue(),
		UserID:    resp.GetUserId(),
		RoleIDs:   resp.GetRolesIds(),
		Login:     login,
		ExpiresAt: parseExpiresAt(resp.GetExpiresAt(), resp.GetExpiresIn(), time.Now()),
	}, nil
}

// parseExpiresAt разбирает expires_at как UTC; при неудаче считает срок от expires_in (Н-2).
// Если ни то, ни другое не задаёт срок (дата не разобрана, expires_in <= 0), срок
// неизвестен: возвращается нулевое время, и токен живёт до первого UNAUTHENTICATED.
func parseExpiresAt(s string, expiresIn int64, now time.Time) time.Time {
	if t, err := time.ParseInLocation(expiresAtLayout, s, time.UTC); err == nil {
		return t
	}
	if expiresIn <= 0 {
		return time.Time{}
	}
	return now.Add(time.Duration(expiresIn) * time.Second)
}
