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

// Т10 смены пина 0.90.0 (РВ-7): Role.scheduleId без accessRoleSchedule — 422 NOT_SUPPORTED, field
// scheduleId (../consolem/api/openapi.json:3996-4023, ../consolem/tests/api-access.js:446-461);
// null и отсутствие поля проходят. Прежде json.Unmarshal терял поле, и правка давала 200.
func TestApplyRejectsRoleScheduleID(t *testing.T) {
	for name, changes := range map[string]func(t *testing.T) []access.Change{
		"правка": func(t *testing.T) []access.Change {
			return []access.Change{changedRole(t, roleID, func(doc map[string]any) { doc["scheduleId"] = "9fff0009-0000-4000-8000-000000000009" })}
		},
		"delete+set": func(t *testing.T) []access.Change {
			set := changedRole(t, roleID, func(doc map[string]any) { doc["scheduleId"] = "9fff0009-0000-4000-8000-000000000009" })
			return []access.Change{{Kind: "role", ID: roleID, Op: "delete"}, set}
		},
		"создание": func(t *testing.T) []access.Change {
			doc := roleDocument("80000077-0000-4000-8000-000000000077", "С расписанием")
			doc["scheduleId"] = "9fff0009-0000-4000-8000-000000000009"
			return []access.Change{setChange("role", "80000077-0000-4000-8000-000000000077", doc)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, s, version, idx := applyFixture(t)
			_, err := s.Apply(context.Background(), applySession(), applyBody(version, changes(t)...), idx)
			p := problemOf(t, err)
			if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != "scheduleId" {
				t.Fatalf("scheduleId без accessRoleSchedule: %+v", p)
			}
			if len(applyCalls(f)) != 0 || f.commits != 0 {
				t.Fatalf("роль с scheduleId записана: calls=%v commits=%d", applyCalls(f), f.commits)
			}
		})
	}
	f, s, version, idx := applyFixture(t)
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) { doc["scheduleId"] = nil; doc["comment"] = "без расписания" }))
	if _, err := s.Apply(context.Background(), applySession(), req, idx); err != nil {
		t.Fatalf("scheduleId: null: %v", err)
	}
	_ = f
}
