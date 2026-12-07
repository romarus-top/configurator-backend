package ngp

import (
	"context"
	"errors"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

func securityCallError(err error) error {
	if err == nil {
		return nil
	}
	return ToProblem(err)
}

// Roles — роли NGP без служебной роли бакенда (ServiceRoleID): её не показывают снимок прав и сброс.
func (c *Conn) Roles(ctx context.Context) ([]Role, error) {
	roles, err := c.allRoles(ctx)
	if err != nil {
		return nil, err
	}
	result := roles[:0]
	for _, role := range roles {
		if role.ID != ServiceRoleID {
			result = append(result, role)
		}
	}
	return result, nil
}

func (c *Conn) allRoles(ctx context.Context) ([]Role, error) {
	var result []Role
	token := ""
	for range 10000 {
		resp, err := c.sec.ListRoles(ctx, &securitypb.ListRolesRequest{PageSize: 100, PageToken: token})
		if err != nil {
			return nil, ToProblem(err)
		}
		for _, role := range resp.GetRoles() {
			result = append(result, roleFromProto(role))
		}
		if resp.GetNextPageToken() == "" {
			return result, nil
		}
		if resp.GetNextPageToken() == token {
			return nil, errors.New("ngp: ListRoles зациклил страницы")
		}
		token = resp.GetNextPageToken()
	}
	return nil, errors.New("ngp: ListRoles превысил предел страниц")
}

func (c *Conn) Users(ctx context.Context, page UserPage) (UsersPage, error) {
	resp, err := c.sec.ListUsers(ctx, &securitypb.ListUsersRequest{RoleIds: page.RoleIDs, PageSize: page.PageSize, PageToken: page.PageToken})
	if err != nil {
		return UsersPage{}, ToProblem(err)
	}
	result := UsersPage{NextPageToken: resp.GetNextPageToken()}
	for _, user := range resp.GetUsers() {
		result.Users = append(result.Users, userFromProto(user))
	}
	for _, assignment := range resp.GetUserAssignments() {
		result.Assignments = append(result.Assignments, UserAssignment{UserID: assignment.GetUserId(), RoleID: assignment.GetRoleId()})
	}
	return result, nil
}

func (c *Conn) Policies(ctx context.Context) (Policies, error) {
	resp, err := c.sec.GetPolicies(ctx, &securitypb.GetPoliciesRequest{})
	if err != nil {
		return Policies{}, ToProblem(err)
	}
	result := Policies{}
	if len(resp.GetPwdPolicy()) > 0 {
		result.Password = passwordPolicyFromProto(resp.GetPwdPolicy()[0])
	}
	for _, filter := range resp.GetIpFilters() {
		result.IPFilters = append(result.IPFilters, IPFilter{GUID: filter.GetGuid(), IPAddress: filter.GetIpAddress(), Prefix: filter.GetPrefix()})
	}
	for _, filter := range resp.GetTrustedIpList() {
		result.TrustedIPFilters = append(result.TrustedIPFilters, IPFilter{GUID: filter.GetGuid(), IPAddress: filter.GetIpAddress(), Prefix: filter.GetPrefix()})
	}
	for _, mode := range resp.GetSystemIntegrityReactionModes() {
		result.IntegrityReactionModes = append(result.IntegrityReactionModes, SystemIntegrityReactionMode(mode))
	}
	return result, nil
}

func (c *Conn) GlobalPermissions(ctx context.Context, roleIDs []string) (map[string]GlobalPermissions, error) {
	resp, err := c.sec.ListGlobalPermissions(ctx, &securitypb.ListGlobalPermissionsRequest{RoleIds: roleIDs})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := map[string]GlobalPermissions{}
	for id, permissions := range resp.GetPermissions() {
		result[id] = globalFromProto(permissions)
	}
	return result, nil
}

func (c *Conn) GroupsPermissions(ctx context.Context, roleID string) (map[string]GroupPermissions, error) {
	resp, err := c.sec.ListGroupsPermissions(ctx, &securitypb.ListGroupsPermissionsRequest{RoleIds: []string{roleID}})
	if err != nil {
		return nil, ToProblem(err)
	}
	result := map[string]GroupPermissions{}
	for _, role := range resp.GetPermissions() {
		for id, permissions := range role.GetGroupsPermissions() {
			result[id] = groupFromProto(permissions)
		}
	}
	return result, nil
}

func (c *Conn) MacrosPermissions(ctx context.Context, roleID string) ([]MacroPermission, error) {
	var result []MacroPermission
	token := ""
	for range 10000 {
		resp, err := c.sec.ListMacrosPermissionsPaged(ctx, &securitypb.ListMacrosPermissionsPagedRequest{RoleId: roleID, PageSize: 100, PageToken: token})
		if err != nil {
			return nil, ToProblem(err)
		}
		for _, permission := range resp.GetMacrosAccess() {
			result = append(result, MacroPermission{ID: permission.GetId(), Access: MacrosAccess(permission.GetAccess()), Inherited: permission.GetInherited()})
		}
		if resp.GetNextPageToken() == "" {
			return result, nil
		}
		if resp.GetNextPageToken() == token {
			return nil, errors.New("ngp: ListMacrosPermissionsPaged зациклил страницы")
		}
		token = resp.GetNextPageToken()
	}
	return nil, errors.New("ngp: ListMacrosPermissionsPaged превысил предел страниц")
}

func (c *Conn) ObjectPermissions(ctx context.Context, node, roleID string, ids ObjectIDs) (ObjectsPermissions, []string, error) {
	conn, err := c.connForNode(ctx, node)
	if err != nil {
		return ObjectsPermissions{}, nil, err
	}
	resp, err := conn.sec.ListObjectPermissions(ctx, &securitypb.ListObjectPermissionsRequest{
		RoleId: roleID, CameraIds: ids.CameraIDs, MicrophoneIds: ids.MicrophoneIDs, TelemetryIds: ids.TelemetryIDs,
		ArchiveIds: ids.ArchiveIDs, AcfaIds: ids.AcfaIDs, VideowallIds: ids.VideowallIDs, PluginIds: ids.PluginIDs,
	})
	if err != nil {
		return ObjectsPermissions{}, nil, ToProblem(err)
	}
	return objectsFromProto(resp.GetPermissions()), resp.GetUnreachableObjects(), nil
}

func (c *Conn) ChangeSecurityConfig(ctx context.Context, change SecurityChange) error {
	req := &securitypb.ChangeConfigRequest{
		RemovedUsers: change.RemovedUsers, RemovedRoles: change.RemovedRoles,
		ModifiedSystemIntegrityReactionModes: integrityModesToProto(change.IntegrityReactionModes),
	}
	for _, assignment := range change.RemovedAssignments {
		req.RemovedUsersAssignments = append(req.RemovedUsersAssignments, &securitypb.UserAssignment{UserId: assignment.UserID, RoleId: assignment.RoleID})
	}
	for _, role := range change.ModifiedRoles {
		req.ModifiedRoles = append(req.ModifiedRoles, roleToProto(role))
	}
	for _, user := range change.ModifiedUsers {
		req.ModifiedUsers = append(req.ModifiedUsers, userToProto(user))
	}
	for _, role := range change.AddedRoles {
		req.AddedRoles = append(req.AddedRoles, roleToProto(role))
	}
	for _, user := range change.AddedUsers {
		req.AddedUsers = append(req.AddedUsers, userToProto(user))
	}
	for _, assignment := range change.AddedAssignments {
		req.AddedUsersAssignments = append(req.AddedUsersAssignments, &securitypb.UserAssignment{UserId: assignment.UserID, RoleId: assignment.RoleID})
	}
	if change.PasswordPolicy != nil {
		req.ModifiedPwdPolicy = &securitypb.PasswordPoliciesModification{
			Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA,
			Data:   []*securitypb.PasswordPolicy{passwordPolicyToProto(change.PasswordPolicy)},
		}
	}
	if change.IPFilters != nil {
		req.ModifiedIpFilters = &securitypb.IPFiltersModification{Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA, Data: ipFiltersToProto(change.IPFilters)}
	}
	if change.TrustedIPFilters != nil {
		req.ModifiedTrustedIpList = &securitypb.IPFiltersModification{Method: securitypb.EModificationMethod_MM_OVERWRITE_DATA, Data: ipFiltersToProto(change.TrustedIPFilters)}
	}
	return c.changeSecurity(ctx, req, &change)
}

func integrityModesToProto(modes []SystemIntegrityReactionMode) []securitypb.ESystemIntegrityReactionMode {
	if modes == nil {
		return nil
	}
	result := make([]securitypb.ESystemIntegrityReactionMode, 0, len(modes))
	for _, mode := range modes {
		result = append(result, securitypb.ESystemIntegrityReactionMode(mode))
	}
	return result
}

func ipFiltersToProto(filters []IPFilter) []*securitypb.IPFilter {
	result := make([]*securitypb.IPFilter, 0, len(filters))
	for _, filter := range filters {
		result = append(result, &securitypb.IPFilter{Guid: filter.GUID, IpAddress: filter.IPAddress, Prefix: filter.Prefix})
	}
	return result
}

func (c *Conn) SetPasswords(ctx context.Context, users []PasswordAssignment) error {
	req := &securitypb.ChangeConfigRequest{}
	for _, assignment := range users {
		req.ModifiedUserPasswords = append(req.ModifiedUserPasswords, &securitypb.UserPasswordAssignment{
			UserIndex: assignment.UserID, Password: assignment.Password, EncodedPassword: assignment.EncodedPassword,
			MustChangePassword: assignment.MustChangePassword,
		})
	}
	return c.changeSecurity(ctx, req, nil)
}

func (c *Conn) SetGlobalPermissions(ctx context.Context, permissions map[string]GlobalPermissions) error {
	req := &securitypb.SetGlobalPermissionsRequest{Permissions: map[string]*securitypb.GlobalPermissions{}}
	for id, value := range permissions {
		req.Permissions[id] = globalToProto(value)
	}
	_, err := c.sec.SetGlobalPermissions(ctx, req)
	return securityCallError(err)
}

func (c *Conn) SetGroupsPermissions(ctx context.Context, permissions map[string]map[string]GroupPermissions) ([]string, error) {
	req := &securitypb.SetGroupsPermissionsRequest{}
	for roleID, groups := range permissions {
		role := &securitypb.RoleBasedGroupsPermissions{RoleId: roleID, GroupsPermissions: map[string]*securitypb.GroupPermissions{}}
		for id, value := range groups {
			role.GroupsPermissions[id] = groupToProto(value)
		}
		req.Permissions = append(req.Permissions, role)
	}
	resp, err := c.sec.SetGroupsPermissions(ctx, req)
	if err != nil {
		return nil, ToProblem(err)
	}
	return resp.GetNotFoundGroups(), nil
}

func (c *Conn) SetMacrosPermissions(ctx context.Context, roleID string, permissions map[string]MacrosAccess) error {
	req := &securitypb.SetMacrosPermissionsRequest{RoleId: roleID, MacrosAccess: map[string]securitypb.EMacrosAccess{}}
	for id, access := range permissions {
		req.MacrosAccess[id] = securitypb.EMacrosAccess(access)
	}
	_, err := c.sec.SetMacrosPermissions(ctx, req)
	return securityCallError(err)
}

func (c *Conn) SetObjectPermissions(ctx context.Context, node string, permissions map[string]ObjectsPermissions) ([]string, error) {
	conn, err := c.connForNode(ctx, node)
	if err != nil {
		return nil, err
	}
	req := &securitypb.SetObjectPermissionsRequest{RoleToPermissions: map[string]*securitypb.ObjectsPermissions{}}
	for roleID, value := range permissions {
		req.RoleToPermissions[roleID] = objectsToProto(value)
	}
	resp, err := conn.sec.SetObjectPermissions(ctx, req)
	if err != nil {
		return nil, ToProblem(err)
	}
	return resp.GetFailed(), nil
}
