package ngp

import (
	"context"

	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

// MeInfo — данные текущего пользователя для GET /me.
type MeInfo struct {
	UserID, Login, Name, Timezone string
}

// Me собирает данные /me по Н-3 (docs/dev-notes/ngp-ответы-0.0.md, раздел 3).
// ctx должен нести токен (WithToken). Ошибки вызовов возвращаются как есть, без
// конвертации в Problem: Sessions.Do повторяет вход только по сырой gRPC-ошибке
// UNAUTHENTICATED; конвертировать нужно после Do.
//
//   - UserID — Session.UserID из AuthenticateEx2.user_id
//     (NGP: ../ngp.axxon/BL/NativeBL/AuthenticateService.cpp:944).
//   - Login и Name — SecurityService.GetRestrictedConfig.current_user, Н-3: обработчик берёт
//     владельца сессии и заполняет current_user через fillUser
//     (NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3815-3866, :580-591).
//   - Timezone — TimeZoneManager.GetTimeZone.current_timezone.timezone_id, Н-3: пояс ОС узла,
//     принявшего вызов; вызов дорогой, два запуска tzManager, и не кэшируется (в 0.0 нет
//     решения владельца, чей пояс считать поясом системы)
//     (NGP: ../ngp.axxon/BL/NativeBL/TimeZonesManager.cpp:215-237).
func (c *Conn) Me(ctx context.Context, s Session) (MeInfo, error) {
	info, err := c.MeUser(ctx, s)
	if err != nil {
		return MeInfo{}, err
	}
	info.Timezone, err = c.TimeZone(ctx)
	if err != nil {
		return MeInfo{}, err
	}
	return info, nil
}

// MeUser — поля Me без пояса: один GetRestrictedConfig (на стенде 2 мс).
func (c *Conn) MeUser(ctx context.Context, s Session) (MeInfo, error) {
	cfg, err := c.sec.GetRestrictedConfig(ctx, &securitypb.GetRestrictedConfigRequest{})
	if err != nil {
		return MeInfo{}, err
	}
	return MeInfo{
		UserID: s.UserID,
		Login:  cfg.GetCurrentUser().GetLogin(),
		Name:   cfg.GetCurrentUser().GetName(),
	}, nil
}

// TimeZone — пояс ОС узла, принявшего вызов. На стенде вызов идёт 1,8 с (находка Г-2,
// tests/stand/probe -me-timing), поэтому вызывающий его кэширует.
func (c *Conn) TimeZone(ctx context.Context) (string, error) {
	tz, err := c.tz.GetTimeZone(ctx, &tzpb.GetTimeZoneRequest{})
	if err != nil {
		return "", err
	}
	return tz.GetCurrentTimezone().GetTimezoneId(), nil
}
