package fakengp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Засев SharedKV бакенда правами набора (план 3.2, раздел 3.8, X17 для подделки). На стенде те же
// записи пишет internal/standreset (Access.Reset → AccessPlan.Seed); подделка кладёт их при загрузке
// набора, потому что набор с fixturePatch знает только она. Ключи — internal/access/keys.go; пакет
// internal/access сюда не импортируется: его тесты сами импортируют подделку.
// UNVERIFIED: засев — управление стендом, у настоящего NGP его нет.

const (
	accessKVPrefix       = "configurator"
	accessRolesMapKey    = "access/roles-map"
	accessPasswordsKey   = "access/passwords"
	accessHistoryPrefix  = "access/history/"
	accessReferenceKey   = "access/reference"
	accessRecordVersion  = 1
	fixtureHistoryFormat = "строка access.history набора %d: нет id или at"
)

// encodeKVKey — копия ngp.EncodeKVKey (internal/ngp/sharedkv.go:26-44): «k.» и %XX для «%», «/», «.», «\».
func encodeKVKey(key string) string {
	var b strings.Builder
	b.WriteString("k.")
	for i := 0; i < len(key); i++ {
		switch c := key[i]; c {
		case '%', '/', '.', '\\':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// checkFixtureRoles отклоняет роль access.roles без objectAccess: так выглядит роль ответа
// GET /access (objectAccessCount вместо objectAccess), а набору нужен полный объектный доступ
// (../consolem/tests/api-read.js:255-260). Отказ даёт /control/reset 400, бакенд — 422 VALIDATION_FAILED.
func checkFixtureRoles(doc any) error {
	root, _ := doc.(map[string]any)
	acc, _ := root["access"].(map[string]any)
	roles, _ := acc["roles"].([]any)
	for i, item := range roles {
		role, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("access.roles[%d]: не объект", i)
		}
		if _, ok := role["objectAccess"].(map[string]any); !ok {
			return fmt.Errorf("access.roles[%d] (%v): нет objectAccess", i, role["id"])
		}
	}
	return nil
}

// accessSeeds — записи SharedKV прав набора: соответствие uid роли «Администратор» набора встроенной
// роли NGP (В-136), признаки паролей (В-130), справочник applyAccess и история набора как есть.
func accessSeeds(f *fixtureFile, adminFixtureRoleID string) ([]SharedKVSeed, error) {
	roles := map[string]string{}
	if adminFixtureRoleID != "" && adminFixtureRoleID != builtinAdminRole {
		roles[adminFixtureRoleID] = builtinAdminRole
	}
	type flags struct {
		HasPassword     bool `json:"hasPassword"`
		PasswordByAdmin bool `json:"passwordByAdmin"`
	}
	users := map[string]flags{}
	for _, u := range f.Access.Users {
		users[u.ID] = flags{HasPassword: u.HasPassword, PasswordByAdmin: u.PasswordByAdmin}
	}
	rolesValue, err := json.Marshal(struct {
		V     int               `json:"v"`
		Roles map[string]string `json:"roles"`
	}{accessRecordVersion, roles})
	if err != nil {
		return nil, err
	}
	usersValue, err := json.Marshal(struct {
		V     int              `json:"v"`
		Users map[string]flags `json:"users"`
	}{accessRecordVersion, users})
	if err != nil {
		return nil, err
	}
	referenceValue, err := json.Marshal(struct {
		V       int         `json:"v"`
		Access  interface{} `json:"access"`
		Feature []string    `json:"features"`
	}{accessRecordVersion, f.Reference.Access, f.Reference.Capabilities.Features})
	if err != nil {
		return nil, err
	}
	seeds := []SharedKVSeed{
		{Prefix: accessKVPrefix, Key: encodeKVKey(accessRolesMapKey), Value: rolesValue},
		{Prefix: accessKVPrefix, Key: encodeKVKey(accessPasswordsKey), Value: usersValue},
		{Prefix: accessKVPrefix, Key: encodeKVKey(accessReferenceKey), Value: referenceValue},
	}
	seen := map[string]bool{}
	for i, raw := range f.Access.History {
		var entry struct {
			ID string `json:"id"`
			At string `json:"at"`
		}
		if err := json.Unmarshal(raw, &entry); err != nil || entry.ID == "" || entry.At == "" {
			return nil, fmt.Errorf(fixtureHistoryFormat, i)
		}
		// Ключ — access.HistoryKey (internal/access/keys.go:58-60).
		key := accessHistoryPrefix + strings.TrimSpace(entry.At) + "-" + entry.ID
		if seen[key] {
			return nil, errors.New("строка access.history набора повторяется: " + entry.ID)
		}
		seen[key] = true
		seeds = append(seeds, SharedKVSeed{Prefix: accessKVPrefix, Key: encodeKVKey(key), Value: raw})
	}
	return seeds, nil
}
