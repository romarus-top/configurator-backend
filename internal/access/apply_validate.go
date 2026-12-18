package access

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func draftFromModel(model *securityModel, passwords Passwords) *applyDraft {
	d := &applyDraft{
		roles: map[string]ContractRole{}, users: map[string]applyUser{}, objects: map[string]map[string]map[string]string{},
		changedRoles: map[string]bool{}, changedUsers: map[string]bool{}, changedObjects: map[applyObjectKey]bool{}, passwords: map[string]string{},
	}
	for _, native := range model.roles {
		role := model.contractRole(native, model.objects[native.ID])
		raw, _ := json.Marshal(role)
		var converted ContractRole
		_ = json.Unmarshal(raw, &converted)
		id := model.roleID(native.ID)
		converted.ID = id
		converted.ObjectAccess = map[string]map[string]string{}
		for _, object := range model.objects[native.ID] {
			converted.ObjectAccess[object.ObjectID] = cloneLevels(object.Levels)
		}
		d.roles[id] = converted
		d.objects[id] = cloneLevelMap(converted.ObjectAccess)
	}
	for _, native := range model.users {
		user := model.contractUser(native, passwords.Users[native.ID], true, time.Time{})
		d.users[native.ID] = applyUser{
			ContractUser: ContractUser{ID: native.ID, Login: user.Login, Name: user.Name, Email: user.Email, Enabled: user.Enabled,
				ExpiresDate: user.ExpiresDate, RoleUntil: map[string]string{}, WebSessions: user.WebSessions, MobileSessions: user.MobileSessions},
			RoleIDs: append([]string{}, user.RoleIDs...), CreatedDate: user.CreatedDate, LastLoginDate: user.LastLoginDate,
			HasPassword: user.HasPassword, PasswordByAdmin: user.PasswordByAdmin, LockedUntil: user.LockedUntil,
		}
	}
	return d
}

func cloneLevels(levels map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range levels {
		out[key] = value
	}
	return out
}

func cloneLevelMap(levels map[string]map[string]string) map[string]map[string]string {
	out := map[string]map[string]string{}
	for key, value := range levels {
		out[key] = cloneLevels(value)
	}
	return out
}

func applyChanges(before, next *applyDraft, req ApplyRequest, caller Caller, session ngp.Session) error {
	if err := validateRetryObjects(req.RetryObjects, caller); err != nil {
		return err
	}
	for i, change := range req.Changes {
		if change.ID == "" || (change.Op != "set" && change.Op != "delete") {
			return invalidField("changes", "каждое изменение должно иметь id и op set/delete")
		}
		switch change.Kind {
		case "group", "catalog":
			return notSupportedField("changes")
		case "role":
			next.changedRoles[change.ID] = true
			if change.Op == "delete" {
				delete(next.roles, change.ID)
				delete(next.objects, change.ID)
				continue
			}
			var role ContractRole
			if err := json.Unmarshal(change.Value, &role); err != nil {
				return invalidField("changes", "роль не разобрана")
			}
			role.ID = change.ID
			role.ObjectAccess = cloneLevelMap(next.objects[change.ID])
			if role.FolderAccess == nil {
				role.FolderAccess = map[string]map[string]string{}
			}
			if role.KindAccess == nil {
				role.KindAccess = map[string]string{}
			}
			next.roles[change.ID] = role
		case "user":
			next.changedUsers[change.ID] = true
			if change.Op == "delete" {
				delete(next.users, change.ID)
				continue
			}
			var user applyUser
			if err := json.Unmarshal(change.Value, &user); err != nil {
				return invalidField("changes", "пользователь не разобран")
			}
			if err := validateUnsupportedUser(user); err != nil {
				return err
			}
			user.ID = change.ID
			if previous, ok := before.users[change.ID]; ok {
				if !caller.Admin && !caller.Manager && change.ID != session.UserID && user.Email == "" {
					user.Email = previous.Email
				}
				if user.CreatedDate == "" {
					user.CreatedDate = previous.CreatedDate
				}
				user.HasPassword, user.PasswordByAdmin, user.LockedUntil = previous.HasPassword, previous.PasswordByAdmin, previous.LockedUntil
			}
			if user.RoleUntil == nil {
				user.RoleUntil = map[string]string{}
			}
			next.users[change.ID] = user
			if user.Password != nil {
				next.passwords[change.ID] = *user.Password
			}
		case "roleObject":
			var value struct {
				ObjectID string             `json:"objectId"`
				Levels   *map[string]string `json:"levels"`
			}
			if err := json.Unmarshal(change.Value, &value); err != nil || value.ObjectID == "" {
				return invalidField("changes", "roleObject требует objectId")
			}
			if _, ok := next.roles[change.ID]; !ok {
				return invalidField("changes", "роль roleObject не найдена")
			}
			key := applyObjectKey{role: change.ID, object: value.ObjectID}
			next.changedObjects[key] = true
			next.changedRoles[change.ID] = true
			if next.objects[change.ID] == nil {
				next.objects[change.ID] = map[string]map[string]string{}
			}
			if change.Op == "delete" || value.Levels == nil {
				delete(next.objects[change.ID], value.ObjectID)
			} else {
				next.objects[change.ID][value.ObjectID] = cloneLevels(*value.Levels)
			}
		default:
			// Вне перечня AccessChange.kind (role, user, group, catalog, roleObject; streamGrants снят
			// в 0.53.0) — ошибка запроса, а не неподдержанная возможность.
			return invalidField(fmt.Sprintf("/changes/%d/kind", i), "вид изменения вне перечня AccessChange.kind")
		}
	}
	compactDraft(before, next)
	return nil
}

func compactDraft(before, next *applyDraft) {
	for id := range next.changedRoles {
		objectsChanged := false
		for key := range next.changedObjects {
			objectsChanged = objectsChanged || key.role == id
		}
		if !objectsChanged && reflect.DeepEqual(normalizeRoleForCompare(before.roles[id]), normalizeRoleForCompare(next.roles[id])) {
			delete(next.changedRoles, id)
		}
	}
	for id := range next.changedUsers {
		a, b := before.users[id], next.users[id]
		a.Password, b.Password = nil, nil
		_, passwordChanged := next.passwords[id]
		if !passwordChanged && reflect.DeepEqual(a, b) {
			delete(next.changedUsers, id)
		}
	}
	for key := range next.changedObjects {
		if reflect.DeepEqual(before.objects[key.role][key.object], next.objects[key.role][key.object]) {
			delete(next.changedObjects, key)
		}
	}
}

func validateDraft(before, next *applyDraft, model *securityModel, ref accessReference, passwords Passwords, caller Caller, session ngp.Session, dryRun bool) error {
	if err := validateNamesAndLinks(next, model); err != nil {
		return err
	}
	if err := validateBuiltin(before, next, model); err != nil {
		return err
	}
	if err := validateCapabilities(next, model, ref); err != nil {
		return err
	}
	if err := validateObjectLinks(before, next, model); err != nil {
		return err
	}
	if err := validatePasswords(next, model); err != nil {
		return err
	}
	if err := validateSelfLockout(before, next, model, session.UserID); err != nil {
		return err
	}
	if dryRun {
		return nil
	}
	if err := validatePasswordAdmin(before, next, model, passwords); err != nil {
		return err
	}
	return validateApplier(before, next, model, caller, session.UserID)
}

func validateNamesAndLinks(next *applyDraft, model *securityModel) error {
	roleNames, logins := map[string]string{}, map[string]string{}
	for id, role := range next.roles {
		name := strings.ToLower(strings.TrimSpace(role.Name))
		if name == "" {
			return applyError(http.StatusUnprocessableEntity, "NAME_REQUIRED", "Пустое имя роли", "name", id)
		}
		if previous := roleNames[name]; previous != "" && previous != id {
			return applyError(http.StatusConflict, "NAME_TAKEN", "Имя роли уже занято", "name", id)
		}
		roleNames[name] = id
		if role.Supervision.RoleID != nil && *role.Supervision.RoleID != "" {
			if _, ok := next.roles[*role.Supervision.RoleID]; !ok {
				return invalidField("supervision.roleId", "роль надзора не найдена")
			}
		}
	}
	for id, user := range next.users {
		login := strings.ToLower(strings.TrimSpace(user.Login))
		if login == "" {
			return applyError(http.StatusUnprocessableEntity, "NAME_REQUIRED", "Пустой логин", "login", id)
		}
		if previous := logins[login]; previous != "" && previous != id {
			return applyError(http.StatusConflict, "LOGIN_TAKEN", "Логин уже занят", "login", id)
		}
		logins[login] = id
		if len(user.RoleUntil) != 0 {
			return notSupportedField("roleUntil")
		}
		if user.CatalogID != nil && *user.CatalogID != "" {
			return notSupportedField("catalogId")
		}
		for _, roleID := range user.RoleIDs {
			if _, ok := next.roles[roleID]; !ok {
				p := invalidField("roleIds", "назначенная роль не найдена")
				p.Params = map[string]any{"id": id}
				return p
			}
		}
	}
	return nil
}

func validateBuiltin(before, next *applyDraft, model *securityModel) error {
	adminID := model.roleID(BuiltinAdminRoleID)
	admin, exists := next.roles[adminID]
	if !exists {
		return applyError(http.StatusConflict, "BUILTIN", "Встроенную роль удалить нельзя", "role", adminID)
	}
	if !admin.Global.Unr {
		return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Снять unr у встроенной роли нельзя", "global.unr", adminID)
	}
	for id, role := range next.roles {
		if next.changedRoles[id] && id != adminID && role.Global.Unr {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "unr есть только у встроенной роли", "global.unr", id)
		}
	}
	old, ok := before.roles[adminID]
	if ok && (!reflect.DeepEqual(normalizeRoleForCompare(old), normalizeRoleForCompare(admin)) || !reflect.DeepEqual(before.objects[adminID], next.objects[adminID])) {
		return applyError(http.StatusConflict, "BUILTIN", "У встроенной роли меняются только назначения", "role", adminID)
	}
	return nil
}

// normalizeRoleForCompare выравнивает порядок функций и пропускает COMMENT (есть в one-domain.json,
// отсутствует в enum NGP, ngpmap.go:63), чтобы неизменённая роль из снимка/набора не считалась правкой.
func normalizeRoleForCompare(role ContractRole) ContractRole {
	feat := make([]string, 0, len(role.Global.Feat))
	for _, code := range role.Global.Feat {
		if code == "COMMENT" {
			continue
		}
		feat = append(feat, code)
	}
	slices.Sort(feat)
	role.Global.Feat = slices.Compact(feat)
	if role.Global.Restr == nil {
		role.Global.Restr = map[string]bool{}
	}
	return role
}

func validateCapabilities(next *applyDraft, model *securityModel, ref accessReference) error {
	for id, role := range next.roles {
		if !next.changedRoles[id] || role.Global.Unr {
			continue
		}
		for _, feature := range role.Global.Feat {
			if !ref.feature(feature) {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Неизвестная функция роли", "global.feat", id)
			}
		}
		for field, value := range map[string]string{"map": role.Global.Map, "alert": role.Global.Alert, "bm": role.Global.BM} {
			if value != "" && !ref.level(field, value) {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Неизвестный глобальный уровень", "global."+field, id)
			}
		}
		for class, value := range role.KindAccess {
			if value != "" && !ref.level(class, value) {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Неизвестный класс или уровень", "kindAccess."+class, id)
			}
		}
		if role.Global.Depth != 0 && !ref.Capabilities["accessDepth"] {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Глубина архива не объявлена", "global.depth", id)
		}
		for code, enabled := range role.Global.Restr {
			if enabled && (!ref.Capabilities["accessRestrictions"] || !ref.restriction(code)) {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Запрет роли не объявлен", "global.restr", id)
			}
		}
		wantUR := "NO"
		if slices.Contains(role.Global.Feat, "USERS_RIGHTS_SETUP") {
			wantUR = "ALL"
		}
		if !ref.Capabilities["accessUserRights"] && role.Global.UR != wantUR {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Самостоятельное ur не объявлено", "global.ur", id)
		}
		if role.LoginSchedule != 0 || !ref.schedule(role.LoginSchedule) || (role.LoginSchedule != 0 && !ref.Capabilities["accessLoginSchedule"]) {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Расписание входа не поддерживается", "loginSchedule", id)
		}
		if role.ScheduleID != nil && !ref.Capabilities["accessRoleSchedule"] {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Расписание входа роли не объявлено", "scheduleId", id)
		}
		if role.Supervision.RoleID != nil || role.Supervision.Login || role.Supervision.Export {
			if !ref.Capabilities["accessSupervision"] {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Надзор не объявлен", "supervision", id)
			}
		}
		if err := validateLevelMap(role.FolderAccess, "folderAccess", id, ref); err != nil {
			return err
		}
		if err := validateLevelMap(next.objects[id], "objectAccess", id, ref); err != nil {
			return err
		}
	}
	for id, user := range next.users {
		if !next.changedUsers[id] {
			continue
		}
		if user.WebSessions != 0 {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Лимит веб-сессий не объявлен", "webSessions", id)
		}
		if user.MobileSessions != 0 {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Лимит мобильных сессий не объявлен", "mobileSessions", id)
		}
	}
	return nil
}

func validateLevelMap(rows map[string]map[string]string, field, roleID string, ref accessReference) error {
	for object, levels := range rows {
		if strings.HasPrefix(object, "plug:") && !ref.plugin(strings.TrimPrefix(object, "plug:")) {
			return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Плагин не объявлен", field, roleID)
		}
		for class, level := range levels {
			if level != "" && !ref.level(class, level) {
				return applyError(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Неизвестный класс или уровень", field+"."+class, roleID)
			}
		}
	}
	return nil
}

func validatePasswords(next *applyDraft, model *securityModel) error {
	policy := PolicyFromNGP(model.policies)
	for id, password := range next.passwords {
		user, ok := next.users[id]
		if !ok {
			return invalidField("password", "пользователь пароля не найден")
		}
		weak := int64(len([]rune(password))) < policy.PwdMinLength
		letter, digit := false, false
		for _, r := range password {
			letter = letter || unicode.IsLetter(r)
			digit = digit || unicode.IsDigit(r)
		}
		weak = weak || (policy.PwdComplexity != "none" && (!letter || !digit))
		weak = weak || (policy.PwdComplexity == "userAndPassword" && user.Login != "" && strings.Contains(strings.ToLower(password), strings.ToLower(user.Login)))
		if weak {
			p := problem.New(http.StatusUnprocessableEntity, "PASSWORD_POLICY", "Пароль не подходит по политике")
			p.Field, p.Params = "password", map[string]any{"id": id}
			return p
		}
	}
	return nil
}

func validateSelfLockout(before, next *applyDraft, model *securityModel, self string) error {
	adminID := model.roleID(BuiltinAdminRoleID)
	proven := false
	for _, user := range next.users {
		if user.Enabled && (user.ExpiresDate == nil || *user.ExpiresDate == "") && slices.Contains(user.RoleIDs, adminID) {
			proven = true
			break
		}
	}
	if !proven {
		return applyError(http.StatusConflict, "SELF_LOCKOUT", "Не останется включённого бессрочного администратора", "changes", self)
	}
	oldSelf, was := before.users[self]
	newSelf, is := next.users[self]
	if !is || !newSelf.Enabled {
		return applyError(http.StatusConflict, "SELF_LOCKOUT", "Вы потеряете вход", "changes", self)
	}
	if was && slices.Contains(oldSelf.RoleIDs, adminID) && !slices.Contains(newSelf.RoleIDs, adminID) {
		return applyError(http.StatusConflict, "SELF_LOCKOUT", "Нельзя снять с себя роль администратора", "changes", self)
	}
	return nil
}

func validatePasswordAdmin(before, next *applyDraft, model *securityModel, passwords Passwords) error {
	adminID := model.roleID(BuiltinAdminRoleID)
	for id, user := range next.users {
		wasAdmin := slices.Contains(before.users[id].RoleIDs, adminID)
		isAdmin := slices.Contains(user.RoleIDs, adminID)
		_, changedPassword := next.passwords[id]
		if isAdmin && !wasAdmin && !changedPassword && passwords.Users[id].HasPassword && !passwords.Users[id].PasswordByAdmin {
			p := problem.New(http.StatusConflict, "PASSWORD_NOT_ADMIN", "Сначала администратор должен сменить пароль пользователя")
			p.Field, p.Params = "roleIds", map[string]any{"id": id}
			return p
		}
	}
	return nil
}

func validateApplier(before, next *applyDraft, model *securityModel, caller Caller, self string) error {
	if caller.Admin || len(next.changedRoles)+len(next.changedUsers)+len(next.changedObjects) == 0 {
		return nil
	}
	if !caller.Manager {
		return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права менять права")
	}
	adminID := model.roleID(BuiltinAdminRoleID)
	for id := range next.changedUsers {
		old, new := before.users[id], next.users[id]
		if slices.Contains(old.RoleIDs, adminID) || slices.Contains(new.RoleIDs, adminID) {
			return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Менять администратора может только администратор")
		}
		if _, password := next.passwords[id]; password && (slices.Contains(old.RoleIDs, adminID) || slices.Contains(new.RoleIDs, adminID)) {
			return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Менять пароль администратора может только администратор")
		}
	}
	for id := range next.changedRoles {
		old, new := before.roles[id], next.roles[id]
		_, existed := before.roles[id]
		oldMgr := slices.Contains(old.Global.Feat, "USERS_RIGHTS_SETUP") || old.Global.UR == "ALL"
		newMgr := slices.Contains(new.Global.Feat, "USERS_RIGHTS_SETUP") || new.Global.UR == "ALL"
		if existed && (oldMgr != newMgr || old.Global.UR != new.Global.UR) {
			return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Управляющий не меняет USERS_RIGHTS_SETUP")
		}
		for _, feature := range new.Global.Feat {
			if !callerHasFeature(before, self, feature) {
				return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нельзя дать функцию выше своих")
			}
		}
	}
	return validateManagerLevels(before, next, model, self)
}

func validateManagerLevels(before, next *applyDraft, model *securityModel, self string) error {
	for id := range next.changedRoles {
		role, exists := next.roles[id]
		if !exists {
			continue
		}
		for field, value := range map[string]string{"map": role.Global.Map, "alert": role.Global.Alert, "bm": role.Global.BM} {
			if levelRank(field, value) > callerGlobalLevel(before, self, field) {
				return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нельзя дать уровень выше своих")
			}
		}
		for class, value := range role.KindAccess {
			if levelRank(class, value) > callerGlobalLevel(before, self, class) {
				return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нельзя дать уровень выше своих")
			}
		}
		for folder, levels := range role.FolderAccess {
			if reflect.DeepEqual(before.roles[id].FolderAccess[folder], levels) {
				continue
			}
			entry, ok := entryByUID(model.idx, folder)
			if !ok {
				continue
			}
			for class := range levels {
				_, value := effectiveFolderLevelWithExplicit(next, model.idx, id, entry, class)
				allowed := 0
				for _, callerRole := range before.users[self].RoleIDs {
					candidate, _ := effectiveFolderLevelWithExplicit(before, model.idx, callerRole, entry, class)
					allowed = max(allowed, levelRank(class, candidate))
				}
				if levelRank(class, value) > allowed {
					return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нельзя дать уровень папки выше своих")
				}
			}
		}
	}
	for key := range next.changedObjects {
		_, entry, ok := nativeObject(model, key.object)
		if !ok {
			continue
		}
		for class := range next.objects[key.role][key.object] {
			_, value := effectiveObjectLevel(next, model, key.role, key.object, entry, class)
			allowed := 0
			for _, callerRole := range before.users[self].RoleIDs {
				candidate, _ := effectiveObjectLevel(before, model, callerRole, key.object, entry, class)
				allowed = max(allowed, levelRank(class, candidate))
			}
			if levelRank(class, value) > allowed {
				return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нельзя дать объектный уровень выше своих")
			}
		}
	}
	return nil
}

func callerGlobalLevel(draft *applyDraft, userID, class string) int {
	allowed := 0
	for _, roleID := range draft.users[userID].RoleIDs {
		role := draft.roles[roleID]
		value := role.KindAccess[class]
		switch class {
		case "map":
			value = role.Global.Map
		case "alert":
			value = role.Global.Alert
		case "bm":
			value = role.Global.BM
		}
		allowed = max(allowed, levelRank(class, value))
	}
	return allowed
}

func callerHasFeature(draft *applyDraft, userID, feature string) bool {
	for _, roleID := range draft.users[userID].RoleIDs {
		if slices.Contains(draft.roles[roleID].Global.Feat, feature) {
			return true
		}
	}
	return false
}

func applyError(status int, code, message, field, id string) *problem.Problem {
	p := problem.New(status, code, message)
	p.Field = field
	if id != "" {
		p.Params = map[string]any{"id": id}
	}
	return p
}

func roleAt(model *securityModel, id string) (ngp.Role, bool) {
	for _, role := range model.roles {
		if role.ID == id {
			return role, true
		}
	}
	return ngp.Role{}, false
}

func entryByUID(idx *index.Index, uid string) (index.Entry, bool) {
	if idx == nil {
		return index.Entry{}, false
	}
	entry, err := idx.Get(uid)
	return entry, err == nil
}

func nativeObject(model *securityModel, object string) (native string, entry index.Entry, ok bool) {
	if strings.HasPrefix(object, "macro:") {
		native = model.macroUID[object]
		return native, index.Entry{}, native != ""
	}
	if strings.HasPrefix(object, "plug:") {
		return strings.TrimPrefix(object, "plug:"), index.Entry{}, true
	}
	uid, videowall := strings.CutPrefix(object, "vw:")
	entry, ok = entryByUID(model.idx, uid)
	if !ok {
		return "", index.Entry{}, false
	}
	if videowall {
		if entry.Kind != "server" {
			return "", index.Entry{}, false
		}
		return videowallObjectID(index.NodeNameOf(entry)), entry, true
	}
	return entry.NGPUID, entry, true
}

func objectLevels(model *securityModel, role, object string) map[string]string {
	for _, row := range model.objects[role] {
		if row.ObjectID == object {
			return row.Levels
		}
	}
	return nil
}

func validateObjectLinks(before, next *applyDraft, model *securityModel) error {
	for key := range next.changedObjects {
		if _, _, ok := nativeObject(model, key.object); !ok {
			return applyError(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Объект roleObject не найден", "objectAccess", key.role)
		}
	}
	for id := range next.changedRoles {
		role, ok := next.roles[id]
		if !ok {
			continue
		}
		for folder := range role.FolderAccess {
			if reflect.DeepEqual(before.roles[id].FolderAccess[folder], role.FolderAccess[folder]) {
				continue
			}
			entry, ok := entryByUID(model.idx, folder)
			if !ok || (entry.Kind != "folder" && entry.Kind != "domain") {
				return applyError(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Папка не найдена", "folderAccess", id)
			}
		}
	}
	return nil
}

// validateUnsupportedUser — поля пользователя, которые бакенд не исполняет: без возможности
// accessPasswordChange oldPassword и mustChangePassword: true — 422 NOT_SUPPORTED, oldPassword и в
// чужой записи (C/api/openapi.json:13248, К-66); без accessCatalogUsers ненулевой ldapLink — тоже,
// и без catalogId (C/api/openapi.json:13245, К-68). Проверка — до прочих: тест консоли ждёт
// NOT_SUPPORTED и у признака без пароля (C/tests/api-access.js:1563-1567).
func validateUnsupportedUser(user applyUser) error {
	switch {
	case user.MustChangePassword != nil && *user.MustChangePassword:
		return notSupportedField("mustChangePassword")
	case user.OldPassword != nil:
		return notSupportedField("oldPassword")
	case len(user.LdapLink) != 0 && string(user.LdapLink) != "null":
		return notSupportedField("ldapLink")
	}
	return nil
}

// validateRetryObjects — AccessApplyRequest.retryObjects (C/api/openapi.json:14703-14722): пара без
// roleId или objectId — 422; повторяет администратор или управляющий, остальным — 403. Повтора нет:
// failedObjects бакенд не отдаёт, и любая пара незнакомая — «ничего не меняет и отказа не даёт» (К-67).
func validateRetryObjects(pairs []RetryObject, caller Caller) error {
	for _, pair := range pairs {
		if pair.RoleID == "" || pair.ObjectID == "" {
			return invalidField("retryObjects", "пара retryObjects требует roleId и objectId")
		}
	}
	if len(pairs) != 0 && !caller.Admin && !caller.Manager {
		return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Повторить запись прав может администратор или управляющий")
	}
	return nil
}
