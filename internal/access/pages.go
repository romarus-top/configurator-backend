package access

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Page — параметры общего перечня. Limit=0 означает 200.
type Page struct {
	Limit  int
	Cursor string
	Q      string
}

// ListPage — страница контракта. Total заполнен только без q.
type ListPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
	Total      *int   `json:"total,omitempty"`
}

// Users читает пользователей системной учёткой, а видимость почты — правами сеанса запроса.
func (s *Service) Users(ctx context.Context, user ngp.Session, page Page) (ListPage[User], error) {
	caller, err := s.security.UserGlobalPermissions(ctx)
	if err != nil {
		return ListPage[User]{}, err
	}
	showAllEmail := canReadAllEmail(caller)
	var users []ngp.User
	var assignments []ngp.UserAssignment
	passwords := Passwords{Users: map[string]PasswordFlags{}}
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		users, assignments, err = readAllUsers(system, s.security)
		if err != nil {
			return err
		}
		records, err := s.kv.KVGet(system, []ngp.KVRecord{{Key: PasswordsKey}}, false)
		if err != nil {
			return err
		}
		if len(records) > 0 && records[0].Revision != "" {
			if err := json.Unmarshal(records[0].Value, &passwords); err != nil || passwords.V != recordVersion {
				return problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись признаков паролей имеет незнакомый формат")
			}
		}
		return nil
	}); err != nil {
		return ListPage[User]{}, err
	}
	byUser := map[string][]string{}
	for _, assignment := range assignments {
		byUser[assignment.UserID] = append(byUser[assignment.UserID], assignment.RoleID)
	}
	roleUID := map[string]string{}
	if err := s.do(ctx, func(system context.Context) error {
		records, err := s.kv.KVGet(system, []ngp.KVRecord{{Key: RolesMapKey}}, false)
		if err != nil || len(records) == 0 || records[0].Revision == "" {
			return err
		}
		var mapped RolesMap
		if json.Unmarshal(records[0].Value, &mapped) == nil && mapped.V == recordVersion {
			for fixture, native := range mapped.Roles {
				roleUID[native] = fixture
			}
		}
		return nil
	}); err != nil {
		return ListPage[User]{}, err
	}
	items := make([]User, 0, len(users))
	query := strings.ToLower(page.Q)
	for _, native := range users {
		roles := byUser[native.ID]
		for i, id := range roles {
			if mapped := roleUID[id]; mapped != "" {
				roles[i] = mapped
			}
		}
		item := contractUser(native, roles, passwords.Users[native.ID], showAllEmail || native.ID == user.UserID, s.Now())
		if query != "" && !textHit(query, item.Login, item.Name, item.Email) {
			continue
		}
		items = append(items, item)
	}
	return paginate("access/users", page, items, func(item User) string { return item.ID })
}

// contractUser — AccessUser контракта по пользователю NGP. roles — uid ролей контракта (после
// roles-map); почта — только при showEmail; lockedUntil — LockedUntil (прошедший срок не блокирует).
func contractUser(native ngp.User, roles []string, flags PasswordFlags, showEmail bool, now time.Time) User {
	email := native.Email
	if !showEmail {
		email = ""
	}
	return User{
		ID: native.ID, Login: native.Login, Name: native.Name, Email: email, Enabled: native.Enabled,
		RoleIDs: append([]string{}, roles...), RoleUntil: map[string]string{}, LastLoginDate: nil,
		ExpiresDate: ngpDate(native.DateExpires, true), CreatedDate: dateValue(native.DateCreated),
		WebSessions: native.WebSessions, MobileSessions: native.MobileSessions, CatalogID: nil,
		HasPassword: flags.HasPassword, PasswordByAdmin: flags.PasswordByAdmin, LockedUntil: LockedUntil(native.LockedTill, now),
	}
}

// Groups возвращает пустую страницу: локальных групп пользователей в NGP нет (В-135).
func (s *Service) Groups(_ context.Context, _ ngp.Session, page Page) (ListPage[json.RawMessage], error) {
	if page.Cursor != "" {
		return ListPage[json.RawMessage]{}, invalidAccessCursor()
	}
	return paginate("access/groups", page, []json.RawMessage{}, func(item json.RawMessage) string { return string(item) })
}

// RoleObjects возвращает objectAccess одной роли.
func (s *Service) RoleObjects(ctx context.Context, _ ngp.Session, roleID string, idx *index.Index, page Page) (ListPage[RoleObject], error) {
	var model *securityModel
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		model, err = s.readModel(system, idx)
		return err
	}); err != nil {
		return ListPage[RoleObject]{}, err
	}
	native := model.nativeRoleID(roleID)
	found := false
	for _, role := range model.roles {
		if role.ID == native {
			found = true
			break
		}
	}
	if !found {
		return ListPage[RoleObject]{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "Роль не найдена")
	}
	items := model.objects[native]
	if page.Q != "" {
		query := strings.ToLower(page.Q)
		items = slices.DeleteFunc(slices.Clone(items), func(item RoleObject) bool {
			return !textHit(query, item.ObjectID, objectName(idx, item.ObjectID))
		})
	}
	return paginate("access/roles/"+roleID+"/objects", page, items, func(item RoleObject) string { return item.ObjectID })
}

// History читает обычную историю прав из SharedKV, новые записи первыми.
func (s *Service) History(ctx context.Context, _ ngp.Session, page Page) (ListPage[json.RawMessage], error) {
	return s.history(ctx, HistoryPrefix, "access/history", page)
}

// CellHistory читает историю ячеек прав из SharedKV, новые записи первыми.
func (s *Service) CellHistory(ctx context.Context, _ ngp.Session, page Page) (ListPage[json.RawMessage], error) {
	return s.history(ctx, CellHistoryPrefix, "access/cell-history", page)
}

func (s *Service) history(ctx context.Context, prefix, scope string, page Page) (ListPage[json.RawMessage], error) {
	var records []ngp.KVRecord
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		records, err = s.kv.KVGet(system, nil, false)
		return err
	}); err != nil {
		return ListPage[json.RawMessage]{}, err
	}
	type historyItem struct {
		id    string
		value json.RawMessage
	}
	items := []historyItem{}
	query := strings.ToLower(page.Q)
	for _, record := range records {
		key, ok := strings.CutPrefix(record.Key, prefix)
		if !ok || key == "" || record.Revision == "" || !json.Valid(record.Value) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(string(record.Value)), query) {
			continue
		}
		items = append(items, historyItem{id: key, value: json.RawMessage(record.Value)})
	}
	slices.SortFunc(items, func(a, b historyItem) int { return strings.Compare(b.id, a.id) })
	result, err := paginate(scope, page, items, func(item historyItem) string { return item.id })
	if err != nil {
		return ListPage[json.RawMessage]{}, err
	}
	out := ListPage[json.RawMessage]{NextCursor: result.NextCursor, Total: result.Total, Items: []json.RawMessage{}}
	for _, item := range result.Items {
		out.Items = append(out.Items, item.value)
	}
	return out, nil
}

func paginate[T any](scope string, page Page, items []T, id func(T) string) (ListPage[T], error) {
	limit := page.Limit
	if limit == 0 {
		limit = 200
	}
	if limit < 1 || limit > 1000 {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "limit должен быть от 1 до 1000")
		p.Field = "limit"
		return ListPage[T]{}, p
	}
	start := 0
	if page.Cursor != "" {
		key, err := index.DecodeCursor(scope, page.Cursor)
		if err != nil {
			return ListPage[T]{}, invalidAccessCursor()
		}
		start = slices.IndexFunc(items, func(item T) bool { return id(item) == key }) + 1
		if start == 0 {
			return ListPage[T]{}, invalidAccessCursor()
		}
	}
	if start > len(items) {
		start = len(items)
	}
	end := min(start+limit, len(items))
	out := ListPage[T]{Items: append([]T{}, items[start:end]...)}
	if page.Q == "" {
		total := len(items)
		out.Total = &total
	}
	if end < len(items) && end > start {
		out.NextCursor = index.EncodeCursor(scope, id(items[end-1]))
	}
	return out, nil
}

func invalidAccessCursor() *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой: читайте с начала")
	p.Field = "cursor"
	return p
}

func canReadAllEmail(permissions map[string]ngp.GlobalPermissions) bool {
	for roleID, permission := range permissions {
		if roleID == BuiltinAdminRoleID {
			return true
		}
		for _, feature := range permission.FeatureAccess {
			if feature == ngp.FeatureUsersRightsSetup {
				return true
			}
		}
	}
	return false
}

func textHit(query string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(strings.ToLower(value), query) {
			return true
		}
	}
	return false
}

func dateValue(value string) string {
	if date := ngpDate(value, true); date != nil {
		return *date
	}
	return ""
}

func objectName(idx *index.Index, id string) string {
	if idx == nil {
		return ""
	}
	entry, err := idx.Get(id)
	if err != nil {
		return ""
	}
	return entry.Name
}
