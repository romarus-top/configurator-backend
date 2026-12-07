package main

// Проба этапа 3.2 (S3 плана docs/plans/3.2-права.md): П-С-92…П-С-104 без LDAP и аудита.
// ЗАПИСЬ: создаёт и удаляет только роли, пользователей и группы камер с именами probe-*;
// меняет только права этих ролей и возвращает их в UNSPECIFIED. Политика паролей после
// pwdfail и lock возвращается прежней. fanout останавливает и запускает задачу -p32-node2,
// не исключая узел из домена. Пароли, их производные, токены и параметры событий не печатаются.
//
//	go run ./tests/stand/probe -p32 -p32-phases snap,rev,race,pwdfail,encpwd,lastadmin,lock,inherit,clean
//	go run ./tests/stand/probe -p32 -p32-phases stuck   # ПС-1 3.2: застревание SecurityManager и толчки

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
)

var p32AllPhases = []string{"snap", "rev", "race", "pwdfail", "encpwd", "lastadmin", "lock", "inherit", "fanout", "bulk", "stuck", "unstick", "clean"}
var p32DefaultPhases = []string{"snap", "rev", "race", "pwdfail", "encpwd", "lastadmin", "lock", "inherit", "clean"}

func p32PhaseList(raw string) []string {
	want := map[string]bool{}
	if strings.TrimSpace(raw) == "" {
		for _, ph := range p32DefaultPhases {
			want[ph] = true
		}
	} else {
		for _, ph := range strings.Split(raw, ",") {
			want[strings.TrimSpace(ph)] = true
		}
		want["clean"] = true
	}
	out := make([]string, 0, len(p32AllPhases))
	for _, ph := range p32AllPhases {
		if want[ph] {
			out = append(out, ph)
		}
	}
	return out
}

func p32ProbeName(name string) bool { return strings.HasPrefix(name, "probe-") }

func p32UUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("случайный UUID: %v", err))
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s", hex.EncodeToString(b[0:4]), hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]), hex.EncodeToString(b[8:10]), hex.EncodeToString(b[10:16]))
}

func p32Password() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("случайный пароль: %v", err))
	}
	return "P32!x" + hex.EncodeToString(b[:]) + "789"
}

type p32Probe struct {
	n      *r2Node
	via    string
	node2  string
	cam    string
	tag    string
	t0     time.Time
	sec    securitypb.SecurityServiceClient
	auth   authpb.AuthenticationServiceClient
	groups groupspb.GroupManagerClient
	dom    domainpb.DomainManagerClient

	mu      sync.Mutex
	touched map[string]map[string]bool
}

func probeP32(nodes, creds map[string]string, phases, via, node2, cam string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	p := &p32Probe{
		n: n, via: via, node2: node2, cam: cam, tag: time.Now().Format("150405.000000000"),
		t0: time.Now(), sec: securitypb.NewSecurityServiceClient(n.cc), auth: authpb.NewAuthenticationServiceClient(n.cc),
		groups: groupspb.NewGroupManagerClient(n.cc), dom: domainpb.NewDomainManagerClient(n.cc),
		touched: map[string]map[string]bool{},
	}
	list := p32PhaseList(phases)
	fmt.Printf("== -p32 %s; фазы %v; узел подключения %s\n", time.Now().Format(time.RFC3339), list, via)
	for _, ph := range list {
		p.run(ph)
	}
}

func (p *p32Probe) say(format string, a ...any) {
	fmt.Printf("[%7.2fs] %s\n", time.Since(p.t0).Seconds(), fmt.Sprintf(format, a...))
}

func (p *p32Probe) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(ngp.WithToken(context.Background(), p.n.admin), 60*time.Second)
}

func (p *p32Probe) run(ph string) {
	fmt.Printf("\n=== %s\n", ph)
	defer func() {
		if v := recover(); v != nil {
			p.say("фаза %s прервана паникой: %v", ph, v)
		}
		if ph != "clean" {
			p.clean("defer "+ph, false)
		}
	}()
	switch ph {
	case "snap":
		p.snap()
	case "rev":
		p.rev()
	case "race":
		p.race()
	case "pwdfail":
		p.pwdFail()
	case "encpwd":
		p.encPwd()
	case "lastadmin":
		p.lastAdmin()
	case "lock":
		p.lock()
	case "inherit":
		p.inherit()
	case "fanout":
		p.fanout()
	case "bulk":
		p.bulk()
	case "stuck":
		p.stuck()
	case "unstick":
		p.unstick()
	case "clean":
		p.clean("явная clean", true)
	}
}

func (p *p32Probe) roles() ([]*securitypb.Role, error) {
	var out []*securitypb.Role
	token := ""
	for page := 0; page < 1000; page++ {
		c, cancel := p.ctx()
		r, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 100, PageToken: token})
		cancel()
		if err != nil {
			return out, err
		}
		out = append(out, r.GetRoles()...)
		token = r.GetNextPageToken()
		if token == "" {
			return out, nil
		}
	}
	return out, fmt.Errorf("ListRoles превысил предел страниц")
}

func (p *p32Probe) users() ([]*securitypb.User, []*securitypb.UserAssignment, error) {
	var users []*securitypb.User
	var assignments []*securitypb.UserAssignment
	token := ""
	for page := 0; page < 10000; page++ {
		c, cancel := p.ctx()
		r, err := p.sec.ListUsers(c, &securitypb.ListUsersRequest{PageSize: 100, PageToken: token})
		cancel()
		if err != nil {
			return users, assignments, err
		}
		users = append(users, r.GetUsers()...)
		assignments = append(assignments, r.GetUserAssignments()...)
		token = r.GetNextPageToken()
		if token == "" {
			return users, assignments, nil
		}
	}
	return users, assignments, fmt.Errorf("ListUsers превысил предел страниц")
}

func (p *p32Probe) role(id string) *securitypb.Role {
	roles, err := p.roles()
	if err != nil {
		p.say("ListRoles для чтения роли: %s", r1Err(err))
		return nil
	}
	for _, r := range roles {
		if r.GetIndex() == id {
			return r
		}
	}
	return nil
}

func (p *p32Probe) user(id string) *securitypb.User {
	users, _, err := p.users()
	if err != nil {
		p.say("ListUsers для чтения пользователя: %s", r1Err(err))
		return nil
	}
	for _, u := range users {
		if u.GetIndex() == id {
			return u
		}
	}
	return nil
}

func (p *p32Probe) addRole(name string) *securitypb.Role {
	r := &securitypb.Role{Index: p32UUID(), Name: name}
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{r}})
	cancel()
	p.say("ChangeConfig добавление роли %s: %s", name, r1ErrOK(err))
	if err != nil {
		return nil
	}
	return r
}

func (p *p32Probe) addUser(login string, roleID string) *securitypb.User {
	u := &securitypb.User{Index: p32UUID(), Login: login, Name: login, Enabled: true}
	req := &securitypb.ChangeConfigRequest{AddedUsers: []*securitypb.User{u}}
	if roleID != "" {
		req.AddedUsersAssignments = []*securitypb.UserAssignment{{UserId: u.GetIndex(), RoleId: roleID}}
	}
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, req)
	cancel()
	p.say("ChangeConfig добавление пользователя %s: %s", login, r1ErrOK(err))
	if err != nil {
		return nil
	}
	return u
}

func (p *p32Probe) changeRole(id, comment string) error {
	r := p.role(id)
	if r == nil {
		return fmt.Errorf("роль не найдена")
	}
	r = proto.Clone(r).(*securitypb.Role)
	r.Comment = comment
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{ModifiedRoles: []*securitypb.Role{r}})
	cancel()
	return err
}

func (p *p32Probe) changeUser(u *securitypb.User, passwords ...*securitypb.UserPasswordAssignment) error {
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{
		ModifiedUsers: []*securitypb.User{u}, ModifiedUserPasswords: passwords,
	})
	cancel()
	return err
}

func (p *p32Probe) setPassword(u *securitypb.User, password string) error {
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: u.GetIndex(), Password: password}},
	})
	cancel()
	return err
}

func (p *p32Probe) authOK(login, password string) (bool, string) {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	r, err := p.auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{UserName: login, Password: password})
	cancel()
	if err != nil {
		return false, r1Err(err)
	}
	return r.GetErrorCode() == authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK && r.GetTokenValue() != "", r.GetErrorCode().String()
}

func p32FieldNames(m proto.Message) []string {
	set := map[string]bool{}
	var walk func(protoreflect.Message)
	walk = func(msg protoreflect.Message) {
		msg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
			name := string(fd.Name())
			lower := strings.ToLower(name)
			if strings.Contains(lower, "password") || strings.Contains(lower, "secret") ||
				strings.Contains(lower, "hash") || strings.Contains(lower, "token") {
				set[name+"=<есть>"] = true
				return true
			}
			set[name] = true
			if fd.IsList() && fd.Kind() == protoreflect.MessageKind {
				list := v.List()
				for i := 0; i < list.Len(); i++ {
					walk(list.Get(i).Message())
				}
			} else if fd.IsMap() && fd.MapValue().Kind() == protoreflect.MessageKind {
				v.Map().Range(func(_ protoreflect.MapKey, mv protoreflect.Value) bool {
					walk(mv.Message())
					return true
				})
			} else if !fd.IsList() && !fd.IsMap() && fd.Kind() == protoreflect.MessageKind {
				walk(v.Message())
			}
			return true
		})
	}
	if m != nil {
		walk(m.ProtoReflect())
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func p32HasField(m proto.Message, name string) bool {
	if m == nil {
		return false
	}
	return m.ProtoReflect().Descriptor().Fields().ByName(protoreflect.Name(name)) != nil
}

func p32RevisionFields(m proto.Message) []string {
	if m == nil {
		return nil
	}
	var out []string
	fields := m.ProtoReflect().Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		name := string(fields.Get(i).Name())
		if strings.Contains(name, "revision") || strings.Contains(name, "etag") || strings.Contains(name, "version") {
			out = append(out, name)
		}
	}
	return out
}

// --- П-С-97: только чтение ---

func (p *p32Probe) snap() {
	defer p.say("ИТОГ П-С-97: снимок полей и прав прочитан, значения секретных полей не выводились")
	roles, err := p.roles()
	p.say("ListRoles: ролей=%d ошибка=%s", len(roles), r1ErrOK(err))
	if len(roles) > 0 {
		p.say("поля Role в ответе: %v", p32FieldNames(roles[0]))
	}
	users, assignments, err := p.users()
	p.say("ListUsers: пользователей=%d назначений=%d ошибка=%s", len(users), len(assignments), r1ErrOK(err))
	if len(users) > 0 {
		u := users[0]
		p.say("поля User в ответе: %v", p32FieldNames(u))
		for _, name := range []string{"groups", "has_password", "password_by_admin", "last_login", "last_login_date"} {
			p.say("User.%s: поле %s", name, p32Presence(p32HasField(u, name)))
		}
	}
	if len(assignments) > 0 {
		a := assignments[0]
		p.say("поля UserAssignment в ответе: %v", p32FieldNames(a))
		for _, name := range []string{"until", "roles_until", "date_expires", "expires"} {
			p.say("UserAssignment.%s: поле %s", name, p32Presence(p32HasField(a, name)))
		}
	}
	roleIDs := make([]string, 0, len(roles))
	for _, r := range roles {
		roleIDs = append(roleIDs, r.GetIndex())
	}
	c, cancel := p.ctx()
	gp, err := p.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: roleIDs})
	cancel()
	p.say("ListGlobalPermissions всех ролей: ролей=%d ошибка=%s поля=%v", len(gp.GetPermissions()), r1ErrOK(err), p32FieldNames(gp))
	c, cancel = p.ctx()
	groups, err := p.sec.ListGroupsPermissions(c, &securitypb.ListGroupsPermissionsRequest{RoleIds: roleIDs})
	cancel()
	p.say("ListGroupsPermissions: ролей=%d not_found_groups=%d ошибка=%s поля=%v", len(groups.GetPermissions()), len(groups.GetNotFoundGroups()), r1ErrOK(err), p32FieldNames(groups))
	c, cancel = p.ctx()
	policies, err := p.sec.GetPolicies(c, &securitypb.GetPoliciesRequest{})
	cancel()
	p.say("GetPolicies: политик=%d ошибка=%s поля=%v", len(policies.GetPwdPolicy()), r1ErrOK(err), p32FieldNames(policies))
	p.say("публичная модель локальных групп пользователей: отсутствует; GroupManager.ListGroups относится к папкам камер, SGroup — к RBAC")
}

func p32Presence(ok bool) string {
	if ok {
		return "есть"
	}
	return "отсутствует"
}

// --- события для П-С-92: тело и параметры нарочно не разбираются ---

type p32Event struct {
	at       time.Time
	kind     string
	subjects []string
}

type p32Events struct {
	cancel context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
	items  []p32Event
}

func (p *p32Probe) openEvents() *p32Events {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), p.n.admin))
	w := &p32Events{cancel: cancel, done: make(chan struct{})}
	st, err := eventspb.NewDomainNotifierClient(p.n.cc).PullEvents(ctx, &eventspb.PullEventsRequest{
		SubscriptionId: "cfg-probe-p32-" + p32UUID(), Filters: evFilters("all"),
	})
	if err != nil {
		p.say("PullEvents: %s", r1Err(err))
		cancel()
		close(w.done)
		return w
	}
	go func() {
		defer close(w.done)
		for {
			r, err := st.Recv()
			if err != nil {
				return
			}
			now := time.Now()
			w.mu.Lock()
			for _, it := range r.GetItems() {
				w.items = append(w.items, p32Event{at: now, kind: it.GetEventType().String(), subjects: append([]string(nil), it.GetSubjects()...)})
			}
			w.mu.Unlock()
		}
	}()
	return w
}

func (w *p32Events) close() {
	w.cancel()
	<-w.done
}

func (w *p32Events) since(at time.Time) []p32Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []p32Event
	for _, it := range w.items {
		if !it.at.Before(at) {
			out = append(out, it)
		}
	}
	return out
}

func (p *p32Probe) printEvents(w *p32Events, label string, at time.Time) {
	time.Sleep(3 * time.Second)
	items := w.since(at)
	p.say("%s: событий за 3 с = %d", label, len(items))
	for _, it := range items {
		p.say("  событие time=%s type=%s subjects=%v", it.at.Format(time.RFC3339Nano), it.kind, it.subjects)
	}
}

// --- П-С-92: ревизии и события ---

func (p *p32Probe) rev() {
	defer p.say("ИТОГ П-С-92: ответы, события и итог параллельных ChangeConfig напечатаны выше")
	role := p.addRole("probe-rev-" + p.tag)
	if role == nil {
		return
	}
	w := p.openEvents()
	defer w.close()
	groupID := p32UUID()
	c, cancel := p.ctx()
	_, err := p.groups.ChangeGroups(c, &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{GroupId: groupID, Name: "probe-rev-grp-" + p.tag}}})
	cancel()
	p.say("ChangeGroups добавление пробной группы: %s", r1ErrOK(err))

	at := time.Now()
	err = p.changeRole(role.GetIndex(), "rev-1")
	p.say("ChangeConfig comment: %s поля ревизии ответа=%v", r1ErrOK(err), p32RevisionFields(&securitypb.ChangeConfigResponse{}))
	p.printEvents(w, "ChangeConfig", at)

	at = time.Now()
	c, cancel = p.ctx()
	_, err = p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		role.GetIndex(): {MapsAccess: securitypb.EMapAccess_MAP_ACCESS_VIEW_ONLY},
	}})
	cancel()
	p.say("SetGlobalPermissions: %s поля ревизии ответа=%v", r1ErrOK(err), p32RevisionFields(&securitypb.SetGlobalPermissionsResponse{}))
	p.printEvents(w, "SetGlobalPermissions", at)

	at = time.Now()
	c, cancel = p.ctx()
	gr, err := p.sec.SetGroupsPermissions(c, &securitypb.SetGroupsPermissionsRequest{Permissions: []*securitypb.RoleBasedGroupsPermissions{{
		RoleId: role.GetIndex(), GroupsPermissions: map[string]*securitypb.GroupPermissions{groupID: {CameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING}},
	}}})
	cancel()
	p.say("SetGroupsPermissions: %s not_found=%v", r1ErrOK(err), gr.GetNotFoundGroups())
	p.printEvents(w, "SetGroupsPermissions", at)

	if camera := p.pickCamera("", p.via); camera != nil {
		at = time.Now()
		r := p.setCamera(role.GetIndex(), camera.AccessPoint, securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
		p.say("SetObjectPermissions: %s failed=%v", r1ErrOK(r.err), r.failed)
		p.printEvents(w, "SetObjectPermissions", at)
	} else {
		p.say("SetObjectPermissions: камера не найдена")
	}

	macroID := "00000000-0000-0000-0000-000000000000"
	at = time.Now()
	c, cancel = p.ctx()
	_, err = p.sec.SetMacrosPermissions(c, &securitypb.SetMacrosPermissionsRequest{RoleId: role.GetIndex(), MacrosAccess: map[string]securitypb.EMacrosAccess{macroID: securitypb.EMacrosAccess_MACROS_ACCESS_FORBID}})
	cancel()
	p.say("SetMacrosPermissions: %s", r1ErrOK(err))
	p.printEvents(w, "SetMacrosPermissions", at)
	defer func() {
		c, cancel := p.ctx()
		_, err := p.sec.SetMacrosPermissions(c, &securitypb.SetMacrosPermissionsRequest{RoleId: role.GetIndex(), MacrosAccess: map[string]securitypb.EMacrosAccess{macroID: securitypb.EMacrosAccess_MACROS_ACCESS_UNSPECIFIED}})
		cancel()
		p.say("уборка SetMacrosPermissions: %s", r1ErrOK(err))
	}()

	type answer struct{ label, result string }
	answers := make(chan answer, 2)
	for _, label := range []string{"parallel-A", "parallel-B"} {
		go func() {
			answers <- answer{label: label, result: r1ErrOK(p.changeRole(role.GetIndex(), label))}
		}()
	}
	for i := 0; i < 2; i++ {
		a := <-answers
		p.say("параллельный ChangeConfig %s: %s", a.label, a.result)
	}
	if got := p.role(role.GetIndex()); got != nil {
		p.say("итоговый comment=%q", got.GetComment())
	}
	p.say("ListRoles/ListUsers/GetPolicies поля revision/etag/version: %v/%v/%v",
		p32RevisionFields(&securitypb.ListRolesResponse{}), p32RevisionFields(&securitypb.ListUsersResponse{}), p32RevisionFields(&securitypb.GetPoliciesResponse{}))
}

// --- П-С-102: гонка общего пакета ---

func (p *p32Probe) race() {
	defer p.say("ИТОГ П-С-102: 20 пар SetGlobalPermissions/ChangeConfig выполнены, исходы посчитаны по кодам")
	role := p.addRole("probe-race-" + p.tag)
	if role == nil {
		return
	}
	type result struct{ op, code string }
	results := make(chan result, 40)
	for i := 0; i < 20; i++ {
		go func(n int) {
			c, cancel := p.ctx()
			_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
				role.GetIndex(): {MapsAccess: securitypb.EMapAccess_MAP_ACCESS_VIEW_ONLY},
			}})
			cancel()
			results <- result{op: "SetGlobalPermissions", code: status.Code(err).String()}
		}(i)
		go func(n int) {
			err := p.changeRole(role.GetIndex(), fmt.Sprintf("race-%02d", n))
			results <- result{op: "ChangeConfig", code: status.Code(err).String()}
		}(i)
	}
	counts := map[string]int{}
	for i := 0; i < 40; i++ {
		r := <-results
		counts[r.op+" "+r.code]++
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		p.say("исход %s: %d", key, counts[key])
	}
	if got := p.role(role.GetIndex()); got != nil {
		p.say("роль после гонки читается, comment=%q", got.GetComment())
	}
}

// --- политика ---

func (p *p32Probe) policies() (*securitypb.GetPoliciesResponse, error) {
	c, cancel := p.ctx()
	r, err := p.sec.GetPolicies(c, &securitypb.GetPoliciesRequest{})
	cancel()
	return r, err
}

func (p *p32Probe) writePolicies(policies []*securitypb.PasswordPolicy) error {
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{ModifiedPwdPolicy: &securitypb.PasswordPoliciesModification{
		Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA, Data: policies,
	}})
	cancel()
	return err
}

func (p *p32Probe) restorePolicies(old *securitypb.GetPoliciesResponse) {
	if old == nil {
		return
	}
	policies := make([]*securitypb.PasswordPolicy, 0, len(old.GetPwdPolicy()))
	for _, item := range old.GetPwdPolicy() {
		policies = append(policies, proto.Clone(item).(*securitypb.PasswordPolicy))
	}
	err := p.writePolicies(policies)
	p.say("возврат прежней политики: %s", r1ErrOK(err))
}

func clonePolicy(policy *securitypb.PasswordPolicy) *securitypb.PasswordPolicy {
	return proto.Clone(policy).(*securitypb.PasswordPolicy)
}

func p32ChangedPolicies(old *securitypb.GetPoliciesResponse, changed *securitypb.PasswordPolicy) []*securitypb.PasswordPolicy {
	out := make([]*securitypb.PasswordPolicy, 0, len(old.GetPwdPolicy()))
	for i, policy := range old.GetPwdPolicy() {
		if i == 0 {
			out = append(out, changed)
		} else {
			out = append(out, clonePolicy(policy))
		}
	}
	return out
}

// --- П-С-93: отказ повторного пароля после основной записи ---

func (p *p32Probe) pwdFail() {
	defer p.say("ИТОГ П-С-93: код ChangeConfig, фактический comment и вход P1/P2 напечатаны без паролей")
	role := p.addRole("probe-pw-role-" + p.tag)
	if role == nil {
		return
	}
	user := p.addUser("probe-pw-"+p.tag, role.GetIndex())
	if user == nil {
		return
	}
	policy, err := p.policies()
	if err != nil || len(policy.GetPwdPolicy()) == 0 {
		p.say("GetPolicies: %s, политик=%d — фаза остановлена до смены пароля", r1ErrOK(err), len(policy.GetPwdPolicy()))
		return
	}
	defer p.restorePolicies(policy)
	history := policy.GetPwdPolicy()[0].GetPasswordHistoryCount()
	p.say("GetPolicies.password_history_count=%d", history)
	if history == 0 {
		changed := clonePolicy(policy.GetPwdPolicy()[0])
		changed.PasswordHistoryCount = 3
		if err := p.writePolicies(p32ChangedPolicies(policy, changed)); err != nil {
			p.say("установка password_history_count=3: %s", r1Err(err))
			return
		}
		p.say("password_history_count временно установлен в 3")
	}
	password1 := p32Password()
	password2 := p32Password()
	p.say("установка P1: %s", r1ErrOK(p.setPassword(user, password1)))
	p.say("установка P2: %s", r1ErrOK(p.setPassword(user, password2)))
	fresh := p.user(user.GetIndex())
	if fresh == nil {
		p.say("пользователь перед повтором P1 не найден")
		return
	}
	fresh = proto.Clone(fresh).(*securitypb.User)
	fresh.Comment = "comment-after-repeat"
	err = p.changeUser(fresh, &securitypb.UserPasswordAssignment{UserIndex: user.GetIndex(), Password: password1})
	p.say("ChangeConfig comment + повтор P1: %s", r1ErrOK(err))
	got := p.user(user.GetIndex())
	p.say("comment применился: %v", got != nil && got.GetComment() == "comment-after-repeat")
	ok, code := p.authOK(user.GetLogin(), password1)
	p.say("Authenticate P1: вход=%v код=%s", ok, code)
	ok, code = p.authOK(user.GetLogin(), password2)
	p.say("Authenticate P2: вход=%v код=%s", ok, code)
}

// --- П-С-100: encoded_password при политике по умолчанию ---

func (p *p32Probe) encPwd() {
	defer p.say("ИТОГ П-С-100: выполнена только отклоняемая попытка encoded_password; comment перечитан")
	user := p.addUser("probe-enc-"+p.tag, "")
	if user == nil {
		return
	}
	policy, err := p.policies()
	if err == nil && len(policy.GetPwdPolicy()) > 0 {
		pp := policy.GetPwdPolicy()[0]
		p.say("политика: minimum_password_length=%d complexity=%s history=%d", pp.GetMinimumPasswordLength(), pp.GetComplexityRequirements(), pp.GetPasswordHistoryCount())
	} else {
		p.say("GetPolicies: %s", r1ErrOK(err))
	}
	fresh := p.user(user.GetIndex())
	if fresh == nil {
		return
	}
	fresh = proto.Clone(fresh).(*securitypb.User)
	fresh.Comment = "must-not-be-written"
	err = p.changeUser(fresh, &securitypb.UserPasswordAssignment{UserIndex: user.GetIndex(), EncodedPassword: "AA=="})
	p.say("ChangeConfig comment + encoded_password: %s (ожидался INVALID_ARGUMENT)", r1ErrOK(err))
	got := p.user(user.GetIndex())
	p.say("comment не записан: %v", got != nil && got.GetComment() != "must-not-be-written")
}

// --- П-С-96: последний администратор на пробных записях ---

func (p *p32Probe) unlimitedUsers() int {
	roles, err := p.roles()
	if err != nil {
		return -1
	}
	users, assignments, err := p.users()
	if err != nil {
		return -1
	}
	enabled := map[string]bool{}
	for _, u := range users {
		enabled[u.GetIndex()] = u.GetEnabled()
	}
	ids := make([]string, 0, len(roles))
	for _, r := range roles {
		ids = append(ids, r.GetIndex())
	}
	c, cancel := p.ctx()
	permissions, err := p.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: ids})
	cancel()
	if err != nil {
		return -1
	}
	unrestricted := map[string]bool{}
	for id, gp := range permissions.GetPermissions() {
		if gp.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			unrestricted[id] = true
		}
	}
	set := map[string]bool{}
	for _, a := range assignments {
		if enabled[a.GetUserId()] && unrestricted[a.GetRoleId()] {
			set[a.GetUserId()] = true
		}
	}
	return len(set)
}

func (p *p32Probe) lastAdmin() {
	defer p.say("ИТОГ П-С-96: пробные назначение и unrestricted_access сняты; встроенные роли и системные учётки не менялись")
	role := p.addRole("probe-adm-" + p.tag)
	if role == nil {
		return
	}
	c, cancel := p.ctx()
	_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		role.GetIndex(): {UnrestrictedAccess: securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES},
	}})
	cancel()
	p.say("SetGlobalPermissions unrestricted_access=YES: %s", r1ErrOK(err))
	user := p.addUser("probe-adm-"+p.tag, role.GetIndex())
	if user == nil {
		return
	}
	p.say("пользователей с unrestricted_access до снятия: %d", p.unlimitedUsers())
	c, cancel = p.ctx()
	_, err = p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{RemovedUsersAssignments: []*securitypb.UserAssignment{{UserId: user.GetIndex(), RoleId: role.GetIndex()}}})
	cancel()
	p.say("снятие последнего назначения пробной admin-роли: %s", r1ErrOK(err))
	c, cancel = p.ctx()
	_, err = p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		role.GetIndex(): {UnrestrictedAccess: securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO},
	}})
	cancel()
	p.say("снятие unrestricted_access с пробной роли: %s", r1ErrOK(err))
	p.say("пользователей с unrestricted_access после снятия: %d", p.unlimitedUsers())
}

// --- П-С-99: временная и постоянная блокировка ---

func (p *p32Probe) lock() {
	defer p.say("ИТОГ П-С-99: locked_till/enabled, оба unlock и повтор без блокировки напечатаны; политика возвращена")
	role := p.addRole("probe-lk-role-" + p.tag)
	if role == nil {
		return
	}
	user := p.addUser("probe-lk-"+p.tag, role.GetIndex())
	if user == nil {
		return
	}
	password := p32Password()
	if err := p.setPassword(user, password); err != nil {
		p.say("установка пароля пробного пользователя: %s", r1Err(err))
		return
	}
	old, err := p.policies()
	if err != nil || len(old.GetPwdPolicy()) == 0 {
		p.say("GetPolicies: %s — блокировка не проверяется", r1ErrOK(err))
		return
	}
	defer p.restorePolicies(old)
	setLockPolicy := func(duration int64) bool {
		policy := clonePolicy(old.GetPwdPolicy()[0])
		policy.MaximumFailedLogonAttempts = 3
		policy.AccountLockoutDurationMinutes = duration
		err := p.writePolicies(p32ChangedPolicies(old, policy))
		p.say("политика: attempts=3 duration=%d: %s", duration, r1ErrOK(err))
		return err == nil
	}
	if !setLockPolicy(2) {
		return
	}
	for i := 0; i < 3; i++ {
		ok, code := p.authOK(user.GetLogin(), p32Password())
		p.say("неудачный Authenticate %d: вход=%v код=%s", i+1, ok, code)
	}
	if got := p.user(user.GetIndex()); got != nil {
		p.say("после временной блокировки: locked_till=%q enabled=%v", got.GetLockedTill(), got.GetEnabled())
		unlock := proto.Clone(got).(*securitypb.User)
		unlock.LockedTill = ""
		err := p.changeUser(unlock)
		p.say("unlock очисткой locked_till: %s", r1ErrOK(err))
	}
	ok, code := p.authOK(user.GetLogin(), password)
	p.say("вход после временного unlock: вход=%v код=%s", ok, code)

	if !setLockPolicy(0) {
		return
	}
	for i := 0; i < 3; i++ {
		ok, code := p.authOK(user.GetLogin(), p32Password())
		p.say("неудачный Authenticate при duration=0 %d: вход=%v код=%s", i+1, ok, code)
	}
	if got := p.user(user.GetIndex()); got != nil {
		p.say("после постоянной блокировки: locked_till=%q enabled=%v", got.GetLockedTill(), got.GetEnabled())
		unlock := proto.Clone(got).(*securitypb.User)
		unlock.Enabled = true
		unlock.LockedTill = ""
		err := p.changeUser(unlock)
		p.say("unlock возвратом enabled=true: %s", r1ErrOK(err))
	}
	ok, code = p.authOK(user.GetLogin(), password)
	p.say("вход после постоянного unlock: вход=%v код=%s", ok, code)
	if got := p.user(user.GetIndex()); got != nil {
		unlock := proto.Clone(got).(*securitypb.User)
		unlock.Enabled = true
		unlock.LockedTill = ""
		err := p.changeUser(unlock)
		p.say("повторный unlock без блокировки: %s", r1ErrOK(err))
	}
}

// --- камеры и объектные права ---

type p32SetResult struct {
	failed []string
	err    error
}

func (p *p32Probe) setCamera(role, ap string, access securitypb.ECameraAccess) p32SetResult {
	return p.setCameras(role, map[string]securitypb.ECameraAccess{ap: access})
}

func (p *p32Probe) setCameras(role string, cameras map[string]securitypb.ECameraAccess) p32SetResult {
	p.mu.Lock()
	if p.touched[role] == nil {
		p.touched[role] = map[string]bool{}
	}
	for ap := range cameras {
		p.touched[role][ap] = true
	}
	p.mu.Unlock()
	c, cancel := p.ctx()
	r, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
		role: {CameraAccess: cameras},
	}})
	cancel()
	return p32SetResult{failed: r.GetFailed(), err: err}
}

func (p *p32Probe) pickCamera(device, node string) *ngp.Camera {
	c, cancel := p.ctx()
	cameras, err := p.n.conn.ListCameras(c, 100)
	cancel()
	if err != nil {
		p.say("ListCameras: %s", r1Err(err))
		return nil
	}
	for i := range cameras {
		cam := &cameras[i]
		if device != "" && cam.DeviceID != device {
			continue
		}
		if node != "" && !strings.HasPrefix(cam.AccessPoint, "hosts/"+node+"/") {
			continue
		}
		return cam
	}
	p.say("ListCameras: подходящей камеры нет (device=%q node=%s)", device, node)
	return nil
}

func (p *p32Probe) objectInfo(role, node, ap string) {
	token := ""
	found := false
	for page := 0; page < 1000; page++ {
		c, cancel := p.ctx()
		r, err := p.sec.ListObjectsPermissionsInfo(c, &securitypb.ListObjectsPermissionsInfoRequest{NodeName: node, RoleId: role, PageSize: 50, PageToken: token})
		cancel()
		if err != nil {
			p.say("ListObjectsPermissionsInfo %s: %s", ap, r1Err(err))
			return
		}
		for _, item := range r.GetItems() {
			if item.GetAccessPoint() == ap {
				found = true
				p.say("ListObjectsPermissionsInfo %s: camera_access=%s inherited=%v", ap, item.GetCameraPermissions().GetCameraAccess(), item.GetInherited())
			}
		}
		token = r.GetNextPageToken()
		if token == "" {
			if !found {
				p.say("ListObjectsPermissionsInfo: камера %s не найдена", ap)
			}
			return
		}
	}
	p.say("ListObjectsPermissionsInfo: превышен предел страниц")
}

func (p *p32Probe) membership(ap, group string, add bool) error {
	req := &groupspb.SetObjectsMembershipRequest{}
	if add {
		req.AddedObjects = []*groupspb.Membership{{Object: ap, GroupId: group}}
	} else {
		req.RemovedObjects = []*groupspb.Membership{{Object: ap, GroupId: group}}
	}
	c, cancel := p.ctx()
	r, err := p.groups.SetObjectsMembership(c, req)
	cancel()
	p.say("SetObjectsMembership add=%v: %s failed_added=%v failed_removed=%v", add, r1ErrOK(err), r.GetFailedAddedObjects(), r.GetFailedRemovedObjects())
	return err
}

// --- П-С-103: наследование группы камер ---

func (p *p32Probe) inherit() {
	defer p.say("ИТОГ П-С-103: уровень и inherited напечатаны в группе и после исключения; членство возвращено")
	role := p.addRole("probe-inh-" + p.tag)
	if role == nil {
		return
	}
	camera := p.pickCamera(p.cam, p.via)
	if camera == nil {
		return
	}
	groupID := p32UUID()
	c, cancel := p.ctx()
	_, err := p.groups.ChangeGroups(c, &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{{GroupId: groupID, Name: "probe-grp-" + p.tag}}})
	cancel()
	p.say("ChangeGroups: %s", r1ErrOK(err))
	if err != nil {
		return
	}
	member := false
	defer func() {
		if member {
			p.membership(camera.AccessPoint, groupID, false)
		}
	}()
	p.objectInfo(role.GetIndex(), p.via, camera.AccessPoint)
	c, cancel = p.ctx()
	r, err := p.sec.SetGroupsPermissions(c, &securitypb.SetGroupsPermissionsRequest{Permissions: []*securitypb.RoleBasedGroupsPermissions{{
		RoleId: role.GetIndex(), GroupsPermissions: map[string]*securitypb.GroupPermissions{groupID: {CameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING}},
	}}})
	cancel()
	p.say("SetGroupsPermissions просмотр: %s not_found=%v", r1ErrOK(err), r.GetNotFoundGroups())
	if p.membership(camera.AccessPoint, groupID, true) == nil {
		member = true
		p.objectInfo(role.GetIndex(), p.via, camera.AccessPoint)
		if p.membership(camera.AccessPoint, groupID, false) == nil {
			member = false
			start := time.Now()
			for _, at := range []time.Duration{0, time.Second, 5 * time.Second, 15 * time.Second, 40 * time.Second} {
				time.Sleep(time.Until(start.Add(at)))
				p.say("после исключения из группы, +%v:", at)
				p.objectInfo(role.GetIndex(), p.via, camera.AccessPoint)
			}
		}
	}
}

// --- П-С-94: частичный fanout ---

func (p *p32Probe) nodeCameras(node string) (int, error) {
	c, cancel := p.ctx()
	cameras, err := p.n.conn.ListCameras(c, 100)
	cancel()
	count := 0
	for _, cam := range cameras {
		if strings.HasPrefix(cam.AccessPoint, "hosts/"+node+"/") {
			count++
		}
	}
	return count, err
}

func (p *p32Probe) waitNodeGone(node string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		count, err := p.nodeCameras(node)
		p.say("ожидание потери %s: ListCameras узла=%d ошибка=%s", node, count, r1ErrOK(err))
		if err == nil && count == 0 {
			return true
		}
		time.Sleep(5 * time.Second)
	}
	return false
}

func (p *p32Probe) waitNodeBack(node string, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		c, cancel := p.ctx()
		r, err := p.dom.EnumerateNodes(c, &domainpb.EnumerateNodesRequest{})
		cancel()
		started := false
		for _, n := range r.GetNodes() {
			if n.GetName() == node && n.GetState() == domainpb.NodeStateEnum_STARTED {
				started = true
			}
		}
		count, camErr := p.nodeCameras(node)
		p.say("ожидание возврата %s: STARTED=%v ListCameras=%d ошибки=%s/%s", node, started, count, r1ErrOK(err), r1ErrOK(camErr))
		if started && camErr == nil && count > 0 {
			return true
		}
		time.Sleep(5 * time.Second)
	}
	return false
}

func (p *p32Probe) startNode(node string) bool {
	code, body, err := o1SVCall("PUT", "/tasks/ngp/"+node+"/jobs")
	p.say("супервизор: запуск %s — %d %s %v", node, code, body, err)
	if err != nil || code < 200 || code >= 300 {
		return false
	}
	return p.waitNodeBack(node, 180*time.Second)
}

func (p *p32Probe) printACL(role, label string, cameras ...*ngp.Camera) {
	ids := make([]string, 0, len(cameras))
	for _, cam := range cameras {
		if cam != nil {
			ids = append(ids, cam.AccessPoint)
		}
	}
	c, cancel := p.ctx()
	r, err := p.sec.ListObjectPermissions(c, &securitypb.ListObjectPermissionsRequest{RoleId: role, CameraIds: ids})
	cancel()
	p.say("%s ListObjectPermissions: %s unreachable=%v camera_access=%v", label, r1ErrOK(err), r.GetUnreachableObjects(), r.GetPermissions().GetCameraAccess())
}

func (p *p32Probe) fanout() {
	defer p.say("ИТОГ П-С-94: фаза завершена; failed, ACL и состояние задачи узла указаны в шагах выше")
	if p.node2 == "" || p.node2 == p.via {
		p.say("fanout требует -p32-node2, отличный от -p32-via")
		return
	}
	cam1 := p.pickCamera("", p.via)
	cam2 := p.pickCamera("", p.node2)
	if cam1 == nil || cam2 == nil {
		return
	}
	role := p.addRole("probe-fo-" + p.tag)
	if role == nil {
		return
	}
	r := p.setCameras(role.GetIndex(), map[string]securitypb.ECameraAccess{
		cam1.AccessPoint: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING,
		cam2.AccessPoint: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING,
	})
	p.say("SetObjectPermissions двух узлов до остановки: %s failed=%v", r1ErrOK(r.err), r.failed)
	p.printACL(role.GetIndex(), "до остановки", cam1, cam2)
	code, body, err := o1SVCall("DELETE", "/tasks/ngp/"+p.node2+"/jobs")
	p.say("супервизор: остановка %s — %d %s %v", p.node2, code, body, err)
	if err != nil || code < 200 || code >= 300 {
		return
	}
	restarted := false
	defer func() {
		if !restarted {
			p.startNode(p.node2)
		}
	}()
	if !p.waitNodeGone(p.node2, 90*time.Second) {
		p.say("узел %s остаётся видимым в ListCameras дольше 90 с", p.node2)
	}
	c, cancel := p.ctx()
	both, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
		role.GetIndex(): {CameraAccess: map[string]securitypb.ECameraAccess{
			cam1.AccessPoint: securitypb.ECameraAccess_CAMERA_ACCESS_ARCHIVE,
			cam2.AccessPoint: securitypb.ECameraAccess_CAMERA_ACCESS_ARCHIVE,
		}},
	}})
	cancel()
	p.say("SetObjectPermissions при остановленном %s: %s failed=%v", p.node2, r1ErrOK(err), both.GetFailed())
	p.printACL(role.GetIndex(), "при остановленном узле", cam1, cam2)
	restarted = p.startNode(p.node2)
	p.printACL(role.GetIndex(), "после возврата", cam1, cam2)
}

// --- П-С-104: один большой ChangeConfig ---

func p32BulkRequest(tag string) *securitypb.ChangeConfigRequest {
	req := &securitypb.ChangeConfigRequest{}
	roleIDs := make([]string, 9)
	for i := 0; i < 9; i++ {
		name := fmt.Sprintf("probe-b-%02d-%s", i+1, tag)
		roleIDs[i] = p32UUID()
		req.AddedRoles = append(req.AddedRoles, &securitypb.Role{Index: roleIDs[i], Name: name})
	}
	for i := 0; i < 387; i++ {
		login := fmt.Sprintf("probe-bu-%03d-%s", i+1, tag)
		id := p32UUID()
		req.AddedUsers = append(req.AddedUsers, &securitypb.User{Index: id, Login: login, Name: login, Enabled: true})
		req.AddedUsersAssignments = append(req.AddedUsersAssignments, &securitypb.UserAssignment{UserId: id, RoleId: roleIDs[i%len(roleIDs)]})
	}
	return req
}

func p32BulkUsers(req *securitypb.ChangeConfigRequest, from, to int, withRoles bool) *securitypb.ChangeConfigRequest {
	out := &securitypb.ChangeConfigRequest{}
	if len(req.GetAddedUsers()) > 0 {
		out.AddedUsers = req.GetAddedUsers()[from:to]
		if withRoles {
			out.AddedRoles = req.GetAddedRoles()
		}
		ids := map[string]bool{}
		for _, u := range out.GetAddedUsers() {
			ids[u.GetIndex()] = true
		}
		for _, a := range req.GetAddedUsersAssignments() {
			if ids[a.GetUserId()] {
				out.AddedUsersAssignments = append(out.AddedUsersAssignments, a)
			}
		}
	} else {
		out.RemovedUsers = req.GetRemovedUsers()[from:to]
	}
	return out
}

func (p *p32Probe) bulkChange(label string, req *securitypb.ChangeConfigRequest) {
	size := proto.Size(req)
	start := time.Now()
	c, cancel := p.ctx()
	_, err := p.sec.ChangeConfig(c, req)
	cancel()
	p.say("%s: %s bytes=%d время=%s", label, r1ErrOK(err), size, time.Since(start).Round(time.Millisecond))
	if err == nil {
		return
	}
	users := len(req.GetAddedUsers()) + len(req.GetRemovedUsers())
	if status.Code(err) != codes.ResourceExhausted && size < 4*1024*1024 {
		return
	}
	p.say("%s: один запрос не прошёл при bytes=%d код=%s; разбиваю пользователей по 50", label, size, status.Code(err))
	const chunk = 50
	for from := 0; from < users; from += chunk {
		to := from + chunk
		if to > users {
			to = users
		}
		part := p32BulkUsers(req, from, to, from == 0)
		if len(req.GetRemovedUsers()) > 0 {
			part.RemovedRoles = nil
		}
		start = time.Now()
		c, cancel = p.ctx()
		_, partErr := p.sec.ChangeConfig(c, part)
		cancel()
		p.say("%s часть пользователей %d…%d: %s bytes=%d время=%s", label, from, to, r1ErrOK(partErr), proto.Size(part), time.Since(start).Round(time.Millisecond))
	}
	if len(req.GetRemovedRoles()) > 0 {
		start = time.Now()
		c, cancel = p.ctx()
		_, roleErr := p.sec.ChangeConfig(c, &securitypb.ChangeConfigRequest{RemovedRoles: req.GetRemovedRoles()})
		cancel()
		p.say("%s удаление ролей отдельно: %s время=%s", label, r1ErrOK(roleErr), time.Since(start).Round(time.Millisecond))
	}
}

func (p *p32Probe) bulk() {
	defer p.say("ИТОГ П-С-104: время создания 9 ролей/387 пользователей и удаления одним ChangeConfig напечатано; без паролей")
	req := p32BulkRequest(p.tag)
	p.bulkChange("bulk создание", req)
	roles, err := p.roles()
	if err != nil {
		p.say("ListRoles перед удалением bulk: %s", r1Err(err))
		return
	}
	users, _, err := p.users()
	if err != nil {
		p.say("ListUsers перед удалением bulk: %s", r1Err(err))
		return
	}
	remove := &securitypb.ChangeConfigRequest{}
	for _, r := range roles {
		if strings.HasPrefix(r.GetName(), "probe-b-") && strings.HasSuffix(r.GetName(), "-"+p.tag) {
			remove.RemovedRoles = append(remove.RemovedRoles, r.GetIndex())
		}
	}
	for _, u := range users {
		if strings.HasPrefix(u.GetLogin(), "probe-bu-") && strings.HasSuffix(u.GetLogin(), "-"+p.tag) {
			remove.RemovedUsers = append(remove.RemovedUsers, u.GetIndex())
		}
	}
	p.say("bulk найдено для удаления: ролей=%d пользователей=%d", len(remove.GetRemovedRoles()), len(remove.GetRemovedUsers()))
	p.bulkChange("bulk удаление", remove)
}

// --- уборка: только probe-* и права этих ролей ---

func (p *p32Probe) resetProbeACL(roles []*securitypb.Role) {
	probeRoles := map[string]bool{}
	for _, r := range roles {
		if p32ProbeName(r.GetName()) {
			probeRoles[r.GetIndex()] = true
		}
	}
	p.mu.Lock()
	for role := range p.touched {
		probeRoles[role] = true
	}
	p.mu.Unlock()
	if len(probeRoles) == 0 {
		return
	}
	c, cancel := p.ctx()
	cameras, err := p.n.conn.ListCameras(c, 100)
	cancel()
	if err != nil {
		p.say("clean ListCameras: %s", r1Err(err))
	}
	ids := make([]string, 0, len(cameras))
	for _, cam := range cameras {
		ids = append(ids, cam.AccessPoint)
	}
	for role := range probeRoles {
		access := map[string]securitypb.ECameraAccess{}
		p.mu.Lock()
		for ap := range p.touched[role] {
			access[ap] = securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED
		}
		p.mu.Unlock()
		if err == nil && len(ids) > 0 {
			c, cancel = p.ctx()
			r, readErr := p.sec.ListObjectPermissions(c, &securitypb.ListObjectPermissionsRequest{RoleId: role, CameraIds: ids})
			cancel()
			if readErr != nil {
				p.say("clean ListObjectPermissions роли %s: %s", role, r1Err(readErr))
			}
			for ap, value := range r.GetPermissions().GetCameraAccess() {
				if value != securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
					access[ap] = securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED
				}
			}
		}
		if len(access) == 0 {
			continue
		}
		c, cancel = p.ctx()
		r, setErr := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
			role: {CameraAccess: access},
		}})
		cancel()
		p.say("clean возврат ACL роли %s: точек=%d %s failed=%v", role, len(access), r1ErrOK(setErr), r.GetFailed())
	}
}

func (p *p32Probe) clean(label string, withTotal bool) {
	if withTotal {
		defer p.say("ИТОГ clean: поиск и удаление probe-ролей, probe-пользователей, probe-групп и возврат их ACL завершены")
	}
	p.say("%s: начало уборки", label)
	roles, roleErr := p.roles()
	users, _, userErr := p.users()
	p.say("clean снимок: ролей=%d пользователей=%d ошибки=%s/%s", len(roles), len(users), r1ErrOK(roleErr), r1ErrOK(userErr))
	p.resetProbeACL(roles)
	remove := &securitypb.ChangeConfigRequest{}
	for _, r := range roles {
		if p32ProbeName(r.GetName()) {
			remove.RemovedRoles = append(remove.RemovedRoles, r.GetIndex())
		}
	}
	for _, u := range users {
		if p32ProbeName(u.GetLogin()) {
			remove.RemovedUsers = append(remove.RemovedUsers, u.GetIndex())
		}
	}
	if len(remove.GetRemovedRoles())+len(remove.GetRemovedUsers()) > 0 {
		c, cancel := p.ctx()
		_, err := p.sec.ChangeConfig(c, remove)
		cancel()
		p.say("clean ChangeConfig: ролей=%d пользователей=%d %s", len(remove.GetRemovedRoles()), len(remove.GetRemovedUsers()), r1ErrOK(err))
	}
	c, cancel := p.ctx()
	groupList, err := p.groups.ListGroups(c, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
	cancel()
	if err != nil {
		p.say("clean ListGroups: %s", r1Err(err))
		return
	}
	var ids []string
	for _, group := range groupList.GetGroups() {
		if p32ProbeName(group.GetName()) {
			ids = append(ids, group.GetGroupId())
		}
	}
	if len(ids) > 0 {
		c, cancel = p.ctx()
		_, err = p.groups.ChangeGroups(c, &groupspb.ChangeGroupsRequest{RemovedGroups: ids})
		cancel()
		p.say("clean ChangeGroups: групп=%d %s", len(ids), r1ErrOK(err))
	}
	p.mu.Lock()
	p.touched = map[string]map[string]bool{}
	p.mu.Unlock()
}

// --- ПС-1 приёмки 3.2 (Г-11): застревание SecurityManager после SetGlobalPermissions ---

// stuck повторяет цикл сброса прав в малом виде — ChangeConfig роли, SetGlobalPermissions той же роли,
// пауза 300 мс (в сбросе стенда между записью прав и следующим ChangeConfig проходит 0,1–0,3 с) —
// пока ChangeConfig не застрянет. Отказ, который проходит повтором за 5 с, — временный (окно
// перечитывания после записи прав); он считается, и цикл идёт дальше. Стойкий отказ — застревание:
// тогда по очереди пробуются шаги выхода, после каждого — ChangeConfig: сразу, через 10 с, после
// чтения ролей, после SetGlobalPermissions без изменений, с изменением, через 60 с.
// Если ни один шаг не помог, роль probe-stuck-* не удалить: нужен перезапуск узла и фаза clean.
func (p *p32Probe) stuck() {
	role := p.addRole("probe-stuck-" + p.tag)
	if role == nil {
		return
	}
	id := role.GetIndex()
	maps := []securitypb.EMapAccess{securitypb.EMapAccess_MAP_ACCESS_VIEW_ONLY, securitypb.EMapAccess_MAP_ACCESS_FULL}
	setGP := func(m securitypb.EMapAccess) error {
		c, cancel := p.ctx()
		defer cancel()
		_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
			id: {MapsAccess: m},
		}})
		return err
	}
	const maxCycles = 300
	last := maps[0]
	cycle, transient := 0, 0
	var stuckErr error
	for cycle = 1; cycle <= maxCycles && stuckErr == nil; cycle++ {
		err := p.changeRole(id, fmt.Sprintf("stuck-%03d", cycle))
		if err != nil {
			first := err
			for try := 1; try <= 10 && err != nil; try++ {
				time.Sleep(500 * time.Millisecond)
				err = p.changeRole(id, fmt.Sprintf("stuck-%03d-r%d", cycle, try))
			}
			if err != nil {
				stuckErr = first
				break
			}
			transient++
			p.say("цикл %d: временный отказ ChangeConfig — %s, повтор прошёл", cycle, status.Code(first))
		}
		last = maps[cycle%2]
		if err := setGP(last); err != nil {
			p.say("цикл %d: SetGlobalPermissions: %s — фаза остановлена", cycle, r1ErrOK(err))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	if stuckErr == nil {
		p.say("ИТОГ ПС-1: %d циклов без стойкого застревания, временных отказов %d", maxCycles, transient)
		return
	}
	p.say("временных отказов до застревания: %d", transient)
	p.say("цикл %d: ChangeConfig — %s (%s): застревание", cycle, status.Code(stuckErr), stuckErr)
	retry := func(step string) bool {
		err := p.changeRole(id, fmt.Sprintf("stuck-retry-%s", step))
		p.say("после шага «%s»: ChangeConfig — %s", step, r1ErrOK(err))
		return err == nil
	}
	steps := []struct {
		name string
		do   func()
	}{
		{"сразу", func() {}},
		{"пауза 10 с", func() { time.Sleep(10 * time.Second) }},
		{"ListRoles", func() { _, err := p.roles(); p.say("ListRoles: %s", r1ErrOK(err)) }},
		{"SetGlobalPermissions без изменений", func() { p.say("SetGlobalPermissions %v: %s", last, r1ErrOK(setGP(last))) }},
		{"SetGlobalPermissions с изменением", func() {
			next := maps[0]
			if last == next {
				next = maps[1]
			}
			p.say("SetGlobalPermissions %v: %s", next, r1ErrOK(setGP(next)))
		}},
		{"пауза 60 с", func() { time.Sleep(60 * time.Second) }},
	}
	for _, step := range steps {
		step.do()
		if retry(step.name) {
			p.say("ИТОГ ПС-1: застревание на цикле %d снял шаг «%s»", cycle, step.name)
			return
		}
	}
	p.say("ИТОГ ПС-1: застревание на цикле %d не снял ни один шаг; нужен перезапуск узла %s и фаза clean", cycle, p.via)
}

// unstick — для узла, который уже застрял (ПС-1): новых объектов не создаёт. После каждого шага
// пробует ChangeConfig без изменений по существу — добавление роли probe-unstick-*: сразу, после
// ListRoles, после ListGlobalPermissions, после SetGlobalPermissions с пустым набором, после
// SetGlobalPermissions с текущими правами одной роли набора (без изменений), через 60 с.
// Роль probe-unstick-* удаляет фаза clean, если ChangeConfig снова проходит.
func (p *p32Probe) unstick() {
	try := func(step string) bool {
		r := p.addRole("probe-unstick-" + p.tag)
		p.say("после шага «%s»: добавление роли — %v", step, r != nil)
		return r != nil
	}
	pick := func() (string, *securitypb.GlobalPermissions) {
		roles, err := p.roles()
		if err != nil {
			p.say("ListRoles: %s", r1ErrOK(err))
			return "", nil
		}
		ids := []string{}
		for _, r := range roles {
			if !p32ProbeName(r.GetName()) {
				ids = append(ids, r.GetIndex())
			}
		}
		c, cancel := p.ctx()
		defer cancel()
		resp, err := p.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: ids})
		if err != nil {
			p.say("ListGlobalPermissions: %s", r1ErrOK(err))
			return "", nil
		}
		for _, id := range ids {
			// встроенную роль сеанса NGP менять не даёт (SecurityService.cpp:2765-2779)
			if gp, ok := resp.GetPermissions()[id]; ok && id != "9745b902-2a36-4035-bdd6-012e0dae66c0" {
				return id, gp
			}
		}
		return "", nil
	}
	steps := []struct {
		name string
		do   func()
	}{
		{"сразу", func() {}},
		{"ListRoles", func() { _, err := p.roles(); p.say("ListRoles: %s", r1ErrOK(err)) }},
		{"ListGlobalPermissions", func() { id, _ := pick(); p.say("ListGlobalPermissions: роль %s", id) }},
		{"SetGlobalPermissions пустой", func() {
			c, cancel := p.ctx()
			defer cancel()
			_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{})
			p.say("SetGlobalPermissions {}: %s", r1ErrOK(err))
		}},
		{"SetGlobalPermissions без изменений", func() {
			id, gp := pick()
			if gp == nil {
				return
			}
			c, cancel := p.ctx()
			defer cancel()
			_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{id: gp}})
			p.say("SetGlobalPermissions роли %s теми же правами: %s", id, r1ErrOK(err))
		}},
		{"пауза 60 с", func() { time.Sleep(60 * time.Second) }},
	}
	for _, step := range steps {
		step.do()
		if try(step.name) {
			p.say("ИТОГ ПС-1 unstick: ChangeConfig снова проходит после шага «%s»", step.name)
			return
		}
	}
	p.say("ИТОГ ПС-1 unstick: ни один шаг не помог; нужен перезапуск узла %s", p.via)
}
