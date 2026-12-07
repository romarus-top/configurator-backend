package access_test

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func TestApplyPasswordOnlyChangeWritesPassword(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	req := applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) {
		doc["name"] = "Ольга"
		doc["createdDate"] = ""
		doc["email"] = "olga@example.test"
		doc["password"] = "Zyxwvu98"
	}))
	result, err := s.Apply(context.Background(), applySession(), req, idx)
	if err != nil || !result.Applied {
		t.Fatalf("apply = %+v, %v", result, err)
	}
	if !slices.Contains(applyCalls(f), "passwords") {
		t.Fatalf("пароль не записан: %v", applyCalls(f))
	}
}

func TestApplyManagerCannotChangeAdminPassword(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.caller = map[string]ngp.GlobalPermissions{roleID: {
		UserRightsSetupAccess: ngp.UserRightsAll, FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup},
	}}
	req := applyBody(version, changedUser(t, userID, "root", func(doc map[string]any) {
		doc["name"] = "Администратор"
		doc["roleIds"] = []string{adminID}
		doc["email"] = "root@example.test"
		doc["password"] = "Abcdef12"
	}))
	_, err := s.Apply(context.Background(), ngp.Session{UserID: otherID, Login: "olga"}, req, idx)
	assertProblem(t, err, http.StatusForbidden, problem.CodePermissionDenied)
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("пароль администратора записан: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}
