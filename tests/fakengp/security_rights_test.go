package fakengp_test

import (
	"io"
	"strconv"
	"testing"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"google.golang.org/protobuf/types/known/emptypb"
)

func limitedSecurityUser(t *testing.T, e *env, client securitypb.SecurityServiceClient, adminToken, roleID, login string) string {
	t.Helper()
	userID := "dddddddd-dddd-4ddd-8ddd-dddddddddd01"
	newSecurityRole(t, client, adminToken, roleID, login+"-role")
	_, err := client.ChangeConfig(withToken(adminToken), &securitypb.ChangeConfigRequest{
		AddedUsers:            []*securitypb.User{{Index: userID, Login: login, Name: login, Enabled: true}},
		AddedUsersAssignments: []*securitypb.UserAssignment{{UserId: userID, RoleId: roleID}},
		ModifiedUserPasswords: []*securitypb.UserPasswordAssignment{{UserIndex: userID, Password: "Limited-pass-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	loginResp, err := e.auth.AuthenticateEx2(t.Context(), &authpb.AuthenticateRequest{UserName: login, Password: "Limited-pass-1"})
	if err != nil {
		t.Fatal(err)
	}
	if loginResp.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK {
		t.Fatalf("вход ограниченного пользователя: %v", loginResp.GetErrorCode())
	}
	return loginResp.GetTokenValue()
}

func grantDevices(t *testing.T, client securitypb.SecurityServiceClient, token, roleID string) {
	t.Helper()
	_, err := client.SetGlobalPermissions(withToken(token), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		roleID: {FeatureAccess: []securitypb.EFeatureAccess{securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP}, DefaultCameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_FORBID},
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func grantFolder(t *testing.T, client securitypb.SecurityServiceClient, token, roleID, groupID string, access securitypb.ECameraAccess) {
	t.Helper()
	_, err := client.SetGroupsPermissions(withToken(token), &securitypb.SetGroupsPermissionsRequest{Permissions: []*securitypb.RoleBasedGroupsPermissions{{
		RoleId: roleID, GroupsPermissions: map[string]*securitypb.GroupPermissions{groupID: {CameraAccess: access}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
}

func joinFolder(t *testing.T, e *env, token, groupID, videoAP string) {
	t.Helper()
	_, err := groupspb.NewGroupManagerClient(e.conn).SetObjectsMembership(withToken(token), &groupspb.SetObjectsMembershipRequest{
		AddedObjects: []*groupspb.Membership{{GroupId: groupID, Object: videoAP}},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func cameraAccess(t *testing.T, e *env, token, videoAP string) securitypb.ECameraAccess {
	t.Helper()
	stream, err := domainpb.NewDomainServiceClient(e.conn).BatchGetCameras(withToken(token), &domainpb.BatchGetCamerasRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: videoAP}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, camera := range resp.GetItems() {
			if camera.GetAccessPoint() == videoAP {
				return camera.GetCameraAccess()
			}
		}
	}
	return securitypb.ECameraAccess_CAMERA_ACCESS_FORBID
}

func TestCameraAccessInheritedFromFolder(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd101"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "folder.user")
	grantDevices(t, client, adminToken, roleID)
	store := loadOneDomain(t, nil)
	camera := store.Cameras[0]
	groupID := store.Folders[0].UID
	grantFolder(t, client, adminToken, roleID, groupID, securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
	joinFolder(t, e, adminToken, groupID, camera.VideoAP)
	if got := cameraAccess(t, e, token, camera.VideoAP); got != securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
		t.Fatalf("доступ через папку = %v", got)
	}
	resp := streamFakeUnits(t, e, token, camera.DeviceUID+"/VideoChannel."+strconv.Itoa(camera.ChannelNumber))
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("ListUnitsStream не видит камеру с доступом папки: %v", resp)
	}
}

func TestCameraOwnACLOverridesFolder(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd102"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "own.user")
	grantDevices(t, client, adminToken, roleID)
	store := loadOneDomain(t, nil)
	camera := store.Cameras[0]
	groupID := store.Folders[0].UID
	grantFolder(t, client, adminToken, roleID, groupID, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	joinFolder(t, e, adminToken, groupID, camera.VideoAP)
	_, err := client.SetObjectPermissions(withToken(adminToken), &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
		roleID: {CameraAccess: map[string]securitypb.ECameraAccess{camera.VideoAP: securitypb.ECameraAccess_CAMERA_ACCESS_FORBID}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := cameraAccess(t, e, token, camera.VideoAP); got != securitypb.ECameraAccess_CAMERA_ACCESS_FORBID {
		t.Fatalf("собственная ACL не переопределила папку: %v", got)
	}
	resp := streamFakeUnits(t, e, token, camera.DeviceUID+"/VideoChannel."+strconv.Itoa(camera.ChannelNumber))
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:601-621 — прямое чтение сохраняет
	// stripped=false. Для запрещённого канала makeUnitOpaque очищает поля рекурсивно.
	if len(resp.GetUnits()) != 1 {
		t.Fatalf("ListUnitsStream не вернул запрещённую камеру: %v", resp)
	}
	unit := resp.GetUnits()[0]
	if unit.GetStripped() || len(unit.GetUnits()) == 0 {
		t.Fatalf("ListUnitsStream изменил stripped или удалил детей: %v", unit)
	}
	assertOpaqueDescriptor(t, unit)
}

func TestFolderParentChain(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd103"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "parent.user")
	grantDevices(t, client, adminToken, roleID)
	const parentID = "dddddddd-dddd-4ddd-8ddd-ddddddddd104"
	const childID = "dddddddd-dddd-4ddd-8ddd-ddddddddd105"
	groups := groupspb.NewGroupManagerClient(e.conn)
	_, err := groups.ChangeGroups(withToken(adminToken), &groupspb.ChangeGroupsRequest{AddedGroups: []*groupspb.Group{
		{GroupId: parentID, Name: "parent"},
		{GroupId: childID, Parent: parentID, Name: "child"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	grantFolder(t, client, adminToken, roleID, parentID, securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
	camera := loadOneDomain(t, nil).Cameras[0]
	joinFolder(t, e, adminToken, childID, camera.VideoAP)
	if got := cameraAccess(t, e, token, camera.VideoAP); got != securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
		t.Fatalf("доступ через родительскую папку = %v", got)
	}
}

func TestUnrestrictedRoleFullAccess(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd106"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "unrestricted.user")
	_, err := client.SetGlobalPermissions(withToken(adminToken), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		roleID: {UnrestrictedAccess: securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES, DefaultCameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_FORBID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	camera := loadOneDomain(t, nil).Cameras[0]
	if got := cameraAccess(t, e, token, camera.VideoAP); got != securitypb.ECameraAccess_CAMERA_ACCESS_FULL {
		t.Fatalf("unrestricted_access = %v", got)
	}
	if _, err := client.ListRoles(withToken(token), &securitypb.ListRolesRequest{}); err != nil {
		t.Fatalf("unrestricted роль не дала права чтения ролей: %v", err)
	}
}

func TestRenewDeletedUserRefused(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd107"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "deleted.user")
	const userID = "dddddddd-dddd-4ddd-8ddd-dddddddddd01"
	_, err := client.ChangeConfig(withToken(adminToken), &securitypb.ChangeConfigRequest{RemovedUsers: []string{userID}})
	if err != nil {
		t.Fatal(err)
	}
	global, err := client.ListUserGlobalPermissions(withToken(token), &emptypb.Empty{})
	if err != nil || global.GetPermissions()[roleID] == nil {
		t.Fatalf("старый JWT потерял роли сразу после удаления: %v, err=%v", global.GetPermissions(), err)
	}
	renew, err := e.auth.RenewSession2(withToken(token), &authpb.RenewSessionRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if renew.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_GENERAL_ERROR {
		t.Fatalf("продление удалённого пользователя = %v", renew.GetErrorCode())
	}
}

func TestCameraChangeRequiresFullAccess(t *testing.T) {
	e, _, client, adminToken := securityEnv(t, fakengp.Options{})
	const roleID = "dddddddd-dddd-4ddd-8ddd-ddddddddd108"
	token := limitedSecurityUser(t, e, client, adminToken, roleID, "change.user")
	grantDevices(t, client, adminToken, roleID)
	camera := loadOneDomain(t, nil).Cameras[0]
	resp, err := e.cfg.ChangeConfig(withToken(token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
		Uid: camera.DeviceUID + "/VideoChannel." + strconv.Itoa(camera.ChannelNumber), Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Запрещённая правка")},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 {
		t.Fatalf("правка без CAMERA_ACCESS_FULL не отклонена: %v", resp)
	}
}
