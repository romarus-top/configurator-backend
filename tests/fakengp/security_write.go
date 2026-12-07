package fakengp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func securityError(code codes.Code, message string) error {
	return status.Error(code, message)
}

func (ss securityServer) ChangeConfig(ctx context.Context, req *securitypb.ChangeConfigRequest) (*securitypb.ChangeConfigResponse, error) {
	resp := &securitypb.ChangeConfigResponse{}
	if forwarded, err := ss.s.forwardSecurity(ctx, "change-config", req, resp); forwarded {
		return resp, err
	}
	if err := ss.s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	return ss.s.changeSecurityConfig(ctx, req)
}

// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3893-3961 — сначала SecurityManager.0, затем пароли.
func (s *Server) changeSecurityConfig(ctx context.Context, req *securitypb.ChangeConfigRequest) (*securitypb.ChangeConfigResponse, error) {
	req = proto.Clone(req).(*securitypb.ChangeConfigRequest)
	if err := s.checkSelfChangeConfig(ctx, req); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.security.RaceNext {
		s.security.RaceNext = false
		s.mu.Unlock()
		// Стенд: docs/dev-notes/стенд-3.2-пробы.md:7 — проигранный CAS не повторяется и даёт INTERNAL.
		return nil, securityError(codes.Internal, "Operation failed")
	}
	if s.security.Stuck {
		s.mu.Unlock()
		// Стенд, ПС-1: SetConfig отвергнут по устаревшей ревизии пакета SecurityManager.0 до записи.
		return nil, securityError(codes.Internal, "Operation failed")
	}
	failAfter := s.security.ApplyThenFailNext
	s.security.ApplyThenFailNext = false
	if err := s.validateSecurityConfigLocked(req); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	mainChanged := securityMainChanged(req)
	if mainChanged {
		s.applySecurityMainLocked(req)
		s.syncLegacyUsersLocked()
		s.publishSecurityEventLocked(securityPacket)
	}
	// Для ADR-030 удержание после основного пакета нужно и без паролей в этом RPC:
	// applyAccess вызывает SetPasswords отдельно после ChangeConfig.
	hold := mainChanged && s.security.HoldBetween
	var release chan struct{}
	if hold {
		release = make(chan struct{})
		s.security.HoldRelease = release
		s.security.HoldWaiting = true
	}
	s.mu.Unlock()

	if mainChanged {
		s.scheduleReplicaSync()
	}
	if hold {
		<-release
	}
	if len(req.GetModifiedUserPasswords()) > 0 {
		s.mu.Lock()
		s.applyPasswordsLocked(req.GetModifiedUserPasswords())
		// NGP: ../ngp.axxon/CIS/SecurityManager/PersistenceBackendDecorator.cpp:98-105 —
		// даже поэлементный SPRRepeat не отменяет общую запись пакета.
		s.publishSecurityEventLocked(passwordPacket)
		s.mu.Unlock()
		s.scheduleReplicaSync()
	}
	if failAfter {
		return nil, securityError(codes.Internal, "Operation failed")
	}
	return &securitypb.ChangeConfigResponse{}, nil
}

func securityMainChanged(req *securitypb.ChangeConfigRequest) bool {
	return len(req.GetRemovedUsers())+len(req.GetRemovedRoles())+len(req.GetRemovedLdapServers())+
		len(req.GetRemovedUsersAssignments())+len(req.GetModifiedRoles())+len(req.GetModifiedUsers())+
		len(req.GetModifiedLdapServers())+len(req.GetAddedRoles())+len(req.GetAddedUsers())+
		len(req.GetAddedLdapServers())+len(req.GetAddedUsersAssignments())+len(req.GetModifiedSystemIntegrityReactionModes()) > 0 ||
		req.GetModifiedLdapSynchronization() != nil || req.GetModifiedPwdPolicy() != nil ||
		req.GetModifiedIpFilters() != nil || req.GetModifiedTrustedIpList() != nil || req.GetModifiedCloudPublicKey() != nil
}

func (s *Server) validateSecurityConfigLocked(req *securitypb.ChangeConfigRequest) error {
	sec := s.security
	roleNames := map[string]string{}
	userLogins := map[string]string{}
	for id, role := range sec.Roles {
		roleNames[strings.ToLower(role.Descriptor.GetName())] = id
	}
	for id, user := range sec.Users {
		userLogins[strings.ToLower(user.GetLogin())] = id
	}
	for _, role := range req.GetAddedRoles() {
		if role.GetIndex() == "" || role.GetIndex() == "InvalidIndex" {
			// NGP: ../ngp.axxon/CIS/SecurityManager/ChangeSetConverter.h:26-58 — пустой/InvalidIndex заменяется UUID.
			role.Index = newUUID()
		}
		if previous := roleNames[strings.ToLower(role.GetName())]; previous != "" {
			return securityError(codes.InvalidArgument, "role name is not unique")
		}
		if sec.Roles[role.GetIndex()] != nil {
			// NGP: ../ngp.axxon/CIS/SecurityManager/DataManager.h:35-48 — duplicate index наружу INTERNAL.
			return securityError(codes.Internal, "Operation failed")
		}
		roleNames[strings.ToLower(role.GetName())] = role.GetIndex()
	}
	for _, user := range req.GetAddedUsers() {
		if user.GetIndex() == "" || user.GetIndex() == "InvalidIndex" {
			user.Index = newUUID()
		}
		if previous := userLogins[strings.ToLower(user.GetLogin())]; previous != "" {
			return securityError(codes.InvalidArgument, "login is not unique")
		}
		if sec.Users[user.GetIndex()] != nil {
			return securityError(codes.Internal, "Operation failed")
		}
		userLogins[strings.ToLower(user.GetLogin())] = user.GetIndex()
	}
	for _, role := range req.GetModifiedRoles() {
		if sec.Roles[role.GetIndex()] == nil {
			return securityError(codes.Internal, "Operation failed")
		}
	}
	for _, user := range req.GetModifiedUsers() {
		if sec.Users[user.GetIndex()] == nil {
			return securityError(codes.Internal, "Operation failed")
		}
	}
	for _, assignment := range append(append([]*securitypb.UserAssignment{}, req.GetAddedUsersAssignments()...), req.GetRemovedUsersAssignments()...) {
		userExists := sec.Users[assignment.GetUserId()] != nil || addedUser(req, assignment.GetUserId())
		roleExists := sec.Roles[assignment.GetRoleId()] != nil || addedRole(req, assignment.GetRoleId())
		if !userExists || !roleExists {
			// NGP: ../ngp.axxon/CIS/SecurityManager/ChangeSetConverter.h:450-491 — ссылки проверяются до Commit.
			return securityError(codes.InvalidArgument, "invalid user assignment")
		}
	}
	for _, password := range req.GetModifiedUserPasswords() {
		if password.GetPassword() != "" && password.GetEncodedPassword() != "" {
			return securityError(codes.InvalidArgument, "only one password field is allowed")
		}
		if sec.Users[password.GetUserIndex()] == nil && !addedUser(req, password.GetUserIndex()) {
			return securityError(codes.InvalidArgument, "invalid user")
		}
		plain := password.GetPassword()
		if password.GetEncodedPassword() != "" {
			// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3911-3944 — предварительная проверка получает пустой открытый пароль.
			plain = ""
		}
		if err := checkPasswordPolicy(sec.Policy, plain); err != nil {
			return err
		}
	}
	return nil
}

func addedUser(req *securitypb.ChangeConfigRequest, id string) bool {
	for _, user := range req.GetAddedUsers() {
		if user.GetIndex() == id {
			return true
		}
	}
	return false
}

func addedRole(req *securitypb.ChangeConfigRequest, id string) bool {
	for _, role := range req.GetAddedRoles() {
		if role.GetIndex() == id {
			return true
		}
	}
	return false
}

func checkPasswordPolicy(policy *securitypb.PasswordPolicy, password string) error {
	if policy == nil {
		return nil
	}
	if int64(len([]rune(password))) < policy.GetMinimumPasswordLength() {
		return securityError(codes.InvalidArgument, "password is too short")
	}
	complexity := policy.GetComplexityRequirements()
	if complexity == securitypb.PasswordPolicy_PASSWORD || complexity == securitypb.PasswordPolicy_LOGIN_AND_PASSWORD {
		rules := 0
		var lower, upper, digit, special bool
		for _, r := range password {
			switch {
			case unicode.IsLower(r):
				lower = true
			case unicode.IsUpper(r):
				upper = true
			case unicode.IsDigit(r):
				digit = true
			case !unicode.IsLetter(r) && !unicode.IsNumber(r):
				special = true
			}
		}
		for _, present := range []bool{lower, upper, digit, special} {
			if present {
				rules++
			}
		}
		required := 3
		if len([]rune(password)) >= 10 {
			required = 2
		}
		// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:72-123 — 2 правила от длины 10, иначе 3.
		if rules < required {
			return securityError(codes.InvalidArgument, "password does not meet complexity requirements")
		}
	}
	return nil
}

func (s *Server) applySecurityMainLocked(req *securitypb.ChangeConfigRequest) {
	sec := s.security
	for _, id := range req.GetRemovedUsers() {
		delete(sec.Users, id)
		sec.UserOrder = removeOrderedID(sec.UserOrder, id)
		delete(sec.Assignments, id)
		delete(sec.Passwords, id)
		delete(sec.FailedLogins, id)
	}
	for _, id := range req.GetRemovedRoles() {
		delete(sec.Roles, id)
		sec.RoleOrder = removeOrderedID(sec.RoleOrder, id)
		for userID := range sec.Assignments {
			sec.removeAssignment(userID, id)
		}
	}
	for _, assignment := range req.GetRemovedUsersAssignments() {
		sec.removeAssignment(assignment.GetUserId(), assignment.GetRoleId())
	}
	for _, role := range req.GetModifiedRoles() {
		current := sec.Roles[role.GetIndex()]
		current.Descriptor = cloneProto(role)
	}
	for _, user := range req.GetModifiedUsers() {
		// NGP: ../ngp.axxon/CIS/SecurityManager/ChangeSetConverter.h:742-814 — пользователь заменяется целиком.
		sec.Users[user.GetIndex()] = cloneProto(user)
	}
	for _, role := range req.GetAddedRoles() {
		sec.Roles[role.GetIndex()] = &Role{
			Descriptor: cloneProto(role), Global: defaultGlobalPermissions(),
			Folders: map[string]*securitypb.GroupPermissions{}, Objects: map[string]*securitypb.ObjectsPermissions{},
			ObjectNodes: map[string]string{}, Macros: map[string]securitypb.EMacrosAccess{},
		}
		sec.RoleOrder = append(sec.RoleOrder, role.GetIndex())
	}
	for _, user := range req.GetAddedUsers() {
		sec.Users[user.GetIndex()] = cloneProto(user)
		sec.UserOrder = append(sec.UserOrder, user.GetIndex())
	}
	for _, assignment := range req.GetAddedUsersAssignments() {
		sec.addAssignment(assignment.GetUserId(), assignment.GetRoleId())
	}
	if modification := req.GetModifiedPwdPolicy(); modification != nil {
		if modification.GetMethod() != securitypb.EModificationMethod_MM_OVERWRITE_DATA {
			return
		}
		// NGP: ../ngp.axxon/CIS/SecurityManager/ChangeSetConverter.h:1155-1222 — политика заменяется целиком.
		if len(modification.GetData()) > 0 {
			sec.Policy = cloneProto(modification.GetData()[0])
		} else {
			sec.Policy = &securitypb.PasswordPolicy{}
		}
	}
	if modification := req.GetModifiedIpFilters(); modification != nil && modification.GetMethod() == securitypb.EModificationMethod_MM_OVERWRITE_DATA {
		sec.IPFilters = cloneIPFilters(modification.GetData())
	}
	if modification := req.GetModifiedTrustedIpList(); modification != nil && modification.GetMethod() == securitypb.EModificationMethod_MM_OVERWRITE_DATA {
		sec.TrustedIPFilters = cloneIPFilters(modification.GetData())
	}
}

func cloneIPFilters(filters []*securitypb.IPFilter) []*securitypb.IPFilter {
	result := make([]*securitypb.IPFilter, 0, len(filters))
	for _, filter := range filters {
		result = append(result, cloneProto(filter))
	}
	return result
}

func removeOrderedID(ids []string, removed string) []string {
	for i, id := range ids {
		if id == removed {
			return append(ids[:i], ids[i+1:]...)
		}
	}
	return ids
}

func (s *Server) applyPasswordsLocked(passwords []*securitypb.UserPasswordAssignment) {
	for _, assignment := range passwords {
		id := assignment.GetUserIndex()
		if s.security.Users[id] == nil {
			continue
		}
		digest := passwordDigest(assignment.GetPassword())
		if assignment.GetEncodedPassword() != "" {
			digest = assignment.GetEncodedPassword()
		}
		record := s.security.Passwords[id]
		repeated := record.Digest == digest
		if !repeated {
			for i, previous := range record.History {
				if int64(i) >= s.security.Policy.GetPasswordHistoryCount() {
					break
				}
				repeated = previous == digest
				if repeated {
					break
				}
			}
		}
		if repeated {
			// Стенд: docs/dev-notes/стенд-3.2-пробы.md:9 — SPRRepeat наружу не передаётся.
			continue
		}
		if record.Digest != "" {
			record.History = append([]string{record.Digest}, record.History...)
		}
		record.Digest = digest
		s.security.Passwords[id] = record
	}
}

func (s *Server) publishSecurityEventLocked(packet string) {
	etag := ""
	if s.store != nil {
		etag = s.store.nextETag(packet)
	} else {
		digest := sha256.Sum256([]byte(packet + newUUID()))
		etag = hex.EncodeToString(digest[:])
	}
	s.PublishEvent(newSharedConfigChangedEvent(packet, eventspb.SharedConfigChangedEvent_CHANGED, etag))
}
