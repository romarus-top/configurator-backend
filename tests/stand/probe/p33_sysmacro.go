package main

// Фаза sysmacro пробы -p33 — П-С-124: макрос, который пишет системная учётка бакенда (вариант для
// строки приёмки api-automation.js:409). Проба входит той же учёткой, что и системная учётка бакенда
// (deploy/stand.env: CONFIGURATOR_DEV_NGP_USER и CONFIGURATOR_SYSTEM_NGP_USER совпадают — проверяется).
// Роли probe-p33r-*-forbid (default_macros_access FORBID) и probe-p33r-*-full (FULL), по пользователю
// probe-p33u-* на роль. Вопросы: какие объектные права на макрос NGP пишет при создании системой; видят
// ли и запускают его пользователи обеих ролей; закрывает ли объектное FORBID макрос роли с default FULL;
// снимает ли NGP объектные права при удалении макроса.
// ЗАПИСЬ: только probe-* роли, пользователи, их права и макросы probe-p33-*; макрос — один abort, действий
// над устройствами нет. Уборка — p32Probe.clean и фаза clean. Пароли не печатаются.

import (
	"context"
	"sort"
	"time"

	"google.golang.org/protobuf/proto"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
)

type p33User struct {
	label string
	role  *securitypb.Role
	token string
}

func (p *p33Probe) sysmacro() {
	sec := &p32Probe{n: p.n, tag: p.tag, t0: p.t0, sec: securitypb.NewSecurityServiceClient(p.n.cc),
		auth: authpb.NewAuthenticationServiceClient(p.n.cc), groups: p.groups,
		dom: domainpb.NewDomainManagerClient(p.n.cc), touched: map[string]map[string]bool{}}
	defer sec.clean("sysmacro: уборка ролей и пользователей", false)

	// 0. Роли и пользователи.
	mk := func(label string, def securitypb.EMacrosAccess) *p33User {
		time.Sleep(1500 * time.Millisecond)
		role := sec.addRole("probe-p33r-" + p.tag + "-" + label)
		if role == nil {
			return nil
		}
		time.Sleep(1500 * time.Millisecond)
		c, cancel := p.ctx()
		_, err := sec.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
			role.GetIndex(): {DefaultMacrosAccess: def},
		}})
		cancel()
		p.say("роль %s: SetGlobalPermissions default_macros_access=%s: %s", label, def, r1ErrOK(err))
		// Запись конфигурации безопасности сразу за предыдущей даёт XCurrentStateChanged (журнал InfraServer).
		time.Sleep(1500 * time.Millisecond)
		user := sec.addUser("probe-p33u-"+p.tag+"-"+label, role.GetIndex())
		if user == nil {
			return nil
		}
		pwd := p32Password()
		time.Sleep(1500 * time.Millisecond)
		if err := sec.setPassword(user, pwd); err != nil {
			p.say("пароль пользователя %s: %s", label, r1Err(err))
			return nil
		}
		c, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		ar, err := sec.auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{UserName: user.GetLogin(), Password: pwd})
		cancel()
		if err != nil || ar.GetTokenValue() == "" {
			p.say("вход пользователя %s: %s код=%s", label, r1ErrOK(err), ar.GetErrorCode())
			return nil
		}
		return &p33User{label: label, role: role, token: ar.GetTokenValue()}
	}
	forbid := mk("forbid", securitypb.EMacrosAccess_MACROS_ACCESS_FORBID)
	full := mk("full", securitypb.EMacrosAccess_MACROS_ACCESS_FULL)
	if forbid == nil || full == nil {
		return
	}
	users := []*p33User{forbid, full}

	// Все роли стенда — чтобы увидеть, кому NGP записал право на новый макрос.
	c, cancel := p.ctx()
	roles, err := sec.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		p.say("ListRoles: %s", r1Err(err))
		return
	}
	roleName := map[string]string{}
	var roleIDs []string
	for _, r := range roles.GetRoles() {
		roleName[r.GetIndex()] = r.GetName()
		roleIDs = append(roleIDs, r.GetIndex())
	}
	sort.Strings(roleIDs)
	p.say("ролей на стенде: %d", len(roleIDs))
	c, cancel = p.ctx()
	gp, err := sec.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: roleIDs})
	cancel()
	if err != nil {
		p.say("ListGlobalPermissions: %s", r1Err(err))
	} else {
		for _, id := range roleIDs {
			g := gp.GetPermissions()[id]
			p.say("  роль %q: default_macros_access=%s unrestricted=%v", roleName[id], g.GetDefaultMacrosAccess(), g.GetUnrestrictedAccess())
		}
	}
	perms := func(label, macro string) {
		var with []string
		for _, id := range roleIDs {
			c, cancel := p.ctx()
			lr, err := sec.sec.ListMacrosPermissions(c, &securitypb.ListMacrosPermissionsRequest{RoleId: id})
			cancel()
			if err != nil {
				p.say("  %s: ListMacrosPermissions роли %q: %s", label, roleName[id], r1Err(err))
				continue
			}
			if v, ok := lr.GetMacrosAccess()[macro]; ok {
				with = append(with, roleName[id]+"="+v.String())
			}
		}
		p.say("%s: объектные права на макрос у ролей: %v", label, with)
	}

	// 1. Системная учётка создаёт макрос.
	m := &logicpb.MacroConfig{Guid: p32UUID(), Name: p.name("sys"), Mode: p33Common(true),
		Rules: map[int32]*logicpb.MacroRule{1: p33Abort()}}
	perms("до создания", m.GetGuid())
	if p.change("system added m", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	time.Sleep(2 * time.Second) // применение прав до 2 с (П-С-118)
	perms("после создания", m.GetGuid())

	ucall := func(u *p33User) (context.Context, context.CancelFunc) {
		return context.WithTimeout(ngp.WithToken(context.Background(), u.token), 60*time.Second)
	}
	look := func(stage string) {
		for _, u := range users {
			c, cancel := ucall(u)
			lr, err := p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED})
			cancel()
			seen := false
			for _, it := range lr.GetItems() {
				if it.GetGuid() == m.GetGuid() {
					seen = true
				}
			}
			c, cancel = ucall(u)
			br, berr := p.logic.BatchGetMacros(c, &logicpb.BatchGetMacrosRequest{MacrosIds: []string{m.GetGuid()}})
			cancel()
			c, cancel = ucall(u)
			_, lerr := p.logic.LaunchMacro(c, &logicpb.LaunchMacroRequest{MacroId: m.GetGuid()})
			cancel()
			mod := proto.Clone(m).(*logicpb.MacroConfig)
			mod.Name = p.name("sys-by-" + u.label)
			c, cancel = ucall(u)
			_, merr := p.logic.ChangeMacros(c, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{mod}})
			cancel()
			p.say("%s, %s: ListMacros %s виден=%v; BatchGetMacros %s найдено=%d not_found=%d; LaunchMacro %s; ChangeMacros modified %s",
				stage, u.label, r1ErrOK(err), seen, r1ErrOK(berr), len(br.GetItems()), len(br.GetNotFoundMacros()), r1ErrOK(lerr), r1ErrOK(merr))
		}
		if got := p.get(m.GetGuid()); got != nil {
			p.say("  system читает m: имя=%s", got.GetName())
			if got.GetName() != m.GetName() {
				// Вернуть имя, чтобы следующий этап сравнивал с тем же макросом.
				p.change("system вернул имя m", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{m}})
			}
		}
	}
	look("default без объектного права")

	// 2. Системная учётка запускает.
	c, cancel = p.ctx()
	_, err = p.logic.LaunchMacro(c, &logicpb.LaunchMacroRequest{MacroId: m.GetGuid()})
	cancel()
	p.say("system LaunchMacro m: %s", r1ErrOK(err))

	// 3. Объектное FORBID на макрос роли с default FULL; объектное FULL роли с default FORBID.
	set := func(u *p33User, v securitypb.EMacrosAccess) {
		time.Sleep(1500 * time.Millisecond)
		c, cancel := p.ctx()
		_, err := sec.sec.SetMacrosPermissions(c, &securitypb.SetMacrosPermissionsRequest{RoleId: u.role.GetIndex(),
			MacrosAccess: map[string]securitypb.EMacrosAccess{m.GetGuid(): v}})
		cancel()
		p.say("SetMacrosPermissions роль %s m=%s: %s", u.label, v, r1ErrOK(err))
	}
	set(full, securitypb.EMacrosAccess_MACROS_ACCESS_FORBID)
	set(forbid, securitypb.EMacrosAccess_MACROS_ACCESS_FULL)
	time.Sleep(2 * time.Second)
	perms("после объектных прав", m.GetGuid())
	look("объектные: full-роли FORBID, forbid-роли FULL")

	// 4. Удаление макроса системой: остаются ли объектные права.
	if p.change("system removed m", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{m.GetGuid()}}) == nil {
		time.Sleep(2 * time.Second)
		perms("после удаления", m.GetGuid())
	}
	p.say("ИТОГ П-С-124: ответы выше")
}
