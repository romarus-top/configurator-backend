package access_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Отказы на входные поля 0.98.0 без возможности (docs/dev-notes/контракт-отказы-422.md, раздел 3;
// план docs/plans/отказы-422.md). Тесты consolem их не проверяют: у нас они SKIP.

func assertNotSupported(t *testing.T, err error, field, what string) {
	t.Helper()
	p := problemOf(t, err)
	if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != field {
		t.Fatalf("%s: %+v", what, p)
	}
}

// TestApplyPasswordChangeNotSupported: без accessPasswordChange mustChangePassword: true и oldPassword —
// 422 NOT_SUPPORTED, field — имя поля (C/api/openapi.json:13248, C/tests/api-access.js:1559-1575);
// oldPassword — и в чужой записи (К-66); mustChangePassword: false и запрос без полей — 200.
func TestApplyPasswordChangeNotSupported(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	cases := []struct {
		what, field string
		change      access.Change
	}{
		{"признак с паролем", "mustChangePassword", changedUser(t, otherID, "olga", func(doc map[string]any) {
			doc["password"] = "Zx-Secret-41"
			doc["mustChangePassword"] = true
		})},
		{"признак без пароля", "mustChangePassword", changedUser(t, otherID, "olga", func(doc map[string]any) {
			doc["mustChangePassword"] = true
		})},
		{"признак у себя", "mustChangePassword", changedUser(t, userID, "root", func(doc map[string]any) {
			doc["roleIds"] = []string{adminID}
			doc["password"] = "Own-Secret-41"
			doc["mustChangePassword"] = true
		})},
		{"текущий пароль у себя", "oldPassword", changedUser(t, userID, "root", func(doc map[string]any) {
			doc["roleIds"] = []string{adminID}
			doc["password"] = "Own-Secret-41"
			doc["oldPassword"] = "x"
		})},
		{"текущий пароль у другого", "oldPassword", changedUser(t, otherID, "olga", func(doc map[string]any) {
			doc["password"] = "Zx-Secret-41"
			doc["oldPassword"] = "x"
		})},
	}
	for _, c := range cases {
		_, err := s.Apply(context.Background(), applySession(), applyBody(version, c.change), idx)
		assertNotSupported(t, err, c.field, c.what)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("отказ пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
	_, err := s.Apply(context.Background(), applySession(), applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) {
		doc["password"] = "Zx-Secret-41"
		doc["mustChangePassword"] = false
	})), idx)
	if err != nil {
		t.Fatalf("mustChangePassword: false: %v", err)
	}
}

// TestApplyLdapLinkNotSupported: без accessCatalogUsers ненулевой ldapLink — 422 NOT_SUPPORTED,
// field: ldapLink (C/api/openapi.json:13245), и без catalogId (К-68); null — как нет поля.
func TestApplyLdapLinkNotSupported(t *testing.T) {
	_, s, version, idx := applyFixture(t)
	_, err := s.Apply(context.Background(), applySession(), applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) {
		doc["ldapLink"] = map[string]any{"dn": "cn=olga,dc=example"}
	})), idx)
	assertNotSupported(t, err, "ldapLink", "ldapLink")
	_, err = s.Apply(context.Background(), applySession(), applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) {
		doc["ldapLink"] = nil
		doc["name"] = "Другое имя"
	})), idx)
	if err != nil {
		t.Fatalf("ldapLink: null: %v", err)
	}
}

func retryBody(version string, pairs ...access.RetryObject) access.ApplyRequest {
	return access.ApplyRequest{Version: version, Changes: []access.Change{}, History: []json.RawMessage{}, CellHistory: []json.RawMessage{}, RetryObjects: pairs}
}

// TestApplyRetryObjects: повтор пар (C/api/openapi.json:14703-14722) — только администратору и
// управляющему, иначе 403; незнакомая пара ничего не меняет (К-67); пара без полей — 422.
func TestApplyRetryObjects(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	pair := access.RetryObject{RoleID: roleID, ObjectID: cameraID}
	got, err := s.Apply(context.Background(), applySession(), retryBody(version, pair), idx)
	if err != nil || got.Access == nil || got.Access.Version != version {
		t.Fatalf("повтор администратором = %+v, %v", got, err)
	}
	if len(applyCalls(f)) != 0 {
		t.Fatalf("незнакомая пара пишет в NGP: %v", applyCalls(f))
	}
	for _, bad := range []access.RetryObject{{RoleID: roleID}, {ObjectID: cameraID}} {
		_, err = s.Apply(context.Background(), applySession(), retryBody(version, bad), idx)
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed || p.Field != "retryObjects" {
			t.Fatalf("пара %+v: %+v", bad, p)
		}
	}
	f.caller = map[string]ngp.GlobalPermissions{roleID: {}}
	_, err = s.Apply(context.Background(), applySession(), retryBody(version, pair), idx)
	assertProblem(t, err, http.StatusForbidden, problem.CodePermissionDenied)
	f.caller = map[string]ngp.GlobalPermissions{roleID: {FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup}}}
	if _, err = s.Apply(context.Background(), applySession(), retryBody(version, pair), idx); err != nil {
		t.Fatalf("повтор управляющим: %v", err)
	}
}
