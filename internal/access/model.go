package access

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Role — строка роли в ответе getAccess.
type Role struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Comment       string `json:"comment"`
	LoginSchedule int    `json:"loginSchedule"`
	Supervision   struct {
		RoleID *string `json:"roleId"`
		Login  bool    `json:"login"`
		Export bool    `json:"export"`
	} `json:"supervision"`
	Global struct {
		Unr   bool            `json:"unr"`
		Feat  []string        `json:"feat"`
		UR    string          `json:"ur"`
		Map   string          `json:"map"`
		Alert string          `json:"alert"`
		BM    string          `json:"bm"`
		Depth uint64          `json:"depth"`
		Restr map[string]bool `json:"restr"`
	} `json:"global"`
	KindAccess        map[string]string            `json:"kindAccess"`
	FolderAccess      map[string]map[string]string `json:"folderAccess"`
	ObjectAccessCount int                          `json:"objectAccessCount"`
	Spread            []RoleSpread                 `json:"spread,omitempty"`
}

// User — пользователь контракта в listAccessUsers.
type User struct {
	ID              string            `json:"id"`
	Login           string            `json:"login"`
	Name            string            `json:"name"`
	Email           string            `json:"email"`
	Enabled         bool              `json:"enabled"`
	RoleIDs         []string          `json:"roleIds"`
	RoleUntil       map[string]string `json:"roleUntil"`
	LastLoginDate   *string           `json:"lastLoginDate"`
	ExpiresDate     *string           `json:"expiresDate"`
	CreatedDate     string            `json:"createdDate,omitempty"`
	WebSessions     int32             `json:"webSessions"`
	MobileSessions  int32             `json:"mobileSessions"`
	CatalogID       *string           `json:"catalogId"`
	HasPassword     bool              `json:"hasPassword"`
	PasswordByAdmin bool              `json:"passwordByAdmin"`
	LockedUntil     *string           `json:"lockedUntil"`
}

// RoleObject — одна строка objectAccess роли.
type RoleObject struct {
	ObjectID string            `json:"objectId"`
	Levels   map[string]string `json:"levels"`
}

type securityModel struct {
	roles       []ngp.Role
	users       []ngp.User
	assignments []ngp.UserAssignment
	policies    ngp.Policies
	policyExtra PolicyExtra
	global      map[string]ngp.GlobalPermissions
	folders     map[string]map[string]ngp.GroupPermissions
	objects     map[string][]RoleObject
	macroUID    map[string]string
	roleUID     map[string]string
	ngpRoleUID  map[string]string
	idx         *index.Index
	log         *slog.Logger
}

func (s *Service) readModel(ctx context.Context, idx *index.Index) (*securityModel, error) {
	roles, err := s.security.Roles(ctx)
	if err != nil {
		return nil, fmt.Errorf("роли: %w", err)
	}
	slices.SortFunc(roles, func(a, b ngp.Role) int { return strings.Compare(a.ID, b.ID) })
	m := &securityModel{roles: roles, global: map[string]ngp.GlobalPermissions{}, folders: map[string]map[string]ngp.GroupPermissions{}, objects: map[string][]RoleObject{}, macroUID: map[string]string{}, idx: idx, log: s.Log}
	if err := m.readRoleMap(ctx, s.kv); err != nil {
		return nil, err
	}
	roleIDs := make([]string, 0, len(roles))
	for _, role := range roles {
		roleIDs = append(roleIDs, role.ID)
	}
	m.global, err = s.security.GlobalPermissions(ctx, roleIDs)
	if err != nil {
		return nil, fmt.Errorf("глобальные права: %w", err)
	}
	m.policies, err = s.security.Policies(ctx)
	if err != nil {
		return nil, fmt.Errorf("политика: %w", err)
	}
	if m.policyExtra, _, err = s.readPolicyExtra(ctx); err != nil {
		return nil, fmt.Errorf("политика бакенда: %w", err)
	}
	users, assignments, err := readAllUsers(ctx, s.security)
	if err != nil {
		return nil, fmt.Errorf("пользователи: %w", err)
	}
	m.users, m.assignments = users, assignments
	requests := objectRequests(idx)
	if len(requests) > 0 {
		nodes, err := s.security.EnumerateNodes(ctx)
		if err != nil {
			return nil, err
		}
		ctx = ngp.WithNodeSnapshot(ctx, nodes)
	}
	if err := s.readRoleRights(ctx, roles, requests, m); err != nil {
		return nil, err
	}
	return m, nil
}

type roleRightsResult struct {
	roleID   string
	folders  map[string]ngp.GroupPermissions
	objects  []RoleObject
	macroUID map[string]string
	err      error
}

func (s *Service) readRoleRights(ctx context.Context, roles []ngp.Role, requests map[string]ngp.ObjectIDs, m *securityModel) error {
	if len(roles) == 0 {
		return nil
	}
	tasks := make(chan ngp.Role, len(roles))
	results := make(chan roleRightsResult, len(roles))
	workers := min(9, len(roles))
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for role := range tasks {
				result := roleRightsResult{roleID: role.ID, macroUID: map[string]string{}}
				result.folders, result.err = s.security.GroupsPermissions(ctx, role.ID)
				if result.err == nil {
					result.objects, result.err = s.readRoleObjects(ctx, role.ID, requests, m.objectUID, result.macroUID)
				}
				results <- result
			}
		}()
	}
	for _, role := range roles {
		tasks <- role
	}
	close(tasks)
	wg.Wait()
	close(results)
	byRole := map[string]roleRightsResult{}
	for result := range results {
		byRole[result.roleID] = result
	}
	for _, role := range roles {
		result := byRole[role.ID]
		if result.err != nil {
			return result.err
		}
		m.folders[role.ID], m.objects[role.ID] = result.folders, result.objects
		for id, native := range result.macroUID {
			m.macroUID[id] = native
		}
	}
	return nil
}

func readAllUsers(ctx context.Context, security Security) ([]ngp.User, []ngp.UserAssignment, error) {
	var users []ngp.User
	var assignments []ngp.UserAssignment
	token := ""
	for range 10000 {
		page, err := security.Users(ctx, ngp.UserPage{PageSize: 500, PageToken: token})
		if err != nil {
			return nil, nil, err
		}
		users = append(users, page.Users...)
		assignments = append(assignments, page.Assignments...)
		if page.NextPageToken == "" {
			break
		}
		if page.NextPageToken == token {
			return nil, nil, fmt.Errorf("access: ListUsers зациклил страницы")
		}
		token = page.NextPageToken
	}
	slices.SortFunc(users, func(a, b ngp.User) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(assignments, func(a, b ngp.UserAssignment) int {
		if a.UserID != b.UserID {
			return strings.Compare(a.UserID, b.UserID)
		}
		return strings.Compare(a.RoleID, b.RoleID)
	})
	return users, assignments, nil
}

func (m *securityModel) readRoleMap(ctx context.Context, kv KV) error {
	records, err := kv.KVGet(ctx, []ngp.KVRecord{{Key: RolesMapKey}}, false)
	if err != nil {
		return err
	}
	m.roleUID, m.ngpRoleUID = map[string]string{}, map[string]string{}
	if len(records) == 0 || records[0].Revision == "" {
		return nil
	}
	var value RolesMap
	if err := json.Unmarshal(records[0].Value, &value); err != nil || value.V != recordVersion {
		return fmt.Errorf("access: запись %s незнакомого формата", RolesMapKey)
	}
	for fixture, native := range value.Roles {
		m.ngpRoleUID[fixture] = native
		m.roleUID[native] = fixture
	}
	return nil
}

func (m *securityModel) roleID(native string) string {
	if id := m.roleUID[native]; id != "" {
		return id
	}
	return native
}

func (m *securityModel) nativeRoleID(contract string) string {
	if id := m.ngpRoleUID[contract]; id != "" {
		return id
	}
	return contract
}

func (m *securityModel) contractRole(native ngp.Role, objects []RoleObject) Role {
	var out Role
	out.ID, out.Name, out.Comment = m.roleID(native.ID), native.Name, native.Comment
	out.LoginSchedule = scheduleCode(native.TimezoneID, m.log, out.ID)
	supervisor, exportSupervisor := m.roleID(native.Supervisor), m.roleID(native.ExportSupervisor)
	if supervisor != "" && exportSupervisor != "" && supervisor != exportSupervisor {
		m.log.Warn("модель прав: у роли разные надзоры входа и выгрузки", "role_id", out.ID, "supervisor_role_id", supervisor)
	}
	if supervisor != "" {
		out.Supervision.RoleID = &supervisor
		out.Supervision.Login = true
	}
	if exportSupervisor != "" {
		if out.Supervision.RoleID == nil {
			out.Supervision.RoleID = &exportSupervisor
		}
		out.Supervision.Export = true
	}
	permissions := m.global[native.ID]
	out.Global.Unr = native.ID == BuiltinAdminRoleID
	out.Global.Feat = reverseFeatures(permissions.FeatureAccess)
	out.Global.UR = reverseLevel(permissions.UserRightsSetupAccess, urLevels)
	out.Global.Map = reverseLevel(permissions.MapsAccess, mapLevels)
	out.Global.Alert = reverseLevel(permissions.AlertAccess, alertLevels)
	out.Global.BM = reverseLevel(permissions.BookmarkAccess, bookmarkLevels)
	if permissions.ArchiveDepthHours != nil {
		out.Global.Depth = *permissions.ArchiveDepthHours
	}
	out.Global.Restr = map[string]bool{}
	out.KindAccess = map[string]string{
		"cam":   reverseLevel(permissions.DefaultCameraAccess, cameraLevels),
		"mic":   reverseLevel(permissions.DefaultMicrophoneAccess, micLevels),
		"arch":  reverseLevel(permissions.DefaultArchiveAccess, archiveLevels),
		"acfa":  reverseLevel(permissions.DefaultAcfaAccess, acfaLevels),
		"vw":    reverseLevel(permissions.DefaultVideowallAccess, vwLevels),
		"plug":  reverseLevel(permissions.DefaultPluginAccess, pluginLevels),
		"macro": reverseLevel(permissions.DefaultMacrosAccess, macroLevels),
	}
	addDerivedKindLevels(out.KindAccess)
	out.FolderAccess = map[string]map[string]string{}
	for groupID, folder := range m.folders[native.ID] {
		if folder.CameraAccess == ngp.CameraUnspecified && folder.MicrophoneAccess == ngp.MicrophoneUnspecified &&
			folder.AcfaAccess == ngp.AcfaUnspecified && folder.TelemetryPriority == ngp.TelemetryUnspecified {
			continue
		}
		levels := map[string]string{
			"cam":  reverseLevel(folder.CameraAccess, cameraLevels),
			"mic":  reverseLevel(folder.MicrophoneAccess, micLevels),
			"acfa": reverseLevel(folder.AcfaAccess, acfaLevels),
		}
		addDerivedKindLevels(levels)
		out.FolderAccess[m.objectUID(groupID)] = levels
	}
	out.ObjectAccessCount = len(objects)
	return out
}

func addDerivedKindLevels(levels map[string]string) {
	cam := levels["cam"]
	levels["spk"] = "FORBID"
	levels["sens"] = "FORBID"
	levels["relay"] = "FORBID"
	levels["pos"] = "FORBID"
	if cam == "" || cam == "FORBID" {
		return
	}
	levels["spk"] = "PLAY"
	levels["sens"], levels["relay"], levels["pos"] = "VIEW", "VIEW", "TITLES"
	if cam == "FULL" {
		levels["sens"], levels["relay"], levels["pos"] = "MANAGE", "MANAGE", "SEARCH"
	}
}

func scheduleCode(id string, log *slog.Logger, roleID string) int {
	if id == "" || id == "00000000-0000-0000-0000-000000000000" {
		return 0
	}
	log.Warn("модель прав: UUID расписания не имеет кода справочника", "role_id", roleID)
	return 0
}

func reverseFeatures(features []ngp.FeatureAccess) []string {
	codes := make(map[ngp.FeatureAccess]string, len(featureCodes))
	for code, feature := range featureCodes {
		codes[feature] = code
	}
	out := []string{}
	for _, feature := range features {
		if code := codes[feature]; code != "" {
			out = append(out, code)
		}
	}
	slices.Sort(out)
	return out
}

func reverseLevel[T ~int32](value T, levels map[string]T) string {
	for code, candidate := range levels {
		if value == candidate {
			return code
		}
	}
	return ""
}

// videowallObjectID — объект видеостены узла в ACL NGP: координатор
// hosts/<узел>/VideowallCoordinator.0/Coordinator (../ngp.axxon/BL/NativeBL/VideowallService.cpp:27-30).
// Id сервера hosts/<узел> NGP как имя объекта не разбирает: «Can not parse name» (ПС-3).
func videowallObjectID(node string) string {
	return "hosts/" + node + videowallSuffix
}

const videowallSuffix = "/VideowallCoordinator.0/Coordinator"

func (m *securityModel) objectUID(native string) string {
	if server, ok := strings.CutSuffix(native, videowallSuffix); ok {
		native = server
	}
	if m.idx != nil {
		if entry, ok := m.idx.ByNGP(native); ok {
			return entry.UID
		}
	}
	return extid.FromNGP(native)
}

func (m *securityModel) hashes() Hashes {
	snapshot := struct {
		Roles       []ngp.Role           `json:"roles"`
		Users       []ngp.User           `json:"users"`
		Assignments []ngp.UserAssignment `json:"assignments"`
	}{m.roles, m.users, m.assignments}
	rights := struct {
		Global  map[string]ngp.GlobalPermissions           `json:"global"`
		Folders map[string]map[string]ngp.GroupPermissions `json:"folders"`
		Objects map[string][]RoleObject                    `json:"objects"`
	}{m.global, m.folders, m.objects}
	return Hashes{Snapshot: hashGroup(snapshot), Rights: hashGroup(rights), Policy: policyHash(m.policies, m.policyExtra)}
}

func (s *Service) readRoleObjects(ctx context.Context, roleID string, requests map[string]ngp.ObjectIDs, objectUID func(string) string, macroUID map[string]string) ([]RoleObject, error) {
	byID := map[string]RoleObject{}
	for node, ids := range requests {
		permissions, unreachable, err := s.security.ObjectPermissions(ctx, node, roleID, ids)
		if err != nil {
			var p *problem.Problem
			if !errors.As(err, &p) || p.Status != 503 {
				s.Log.Warn("модель прав: ListObjectPermissions отклонён", "node", node, "role_id", roleID, "ids", ids, "error", err)
				return nil, err
			}
			s.Log.Warn("модель прав: объекты узла пропущены", "node", node, "role_id", roleID, "error", err)
			continue
		}
		blocked := map[string]bool{}
		for _, id := range unreachable {
			blocked[id] = true
		}
		addObjectLevels(byID, permissions, blocked, objectUID)
	}
	macros, err := s.security.MacrosPermissions(ctx, roleID)
	if err != nil {
		return nil, err
	}
	for _, macro := range macros {
		macroKey := "macro:" + extid.FromNGP(macro.ID)
		macroUID[macroKey] = macro.ID
		if macro.Access == ngp.MacrosUnspecified || macro.Inherited {
			continue
		}
		byID["macro:"+extid.FromNGP(macro.ID)] = RoleObject{ObjectID: "macro:" + extid.FromNGP(macro.ID), Levels: map[string]string{"macro": reverseLevel(macro.Access, macroLevels)}}
	}
	out := make([]RoleObject, 0, len(byID))
	for _, object := range byID {
		out = append(out, object)
	}
	slices.SortFunc(out, func(a, b RoleObject) int { return strings.Compare(a.ObjectID, b.ObjectID) })
	return out, nil
}

func addObjectLevels(out map[string]RoleObject, permissions ngp.ObjectsPermissions, blocked map[string]bool, uid func(string) string) {
	add := func(native, class, level string) {
		if native == "" || level == "" || blocked[native] {
			return
		}
		id := uid(native)
		if class == "vw" || class == "plug" {
			id = class + ":" + id
		}
		row := out[id]
		row.ObjectID = id
		if row.Levels == nil {
			row.Levels = map[string]string{}
		}
		row.Levels[class] = level
		out[id] = row
	}
	for id, value := range permissions.CameraAccess {
		add(id, "cam", reverseLevel(value, cameraLevels))
	}
	for id, value := range permissions.MicrophoneAccess {
		add(id, "mic", reverseLevel(value, micLevels))
	}
	for id, value := range permissions.ArchiveAccess {
		add(id, "arch", reverseLevel(value, archiveLevels))
	}
	for id, value := range permissions.AcfaAccess {
		add(id, "acfa", reverseLevel(value, acfaLevels))
	}
	for id, value := range permissions.VideowallAccess {
		add(id, "vw", reverseLevel(value, vwLevels))
	}
	for id, value := range permissions.PluginAccess {
		add(id, "plug", reverseLevel(value, pluginLevels))
	}
}

func objectRequests(idx *index.Index) map[string]ngp.ObjectIDs {
	out := map[string]ngp.ObjectIDs{}
	if idx == nil {
		return out
	}
	for _, kind := range []string{"camera", "mic", "acfa", "archive.local", "archive.edge", "storage", "server"} {
		cursor := ""
		for {
			page, err := idx.List(index.Filter{Kinds: []string{kind}}, cursor, 1000)
			if err != nil {
				break
			}
			for _, item := range page.Items {
				entry := item.Entry
				node := objectNode(idx, entry)
				if node == "" {
					continue
				}
				ids := out[node]
				switch kind {
				case "camera":
					ids.CameraIDs = append(ids.CameraIDs, entry.NGPUID)
				case "mic":
					ids.MicrophoneIDs = append(ids.MicrophoneIDs, entry.NGPUID)
				case "acfa":
					ids.AcfaIDs = append(ids.AcfaIDs, entry.NGPUID)
				case "archive.local", "archive.edge", "storage":
					ids.ArchiveIDs = append(ids.ArchiveIDs, entry.NGPUID)
				case "server":
					if allocated, _ := entry.Properties["allocated"].(bool); !allocated {
						// Свободный узел прав домена не отдаёт: на стенде UNAUTHORIZED (ПС-3).
						continue
					}
					ids.VideowallIDs = append(ids.VideowallIDs, videowallObjectID(node))
				}
				out[node] = ids
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
	}
	return out
}

func objectNode(idx *index.Index, entry index.Entry) string {
	if entry.Kind == "server" {
		return index.NodeNameOf(entry)
	}
	serverID, _ := entry.Properties["serverId"].(string)
	if serverID == "" {
		return ""
	}
	server, err := idx.Get(serverID)
	if err != nil {
		return ""
	}
	return index.NodeNameOf(server)
}

func ngpDate(value string, dateOnly bool) *string {
	if value == "" {
		return nil
	}
	at, err := time.ParseInLocation(ngpDateLayout, value, time.UTC)
	if err != nil {
		return nil
	}
	var out string
	if dateOnly {
		out = at.Format(time.DateOnly)
	} else {
		out = at.Format(time.RFC3339)
	}
	return &out
}
