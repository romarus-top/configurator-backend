package fakengp

import (
	"context"
	"fmt"
	"slices"

	"google.golang.org/grpc/codes"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// Правила NGP «вызывающий не меняет себя»: проверки идут до записи и отклоняют весь запрос.
// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:2683-2760 (ChangeConfig), :2765-2779
// (SetGlobalPermissions), :2825-2848 (SetGroupsPermissions), :2852-2876 (SetObjectPermissions).

// selfRoles — uid вызывающего и его активные роли; ok=false — вызов без сессии, проверять нечего.
func (s *Server) selfRoles(ctx context.Context) (userID string, roles []string, ok bool) {
	caller, ok := s.callerToken(ctx)
	if !ok {
		return "", nil, false
	}
	return caller.userID, caller.roleIDs, true
}

// checkSelfChangeConfig — ChangeConfig: нельзя выключить или удалить себя, удалить свою активную
// роль, снять или добавить себе назначение.
func (s *Server) checkSelfChangeConfig(ctx context.Context, req *securitypb.ChangeConfigRequest) error {
	userID, roles, ok := s.selfRoles(ctx)
	if !ok {
		return nil
	}
	for _, user := range req.GetModifiedUsers() {
		if user.GetIndex() == userID && !user.GetEnabled() {
			return securityError(codes.PermissionDenied, fmt.Sprintf("User can't disable own account (user index: %s)", userID))
		}
	}
	if slices.Contains(req.GetRemovedUsers(), userID) {
		return securityError(codes.PermissionDenied, fmt.Sprintf("User can't remove own account (user index: %s)", userID))
	}
	for _, role := range roles {
		if slices.Contains(req.GetRemovedRoles(), role) {
			return securityError(codes.PermissionDenied, fmt.Sprintf(
				"User can not remove a role that is currently in use (user index: %s, role index: %s)", userID, role))
		}
	}
	for _, a := range req.GetRemovedUsersAssignments() {
		if a.GetUserId() == userID {
			return securityError(codes.InvalidArgument, "The user cannot remove themselves from the role.")
		}
	}
	for _, a := range req.GetAddedUsersAssignments() {
		if a.GetUserId() == userID {
			return securityError(codes.InvalidArgument, "The user cannot add themselves to the role.")
		}
	}
	return nil
}

// checkSelfRoles — Set*Permissions: права своей активной роли менять нельзя.
func (s *Server) checkSelfRoles(ctx context.Context, what string, changing func(role string) bool) error {
	_, roles, ok := s.selfRoles(ctx)
	if !ok {
		return nil
	}
	for _, role := range roles {
		if changing(role) {
			return securityError(codes.InvalidArgument, "The user cannot modify its own "+what+" permissions.")
		}
	}
	return nil
}
