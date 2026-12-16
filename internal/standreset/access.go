package standreset

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
)

// Сброс прав и пользователей стенда (план 3.2, раздел 3.8, задача X17): роли и пользователи
// набора ложатся в NGP с uid набора (Н-145), учётки desired.json защищены (В-138, В-139),
// пользователи набора — без пароля (В-140; пароль набора задаёт вход actAs, С-Н5 доводки 0.11.1),
// SharedKV засевается историей набора, признаками
// паролей и соответствием uid встроенной роли (В-130, В-136).

// operatorRoleName — роль набора для учёток desired.json с role: operator (В-139).
const operatorRoleName = "Оператор"

// roleOwn — роль desired.json «свои роли NGP»: сброс сохраняет назначения учётки, сами роли, их права
// и объектный ACL (учётки видимости ФВ-1, Ф-В1; решение владельца 2026-12-17, вариант «а»).
// Учётку и роли заводит проба go run ./tests/stand/probe -fv1 -fv1-phases setup: сброс их не создаёт (В-138).
const roleOwn = "own"

// StandUser — учётка стенда из tests/stand/desired.json, раздел users.
type StandUser struct {
	Login string `json:"login"`
	Role  string `json:"role"`
}

// FixtureRole — роль набора; Raw — роль целиком для перевода в модель NGP (Н-144).
type FixtureRole struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Global struct {
		Unr bool `json:"unr"`
	} `json:"global"`
	Raw json.RawMessage `json:"-"`
}

// FixtureUser — пользователь набора; Raw — пользователь целиком.
type FixtureUser struct {
	ID              string          `json:"id"`
	Login           string          `json:"login"`
	RoleIDs         []string        `json:"roleIds"`
	HasPassword     bool            `json:"hasPassword"`
	PasswordByAdmin bool            `json:"passwordByAdmin"`
	Raw             json.RawMessage `json:"-"`
}

// FixtureHistory — строка access.history набора.
type FixtureHistory struct {
	ID  string          `json:"id"`
	At  string          `json:"at"`
	Raw json.RawMessage `json:"-"`
}

// FixtureAccess — раздел access набора. Группы и каталоги сброс не загружает (П-32-2, П-32-3).
type FixtureAccess struct {
	Roles             []FixtureRole
	Users             []FixtureUser
	History           []FixtureHistory
	referenceAccess   json.RawMessage
	referenceFeatures []string
	// passwordMinLength — reference.access.passwordPolicy.minLength набора (ПС-6); 0 — не задана.
	passwordMinLength int64
}

// ParseFixtureAccess читает раздел access набора.
func ParseFixtureAccess(fixture []byte) (FixtureAccess, error) {
	var raw struct {
		Reference struct {
			Access       json.RawMessage `json:"access"`
			Capabilities struct {
				Features []string `json:"features"`
			} `json:"capabilities"`
		} `json:"reference"`
		Access struct {
			Roles   []json.RawMessage `json:"roles"`
			Users   []json.RawMessage `json:"users"`
			History []json.RawMessage `json:"history"`
		} `json:"access"`
	}
	if err := json.Unmarshal(fixture, &raw); err != nil {
		return FixtureAccess{}, fmt.Errorf("раздел access набора не разобран: %w", err)
	}
	var fx FixtureAccess
	fx.referenceAccess, fx.referenceFeatures = raw.Reference.Access, raw.Reference.Capabilities.Features
	if len(raw.Reference.Access) > 0 {
		var ref struct {
			PasswordPolicy struct {
				MinLength int64 `json:"minLength"`
			} `json:"passwordPolicy"`
		}
		if err := json.Unmarshal(raw.Reference.Access, &ref); err != nil {
			return FixtureAccess{}, fmt.Errorf("reference.access набора не разобран: %w", err)
		}
		fx.passwordMinLength = ref.PasswordPolicy.MinLength
	}
	for _, item := range raw.Access.Roles {
		var role FixtureRole
		if err := json.Unmarshal(item, &role); err != nil || role.ID == "" {
			return FixtureAccess{}, fmt.Errorf("роль набора не разобрана: %v", err)
		}
		role.Raw = item
		fx.Roles = append(fx.Roles, role)
	}
	for _, item := range raw.Access.Users {
		var user FixtureUser
		if err := json.Unmarshal(item, &user); err != nil || user.ID == "" || user.Login == "" {
			return FixtureAccess{}, fmt.Errorf("пользователь набора не разобран: %v", err)
		}
		user.Raw = item
		fx.Users = append(fx.Users, user)
	}
	for _, item := range raw.Access.History {
		var entry FixtureHistory
		if err := json.Unmarshal(item, &entry); err != nil || entry.ID == "" || entry.At == "" {
			return FixtureAccess{}, fmt.Errorf("строка истории набора не разобрана: %v", err)
		}
		entry.Raw = item
		fx.History = append(fx.History, entry)
	}
	return fx, nil
}

// ReadStandUsers читает раздел users файла желаемого состояния стенда.
func ReadStandUsers(path string) ([]StandUser, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("желаемое состояние стенда: %w", err)
	}
	var desired struct {
		Users []StandUser `json:"users"`
	}
	if err := json.Unmarshal(raw, &desired); err != nil {
		return nil, fmt.Errorf("желаемое состояние стенда не разобрано: %w", err)
	}
	return desired.Users, nil
}

// CurrentRole — роль NGP.
type CurrentRole struct {
	UID  string
	Name string
}

// CurrentUser — пользователь NGP и его назначения.
type CurrentUser struct {
	UID     string
	Login   string
	RoleIDs []string
}

// CurrentAccess — модель безопасности NGP перед сбросом: только то, что нужно для разницы.
type CurrentAccess struct {
	Roles []CurrentRole
	Users []CurrentUser
}

// PlannedRole — роль набора к записи: Exists — правка роли с этим uid, иначе создание.
type PlannedRole struct {
	UID     string
	Exists  bool
	Fixture FixtureRole
}

// PlannedUser — пользователь набора к записи, без пароля (В-140). Пароль набора FixtureUserPassword
// ему задаёт вход actAs, когда войти не удалось (С-Н5 доводки 0.11.1).
type PlannedUser struct {
	UID      string
	Exists   bool
	Fixture  FixtureUser
	RoleUIDs []string
}

// ProtectedUser — учётка desired.json: сброс меняет только её назначения (В-138, В-139).
type ProtectedUser struct {
	UID      string
	Login    string
	RoleUIDs []string
}

// AccessPlan — изменения модели безопасности стенда.
type AccessPlan struct {
	// RoleUIDs — uid набора → uid NGP для всех ролей набора.
	RoleUIDs    map[string]string
	RemoveRoles []string
	RemoveUsers []string
	Roles       []PlannedRole
	Users       []PlannedUser
	Protected   []ProtectedUser
	// Current — модель NGP, от которой построен план: назначения для разницы (ApplyAccessPlan).
	Current           CurrentAccess
	history           []FixtureHistory
	passwords         map[string]access.PasswordFlags
	referenceAccess   json.RawMessage
	referenceFeatures []string
	// PasswordMinLength — длина пароля политики NGP после сброса (ПС-6); 0 — политику не трогать.
	PasswordMinLength int64
}

// PlanAccess строит изменения: роли и пользователи стенда вне набора удаляются, кроме
// встроенной роли и защищённых учёток; роли и пользователи набора создаются или правятся.
// protected — логины вне desired.json, которые сброс не трогает (системный аккаунт К-32 и З-1).
func PlanAccess(fx FixtureAccess, stand []StandUser, protected []string, cur CurrentAccess) (AccessPlan, error) {
	plan := AccessPlan{RoleUIDs: map[string]string{}, Current: cur, passwords: map[string]access.PasswordFlags{}, history: fx.History, referenceAccess: fx.referenceAccess, referenceFeatures: fx.referenceFeatures, PasswordMinLength: fx.passwordMinLength}

	builtin := ""
	for _, role := range fx.Roles {
		uid := role.ID
		if role.Global.Unr {
			if builtin != "" {
				return AccessPlan{}, fmt.Errorf("в наборе две роли с global.unr (%s, %s): встроенная роль неоднозначна", builtin, role.ID)
			}
			builtin, uid = role.ID, access.BuiltinAdminRoleID
		}
		if _, dup := plan.RoleUIDs[role.ID]; dup {
			return AccessPlan{}, fmt.Errorf("роль набора %s повторяется", role.ID)
		}
		plan.RoleUIDs[role.ID] = uid
	}

	wanted := map[string]bool{access.BuiltinAdminRoleID: true}
	for _, uid := range plan.RoleUIDs {
		wanted[uid] = true
	}
	// Роли учёток role: own сброс не удаляет (Ф-В1): так у ролей видимости остаются права и объектный ACL.
	for _, s := range stand {
		if s.Role != roleOwn {
			continue
		}
		for _, u := range cur.Users {
			if strings.EqualFold(u.Login, s.Login) {
				for _, id := range u.RoleIDs {
					wanted[id] = true
				}
			}
		}
	}
	existingRoles := map[string]bool{}
	for _, role := range cur.Roles {
		existingRoles[role.UID] = true
		if !wanted[role.UID] {
			plan.RemoveRoles = append(plan.RemoveRoles, role.UID)
		}
	}
	slices.Sort(plan.RemoveRoles)
	for _, role := range fx.Roles {
		uid := plan.RoleUIDs[role.ID]
		plan.Roles = append(plan.Roles, PlannedRole{UID: uid, Exists: existingRoles[uid], Fixture: role})
	}

	findUser := func(login string) (CurrentUser, bool) {
		for _, u := range cur.Users {
			if strings.EqualFold(u.Login, login) {
				return u, true
			}
		}
		return CurrentUser{}, false
	}
	isProtected := func(login string) bool {
		for _, s := range stand {
			if strings.EqualFold(s.Login, login) {
				return true
			}
		}
		return slices.ContainsFunc(protected, func(p string) bool { return strings.EqualFold(p, login) })
	}

	for _, s := range stand {
		u, ok := findUser(s.Login)
		if !ok {
			return AccessPlan{}, fmt.Errorf("учётки %s из desired.json нет на стенде: сброс её не создаёт (В-138)", s.Login)
		}
		if s.Role == roleOwn {
			if len(u.RoleIDs) == 0 {
				return AccessPlan{}, fmt.Errorf("учётка %s (role: own) без ролей на стенде: сохранять нечего (Ф-В1)", s.Login)
			}
			plan.Protected = append(plan.Protected, ProtectedUser{UID: u.UID, Login: u.Login, RoleUIDs: slices.Clone(u.RoleIDs)})
			plan.passwords[u.UID] = access.PasswordFlags{HasPassword: true, PasswordByAdmin: true}
			continue
		}
		var role string
		switch s.Role {
		case "admin":
			role = access.BuiltinAdminRoleID
		case "operator":
			for _, r := range fx.Roles {
				if r.Name == operatorRoleName {
					role = plan.RoleUIDs[r.ID]
				}
			}
			if role == "" {
				return AccessPlan{}, fmt.Errorf("в наборе нет роли «%s» для учётки %s (В-139)", operatorRoleName, s.Login)
			}
		default:
			return AccessPlan{}, fmt.Errorf("учётка %s: неизвестная роль desired.json %q (В-139)", s.Login, s.Role)
		}
		plan.Protected = append(plan.Protected, ProtectedUser{UID: u.UID, Login: u.Login, RoleUIDs: []string{role}})
		// Под защищёнными учётками входят, значит пароль у них есть; задал его администратор стенда.
		plan.passwords[u.UID] = access.PasswordFlags{HasPassword: true, PasswordByAdmin: true}
	}
	removed := func(uid string) bool { _, gone := slices.BinarySearch(plan.RemoveRoles, uid); return gone }
	for _, login := range protected {
		u, ok := findUser(login)
		if !ok || slices.ContainsFunc(plan.Protected, func(p ProtectedUser) bool { return p.UID == u.UID }) {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(u.RoleIDs), removed)
		if len(left) == 0 {
			return AccessPlan{}, fmt.Errorf("учётка %s теряет все роли: сброс удаляет роли стенда вне набора (%v)", u.Login, u.RoleIDs)
		}
		plan.passwords[u.UID] = access.PasswordFlags{HasPassword: true, PasswordByAdmin: true}
	}

	existingUsers := map[string]bool{}
	for _, u := range cur.Users {
		existingUsers[u.UID] = true
	}
	written := map[string]bool{}
	for _, user := range fx.Users {
		if isProtected(user.Login) {
			continue
		}
		roles := make([]string, 0, len(user.RoleIDs))
		for _, id := range user.RoleIDs {
			uid, ok := plan.RoleUIDs[id]
			if !ok {
				return AccessPlan{}, fmt.Errorf("пользователь набора %s: роль %s не найдена в наборе", user.Login, id)
			}
			roles = append(roles, uid)
		}
		plan.Users = append(plan.Users, PlannedUser{UID: user.ID, Exists: existingUsers[user.ID], Fixture: user, RoleUIDs: roles})
		written[user.ID] = true
		plan.passwords[user.ID] = access.PasswordFlags{HasPassword: user.HasPassword, PasswordByAdmin: user.PasswordByAdmin}
	}
	for _, u := range cur.Users {
		if !written[u.UID] && !isProtected(u.Login) {
			plan.RemoveUsers = append(plan.RemoveUsers, u.UID)
		}
	}
	slices.Sort(plan.RemoveUsers)
	return plan, nil
}

// Seed — записи SharedKV после сброса: соответствие uid ролей (только отличные от uid набора),
// признаки паролей, справочник прав и история набора.
func (p AccessPlan) Seed() ([]ngp.KVRecord, error) {
	roles := map[string]string{}
	for fixtureID, uid := range p.RoleUIDs {
		if fixtureID != uid {
			roles[fixtureID] = uid
		}
	}
	rolesValue, err := json.Marshal(access.NewRolesMap(roles))
	if err != nil {
		return nil, err
	}
	passwordsValue, err := json.Marshal(access.NewPasswords(p.passwords))
	if err != nil {
		return nil, err
	}
	records := []ngp.KVRecord{{Key: access.RolesMapKey, Value: rolesValue}, {Key: access.PasswordsKey, Value: passwordsValue}}
	if len(p.referenceAccess) > 0 {
		referenceValue, err := json.Marshal(struct {
			V       int             `json:"v"`
			Access  json.RawMessage `json:"access"`
			Feature []string        `json:"features"`
		}{1, p.referenceAccess, p.referenceFeatures})
		if err != nil {
			return nil, err
		}
		records = append(records, ngp.KVRecord{Key: access.ReferenceKey, Value: referenceValue})
	}
	seen := map[string]bool{}
	for _, entry := range p.history {
		key := access.HistoryKey(entry.At, entry.ID)
		if seen[key] {
			return nil, fmt.Errorf("строка истории набора %s повторяется", entry.ID)
		}
		seen[key] = true
		records = append(records, ngp.KVRecord{Key: key, Value: entry.Raw})
	}
	return records, nil
}

// AccessStore — модель безопасности NGP для сброса. ApplyAccessPlan пишет план строго по
// шагам: удаление ролей и пользователей одним ChangeConfig, затем роли, пользователи без
// пароля и назначения (с назначениями защищённых учёток) одним ChangeConfig, затем глобальные
// права ролей SetGlobalPermissions (параллельный вызов роняет ChangeConfig, стенд П-С-102).
// Реализация на NGP — NGPAccess.
// Удаление идёт отдельным вызовом, потому что NGP отклоняет повтор имени и логина
// (docs/dev-notes/ngp-ответы-3.2.md:464-466), а порядок шагов внутри одного ChangeConfig
// не проверен.
type AccessStore interface {
	CurrentAccess(ctx context.Context) (CurrentAccess, error)
	ApplyAccessPlan(ctx context.Context, plan AccessPlan) error
}

// AccessResetter — шаг сброса прав перед записью поколения; возвращает записи SharedKV,
// которые KV.Reset пишет одним коммитом с состоянием стенда.
type AccessResetter interface {
	Reset(ctx context.Context) ([]ngp.KVRecord, error)
}

// Access сбрасывает права и пользователей стенда к набору.
type Access struct {
	Store AccessStore
	// Fixture — набор one-domain (JSON).
	Fixture []byte
	// StandUsers — учётки desired.json (В-138).
	StandUsers []StandUser
	// Protected — логины вне desired.json, которые сброс не трогает: системный аккаунт и З-1.
	Protected []string
}

// Reset приводит модель безопасности NGP к набору и возвращает записи SharedKV.
func (a *Access) Reset(ctx context.Context) ([]ngp.KVRecord, error) {
	if a.Store == nil {
		return nil, errors.New("сброс прав: нет AccessStore")
	}
	fx, err := ParseFixtureAccess(a.Fixture)
	if err != nil {
		return nil, err
	}
	cur, err := a.Store.CurrentAccess(ctx)
	if err != nil {
		return nil, fmt.Errorf("сброс прав: чтение модели NGP: %w", err)
	}
	plan, err := PlanAccess(fx, a.StandUsers, a.Protected, cur)
	if err != nil {
		return nil, fmt.Errorf("сброс прав: %w", err)
	}
	if err := a.Store.ApplyAccessPlan(ctx, plan); err != nil {
		return nil, fmt.Errorf("сброс прав: запись в NGP: %w", err)
	}
	return plan.Seed()
}

// fixturePasswordLabel — метка HMAC пароля пользователей набора: пароль не совпадает с секретом
// и не годится для других учёток.
const fixturePasswordLabel = "configurator stand fixture users"

// FixtureUserPassword — пароль пользователей набора на стенде (С-Н5 доводки 0.11.1): его задаёт вход
// actAs, когда пользователь набора не вошёл (В-140 — набор без паролей). HMAC-SHA256 от
// секрета (пароля системной учётки). Оба экземпляра бакенда выводят один пароль без общей записи.
// Префикс «Fx» и хвост «-7» дают букву и цифру политики набора; пустой секрет — пустой пароль.
func FixtureUserPassword(secret string) string {
	if secret == "" {
		return ""
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fixturePasswordLabel))
	return "Fx" + hex.EncodeToString(mac.Sum(nil))[:16] + "-7"
}

// FixtureLogins — логины пользователей набора и их uid NGP (uid набора, Н-145): им вход actAs задаёт
// пароль набора. Учётки desired.json и защищённые логины сюда не входят — их пароли не трогаются
// (те же правила, что у PlanAccess, без чтения NGP).
func FixtureLogins(fixture []byte, stand []StandUser, protected []string) (map[string]string, error) {
	fx, err := ParseFixtureAccess(fixture)
	if err != nil {
		return nil, err
	}
	skip := map[string]bool{}
	for _, s := range stand {
		skip[strings.ToLower(s.Login)] = true
	}
	for _, p := range protected {
		skip[strings.ToLower(p)] = true
	}
	logins := make(map[string]string, len(fx.Users))
	for _, user := range fx.Users {
		if !skip[strings.ToLower(user.Login)] {
			logins[user.Login] = user.ID
		}
	}
	return logins, nil
}
