package main

// Фаза rights пробы -p33 — П-С-118 (П33-6, docs/dev-notes/ngp-ответы-3.3.md:359-398):
// роль probe-p33r-* с FULL на один макрос, FORBID на камеру и default_macros_access FORBID,
// пользователь probe-p33u-* этой роли; от его имени — ListMacros, BatchGetMacros, ChangeMacros, LaunchMacro.
// ЗАПИСЬ: только probe-* роли, пользователь, их права и макросы probe-p33-*; уборка — p32Probe.clean и p33 clean.
// Макросы — проверка записи по камере с ветками abort: действий над устройствами нет. Пароль не печатается.

import (
	"context"
	"time"

	"google.golang.org/protobuf/proto"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
)

func p33CheckMacro(id, name, cam string, enabled bool) *logicpb.MacroConfig {
	check := &logicpb.MacroCheckRule{
		Type:         &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: cam}},
		SuccessRules: map[int32]*logicpb.MacroRule{1: p33Abort()},
		FailureRules: map[int32]*logicpb.MacroRule{1: p33Abort()},
	}
	return &logicpb.MacroConfig{Guid: id, Name: name, Mode: p33Common(enabled),
		Rules: map[int32]*logicpb.MacroRule{1: {Type: &logicpb.MacroRule_Check{Check: check}}}}
}

func (p *p33Probe) rights() {
	sec := &p32Probe{n: p.n, tag: p.tag, t0: p.t0, sec: securitypb.NewSecurityServiceClient(p.n.cc),
		auth: authpb.NewAuthenticationServiceClient(p.n.cc), groups: p.groups,
		dom: domainpb.NewDomainManagerClient(p.n.cc), touched: map[string]map[string]bool{}}
	defer sec.clean("rights: уборка ролей и пользователей", false)

	cam := p.camera()
	if cam == "" {
		return
	}
	p.say("камера пробы: %s", cam)
	m1 := p33CheckMacro(p32UUID(), p.name("r-full"), cam, true)
	m2 := p33CheckMacro(p32UUID(), p.name("r-none"), cam, true)
	if p.change("admin added m1, m2", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m1, m2}}) != nil {
		return
	}

	role := sec.addRole("probe-p33r-" + p.tag)
	if role == nil {
		return
	}
	c, cancel := p.ctx()
	_, err := sec.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		role.GetIndex(): {DefaultMacrosAccess: securitypb.EMacrosAccess_MACROS_ACCESS_FORBID},
	}})
	cancel()
	p.say("SetGlobalPermissions default_macros_access=FORBID: %s", r1ErrOK(err))
	c, cancel = p.ctx()
	_, err = sec.sec.SetMacrosPermissions(c, &securitypb.SetMacrosPermissionsRequest{RoleId: role.GetIndex(),
		MacrosAccess: map[string]securitypb.EMacrosAccess{m1.GetGuid(): securitypb.EMacrosAccess_MACROS_ACCESS_FULL}})
	cancel()
	p.say("SetMacrosPermissions m1=FULL: %s", r1ErrOK(err))
	res := sec.setCamera(role.GetIndex(), cam, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.say("SetObjectPermissions камера FORBID: %s failed=%v", r1ErrOK(res.err), res.failed)

	user := sec.addUser("probe-p33u-"+p.tag, role.GetIndex())
	if user == nil {
		return
	}
	pwd := p32Password()
	if err := sec.setPassword(user, pwd); err != nil {
		p.say("пароль пользователя: %s", r1Err(err))
		return
	}
	c, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	ar, err := sec.auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{UserName: user.GetLogin(), Password: pwd})
	cancel()
	if err != nil || ar.GetTokenValue() == "" {
		p.say("вход пользователя пробы: %s код=%s", r1ErrOK(err), ar.GetErrorCode())
		return
	}
	p.say("вход пользователя пробы: OK")
	uctx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(ngp.WithToken(context.Background(), ar.GetTokenValue()), 60*time.Second)
	}

	// 1. ListMacros и BatchGetMacros от пользователя.
	c, cancel = uctx()
	lr, err := p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	cancel()
	seen := map[string]bool{}
	for _, m := range lr.GetItems() {
		seen[m.GetGuid()] = true
	}
	p.say("user ListMacros FULL: %s, всего %d; m1 виден=%v, m2 виден=%v", r1ErrOK(err), len(lr.GetItems()), seen[m1.GetGuid()], seen[m2.GetGuid()])
	c, cancel = uctx()
	br, err := p.logic.BatchGetMacros(c, &logicpb.BatchGetMacrosRequest{MacrosIds: []string{m1.GetGuid(), m2.GetGuid()}})
	cancel()
	p.say("user BatchGetMacros [m1,m2]: %s, найдено %d, not_found=%d (m2 в not_found=%v)", r1ErrOK(err), len(br.GetItems()),
		len(br.GetNotFoundMacros()), len(br.GetNotFoundMacros()) == 1 && br.GetNotFoundMacros()[0] == m2.GetGuid())

	// 2. ChangeMacros от пользователя.
	uchange := func(label string, req *logicpb.ChangeMacrosRequest) error {
		c, cancel := uctx()
		defer cancel()
		_, err := p.logic.ChangeMacros(c, req)
		p.say("user ChangeMacros %s: %s", label, r1ErrOK(err))
		return err
	}
	m1b := proto.Clone(m1).(*logicpb.MacroConfig)
	m1b.Name = p.name("r-full-renamed")
	uchange("modified m1 (FULL на макрос, FORBID на камеру условия)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{m1b}})
	if got := p.get(m1.GetGuid()); got != nil {
		p.say("  admin читает m1: имя=%s", got.GetName())
	}
	m2b := proto.Clone(m2).(*logicpb.MacroConfig)
	m2b.Name = p.name("r-none-renamed")
	uchange("modified m2 (нет права на макрос)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{m2b}})
	uchange("removed m2 (нет права на макрос)", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{m2.GetGuid()}})
	m3 := p33CheckMacro(p32UUID(), p.name("r-new"), cam, true)
	uchange("added m3 (default FORBID)", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m3}})

	// 3. LaunchMacro от пользователя.
	ulaunch := func(label, id string) {
		c, cancel := uctx()
		defer cancel()
		_, err := p.logic.LaunchMacro(c, &logicpb.LaunchMacroRequest{MacroId: id})
		p.say("user LaunchMacro %s: %s", label, r1ErrOK(err))
	}
	time.Sleep(500 * time.Millisecond) // окно m_triggers после записи (П-С-116)
	ulaunch("m1 (FULL на макрос, FORBID на камеру)", m1.GetGuid())
	ulaunch("m2 (нет права)", m2.GetGuid())

	// 4. default_macros_access FULL: создание нового пользователем.
	c, cancel = p.ctx()
	_, err = sec.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		role.GetIndex(): {DefaultMacrosAccess: securitypb.EMacrosAccess_MACROS_ACCESS_FULL},
	}})
	cancel()
	p.say("SetGlobalPermissions default_macros_access=FULL: %s", r1ErrOK(err))
	// Первый прогон (stand_p33_rights.out.txt): сразу после смены default запуск m2 прошёл, а added/modified — нет.
	// Повторяем после паузы, чтобы отличить задержку применения прав от различия проверок.
	for _, wait := range []time.Duration{0, 2 * time.Second, 5 * time.Second} {
		time.Sleep(wait)
		p.say("--- через +%v после default FULL", wait)
		m4 := p33CheckMacro(p32UUID(), p.name("r-new2"), cam, true)
		uchange("added m4 (default FULL)", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m4}})
		uchange("modified m2 (default FULL, своего права нет)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{m2b}})
		ulaunch("m2 (default FULL)", m2.GetGuid())
		c, cancel = uctx()
		lr, err = p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED})
		cancel()
		p.say("user ListMacros: %s, всего %d", r1ErrOK(err), len(lr.GetItems()))
	}
	p.say("ИТОГ П-С-118: ответы выше; исполнение после выхода пользователя и user_role не проверялись")
}
