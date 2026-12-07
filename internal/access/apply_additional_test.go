package access_test

import (
	"context"
	"net/http"
	"testing"

	"configurator-backend/internal/access"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func TestApplyManagerCannotGrantAboveOwn(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.caller = map[string]ngp.GlobalPermissions{roleID: {
		UserRightsSetupAccess: ngp.UserRightsAll, FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup, ngp.FeatureWebUILogin}, MapsAccess: ngp.MapView,
	}}
	permissions := f.global[roleID]
	permissions.FeatureAccess = []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup, ngp.FeatureWebUILogin}
	permissions.UserRightsSetupAccess = ngp.UserRightsAll
	f.global[roleID] = permissions
	adminPermissions := f.global[access.BuiltinAdminRoleID]
	adminPermissions.FeatureAccess = []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup, ngp.FeatureWebUILogin}
	f.global[access.BuiltinAdminRoleID] = adminPermissions
	snapshot, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	version = snapshot.Version
	f.resetWrites()
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) {
		doc["global"].(map[string]any)["map"] = "FULL"
		doc["global"].(map[string]any)["feat"] = []string{"WEB_UI_LOGIN", "USERS_RIGHTS_SETUP"}
		doc["global"].(map[string]any)["ur"] = "ALL"
	}))
	_, err = s.Apply(context.Background(), ngp.Session{UserID: otherID, Login: "olga"}, req, idx)
	assertProblem(t, err, http.StatusForbidden, problem.CodePermissionDenied)
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("повышение выше своих записано: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyRejectsUnmappedFeature(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) {
		doc["global"].(map[string]any)["feat"] = []string{"COMMENT"}
	}))
	_, err := s.Apply(context.Background(), applySession(), req, idx)
	p := problemOf(t, err)
	if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != "global.feat" {
		t.Fatalf("COMMENT без отображения NGP: %+v", p)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("неотображённая функция записана: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}
