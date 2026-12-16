package standreset

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/tests/fakengp/data"
)

const (
	fxAdminRole    = "80000001-0000-4000-8000-000000000000"
	fxOperatorRole = "80000003-0000-4000-8000-000000000000"
	fxRootUser     = "90000001-0000-4000-8000-000000000000"
)

// standAccessUsers — учётки tests/stand/desired.json (В-138).
var standAccessUsers = []StandUser{{Login: "root", Role: "admin"}, {Login: "root2", Role: "admin"}, {Login: "u1", Role: "operator"}}

// standCurrent — модель стенда после проб S3: встроенная роль, своя роль operator, три учётки
// и пользователь вне набора (docs/dev-notes/стенд-3.2-пробы.md).
func standCurrent() CurrentAccess {
	return CurrentAccess{
		Roles: []CurrentRole{{UID: access.BuiltinAdminRoleID, Name: "admin"}, {UID: "stand-operator", Name: "operator"}},
		Users: []CurrentUser{
			{UID: "stand-root", Login: "root", RoleIDs: []string{access.BuiltinAdminRoleID}},
			{UID: "stand-root2", Login: "root2", RoleIDs: []string{access.BuiltinAdminRoleID}},
			{UID: "stand-u1", Login: "u1", RoleIDs: []string{"stand-operator"}},
			{UID: "probe-user", Login: "probe-x", RoleIDs: []string{"stand-operator"}},
		},
	}
}

func oneDomainAccess(t *testing.T) FixtureAccess {
	t.Helper()
	fx, err := ParseFixtureAccess(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	return fx
}

func TestResetLoadsAccess(t *testing.T) {
	fx := oneDomainAccess(t)
	plan, err := PlanAccess(fx, standAccessUsers, nil, standCurrent())
	if err != nil {
		t.Fatal(err)
	}
	// Встроенная роль набора ложится на фиксированный UUID NGP (В-136).
	if got := plan.RoleUIDs[fxAdminRole]; got != access.BuiltinAdminRoleID {
		t.Fatalf("uid роли «Администратор» = %q, ожидали встроенную %s", got, access.BuiltinAdminRoleID)
	}
	if !reflect.DeepEqual(plan.RemoveRoles, []string{"stand-operator"}) {
		t.Errorf("RemoveRoles = %v, ожидали роль стенда вне набора", plan.RemoveRoles)
	}
	if !reflect.DeepEqual(plan.RemoveUsers, []string{"probe-user"}) {
		t.Errorf("RemoveUsers = %v, ожидали только пользователя вне набора и вне desired.json", plan.RemoveUsers)
	}
	if len(plan.Roles) != 9 {
		t.Fatalf("ролей к записи %d, ожидали 9", len(plan.Roles))
	}
	for _, role := range plan.Roles {
		wantExists := role.UID == access.BuiltinAdminRoleID
		if role.Exists != wantExists {
			t.Errorf("роль %s (%s): Exists=%v, ожидали %v", role.Fixture.Name, role.UID, role.Exists, wantExists)
		}
	}
	// 387 пользователей набора, root набора не пишется: у учётки остаётся uid стенда (В-138).
	if len(plan.Users) != 386 {
		t.Fatalf("пользователей к записи %d, ожидали 386", len(plan.Users))
	}
	for _, user := range plan.Users {
		if user.Fixture.ID == fxRootUser {
			t.Fatal("пользователь набора root записывается поверх учётки стенда")
		}
		if user.UID != user.Fixture.ID {
			t.Errorf("пользователь %s: uid %s, ожидали uid набора (Н-145)", user.Fixture.Login, user.UID)
		}
		for _, role := range user.RoleUIDs {
			if role == fxAdminRole {
				t.Errorf("пользователь %s: назначение на uid набора встроенной роли не переведено", user.Fixture.Login)
			}
		}
	}
}

func TestResetKeepsSystemAccount(t *testing.T) {
	fx := oneDomainAccess(t)
	// Системный аккаунт вне desired.json (К-32) тоже защищён, его назначения не трогаются.
	cur := standCurrent()
	cur.Users = append(cur.Users, CurrentUser{UID: "stand-svc", Login: "svc", RoleIDs: []string{access.BuiltinAdminRoleID}})
	plan, err := PlanAccess(fx, standAccessUsers, []string{"SVC"}, cur)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(plan.RemoveUsers, "stand-svc") {
		t.Fatal("сброс удаляет системный аккаунт")
	}
	for _, u := range plan.Users {
		if strings.EqualFold(u.Fixture.Login, "svc") {
			t.Fatal("системный аккаунт переписан пользователем набора")
		}
	}
	want := []ProtectedUser{
		{UID: "stand-root", Login: "root", RoleUIDs: []string{access.BuiltinAdminRoleID}},
		{UID: "stand-root2", Login: "root2", RoleUIDs: []string{access.BuiltinAdminRoleID}},
		{UID: "stand-u1", Login: "u1", RoleUIDs: []string{fxOperatorRole}},
	}
	if !reflect.DeepEqual(plan.Protected, want) {
		t.Errorf("Protected = %+v\nожидали %+v", plan.Protected, want)
	}
}

func TestResetRefusesMissingProtectedAccount(t *testing.T) {
	fx := oneDomainAccess(t)
	cur := standCurrent()
	cur.Users = slices.DeleteFunc(cur.Users, func(u CurrentUser) bool { return u.Login == "u1" })
	if _, err := PlanAccess(fx, standAccessUsers, nil, cur); err == nil || !strings.Contains(err.Error(), "u1") {
		t.Fatalf("ошибка = %v, ожидали отказ: учётки u1 из desired.json нет на стенде", err)
	}
	if _, err := PlanAccess(fx, []StandUser{{Login: "root", Role: "guest"}}, nil, standCurrent()); err == nil {
		t.Fatal("неизвестная роль desired.json принята")
	}
}

func TestResetSystemAccountLosingRoleRefused(t *testing.T) {
	fx := oneDomainAccess(t)
	cur := standCurrent()
	cur.Users = append(cur.Users, CurrentUser{UID: "stand-svc", Login: "svc", RoleIDs: []string{"stand-operator"}})
	if _, err := PlanAccess(fx, standAccessUsers, []string{"svc"}, cur); err == nil {
		t.Fatal("системный аккаунт теряет единственную роль при удалении ролей стенда — ожидали отказ")
	}
}

func TestResetSeedsHistory(t *testing.T) {
	fx := oneDomainAccess(t)
	plan, err := PlanAccess(fx, standAccessUsers, nil, standCurrent())
	if err != nil {
		t.Fatal(err)
	}
	records, err := plan.Seed()
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]json.RawMessage{}
	history := 0
	for _, r := range records {
		byKey[r.Key] = r.Value
		if strings.HasPrefix(r.Key, access.HistoryPrefix) {
			history++
		}
	}
	if history != 70 {
		t.Errorf("записей истории %d, ожидали 70 из набора", history)
	}
	if _, ok := byKey[access.HistoryKey("2026-10-29T06:41:00Z", "e0000001-0000-4000-8000-000000000000")]; !ok {
		t.Error("нет записи истории первой строки набора")
	}
	var roles access.RolesMap
	if err := json.Unmarshal(byKey[access.RolesMapKey], &roles); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roles.Roles, map[string]string{fxAdminRole: access.BuiltinAdminRoleID}) {
		t.Errorf("roles-map = %v, ожидали только встроенную роль (В-136)", roles.Roles)
	}
	var pw access.Passwords
	if err := json.Unmarshal(byKey[access.PasswordsKey], &pw); err != nil {
		t.Fatal(err)
	}
	if len(pw.Users) != 389 {
		t.Errorf("признаков паролей %d, ожидали 386 пользователей набора и 3 защищённые учётки", len(pw.Users))
	}
	if f := pw.Users["stand-root"]; !f.HasPassword {
		t.Error("защищённая учётка root без признака пароля: под ней входят")
	}
	if _, ok := pw.Users[fxRootUser]; ok {
		t.Error("признаки пароля root набора записаны под uid набора, а учётка — uid стенда")
	}
}

func TestFixtureAccessRequiresSingleBuiltin(t *testing.T) {
	raw := `{"access":{"roles":[{"id":"r1","name":"A","global":{"unr":true}},{"id":"r2","name":"B","global":{"unr":true}}],"users":[]}}`
	fx, err := ParseFixtureAccess([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PlanAccess(fx, nil, nil, CurrentAccess{}); err == nil {
		t.Fatal("две роли с global.unr приняты: встроенная неоднозначна")
	}
}

// fakeAccessStore — запись модели безопасности в памяти.
type fakeAccessStore struct {
	cur   CurrentAccess
	calls []string
	fail  error
}

func (f *fakeAccessStore) CurrentAccess(context.Context) (CurrentAccess, error) {
	f.calls = append(f.calls, "read")
	return f.cur, nil
}

func (f *fakeAccessStore) ApplyAccessPlan(_ context.Context, plan AccessPlan) error {
	f.calls = append(f.calls, "apply")
	return f.fail
}

func TestKVResetCommitsAccessSeedWithState(t *testing.T) {
	kv := newMemKV()
	kv.put("ops/op-1", "{}")
	kv.put(access.PasswordsKey, `{"v":1,"users":{}}`)
	store := &fakeAccessStore{cur: standCurrent()}
	k := &KV{Store: kv, Do: func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) },
		Access: &Access{Store: store, Fixture: data.OneDomain, StandUsers: standAccessUsers}}
	if err := k.Reset(context.Background(), "one-domain", nil, ""); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.calls, []string{"read", "apply"}) {
		t.Errorf("вызовы %v", store.calls)
	}
	if kv.commits != 1 {
		t.Errorf("коммитов %d, ожидали один вместе с состоянием", kv.commits)
	}
	if _, ok := kv.records["ops/op-1"]; ok {
		t.Error("чужой ключ configurator/ не удалён")
	}
	for _, key := range []string{StateKey, access.PasswordsKey, access.RolesMapKey} {
		if _, ok := kv.records[key]; !ok {
			t.Errorf("нет записи %s", key)
		}
	}
	// Отказ записи в NGP останавливает сброс до коммита поколения.
	store.fail = errors.New("ChangeConfig: Internal")
	commits := kv.commits
	if err := k.Reset(context.Background(), "one-domain", nil, ""); err == nil {
		t.Fatal("отказ записи прав не остановил сброс")
	}
	if kv.commits != commits {
		t.Error("поколение записано после отказа записи прав")
	}
}

// С-Н5 доводки 0.11.1: пароль пользователей набора выводится из секрета детерминированно (оба
// экземпляра бакенда знают его без общей записи), проходит политику набора (8 символов, буква и
// цифра) и не раскрывает секрет.
func TestFixtureUserPassword(t *testing.T) {
	a, b := FixtureUserPassword("secret-one"), FixtureUserPassword("secret-one")
	if a != b || a == FixtureUserPassword("secret-two") {
		t.Fatalf("пароль не детерминирован или не зависит от секрета: %q %q", a, b)
	}
	if len(a) < 8 || !strings.ContainsAny(a, "0123456789") || !strings.ContainsAny(a, "abcdefFx") || strings.Contains(a, "secret") {
		t.Fatalf("пароль %q не проходит политику набора или раскрывает секрет", a)
	}
	if FixtureUserPassword("") != "" {
		t.Fatal("без секрета пароль должен быть пуст")
	}
}

// FixtureLogins — логины, которым сброс задаёт пароль набора: пользователи набора без учёток
// desired.json и защищённых логинов.
func TestFixtureLogins(t *testing.T) {
	logins, err := FixtureLogins(data.OneDomain, []StandUser{{Login: "root", Role: "admin"}}, []string{"admin"})
	if err != nil {
		t.Fatal(err)
	}
	if logins["olga"] == "" || logins["root"] != "" || logins["admin"] != "" {
		t.Fatalf("olga=%q root=%q admin=%q", logins["olga"], logins["root"], logins["admin"])
	}
}

// Ф-В1 (решение владельца 2026-12-17, вариант «а»): учётка desired.json с role: own сохраняет свои роли NGP.
// Сброс не удаляет эти роли и не пишет им права: глобальные права и объектный ACL ролей видимости остаются.
func TestResetKeepsOwnRoles(t *testing.T) {
	fx := oneDomainAccess(t)
	cur := standCurrent()
	cur.Roles = append(cur.Roles, CurrentRole{UID: "vis-index", Name: "visIndex"}, CurrentRole{UID: "vis-narrow", Name: "visNarrow"})
	cur.Users = append(cur.Users,
		CurrentUser{UID: "stand-visindex", Login: "visindex", RoleIDs: []string{"vis-index"}},
		CurrentUser{UID: "stand-visnarrow", Login: "visnarrow", RoleIDs: []string{"vis-narrow"}})
	stand := append(slices.Clone(standAccessUsers), StandUser{Login: "visindex", Role: "own"}, StandUser{Login: "visnarrow", Role: "own"})
	// Системный аккаунт — visindex (Ф-4): защищён и через Protected, отказа «теряет все роли» нет.
	plan, err := PlanAccess(fx, stand, []string{"visindex"}, cur)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.RemoveRoles, []string{"stand-operator"}) {
		t.Errorf("RemoveRoles = %v, ожидали только роль стенда вне набора и вне учёток own", plan.RemoveRoles)
	}
	if slices.Contains(plan.RemoveUsers, "stand-visindex") || slices.Contains(plan.RemoveUsers, "stand-visnarrow") {
		t.Errorf("RemoveUsers = %v: сброс удаляет учётку own", plan.RemoveUsers)
	}
	for _, role := range plan.Roles {
		if role.UID == "vis-index" || role.UID == "vis-narrow" {
			t.Errorf("роль %s учётки own записывается сбросом", role.UID)
		}
	}
	for _, want := range []ProtectedUser{
		{UID: "stand-visindex", Login: "visindex", RoleUIDs: []string{"vis-index"}},
		{UID: "stand-visnarrow", Login: "visnarrow", RoleUIDs: []string{"vis-narrow"}},
	} {
		if !slices.ContainsFunc(plan.Protected, func(p ProtectedUser) bool { return reflect.DeepEqual(p, want) }) {
			t.Errorf("Protected = %+v, нет %+v", plan.Protected, want)
		}
	}
	// Учётка own без ролей — ошибка: сохранять нечего, а вход без роли бесполезен.
	cur.Users[len(cur.Users)-1].RoleIDs = nil
	if _, err := PlanAccess(fx, stand, nil, cur); err == nil || !strings.Contains(err.Error(), "visnarrow") {
		t.Fatalf("ошибка = %v, ожидали отказ: у учётки own visnarrow нет ролей", err)
	}
}
