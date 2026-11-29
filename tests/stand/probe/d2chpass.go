package main

// Фаза chpass волны Д2 (П-С-37, только явно: -d2 -d2-phases chpass). Node3 входит в домен; проба
// убеждается, что вход root и системной учётки на Node3 отклонён (Д2-2), и на Node1 под root
// вызывает SecurityService.ChangeConfig с одним modified_user_passwords: узкому пользователю u1
// проба задаёт его ТЕКУЩИЙ пароль из deploy/stand.env. Права, роли и пароли не меняются
// (решение владельца П-Д-1: менять права нельзя), NGP лишь пишет новые ревизии пакетов
// security/SecurityManager.0 и security/ShadowPasswdBackend.0 (Н-Д3). Затем вход на Node3 раз в 2 с
// до 60 с, проверка входа u1 на Node1 и DropNode. Пароль в журнал и вывод не попадает.

import (
	"context"
	"strings"
	"time"

	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

func (p *d2Probe) phaseChpass() {
	const n = 0
	p.j.write(map[string]any{"kind": "cycle", "phase": "chpass", "cycle": n})
	user, pass := p.creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], p.creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]
	if user == "" || pass == "" {
		p.log("E", "[chpass] нет CONFIGURATOR_STAND_NARROW_NGP_* — фаза прервана")
		return
	}
	// Индекс u1 — из его собственного GetRestrictedConfig на Node1.
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	us, err := p.n1.conn.Authenticate(c, user, pass)
	cancel()
	if err != nil {
		p.log("E", "[chpass] вход u1 на Node1: %v — фаза прервана", err)
		return
	}
	c, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	rc, err := securitypb.NewSecurityServiceClient(p.n1.cc).GetRestrictedConfig(ngp.WithToken(c, us.Token), &securitypb.GetRestrictedConfigRequest{})
	cancel()
	if err != nil || rc.GetCurrentUser().GetIndex() == "" {
		p.log("E", "[chpass] индекс u1: %v — фаза прервана", errText(err))
		return
	}
	idx := rc.GetCurrentUser().GetIndex()
	p.log("H", "[chpass] u1 index=%s", idx)

	if w := p.where(); w != "free_nodes" {
		p.log("E", "[chpass] Node3 не свободен (%s) — фаза прервана", w)
		return
	}
	tAdd := time.Now()
	c, cancel = p.n1.ctx()
	st := p.add("chpass", c, p.n1.cc, nil)
	cancel()
	if st != "OK" {
		p.log("E", "[chpass] AddNode %s — фаза прервана", st)
		return
	}
	// Устойчивый отказ: Node3 в nodes и оба входа отклонены 5 опросов подряд (не меньше 40 с).
	p.authSeries(n, "после AddNode", tAdd, 90*time.Second, func(x d2Poll, streak int) bool {
		return time.Since(tAdd) > 40*time.Second && x.where == "nodes" && !x.rootOK && !x.sysOK && streak >= 5
	})
	pre := p.poll(n, "перед ChangeConfig", "перед ChangeConfig", tAdd, map[string]bool{})
	p.log("N3", "[chpass] перед ChangeConfig: Node3 в %s; root %s; sys %s", pre.where, pre.root, pre.sys)
	if pre.rootOK || pre.sysOK {
		p.log("W", "[chpass] вход на Node3 уже успешен до ChangeConfig — Д2-2 не воспроизвелась")
	}

	tCh := time.Now()
	c, cancel = p.n1.ctx()
	_, err = securitypb.NewSecurityServiceClient(p.n1.cc).ChangeConfig(c, &securitypb.ChangeConfigRequest{
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: idx, Password: pass}},
	})
	cancel()
	p.j.write(map[string]any{"kind": "chpass", "stream": "N1", "call": "ChangeConfig modified_user_passwords u1 (тот же пароль)",
		"err": errText(err), "since_add_ms": tCh.Sub(tAdd).Milliseconds()})
	p.log("N1", "[chpass] ChangeConfig modified_user_passwords u1 (тот же пароль): %s", errText(err))
	if err == nil {
		p.authSeries(n, "после ChangeConfig", tCh, 60*time.Second, func(x d2Poll, streak int) bool {
			return x.rootOK && x.sysOK && streak >= 3
		})
	}

	// u1 по-прежнему входит на Node1 тем же паролем.
	c, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	_, err = p.n1.conn.Authenticate(c, user, pass)
	cancel()
	p.j.write(map[string]any{"kind": "chpass", "stream": "N1", "call": "вход u1 после ChangeConfig", "err": errText(err)})
	p.log("N1", "[chpass] вход u1 на Node1 после ChangeConfig: %s", errText(err))

	tDrop := time.Now()
	p.drop("chpass", d1Node)
	p.authSeries(n, "после DropNode", tDrop, 180*time.Second, func(x d2Poll, streak int) bool {
		return x.where == "free_nodes" && !x.rootOK && !x.sysOK && !strings.Contains(x.root, "Unavailable") && streak >= 3
	})
}
