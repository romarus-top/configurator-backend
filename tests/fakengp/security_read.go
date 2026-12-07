package fakengp

import (
	"context"
	"sort"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3981-3988 — чтение начинает со значений по умолчанию.
func defaultGlobalPermissions() *securitypb.GlobalPermissions {
	return &securitypb.GlobalPermissions{
		UnrestrictedAccess:      securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO,
		MapsAccess:              securitypb.EMapAccess_MAP_ACCESS_FORBID,
		AlertAccess:             securitypb.EAlertAccess_ALERT_ACCESS_FORBID,
		BookmarkAccess:          securitypb.EBookmarkAccess_BOOKMARK_ACCESS_NO,
		UserRightsSetupAccess:   securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_NO,
		DefaultCameraAccess:     securitypb.ECameraAccess_CAMERA_ACCESS_FORBID,
		DefaultMicrophoneAccess: securitypb.EMicrophoneAccess_MICROPHONE_ACCESS_FORBID,
		DefaultArchiveAccess:    securitypb.EArchiveAccess_ARCHIVE_ACCESS_FORBID,
		DefaultAcfaAccess:       securitypb.EAcfaAccess_ACFA_ACCESS_FORBID,
		DefaultVideowallAccess:  securitypb.EVideowallAccess_VIDEOWALL_ACCESS_FORBID,
		DefaultPluginAccess:     securitypb.EPluginAccess_PLUGIN_ACCESS_FORBID,
		DefaultMacrosAccess:     securitypb.EMacrosAccess_MACROS_ACCESS_FORBID,
	}
}

func effectiveGlobal(role *Role) *securitypb.GlobalPermissions {
	if role == nil || role.Global == nil {
		return defaultGlobalPermissions()
	}
	return cloneProto(role.Global)
}

func removeFeature(permissions *securitypb.GlobalPermissions, feature securitypb.EFeatureAccess, remove bool) {
	if !remove {
		return
	}
	kept := permissions.FeatureAccess[:0]
	for _, current := range permissions.FeatureAccess {
		if current != feature {
			kept = append(kept, current)
		}
	}
	permissions.FeatureAccess = kept
}

func (ss securityServer) ListGlobalPermissions(ctx context.Context, req *securitypb.ListGlobalPermissionsRequest) (*securitypb.ListGlobalPermissionsResponse, error) {
	resp := &securitypb.ListGlobalPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "list-global", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	resp.Permissions = map[string]*securitypb.GlobalPermissions{}
	for _, id := range req.GetRoleIds() {
		resp.Permissions[id] = effectiveGlobal(ss.s.security.Roles[id])
	}
	return resp, nil
}

func (ss securityServer) ListGroupsPermissions(ctx context.Context, req *securitypb.ListGroupsPermissionsRequest) (*securitypb.ListGroupsPermissionsResponse, error) {
	resp := &securitypb.ListGroupsPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "list-groups", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	groups, _ := ss.s.groupsLocked()
	for _, roleID := range req.GetRoleIds() {
		role := ss.s.security.Roles[roleID]
		if role == nil {
			continue
		}
		permissions := &securitypb.RoleBasedGroupsPermissions{RoleId: roleID, GroupsPermissions: map[string]*securitypb.GroupPermissions{}}
		ids := req.GetGroupIds()
		if len(ids) == 0 {
			ids = make([]string, 0, len(role.Folders))
			for id := range role.Folders {
				ids = append(ids, id)
			}
			sort.Strings(ids)
		}
		for _, id := range ids {
			if groups[id] == nil {
				resp.NotFoundGroups = append(resp.NotFoundGroups, id)
				continue
			}
			if access := role.Folders[id]; access != nil {
				permissions.GroupsPermissions[id] = cloneProto(access)
			}
		}
		resp.Permissions = append(resp.Permissions, permissions)
	}
	sort.Strings(resp.NotFoundGroups)
	return resp, nil
}

func (s *Server) objectNodeLocked(id string) string {
	if s.store == nil {
		return s.currentNodeLocked()
	}
	for _, camera := range s.store.Cameras {
		if camera.VideoAP == id || camera.DeviceUID == id || videoChannelUID(camera) == id {
			return camera.NodeUID
		}
	}
	for _, storage := range s.store.Storages {
		if storage.UID == id {
			return storage.NodeUID
		}
	}
	for _, embedded := range s.store.EmbeddedStorages {
		if embedded.UID == id || embedded.AccessPoint == id {
			return embedded.NodeUID
		}
	}
	return nodeForFixtureObject(s.store, id)
}

func objectIDs(req *securitypb.ListObjectPermissionsRequest) []string {
	var ids []string
	ids = append(ids, req.GetCameraIds()...)
	ids = append(ids, req.GetMicrophoneIds()...)
	ids = append(ids, req.GetTelemetryIds()...)
	ids = append(ids, req.GetArchiveIds()...)
	ids = append(ids, req.GetAcfaIds()...)
	ids = append(ids, req.GetVideowallIds()...)
	ids = append(ids, req.GetPluginIds()...)
	return ids
}

func (ss securityServer) ListObjectPermissions(ctx context.Context, req *securitypb.ListObjectPermissionsRequest) (*securitypb.ListObjectPermissionsResponse, error) {
	resp := &securitypb.ListObjectPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "list-object", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY); err != nil {
		return nil, err
	}
	if err := checkObjectNames(req.GetVideowallIds()); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	role := ss.s.security.Roles[req.GetRoleId()]
	resp.Permissions = &securitypb.ObjectsPermissions{}
	for _, id := range objectIDs(req) {
		if ss.s.nodeUnavailable(ss.s.objectNodeLocked(id)) {
			// Стенд: docs/dev-notes/стенд-3.2-пробы.md:11 — недоступный узел отдаёт свои точки в unreachable.
			resp.UnreachableObjects = append(resp.UnreachableObjects, id)
		}
	}
	if len(req.GetCameraIds()) > 0 {
		resp.Permissions.CameraAccess = map[string]securitypb.ECameraAccess{}
		for _, id := range req.GetCameraIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.CameraAccess[id] = role.Objects[id].GetCameraAccess()[id]
			}
		}
	}
	if len(req.GetMicrophoneIds()) > 0 {
		resp.Permissions.MicrophoneAccess = map[string]securitypb.EMicrophoneAccess{}
		for _, id := range req.GetMicrophoneIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.MicrophoneAccess[id] = role.Objects[id].GetMicrophoneAccess()[id]
			}
		}
	}
	if len(req.GetTelemetryIds()) > 0 {
		resp.Permissions.TelemetryPriority = map[string]securitypb.ETelemetryPriority{}
		for _, id := range req.GetTelemetryIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.TelemetryPriority[id] = role.Objects[id].GetTelemetryPriority()[id]
			}
		}
	}
	if len(req.GetArchiveIds()) > 0 {
		resp.Permissions.ArchiveAccess = map[string]securitypb.EArchiveAccess{}
		for _, id := range req.GetArchiveIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.ArchiveAccess[id] = role.Objects[id].GetArchiveAccess()[id]
			}
		}
	}
	if len(req.GetAcfaIds()) > 0 {
		resp.Permissions.AcfaAccess = map[string]securitypb.EAcfaAccess{}
		for _, id := range req.GetAcfaIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.AcfaAccess[id] = role.Objects[id].GetAcfaAccess()[id]
			}
		}
	}
	if len(req.GetVideowallIds()) > 0 {
		resp.Permissions.VideowallAccess = map[string]securitypb.EVideowallAccess{}
		for _, id := range req.GetVideowallIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.VideowallAccess[id] = role.Objects[id].GetVideowallAccess()[id]
			}
		}
	}
	if len(req.GetPluginIds()) > 0 {
		resp.Permissions.PluginAccess = map[string]securitypb.EPluginAccess{}
		for _, id := range req.GetPluginIds() {
			if role != nil && role.Objects[id] != nil {
				resp.Permissions.PluginAccess[id] = role.Objects[id].GetPluginAccess()[id]
			}
		}
	}
	return resp, nil
}

func (ss securityServer) ListMacrosPermissionsPaged(ctx context.Context, req *securitypb.ListMacrosPermissionsPagedRequest) (*securitypb.ListMacrosPermissionsPagedResponse, error) {
	resp := &securitypb.ListMacrosPermissionsPagedResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "list-macros", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	defer ss.s.mu.Unlock()
	role := ss.s.security.Roles[req.GetRoleId()]
	var ids []string
	if role != nil {
		for id := range role.Macros {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	start, end, next, err := pageBounds(req.GetPageSize(), req.GetPageToken(), len(ids))
	if err != nil {
		return nil, err
	}
	resp.NextPageToken = next
	for _, id := range ids[start:end] {
		resp.MacrosAccess = append(resp.MacrosAccess, &securitypb.MacrosAccessData{Id: id, Access: role.Macros[id]})
	}
	return resp, nil
}
