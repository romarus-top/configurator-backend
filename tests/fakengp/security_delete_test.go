package fakengp_test

import (
	"testing"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
)

func TestChangeConfigRemovesUsersAndRolesFromLists(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	const roleID = "ffffffff-ffff-4fff-8fff-fffffffffff1"
	const userID = "ffffffff-ffff-4fff-8fff-fffffffffff2"
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{
		AddedRoles:            []*securitypb.Role{{Index: roleID, Name: "delete-me"}},
		AddedUsers:            []*securitypb.User{{Index: userID, Login: "delete.me", Enabled: true}},
		AddedUsersAssignments: []*securitypb.UserAssignment{{UserId: userID, RoleId: roleID}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{RemovedUsers: []string{userID}, RemovedRoles: []string{roleID}})
	if err != nil {
		t.Fatal(err)
	}
	roles, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles.GetRoles() {
		if role.GetIndex() == roleID {
			t.Fatalf("удалённая роль осталась в списке: %v", role)
		}
	}
	users, err := client.ListUsers(withToken(token), &securitypb.ListUsersRequest{PageSize: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range users.GetUsers() {
		if user.GetIndex() == userID {
			t.Fatalf("удалённый пользователь остался в списке: %v", user)
		}
	}
}
