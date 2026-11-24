package ngp

import (
	"context"
	"fmt"

	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// LoginExists сообщает, есть ли учётка с таким логином, без пароля и без права настройки
// пользователей: CheckLogin — RPC для непривилегированных (Н-85,
// docs/dev-notes/ngp-ответы-стенд-с1.md, раздел 2). Регистр логина NGP не различает.
// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3155-3200 — LoginTaken → TAKEN,
// успешная проверка → FREE, ошибка политики → INVALID, CORBA → UNSPECIFIED.
// INVALID и UNSPECIFIED — ошибка, а не «логина нет».
func (c *Conn) LoginExists(ctx context.Context, login string) (bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.sec.CheckLogin(callCtx, &securitypb.CheckLoginRequest{Login: login})
	if err != nil {
		return false, ToProblem(err)
	}
	switch resp.GetResult() {
	case securitypb.CheckLoginResponse_TAKEN:
		return true, nil
	case securitypb.CheckLoginResponse_FREE:
		return false, nil
	}
	return false, fmt.Errorf("CheckLogin %q: NGP ответил %s", login, resp.GetResult())
}
