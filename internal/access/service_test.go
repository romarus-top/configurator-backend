package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

const (
	roleID   = "80000002-0000-4000-8000-000000000000"
	adminID  = "80000001-0000-4000-8000-000000000000"
	userID   = "90000001-0000-4000-8000-000000000000"
	otherID  = "90000002-0000-4000-8000-000000000000"
	cameraID = "30000013-0000-4000-8000-000000000000"
	macroID  = "70000001-0000-4000-8000-000000000000"
)

type fakeNGP struct {
	mu          sync.Mutex
	roles       []ngp.Role
	users       []ngp.User
	assignments []ngp.UserAssignment
	global      map[string]ngp.GlobalPermissions
	groups      map[string]map[string]ngp.GroupPermissions
	objects     map[string]ngp.ObjectsPermissions
	objectErr   error
	objectReqs  map[string]ngp.ObjectIDs
	macros      map[string][]ngp.MacroPermission
	caller      map[string]ngp.GlobalPermissions
	kv          map[string]ngp.KVRecord
	commits     int
}

func newFake() *fakeNGP {
	return &fakeNGP{
		roles: []ngp.Role{{ID: access.BuiltinAdminRoleID, Name: "Администратор"}, {ID: roleID, Name: "Оператор", Comment: "прежний"}},
		users: []ngp.User{
			{ID: userID, Login: "root", Name: "Администратор", Email: "root@example.test", Enabled: true, DateCreated: "20261029T060000"},
			{ID: otherID, Login: "olga", Name: "Ольга", Email: "olga@example.test", Enabled: true},
		},
		assignments: []ngp.UserAssignment{{UserID: userID, RoleID: access.BuiltinAdminRoleID}, {UserID: otherID, RoleID: roleID}},
		global: map[string]ngp.GlobalPermissions{
			access.BuiltinAdminRoleID: {UnrestrictedAccess: ngp.UnrestrictedYes, MapsAccess: ngp.MapFull, AlertAccess: ngp.AlertFull, BookmarkAccess: ngp.BookmarkEdit, UserRightsSetupAccess: ngp.UserRightsAll, DefaultCameraAccess: ngp.CameraFull, DefaultMicrophoneAccess: ngp.MicrophoneFull, DefaultArchiveAccess: ngp.ArchiveFull, DefaultAcfaAccess: ngp.AcfaConfigure, DefaultVideowallAccess: ngp.VideowallFull, DefaultPluginAccess: ngp.PluginWrite, DefaultMacrosAccess: ngp.MacrosFull},
			roleID:                    {UnrestrictedAccess: ngp.UnrestrictedNo, MapsAccess: ngp.MapView, AlertAccess: ngp.AlertFull, BookmarkAccess: ngp.BookmarkProtect, UserRightsSetupAccess: ngp.UserRightsNo, DefaultCameraAccess: ngp.CameraMonitoring, DefaultMicrophoneAccess: ngp.MicrophoneForbid, DefaultArchiveAccess: ngp.ArchiveFull, DefaultAcfaAccess: ngp.AcfaForbid, DefaultVideowallAccess: ngp.VideowallForbid, DefaultPluginAccess: ngp.PluginForbid, DefaultMacrosAccess: ngp.MacrosForbid},
		},
		groups: map[string]map[string]ngp.GroupPermissions{},
		objects: map[string]ngp.ObjectsPermissions{roleID: {
			CameraAccess: map[string]ngp.CameraAccess{cameraID: ngp.CameraOnlyArchive},
		}},
		macros: map[string][]ngp.MacroPermission{roleID: {{ID: macroID, Access: ngp.MacrosFull}, {ID: "70000002-0000-4000-8000-000000000000", Access: ngp.MacrosFull, Inherited: true}}},
		kv:     map[string]ngp.KVRecord{},
	}
}

func (f *fakeNGP) Roles(context.Context) ([]ngp.Role, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ngp.Role(nil), f.roles...), nil
}

func (f *fakeNGP) Users(_ context.Context, page ngp.UserPage) (ngp.UsersPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	start := 0
	if page.PageToken != "" {
		start, _ = strconv.Atoi(page.PageToken)
	}
	size := int(page.PageSize)
	if size <= 0 {
		size = 100
	}
	end := min(start+size, len(f.users))
	out := ngp.UsersPage{Users: append([]ngp.User(nil), f.users[start:end]...), Assignments: append([]ngp.UserAssignment(nil), f.assignments...)}
	if end < len(f.users) {
		out.NextPageToken = strconv.Itoa(end)
	}
	return out, nil
}

func (f *fakeNGP) Policies(context.Context) (ngp.Policies, error) { return ngp.Policies{}, nil }

func (f *fakeNGP) GlobalPermissions(_ context.Context, ids []string) (map[string]ngp.GlobalPermissions, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]ngp.GlobalPermissions{}
	for _, id := range ids {
		out[id] = f.global[id]
	}
	return out, nil
}

func (f *fakeNGP) GroupsPermissions(_ context.Context, role string) (map[string]ngp.GroupPermissions, error) {
	return f.groups[role], nil
}

func (f *fakeNGP) MacrosPermissions(_ context.Context, role string) ([]ngp.MacroPermission, error) {
	return f.macros[role], nil
}

func (f *fakeNGP) ObjectPermissions(_ context.Context, node, role string, ids ngp.ObjectIDs) (ngp.ObjectsPermissions, []string, error) {
	f.mu.Lock()
	if f.objectReqs == nil {
		f.objectReqs = map[string]ngp.ObjectIDs{}
	}
	f.objectReqs[node] = ids
	f.mu.Unlock()
	if f.objectErr != nil {
		return ngp.ObjectsPermissions{}, nil, f.objectErr
	}
	return f.objects[role], nil, nil
}

func (f *fakeNGP) UserGlobalPermissions(context.Context) (map[string]ngp.GlobalPermissions, error) {
	return f.caller, nil
}

func (f *fakeNGP) ChangeSecurityConfig(context.Context, ngp.SecurityChange) error {
	return errors.New("запись модели в этом тесте не ожидается")
}

func (f *fakeNGP) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	return []ngp.NodeInfo{{UID: "hosts/Node1", Name: "Node1", Allocated: true}}, nil
}

func (f *fakeNGP) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []ngp.KVRecord
	for key, record := range f.kv {
		if len(items) > 0 && key != items[0].Key {
			continue
		}
		out = append(out, ngp.KVRecord{Key: key, Revision: record.Revision, Value: append([]byte(nil), record.Value...)})
	}
	return out, nil
}

func (f *fakeNGP) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.commits++
	var updated []ngp.KVRecord
	for _, record := range set {
		current, exists := f.kv[record.Key]
		if exists != (record.Revision != "") || exists && current.Revision != record.Revision {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
		revision := "1"
		if exists {
			n, _ := strconv.Atoi(current.Revision)
			revision = strconv.Itoa(n + 1)
		}
		f.kv[record.Key] = ngp.KVRecord{Key: record.Key, Revision: revision, Value: append([]byte(nil), record.Value...)}
		updated = append(updated, ngp.KVRecord{Key: record.Key, Revision: revision})
	}
	return ngp.KVCommitResult{Updated: updated}, nil
}

func (f *fakeNGP) service() *access.Service {
	return access.New(f, f, func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
}

func testIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "10000000-0000-4000-8000-000000000000", Name: "Домен"},
		Nodes:   []index.Node{{UID: "hosts/Node1", ID: "Node1", Name: "Node1", Allocated: true}},
		Devices: []index.Device{{UID: "hosts/Node1/DeviceIpint.1", NodeUID: "hosts/Node1"}},
		Cameras: []index.Camera{{AccessPoint: cameraID, DeviceID: "hosts/Node1/DeviceIpint.1", Name: "Камера", Enabled: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func seedRolesMap(t *testing.T, f *fakeNGP) {
	t.Helper()
	value, err := json.Marshal(access.NewRolesMap(map[string]string{adminID: access.BuiltinAdminRoleID}))
	if err != nil {
		t.Fatal(err)
	}
	f.kv[access.RolesMapKey] = ngp.KVRecord{Key: access.RolesMapKey, Revision: "1", Value: value}
}

func TestSnapshotVersionETag(t *testing.T) {
	f := newFake()
	seedRolesMap(t, f)
	s := f.service()
	first, err := s.Snapshot(context.Background(), ngp.Session{UserID: userID}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if first.Version == "" || !strings.Contains(first.Version, ".1") {
		t.Fatalf("первая версия = %q", first.Version)
	}
	if len(first.Roles) != 2 {
		t.Fatalf("роли: %+v", first.Roles)
	}
	byID := map[string]access.Role{}
	for _, role := range first.Roles {
		byID[role.ID] = role
	}
	if !byID[adminID].Global.Unr {
		t.Fatalf("встроенная роль не переведена: %+v", first.Roles)
	}
	if byID[roleID].ObjectAccessCount != 2 {
		t.Fatalf("objectAccessCount = %d, ожидали камеру и макрос", first.Roles[1].ObjectAccessCount)
	}
	second, err := s.Snapshot(context.Background(), ngp.Session{UserID: userID}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != first.Version {
		t.Fatalf("чтение изменило версию: %q → %q", first.Version, second.Version)
	}
}

func TestVersionBumpsOnBypassEdit(t *testing.T) {
	f := newFake()
	s := f.service()
	first, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	f.roles[1].Comment = "правка мимо бакенда"
	second, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if second.Version == first.Version || !strings.HasSuffix(second.Version, ".2") {
		t.Fatalf("версия после внешней правки = %q, была %q", second.Version, first.Version)
	}
	third, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if third.Version != second.Version {
		t.Fatalf("повторное чтение изменило версию: %q → %q", second.Version, third.Version)
	}
}

func TestVersionPendingBlocksUntilExpiry(t *testing.T) {
	f := newFake()
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s := f.service()
	s.Now = func() time.Time { return now }
	first, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	var record access.VersionRecord
	if err := json.Unmarshal(f.kv[access.VersionKey].Value, &record); err != nil {
		t.Fatal(err)
	}
	record.Pending = &access.Pending{Owner: "writer", Expected: 1, Deadline: now.Add(time.Minute)}
	value, _ := json.Marshal(record)
	f.kv[access.VersionKey] = ngp.KVRecord{Key: access.VersionKey, Revision: "2", Value: value}
	f.roles[1].Comment = "другая правка"
	second, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if second.Version != first.Version {
		t.Fatalf("активный захват не удержал версию: %q → %q", first.Version, second.Version)
	}
	now = now.Add(2 * time.Minute)
	third, err := s.Snapshot(context.Background(), ngp.Session{}, testIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if third.Version == first.Version {
		t.Fatal("просроченный захват не позволил поднять версию")
	}
}

func TestUsersPagesAndQuery(t *testing.T) {
	f := newFake()
	f.users = nil
	for n := range 387 {
		f.users = append(f.users, ngp.User{ID: fmt.Sprintf("90000000-0000-4000-8000-%012d", n+1), Login: fmt.Sprintf("user%03d", n+1), Name: fmt.Sprintf("Пользователь %03d", n+1), Email: fmt.Sprintf("user%03d@example.test", n+1), Enabled: true})
	}
	f.users[0].Name = "Особое имя"
	s := f.service()
	var got []access.User
	cursor := ""
	for {
		page, err := s.Users(context.Background(), ngp.Session{UserID: userID}, access.Page{Limit: 100, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page.Items...)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if len(got) != 387 {
		t.Fatalf("страницы вернули %d пользователей", len(got))
	}
	f.caller = map[string]ngp.GlobalPermissions{roleID: {FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup}}}
	for query, want := range map[string]int{"user387": 1, "Особое ИМЯ": 1, "USER387@EXAMPLE.TEST": 1} {
		page, err := s.Users(context.Background(), ngp.Session{UserID: userID}, access.Page{Q: query})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != want {
			t.Errorf("q=%q: %d строк, ожидали %d", query, len(page.Items), want)
		}
	}
	_, err := s.Users(context.Background(), ngp.Session{}, access.Page{Cursor: "чужой"})
	assertProblem(t, err, http.StatusUnprocessableEntity, "INVALID_CURSOR")
}

func TestEmailHiddenForPlainUser(t *testing.T) {
	f := newFake()
	s := f.service()
	page, err := s.Users(context.Background(), ngp.Session{UserID: otherID}, access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range page.Items {
		if user.ID == otherID && user.Email != "olga@example.test" {
			t.Errorf("своя почта скрыта: %+v", user)
		}
		if user.ID != otherID && user.Email != "" {
			t.Errorf("чужая почта видна обычному пользователю: %+v", user)
		}
	}
	f.caller = map[string]ngp.GlobalPermissions{"other-role": {UnrestrictedAccess: ngp.UnrestrictedYes}}
	page, err = s.Users(context.Background(), ngp.Session{UserID: otherID}, access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].Email != "" {
		t.Fatal("unrestricted_access другой роли выдал чужую почту как у встроенного администратора")
	}
	f.caller = map[string]ngp.GlobalPermissions{roleID: {FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup}}}
	page, err = s.Users(context.Background(), ngp.Session{UserID: otherID}, access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].Email == "" {
		t.Fatal("USERS_RIGHTS_SETUP не открыл почту")
	}
}

func TestGroupsEmpty(t *testing.T) {
	page, err := newFake().service().Groups(context.Background(), ngp.Session{}, access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 || page.NextCursor != "" || page.Total == nil || *page.Total != 0 {
		t.Fatalf("группы не пустые: %+v", page)
	}
}

func TestRoleObjectsCountMatches(t *testing.T) {
	f := newFake()
	s := f.service()
	page, err := s.RoleObjects(context.Background(), ngp.Session{}, roleID, testIndex(t), access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("объекты роли: %+v", page.Items)
	}
	if page.Items[0].ObjectID != cameraID || page.Items[0].Levels["cam"] != "ONLY_ARCHIVE" {
		t.Errorf("камера роли: %+v", page.Items[0])
	}
	if page.Items[1].ObjectID != "macro:"+extid.FromNGP(macroID) || page.Items[1].Levels["macro"] != "FULL" {
		t.Errorf("макрос роли: %+v", page.Items[1])
	}
	_, err = s.RoleObjects(context.Background(), ngp.Session{}, "нет", testIndex(t), access.Page{})
	assertProblem(t, err, http.StatusNotFound, problem.CodeNotFound)
}

func assertProblem(t *testing.T, err error, status int, code string) {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != status || p.Code != code {
		t.Fatalf("ошибка = %v, ожидали %d %s", err, status, code)
	}
}

func TestHistoryNewestFirstAndQuery(t *testing.T) {
	f := newFake()
	for i, at := range []string{"2026-10-28T13:03:00Z", "2026-10-29T06:41:00Z", "2026-10-27T06:41:00Z"} {
		id := fmt.Sprintf("e000000%d-0000-4000-8000-000000000000", i+1)
		value := []byte(fmt.Sprintf(`{"id":%q,"at":%q,"actor":"admin","text":%q}`, id, at, "изменение "+strconv.Itoa(i+1)))
		f.kv[access.HistoryKey(at, id)] = ngp.KVRecord{Key: access.HistoryKey(at, id), Revision: "1", Value: value}
	}
	s := f.service()
	page, err := s.History(context.Background(), ngp.Session{}, access.Page{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("первая страница истории: %+v", page)
	}
	var first struct {
		At string `json:"at"`
	}
	if err := json.Unmarshal(page.Items[0], &first); err != nil {
		t.Fatal(err)
	}
	if first.At != "2026-10-29T06:41:00Z" {
		t.Fatalf("первая запись не самая новая: %+v", first)
	}
	second, err := s.History(context.Background(), ngp.Session{}, access.Page{Limit: 2, Cursor: page.NextCursor})
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" {
		t.Fatalf("вторая страница истории: %+v, %v", second, err)
	}
	found, err := s.History(context.Background(), ngp.Session{}, access.Page{Q: "ИЗМЕНЕНИЕ 2"})
	if err != nil || len(found.Items) != 1 {
		t.Fatalf("поиск истории: %+v, %v", found, err)
	}
	cells, err := s.CellHistory(context.Background(), ngp.Session{}, access.Page{})
	if err != nil || len(cells.Items) != 0 {
		t.Fatalf("пустая cellHistory: %+v, %v", cells, err)
	}
}

func TestRoleObjectsSkipsOnlyUnavailableNode(t *testing.T) {
	f := newFake()
	f.objectErr = problem.New(http.StatusForbidden, problem.CodePermissionDenied, "запрещено")
	_, err := f.service().RoleObjects(context.Background(), ngp.Session{}, roleID, testIndex(t), access.Page{})
	assertProblem(t, err, http.StatusForbidden, problem.CodePermissionDenied)

	f.objectErr = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "узел недоступен")
	page, err := f.service().RoleObjects(context.Background(), ngp.Session{}, roleID, testIndex(t), access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || !strings.HasPrefix(page.Items[0].ObjectID, "macro:") {
		t.Fatalf("после отказа узла остались не только макросы: %+v", page.Items)
	}
}
