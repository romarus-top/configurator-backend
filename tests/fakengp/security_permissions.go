package fakengp

import (
	"context"
	"maps"
	"slices"
	"sort"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/proto"
)

func (ss securityServer) SetGlobalPermissions(ctx context.Context, req *securitypb.SetGlobalPermissionsRequest) (*securitypb.SetGlobalPermissionsResponse, error) {
	resp := &securitypb.SetGlobalPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "set-global", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	if err := ss.s.checkSelfRoles(ctx, "global", func(role string) bool { _, ok := req.GetPermissions()[role]; return ok }); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	ss.s.applyACLLocked(func() {
		changed := false
		for id, update := range req.GetPermissions() {
			role := ss.s.security.Roles[id]
			if role == nil {
				continue
			}
			next := mergeGlobalPermissions(role.Global, update)
			changed = changed || !proto.Equal(next, role.Global)
			role.Global = next
		}
		// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:2411-2423 — при равном ACL коммита нет;
		// коммит пакета прав снимает застревание (ПС-1, ngp-ответы-3.2.md, 17.5).
		// Стенд, ПС-1 (2026-12-07, .run/ps32/reset-loop.log): ChangeConfig сразу после такого коммита ещё
		// попадает в окно перечитывания и получает INTERNAL один раз.
		if changed && ss.s.security.Stuck {
			ss.s.security.Stuck = false
			ss.s.security.RaceNext = true
		}
	})
	ss.s.publishSecurityEventLocked(securityPacket)
	ss.s.mu.Unlock()
	ss.s.scheduleReplicaSync()
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsIO.cpp:819-850 — UNSPECIFIED сохраняет поле,
// пустой feature_access сохраняет прежний массив, FORBID_ALL очищает его.
func mergeGlobalPermissions(current, update *securitypb.GlobalPermissions) *securitypb.GlobalPermissions {
	result := defaultGlobalPermissions()
	if current != nil {
		result = cloneProto(current)
	}
	if update == nil {
		return result
	}
	if update.GetUnrestrictedAccess() != securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_UNSPECIFIED {
		result.UnrestrictedAccess = update.GetUnrestrictedAccess()
	}
	if update.GetMapsAccess() != securitypb.EMapAccess_MAP_ACCESS_UNSPECIFIED {
		result.MapsAccess = update.GetMapsAccess()
	}
	if len(update.GetFeatureAccess()) > 0 {
		result.FeatureAccess = append([]securitypb.EFeatureAccess(nil), update.GetFeatureAccess()...)
		if len(result.FeatureAccess) == 1 && result.FeatureAccess[0] == securitypb.EFeatureAccess_FEATURE_ACCESS_FORBID_ALL {
			result.FeatureAccess = nil
		}
	}
	if update.GetAlertAccess() != securitypb.EAlertAccess_ALERT_ACCESS_UNSPECIFIED {
		result.AlertAccess = update.GetAlertAccess()
	}
	if update.GetBookmarkAccess() != securitypb.EBookmarkAccess_BOOKMARK_ACCESS_UNSPECIFIED {
		result.BookmarkAccess = update.GetBookmarkAccess()
	}
	if update.GetUserRightsSetupAccess() != securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_UNSPECIFIED {
		result.UserRightsSetupAccess = update.GetUserRightsSetupAccess()
	}
	if update.GetDefaultCameraAccess() != securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
		result.DefaultCameraAccess = update.GetDefaultCameraAccess()
	}
	if update.GetDefaultMicrophoneAccess() != securitypb.EMicrophoneAccess_MICROPHONE_ACCESS_UNSPECIFIED {
		result.DefaultMicrophoneAccess = update.GetDefaultMicrophoneAccess()
	}
	if update.GetDefaultTelemetryPriority() != securitypb.ETelemetryPriority_TELEMETRY_PRIORITY_UNSPECIFIED {
		result.DefaultTelemetryPriority = update.GetDefaultTelemetryPriority()
	}
	if update.GetDefaultArchiveAccess() != securitypb.EArchiveAccess_ARCHIVE_ACCESS_UNSPECIFIED {
		result.DefaultArchiveAccess = update.GetDefaultArchiveAccess()
	}
	if update.GetDefaultAcfaAccess() != securitypb.EAcfaAccess_ACFA_ACCESS_UNSPECIFIED {
		result.DefaultAcfaAccess = update.GetDefaultAcfaAccess()
	}
	if update.GetDefaultVideowallAccess() != securitypb.EVideowallAccess_VIDEOWALL_ACCESS_UNSPECIFIED {
		result.DefaultVideowallAccess = update.GetDefaultVideowallAccess()
	}
	if update.GetDefaultPluginAccess() != securitypb.EPluginAccess_PLUGIN_ACCESS_UNSPECIFIED {
		result.DefaultPluginAccess = update.GetDefaultPluginAccess()
	}
	if update.GetDefaultMacrosAccess() != securitypb.EMacrosAccess_MACROS_ACCESS_UNSPECIFIED {
		result.DefaultMacrosAccess = update.GetDefaultMacrosAccess()
	}
	if update.GetRestrictions() != nil {
		result.Restrictions = cloneProto(update.GetRestrictions())
	}
	if update.GetArchiveViewRestrictions() != nil {
		result.ArchiveViewRestrictions = cloneProto(update.GetArchiveViewRestrictions())
	}
	return result
}

func (ss securityServer) SetGroupsPermissions(ctx context.Context, req *securitypb.SetGroupsPermissionsRequest) (*securitypb.SetGroupsPermissionsResponse, error) {
	resp := &securitypb.SetGroupsPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "set-groups", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	if err := ss.s.checkSelfRoles(ctx, "group", func(role string) bool {
		return slices.ContainsFunc(req.GetPermissions(), func(p *securitypb.RoleBasedGroupsPermissions) bool { return p.GetRoleId() == role })
	}); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	groups, _ := ss.s.groupsLocked()
	changed := map[string]bool{}
	for _, permissions := range req.GetPermissions() {
		role := ss.s.security.Roles[permissions.GetRoleId()]
		if role == nil {
			continue
		}
		for id, access := range permissions.GetGroupsPermissions() {
			if groups[id] == nil {
				// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4421-4442 — неизвестные папки перечисляются отдельно.
				resp.NotFoundGroups = append(resp.NotFoundGroups, id)
				continue
			}
			ss.s.applyACLLocked(func() {
				role.Folders[id] = cloneProto(access)
			})
			changed[id] = true
		}
	}
	for id := range changed {
		ss.s.publishGroupEvent("groups/Group."+id, eventspb.SharedConfigChangedEvent_CHANGED)
	}
	sort.Strings(resp.NotFoundGroups)
	ss.s.mu.Unlock()
	ss.s.scheduleReplicaSync()
	return resp, nil
}

func objectRequestRoles(req *securitypb.SetObjectPermissionsRequest) map[string]*securitypb.ObjectsPermissions {
	result := map[string]*securitypb.ObjectsPermissions{}
	for id, permissions := range req.GetRoleToPermissions() {
		result[id] = permissions
	}
	if req.GetRoleId() != "" {
		result[req.GetRoleId()] = req.GetPermissions()
	}
	return result
}

func (ss securityServer) SetObjectPermissions(ctx context.Context, req *securitypb.SetObjectPermissionsRequest) (*securitypb.SetObjectPermissionsResponse, error) {
	resp := &securitypb.SetObjectPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "set-object", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	for _, update := range objectRequestRoles(req) {
		if err := checkObjectNames(slices.Collect(maps.Keys(update.GetVideowallAccess()))); err != nil {
			return nil, err
		}
	}
	if err := ss.s.checkSelfRoles(ctx, "object", func(role string) bool { _, ok := objectRequestRoles(req)[role]; return ok }); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	failed := map[string]bool{}
	changed := map[string]string{}
	for roleID, update := range objectRequestRoles(req) {
		role := ss.s.security.Roles[roleID]
		if role == nil {
			continue
		}
		for _, id := range objectPermissionIDs(update) {
			node := ss.s.objectNodeLocked(id)
			if ss.s.nodeUnavailable(node) {
				// Стенд: docs/dev-notes/стенд-3.2-пробы.md:11 — остальные узлы фиксируются, повтора нет.
				failed[id] = true
				continue
			}
			ss.s.applyACLLocked(func() {
				mergeObjectPermission(role, id, node, update)
			})
			changed[ss.s.objectACLPacketLocked(id)] = node
		}
	}
	for name, node := range changed {
		ss.s.publishObjectACLChangeLocked(name, node)
	}
	for id := range failed {
		resp.Failed = append(resp.Failed, id)
	}
	sort.Strings(resp.Failed)
	ss.s.mu.Unlock()
	ss.s.scheduleReplicaSync()
	return resp, nil
}

func objectPermissionIDs(permissions *securitypb.ObjectsPermissions) []string {
	seen := map[string]bool{}
	for id := range permissions.GetCameraAccess() {
		seen[id] = true
	}
	for id := range permissions.GetMicrophoneAccess() {
		seen[id] = true
	}
	for id := range permissions.GetTelemetryPriority() {
		seen[id] = true
	}
	for id := range permissions.GetArchiveAccess() {
		seen[id] = true
	}
	for id := range permissions.GetAcfaAccess() {
		seen[id] = true
	}
	for id := range permissions.GetVideowallAccess() {
		seen[id] = true
	}
	for id := range permissions.GetPluginAccess() {
		seen[id] = true
	}
	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:1592-1629 и PermissionsIO.cpp:1064-1082 —
// объектная точка UNSPECIFIED удаляется, остальные права пакета сохраняются.
func mergeObjectPermission(role *Role, id, node string, update *securitypb.ObjectsPermissions) {
	if role.Objects[id] == nil {
		role.Objects[id] = &securitypb.ObjectsPermissions{}
	}
	object := role.Objects[id]
	mergeCamera := func() {
		for key, value := range update.GetCameraAccess() {
			if value == securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
				delete(object.CameraAccess, key)
				continue
			}
			if object.CameraAccess == nil {
				object.CameraAccess = map[string]securitypb.ECameraAccess{}
			}
			object.CameraAccess[key] = value
		}
	}
	mergeCamera()
	for key, value := range update.GetMicrophoneAccess() {
		if value == securitypb.EMicrophoneAccess_MICROPHONE_ACCESS_UNSPECIFIED {
			delete(object.MicrophoneAccess, key)
		} else {
			if object.MicrophoneAccess == nil {
				object.MicrophoneAccess = map[string]securitypb.EMicrophoneAccess{}
			}
			object.MicrophoneAccess[key] = value
		}
	}
	for key, value := range update.GetTelemetryPriority() {
		if value == securitypb.ETelemetryPriority_TELEMETRY_PRIORITY_UNSPECIFIED {
			delete(object.TelemetryPriority, key)
		} else {
			if object.TelemetryPriority == nil {
				object.TelemetryPriority = map[string]securitypb.ETelemetryPriority{}
			}
			object.TelemetryPriority[key] = value
		}
	}
	for key, value := range update.GetArchiveAccess() {
		if value == securitypb.EArchiveAccess_ARCHIVE_ACCESS_UNSPECIFIED {
			delete(object.ArchiveAccess, key)
		} else {
			if object.ArchiveAccess == nil {
				object.ArchiveAccess = map[string]securitypb.EArchiveAccess{}
			}
			object.ArchiveAccess[key] = value
		}
	}
	for key, value := range update.GetAcfaAccess() {
		if value == securitypb.EAcfaAccess_ACFA_ACCESS_UNSPECIFIED {
			delete(object.AcfaAccess, key)
		} else {
			if object.AcfaAccess == nil {
				object.AcfaAccess = map[string]securitypb.EAcfaAccess{}
			}
			object.AcfaAccess[key] = value
		}
	}
	for key, value := range update.GetVideowallAccess() {
		if value == securitypb.EVideowallAccess_VIDEOWALL_ACCESS_UNSPECIFIED {
			delete(object.VideowallAccess, key)
		} else {
			if object.VideowallAccess == nil {
				object.VideowallAccess = map[string]securitypb.EVideowallAccess{}
			}
			object.VideowallAccess[key] = value
		}
	}
	for key, value := range update.GetPluginAccess() {
		if value == securitypb.EPluginAccess_PLUGIN_ACCESS_UNSPECIFIED {
			delete(object.PluginAccess, key)
		} else {
			if object.PluginAccess == nil {
				object.PluginAccess = map[string]securitypb.EPluginAccess{}
			}
			object.PluginAccess[key] = value
		}
	}
	if len(objectPermissionIDs(object)) == 0 {
		delete(role.Objects, id)
		delete(role.ObjectNodes, id)
	} else {
		role.ObjectNodes[id] = node
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4450-4479,
// ../ngp.axxon/BL/NativeBL/EventTransform.cpp:1728-1747 — ACL фиксируется в пакете устройства,
// событие типа 44 называет пакет, даже если право изменилось только на одном канале.
func (s *Server) objectACLPacketLocked(id string) string {
	idx := s.configIndex(s.store)
	if camera := idx.byVideoAP[id]; camera != nil {
		return camera.DeviceUID
	}
	if camera := idx.byChannel[id]; camera != nil {
		return camera.DeviceUID
	}
	return id
}

func (s *Server) publishObjectACLChangeLocked(name, node string) {
	if s.store != nil {
		etag := s.store.nextETag(name)
		s.PublishEvent(newConfigChangedEvent(name, node, eventspb.ConfigChangedEvent_CHANGED, etag))
	}
}

func (ss securityServer) SetMacrosPermissions(ctx context.Context, req *securitypb.SetMacrosPermissionsRequest) (*securitypb.SetMacrosPermissionsResponse, error) {
	resp := &securitypb.SetMacrosPermissionsResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "set-macros", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	ss.s.mu.Lock()
	if role := ss.s.security.Roles[req.GetRoleId()]; role != nil {
		for id, access := range req.GetMacrosAccess() {
			if access == securitypb.EMacrosAccess_MACROS_ACCESS_UNSPECIFIED {
				delete(role.Macros, id)
			} else {
				role.Macros[id] = access
			}
		}
	}
	ss.s.publishSecurityEventLocked(macrosPacket)
	ss.s.mu.Unlock()
	ss.s.scheduleReplicaSync()
	return resp, nil
}
