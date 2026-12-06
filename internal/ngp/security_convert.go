package ngp

import (
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func roleFromProto(role *securitypb.Role) Role {
	result := Role{
		ID: role.GetIndex(), Name: role.GetName(), Comment: role.GetComment(), TimezoneID: role.GetTimezoneId(),
		CloudID: role.GetCloudId(), Supervisor: role.GetSupervisor(), ExportSupervisor: role.GetExportSupervisor(),
	}
	for _, limit := range role.GetRestrictions().GetLimits() {
		result.Limits = append(result.Limits, RoleLimit{Type: int32(limit.GetType()), Value: limit.GetValue()})
	}
	return result
}

func roleToProto(role Role) *securitypb.Role {
	result := &securitypb.Role{
		Index: role.ID, Name: role.Name, Comment: role.Comment, TimezoneId: role.TimezoneID,
		CloudId: role.CloudID, Supervisor: role.Supervisor, ExportSupervisor: role.ExportSupervisor,
	}
	if len(role.Limits) > 0 {
		result.Restrictions = &securitypb.Restrictions{}
		for _, limit := range role.Limits {
			result.Restrictions.Limits = append(result.Restrictions.Limits, &securitypb.Limit{Type: securitypb.Limit_EType(limit.Type), Value: limit.Value})
		}
	}
	return result
}

func userFromProto(user *securitypb.User) User {
	result := User{
		ID: user.GetIndex(), Login: user.GetLogin(), Name: user.GetName(), Comment: user.GetComment(),
		DateCreated: user.GetDateCreated(), DateExpires: user.GetDateExpires(), Enabled: user.GetEnabled(),
		LDAPServerID: user.GetLdapServerId(), LDAPDomainName: user.GetLdapDomainName(), Email: user.GetEmail(),
		CloudID: user.GetCloudId(), ExtraFields: map[string]string{}, LockedTill: user.GetLockedTill(),
	}
	if restrictions := user.GetRestrictions(); restrictions != nil {
		result.WebSessions, result.MobileSessions = restrictions.GetWebCount(), restrictions.GetMobileCount()
	}
	for key, value := range user.GetExtraFields() {
		result.ExtraFields[key] = value
	}
	if link := user.GetLdapLink(); link != nil {
		result.LDAPLink = &UserLDAPLink{ServerID: link.GetServerId(), Username: link.GetUsername(), DN: link.GetDn()}
	}
	return result
}

func userToProto(user User) *securitypb.User {
	result := &securitypb.User{
		Index: user.ID, Login: user.Login, Name: user.Name, Comment: user.Comment,
		DateCreated: user.DateCreated, DateExpires: user.DateExpires, Enabled: user.Enabled,
		LdapServerId: user.LDAPServerID, LdapDomainName: user.LDAPDomainName, Email: user.Email,
		CloudId: user.CloudID, ExtraFields: user.ExtraFields, LockedTill: user.LockedTill,
	}
	if user.WebSessions != 0 || user.MobileSessions != 0 {
		result.Restrictions = &securitypb.ConnectionRestrictions{WebCount: user.WebSessions, MobileCount: user.MobileSessions}
	}
	if user.LDAPLink != nil {
		result.LdapLink = &securitypb.User_LDAPLink{ServerId: user.LDAPLink.ServerID, Username: user.LDAPLink.Username, Dn: user.LDAPLink.DN}
	}
	return result
}

func passwordPolicyFromProto(policy *securitypb.PasswordPolicy) *PasswordPolicy {
	if policy == nil {
		return nil
	}
	result := &PasswordPolicy{
		PolicyName: policy.GetPolicyName(), GUID: policy.GetGuid(), MinimumPasswordLength: policy.GetMinimumPasswordLength(),
		MaximumPasswordAgeDays: policy.GetMaximumPasswordAgeDays(), PasswordHistoryCount: policy.GetPasswordHistoryCount(),
		MaximumFailedLogonAttempts: policy.GetMaximumFailedLogonAttempts(), AccountLockoutDurationMinutes: policy.GetAccountLockoutDurationMinutes(),
		PasswordMustMeetComplexity: policy.GetPasswordMustMeetComplexityRequirements(), Complexity: PasswordComplexity(policy.GetComplexityRequirements()),
		ForbidMultipleUserSessions: policy.GetForbidMultipleUserSessions(),
	}
	if value := policy.GetAllowRememberMeFeature(); value != nil {
		result.AllowRememberMe = new(bool)
		*result.AllowRememberMe = value.GetValue()
	}
	return result
}

func passwordPolicyToProto(policy *PasswordPolicy) *securitypb.PasswordPolicy {
	if policy == nil {
		return nil
	}
	result := &securitypb.PasswordPolicy{
		PolicyName: policy.PolicyName, Guid: policy.GUID, MinimumPasswordLength: policy.MinimumPasswordLength,
		MaximumPasswordAgeDays: policy.MaximumPasswordAgeDays, PasswordHistoryCount: policy.PasswordHistoryCount,
		MaximumFailedLogonAttempts: policy.MaximumFailedLogonAttempts, AccountLockoutDurationMinutes: policy.AccountLockoutDurationMinutes,
		PasswordMustMeetComplexityRequirements: policy.PasswordMustMeetComplexity, ComplexityRequirements: securitypb.PasswordPolicy_EComplexityRequirements(policy.Complexity),
		ForbidMultipleUserSessions: policy.ForbidMultipleUserSessions,
	}
	if policy.AllowRememberMe != nil {
		result.AllowRememberMeFeature = wrapperspb.Bool(*policy.AllowRememberMe)
	}
	return result
}

func globalFromProto(permissions *securitypb.GlobalPermissions) GlobalPermissions {
	result := GlobalPermissions{
		UnrestrictedAccess: UnrestrictedAccess(permissions.GetUnrestrictedAccess()), MapsAccess: MapAccess(permissions.GetMapsAccess()),
		AlertAccess: AlertAccess(permissions.GetAlertAccess()), BookmarkAccess: BookmarkAccess(permissions.GetBookmarkAccess()),
		UserRightsSetupAccess: UserRightsSetupAccess(permissions.GetUserRightsSetupAccess()), DefaultCameraAccess: CameraAccess(permissions.GetDefaultCameraAccess()),
		DefaultMicrophoneAccess: MicrophoneAccess(permissions.GetDefaultMicrophoneAccess()), DefaultTelemetryPriority: TelemetryPriority(permissions.GetDefaultTelemetryPriority()),
		DefaultArchiveAccess: ArchiveAccess(permissions.GetDefaultArchiveAccess()), DefaultAcfaAccess: AcfaAccess(permissions.GetDefaultAcfaAccess()),
		DefaultVideowallAccess: VideowallAccess(permissions.GetDefaultVideowallAccess()), DefaultPluginAccess: PluginAccess(permissions.GetDefaultPluginAccess()),
		DefaultMacrosAccess: MacrosAccess(permissions.GetDefaultMacrosAccess()),
	}
	for _, feature := range permissions.GetFeatureAccess() {
		result.FeatureAccess = append(result.FeatureAccess, FeatureAccess(feature))
	}
	if value := permissions.GetArchiveViewRestrictions().GetDepthHours(); value != nil {
		result.ArchiveDepthHours = new(uint64)
		*result.ArchiveDepthHours = value.GetValue()
	}
	if restrictions := permissions.GetRestrictions(); restrictions != nil {
		result.Restrictions = &GlobalRestrictions{
			ForceUsernameWatermarking:         boolPtr(restrictions.GetForceUsernameWatermarking()),
			ProhibitClientSpecialOptionsSetup: boolPtr(restrictions.GetProhibitClientSpecialOptionsSetup()),
			ProhibitPasswordChange:            boolPtr(restrictions.GetProhibitPasswordChange()),
		}
		if personal := restrictions.GetPersonalData(); personal != nil {
			result.Restrictions.ProhibitFaceRecognition = boolPtr(personal.GetProhibitFaceRecognition())
			result.Restrictions.ProhibitLicensePlateRecognition = boolPtr(personal.GetProhibitLicensePlateRecognition())
			result.Restrictions.ProhibitSimilaritySearch = boolPtr(personal.GetProhibitSimilaritySearch())
			result.Restrictions.ProhibitVehicleRecognition = boolPtr(personal.GetProhibitVehicleRecognition())
		}
	}
	return result
}

func boolPtr(value *wrapperspb.BoolValue) *bool {
	if value == nil {
		return nil
	}
	result := new(bool)
	*result = value.GetValue()
	return result
}

func globalToProto(permissions GlobalPermissions) *securitypb.GlobalPermissions {
	result := &securitypb.GlobalPermissions{
		UnrestrictedAccess: securitypb.EUnrestrictedAccess(permissions.UnrestrictedAccess), MapsAccess: securitypb.EMapAccess(permissions.MapsAccess),
		AlertAccess: securitypb.EAlertAccess(permissions.AlertAccess), BookmarkAccess: securitypb.EBookmarkAccess(permissions.BookmarkAccess),
		UserRightsSetupAccess: securitypb.EUserRightsSetupAccess(permissions.UserRightsSetupAccess), DefaultCameraAccess: securitypb.ECameraAccess(permissions.DefaultCameraAccess),
		DefaultMicrophoneAccess: securitypb.EMicrophoneAccess(permissions.DefaultMicrophoneAccess), DefaultTelemetryPriority: securitypb.ETelemetryPriority(permissions.DefaultTelemetryPriority),
		DefaultArchiveAccess: securitypb.EArchiveAccess(permissions.DefaultArchiveAccess), DefaultAcfaAccess: securitypb.EAcfaAccess(permissions.DefaultAcfaAccess),
		DefaultVideowallAccess: securitypb.EVideowallAccess(permissions.DefaultVideowallAccess), DefaultPluginAccess: securitypb.EPluginAccess(permissions.DefaultPluginAccess),
		DefaultMacrosAccess: securitypb.EMacrosAccess(permissions.DefaultMacrosAccess),
	}
	for _, feature := range permissions.FeatureAccess {
		result.FeatureAccess = append(result.FeatureAccess, securitypb.EFeatureAccess(feature))
	}
	if permissions.ArchiveDepthHours != nil {
		result.ArchiveViewRestrictions = &securitypb.ArchiveViewRestrictions{DepthHours: wrapperspb.UInt64(*permissions.ArchiveDepthHours)}
	}
	if restrictions := permissions.Restrictions; restrictions != nil {
		result.Restrictions = &securitypb.GlobalRestrictions{
			ForceUsernameWatermarking:         boolValue(restrictions.ForceUsernameWatermarking),
			ProhibitClientSpecialOptionsSetup: boolValue(restrictions.ProhibitClientSpecialOptionsSetup),
			ProhibitPasswordChange:            boolValue(restrictions.ProhibitPasswordChange),
			PersonalData: &securitypb.PersonalDataRestrictions{
				ProhibitFaceRecognition:         boolValue(restrictions.ProhibitFaceRecognition),
				ProhibitLicensePlateRecognition: boolValue(restrictions.ProhibitLicensePlateRecognition),
				ProhibitSimilaritySearch:        boolValue(restrictions.ProhibitSimilaritySearch),
				ProhibitVehicleRecognition:      boolValue(restrictions.ProhibitVehicleRecognition),
			},
		}
	}
	return result
}

func boolValue(value *bool) *wrapperspb.BoolValue {
	if value == nil {
		return nil
	}
	return wrapperspb.Bool(*value)
}

func groupToProto(permissions GroupPermissions) *securitypb.GroupPermissions {
	return &securitypb.GroupPermissions{
		CameraAccess: securitypb.ECameraAccess(permissions.CameraAccess), MicrophoneAccess: securitypb.EMicrophoneAccess(permissions.MicrophoneAccess),
		TelemetryPriority: securitypb.ETelemetryPriority(permissions.TelemetryPriority), AcfaAccess: securitypb.EAcfaAccess(permissions.AcfaAccess),
	}
}

func groupFromProto(permissions *securitypb.GroupPermissions) GroupPermissions {
	return GroupPermissions{
		CameraAccess: CameraAccess(permissions.GetCameraAccess()), MicrophoneAccess: MicrophoneAccess(permissions.GetMicrophoneAccess()),
		TelemetryPriority: TelemetryPriority(permissions.GetTelemetryPriority()), AcfaAccess: AcfaAccess(permissions.GetAcfaAccess()),
	}
}

func objectsToProto(permissions ObjectsPermissions) *securitypb.ObjectsPermissions {
	result := &securitypb.ObjectsPermissions{}
	for id, access := range permissions.CameraAccess {
		if result.CameraAccess == nil {
			result.CameraAccess = map[string]securitypb.ECameraAccess{}
		}
		result.CameraAccess[id] = securitypb.ECameraAccess(access)
	}
	for id, access := range permissions.MicrophoneAccess {
		if result.MicrophoneAccess == nil {
			result.MicrophoneAccess = map[string]securitypb.EMicrophoneAccess{}
		}
		result.MicrophoneAccess[id] = securitypb.EMicrophoneAccess(access)
	}
	for id, access := range permissions.TelemetryPriority {
		if result.TelemetryPriority == nil {
			result.TelemetryPriority = map[string]securitypb.ETelemetryPriority{}
		}
		result.TelemetryPriority[id] = securitypb.ETelemetryPriority(access)
	}
	for id, access := range permissions.ArchiveAccess {
		if result.ArchiveAccess == nil {
			result.ArchiveAccess = map[string]securitypb.EArchiveAccess{}
		}
		result.ArchiveAccess[id] = securitypb.EArchiveAccess(access)
	}
	for id, access := range permissions.AcfaAccess {
		if result.AcfaAccess == nil {
			result.AcfaAccess = map[string]securitypb.EAcfaAccess{}
		}
		result.AcfaAccess[id] = securitypb.EAcfaAccess(access)
	}
	for id, access := range permissions.VideowallAccess {
		if result.VideowallAccess == nil {
			result.VideowallAccess = map[string]securitypb.EVideowallAccess{}
		}
		result.VideowallAccess[id] = securitypb.EVideowallAccess(access)
	}
	for id, access := range permissions.PluginAccess {
		if result.PluginAccess == nil {
			result.PluginAccess = map[string]securitypb.EPluginAccess{}
		}
		result.PluginAccess[id] = securitypb.EPluginAccess(access)
	}
	return result
}

func objectsFromProto(permissions *securitypb.ObjectsPermissions) ObjectsPermissions {
	result := ObjectsPermissions{}
	for id, access := range permissions.GetCameraAccess() {
		if result.CameraAccess == nil {
			result.CameraAccess = map[string]CameraAccess{}
		}
		result.CameraAccess[id] = CameraAccess(access)
	}
	for id, access := range permissions.GetMicrophoneAccess() {
		if result.MicrophoneAccess == nil {
			result.MicrophoneAccess = map[string]MicrophoneAccess{}
		}
		result.MicrophoneAccess[id] = MicrophoneAccess(access)
	}
	for id, access := range permissions.GetTelemetryPriority() {
		if result.TelemetryPriority == nil {
			result.TelemetryPriority = map[string]TelemetryPriority{}
		}
		result.TelemetryPriority[id] = TelemetryPriority(access)
	}
	for id, access := range permissions.GetArchiveAccess() {
		if result.ArchiveAccess == nil {
			result.ArchiveAccess = map[string]ArchiveAccess{}
		}
		result.ArchiveAccess[id] = ArchiveAccess(access)
	}
	for id, access := range permissions.GetAcfaAccess() {
		if result.AcfaAccess == nil {
			result.AcfaAccess = map[string]AcfaAccess{}
		}
		result.AcfaAccess[id] = AcfaAccess(access)
	}
	for id, access := range permissions.GetVideowallAccess() {
		if result.VideowallAccess == nil {
			result.VideowallAccess = map[string]VideowallAccess{}
		}
		result.VideowallAccess[id] = VideowallAccess(access)
	}
	for id, access := range permissions.GetPluginAccess() {
		if result.PluginAccess == nil {
			result.PluginAccess = map[string]PluginAccess{}
		}
		result.PluginAccess[id] = PluginAccess(access)
	}
	return result
}
