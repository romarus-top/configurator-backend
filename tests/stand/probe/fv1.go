package main

// Проба ФВ-1 (план docs/plans/ФВ-1-фильтр-видимости.md:217-222): учётки visindex и visnarrow (П-С-179),
// формы канала О/R/W под visnarrow (П-С-180), время чтения всех AP стенда под visnarrow (П-С-181).
// Тела RPC — docs/dev-notes/ngp-ответы-видимость-1.md:124-189. Пароли новых учёток проба создаёт сама
// и дописывает в deploy/stand.env; не печатает ни пароли, ни токены.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
)

type fv1Account struct {
	login, role, name, envUser, envPass string
	global                              *securitypb.GlobalPermissions
}

// AP камер стенда (tests/stand/desired.json): камера 5 на Node1 — FORBID, камера 3 на Node2 — ONLY_ARCHIVE.
// До 2026-12-18 FORBID стоял на камере 2, но её удаляет тест api-bulk «устройства, папка, том», и сброс
// заводит её заново без прав (П-С-183). Камеру 5 тесты не удаляют (решение владельца (а)); restore снимает
// старый FORBID с камеры 2 (fv1OldForbidAP).
const (
	fv1ForbidAP    = "hosts/Node1/DeviceIpint.5/SourceEndpoint.video:0:0"
	fv1ArchiveAP   = "hosts/Node2/DeviceIpint.3/SourceEndpoint.video:0:0"
	fv1OldForbidAP = "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
)

func fv1Accounts() []fv1Account {
	return []fv1Account{
		{login: "visindex", role: "visIndex", name: "Индекс видимости",
			envUser: "CONFIGURATOR_STAND_VISINDEX_USER", envPass: "CONFIGURATOR_STAND_VISINDEX_PASSWORD",
			global: &securitypb.GlobalPermissions{UnrestrictedAccess: securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES}},
		// Право по умолчанию FULL (в теле вид-1 — FORBID): так у одной роли есть все три формы канала.
		{login: "visnarrow", role: "visNarrow", name: "Проверка видимости",
			envUser: "CONFIGURATOR_STAND_VISNARROW_USER", envPass: "CONFIGURATOR_STAND_VISNARROW_PASSWORD",
			global: &securitypb.GlobalPermissions{
				UnrestrictedAccess:  securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO,
				FeatureAccess:       []securitypb.EFeatureAccess{securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP},
				DefaultCameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_FULL,
			}},
	}
}

func fv1Password() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return "Fv1!x" + hex.EncodeToString(b[:]) + "789"
}

type fv1Probe struct {
	nodes, creds map[string]string
	n            *r2Node
	sec          securitypb.SecurityServiceClient
	auth         authpb.AuthenticationServiceClient
	t0           time.Time
}

func probeFV1(nodes, creds map[string]string, phases, via string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	p := &fv1Probe{nodes: nodes, creds: creds, n: n, sec: securitypb.NewSecurityServiceClient(n.cc),
		auth: authpb.NewAuthenticationServiceClient(n.cc), t0: time.Now()}
	if phases == "" {
		phases = "setup,roles,reads,forms,timing"
	}
	fmt.Printf("== -fv1 %s; фазы %s; узел подключения %s\n", time.Now().Format(time.RFC3339), phases, via)
	for _, ph := range strings.Split(phases, ",") {
		fmt.Printf("\n=== %s\n", ph)
		switch ph {
		case "setup":
			p.setup()
		case "roles":
			p.roles()
		case "reads":
			p.reads()
		case "forms":
			p.forms()
		case "timing":
			p.timing()
		case "perms":
			p.perms()
		case "restore":
			p.restoreNarrow()
		case "watch":
			p.watchNarrow()
		case "grant":
			p.grant()
		default:
			fail("неизвестная фаза -fv1 %q", ph)
		}
	}
}

func (p *fv1Probe) say(format string, a ...any) {
	fmt.Printf("[%7.2fs] %s\n", time.Since(p.t0).Seconds(), fmt.Sprintf(format, a...))
}

func (p *fv1Probe) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(ngp.WithToken(context.Background(), p.n.admin), 60*time.Second)
}

// setup заводит роль, пользователя, назначение и права; повторный запуск находит записи по имени.
func (p *fv1Probe) setup() {
	c, cancel := p.ctx()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListRoles: %v", err)
	}
	c, cancel = p.ctx()
	users, err := p.sec.ListUsers(c, &securitypb.ListUsersRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListUsers: %v", err)
	}
	for _, a := range fv1Accounts() {
		roleID, userID := "", ""
		for _, r := range roles.GetRoles() {
			if r.GetName() == a.role {
				roleID = r.GetIndex()
			}
		}
		for _, u := range users.GetUsers() {
			if strings.EqualFold(u.GetLogin(), a.login) {
				userID = u.GetIndex()
			}
		}
		req := &securitypb.ChangeConfigRequest{}
		if roleID == "" {
			roleID = p32UUID()
			req.AddedRoles = []*securitypb.Role{{Index: roleID, Name: a.role}}
		}
		assigned := false
		for _, as := range users.GetUserAssignments() {
			if as.GetUserId() == userID && as.GetRoleId() == roleID {
				assigned = true
			}
		}
		if userID == "" {
			userID = p32UUID()
			req.AddedUsers = []*securitypb.User{{Index: userID, Login: a.login, Name: a.name, Enabled: true}}
		}
		if !assigned {
			req.AddedUsersAssignments = []*securitypb.UserAssignment{{UserId: userID, RoleId: roleID}}
		}
		password := p.creds[a.envPass]
		newPassword := password == ""
		if newPassword {
			password = fv1Password()
			req.ModifiedUserPasswords = []*securitypb.UserPasswordAssignment{{UserIndex: userID, Password: password}}
		}
		var err error
		if len(req.AddedRoles)+len(req.AddedUsers)+len(req.AddedUsersAssignments)+len(req.ModifiedUserPasswords) > 0 {
			// Пустой ChangeConfig NGP может отклонить Internal "Operation failed" (ПЗ-2 приёмки ФВ-1): не шлём его.
			c, cancel := p.ctx()
			_, err = p.sec.ChangeConfig(c, req)
			cancel()
		}
		p.say("%s: ChangeConfig роль+%d пользователь+%d назначение+%d пароль+%d: %s", a.login,
			len(req.AddedRoles), len(req.AddedUsers), len(req.AddedUsersAssignments), len(req.ModifiedUserPasswords), r1ErrOK(err))
		if err != nil {
			continue
		}
		if newPassword {
			fv1SaveEnv(a.envUser, a.login, a.envPass, password)
			p.creds[a.envUser], p.creds[a.envPass] = a.login, password
		}
		c, cancel = p.ctx()
		_, err = p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{
			Permissions: map[string]*securitypb.GlobalPermissions{roleID: a.global}})
		cancel()
		p.say("%s: SetGlobalPermissions %s: %s", a.login, a.global.GetUnrestrictedAccess(), r1ErrOK(err))
		if a.login == "visnarrow" {
			// С повтором: одна попытка в П6 терялась на Internal "Operation failed" (П-С-183).
			p.restoreNarrow()
		}
		ok, code := p.loginOK(a.login, password)
		p.say("%s: вход %v %s", a.login, ok, code)
	}
}

func fv1SaveEnv(userKey, login, passKey, password string) {
	f, err := os.OpenFile("deploy/stand.env", os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fail("deploy/stand.env: %v", err)
	}
	defer f.Close()
	fmt.Fprintf(f, "\n# ФВ-1, П-С-179 (%s): учётка %s пробы -fv1\n%s=%s\n%s=%s\n", time.Now().Format("2006-01-02"), login, userKey, login, passKey, password)
}

func (p *fv1Probe) loginOK(login, password string) (bool, string) {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := p.auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{UserName: login, Password: password})
	if err != nil {
		return false, r1Err(err)
	}
	return r.GetErrorCode() == authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK, r.GetErrorCode().String()
}

// session входит под учёткой пробы; root — CONFIGURATOR_DEV_NGP_*.
func (p *fv1Probe) session(login string) (ngp.Session, *authpb.AuthenticateResponseEx) {
	user, pass := p.creds["CONFIGURATOR_DEV_NGP_USER"], p.creds["CONFIGURATOR_DEV_NGP_PASSWORD"]
	for _, a := range fv1Accounts() {
		if a.login == login {
			user, pass = p.creds[a.envUser], p.creds[a.envPass]
		}
	}
	if pass == "" {
		fail("нет пароля %s в deploy/stand.env: сначала фаза setup", login)
	}
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := p.auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{UserName: user, Password: pass})
	if err != nil || r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		fail("вход %s: %v %s", login, err, r.GetErrorCode())
	}
	return ngp.Session{Token: r.GetTokenValue(), UserID: r.GetUserId(), Login: user}, r
}

func (p *fv1Probe) uctx(s ngp.Session) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ngp.WithToken(context.Background(), s.Token), 120*time.Second)
}

// roles — roles_ids и is_unrestricted входа и продления (Н-247), сверка с ListRoles.
// grant — ЗАПИСЬ: visNarrow получает FULL на камеру 2 (показ ФВ-1, раздел 2.1, пункт 3). Вернуть FORBID — фаза setup.
func (p *fv1Probe) grant() {
	c, cancel := p.ctx()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListRoles: %v", err)
	}
	for _, r := range roles.GetRoles() {
		if r.GetName() != "visNarrow" {
			continue
		}
		c, cancel := p.ctx()
		resp, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{
			RoleToPermissions: map[string]*securitypb.ObjectsPermissions{r.GetIndex(): {CameraAccess: map[string]securitypb.ECameraAccess{
				fv1ForbidAP: securitypb.ECameraAccess_CAMERA_ACCESS_FULL}}}})
		cancel()
		p.say("visnarrow: SetObjectPermissions скрытая камера FULL: %s; failed=%v", r1ErrOK(err), resp.GetFailed())
		return
	}
	fail("роли visNarrow нет: сначала фаза setup")
}

// perms — только чтение: глобальные и объектные права ролей проб (ПЗ-2 приёмки ФВ-1).
func (p *fv1Probe) perms() {
	c, cancel := p.ctx()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListRoles: %v", err)
	}
	for _, a := range fv1Accounts() {
		roleID := ""
		for _, r := range roles.GetRoles() {
			if r.GetName() == a.role {
				roleID = r.GetIndex()
			}
		}
		if roleID == "" {
			p.say("%s: роли нет", a.role)
			continue
		}
		c, cancel := p.ctx()
		g, err := p.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: []string{roleID}})
		cancel()
		gp := g.GetPermissions()[roleID]
		p.say("%s %s: global %s unr=%s default_camera=%s features=%v", a.role, roleID, r1ErrOK(err),
			gp.GetUnrestrictedAccess(), gp.GetDefaultCameraAccess(), gp.GetFeatureAccess())
		c, cancel = p.ctx()
		o, err := p.sec.ListObjectPermissions(c, &securitypb.ListObjectPermissionsRequest{RoleId: roleID,
			CameraIds: []string{fv1ForbidAP, fv1ArchiveAP, fv1OldForbidAP}})
		cancel()
		p.say("%s: objects %s camera=%v unreachable=%v", a.role, r1ErrOK(err), o.GetPermissions().GetCameraAccess(), o.GetUnreachableObjects())
	}
}

func (p *fv1Probe) roles() {
	c, cancel := p.ctx()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListRoles: %v", err)
	}
	name := map[string]string{}
	for _, r := range roles.GetRoles() {
		name[r.GetIndex()] = r.GetName()
	}
	for _, login := range []string{"root", "visindex", "visnarrow"} {
		s, r := p.session(login)
		names := []string{}
		for _, id := range r.GetRolesIds() {
			names = append(names, name[id])
		}
		p.say("%s: AuthenticateEx2 roles_ids=%v (%v) is_unrestricted=%v", login, r.GetRolesIds(), names, r.GetIsUnrestricted())
		c, cancel := p.uctx(s)
		rr, err := p.auth.RenewSession2(c, &authpb.RenewSessionRequest{})
		cancel()
		p.say("%s: RenewSession2 %s roles_ids=%v is_unrestricted=%v", login, r1ErrOK(err), rr.GetRolesIds(), rr.GetIsUnrestricted())
	}
}

// reads — сверка чтений visindex и root (П-С-179): ListCameras, ListGroups, обход ListUnitsStream от root.
func (p *fv1Probe) reads() {
	for _, login := range []string{"root", "visindex", "visnarrow"} {
		s, _ := p.session(login)
		c, cancel := p.uctx(s)
		cams, err := p.n.conn.ListCameras(c, 100)
		cancel()
		aps := []string{}
		for _, cam := range cams {
			aps = append(aps, cam.AccessPoint)
		}
		sort.Strings(aps)
		p.say("%s: ListCameras %s; каналов %d: %v", login, r1ErrOK(err), len(aps), aps)
		c, cancel = p.uctx(s)
		groups, err := p.n.conn.ListGroups(c)
		cancel()
		p.say("%s: ListGroups %s; папок %d", login, r1ErrOK(err), len(groups))
		uids, forms := p.walk(s)
		p.say("%s: обход ListUnitsStream от root: юнитов %d; формы видеоканалов %v", login, len(uids), forms)
	}
}

// walk читает узлы стенда потоком ListUnitsStream без маски и считает uid всего поддерева.
func (p *fv1Probe) walk(s ngp.Session) ([]string, map[string]string) {
	seen := map[string]bool{}
	forms := map[string]string{}
	var visit func(u ngp.Unit)
	visit = func(u ngp.Unit) {
		seen[u.UID] = true
		if u.Type == "VideoChannel" {
			forms[u.UID] = fmt.Sprintf("props=%d name=%t", len(u.Properties), u.DisplayName != "")
		}
		for _, ch := range u.Children {
			visit(ch)
		}
	}
	c, cancel := p.uctx(s)
	units, notFound, unreachable, err := p.n.conn.ListUnitsStream(c, []string{"hosts/Node1", "hosts/Node2", "hosts/Node3"}, 0)
	cancel()
	if err != nil || len(unreachable)+len(notFound) > 0 {
		p.say("ListUnitsStream узлов: %s; not_found %v; unreachable %v", r1ErrOK(err), notFound, unreachable)
	}
	for _, u := range units {
		visit(u)
	}
	out := make([]string, 0, len(seen))
	for uid := range seen {
		out = append(out, uid)
	}
	sort.Strings(out)
	return out, forms
}

// forms — сырые дескрипторы трёх AP под visnarrow и root с маской 5 (П-С-180, правило решения 2 плана).
func (p *fv1Probe) forms() {
	aps := []string{fv1ForbidAP, fv1ArchiveAP, "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"}
	for _, login := range []string{"root", "visnarrow"} {
		s, _ := p.session(login)
		for _, mask := range []int32{0, 5} {
			msgs, units, notFound, unreachable, d, err := p.rawAP(s, aps, mask)
			p.say("%s маска %d: %s за %v; сообщений %d; not_found %v; unreachable %v", login, mask, r1ErrOK(err), d.Round(time.Millisecond), msgs, notFound, unreachable)
			for _, u := range units {
				p.say("  %s", fv1Describe(u, "  "))
			}
		}
	}
}

func fv1Describe(u *configpb.UnitDescriptor, indent string) string {
	ro, rw := 0, 0
	for _, pr := range u.GetProperties() {
		if pr.GetReadonly() {
			ro++
		} else {
			rw++
		}
	}
	s := fmt.Sprintf("%s type=%s ap=%s display_name=%t status=%s stripped=%t props=%d (readonly %d, правимых %d) traits=%d opaque_params=%d factory=%d destruction_args=%d children=%d",
		u.GetUid(), u.GetType(), u.GetAccessPoint(), u.GetDisplayName() != "", u.GetStatus(), u.GetStripped(),
		len(u.GetProperties()), ro, rw, len(u.GetTraits()), len(u.GetOpaqueParams()), len(u.GetFactory()), len(u.GetDestructionArgs()), len(u.GetUnits()))
	for _, ch := range u.GetUnits() {
		s += "\n" + indent + "    └ " + fv1Describe(ch, indent+"    ")
	}
	return s
}

func (p *fv1Probe) rawAP(s ngp.Session, aps []string, mask int32) (msgs int, units []*configpb.UnitDescriptor, notFound, unreachable []string, d time.Duration, err error) {
	c, cancel := p.uctx(s)
	defer cancel()
	start := time.Now()
	stream, err := configpb.NewConfigurationServiceClient(p.n.cc).ListUnitsByAccessPointsStream(c, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: aps, DisplayMode: mask})
	if err != nil {
		return 0, nil, nil, nil, time.Since(start), err
	}
	for {
		r, err := stream.Recv()
		if err == io.EOF {
			return msgs, units, notFound, unreachable, time.Since(start), nil
		}
		if err != nil {
			return msgs, units, notFound, unreachable, time.Since(start), err
		}
		msgs++
		units = append(units, r.GetUnits()...)
		notFound = append(notFound, r.GetNotFoundObjects()...)
		unreachable = append(unreachable, r.GetUnreachableObjects()...)
	}
}

// timing — чтение всех AP стенда (каналы ListCameras под root) под visnarrow одним потоком (П-С-181).
func (p *fv1Probe) timing() {
	root, _ := p.session("root")
	c, cancel := p.uctx(root)
	cams, err := p.n.conn.ListCameras(c, 100)
	cancel()
	if err != nil {
		fail("ListCameras root: %v", err)
	}
	aps := []string{}
	for _, cam := range cams {
		aps = append(aps, cam.AccessPoint)
	}
	s, _ := p.session("visnarrow")
	for i := 0; i < 3; i++ {
		msgs, units, notFound, unreachable, d, err := p.rawAP(s, aps, 5)
		hidden, ro, full := 0, 0, 0
		for _, u := range units {
			switch {
			case len(u.GetProperties()) == 0 && u.GetDisplayName() == "":
				hidden++
			case fv1AllReadonly(u):
				ro++
			default:
				full++
			}
		}
		p.say("visnarrow: %d AP маска 5: %s за %v; сообщений %d; units %d (непрозрачных %d, неизменяемых %d, полных %d); not_found %d; unreachable %d",
			len(aps), r1ErrOK(err), d.Round(time.Millisecond), msgs, len(units), hidden, ro, full, len(notFound), len(unreachable))
	}
}

func fv1AllReadonly(u *configpb.UnitDescriptor) bool {
	if len(u.GetProperties()) == 0 {
		return false
	}
	for _, pr := range u.GetProperties() {
		if !pr.GetReadonly() {
			return false
		}
	}
	return true
}

// restoreNarrow — вернуть visNarrow FORBID на камеру 5 и ONLY_ARCHIVE на камеру 3, снять FORBID с камеры 2, с повтором: подряд идущие
// записи к одному пакету NGP отвечает Internal "Operation failed" (П-С-183).
func (p *fv1Probe) restoreNarrow() {
	id := p.narrowRole()
	for i := 1; i <= 5; i++ {
		c, cancel := p.ctx()
		_, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{
			RoleToPermissions: map[string]*securitypb.ObjectsPermissions{id: {CameraAccess: map[string]securitypb.ECameraAccess{
				fv1ForbidAP: securitypb.ECameraAccess_CAMERA_ACCESS_FORBID, fv1ArchiveAP: securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE,
				fv1OldForbidAP: securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED}}}})
		cancel()
		p.say("visNarrow: восстановление FORBID/ONLY_ARCHIVE, попытка %d: %s", i, r1ErrOK(err))
		if err == nil {
			return
		}
		time.Sleep(time.Duration(i) * time.Second)
	}
}

func (p *fv1Probe) narrowRole() string {
	c, cancel := p.ctx()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	cancel()
	if err != nil {
		fail("ListRoles: %v", err)
	}
	for _, r := range roles.GetRoles() {
		if r.GetName() == "visNarrow" {
			return r.GetIndex()
		}
	}
	fail("роли visNarrow нет: сначала фаза setup")
	return ""
}

// watchNarrow — только чтение: право visNarrow на скрытую камеру (fv1ForbidAP) каждые 0,5 с до остановки, печать при смене.
func (p *fv1Probe) watchNarrow() {
	id := p.narrowRole()
	last := ""
	for {
		c, cancel := p.ctx()
		o, err := p.sec.ListObjectPermissions(c, &securitypb.ListObjectPermissionsRequest{RoleId: id, CameraIds: []string{fv1ForbidAP}})
		cancel()
		cur := r1ErrOK(err) + " " + o.GetPermissions().GetCameraAccess()[fv1ForbidAP].String()
		if cur != last {
			fmt.Printf("%s visNarrow скрытая камера: %s\n", time.Now().Format("15:04:05.000"), cur)
			last = cur
		}
		time.Sleep(500 * time.Millisecond)
	}
}
