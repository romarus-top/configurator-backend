package access

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func buildApplyPlan(model *securityModel, before, next *applyDraft) (applyPlan, error) {
	plan := newApplyPlan()
	for id := range next.changedRoles {
		nativeID := model.nativeRoleID(id)
		oldRole, existed := roleAt(model, nativeID)
		newRole, exists := next.roles[id]
		switch {
		case !exists:
			plan.first.RemovedRoles = append(plan.first.RemovedRoles, nativeID)
		case !existed:
			converted, err := contractRoleNative(model, ngp.Role{}, newRole)
			if err != nil {
				return applyPlan{}, err
			}
			plan.first.AddedRoles = append(plan.first.AddedRoles, converted.Role)
		default:
			converted, err := contractRoleNative(model, oldRole, newRole)
			if err != nil {
				return applyPlan{}, err
			}
			// Роль с правкой одних прав (объекты, папки, global) в ChangeConfig не идёт: лишняя фиксация
			// SecurityManager.0 раньше снятия прав нарушила бы порядок В-134 и спорит с прямыми писателями.
			if reflect.DeepEqual(converted.Role, oldRole) {
				continue
			}
			plan.first.ModifiedRoles = append(plan.first.ModifiedRoles, converted.Role)
		}
	}
	for id := range next.changedUsers {
		oldUser, existed := model.user(id)
		newUser, exists := next.users[id]
		switch {
		case !exists:
			plan.first.RemovedUsers = append(plan.first.RemovedUsers, id)
		case !existed:
			converted, err := contractUserNative(ngp.User{}, newUser)
			if err != nil {
				return applyPlan{}, err
			}
			plan.first.AddedUsers = append(plan.first.AddedUsers, converted)
		default:
			converted, err := contractUserNative(oldUser, newUser)
			if err != nil {
				return applyPlan{}, err
			}
			// Смена одних назначений идёт отдельными строками RemovedAssignments/AddedAssignments.
			if reflect.DeepEqual(converted, oldUser) {
				continue
			}
			plan.first.ModifiedUsers = append(plan.first.ModifiedUsers, converted)
		}
	}
	beforeAssignments := map[ngp.UserAssignment]bool{}
	for _, assignment := range model.assignments {
		beforeAssignments[assignment] = true
	}
	afterAssignments := map[ngp.UserAssignment]bool{}
	for userID, user := range next.users {
		for _, roleID := range user.RoleIDs {
			afterAssignments[ngp.UserAssignment{UserID: userID, RoleID: model.nativeRoleID(roleID)}] = true
		}
	}
	for assignment := range beforeAssignments {
		if !afterAssignments[assignment] {
			plan.first.RemovedAssignments = append(plan.first.RemovedAssignments, assignment)
		}
	}
	for assignment := range afterAssignments {
		if !beforeAssignments[assignment] {
			plan.assignments.AddedAssignments = append(plan.assignments.AddedAssignments, assignment)
		}
	}
	for id, password := range next.passwords {
		plan.passwords = append(plan.passwords, ngp.PasswordAssignment{UserID: id, Password: password})
	}
	if err := buildGlobalPlan(model, before, next, &plan); err != nil {
		return applyPlan{}, err
	}
	if err := buildGroupPlan(model, before, next, &plan); err != nil {
		return applyPlan{}, err
	}
	if err := buildObjectPlan(model, before, next, &plan); err != nil {
		return applyPlan{}, err
	}
	sortSecurityChange(&plan.first)
	sortSecurityChange(&plan.assignments)
	return plan, nil
}

func sortSecurityChange(change *ngp.SecurityChange) {
	slices.Sort(change.RemovedUsers)
	slices.Sort(change.RemovedRoles)
	slices.SortFunc(change.RemovedAssignments, func(a, b ngp.UserAssignment) int {
		if a.UserID != b.UserID {
			return strings.Compare(a.UserID, b.UserID)
		}
		return strings.Compare(a.RoleID, b.RoleID)
	})
	slices.SortFunc(change.AddedAssignments, func(a, b ngp.UserAssignment) int {
		if a.UserID != b.UserID {
			return strings.Compare(a.UserID, b.UserID)
		}
		return strings.Compare(a.RoleID, b.RoleID)
	})
	slices.SortFunc(change.ModifiedRoles, func(a, b ngp.Role) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(change.AddedRoles, func(a, b ngp.Role) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(change.ModifiedUsers, func(a, b ngp.User) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(change.AddedUsers, func(a, b ngp.User) int { return strings.Compare(a.ID, b.ID) })
}

func contractRoleNative(model *securityModel, before ngp.Role, role ContractRole) (RoleNGP, error) {
	nativeID := model.nativeRoleID(role.ID)
	role.ID = nativeID
	if role.Supervision.RoleID != nil && *role.Supervision.RoleID != "" {
		mapped := model.nativeRoleID(*role.Supervision.RoleID)
		role.Supervision.RoleID = &mapped
	}
	converted, err := RoleToNGP(role, nativeID)
	if err != nil {
		return RoleNGP{}, fmt.Errorf("роль %s: %w", role.Name, err)
	}
	if len(converted.Skipped) > 0 {
		return RoleNGP{}, applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Функция не переводится в NGP", "global.feat", role.ID)
	}
	if before.ID == "" {
		return converted, nil
	}
	converted.Role.CloudID, converted.Role.Limits = before.CloudID, append([]ngp.RoleLimit(nil), before.Limits...)
	if role.LoginSchedule == 0 {
		converted.Role.TimezoneID = before.TimezoneID
	}
	current := model.global[before.ID]
	converted.Global.Restrictions = current.Restrictions
	converted.Global.DefaultTelemetryPriority = current.DefaultTelemetryPriority
	known := map[ngp.FeatureAccess]bool{}
	for code := range featureCodes {
		known[featureCodes[code]] = true
	}
	for _, feature := range current.FeatureAccess {
		if !known[feature] && !slices.Contains(converted.Global.FeatureAccess, feature) {
			converted.Global.FeatureAccess = append(converted.Global.FeatureAccess, feature)
		}
	}
	return converted, nil
}

func contractUserNative(before ngp.User, user applyUser) (ngp.User, error) {
	converted, err := UserToNGP(user.ContractUser, user.ID)
	if err != nil {
		return ngp.User{}, err
	}
	out := before
	out.ID, out.Login, out.Name, out.Email, out.Enabled = user.ID, user.Login, user.Name, user.Email, user.Enabled
	out.DateExpires = converted.DateExpires
	out.WebSessions, out.MobileSessions = user.WebSessions, user.MobileSessions
	if user.CreatedDate != "" {
		at, err := time.Parse(time.DateOnly, user.CreatedDate)
		if err != nil {
			return ngp.User{}, fmt.Errorf("пользователь %s: createdDate: %w", user.Login, err)
		}
		out.DateCreated = at.Format(ngpDateLayout)
	}
	return out, nil
}

func securityChangeEmpty(change ngp.SecurityChange) bool {
	return len(change.RemovedUsers)+len(change.RemovedRoles)+len(change.RemovedAssignments)+len(change.ModifiedRoles)+
		len(change.ModifiedUsers)+len(change.AddedRoles)+len(change.AddedUsers)+len(change.AddedAssignments) == 0
}

func buildGroupPlan(model *securityModel, before, next *applyDraft, plan *applyPlan) error {
	for id := range next.changedRoles {
		role, exists := next.roles[id]
		if !exists {
			continue
		}
		nativeRole := model.nativeRoleID(id)
		folders := map[string]bool{}
		for folder := range before.roles[id].FolderAccess {
			folders[folder] = true
		}
		for folder := range role.FolderAccess {
			folders[folder] = true
		}
		for folder := range folders {
			entry, ok := entryByUID(model.idx, folder)
			if !ok {
				continue
			}
			after, err := groupPermissionValues(role.FolderAccess[folder])
			if err != nil {
				return err
			}
			down, up := after, after
			hasDown, hasUp := false, false
			for _, class := range []string{"cam", "mic", "acfa"} {
				was := effectiveFolderLevel(before, model.idx, id, entry, class)
				now, _ := effectiveFolderLevelWithExplicit(next, model.idx, id, entry, class)
				switch {
				case levelRank(class, now) < levelRank(class, was):
					hasDown = true
				case levelRank(class, now) > levelRank(class, was):
					hasUp = true
					value, err := groupPermissionClassValue(before.roles[id].FolderAccess[folder], class)
					if err != nil {
						return err
					}
					setGroupPermissionClass(&down, class, value)
				}
			}
			if hasDown {
				if plan.groupsDown[nativeRole] == nil {
					plan.groupsDown[nativeRole] = map[string]ngp.GroupPermissions{}
				}
				plan.groupsDown[nativeRole][entry.NGPUID] = down
			}
			if hasUp {
				if plan.groupsUp[nativeRole] == nil {
					plan.groupsUp[nativeRole] = map[string]ngp.GroupPermissions{}
				}
				plan.groupsUp[nativeRole][entry.NGPUID] = up
			}
		}
	}
	return nil
}

func groupPermissionValues(levels map[string]string) (ngp.GroupPermissions, error) {
	var out ngp.GroupPermissions
	for _, class := range []string{"cam", "mic", "acfa"} {
		value, err := groupPermissionClassValue(levels, class)
		if err != nil {
			return ngp.GroupPermissions{}, err
		}
		setGroupPermissionClass(&out, class, value)
	}
	return out, nil
}

func groupPermissionClassValue(levels map[string]string, class string) (int32, error) {
	switch class {
	case "cam":
		value, err := level("folderAccess.cam", levels[class], cameraLevels)
		return int32(value), err
	case "mic":
		value, err := level("folderAccess.mic", levels[class], micLevels)
		return int32(value), err
	case "acfa":
		value, err := level("folderAccess.acfa", levels[class], acfaLevels)
		return int32(value), err
	}
	return 0, nil
}

func setGroupPermissionClass(target *ngp.GroupPermissions, class string, value int32) {
	switch class {
	case "cam":
		target.CameraAccess = ngp.CameraAccess(value)
	case "mic":
		target.MicrophoneAccess = ngp.MicrophoneAccess(value)
	case "acfa":
		target.AcfaAccess = ngp.AcfaAccess(value)
	}
}

func effectiveFolderLevel(draft *applyDraft, idx *index.Index, role string, folder index.Entry, class string) string {
	level, _ := effectiveFolderLevelWithExplicit(draft, idx, role, folder, class)
	return level
}

func effectiveFolderLevelWithExplicit(draft *applyDraft, idx *index.Index, role string, folder index.Entry, class string) (string, string) {
	for current := folder; current.UID != ""; {
		if levels, ok := draft.roles[role].FolderAccess[current.UID]; ok {
			if level := levels[class]; level != "" {
				return level, level
			}
		}
		if current.ParentID == "" || current.ParentID == current.UID {
			break
		}
		parent, ok := entryByUID(idx, current.ParentID)
		if !ok {
			break
		}
		current = parent
	}
	return draft.roles[role].KindAccess[class], ""
}

func effectiveObjectLevel(draft *applyDraft, model *securityModel, role, object string, entry index.Entry, class string) (string, string) {
	if level := draft.objects[role][object][class]; level != "" {
		return level, level
	}
	if class == "cam" || class == "mic" || class == "acfa" {
		for _, folderID := range entry.Folders {
			folder, ok := entryByUID(model.idx, folderID)
			if !ok {
				continue
			}
			if level, _ := effectiveFolderLevelWithExplicit(draft, model.idx, role, folder, class); level != "" {
				return level, ""
			}
		}
	}
	return draft.roles[role].KindAccess[class], ""
}

func buildObjectPlan(model *securityModel, before, next *applyDraft, plan *applyPlan) error {
	for key := range next.changedObjects {
		nativeID, entry, ok := nativeObject(model, key.object)
		if !ok {
			continue
		}
		if strings.HasPrefix(key.object, "macro:") {
			if err := buildMacroChange(model, before, next, plan, key, nativeID); err != nil {
				return err
			}
			continue
		}
		classes := map[string]bool{}
		for class := range before.objects[key.role][key.object] {
			classes[class] = true
		}
		for class := range next.objects[key.role][key.object] {
			classes[class] = true
		}
		for class := range classes {
			was, _ := effectiveObjectLevel(before, model, key.role, key.object, entry, class)
			now, explicit := effectiveObjectLevel(next, model, key.role, key.object, entry, class)
			if was == now {
				continue
			}
			value := ngp.ObjectsPermissions{}
			if err := setObjectLevel(&value, class, nativeID, explicit); err != nil {
				return err
			}
			target := plan.objectsUp
			if levelRank(class, now) < levelRank(class, was) {
				target = plan.objectsDown
			}
			for _, node := range objectWriteNodes(model.idx, key.object, entry) {
				if target[node] == nil {
					target[node] = map[string]ngp.ObjectsPermissions{}
				}
				role := model.nativeRoleID(key.role)
				current := target[node][role]
				mergeObjectPermissions(&current, value)
				target[node][role] = current
			}
		}
	}
	return nil
}

func buildMacroChange(model *securityModel, before, next *applyDraft, plan *applyPlan, key applyObjectKey, nativeID string) error {
	was := before.objects[key.role][key.object]["macro"]
	if was == "" {
		was = before.roles[key.role].KindAccess["macro"]
	}
	now := next.objects[key.role][key.object]["macro"]
	explicit := now
	if now == "" {
		now = next.roles[key.role].KindAccess["macro"]
	}
	if was == now {
		return nil
	}
	access, err := level("objectAccess.macro", explicit, macroLevels)
	if err != nil {
		return err
	}
	target := plan.macrosUp
	if levelRank("macro", now) < levelRank("macro", was) {
		target = plan.macrosDown
	}
	role := model.nativeRoleID(key.role)
	if target[role] == nil {
		target[role] = map[string]ngp.MacrosAccess{}
	}
	target[role][nativeID] = access
	return nil
}

func objectWriteNodes(idx *index.Index, object string, entry index.Entry) []string {
	if strings.HasPrefix(object, "plug:") {
		var nodes []string
		if idx != nil {
			page, err := idx.List(index.Filter{Kinds: []string{"server"}}, "", 1000)
			if err == nil {
				for _, item := range page.Items {
					if node := objectNode(idx, item.Entry); node != "" {
						nodes = append(nodes, node)
					}
				}
			}
		}
		slices.Sort(nodes)
		return slices.Compact(nodes)
	}
	if node := objectNode(idx, entry); node != "" {
		return []string{node}
	}
	return nil
}

func setObjectLevel(target *ngp.ObjectsPermissions, class, id, code string) error {
	switch class {
	case "cam":
		value, err := level("objectAccess.cam", code, cameraLevels)
		if err != nil {
			return err
		}
		if target.CameraAccess == nil {
			target.CameraAccess = map[string]ngp.CameraAccess{}
		}
		target.CameraAccess[id] = value
	case "mic":
		value, err := level("objectAccess.mic", code, micLevels)
		if err != nil {
			return err
		}
		if target.MicrophoneAccess == nil {
			target.MicrophoneAccess = map[string]ngp.MicrophoneAccess{}
		}
		target.MicrophoneAccess[id] = value
	case "arch":
		value, err := level("objectAccess.arch", code, archiveLevels)
		if err != nil {
			return err
		}
		if target.ArchiveAccess == nil {
			target.ArchiveAccess = map[string]ngp.ArchiveAccess{}
		}
		target.ArchiveAccess[id] = value
	case "acfa":
		value, err := level("objectAccess.acfa", code, acfaLevels)
		if err != nil {
			return err
		}
		if target.AcfaAccess == nil {
			target.AcfaAccess = map[string]ngp.AcfaAccess{}
		}
		target.AcfaAccess[id] = value
	case "vw":
		value, err := level("objectAccess.vw", code, vwLevels)
		if err != nil {
			return err
		}
		if target.VideowallAccess == nil {
			target.VideowallAccess = map[string]ngp.VideowallAccess{}
		}
		target.VideowallAccess[id] = value
	case "plug":
		value, err := level("objectAccess.plug", code, pluginLevels)
		if err != nil {
			return err
		}
		if target.PluginAccess == nil {
			target.PluginAccess = map[string]ngp.PluginAccess{}
		}
		target.PluginAccess[id] = value
	}
	return nil
}

func mergeObjectPermissions(target *ngp.ObjectsPermissions, value ngp.ObjectsPermissions) {
	for id, access := range value.CameraAccess {
		if target.CameraAccess == nil {
			target.CameraAccess = map[string]ngp.CameraAccess{}
		}
		target.CameraAccess[id] = access
	}
	for id, access := range value.MicrophoneAccess {
		if target.MicrophoneAccess == nil {
			target.MicrophoneAccess = map[string]ngp.MicrophoneAccess{}
		}
		target.MicrophoneAccess[id] = access
	}
	for id, access := range value.ArchiveAccess {
		if target.ArchiveAccess == nil {
			target.ArchiveAccess = map[string]ngp.ArchiveAccess{}
		}
		target.ArchiveAccess[id] = access
	}
	for id, access := range value.AcfaAccess {
		if target.AcfaAccess == nil {
			target.AcfaAccess = map[string]ngp.AcfaAccess{}
		}
		target.AcfaAccess[id] = access
	}
	for id, access := range value.VideowallAccess {
		if target.VideowallAccess == nil {
			target.VideowallAccess = map[string]ngp.VideowallAccess{}
		}
		target.VideowallAccess[id] = access
	}
	for id, access := range value.PluginAccess {
		if target.PluginAccess == nil {
			target.PluginAccess = map[string]ngp.PluginAccess{}
		}
		target.PluginAccess[id] = access
	}
}

func levelRank(class, code string) int {
	if code == "" {
		return 0
	}
	switch class {
	case "cam":
		value, _ := level("", code, cameraLevels)
		return int(value)
	case "mic":
		value, _ := level("", code, micLevels)
		return int(value)
	case "arch":
		value, _ := level("", code, archiveLevels)
		return int(value)
	case "acfa":
		value, _ := level("", code, acfaLevels)
		return int(value)
	case "vw":
		value, _ := level("", code, vwLevels)
		return int(value)
	case "plug":
		value, _ := level("", code, pluginLevels)
		return int(value)
	case "macro":
		value, _ := level("", code, macroLevels)
		return int(value)
	case "map":
		value, _ := level("", code, mapLevels)
		return int(value)
	case "alert":
		value, _ := level("", code, alertLevels)
		return int(value)
	case "bm":
		value, _ := level("", code, bookmarkLevels)
		return int(value)
	case "ur":
		value, _ := level("", code, urLevels)
		return int(value)
	}
	return 0
}
