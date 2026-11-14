package ngp

import (
	"context"
	"errors"
	"fmt"
	"time"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// ErrLoginRequired — признак того, что продление невозможно и нужен вход паролем.
var ErrLoginRequired = errors.New("ngp: нужен вход")

// Renew продлевает живой токен через RenewSession2. Ошибка всегда *problem.Problem;
// при UNAUTHENTICATED она также совпадает с ErrLoginRequired через errors.Is.
// now — часы вызывающего для запасного расчёта ExpiresAt по expires_in.
func (c *Conn) Renew(ctx context.Context, s Session, now time.Time) (Session, error) {
	resp, err := c.auth.RenewSession2(WithToken(ctx, s.Token), &authpb.RenewSessionRequest{})
	if err != nil {
		p := ToProblem(err)
		if IsUnauthenticated(err) {
			return Session{}, fmt.Errorf("%w: %w", ErrLoginRequired, p)
		}
		return Session{}, p
	}
	if resp.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		// Удалённая учётка даёт GENERAL_ERROR, как и другие внутренние сбои
		// (../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:778, :815-822).
		// Отличить её здесь нельзя, поэтому применяем общую таблицу входа без повторного входа.
		return Session{}, loginProblem(resp)
	}
	if resp.GetUserId() != s.UserID {
		return Session{}, problem.New(502, problem.CodeUpstreamUnavailable, "NGP продлил сеанс другого пользователя")
	}
	if resp.GetTokenValue() == "" {
		return Session{}, problem.New(502, problem.CodeUpstreamUnavailable, "NGP не вернул новый токен")
	}
	return Session{
		Token:     resp.GetTokenValue(),
		UserID:    resp.GetUserId(),
		Login:     s.Login,
		ExpiresAt: parseExpiresAt(resp.GetExpiresAt(), resp.GetExpiresIn(), now),
	}, nil
}
