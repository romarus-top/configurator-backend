package main

import (
	"reflect"
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func TestP32PhaseList(t *testing.T) {
	wantDefault := []string{"snap", "rev", "race", "pwdfail", "encpwd", "lastadmin", "lock", "inherit", "clean"}
	if got := p32PhaseList(""); !reflect.DeepEqual(got, wantDefault) {
		t.Fatalf("фазы по умолчанию %v, ждали %v", got, wantDefault)
	}
	wantExplicit := []string{"rev", "inherit", "fanout", "bulk", "clean"}
	if got := p32PhaseList("bulk,clean,rev,unknown,fanout,inherit"); !reflect.DeepEqual(got, wantExplicit) {
		t.Fatalf("явные фазы %v, ждали %v", got, wantExplicit)
	}
	if got := p32PhaseList("snap"); !reflect.DeepEqual(got, []string{"snap", "clean"}) {
		t.Fatalf("clean должна идти последней всегда: %v", got)
	}
}

func TestP32ProbeNames(t *testing.T) {
	for _, name := range []string{"probe-rev-1", "probe-bu-001", "probe-grp-1"} {
		if !p32ProbeName(name) {
			t.Errorf("пробное имя не выбрано для очистки: %s", name)
		}
	}
	for _, name := range []string{"root", "u1", "probe", "x-probe-1", "Administrator"} {
		if p32ProbeName(name) {
			t.Errorf("чужое имя выбрано для очистки: %s", name)
		}
	}
}

func TestP32BulkRequest(t *testing.T) {
	r := p32BulkRequest("010203")
	if len(r.GetAddedRoles()) != 9 || len(r.GetAddedUsers()) != 387 || len(r.GetAddedUsersAssignments()) != 387 {
		t.Fatalf("размер пакета: ролей=%d пользователей=%d назначений=%d", len(r.GetAddedRoles()), len(r.GetAddedUsers()), len(r.GetAddedUsersAssignments()))
	}
	if len(r.GetModifiedUserPasswords()) != 0 {
		t.Fatal("пакет bulk не должен содержать пароли")
	}
	for _, u := range r.GetAddedUsers() {
		if !p32ProbeName(u.GetLogin()) || !u.GetEnabled() {
			t.Fatalf("неожиданный пробный пользователь: login=%q enabled=%v", u.GetLogin(), u.GetEnabled())
		}
	}
}

func TestP32RedactedFieldNames(t *testing.T) {
	u := &securitypb.User{Index: "id", Login: "probe-u1", Enabled: true}
	got := p32FieldNames(u)
	want := []string{"enabled", "index", "login"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("поля %v, ждали %v", got, want)
	}
}
