package fakengp

import (
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:617-668 — права активных ролей объединяются,
// unrestricted_access любой роли даёт полный доступ.
func (s *Server) hasFeatureRoles(roleIDs []string, feature securitypb.EFeatureAccess) bool {
	if s.security.unrestricted(roleIDs) {
		if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP && s.opts.NoDeviceSetup {
			return false
		}
		if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP && s.opts.NoArchiveSetup {
			return false
		}
		if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP && s.opts.NoSettingsSetup {
			return false
		}
		return true
	}
	for _, id := range roleIDs {
		role := s.security.Roles[id]
		if role == nil {
			continue
		}
		for _, current := range role.Global.GetFeatureAccess() {
			if current == feature {
				if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP && s.opts.NoDeviceSetup {
					return false
				}
				if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP && s.opts.NoArchiveSetup {
					return false
				}
				if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP && s.opts.NoSettingsSetup {
					return false
				}
				return true
			}
		}
	}
	return false
}

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1508-1537 — собственная ACL,
// затем группы с родителями, затем умолчание роли. Роли объединяются максимумом.
func (s *Server) cameraAccessRoles(roleIDs []string, camera Camera) securitypb.ECameraAccess {
	result := securitypb.ECameraAccess_CAMERA_ACCESS_FORBID
	for _, id := range roleIDs {
		role := s.security.Roles[id]
		if role == nil {
			continue
		}
		if role.Global.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			result = securitypb.ECameraAccess_CAMERA_ACCESS_FULL
			break
		}
		access := securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED
		if object := role.Objects[camera.VideoAP]; object != nil {
			access = object.GetCameraAccess()[camera.VideoAP]
		}
		if access == securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
			access = s.folderCameraAccessLocked(role, camera.GroupIDs)
		}
		if access == securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
			access = role.Global.GetDefaultCameraAccess()
		}
		if access > result {
			result = access
		}
	}
	if s.opts.NoCameraFullAccess && result > securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
		result = securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING
	}
	return result
}

func (s *Server) folderCameraAccessLocked(role *Role, groupIDs []string) securitypb.ECameraAccess {
	parents := map[string]string{}
	if s.store != nil {
		for _, folder := range s.store.Folders {
			parents[folder.UID] = folder.Parent
		}
	}
	result := securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED
	for _, groupID := range groupIDs {
		seen := map[string]bool{}
		for id := groupID; id != "" && !seen[id]; id = parents[id] {
			seen[id] = true
			access := role.Folders[id].GetCameraAccess()
			if access > result {
				result = access
			}
			if access != securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED {
				break
			}
		}
	}
	return result
}
