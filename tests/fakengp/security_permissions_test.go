package fakengp_test

import (
	"fmt"
	"net/http"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
)

func newSecurityRole(t *testing.T, client securitypb.SecurityServiceClient, token, id, name string) {
	t.Helper()
	_, err := client.ChangeConfig(withToken(token), &securitypb.ChangeConfigRequest{AddedRoles: []*securitypb.Role{{Index: id, Name: name}}})
	if err != nil {
		t.Fatal(err)
	}
}

func camerasOnDifferentNodes(t *testing.T) (*fakengp.Camera, *fakengp.Camera) {
	t.Helper()
	store := loadOneDomain(t, nil)
	first := &store.Cameras[0]
	for i := range store.Cameras {
		if store.Cameras[i].NodeUID != first.NodeUID {
			return first, &store.Cameras[i]
		}
	}
	t.Fatal("в наборе нет камер двух узлов")
	return nil, nil
}

func TestSetObjectPermissionsNodeDownFailed(t *testing.T) {
	_, server, client, token := securityEnv(t, fakengp.Options{})
	online, offline := camerasOnDifferentNodes(t)
	const roleID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1"
	newSecurityRole(t, client, token, roleID, "node-down")
	rec := postControlPath(t, server.ControlHandler(), "/control/node-offline", fmt.Sprintf(`{"node":%q,"offline":true}`, offline.NodeUID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
	}
	resp, err := client.SetObjectPermissions(withToken(token), &securitypb.SetObjectPermissionsRequest{
		RoleToPermissions: map[string]*securitypb.ObjectsPermissions{roleID: {CameraAccess: map[string]securitypb.ECameraAccess{
			online.VideoAP:  securitypb.ECameraAccess_CAMERA_ACCESS_FULL,
			offline.VideoAP: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetFailed()) != 1 || resp.GetFailed()[0] != offline.VideoAP {
		t.Fatalf("failed = %v, ожидалась %s", resp.GetFailed(), offline.VideoAP)
	}
	read, err := client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{RoleId: roleID, CameraIds: []string{online.VideoAP, offline.VideoAP}})
	if err != nil {
		t.Fatal(err)
	}
	if read.GetPermissions().GetCameraAccess()[online.VideoAP] != securitypb.ECameraAccess_CAMERA_ACCESS_FULL {
		t.Fatalf("доступный узел не записан: %v", read.GetPermissions())
	}
	if len(read.GetUnreachableObjects()) != 1 || read.GetUnreachableObjects()[0] != offline.VideoAP {
		t.Fatalf("unreachable = %v", read.GetUnreachableObjects())
	}
	rec = postControlPath(t, server.ControlHandler(), "/control/node-offline", fmt.Sprintf(`{"node":%q,"offline":false}`, offline.NodeUID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("возврат узла: %d %s", rec.Code, rec.Body)
	}
	read, err = client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{RoleId: roleID, CameraIds: []string{offline.VideoAP}})
	if err != nil {
		t.Fatal(err)
	}
	if got := read.GetPermissions().GetCameraAccess()[offline.VideoAP]; got != securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
		t.Fatalf("NGP не должен повторять запись после возврата узла: %v", got)
	}
}

func TestSetGroupsPermissionsNotFound(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	const roleID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	newSecurityRole(t, client, token, roleID, "groups-not-found")
	store := loadOneDomain(t, nil)
	groupID := store.Folders[0].UID
	resp, err := client.SetGroupsPermissions(withToken(token), &securitypb.SetGroupsPermissionsRequest{Permissions: []*securitypb.RoleBasedGroupsPermissions{{
		RoleId: roleID,
		GroupsPermissions: map[string]*securitypb.GroupPermissions{
			groupID:                                {CameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_FULL},
			"ffffffff-ffff-4fff-8fff-ffffffffffff": {CameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING},
		},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetNotFoundGroups()) != 1 || resp.GetNotFoundGroups()[0] != "ffffffff-ffff-4fff-8fff-ffffffffffff" {
		t.Fatalf("not_found_groups = %v", resp.GetNotFoundGroups())
	}
	read, err := client.ListGroupsPermissions(withToken(token), &securitypb.ListGroupsPermissionsRequest{RoleIds: []string{roleID}, GroupIds: []string{groupID}})
	if err != nil {
		t.Fatal(err)
	}
	if got := read.GetPermissions()[0].GetGroupsPermissions()[groupID].GetCameraAccess(); got != securitypb.ECameraAccess_CAMERA_ACCESS_FULL {
		t.Fatalf("существующая группа не записана: %v", got)
	}
}

func TestSetPermissionsUnspecifiedSemantics(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	const roleID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb3"
	newSecurityRole(t, client, token, roleID, "unspecified")
	camera := loadOneDomain(t, nil).Cameras[0]
	_, err := client.SetGlobalPermissions(withToken(token), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{
		roleID: {FeatureAccess: []securitypb.EFeatureAccess{securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP}, DefaultCameraAccess: securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SetObjectPermissions(withToken(token), &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
		roleID: {CameraAccess: map[string]securitypb.ECameraAccess{camera.VideoAP: securitypb.ECameraAccess_CAMERA_ACCESS_FULL}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SetMacrosPermissions(withToken(token), &securitypb.SetMacrosPermissionsRequest{RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{"macro-1": securitypb.EMacrosAccess_MACROS_ACCESS_FULL}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SetGlobalPermissions(withToken(token), &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{roleID: {FeatureAccess: nil}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SetObjectPermissions(withToken(token), &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{
		roleID: {CameraAccess: map[string]securitypb.ECameraAccess{camera.VideoAP: securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SetMacrosPermissions(withToken(token), &securitypb.SetMacrosPermissionsRequest{RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{"macro-1": securitypb.EMacrosAccess_MACROS_ACCESS_UNSPECIFIED}})
	if err != nil {
		t.Fatal(err)
	}
	global, err := client.ListGlobalPermissions(withToken(token), &securitypb.ListGlobalPermissionsRequest{RoleIds: []string{roleID}})
	if err != nil {
		t.Fatal(err)
	}
	if got := global.GetPermissions()[roleID]; len(got.GetFeatureAccess()) != 1 || got.GetFeatureAccess()[0] != securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP || got.GetDefaultCameraAccess() != securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
		t.Fatalf("UNSPECIFIED/пустой feature_access изменил глобальные поля: %v", got)
	}
	object, err := client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{RoleId: roleID, CameraIds: []string{camera.VideoAP}})
	if err != nil {
		t.Fatal(err)
	}
	if got := object.GetPermissions().GetCameraAccess()[camera.VideoAP]; got != securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
		t.Fatalf("объектная точка не удалена: %v", got)
	}
	macros, err := client.ListMacrosPermissionsPaged(withToken(token), &securitypb.ListMacrosPermissionsPagedRequest{RoleId: roleID})
	if err != nil {
		t.Fatal(err)
	}
	if len(macros.GetMacrosAccess()) != 0 {
		t.Fatalf("макросная точка не удалена: %v", macros.GetMacrosAccess())
	}
}

// ПС-3: NGP разбирает id объекта как CObjectName; «hosts/<узел>» без объекта — Internal
// «Can not parse name» (../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:553).
// Видеостена узла — hosts/<узел>/VideowallCoordinator.0/Coordinator (../ngp.axxon/BL/NativeBL/VideowallService.cpp:27-30).
func TestObjectPermissionsVideowallNeedsCoordinatorName(t *testing.T) {
	_, _, client, token := securityEnv(t, fakengp.Options{})
	camera, _ := camerasOnDifferentNodes(t)
	const roleID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb2"
	newSecurityRole(t, client, token, roleID, "videowall")
	node := "hosts/" + camera.NodeUID
	if _, err := client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{RoleId: roleID, VideowallIds: []string{node}}); status.Code(err) != codes.Internal {
		t.Fatalf("чтение по id сервера: %v, ожидался Internal", err)
	}
	if _, err := client.SetObjectPermissions(withToken(token), &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{roleID: {
		VideowallAccess: map[string]securitypb.EVideowallAccess{node: securitypb.EVideowallAccess_VIDEOWALL_ACCESS_FULL},
	}}}); status.Code(err) != codes.Internal {
		t.Fatalf("запись по id сервера: %v, ожидался Internal", err)
	}
	coordinator := node + "/VideowallCoordinator.0/Coordinator"
	if _, err := client.SetObjectPermissions(withToken(token), &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{roleID: {
		VideowallAccess: map[string]securitypb.EVideowallAccess{coordinator: securitypb.EVideowallAccess_VIDEOWALL_ACCESS_FULL},
	}}}); err != nil {
		t.Fatal(err)
	}
	read, err := client.ListObjectPermissions(withToken(token), &securitypb.ListObjectPermissionsRequest{RoleId: roleID, VideowallIds: []string{coordinator}})
	if err != nil {
		t.Fatal(err)
	}
	if read.GetPermissions().GetVideowallAccess()[coordinator] != securitypb.EVideowallAccess_VIDEOWALL_ACCESS_FULL {
		t.Fatalf("право координатора не прочитано: %v", read.GetPermissions())
	}
}
