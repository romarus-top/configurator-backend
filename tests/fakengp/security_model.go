package fakengp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	builtinAdminRole = "9745b902-2a36-4035-bdd6-012e0dae66c0"
	securityPacket   = "security/SecurityManager.0"
	passwordPacket   = "security/ShadowPasswdBackend.0"
	macrosPacket     = "AXXONSMARTIP/NvrLogic.0"
)

// Role — роль набора и четыре вида её ACL. ObjectNodes связывает объект с узлом его пакета.
type Role struct {
	Descriptor  *securitypb.Role
	Global      *securitypb.GlobalPermissions
	Folders     map[string]*securitypb.GroupPermissions
	Objects     map[string]*securitypb.ObjectsPermissions
	ObjectNodes map[string]string
	Macros      map[string]securitypb.EMacrosAccess
}

type passwordRecord struct {
	Digest  string   `json:"digest"`
	History []string `json:"history,omitempty"`
}

type securityState struct {
	pendingACL       []pendingACL
	Roles            map[string]*Role
	RoleOrder        []string
	Users            map[string]*securitypb.User
	UserOrder        []string
	Assignments      map[string]map[string]bool
	Policy           *securitypb.PasswordPolicy
	IPFilters        []*securitypb.IPFilter
	TrustedIPFilters []*securitypb.IPFilter
	Passwords        map[string]passwordRecord
	FailedLogins     map[string]int64
	AdminFixtureUID  string
	RaceNext         bool
	// Stuck — застревание SecurityManager (ПС-1 приёмки 3.2, ngp-ответы-3.2.md, раздел 17): каждый
	// ChangeConfig безопасности — INTERNAL до записи, пока SetGlobalPermissions не изменит права роли.
	Stuck bool
	// ApplyThenFailNext — следующий ChangeConfig безопасности записывается, но отвечает INTERNAL:
	// общий INTERNAL NGP не доказывает, что запись не применилась (ngp-ответы-3.2.md, 17.2).
	ApplyThenFailNext bool
	HoldBetween       bool
	HoldWaiting       bool
	HoldRelease       chan struct{}
}

func newSecurityState() *securityState {
	return &securityState{
		Roles: map[string]*Role{}, Users: map[string]*securitypb.User{}, Assignments: map[string]map[string]bool{},
		Passwords: map[string]passwordRecord{}, FailedLogins: map[string]int64{},
		Policy: &securitypb.PasswordPolicy{
			PolicyName: "Default", Guid: "00000000-0000-0000-0000-000000000000",
			MinimumPasswordLength: 8, ComplexityRequirements: securitypb.PasswordPolicy_PASSWORD,
			AllowRememberMeFeature: wrapperspb.Bool(true),
		},
	}
}

// fixtureComplexity — сложность пароля NGP по справочнику набора (В-142): буква, цифра и «не логин» —
// LOGIN_AND_PASSWORD, буква и цифра — PASSWORD, иначе NONE.
func fixtureComplexity(p *FixturePasswordPolicy) securitypb.PasswordPolicy_EComplexityRequirements {
	switch {
	case p.Letter && p.Digit && p.NotLogin:
		return securitypb.PasswordPolicy_LOGIN_AND_PASSWORD
	case p.Letter && p.Digit:
		return securitypb.PasswordPolicy_PASSWORD
	}
	return securitypb.PasswordPolicy_NONE
}

func (s *Server) resetSecurityLocked(st *Store) {
	if s.security != nil && s.security.HoldRelease != nil {
		close(s.security.HoldRelease)
		s.security.HoldRelease = nil
	}
	sec := newSecurityState()
	if st != nil {
		sec.AdminFixtureUID = st.AdminFixtureRoleID
		if p := st.PasswordPolicy; p != nil {
			sec.Policy.MinimumPasswordLength = p.MinLength
			sec.Policy.ComplexityRequirements = fixtureComplexity(p)
		}
		for _, role := range st.Roles {
			sec.Roles[role.Descriptor.GetIndex()] = cloneSecurityRole(&role)
			sec.RoleOrder = append(sec.RoleOrder, role.Descriptor.GetIndex())
		}
		for _, user := range st.Users {
			u := securityUser(user)
			sec.Users[u.GetIndex()] = u
			sec.UserOrder = append(sec.UserOrder, u.GetIndex())
			for _, roleID := range user.RoleIDs {
				sec.addAssignment(u.GetIndex(), roleID)
			}
		}
	}
	// NGP: ../ngp.axxon/CIS/SecurityManager/ConfigurationImpl.cpp:846-863 — встроенная роль есть всегда.
	if sec.Roles[builtinAdminRole] == nil {
		sec.Roles[builtinAdminRole] = &Role{
			Descriptor: &securitypb.Role{Index: builtinAdminRole, Name: "admin"},
			Folders:    map[string]*securitypb.GroupPermissions{}, Objects: map[string]*securitypb.ObjectsPermissions{},
			ObjectNodes: map[string]string{}, Macros: map[string]securitypb.EMacrosAccess{},
			Global: &securitypb.GlobalPermissions{
				UnrestrictedAccess: securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES,
				FeatureAccess: []securitypb.EFeatureAccess{
					securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP,
					securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP,
					securitypb.EFeatureAccess_FEATURE_ACCESS_EXPORT,
					securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_UNPROTECTED_EXPORT,
					securitypb.EFeatureAccess_FEATURE_ACCESS_ALLOW_SHOW_PRIVACY_VIDEO_IN_ARCHIVE,
				},
				UserRightsSetupAccess: securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL,
			},
		}
		sec.RoleOrder = append(sec.RoleOrder, builtinAdminRole)
	}
	knownLogin := map[string]bool{}
	optionLogins := map[string]bool{}
	for _, user := range s.opts.Users {
		optionLogins[user.Login] = true
	}
	for _, u := range sec.Users {
		knownLogin[u.GetLogin()] = true
		if (len(stRoles(st)) == 0 || optionLogins[u.GetLogin()]) && len(sec.Assignments[u.GetIndex()]) == 0 {
			sec.addAssignment(u.GetIndex(), builtinAdminRole)
		}
	}
	if st == nil || len(st.Users) > 0 || len(st.Roles) > 0 {
		for _, user := range s.opts.Users {
			if knownLogin[user.Login] {
				continue
			}
			u := securityUser(user)
			sec.Users[u.GetIndex()] = u
			sec.UserOrder = append(sec.UserOrder, u.GetIndex())
			sec.addAssignment(u.GetIndex(), builtinAdminRole)
			knownLogin[u.GetLogin()] = true
		}
	}
	s.security = sec
	for id := range sec.Users {
		sec.Passwords[id] = passwordRecord{Digest: passwordDigest(s.passwordForID(id))}
	}
	s.syncLegacyUsersLocked()
}

func stRoles(st *Store) []Role {
	if st == nil {
		return nil
	}
	return st.Roles
}

func securityUser(user User) *securitypb.User {
	u := &securitypb.User{
		Index: user.ID, Login: user.Login, Name: user.Name, Email: user.Email,
		Enabled: user.Enabled, DateExpires: user.DateExpires, LockedTill: user.LockedTill,
	}
	if user.WebSessions != 0 || user.MobileSessions != 0 {
		u.Restrictions = &securitypb.ConnectionRestrictions{WebCount: user.WebSessions, MobileCount: user.MobileSessions}
	}
	return u
}

func legacyUser(u *securitypb.User) User {
	user := User{
		ID: u.GetIndex(), Login: u.GetLogin(), Name: u.GetName(), Email: u.GetEmail(),
		Enabled: u.GetEnabled(), DateExpires: u.GetDateExpires(), LockedTill: u.GetLockedTill(),
	}
	if r := u.GetRestrictions(); r != nil {
		user.WebSessions, user.MobileSessions = r.GetWebCount(), r.GetMobileCount()
	}
	return user
}

func (s *Server) syncLegacyUsersLocked() {
	s.users = s.users[:0]
	if s.security == nil {
		return
	}
	for _, id := range s.security.UserOrder {
		if u := s.security.Users[id]; u != nil {
			s.users = append(s.users, legacyUser(u))
		}
	}
}

func (s *Server) passwordForID(id string) string {
	login := ""
	if s.security != nil && s.security.Users[id] != nil {
		login = s.security.Users[id].GetLogin()
	} else {
		for _, u := range s.users {
			if u.ID == id {
				login = u.Login
				break
			}
		}
	}
	if password, ok := s.opts.Passwords[login]; ok {
		return password
	}
	return s.opts.Password
}

// NGP: ../ngp.axxon/CIS/SecurityManagerCommon/src/PasswordEncoder.cpp:29-51 и
// ../ngp.axxon/CIS/SecurityManager/ShadowAuthBackend.cpp:548-572 — наружу и в пакете хранится производное значение.
// Подделка использует SHA-256 вместо bcrypt: точный формат хэша для поведения RPC не нужен.
func passwordDigest(password string) string {
	digest := sha256.Sum256([]byte("fakengp-password\x00" + password))
	return hex.EncodeToString(digest[:])
}

func cloneSecurityRole(role *Role) *Role {
	if role == nil {
		return nil
	}
	clone := &Role{ObjectNodes: map[string]string{}}
	if role.Descriptor != nil {
		clone.Descriptor = proto.Clone(role.Descriptor).(*securitypb.Role)
	}
	if role.Global != nil {
		clone.Global = proto.Clone(role.Global).(*securitypb.GlobalPermissions)
	}
	clone.Folders = cloneMap(role.Folders)
	clone.Objects = cloneMap(role.Objects)
	for id, node := range role.ObjectNodes {
		clone.ObjectNodes[id] = node
	}
	clone.Macros = map[string]securitypb.EMacrosAccess{}
	for id, access := range role.Macros {
		clone.Macros[id] = access
	}
	return clone
}

func cloneMap[K comparable, V proto.Message](source map[K]V) map[K]V {
	if len(source) == 0 {
		return map[K]V{}
	}
	result := make(map[K]V, len(source))
	for key, value := range source {
		result[key] = proto.Clone(value).(V)
	}
	return result
}

func cloneProto[M proto.Message](message M) M {
	return proto.Clone(message).(M)
}

func (sec *securityState) roleIDs(userID string) []string {
	ids := make([]string, 0, len(sec.Assignments[userID]))
	for id := range sec.Assignments[userID] {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (sec *securityState) addAssignment(userID, roleID string) {
	if sec.Assignments[userID] == nil {
		sec.Assignments[userID] = map[string]bool{}
	}
	sec.Assignments[userID][roleID] = true
}

func (sec *securityState) removeAssignment(userID, roleID string) {
	delete(sec.Assignments[userID], roleID)
	if len(sec.Assignments[userID]) == 0 {
		delete(sec.Assignments, userID)
	}
}

func (s *Server) callerToken(ctx context.Context) (token, bool) {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(authTokenName)
	if len(values) != 1 {
		return token{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	caller, ok := s.tokenLocked(values[0])
	// Роли из заголовка принимаются только от пересылки реплики (controlInternalSecurity):
	// клиент gRPC не должен подменять свои роли.
	if forwarded := md.Get("x-fakengp-role-ids"); securityBypassed(ctx) && len(forwarded) == 1 && forwarded[0] != "" {
		caller.roleIDs = strings.Split(forwarded[0], ",")
		return caller, true
	}
	return caller, ok
}

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:1245-1255 —
// unrestricted_access даёт любое глобальное право.
func (sec *securityState) unrestricted(roleIDs []string) bool {
	for _, id := range roleIDs {
		if role := sec.Roles[id]; role != nil && role.Global.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			return true
		}
	}
	return false
}

func (sec *securityState) rightsSetup(roleIDs []string) securitypb.EUserRightsSetupAccess {
	if sec.unrestricted(roleIDs) {
		return securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL
	}
	result := securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_NO
	for _, id := range roleIDs {
		role := sec.Roles[id]
		if role == nil {
			continue
		}
		// NGP: ../ngp.axxon/BL/NativeBL/PermissionsIO.cpp:831-849 — устаревший USERS_RIGHTS_SETUP соответствует ALL.
		for _, feature := range role.Global.GetFeatureAccess() {
			if feature == securitypb.EFeatureAccess_FEATURE_ACCESS_USERS_RIGHTS_SETUP {
				return securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL
			}
		}
		if role.Global.GetUserRightsSetupAccess() > result {
			result = role.Global.GetUserRightsSetupAccess()
		}
	}
	return result
}

func (s *Server) ensureRightsSetup(ctx context.Context, minimum securitypb.EUserRightsSetupAccess) error {
	if securityBypassed(ctx) {
		return nil
	}
	caller, ok := s.callerToken(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "invalid token")
	}
	s.mu.Lock()
	rights := s.security.rightsSetup(caller.roleIDs)
	s.mu.Unlock()
	if rights < minimum {
		// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3142-3152 — отказ прав PERMISSION_DENIED.
		return status.Error(codes.PermissionDenied, "Permission denied")
	}
	return nil
}

func (s *Server) callerRoles(ctx context.Context) []string {
	caller, ok := s.callerToken(ctx)
	if !ok {
		// Прямые вызовы методов Server в тестах идут без gRPC-перехватчика; раньше они не требовали токена.
		return []string{builtinAdminRole}
	}
	return append([]string(nil), caller.roleIDs...)
}

func pageBounds(size int32, token string, count int) (int, int, string, error) {
	if size <= 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:3462,3499 — размер по умолчанию 100.
		size = 100
	}
	start := 0
	if token != "" {
		parsed, err := strconv.Atoi(token)
		if err != nil || parsed < 0 || parsed > count {
			return 0, 0, "", status.Error(codes.InvalidArgument, "invalid page_token")
		}
		start = parsed
	}
	end := min(start+int(size), count)
	next := ""
	if end < count {
		next = strconv.Itoa(end)
	}
	return start, end, next, nil
}

func (s *Server) ListRoles(ctx context.Context, req *securitypb.ListRolesRequest) (*securitypb.ListRolesResponse, error) {
	resp := &securitypb.ListRolesResponse{}
	if forwarded, err := s.forwardSecurity(ctx, "list-roles", req, resp); forwarded {
		return resp, err
	}
	if err := s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY); err != nil {
		return nil, err
	}
	roles := s.callerRoles(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	start, end, next, err := pageBounds(req.GetPageSize(), req.GetPageToken(), len(s.security.RoleOrder))
	if err != nil {
		return nil, err
	}
	resp.NextPageToken = next
	showAdmin := s.security.unrestricted(roles)
	for _, id := range s.security.RoleOrder[start:end] {
		role := s.security.Roles[id]
		if id == builtinAdminRole && !showAdmin {
			// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4658-4667 — неадминистратору роль с unrestricted скрывается.
			continue
		}
		resp.Roles = append(resp.Roles, cloneProto(role.Descriptor))
	}
	return resp, nil
}

func (ss securityServer) ListRoles(ctx context.Context, req *securitypb.ListRolesRequest) (*securitypb.ListRolesResponse, error) {
	return ss.s.ListRoles(ctx, req)
}

func (s *Server) ListUsers(ctx context.Context, req *securitypb.ListUsersRequest) (*securitypb.ListUsersResponse, error) {
	resp := &securitypb.ListUsersResponse{}
	if forwarded, err := s.forwardSecurity(ctx, "list-users", req, resp); forwarded {
		return resp, err
	}
	if err := s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	roles := s.callerRoles(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.security.UserOrder))
	for _, id := range s.security.UserOrder {
		if len(req.GetRoleIds()) > 0 && !s.security.hasAnyAssignment(id, req.GetRoleIds()) {
			continue
		}
		if !s.security.unrestricted(roles) && s.security.userHasUnrestricted(id) {
			// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:4641-4655 — учётки администраторов скрыты от неадминистратора.
			continue
		}
		ids = append(ids, id)
	}
	start, end, next, err := pageBounds(req.GetPageSize(), req.GetPageToken(), len(ids))
	if err != nil {
		return nil, err
	}
	resp.NextPageToken = next
	for _, id := range ids[start:end] {
		resp.Users = append(resp.Users, cloneProto(s.security.Users[id]))
		for roleID := range s.security.Assignments[id] {
			resp.UserAssignments = append(resp.UserAssignments, &securitypb.UserAssignment{UserId: id, RoleId: roleID})
		}
	}
	sort.Slice(resp.UserAssignments, func(i, j int) bool {
		a, b := resp.UserAssignments[i], resp.UserAssignments[j]
		if a.GetUserId() == b.GetUserId() {
			return a.GetRoleId() < b.GetRoleId()
		}
		return a.GetUserId() < b.GetUserId()
	})
	return resp, nil
}

func (sec *securityState) hasAnyAssignment(userID string, roleIDs []string) bool {
	for _, id := range roleIDs {
		if sec.Assignments[userID][id] {
			return true
		}
	}
	return false
}

func (sec *securityState) userHasUnrestricted(userID string) bool {
	for roleID := range sec.Assignments[userID] {
		if role := sec.Roles[roleID]; role != nil && role.Global.GetUnrestrictedAccess() == securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES {
			return true
		}
	}
	return false
}

func (s *Server) GetPolicies(ctx context.Context, req *securitypb.GetPoliciesRequest) (*securitypb.GetPoliciesResponse, error) {
	resp := &securitypb.GetPoliciesResponse{}
	if forwarded, err := s.forwardSecurity(ctx, "get-policies", req, resp); forwarded {
		return resp, err
	}
	if err := s.ensureRightsSetup(ctx, securitypb.EUserRightsSetupAccess_USER_RIGHTS_SETUP_ACCESS_ALL); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	resp.PwdPolicy = []*securitypb.PasswordPolicy{cloneProto(s.security.Policy)}
	for _, filter := range s.security.IPFilters {
		resp.IpFilters = append(resp.IpFilters, cloneProto(filter))
	}
	for _, filter := range s.security.TrustedIPFilters {
		resp.TrustedIpList = append(resp.TrustedIpList, cloneProto(filter))
	}
	return resp, nil
}

func (ss securityServer) GetPolicies(ctx context.Context, req *securitypb.GetPoliciesRequest) (*securitypb.GetPoliciesResponse, error) {
	return ss.s.GetPolicies(ctx, req)
}

func newUUID() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	value[6] = value[6]&0x0f | 0x40
	value[8] = value[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

func scheduleUUID(code int) string {
	if code == 0 {
		return ""
	}
	// UNVERIFIED: таблицы расписаний в подделке нет; коды 1 и 2 получают стабильные UUID по кодy (П-С-111).
	digest := sha256.Sum256([]byte(fmt.Sprintf("login-schedule:%d", code)))
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", digest[0:4], digest[4:6], digest[6:8], digest[8:10], digest[10:16])
}

func dateExpires(value string) string {
	if value == "" {
		return ""
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return value
	}
	// NGP: ../ngp.axxon/BL/NativeBL/SecurityService.cpp:586-615 — даты отдаются boost ISO-строкой.
	return parsed.Format(expiresAtLayout)
}

// lockedTill переводит lockedUntil набора (RFC 3339) в locked_till NGP. NGP хранит Unix-секунды UTC и
// отдаёт их boost ISO-строкой (../ngp.axxon/BL/NativeBL/SecurityService.cpp:425-449); пусто — не заблокирован.
// lockedTill — locked_till NGP по lockedUntil набора, сдвинутому на shift; срок без конца
// (9999-12-31T23:59:59Z) не сдвигается.
func lockedTill(value string, shift time.Duration) string {
	if value == "" {
		return ""
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return value
	}
	if parsed.Year() < 9999 {
		parsed = parsed.Add(shift)
	}
	return parsed.UTC().Format(expiresAtLayout)
}

func globalFixtureAccess(unrestricted bool, features []string, ur, maps, alert, bookmark string, depth uint64) *securitypb.GlobalPermissions {
	access := &securitypb.GlobalPermissions{
		MapsAccess:              securitypb.EMapAccess(securitypb.EMapAccess_value[mapNames[maps]]),
		AlertAccess:             securitypb.EAlertAccess(securitypb.EAlertAccess_value[mapNames["alert:"+alert]]),
		BookmarkAccess:          securitypb.EBookmarkAccess(securitypb.EBookmarkAccess_value[mapNames["bookmark:"+bookmark]]),
		UserRightsSetupAccess:   securitypb.EUserRightsSetupAccess(securitypb.EUserRightsSetupAccess_value[mapNames["ur:"+ur]]),
		ArchiveViewRestrictions: &securitypb.ArchiveViewRestrictions{DepthHours: wrapperspb.UInt64(depth)},
	}
	if unrestricted {
		access.UnrestrictedAccess = securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_YES
	} else {
		access.UnrestrictedAccess = securitypb.EUnrestrictedAccess_UNRESTRICTED_ACCESS_NO
	}
	for _, feature := range features {
		if value, ok := securitypb.EFeatureAccess_value["FEATURE_ACCESS_"+feature]; ok {
			access.FeatureAccess = append(access.FeatureAccess, securitypb.EFeatureAccess(value))
		}
	}
	return access
}

var mapNames = map[string]string{
	"FORBID": "MAP_ACCESS_FORBID", "VIEW": "MAP_ACCESS_VIEW_ONLY", "SCALE": "MAP_ACCESS_VIEW_SCALE", "FULL": "MAP_ACCESS_FULL",
	"alert:FORBID": "ALERT_ACCESS_FORBID", "alert:VIEW": "ALERT_ACCESS_VIEW_ONLY", "alert:FULL": "ALERT_ACCESS_FULL",
	"bookmark:NO": "BOOKMARK_ACCESS_NO", "bookmark:CREATE": "BOOKMARK_ACCESS_CREATE", "bookmark:PROTECT": "BOOKMARK_ACCESS_CREATE_PROTECT", "bookmark:EDIT": "BOOKMARK_ACCESS_CREATE_PROTECT_EDIT_DELETE",
	"ur:NO": "USER_RIGHTS_SETUP_ACCESS_NO", "ur:DEV": "USER_RIGHTS_SETUP_ACCESS_DEVICES_RIGHTS_ONLY", "ur:ALL": "USER_RIGHTS_SETUP_ACCESS_ALL",
}

func cameraAccess(value string) securitypb.ECameraAccess {
	return securitypb.ECameraAccess(securitypb.ECameraAccess_value[map[string]string{
		"FORBID": "CAMERA_ACCESS_FORBID", "ONLY_ARCHIVE": "CAMERA_ACCESS_ONLY_ARCHIVE", "MON_PROT": "CAMERA_ACCESS_MONITORING_ON_PROTECTION",
		"MON": "CAMERA_ACCESS_MONITORING", "ARCHIVE": "CAMERA_ACCESS_ARCHIVE", "ARCH_MANAGE": "CAMERA_ACCESS_MONITORING_ARCHIVE_MANAGE", "FULL": "CAMERA_ACCESS_FULL",
	}[value]])
}

func microphoneAccess(value string) securitypb.EMicrophoneAccess {
	return securitypb.EMicrophoneAccess(securitypb.EMicrophoneAccess_value[map[string]string{
		"FORBID": "MICROPHONE_ACCESS_FORBID", "MON": "MICROPHONE_ACCESS_MONITORING", "FULL": "MICROPHONE_ACCESS_FULL",
	}[value]])
}

func archiveAccess(value string) securitypb.EArchiveAccess {
	return securitypb.EArchiveAccess(securitypb.EArchiveAccess_value["ARCHIVE_ACCESS_"+value])
}

func acfaAccess(value string) securitypb.EAcfaAccess {
	return securitypb.EAcfaAccess(securitypb.EAcfaAccess_value[map[string]string{
		"FORBID": "ACFA_ACCESS_FORBID", "VIEW": "ACFA_ACCESS_VIEW", "MANAGE": "ACFA_ACCESS_VIEW_MANAGE", "CONF": "ACFA_ACCESS_VIEW_MANAGE_CONFIGURE",
	}[value]])
}

func videowallAccess(value string) securitypb.EVideowallAccess {
	return securitypb.EVideowallAccess(securitypb.EVideowallAccess_value["VIDEOWALL_ACCESS_"+value])
}

func pluginAccess(value string) securitypb.EPluginAccess {
	return securitypb.EPluginAccess(securitypb.EPluginAccess_value[map[string]string{
		"FORBID": "PLUGIN_ACCESS_FORBID", "READ": "PLUGIN_ACCESS_READ", "WRITE": "PLUGIN_ACCESS_WRITE",
	}[value]])
}

func macroAccess(value string) securitypb.EMacrosAccess {
	return securitypb.EMacrosAccess(securitypb.EMacrosAccess_value["MACROS_ACCESS_"+value])
}

func groupFixtureAccess(values map[string]string) *securitypb.GroupPermissions {
	access := &securitypb.GroupPermissions{}
	if value := values["cam"]; value != "" {
		access.CameraAccess = cameraAccess(value)
	}
	if value := values["mic"]; value != "" {
		access.MicrophoneAccess = microphoneAccess(value)
	}
	if value := values["acfa"]; value != "" {
		access.AcfaAccess = acfaAccess(value)
	}
	return access
}

func objectFixtureAccess(values map[string]string) *securitypb.ObjectsPermissions {
	access := &securitypb.ObjectsPermissions{}
	if value := values["cam"]; value != "" {
		access.CameraAccess = map[string]securitypb.ECameraAccess{"": cameraAccess(value)}
	}
	if value := values["mic"]; value != "" {
		access.MicrophoneAccess = map[string]securitypb.EMicrophoneAccess{"": microphoneAccess(value)}
	}
	if value := values["arch"]; value != "" {
		access.ArchiveAccess = map[string]securitypb.EArchiveAccess{"": archiveAccess(value)}
	}
	if value := values["acfa"]; value != "" {
		access.AcfaAccess = map[string]securitypb.EAcfaAccess{"": acfaAccess(value)}
	}
	if value := values["vw"]; value != "" {
		access.VideowallAccess = map[string]securitypb.EVideowallAccess{"": videowallAccess(value)}
	}
	if value := values["plug"]; value != "" {
		access.PluginAccess = map[string]securitypb.EPluginAccess{"": pluginAccess(value)}
	}
	return access
}

func keyObjectPermission(access *securitypb.ObjectsPermissions, id string) *securitypb.ObjectsPermissions {
	if access == nil {
		return nil
	}
	result := &securitypb.ObjectsPermissions{}
	for key, value := range access.GetCameraAccess() {
		if key == "" {
			result.CameraAccess = map[string]securitypb.ECameraAccess{id: value}
		} else {
			result.CameraAccess = map[string]securitypb.ECameraAccess{key: value}
		}
	}
	for key, value := range access.GetMicrophoneAccess() {
		result.MicrophoneAccess = map[string]securitypb.EMicrophoneAccess{id: value}
		_ = key
	}
	for key, value := range access.GetTelemetryPriority() {
		result.TelemetryPriority = map[string]securitypb.ETelemetryPriority{id: value}
		_ = key
	}
	for key, value := range access.GetArchiveAccess() {
		result.ArchiveAccess = map[string]securitypb.EArchiveAccess{id: value}
		_ = key
	}
	for key, value := range access.GetAcfaAccess() {
		result.AcfaAccess = map[string]securitypb.EAcfaAccess{id: value}
		_ = key
	}
	for key, value := range access.GetVideowallAccess() {
		result.VideowallAccess = map[string]securitypb.EVideowallAccess{id: value}
		_ = key
	}
	for key, value := range access.GetPluginAccess() {
		result.PluginAccess = map[string]securitypb.EPluginAccess{id: value}
		_ = key
	}
	return result
}

func nodeForFixtureObject(st *Store, id string) string {
	id = trimObjectPrefix(id)
	for _, camera := range st.Cameras {
		if camera.VideoAP == id {
			return camera.NodeUID
		}
	}
	for _, storage := range st.Storages {
		if storage.UID == id {
			return storage.NodeUID
		}
	}
	if node, found := strings.CutSuffix(strings.TrimPrefix(id, "hosts/"), videowallCoordinatorSuffix); found {
		return node
	}
	// В наборе vw:<uid сервера> описывает видеостену на этом узле.
	return id
}

// Видеостена узла в ACL NGP — hosts/<узел>/VideowallCoordinator.0/Coordinator
// (../ngp.axxon/BL/NativeBL/VideowallService.cpp:27-30).
const videowallCoordinatorSuffix = "/VideowallCoordinator.0/Coordinator"

func videowallCoordinator(node string) string {
	return "hosts/" + node + videowallCoordinatorSuffix
}

// checkObjectNames повторяет разбор CObjectName в NGP: id без объекта под узлом («hosts/Node1»)
// NGP отклоняет как Internal «Can not parse name»
// (../ngp.axxon/BL/NativeBL/SecurityService.cpp:1540-1543, ../ngp.axxon/Primitives/CorbaHelpers/include/CorbaHelpers/ObjectName.h:553).
// Проверяются только id видеостен: остальные объекты набора подделка адресует uid набора.
func checkObjectNames(ids []string) error {
	for _, id := range ids {
		parts := strings.Split(id, "/")
		if len(parts) < 3 || parts[0] != "hosts" || parts[1] == "" || parts[2] == "" {
			return status.Error(codes.Internal, "Can not parse name")
		}
	}
	return nil
}

func trimObjectPrefix(id string) string {
	if _, rest, found := strings.Cut(id, ":"); found {
		return rest
	}
	return id
}

// NGP: docs/dev-notes/ngp-ответы-3.2.md:396-456 — отображение роли контракта на Role и ACL.
func (st *Store) loadAccessRoles(fixtures []fixtureRole) {
	for _, fixture := range fixtures {
		id := fixture.ID
		if fixture.Global.Unrestricted {
			// Решение В-136: роль unr набора заменяет встроенную роль с фиксированным UUID.
			id = builtinAdminRole
		}
		descriptor := &securitypb.Role{
			Index: id, Name: fixture.Name, Comment: fixture.Comment, TimezoneId: scheduleUUID(fixture.LoginSchedule),
		}
		if fixture.Supervision.RoleID != nil {
			if fixture.Supervision.Login {
				descriptor.Supervisor = *fixture.Supervision.RoleID
			}
			if fixture.Supervision.Export {
				descriptor.ExportSupervisor = *fixture.Supervision.RoleID
			}
		}
		global := globalFixtureAccess(fixture.Global.Unrestricted, fixture.Global.Features, fixture.Global.UR,
			fixture.Global.Map, fixture.Global.Alert, fixture.Global.Bookmark, fixture.Global.Depth)
		global.DefaultCameraAccess = cameraAccess(fixture.KindAccess["cam"])
		global.DefaultMicrophoneAccess = microphoneAccess(fixture.KindAccess["mic"])
		global.DefaultArchiveAccess = archiveAccess(fixture.KindAccess["arch"])
		global.DefaultAcfaAccess = acfaAccess(fixture.KindAccess["acfa"])
		global.DefaultVideowallAccess = videowallAccess(fixture.KindAccess["vw"])
		global.DefaultPluginAccess = pluginAccess(fixture.KindAccess["plug"])
		global.DefaultMacrosAccess = macroAccess(fixture.KindAccess["macro"])
		role := &Role{
			Descriptor: descriptor, Global: global,
			Folders: map[string]*securitypb.GroupPermissions{}, Objects: map[string]*securitypb.ObjectsPermissions{},
			ObjectNodes: map[string]string{}, Macros: map[string]securitypb.EMacrosAccess{},
		}
		for groupID, values := range fixture.FolderAccess {
			role.Folders[groupID] = groupFixtureAccess(values)
		}
		for objectID, values := range fixture.ObjectAccess {
			if macroID, found := strings.CutPrefix(objectID, "macro:"); found {
				role.Macros[macroID] = macroAccess(values["macro"])
				continue
			}
			id := trimObjectPrefix(objectID)
			if server, found := strings.CutPrefix(objectID, "vw:"); found {
				// vw:<uid сервера> набора — координатор видеостены узла в ACL NGP.
				id = videowallCoordinator(server)
			}
			role.Objects[id] = keyObjectPermission(objectFixtureAccess(values), id)
			role.ObjectNodes[id] = nodeForFixtureObject(st, objectID)
		}
		st.Roles = append(st.Roles, *role)
	}
}
