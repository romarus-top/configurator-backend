package fakengp_test

import (
	"encoding/json"
	"testing"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const adminFixtureRole = "80000001-0000-4000-8000-000000000000"

// accessSeeds — записи засева SharedKV подделки по ключу бакенда (configurator/<ключ>).
func accessSeeds(t *testing.T, st *fakengp.Store) map[string]json.RawMessage {
	t.Helper()
	out := map[string]json.RawMessage{}
	for _, seed := range st.Stand.SharedKV {
		if seed.Prefix != "configurator" {
			continue
		}
		key, ok := ngp.DecodeKVKey(seed.Key)
		if !ok {
			t.Fatalf("ключ засева %q не из EncodeKVKey", seed.Key)
		}
		out[key] = seed.Value
	}
	return out
}

// TestResetLoadsAccess: набор кладёт в SharedKV соответствие uid роли «Администратор» набора
// встроенной роли NGP (В-136) и признаки паролей пользователей набора (В-130).
func TestResetLoadsAccess(t *testing.T) {
	st, err := fakengp.LoadFixtureLayers(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	seeds := accessSeeds(t, st)
	var roles access.RolesMap
	if err := json.Unmarshal(seeds[access.RolesMapKey], &roles); err != nil {
		t.Fatalf("roles-map: %v", err)
	}
	if roles.V != 1 || len(roles.Roles) != 1 || roles.Roles[adminFixtureRole] != access.BuiltinAdminRoleID {
		t.Fatalf("roles-map = %+v", roles)
	}
	var passwords access.Passwords
	if err := json.Unmarshal(seeds[access.PasswordsKey], &passwords); err != nil {
		t.Fatalf("passwords: %v", err)
	}
	if len(passwords.Users) != 387 {
		t.Fatalf("признаков паролей %d, ждём 387", len(passwords.Users))
	}
	if f := passwords.Users[meUID]; !f.HasPassword {
		t.Fatalf("признаки пользователя me: %+v", f)
	}
}

// TestResetSeedsHistory: 70 строк access.history набора лежат под access/history/<at>-<id> как есть.
func TestResetSeedsHistory(t *testing.T) {
	st, err := fakengp.LoadFixtureLayers(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	seeds := accessSeeds(t, st)
	key := access.HistoryKey("2026-10-29T06:41:00Z", "e0000001-0000-4000-8000-000000000000")
	raw, ok := seeds[key]
	if !ok {
		t.Fatalf("нет записи истории %s", key)
	}
	var entry map[string]any
	if err := json.Unmarshal(raw, &entry); err != nil || entry["actor"] != "admin" {
		t.Fatalf("запись истории %s: %s", key, raw)
	}
	n := 0
	for k := range seeds {
		if len(k) > len(access.HistoryPrefix) && k[:len(access.HistoryPrefix)] == access.HistoryPrefix {
			n++
		}
	}
	if n != 70 {
		t.Fatalf("записей истории %d, ждём 70", n)
	}
}

// TestFixturePatchRoleWithoutObjectAccessRejected: роль в access.roles без objectAccess (форма
// ответа GET /access) — отказ патча (../consolem/tests/api-read.js:255-260).
func TestFixturePatchRoleWithoutObjectAccessRejected(t *testing.T) {
	patch := []byte(`{"access":{"roles":[{"id":"` + adminFixtureRole + `","name":"Администратор","global":{"unr":true},"kindAccess":{},"folderAccess":{},"objectAccessCount":0}]}}`)
	if _, err := fakengp.LoadFixtureLayers(data.OneDomain, patch); err == nil {
		t.Fatal("роль без objectAccess принята")
	}
	ok := []byte(`{"access":{"roles":[{"id":"` + adminFixtureRole + `","name":"Администратор","global":{"unr":true},"kindAccess":{},"folderAccess":{},"objectAccess":{}}]}}`)
	if _, err := fakengp.LoadFixtureLayers(data.OneDomain, ok); err != nil {
		t.Fatalf("роль с objectAccess отклонена: %v", err)
	}
}

// TestFixtureLockedUntilLoads: lockedUntil пользователя набора (RFC 3339) становится locked_till NGP —
// boost ISO-строкой UTC (../ngp.axxon/BL/NativeBL/SecurityService.cpp:425-449); срок без конца
// 9999-12-31T23:59:59Z тоже (тесты разблокировки, ../consolem/tests/api-access.js:717-782).
func TestFixtureLockedUntilLoads(t *testing.T) {
	patch := []byte(`{"access":{"users":[{"id":"` + meUID + `","login":"root","name":"root","enabled":true,"roleIds":["` + adminFixtureRole + `"],"lockedUntil":"9999-12-31T23:59:59Z"}]}}`)
	st, err := fakengp.LoadFixtureLayers(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Users) != 1 || st.Users[0].LockedTill != "99991231T235959" {
		t.Fatalf("users = %+v", st.Users)
	}
}

// TestFixtureLockedUntilShifted: срок блокировки набора сдвигается на «сейчас − capturedAt», как все
// даты набора (../consolem/api/BACKEND.md:546), от старта процесса: capturedAt + 1 ч — в пределах часа.
func TestFixtureLockedUntilShifted(t *testing.T) {
	patch := []byte(`{"capturedAt":"2026-10-29T09:00:00Z","access":{"users":[{"id":"` + meUID + `","login":"root","name":"root","enabled":true,"roleIds":["` + adminFixtureRole + `"],"lockedUntil":"2026-10-29T10:00:00Z"}]}}`)
	st, err := fakengp.LoadFixtureLayers(data.OneDomain, patch)
	if err != nil {
		t.Fatal(err)
	}
	got, err := time.Parse("20060102T150405", st.Users[0].LockedTill)
	if err != nil {
		t.Fatalf("locked_till %q: %v", st.Users[0].LockedTill, err)
	}
	if d := time.Until(got); d <= 0 || d > 61*time.Minute {
		t.Fatalf("блокировка через %v, ждём до часа от старта процесса", d)
	}
}

// TestFixturePasswordPolicyLoads: политика паролей подделки — из reference.access.passwordPolicy набора.
func TestFixturePasswordPolicyLoads(t *testing.T) {
	st, err := fakengp.LoadFixtureLayers(data.OneDomain)
	if err != nil {
		t.Fatal(err)
	}
	if p := st.PasswordPolicy; p == nil || p.MinLength != 8 || !p.Letter || !p.Digit || !p.NotLogin {
		t.Fatalf("политика набора: %+v", p)
	}
}
