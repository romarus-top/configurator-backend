package access

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Политика доступа и снятие блокировки (план 3.2, раздел 3.6, X16) по таблице Н-147
// (docs/dev-notes/ngp-ответы-3.2.md:498-535). Здесь — перевод и проверки без NGP и SharedKV;
// версию, историю и запись делает слой выше.

// IPRange — AccessIpRange контракта (../consolem/api/openapi.json, схема AccessIpRange).
type IPRange struct {
	Address string `json:"address"`
	Prefix  int64  `json:"prefix"`
}

// Policy — AccessPolicy контракта без version.
type Policy struct {
	PwdMinLength     int64     `json:"pwdMinLength"`
	PwdComplexity    string    `json:"pwdComplexity"`
	PwdHistory       int64     `json:"pwdHistory"`
	PwdAge           int64     `json:"pwdage"`
	LockAfterFails   int64     `json:"lockAfterFails"`
	LockMinutes      int64     `json:"lockMinutes"`
	SingleLogon      bool      `json:"singleLogon"`
	RememberMe       bool      `json:"rememberMe"`
	ClientIPAllow    []IPRange `json:"clientIpAllow"`
	LoginMinLength   int64     `json:"loginMinLength"`
	LoginMinDigits   int64     `json:"loginMinDigits"`
	LoginNotRoleName bool      `json:"loginNotRoleName"`
	// TwoFactor — off или admins; «нет поля — off» (../consolem/api/BACKEND.md:355), поэтому off
	// не пишется. Источника в NGP нет: 2FA там включается у отдельного пользователя вместе с его
	// секретом (NBL/SecurityService.cpp:5040-5083), в Policies.proto поля нет — значение хранит бакенд
	// в PolicyExtraKey без проверки второго фактора (решение Р-2, вариант А).
	TwoFactor string `json:"twoFactor,omitempty"`
}

// PolicyExtra — значение PolicyExtraKey: поля политики, которые хранит бакенд. Пустой TwoFactor — off.
type PolicyExtra struct {
	V         int    `json:"v"`
	TwoFactor string `json:"twoFactor,omitempty"`
}

// PolicyOf — политика контракта по NGP и записи бакенда.
func PolicyOf(p ngp.Policies, extra PolicyExtra) Policy {
	out := PolicyFromNGP(p)
	if extra.TwoFactor == "admins" {
		out.TwoFactor = "admins"
	}
	return out
}

// policyHash — хэш группы policy версии прав. Пустая запись бакенда не входит в хэш: версии,
// записанные до неё, не меняются.
func policyHash(p ngp.Policies, extra PolicyExtra) string {
	if extra.TwoFactor == "" {
		return hashGroup(p)
	}
	return hashGroup([]any{p, extra.TwoFactor})
}

// Поля без источника в NGP (Н-147): бакенд отдаёт одно значение — умолчание контракта — и
// принимает в PATCH только его. privacyMask снят из AccessPolicy в 0.73.0. twoFactor хранит бакенд
// (PolicyExtra).

// complexities — pwdComplexity контракта ↔ complexity_requirements NGP
// (../ngp.axxon/BL/bl.grpc.proto/axxonsoft/bl/security/Policies.proto:40-48). Семантика NGP строже
// и иная (NBL/SecurityService.cpp:72-123, :309-365); бакенд проверяет правило контракта сам до
// записи пароля (В-132), перевод enum — решение владельца В-142.
var complexities = map[string]ngp.PasswordComplexity{
	"none": ngp.PasswordComplexityNone, "password": ngp.PasswordComplexityPassword, "userAndPassword": ngp.PasswordComplexityLoginAndPassword,
}

// PolicyFromNGP проецирует GetPolicies в поля контракта. singleLogon — forbid_multiple_user_sessions
// как есть: NGP отклоняет новый вход, контракт обещает закрыть прежний (Н-147, решение В-141).
func PolicyFromNGP(p ngp.Policies) Policy {
	out := Policy{ClientIPAllow: []IPRange{}, RememberMe: true, PwdComplexity: "none"}
	if pp := p.Password; pp != nil {
		out.PwdMinLength = pp.MinimumPasswordLength
		for name, value := range complexities {
			if value == pp.Complexity {
				out.PwdComplexity = name
			}
		}
		out.PwdHistory = pp.PasswordHistoryCount
		out.PwdAge = pp.MaximumPasswordAgeDays
		out.LockAfterFails = pp.MaximumFailedLogonAttempts
		out.LockMinutes = pp.AccountLockoutDurationMinutes
		out.SingleLogon = pp.ForbidMultipleUserSessions
		if pp.AllowRememberMe != nil {
			out.RememberMe = *pp.AllowRememberMe
		}
	}
	// Адреса клиентов — ip_filters, не trusted_ip_list (Н-147).
	for _, f := range p.IPFilters {
		out.ClientIPAllow = append(out.ClientIPAllow, IPRange{Address: f.IPAddress, Prefix: f.Prefix})
	}
	return out
}

func invalidField(field, message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, message)
	p.Field = field
	return p
}

func notSupportedField(field string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "поле "+field+" не поддерживается: в NGP нет источника")
	p.Field = field
	return p
}

// CheckPolicyFields — правило reference.access.policyFields (контракт 0.90.0,
// ../consolem/api/openapi.json:12127-12133): поле вне declared принимается только с текущим значением,
// другое — 422 NOT_SUPPORTED, field — имя поля. Тело уже проверено PatchPolicy.
func CheckPolicyFields(cur Policy, body []byte, declared []string) error {
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(body, &patch); err != nil {
		return invalidField("", "тело не подходит под AccessPolicyPatch: "+err.Error())
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	var current map[string]any
	if err := json.Unmarshal(raw, &current); err != nil {
		return err
	}
	if _, ok := current["twoFactor"]; !ok {
		current["twoFactor"] = "off" // «нет поля — off» (../consolem/api/BACKEND.md:355)
	}
	if _, ok := current["integrityAction"]; !ok {
		current["integrityAction"] = integrityDefault // «нет поля — warnAdmins» (../consolem/api/BACKEND.md:384)
	}
	names := make([]string, 0, len(patch))
	for name := range patch {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if slices.Contains(declared, name) {
			continue
		}
		var value any
		if err := json.Unmarshal(patch[name], &value); err != nil {
			return invalidField(name, "тип поля не подходит под AccessPolicyPatch")
		}
		if !reflect.DeepEqual(value, current[name]) {
			p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "поле "+name+" система не исполняет: его нет в reference.access.policyFields")
			p.Field = name
			return p
		}
	}
	return nil
}

// policyPatch — AccessPolicyPatch: указатель nil — поле не прислано.
type policyPatch struct {
	PwdMinLength     *int64     `json:"pwdMinLength"`
	PwdComplexity    *string    `json:"pwdComplexity"`
	PwdHistory       *int64     `json:"pwdHistory"`
	PwdAge           *int64     `json:"pwdage"`
	LockAfterFails   *int64     `json:"lockAfterFails"`
	LockMinutes      *int64     `json:"lockMinutes"`
	SingleLogon      *bool      `json:"singleLogon"`
	RememberMe       *bool      `json:"rememberMe"`
	ClientIPAllow    *[]IPRange `json:"clientIpAllow"`
	TwoFactor        *string    `json:"twoFactor"`
	LoginMinLength   *int64     `json:"loginMinLength"`
	LoginMinDigits   *int64     `json:"loginMinDigits"`
	LoginNotRoleName *bool      `json:"loginNotRoleName"`
	IntegrityAction  *string    `json:"integrityAction"`
}

// integrityActions — перечень AccessPolicyPatch.integrityAction (C/api/openapi.json:24358-24366).
// Источника в NGP нет: бакенд исполняет только умолчание warnAdmins и поле не отдаёт
// (C/api/BACKEND.md:384).
var integrityActions = []string{"warnAdmins", "warnAll", "blockNonAdmins", "stopServices"}

const integrityDefault = "warnAdmins"

func decodePatch(body []byte) (policyPatch, error) {
	var patch policyPatch
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&patch); err != nil {
		var typeErr *json.UnmarshalTypeError
		switch {
		case errors.As(err, &typeErr):
			return patch, invalidField(typeErr.Field, "тип поля не подходит под AccessPolicyPatch")
		default:
			if field, ok := unknownField(err); ok {
				return patch, invalidField(field, "поля нет в AccessPolicyPatch")
			}
			return patch, invalidField("", "тело не подходит под AccessPolicyPatch: "+err.Error())
		}
	}
	return patch, nil
}

// unknownField достаёт имя поля из ошибки DisallowUnknownFields: `json: unknown field "x"`.
func unknownField(err error) (string, bool) {
	name, ok := strings.CutPrefix(err.Error(), `json: unknown field "`)
	if !ok {
		return "", false
	}
	return strings.TrimSuffix(name, `"`), true
}

func checkRange(field string, value *int64, lo, hi int64) error {
	if value != nil && (*value < lo || (hi >= 0 && *value > hi)) {
		return invalidField(field, fmt.Sprintf("%s вне %d…%d", field, lo, hi))
	}
	return nil
}

// PolicyChange — итог PatchPolicy: новая политика NGP и запись бакенда; флаги — что писать.
type PolicyChange struct {
	NGP          ngp.Policies
	Extra        PolicyExtra
	NGPChanged   bool
	ExtraChanged bool
}

// PatchPolicy проверяет PATCH и возвращает новую политику NGP целиком: modified_pwd_policy и
// ip_filters заменяют запись и список полностью (Н-147, SM/ChangeSetConverter.h:1155-1222), поэтому
// guid, имя и непереданные поля берутся из текущей. Флаги false — значения те же, писать нечего.
// Диапазоны схемы проверяет бакенд: NGP числа не ограничивает (NBL/SecurityService.cpp:1288-1317).
func PatchPolicy(cur ngp.Policies, extra PolicyExtra, body []byte) (PolicyChange, error) {
	change, err := patchPolicy(cur, body)
	if err != nil {
		return PolicyChange{NGP: cur, Extra: extra}, err
	}
	change.Extra = extra
	if tf := change.twoFactor; tf != nil {
		next := ""
		if *tf == "admins" {
			next = "admins"
		}
		change.ExtraChanged = next != extra.TwoFactor
		change.Extra = PolicyExtra{V: recordVersion, TwoFactor: next}
	}
	return change.PolicyChange, nil
}

type policyPatchResult struct {
	PolicyChange
	twoFactor *string
}

func patchPolicy(cur ngp.Policies, body []byte) (policyPatchResult, error) {
	fail := func(err error) (policyPatchResult, error) { return policyPatchResult{}, err }
	patch, err := decodePatch(body)
	if err != nil {
		return fail(err)
	}
	for _, check := range []error{
		checkRange("pwdMinLength", patch.PwdMinLength, 8, 20),
		checkRange("pwdHistory", patch.PwdHistory, 0, 24),
		checkRange("pwdage", patch.PwdAge, 0, -1),
		checkRange("lockAfterFails", patch.LockAfterFails, 0, 999),
		checkRange("lockMinutes", patch.LockMinutes, 0, 99999),
		checkRange("loginMinLength", patch.LoginMinLength, 0, 100),
		checkRange("loginMinDigits", patch.LoginMinDigits, 0, 100),
	} {
		if check != nil {
			return fail(check)
		}
	}
	if patch.PwdComplexity != nil {
		if _, ok := complexities[*patch.PwdComplexity]; !ok {
			return fail(invalidField("pwdComplexity", "pwdComplexity вне перечня none, password, userAndPassword"))
		}
	}
	if patch.TwoFactor != nil && *patch.TwoFactor != "off" && *patch.TwoFactor != "admins" {
		return fail(invalidField("twoFactor", "twoFactor вне перечня off, admins"))
	}
	if patch.IntegrityAction != nil && !slices.Contains(integrityActions, *patch.IntegrityAction) {
		return fail(invalidField("integrityAction", "integrityAction вне перечня warnAdmins, warnAll, blockNonAdmins, stopServices"))
	}
	var ranges []IPRange
	if patch.ClientIPAllow != nil {
		ranges = *patch.ClientIPAllow
		seen := map[netip.Prefix]bool{}
		for i, r := range ranges {
			field := "clientIpAllow/" + strconv.Itoa(i)
			addr, err := netip.ParseAddr(r.Address)
			if err != nil || !addr.Is4() {
				return fail(invalidField(field+"/address", "адрес не IPv4"))
			}
			if r.Prefix < 1 || r.Prefix > 32 {
				return fail(invalidField(field+"/prefix", "длина префикса вне 1…32"))
			}
			key := netip.PrefixFrom(addr, int(r.Prefix))
			if seen[key] {
				p := invalidField(field, "диапазон повторяется")
				p.Params = map[string]any{"reason": "duplicate"}
				return fail(p)
			}
			seen[key] = true
		}
	}
	// Поля без источника — после проверок схемы: значение вне схемы — 422 VALIDATION_FAILED.
	switch {
	case patch.LoginMinLength != nil && *patch.LoginMinLength != 0:
		return fail(notSupportedField("loginMinLength"))
	case patch.LoginMinDigits != nil && *patch.LoginMinDigits != 0:
		return fail(notSupportedField("loginMinDigits"))
	case patch.LoginNotRoleName != nil && *patch.LoginNotRoleName:
		return fail(notSupportedField("loginNotRoleName"))
	case patch.IntegrityAction != nil && *patch.IntegrityAction != integrityDefault:
		return fail(notSupportedField("integrityAction"))
	}

	next := cur
	pp := ngp.PasswordPolicy{}
	if cur.Password != nil {
		pp = *cur.Password
	}
	if pp.AllowRememberMe != nil {
		remember := *pp.AllowRememberMe
		pp.AllowRememberMe = &remember
	}
	setInt := func(dst *int64, v *int64) {
		if v != nil {
			*dst = *v
		}
	}
	setInt(&pp.MinimumPasswordLength, patch.PwdMinLength)
	setInt(&pp.PasswordHistoryCount, patch.PwdHistory)
	setInt(&pp.MaximumPasswordAgeDays, patch.PwdAge)
	setInt(&pp.MaximumFailedLogonAttempts, patch.LockAfterFails)
	setInt(&pp.AccountLockoutDurationMinutes, patch.LockMinutes)
	if patch.PwdComplexity != nil {
		pp.Complexity = complexities[*patch.PwdComplexity]
	}
	if patch.SingleLogon != nil {
		pp.ForbidMultipleUserSessions = *patch.SingleLogon
	}
	if patch.RememberMe != nil {
		remember := *patch.RememberMe
		pp.AllowRememberMe = &remember
	}
	next.Password = &pp
	if patch.ClientIPAllow != nil {
		next.IPFilters = make([]ngp.IPFilter, 0, len(ranges))
		for _, r := range ranges {
			// guid прежнего фильтра с тем же диапазоном сохраняется; новому NGP выдаст свой.
			filter := ngp.IPFilter{IPAddress: r.Address, Prefix: r.Prefix}
			for _, old := range cur.IPFilters {
				if old.IPAddress == r.Address && old.Prefix == r.Prefix {
					filter.GUID = old.GUID
				}
			}
			next.IPFilters = append(next.IPFilters, filter)
		}
	}
	before, after := PolicyFromNGP(cur), PolicyFromNGP(next)
	changed := !policyEqual(before, after)
	return policyPatchResult{PolicyChange: PolicyChange{NGP: next, NGPChanged: changed}, twoFactor: patch.TwoFactor}, nil
}

func policyEqual(a, b Policy) bool {
	if !slices.Equal(a.ClientIPAllow, b.ClientIPAllow) {
		return false
	}
	a.ClientIPAllow, b.ClientIPAllow = nil, nil
	return reflect.DeepEqual(a, b)
}

// noEnd — граница «блокировка без срока»: контракт пишет её как 9999-12-31T23:59:59Z
// (../consolem/api/openapi.json, AccessUser.lockedUntil; ../consolem/tests/api-access.js:752-782).
var noEnd = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

// lockedTillLayout — boost ISO-строка locked_till NGP в UTC (NBL/SecurityService.cpp:425-449).
const lockedTillLayout = "20060102T150405"

func parseLockedTill(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation(lockedTillLayout, value, time.UTC)
	return t, err == nil
}

// LockedUntil — lockedUntil контракта по locked_till NGP: прошедший срок не блокирует
// (SM/SecurityManagerImpl.cpp:1571-1580), поэтому nil.
func LockedUntil(lockedTill string, now time.Time) *string {
	t, ok := parseLockedTill(lockedTill)
	if !ok || !t.After(now) {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// Caller — права применяющего: Admin — роль с unr (встроенная «Администратор»), Manager — функция
// USERS_RIGHTS_SETUP или ur=ALL (управляющий, контракт-3.2, `:218`).
type Caller struct {
	Admin   bool
	Manager bool
}

// UnlockRequest — разблокировка пользователя User. TargetAdmin — у пользователя роль «Администратор».
type UnlockRequest struct {
	User        ngp.User
	TargetAdmin bool
	Caller      Caller
	Now         time.Time
}

// Unlock решает, что записать в NGP: пользователя целиком с пустым locked_till (ChangeConfig
// заменяет запись целиком, SM/ChangeSetConverter.h:742-814). changed=false — снимать нечего
// (нет срока или он прошёл): ни записи, ни новой версии, ни истории.
// Выключенный пользователь (enabled=false) не считается заблокированным: NGP так же хранит
// постоянную блокировку при lockMinutes=0 и ручное выключение, и включение вернуло бы доступ
// выключенному администратором (Н-147; предложение В-143). Счётчик неверных входов NGP при
// разблокировке не сбрасывает (SM/SecurityManagerImpl.cpp:1638-1642).
func Unlock(req UnlockRequest) (ngp.User, bool, error) {
	if !req.Caller.Admin && !req.Caller.Manager {
		return req.User, false, problem.New(http.StatusForbidden, problem.CodePermissionDenied, "снимать блокировку может администратор или управляющий")
	}
	till, ok := parseLockedTill(req.User.LockedTill)
	if !ok || !till.After(req.Now) {
		return req.User, false, nil
	}
	if !req.Caller.Admin && (req.TargetAdmin || !till.Before(noEnd)) {
		return req.User, false, problem.New(http.StatusForbidden, problem.CodePermissionDenied, "администратора и блокировку без срока снимает только администратор")
	}
	next := req.User
	next.LockedTill = ""
	return next, true, nil
}
