package access_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type recordedCall struct {
	name  string
	roles map[string]ngp.ObjectsPermissions
}

type recordingSecurity struct {
	*fakeNGP
	callMu       sync.Mutex
	calls        []recordedCall
	roleReads    int
	bypassRead   int
	bypass       func()
	failAt       string
	failAfter    bool
	failedObject string
	blockChange  chan struct{}
	policies     ngp.Policies
	groupDelay   time.Duration
	groupActive  int
	maxGroup     int
	kvSets       [][]ngp.KVRecord
}

func newRecordingSecurity() *recordingSecurity {
	f := &recordingSecurity{fakeNGP: newFake(), policies: ngp.Policies{Password: &ngp.PasswordPolicy{
		MinimumPasswordLength: 8, Complexity: ngp.PasswordComplexityLoginAndPassword,
	}}}
	f.caller = map[string]ngp.GlobalPermissions{access.BuiltinAdminRoleID: {
		UnrestrictedAccess: ngp.UnrestrictedYes, UserRightsSetupAccess: ngp.UserRightsAll,
		FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup},
	}}
	return f
}

func (f *recordingSecurity) record(call recordedCall) {
	f.callMu.Lock()
	defer f.callMu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *recordingSecurity) callSnapshot() []recordedCall {
	f.callMu.Lock()
	defer f.callMu.Unlock()
	return append([]recordedCall(nil), f.calls...)
}

func (f *recordingSecurity) resetWrites() {
	f.callMu.Lock()
	f.calls = nil
	f.kvSets = nil
	f.callMu.Unlock()
	f.mu.Lock()
	f.commits = 0
	f.mu.Unlock()
}

func (f *recordingSecurity) fail(name string) error {
	if f.failAt != name {
		return nil
	}
	return status.Error(codes.Internal, "Operation failed")
}

func (f *recordingSecurity) KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	f.callMu.Lock()
	f.kvSets = append(f.kvSets, append([]ngp.KVRecord(nil), set...))
	f.callMu.Unlock()
	return f.fakeNGP.KVCommit(ctx, set)
}

func (f *recordingSecurity) Roles(ctx context.Context) ([]ngp.Role, error) {
	f.callMu.Lock()
	f.roleReads++
	read := f.roleReads
	bypass := f.bypass
	f.callMu.Unlock()
	if read == f.bypassRead && bypass != nil {
		f.mu.Lock()
		bypass()
		f.mu.Unlock()
	}
	return f.fakeNGP.Roles(ctx)
}

func (f *recordingSecurity) Policies(context.Context) (ngp.Policies, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policies, nil
}

func (f *recordingSecurity) GroupsPermissions(_ context.Context, role string) (map[string]ngp.GroupPermissions, error) {
	if f.groupDelay > 0 {
		f.callMu.Lock()
		f.groupActive++
		f.maxGroup = max(f.maxGroup, f.groupActive)
		f.callMu.Unlock()
		time.Sleep(f.groupDelay)
		f.callMu.Lock()
		f.groupActive--
		f.callMu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.groups[role], nil
}

func (f *recordingSecurity) MacrosPermissions(_ context.Context, role string) ([]ngp.MacroPermission, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ngp.MacroPermission(nil), f.macros[role]...), nil
}

func (f *recordingSecurity) ObjectPermissions(_ context.Context, _, role string, _ ngp.ObjectIDs) (ngp.ObjectsPermissions, []string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.objectErr != nil {
		return ngp.ObjectsPermissions{}, nil, f.objectErr
	}
	return f.objects[role], nil, nil
}

func (f *recordingSecurity) UserGlobalPermissions(context.Context) (map[string]ngp.GlobalPermissions, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.caller, nil
}

func (f *recordingSecurity) ChangeSecurityConfig(_ context.Context, change ngp.SecurityChange) error {
	f.record(recordedCall{name: fmt.Sprintf("change:addAssign=%d", len(change.AddedAssignments))})
	if err := f.fail("change"); err != nil && !f.failAfter {
		return err
	}
	if f.blockChange != nil {
		<-f.blockChange
	}
	f.mu.Lock()
	for _, id := range change.RemovedUsers {
		f.users = slices.DeleteFunc(f.users, func(u ngp.User) bool { return u.ID == id })
		f.assignments = slices.DeleteFunc(f.assignments, func(a ngp.UserAssignment) bool { return a.UserID == id })
	}
	for _, id := range change.RemovedRoles {
		f.roles = slices.DeleteFunc(f.roles, func(r ngp.Role) bool { return r.ID == id })
		f.assignments = slices.DeleteFunc(f.assignments, func(a ngp.UserAssignment) bool { return a.RoleID == id })
	}
	for _, a := range change.RemovedAssignments {
		f.assignments = slices.DeleteFunc(f.assignments, func(x ngp.UserAssignment) bool { return x == a })
	}
	for _, role := range change.ModifiedRoles {
		for i := range f.roles {
			if f.roles[i].ID == role.ID {
				f.roles[i] = role
			}
		}
	}
	for _, user := range change.ModifiedUsers {
		for i := range f.users {
			if f.users[i].ID == user.ID {
				f.users[i] = user
			}
		}
	}
	f.roles = append(f.roles, change.AddedRoles...)
	f.users = append(f.users, change.AddedUsers...)
	f.assignments = append(f.assignments, change.AddedAssignments...)
	f.mu.Unlock()
	if err := f.fail("change"); err != nil {
		return err
	}
	return nil
}

func (f *recordingSecurity) SetPasswords(_ context.Context, _ []ngp.PasswordAssignment) error {
	f.record(recordedCall{name: "passwords"})
	return f.fail("passwords")
}

func (f *recordingSecurity) SetGlobalPermissions(_ context.Context, permissions map[string]ngp.GlobalPermissions) error {
	f.record(recordedCall{name: "global"})
	if err := f.fail("global"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, value := range permissions {
		f.global[id] = value
	}
	return nil
}

func (f *recordingSecurity) SetGroupsPermissions(_ context.Context, permissions map[string]map[string]ngp.GroupPermissions) ([]string, error) {
	f.record(recordedCall{name: "groups"})
	if err := f.fail("groups"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for role, groups := range permissions {
		current := f.groups[role]
		if current == nil {
			current = map[string]ngp.GroupPermissions{}
		}
		for id, value := range groups {
			current[id] = value
		}
		f.groups[role] = current
	}
	return nil, nil
}

func (f *recordingSecurity) SetMacrosPermissions(_ context.Context, role string, permissions map[string]ngp.MacrosAccess) error {
	f.record(recordedCall{name: "macros"})
	if err := f.fail("macros"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, value := range permissions {
		rows := f.macros[role]
		rows = slices.DeleteFunc(rows, func(row ngp.MacroPermission) bool { return row.ID == id })
		if value != ngp.MacrosUnspecified {
			rows = append(rows, ngp.MacroPermission{ID: id, Access: value})
		}
		f.macros[role] = rows
	}
	return nil
}

func (f *recordingSecurity) SetObjectPermissions(_ context.Context, node string, permissions map[string]ngp.ObjectsPermissions) ([]string, error) {
	f.record(recordedCall{name: "object:" + node, roles: permissions})
	if err := f.fail("object"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	failed := []string{}
	for role, update := range permissions {
		current := f.objects[role]
		if current.CameraAccess == nil {
			current.CameraAccess = map[string]ngp.CameraAccess{}
		}
		for id, value := range update.CameraAccess {
			if id == f.failedObject {
				failed = append(failed, id)
				continue
			}
			if value == ngp.CameraUnspecified {
				delete(current.CameraAccess, id)
			} else {
				current.CameraAccess[id] = value
			}
		}
		f.objects[role] = current
	}
	return failed, nil
}

func (f *fakeNGP) SetPasswords(context.Context, []ngp.PasswordAssignment) error {
	return errors.New("запись паролей в этом тесте не ожидается")
}
func (f *fakeNGP) SetGlobalPermissions(context.Context, map[string]ngp.GlobalPermissions) error {
	return errors.New("запись глобальных прав в этом тесте не ожидается")
}
func (f *fakeNGP) SetGroupsPermissions(context.Context, map[string]map[string]ngp.GroupPermissions) ([]string, error) {
	return nil, errors.New("запись прав папок в этом тесте не ожидается")
}
func (f *fakeNGP) SetMacrosPermissions(context.Context, string, map[string]ngp.MacrosAccess) error {
	return errors.New("запись прав макросов в этом тесте не ожидается")
}
func (f *fakeNGP) SetObjectPermissions(context.Context, string, map[string]ngp.ObjectsPermissions) ([]string, error) {
	return nil, errors.New("запись объектных прав в этом тесте не ожидается")
}

func applyFixture(t *testing.T) (*recordingSecurity, *access.Service, string, *index.Index) {
	return applyFixturePrepared(t, nil)
}

func applyFixturePrepared(t *testing.T, prepare func(*recordingSecurity)) (*recordingSecurity, *access.Service, string, *index.Index) {
	t.Helper()
	f := newRecordingSecurity()
	if prepare != nil {
		prepare(f)
	}
	seedRolesMap(t, f.fakeNGP)
	s := access.New(f, f, func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) })
	s.Now = func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }
	idx := testIndex(t)
	snapshot, err := s.Snapshot(context.Background(), ngp.Session{UserID: userID}, idx)
	if err != nil {
		t.Fatal(err)
	}
	f.resetWrites()
	return f, s, snapshot.Version, idx
}

func applySession() ngp.Session { return ngp.Session{UserID: userID, Login: "root"} }

func applyBody(version string, changes ...access.Change) access.ApplyRequest {
	return access.ApplyRequest{Version: version, Changes: changes, History: []json.RawMessage{}, CellHistory: []json.RawMessage{}}
}

func rawJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func setChange(kind, id string, value any) access.Change {
	return access.Change{Kind: kind, ID: id, Op: "set", Value: rawJSON(&testing.T{}, value)}
}

func roleDocument(id, name string) map[string]any {
	return map[string]any{
		"id": id, "name": name, "comment": "прежний", "loginSchedule": 0,
		"supervision": map[string]any{"roleId": nil, "login": false, "export": false},
		"global": map[string]any{
			"unr": false, "feat": []string{"WEB_UI_LOGIN"}, "ur": "NO", "map": "VIEW", "alert": "FULL", "bm": "PROTECT", "depth": 0, "restr": map[string]bool{},
		},
		"kindAccess": map[string]string{
			"cam": "MON", "arch": "FULL", "mic": "FORBID", "spk": "PLAY", "sens": "FORBID", "relay": "FORBID", "pos": "TITLES", "macro": "FORBID", "acfa": "FORBID", "vw": "FORBID", "plug": "FORBID",
		},
		"folderAccess": map[string]map[string]string{}, "objectAccessCount": 2,
	}
}

func userDocument(id, login string, roles ...string) map[string]any {
	return map[string]any{
		"id": id, "login": login, "name": "Пользователь", "email": "", "enabled": true,
		"roleIds": roles, "roleUntil": map[string]string{}, "lastLoginDate": nil, "expiresDate": nil,
		"createdDate": "2026-10-29", "webSessions": 0, "mobileSessions": 0, "catalogId": nil,
	}
}

func changedRole(t *testing.T, id string, edit func(map[string]any)) access.Change {
	t.Helper()
	doc := roleDocument(id, "Оператор")
	edit(doc)
	return access.Change{Kind: "role", ID: id, Op: "set", Value: rawJSON(t, doc)}
}

func changedUser(t *testing.T, id, login string, edit func(map[string]any)) access.Change {
	t.Helper()
	doc := userDocument(id, login, roleID)
	edit(doc)
	return access.Change{Kind: "user", ID: id, Op: "set", Value: rawJSON(t, doc)}
}

func applyCalls(f *recordingSecurity) []string {
	calls := f.callSnapshot()
	out := make([]string, 0, len(calls))
	for _, call := range calls {
		out = append(out, call.name)
	}
	return out
}

func TestApplyDryRunNoWrite(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) { doc["name"] = "Проверка" }))
	req.DryRun = true
	result, err := s.Apply(context.Background(), applySession(), req, idx)
	if err != nil || result.Applied || result.Access != nil {
		t.Fatalf("dryRun = %+v, %v", result, err)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("dryRun пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyStale412(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	_, err := s.Apply(context.Background(), applySession(), applyBody(""), idx)
	assertProblem(t, err, http.StatusUnprocessableEntity, problem.CodeValidationFailed)
	_, err = s.Apply(context.Background(), applySession(), applyBody("stale"), idx)
	p := problemOf(t, err)
	if p.Status != http.StatusPreconditionFailed || p.Code != problem.CodeVersionMismatch || p.Current == nil {
		t.Fatalf("старая версия: %+v", p)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("отказ версии пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
	_ = version
}

func TestApplyConcurrent412(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.blockChange = make(chan struct{})
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) { doc["comment"] = "гонка" }))
	type outcome struct {
		result access.ApplyResult
		err    error
	}
	results := make(chan outcome, 2)
	go func() {
		result, err := s.Apply(context.Background(), applySession(), req, idx)
		results <- outcome{result, err}
	}()
	time.Sleep(30 * time.Millisecond)
	go func() {
		result, err := s.Apply(context.Background(), applySession(), req, idx)
		results <- outcome{result, err}
	}()
	time.Sleep(30 * time.Millisecond)
	close(f.blockChange)
	success, conflict := 0, 0
	for range 2 {
		out := <-results
		if out.err == nil && out.result.Applied {
			success++
			continue
		}
		var p *problem.Problem
		if errors.As(out.err, &p) && ((p.Status == http.StatusPreconditionFailed && p.Code == problem.CodeVersionMismatch) || (p.Status == http.StatusConflict && p.Code == problem.CodeBusy)) {
			conflict++
		} else {
			t.Fatalf("неожиданный исход гонки: %+v, %v", out.result, out.err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("гонка: success=%d conflict=%d", success, conflict)
	}
}

func TestApplySelfLockout(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	req := applyBody(version, changedUser(t, userID, "root", func(doc map[string]any) { doc["roleIds"] = []string{} }))
	_, err := s.Apply(context.Background(), applySession(), req, idx)
	assertProblem(t, err, http.StatusConflict, "SELF_LOCKOUT")
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("SELF_LOCKOUT пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyPasswordNotAdmin(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.kv[access.PasswordsKey] = ngp.KVRecord{Key: access.PasswordsKey, Revision: "1", Value: rawJSON(t, access.NewPasswords(map[string]access.PasswordFlags{
		otherID: {HasPassword: true, PasswordByAdmin: false},
	}))}
	req := applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) { doc["roleIds"] = []string{roleID, adminID} }))
	_, err := s.Apply(context.Background(), applySession(), req, idx)
	p := problemOf(t, err)
	if p.Status != http.StatusConflict || p.Code != "PASSWORD_NOT_ADMIN" || p.Field != "roleIds" || p.Params["id"] != otherID {
		t.Fatalf("PASSWORD_NOT_ADMIN: %+v", p)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("отказ пароля пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyNodeDownNotApplied(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.failedObject = cameraID
	req := applyBody(version, access.Change{Kind: "roleObject", ID: roleID, Op: "set", Value: rawJSON(t, map[string]any{
		"objectId": cameraID, "levels": map[string]string{"cam": "FULL"},
	})})
	result, err := s.Apply(context.Background(), applySession(), req, idx)
	if err != nil || !result.Applied || result.Access == nil {
		t.Fatalf("apply = %+v, %v", result, err)
	}
	if len(result.NotApplied) != 1 || result.NotApplied[0].RoleID != roleID || result.NotApplied[0].Code != "SERVER_OFFLINE" || result.NotApplied[0].Cluster == "" || result.NotApplied[0].ServerID == "" {
		t.Fatalf("notApplied = %+v", result.NotApplied)
	}
	role := result.Access.Roles[slices.IndexFunc(result.Access.Roles, func(r access.Role) bool { return r.ID == roleID })]
	if len(role.Spread) != 1 || role.Spread[0].State != "pending" || role.Spread[0].Cluster != result.NotApplied[0].Cluster {
		t.Fatalf("spread = %+v", role.Spread)
	}
}

func TestApplyRetryClusters(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.failedObject = cameraID
	change := access.Change{Kind: "roleObject", ID: roleID, Op: "set", Value: rawJSON(t, map[string]any{
		"objectId": cameraID, "levels": map[string]string{"cam": "FULL"},
	})}
	first, err := s.Apply(context.Background(), applySession(), applyBody(version, change), idx)
	if err != nil || len(first.NotApplied) != 1 {
		t.Fatalf("первый apply = %+v, %v", first, err)
	}
	f.failedObject = ""
	f.resetWrites()
	second, err := s.Apply(context.Background(), applySession(), access.ApplyRequest{
		Version: first.Access.Version, Changes: []access.Change{}, History: []json.RawMessage{}, CellHistory: []json.RawMessage{}, RetryClusters: []string{first.NotApplied[0].Cluster},
	}, idx)
	if err != nil || !second.Applied || len(second.NotApplied) != 0 {
		t.Fatalf("retry = %+v, %v", second, err)
	}
	for _, role := range second.Access.Roles {
		if role.ID == roleID && len(role.Spread) != 0 {
			t.Fatalf("после retry spread = %+v", role.Spread)
		}
	}
	if got := f.objects[roleID].CameraAccess[cameraID]; got != ngp.CameraFull {
		t.Fatalf("повтор не записал права: %v", got)
	}
}

func TestApplyRevokeBeforeGrant(t *testing.T) {
	const otherRole = "80000009-0000-4000-8000-000000000000"
	f, s, version, idx := applyFixturePrepared(t, func(f *recordingSecurity) {
		f.roles = append(f.roles, ngp.Role{ID: otherRole, Name: "Другая"})
		f.global[otherRole] = ngp.GlobalPermissions{UserRightsSetupAccess: ngp.UserRightsNo}
		f.objects[otherRole] = ngp.ObjectsPermissions{CameraAccess: map[string]ngp.CameraAccess{cameraID: ngp.CameraFull}}
		f.assignments = slices.DeleteFunc(f.assignments, func(a ngp.UserAssignment) bool { return a.UserID == otherID })
	})
	revoke := access.Change{Kind: "roleObject", ID: otherRole, Op: "set", Value: rawJSON(t, map[string]any{
		"objectId": cameraID, "levels": map[string]string{"cam": "FORBID"},
	})}
	grant := access.Change{Kind: "roleObject", ID: roleID, Op: "set", Value: rawJSON(t, map[string]any{
		"objectId": cameraID, "levels": map[string]string{"cam": "FULL"},
	})}
	assign := changedUser(t, otherID, "olga", func(doc map[string]any) { doc["roleIds"] = []string{roleID} })
	result, err := s.Apply(context.Background(), applySession(), applyBody(version, grant, revoke, assign), idx)
	if err != nil || !result.Applied {
		t.Fatalf("apply = %+v, %v", result, err)
	}
	calls := f.callSnapshot()
	revokeAt, grantAt, assignAt := -1, -1, -1
	for i, call := range calls {
		for role, permissions := range call.roles {
			if role == otherRole && permissions.CameraAccess[cameraID] == ngp.CameraForbid {
				revokeAt = i
			}
			if role == roleID && permissions.CameraAccess[cameraID] == ngp.CameraFull {
				grantAt = i
			}
		}
		if strings.HasPrefix(call.name, "change:addAssign=") && call.name != "change:addAssign=0" {
			assignAt = i
		}
	}
	if revokeAt < 0 || grantAt <= revokeAt || assignAt <= grantAt {
		t.Fatalf("порядок: revoke=%d grant=%d assign=%d calls=%v", revokeAt, grantAt, assignAt, applyCalls(f))
	}
}

func TestApplyNoPasswordInHistory(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	const marker = "Abcdef12-UNIQUE-MARKER"
	var logs bytes.Buffer
	s.Log = slog.New(slog.NewJSONHandler(&logs, nil))
	change := changedUser(t, otherID, "olga", func(doc map[string]any) { doc["password"] = marker })
	req := applyBody(version, change)
	req.History = []json.RawMessage{rawJSON(t, map[string]any{"text": "Смена пароля", "userId": otherID})}
	req.CellHistory = []json.RawMessage{rawJSON(t, map[string]any{"roleId": roleID, "key": cameraID, "field": "cam", "from": nil, "to": "FULL"})}
	result, err := s.Apply(context.Background(), applySession(), req, idx)
	if err != nil {
		t.Fatal(err)
	}
	response := rawJSON(t, result)
	if bytes.Contains(response, []byte(marker)) || bytes.Contains(logs.Bytes(), []byte(marker)) {
		t.Fatal("пароль попал в ответ или журнал")
	}
	for key, record := range f.kv {
		if bytes.Contains(record.Value, []byte(marker)) {
			t.Fatalf("пароль попал в SharedKV %s", key)
		}
	}
	page, err := s.Users(context.Background(), applySession(), access.Page{})
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range page.Items {
		if user.ID == otherID && (!user.HasPassword || !user.PasswordByAdmin) {
			t.Fatalf("признаки пароля = %+v", user)
		}
	}
}

func TestApplyUnknownOutcomeBumps(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.failAt = "change"
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) { doc["comment"] = "неизвестно" }))
	result, err := s.Apply(context.Background(), applySession(), req, idx)
	if err != nil || !result.Applied || result.Access == nil || result.Access.Version == version {
		t.Fatalf("неизвестный исход = %+v, %v", result, err)
	}
	if got := strings.Join(applyCalls(f), ","); got != "change:addAssign=0" {
		t.Fatalf("запись повторена вслепую: %s", got)
	}
	var record access.VersionRecord
	if err := json.Unmarshal(f.kv[access.VersionKey].Value, &record); err != nil || record.Pending != nil || record.Version() != result.Access.Version {
		t.Fatalf("итоговая версия = %+v, %v", record, err)
	}
}

func TestApplyBypassEdit412(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.bypassRead = 2
	f.bypass = func() { f.roles[1].Comment = "мимо бакенда" }
	req := applyBody(version, changedRole(t, roleID, func(doc map[string]any) { doc["comment"] = "наш" }))
	_, err := s.Apply(context.Background(), applySession(), req, idx)
	assertProblem(t, err, http.StatusPreconditionFailed, problem.CodeVersionMismatch)
	if len(applyCalls(f)) != 0 {
		t.Fatalf("после внешней правки пошла запись: %v", applyCalls(f))
	}
}

func TestApply403WholeBatch(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	f.caller = map[string]ngp.GlobalPermissions{roleID: {
		UserRightsSetupAccess: ngp.UserRightsAll, FeatureAccess: []ngp.FeatureAccess{ngp.FeatureUsersRightsSetup},
	}}
	allowed := changedUser(t, otherID, "olga", func(doc map[string]any) { doc["name"] = "Разрешённая" })
	forbidden := changedUser(t, userID, "root", func(doc map[string]any) {
		doc["password"] = "Abcdef12"
		doc["roleIds"] = []string{adminID}
	})
	_, err := s.Apply(context.Background(), applySession(), applyBody(version, allowed, forbidden), idx)
	assertProblem(t, err, http.StatusForbidden, problem.CodePermissionDenied)
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("часть пакета записана: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyUnsupportedKinds(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	for _, kind := range []string{"group", "catalog"} {
		_, err := s.Apply(context.Background(), applySession(), applyBody(version, access.Change{Kind: kind, ID: "x", Op: "delete"}), idx)
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != "changes" {
			t.Fatalf("%s: %+v", kind, p)
		}
	}
	_, err := s.Apply(context.Background(), applySession(), applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) {
		doc["roleUntil"] = map[string]string{roleID: "2099-01-01"}
	})), idx)
	p := problemOf(t, err)
	if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeNotSupported || p.Field != "roleUntil" {
		t.Fatalf("roleUntil: %+v", p)
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("неподдержанный пакет пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

// TestApplyKindOutsideEnum: вид вне перечня AccessChange.kind (с 0.53.0 streamGrants снят,
// api/openapi.json, схема AccessChange) — ошибка запроса 422 VALIDATION_FAILED с указателем
// на поле вида, а не NOT_SUPPORTED; пакет не пишется.
func TestApplyKindOutsideEnum(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	for _, kind := range []string{"streamGrants", "bogus", ""} {
		req := applyBody(version,
			changedUser(t, otherID, "olga", func(map[string]any) {}),
			access.Change{Kind: kind, ID: "x", Op: "delete"})
		_, err := s.Apply(context.Background(), applySession(), req, idx)
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != problem.CodeValidationFailed || p.Field != "/changes/1/kind" {
			t.Fatalf("%q: %+v", kind, p)
		}
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("пакет с видом вне перечня пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func problemOf(t *testing.T, err error) *problem.Problem {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("ошибка %v — не Problem", err)
	}
	return p
}

func TestApplyPasswordPolicyBeforeWrite(t *testing.T) {
	f, s, version, idx := applyFixture(t)
	for _, password := range []string{"A1", "aaaaaaaa", "11111111", "xxolga12"} {
		req := applyBody(version, changedUser(t, otherID, "olga", func(doc map[string]any) { doc["password"] = password }))
		_, err := s.Apply(context.Background(), applySession(), req, idx)
		p := problemOf(t, err)
		if p.Status != http.StatusUnprocessableEntity || p.Code != "PASSWORD_POLICY" || p.Field != "password" {
			t.Fatalf("пароль %q: %+v", password, p)
		}
	}
	if len(applyCalls(f)) != 0 || f.commits != 0 {
		t.Fatalf("политика пароля пишет: calls=%v commits=%d", applyCalls(f), f.commits)
	}
}

func TestApplyBuiltinUnchangedWithUnsortedFeaturesAndComment(t *testing.T) {
	_, s, version, idx := applyFixture(t)
	snap, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	var admin access.Role
	for _, r := range snap.Roles {
		if r.Global.Unr {
			admin = r
			break
		}
	}
	raw, err := json.Marshal(admin)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	global := doc["global"].(map[string]any)
	// Неотсортированный feat и функция COMMENT (есть в one-domain.json, отсутствует в NGP):
	// состав поддерживаемых NGP функций встроенной роли не изменился.
	feat := append([]string{"COMMENT"}, admin.Global.Feat...)
	if len(feat) > 2 {
		feat[1], feat[len(feat)-1] = feat[len(feat)-1], feat[1]
	}
	global["feat"] = feat
	changedRaw, _ := json.Marshal(doc)
	req := applyBody(version,
		access.Change{Kind: "role", ID: admin.ID, Op: "set", Value: changedRaw},
		changedUser(t, otherID, "olga", func(u map[string]any) { u["name"] = "Новое имя" }),
	)
	if _, err := s.Apply(context.Background(), applySession(), req, idx); err != nil {
		t.Fatalf("неизменённая встроенная роль с COMMENT/порядком feat отклонена: %v", err)
	}

	// Настоящее изменение feat встроенной роли по-прежнему даёт 409 BUILTIN.
	snap2, err := s.Snapshot(context.Background(), applySession(), idx)
	if err != nil {
		t.Fatal(err)
	}
	global["feat"] = []string{"WEB_UI_LOGIN"}
	spoiledRaw, _ := json.Marshal(doc)
	_, err = s.Apply(context.Background(), applySession(), applyBody(snap2.Version, access.Change{Kind: "role", ID: admin.ID, Op: "set", Value: spoiledRaw}), idx)
	assertProblem(t, err, http.StatusConflict, "BUILTIN")
}
