package ngp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

// ПС-1 приёмки 3.2 и решение П-32-9: при INTERNAL от ChangeConfig безопасности бакенд проверяет исход,
// толкает пакет прав записью права служебной роли и повторяет запись один раз
// (docs/dev-notes/приёмка-3.2-находки.md, «ПС-1»; docs/dev-notes/ngp-ответы-3.2.md, раздел 17).

func securityControl(t *testing.T, server *fakengp.Server, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/security", strings.NewReader(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("/control/security %s: %d %s", body, rec.Code, rec.Body)
	}
}

func securityState(t *testing.T, server *fakengp.Server) (roles int, stuck bool) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/security", nil))
	var body struct {
		Roles int  `json:"roles"`
		Stuck bool `json:"stuck"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("/control/security: %v %s", err, rec.Body)
	}
	return body.Roles, body.Stuck
}

func roleByID(t *testing.T, roles []ngp.Role, id string) ngp.Role {
	t.Helper()
	for _, role := range roles {
		if role.ID == id {
			return role
		}
	}
	t.Fatalf("роль %s не найдена", id)
	return ngp.Role{}
}

const operatorRoleID = "80000002-0000-4000-8000-000000000000"

func TestServiceRoleEnsuredAndHidden(t *testing.T) {
	conn, server, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	before, _ := securityState(t, server)
	for i := 0; i < 2; i++ {
		if err := conn.EnsureServiceRole(ctx); err != nil {
			t.Fatalf("EnsureServiceRole, вызов %d: %v", i+1, err)
		}
	}
	if after, _ := securityState(t, server); after != before+1 {
		t.Fatalf("ролей в NGP: %d, ожидали %d — служебная роль одна", after, before+1)
	}
	roles, err := conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		if role.ID == ngp.ServiceRoleID {
			t.Fatal("служебная роль видна в Roles")
		}
	}
	if len(roles) != before {
		t.Fatalf("Roles = %d, ожидали %d", len(roles), before)
	}
}

func TestChangeSecurityConfigNudgesStuckSecurityManager(t *testing.T) {
	conn, server, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	if err := conn.EnsureServiceRole(ctx); err != nil {
		t.Fatal(err)
	}
	roles, err := conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	role := roleByID(t, roles, operatorRoleID)
	role.Comment = "после застревания"
	securityControl(t, server, `{"stuck":true}`)
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{ModifiedRoles: []ngp.Role{role}}); err != nil {
		t.Fatalf("ChangeSecurityConfig при застревании: %v", err)
	}
	if _, stuck := securityState(t, server); stuck {
		t.Fatal("застревание не снято")
	}
	roles, err = conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := roleByID(t, roles, operatorRoleID).Comment; got != "после застревания" {
		t.Fatalf("comment = %q", got)
	}
	// Второй толчок тоже даёт коммит: право служебной роли меняется каждый раз.
	securityControl(t, server, `{"stuck":true}`)
	if err := conn.SetPasswords(ctx, nil); err != nil {
		t.Fatalf("SetPasswords при застревании: %v", err)
	}
	if _, stuck := securityState(t, server); stuck {
		t.Fatal("второе застревание не снято")
	}
}

func TestChangeSecurityConfigAppliedDespiteInternal(t *testing.T) {
	conn, server, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	if err := conn.EnsureServiceRole(ctx); err != nil {
		t.Fatal(err)
	}
	const roleID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaac1"
	securityControl(t, server, `{"applyThenFailNext":true}`)
	before := server.Calls()[securitypb.SecurityService_SetGlobalPermissions_FullMethodName]
	err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{AddedRoles: []ngp.Role{{ID: roleID, Name: "применилась"}}})
	if err != nil {
		t.Fatalf("запись применилась, а ответ — ошибка: %v", err)
	}
	if got := server.Calls()[securitypb.SecurityService_SetGlobalPermissions_FullMethodName] - before; got != 0 {
		t.Fatalf("толчков: %d, ожидали 0 — запись уже применилась", got)
	}
	roles, err := conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	roleByID(t, roles, roleID)
}

func TestChangeSecurityConfigStuckWithoutServiceRole(t *testing.T) {
	conn, server, ctx, _ := startSecurityAdapterFake(t, fakengp.Options{})
	roles, err := conn.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	role := roleByID(t, roles, operatorRoleID)
	role.Comment = "без служебной роли"
	securityControl(t, server, `{"stuck":true}`)
	if err := conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{ModifiedRoles: []ngp.Role{role}}); err == nil {
		t.Fatal("без служебной роли застревание снять нечем, а ответ — успех")
	}
}
