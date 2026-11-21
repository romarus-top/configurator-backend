package ngp

import (
	"context"
	"errors"
	"net"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

// ToProblem переводит ошибку вызова NGP в Problem. Тексты ошибок gRPC наружу не отдаются:
// в message попадает только код gRPC. nil даёт nil.
func ToProblem(err error) *problem.Problem {
	if err == nil {
		return nil
	}
	var p *problem.Problem
	if errors.As(err, &p) {
		return p
	}
	if errors.Is(err, context.Canceled) {
		// Код 503 выбран из перечня ProblemCode: отдельного кода отмены нет, а клиент,
		// отменивший запрос, ответа уже не читает.
		return problem.New(503, problem.CodeUpstreamUnavailable, "запрос к NGP отменён")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return problem.New(503, problem.CodeUpstreamUnavailable, "NGP не ответил вовремя")
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return problem.New(503, problem.CodeUpstreamUnavailable, "NGP недоступен")
	}
	st, ok := status.FromError(err)
	if !ok {
		return problem.New(502, problem.CodeUpstreamUnavailable, "ошибка при обращении к NGP")
	}
	switch st.Code() {
	case codes.Canceled:
		// Отмена, пришедшая статусом gRPC, — то же, что context.Canceled выше.
		return problem.New(503, problem.CodeUpstreamUnavailable, "запрос к NGP отменён")
	case codes.Unavailable, codes.DeadlineExceeded:
		return problem.New(503, problem.CodeUpstreamUnavailable, "NGP недоступен")
	case codes.Unauthenticated:
		return problem.New(401, problem.CodeUnauthorized, "NGP не принял токен")
	case codes.PermissionDenied:
		return problem.New(403, problem.CodePermissionDenied, "NGP запретил операцию")
	case codes.NotFound:
		return problem.New(404, problem.CodeNotFound, "объект не найден в NGP")
	default:
		return problem.New(502, problem.CodeUpstreamUnavailable, "NGP ответил ошибкой: код gRPC "+st.Code().String())
	}
}

// IsUnauthenticated сообщает, что NGP отклонил токен (gRPC UNAUTHENTICATED).
func IsUnauthenticated(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrLoginRequired) {
		return false
	}
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Status == 401 && p.Code == problem.CodeUnauthorized
	}
	st, ok := status.FromError(err)
	return ok && st.Code() == codes.Unauthenticated
}

// loginProblem переводит отказ входа (error_code при статусе gRPC OK) в Problem.
// Коды — Н-2 (docs/dev-notes/ngp-ответы-0.0.md, раздел 2); соответствие HTTP-статусам —
// предложено исполнителем Task 9, в Н-2 его нет.
func loginProblem(r *authpb.AuthenticateResponseEx) *problem.Problem {
	switch r.GetErrorCode() {
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_WRONG_CREDENTIALS:
		return problem.New(401, problem.CodeUnauthorized, "неверный логин или пароль")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_USER_LOCKED:
		return problem.New(403, problem.CodePermissionDenied, "пользователь заблокирован")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_IP_BLOCKED:
		return problem.New(403, problem.CodePermissionDenied, "вход с этого адреса запрещён")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_TIMEZONE_DENIED:
		return problem.New(403, problem.CodePermissionDenied, "вход запрещён расписанием")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_ALREADY_LOGGED:
		return problem.New(403, problem.CodePermissionDenied, "второй сеанс запрещён")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_SECOND_FACTOR_AUTH_NEEDED:
		// Второй фактор в план 0.0 не входит (Н-2).
		return problem.New(401, problem.CodeUnauthorized, "нужен второй фактор, он не поддерживается")
	case authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR:
		if r.GetErrorDescription().GetReachedConnectionLimit().GetValue() {
			return problem.New(503, problem.CodeUpstreamUnavailable, "NGP: достигнут лимит сеансов")
		}
		return problem.New(502, problem.CodeUpstreamUnavailable, "NGP: внутренняя ошибка входа")
	default:
		return problem.New(502, problem.CodeUpstreamUnavailable, "NGP отклонил вход: error_code "+r.GetErrorCode().String())
	}
}
