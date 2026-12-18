package access

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func ngpPolicies() ngp.Policies {
	remember := true
	return ngp.Policies{
		Password: &ngp.PasswordPolicy{
			PolicyName: "Default", GUID: "00000000-0000-0000-0000-000000000000",
			MinimumPasswordLength: 8, Complexity: ngp.PasswordComplexityPassword,
			MaximumFailedLogonAttempts: 5, AccountLockoutDurationMinutes: 30, AllowRememberMe: &remember,
		},
		IPFilters:        []ngp.IPFilter{{GUID: "f1", IPAddress: "10.0.0.0", Prefix: 8}},
		TrustedIPFilters: []ngp.IPFilter{{GUID: "t1", IPAddress: "192.168.0.0", Prefix: 16}},
	}
}

func problemOf(t *testing.T, err error) *problem.Problem {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("ошибка %v — не problem", err)
	}
	return p
}

func TestPolicyFromNGP(t *testing.T) {
	got := PolicyFromNGP(ngpPolicies())
	want := Policy{
		PwdMinLength: 8, PwdComplexity: "password", LockAfterFails: 5, LockMinutes: 30, RememberMe: true,
		ClientIPAllow: []IPRange{{Address: "10.0.0.0", Prefix: 8}},
	}
	if got.PwdMinLength != want.PwdMinLength || got.PwdComplexity != want.PwdComplexity || got.LockAfterFails != 5 ||
		got.LockMinutes != 30 || !got.RememberMe || got.SingleLogon ||
		len(got.ClientIPAllow) != 1 || got.ClientIPAllow[0] != want.ClientIPAllow[0] ||
		got.LoginMinLength != 0 || got.LoginMinDigits != 0 || got.LoginNotRoleName {
		t.Fatalf("PolicyFromNGP = %+v", got)
	}
}

// Контракт 0.73.0 снял privacyMask из AccessPolicy, а twoFactor необязателен: «нет поля — off».
// Ответ при off не несёт ни того, ни другого (приёмка пина c7fa9de, находка П0-4).
func TestPolicyJSONHasNoPrivacyMaskAndTwoFactor(t *testing.T) {
	raw, err := json.Marshal(PolicyOf(ngpPolicies(), PolicyExtra{}))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"privacyMask", "twoFactor"} {
		if _, ok := fields[name]; ok {
			t.Fatalf("в ответе политики есть %s: %s", name, raw)
		}
	}
}

// TestPolicyPatchKeepsOtherFields: переданные поля заменяются, остальные — прежние; NGP получает
// полную политику с guid и именем (Н-147: modified_pwd_policy заменяет запись целиком), доверенные
// адреса не трогаются.
func TestPolicyPatchKeepsOtherFields(t *testing.T) {
	cur := ngpPolicies()
	change, err := PatchPolicy(cur, PolicyExtra{}, []byte(`{"pwdMinLength":12,"pwdComplexity":"none","singleLogon":true,"clientIpAllow":[{"address":"172.16.0.0","prefix":12}]}`))
	if err != nil || !change.NGPChanged || change.ExtraChanged {
		t.Fatalf("PatchPolicy: %v, %+v", err, change)
	}
	next := change.NGP
	p := next.Password
	if p.MinimumPasswordLength != 12 || p.Complexity != ngp.PasswordComplexityNone || !p.ForbidMultipleUserSessions ||
		p.GUID != cur.Password.GUID || p.PolicyName != "Default" || p.MaximumFailedLogonAttempts != 5 ||
		p.AllowRememberMe == nil || !*p.AllowRememberMe {
		t.Fatalf("политика = %+v", p)
	}
	if len(next.IPFilters) != 1 || next.IPFilters[0].IPAddress != "172.16.0.0" || next.IPFilters[0].Prefix != 12 {
		t.Fatalf("ip_filters = %+v", next.IPFilters)
	}
	if len(next.TrustedIPFilters) != 1 || next.TrustedIPFilters[0].GUID != "t1" {
		t.Fatalf("trusted = %+v", next.TrustedIPFilters)
	}
	if cur.Password.MinimumPasswordLength != 8 {
		t.Fatal("PatchPolicy изменил текущую политику")
	}
}

func TestPolicyPatchNoop(t *testing.T) {
	change, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"pwdMinLength":8,"twoFactor":"off","loginMinLength":0}`))
	if err != nil || change.NGPChanged || change.ExtraChanged {
		t.Fatalf("PatchPolicy без изменений: %v, %+v", err, change)
	}
	change, err = PatchPolicy(ngpPolicies(), PolicyExtra{V: 1, TwoFactor: "admins"}, []byte(`{"twoFactor":"admins"}`))
	if err != nil || change.NGPChanged || change.ExtraChanged {
		t.Fatalf("повтор admins: %v, %+v", err, change)
	}
}

// TestPolicyTwoFactorStoredByBackend: источника twoFactor в NGP нет (Р-2, вариант А) — admins меняет
// только запись бакенда, off её очищает; политика NGP не пишется.
func TestPolicyTwoFactorStoredByBackend(t *testing.T) {
	change, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"twoFactor":"admins"}`))
	if err != nil || change.NGPChanged || !change.ExtraChanged || change.Extra.TwoFactor != "admins" || change.Extra.V != recordVersion {
		t.Fatalf("admins: %v, %+v", err, change)
	}
	if got := PolicyOf(ngpPolicies(), change.Extra); got.TwoFactor != "admins" {
		t.Fatalf("PolicyOf: %+v", got)
	}
	change, err = PatchPolicy(ngpPolicies(), PolicyExtra{V: 1, TwoFactor: "admins"}, []byte(`{"twoFactor":"off"}`))
	if err != nil || !change.ExtraChanged || change.Extra.TwoFactor != "" {
		t.Fatalf("off: %v, %+v", err, change)
	}
	if policyHash(ngpPolicies(), PolicyExtra{}) != hashGroup(ngpPolicies()) {
		t.Fatal("хэш политики без записи бакенда изменился: версии прежних записей поплывут")
	}
	if policyHash(ngpPolicies(), PolicyExtra{TwoFactor: "admins"}) == hashGroup(ngpPolicies()) {
		t.Fatal("twoFactor не входит в хэш версии")
	}
}

// TestPolicyUnsupportedField422: поля без источника в NGP (Н-147) — 422 NOT_SUPPORTED, если значение
// отличается от единственного, которое бакенд отдаёт.
func TestPolicyUnsupportedField422(t *testing.T) {
	for body, field := range map[string]string{
		`{"loginMinLength":6}`:                   "loginMinLength",
		`{"loginMinDigits":2}`:                   "loginMinDigits",
		`{"loginNotRoleName":true}`:              "loginNotRoleName",
		`{"pwdMinLength":12,"loginMinDigits":1}`: "loginMinDigits",
	} {
		_, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(body))
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != field {
			t.Fatalf("%s: %+v", body, p)
		}
	}
}

func TestPolicyPatchValidation(t *testing.T) {
	cases := map[string]string{
		`{"pwdMinLength":7}`:      "pwdMinLength",
		`{"pwdMinLength":21}`:     "pwdMinLength",
		`{"pwdComplexity":"x"}`:   "pwdComplexity",
		`{"pwdHistory":25}`:       "pwdHistory",
		`{"pwdage":-1}`:           "pwdage",
		`{"lockAfterFails":1000}`: "lockAfterFails",
		`{"lockMinutes":100000}`:  "lockMinutes",
		`{"clientIpAllow":[{"address":"300.1.1.1","prefix":8}]}`: "clientIpAllow/0/address",
		`{"clientIpAllow":[{"address":"10.0.0.1","prefix":33}]}`: "clientIpAllow/0/prefix",
		`{"clientIpAllow":[{"address":"10.0.0.1","prefix":0}]}`:  "clientIpAllow/0/prefix",
		`{"unknown":1}`:            "unknown",
		`{"privacyMask":"mosaic"}`: "privacyMask",
		`{"twoFactor":"x"}`:        "twoFactor",
		`{"pwdMinLength":"8"}`:     "pwdMinLength",
	}
	for body, field := range cases {
		_, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(body))
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed || p.Field != field {
			t.Fatalf("%s: %+v", body, p)
		}
	}
	_, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"clientIpAllow":[{"address":"10.0.0.0","prefix":8},{"address":"10.0.0.0","prefix":8}]}`))
	p := problemOf(t, err)
	if p.Code != problem.CodeValidationFailed || p.Field != "clientIpAllow/1" || p.Params["reason"] != "duplicate" {
		t.Fatalf("повтор диапазона: %+v", p)
	}
}

var unlockNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func lockedUser(till string) ngp.User {
	return ngp.User{ID: "u1", Login: "olga", Enabled: true, LockedTill: till}
}

// TestUnlockTemporary: временная блокировка — очистить locked_till, вернуть пользователя целиком.
func TestUnlockTemporary(t *testing.T) {
	user := lockedUser("20261206T130000")
	user.Email = "olga@example.com"
	next, changed, err := Unlock(UnlockRequest{User: user, Caller: Caller{Manager: true}, Now: unlockNow})
	if err != nil || !changed {
		t.Fatalf("Unlock: %v, changed=%v", err, changed)
	}
	if next.LockedTill != "" || next.Email != "olga@example.com" || !next.Enabled || next.ID != "u1" {
		t.Fatalf("пользователь = %+v", next)
	}
}

// TestUnlockNoop: без блокировки и со сроком в прошлом — без записи.
func TestUnlockNoop(t *testing.T) {
	for _, till := range []string{"", "20261206T110000"} {
		_, changed, err := Unlock(UnlockRequest{User: lockedUser(till), Caller: Caller{Manager: true}, Now: unlockNow})
		if err != nil || changed {
			t.Fatalf("%q: %v, changed=%v", till, err, changed)
		}
	}
	// Выключенный пользователь — не блокировка: unlock его не включает (Н-147, В-143).
	user := lockedUser("")
	user.Enabled = false
	next, changed, err := Unlock(UnlockRequest{User: user, Caller: Caller{Admin: true}, Now: unlockNow})
	if err != nil || changed || next.Enabled {
		t.Fatalf("выключенный: %v, changed=%v, %+v", err, changed, next)
	}
}

// TestUnlockAdminOnlyByAdmin: администратора и блокировку без срока снимает только администратор;
// без права настройки пользователей — 403 всегда.
func TestUnlockAdminOnlyByAdmin(t *testing.T) {
	forbidden := []UnlockRequest{
		{User: lockedUser("20261206T130000"), TargetAdmin: true, Caller: Caller{Manager: true}, Now: unlockNow},
		{User: lockedUser("99991231T235959"), Caller: Caller{Manager: true}, Now: unlockNow},
		{User: lockedUser("20261206T130000"), Caller: Caller{}, Now: unlockNow},
	}
	for i, req := range forbidden {
		_, _, err := Unlock(req)
		p := problemOf(t, err)
		if p.Status != http.StatusForbidden || p.Code != problem.CodePermissionDenied {
			t.Fatalf("случай %d: %+v", i, p)
		}
	}
	for i, req := range []UnlockRequest{
		{User: lockedUser("20261206T130000"), TargetAdmin: true, Caller: Caller{Admin: true}, Now: unlockNow},
		{User: lockedUser("99991231T235959"), Caller: Caller{Admin: true}, Now: unlockNow},
	} {
		if _, changed, err := Unlock(req); err != nil || !changed {
			t.Fatalf("администратор, случай %d: %v, changed=%v", i, err, changed)
		}
	}
}

func TestLockedUntil(t *testing.T) {
	cases := map[string]string{"": "", "20261206T130000": "2026-12-06T13:00:00Z", "99991231T235959": "9999-12-31T23:59:59Z", "20261206T110000": ""}
	for till, want := range cases {
		got := LockedUntil(till, unlockNow)
		if (want == "" && got != nil) || (want != "" && (got == nil || *got != want)) {
			t.Fatalf("LockedUntil(%q) = %v, ждём %q", till, got, want)
		}
	}
}

// TestPolicyIntegrityAction: integrityAction (0.98.0) без источника — warnAdmins по умолчанию;
// прежнее значение — без изменений, другое из перечня — 422 NOT_SUPPORTED, вне перечня — 422
// VALIDATION_FAILED (C/api/openapi.json:12859, :24358-24366; C/tests/api-access.js:1386-1403).
func TestPolicyIntegrityAction(t *testing.T) {
	change, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"integrityAction":"warnAdmins"}`))
	if err != nil || change.NGPChanged || change.ExtraChanged {
		t.Fatalf("warnAdmins: %v, %+v", err, change)
	}
	if err := CheckPolicyFields(PolicyOf(ngpPolicies(), PolicyExtra{}), []byte(`{"integrityAction":"warnAdmins"}`), nil); err != nil {
		t.Fatalf("warnAdmins вне policyFields: %v", err)
	}
	for _, value := range []string{"warnAll", "blockNonAdmins", "stopServices"} {
		_, err := PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"integrityAction":"`+value+`"}`))
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != "integrityAction" {
			t.Fatalf("%s: %+v", value, p)
		}
	}
	_, err = PatchPolicy(ngpPolicies(), PolicyExtra{}, []byte(`{"integrityAction":"shutdown"}`))
	p := problemOf(t, err)
	if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed || p.Field != "integrityAction" {
		t.Fatalf("shutdown: %+v", p)
	}
	raw, _ := json.Marshal(PolicyOf(ngpPolicies(), PolicyExtra{}))
	if json.Valid(raw) && bytes.Contains(raw, []byte("integrityAction")) {
		t.Fatalf("GET отдаёт integrityAction: %s", raw)
	}
}
