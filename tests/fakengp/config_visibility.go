package fakengp

import (
	"context"
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func (s *Server) configCaller(ctx context.Context) token {
	caller, ok := s.callerToken(ctx)
	if !ok {
		// Прямые вызовы тестов без gRPC-перехватчика используют ту же роль, что callerRoles.
		caller.roleIDs = []string{builtinAdminRole}
	}
	return caller
}

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:637-643, :710-726 —
// для MONITORING_ON_PROTECTION нужны общая охрана или частная охрана этого логина.
func (s *Server) configCameraAccess(st *Store, camera Camera, caller token) securitypb.ECameraAccess {
	if st.Hidden[camera.VideoAP] {
		return securitypb.ECameraAccess_CAMERA_ACCESS_FORBID
	}
	access := s.cameraAccessRoles(caller.roleIDs, camera)
	if access == securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING_ON_PROTECTION {
		arm := s.armStates[camera.VideoAP]
		if arm.state != eventspb.CameraArmStateEvent_CS_Arm &&
			(arm.state != eventspb.CameraArmStateEvent_CS_ArmPrivate || arm.login != s.security.Users[caller.userID].GetLogin()) {
			return securitypb.ECameraAccess_CAMERA_ACCESS_FORBID
		}
	}
	return access
}

// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:601-621, :759-805 — сначала строится дерево канала,
// затем его форма применяется и к детям. У микрофона вдобавок проверяются собственные права (:932-944).
func (s *Server) configVideoChannel(st *Store, camera Camera, stripped bool, mode int32, caller token) *configpb.UnitDescriptor {
	unit := videoChannelUnit(camera, stripped, mode)
	if !stripped && withSubunits(mode) {
		addDetectorUnits(st, unit, camera, mode)
		hasMic := false
		for _, child := range unit.Units {
			if child.GetType() == "Microphone" {
				child.AccessPoint = microphoneAP(camera)
				s.applyMicrophoneAccess(child, camera, caller.roleIDs)
				hasMic = true
			}
		}
		if camera.MicrophoneName != "" && !hasMic {
			mic := microphoneUnit(camera)
			if !withProperties(mode) {
				mic.Properties = nil
			}
			s.applyMicrophoneAccess(mic, camera, caller.roleIDs)
			unit.Units = append(unit.Units, mic)
		}
	}
	applyCameraAccess(unit, s.configCameraAccess(st, camera, caller))
	return unit
}

func microphoneAP(camera Camera) string {
	// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:1816-1819.
	return camera.DeviceUID + "/SourceEndpoint.audio:0"
}

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:750-770, :1507-1537 — право микрофона
// берётся из его ACL, затем из родительской камеры, папок и умолчания роли.
func (s *Server) applyMicrophoneAccess(unit *configpb.UnitDescriptor, camera Camera, roles []string) {
	if s.security.unrestricted(roles) {
		return
	}
	for _, roleID := range roles {
		role := s.security.Roles[roleID]
		if role == nil {
			continue
		}
		access := role.Objects[unit.GetUid()].GetMicrophoneAccess()[unit.GetUid()]
		if access == 0 {
			access = role.Objects[camera.VideoAP].GetMicrophoneAccess()[camera.VideoAP]
		}
		if access == 0 {
			access = folderAccess(s.store, role, camera.GroupIDs, (*securitypb.GroupPermissions).GetMicrophoneAccess)
		}
		if access == 0 {
			access = role.Global.GetDefaultMicrophoneAccess()
		}
		if access == securitypb.EMicrophoneAccess_MICROPHONE_ACCESS_FULL {
			return
		}
	}
	makeOpaque(unit)
}

func applyCameraAccess(unit *configpb.UnitDescriptor, access securitypb.ECameraAccess) {
	switch {
	case access <= securitypb.ECameraAccess_CAMERA_ACCESS_FORBID:
		makeOpaque(unit)
	case access < securitypb.ECameraAccess_CAMERA_ACCESS_FULL:
		makeImmutable(unit)
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2090-2114 — свойства только для чтения,
// строковые секреты маскируются, шаблоны создания и сброс пропадают.
func makeImmutable(unit *configpb.UnitDescriptor) {
	for _, property := range unit.GetProperties() {
		property.Readonly = true
		// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:95-110 — строковые password и passcode.
		if value, ok := property.GetValue().(*configpb.PropertyDescriptor_ValueString); ok {
			if property.GetId() == "password" || property.GetId() == "passcode" {
				value.ValueString = strings.Repeat("*", len(value.ValueString))
			}
		}
	}
	unit.Factory = nil
	unit.ResetOperations = nil
	for _, child := range unit.GetUnits() {
		makeImmutable(child)
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2116-2131 — идентичность юнита и дети сохраняются.
func makeOpaque(unit *configpb.UnitDescriptor) {
	unit.DisplayId = ""
	unit.DisplayName = ""
	unit.Factory = nil
	unit.Properties = nil
	unit.ResetOperations = nil
	unit.Status = configpb.EUnitStatus_UNIT_STATUS_UNSPECIFIED
	unit.Traits = nil
	for _, child := range unit.GetUnits() {
		makeOpaque(child)
	}
}
