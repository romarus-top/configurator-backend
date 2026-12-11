package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/access"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/standreset"
)

func TestAccessHTTPReadModel(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	conn := f.conn(t)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	service := access.New(conn, conn, SystemDo(NewSystemLogin(conn, "root", devPassword, time.Now)))
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, IndexSource: staticIndexSource{idx: handlerTestIndex(t)}, Access: service,
	})

	call := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}
	first := call("/access")
	if first.Code != http.StatusOK {
		t.Fatalf("GET /access: %d %s", first.Code, first.Body)
	}
	var snapshot struct {
		Version string `json:"version"`
		Roles   []struct {
			ID                string         `json:"id"`
			ObjectAccessCount int            `json:"objectAccessCount"`
			ObjectAccess      map[string]any `json:"objectAccess"`
		} `json:"roles"`
	}
	if err := json.Unmarshal(first.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Version == "" || first.Header().Get("ETag") != `"`+snapshot.Version+`"` {
		t.Fatalf("version=%q ETag=%q", snapshot.Version, first.Header().Get("ETag"))
	}
	for _, role := range snapshot.Roles {
		if role.ObjectAccess != nil {
			t.Fatal("GET /access вернул objectAccess")
		}
	}
	second := call("/access")
	var repeated struct {
		Version string `json:"version"`
	}
	_ = json.Unmarshal(second.Body.Bytes(), &repeated)
	if repeated.Version != snapshot.Version {
		t.Fatalf("повторный GET изменил версию: %q → %q", snapshot.Version, repeated.Version)
	}

	for _, path := range []string{"/access/users?limit=100", "/access/history", "/access/cell-history"} {
		rec := call(path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := call("/access/users?cursor=чужой"); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("чужой cursor: %d %s", rec.Code, rec.Body)
	}
	objects := call("/access/roles/80000003-0000-4000-8000-000000000000/objects")
	if objects.Code != http.StatusOK {
		t.Fatalf("объекты роли: %d %s", objects.Code, objects.Body)
	}
	var objectPage struct {
		Items []json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(objects.Body.Bytes(), &objectPage)
	for _, role := range snapshot.Roles {
		if role.ID == "80000003-0000-4000-8000-000000000000" && role.ObjectAccessCount != len(objectPage.Items) {
			t.Errorf("objectAccessCount=%d, объектов=%d", role.ObjectAccessCount, len(objectPage.Items))
		}
	}
	if rec := call("/access/roles/00000000-0000-4000-8000-000000000000/objects"); rec.Code != http.StatusNotFound {
		t.Fatalf("неизвестная роль: %d %s", rec.Code, rec.Body)
	}

	ref := call("/reference")
	var reference struct {
		Capabilities struct {
			Operations []string `json:"operations"`
		} `json:"capabilities"`
	}
	_ = json.Unmarshal(ref.Body.Bytes(), &reference)
	for _, operation := range []string{"getAccess", "listAccessUsers", "listAccessHistory", "listAccessCellHistory", "listRoleObjects"} {
		found := false
		for _, declared := range reference.Capabilities.Operations {
			found = found || declared == operation
		}
		if !found {
			t.Errorf("capabilities не объявляет %s", operation)
		}
	}
}

func TestAccessEmailHTTPPlainUser(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	stand := standreset.HTTP{URL: ctl.URL}
	conn := f.conn(t)
	sessions := NewStandDevLogin(conn, "root", devPassword, ActAsPasswords{}, time.Now, stand)
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, IndexSource: staticIndexSource{idx: handlerTestIndex(t)},
		Access: access.New(conn, conn, SystemDo(NewSystemLogin(conn, "root", devPassword, time.Now))),
	})
	req := httptest.NewRequest(http.MethodGet, "/access/users?limit=1000", nil)
	req = req.WithContext(context.WithValue(req.Context(), standRequestKey{}, standRequest{actor: "olga"}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var page struct {
		Items []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	for _, user := range page.Items {
		if user.ID == "90000008-0000-4000-8000-000000000000" {
			if user.Email != "o.smirnova@corp.local" {
				t.Fatalf("своя почта скрыта: %+v", user)
			}
		} else if user.Email != "" {
			t.Fatalf("обычный пользователь увидел чужую почту: %+v", user)
		}
	}
}

func TestAccessVersionBumpsOnBypassEdit(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	ctl := httptest.NewServer(f.server.ControlHandler())
	defer ctl.Close()
	conn := f.conn(t)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: sessions, IndexSource: staticIndexSource{idx: handlerTestIndex(t)},
		Access: access.New(conn, conn, SystemDo(NewSystemLogin(conn, "root", devPassword, time.Now))),
	})
	version := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/access", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /access: %d %s", rec.Code, rec.Body)
		}
		var body struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Version
	}
	first := version()
	resp, err := http.Post(ctl.URL+"/control/security", "application/json", strings.NewReader(`{"bypassEdit":{"modifiedRoles":[{"index":"9745b902-2a36-4035-bdd6-012e0dae66c0","name":"Администратор","comment":"Внешний клиент"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("bypassEdit: %d", resp.StatusCode)
	}
	second := version()
	if second == first {
		t.Fatalf("версия после bypassEdit не изменилась: %q", first)
	}
	if repeated := version(); repeated != second {
		t.Fatalf("повторный GET изменил версию: %q → %q", second, repeated)
	}
}

type tokenSessions string

func (s tokenSessions) Do(ctx context.Context, fn func(context.Context, ngp.Session) error) error {
	return fn(ctx, ngp.Session{Token: string(s), Login: "root"})
}

type recordingIndexSource struct {
	idx    *index.Index
	tokens *[]string
}

func (s recordingIndexSource) Index(_ context.Context, session ngp.Session) (*index.Index, error) {
	*s.tokens = append(*s.tokens, session.Token)
	return s.idx, nil
}

// TestAccessIndexIsSystemWide: снимок и объекты роли строятся по индексу системного сеанса, а не по
// индексу, суженному видимостью вызывающего: иначе хэш прав и версия access зависели бы от того, кто
// читает, и скакали бы между пользователями с разной видимостью (ADR-030).
func TestAccessIndexIsSystemWide(t *testing.T) {
	var f restartableFake
	f.start(t)
	defer stopTreeFake(t, &f)
	conn := f.conn(t)
	var tokens []string
	service := access.New(conn, conn, SystemDo(NewSystemLogin(conn, "root", devPassword, time.Now)))
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: NewDevLogin(conn, "root", devPassword, time.Now), System: tokenSessions("system-token"),
		IndexSource: recordingIndexSource{idx: handlerTestIndex(t), tokens: &tokens}, Access: service,
	})
	for _, path := range []string{"/access", "/access/roles/" + access.BuiltinAdminRoleID + "/objects"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if len(tokens) != 2 || tokens[0] != "system-token" || tokens[1] != "system-token" {
		t.Fatalf("индекс взят сеансами %v, ждём системный дважды", tokens)
	}
}

type accessWriteEnv struct {
	h      http.Handler
	conn   *ngp.Conn
	system func(context.Context, func(context.Context) error) error
}

func newAccessWriteEnv(t *testing.T) accessWriteEnv {
	return newAccessWriteEnvFixture(t, "")
}

func newAccessWriteEnvFixture(t *testing.T, fixturePatch string) accessWriteEnv {
	t.Helper()
	var f restartableFake
	f.start(t)
	t.Cleanup(func() { stopTreeFake(t, &f) })
	if fixturePatch != "" {
		ctl := httptest.NewServer(f.server.ControlHandler())
		t.Cleanup(ctl.Close)
		resp, err := http.Post(ctl.URL+"/control/reset", "application/json", strings.NewReader(`{"fixture":"one-domain","freezeClock":false,"fixturePatch":`+fixturePatch+`}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
			t.Fatalf("fixturePatch: %d", resp.StatusCode)
		}
	}
	conn := f.conn(t)
	system := SystemDo(NewSystemLogin(conn, "root", devPassword, time.Now))
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: NewDevLogin(conn, "root", devPassword, time.Now),
		IndexSource: staticIndexSource{idx: handlerTestIndex(t)}, Access: access.New(conn, conn, system),
	})
	return accessWriteEnv{h: h, conn: conn, system: system}
}

func (e accessWriteEnv) call(method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e accessWriteEnv) version(t *testing.T, path string) string {
	t.Helper()
	rec := e.call(http.MethodGet, path, "", nil)
	var v struct {
		Version string `json:"version"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.Version == "" || rec.Header().Get("ETag") != `"`+v.Version+`"` {
		t.Fatalf("GET %s: %d %s, ETag %q", path, rec.Code, rec.Body, rec.Header().Get("ETag"))
	}
	return v.Version
}

// TestPolicyIfMatch428412: без If-Match — 428, старая версия — 412, правка с текущей — 200 с новой
// версией в ETag, справочник показывает политику; правка без изменений версию не меняет.
func TestPolicyIfMatch428412(t *testing.T) {
	e := newAccessWriteEnv(t)
	v1 := e.version(t, "/access/policy")
	if rec := e.call(http.MethodPatch, "/access/policy", `{"pwdMinLength":12}`, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("без If-Match: %d %s", rec.Code, rec.Body)
	}
	rec := e.call(http.MethodPatch, "/access/policy", `{"pwdMinLength":12,"pwdComplexity":"none","clientIpAllow":[{"address":"10.0.0.0","prefix":8}]}`, map[string]string{"If-Match": `"` + v1 + `"`})
	var got struct {
		Version       string           `json:"version"`
		PwdMinLength  int              `json:"pwdMinLength"`
		PwdComplexity string           `json:"pwdComplexity"`
		ClientIPAllow []access.IPRange `json:"clientIpAllow"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("PATCH: %d %s", rec.Code, rec.Body)
	}
	if got.Version == v1 || rec.Header().Get("ETag") != `"`+got.Version+`"` || got.PwdMinLength != 12 || got.PwdComplexity != "none" || len(got.ClientIPAllow) != 1 {
		t.Fatalf("после PATCH: %+v, ETag %q", got, rec.Header().Get("ETag"))
	}
	if v := e.version(t, "/access/policy"); v != got.Version {
		t.Fatalf("GET после PATCH: %q, ждём %q", v, got.Version)
	}
	if rec := e.call(http.MethodPatch, "/access/policy", `{"singleLogon":true}`, map[string]string{"If-Match": `"` + v1 + `"`}); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("старая версия: %d %s", rec.Code, rec.Body)
	}
	if rec := e.call(http.MethodPatch, "/access/policy", `{"pwdMinLength":12}`, map[string]string{"If-Match": `"` + got.Version + `"`}); rec.Code != http.StatusOK || e.version(t, "/access/policy") != got.Version {
		t.Fatalf("правка без изменений: %d %s", rec.Code, rec.Body)
	}
	var ref struct {
		Access struct {
			PasswordPolicy access.PasswordPolicyRef `json:"passwordPolicy"`
		} `json:"access"`
	}
	if rec := e.call(http.MethodGet, "/reference", "", nil); json.Unmarshal(rec.Body.Bytes(), &ref) != nil || ref.Access.PasswordPolicy != (access.PasswordPolicyRef{MinLength: 12}) {
		t.Fatalf("справочник: %+v", ref.Access.PasswordPolicy)
	}
	// История: верхняя запись — правка политики.
	var hist struct {
		Items []struct {
			Actor string `json:"actor"`
			Text  string `json:"text"`
		} `json:"items"`
	}
	if rec := e.call(http.MethodGet, "/access/history?limit=1", "", nil); json.Unmarshal(rec.Body.Bytes(), &hist) != nil || len(hist.Items) != 1 || hist.Items[0].Actor != "root" || !strings.Contains(hist.Items[0].Text, "политик") {
		t.Fatalf("история: %+v", hist)
	}
}

// TestPolicyTwoFactorStoredByBackend: в NGP нет источника twoFactor (Р-2, вариант А) — бакенд хранит
// значение сам. По умолчанию поля нет (off); PATCH admins меняет только его и версию; значение видно
// в GET; PATCH off возвращает «нет поля»; повтор того же значения версию не меняет.
func TestPolicyTwoFactorStoredByBackend(t *testing.T) {
	e := newAccessWriteEnv(t)
	read := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var m map[string]any
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &m) != nil {
			t.Fatalf("ответ: %d %s", rec.Code, rec.Body)
		}
		return m
	}
	before := read(e.call(http.MethodGet, "/access/policy", "", nil))
	if _, ok := before["twoFactor"]; ok {
		t.Fatalf("по умолчанию twoFactor есть: %v", before)
	}
	v1 := before["version"].(string)
	after := read(e.call(http.MethodPatch, "/access/policy", `{"twoFactor":"admins"}`, map[string]string{"If-Match": `"` + v1 + `"`}))
	if after["twoFactor"] != "admins" || after["version"] == v1 || after["pwdMinLength"] != before["pwdMinLength"] || after["pwdage"] != before["pwdage"] {
		t.Fatalf("после PATCH admins: %v (до %v)", after, before)
	}
	v2 := after["version"].(string)
	if got := read(e.call(http.MethodGet, "/access/policy", "", nil)); got["twoFactor"] != "admins" || got["version"] != v2 {
		t.Fatalf("GET после PATCH: %v", got)
	}
	if got := read(e.call(http.MethodPatch, "/access/policy", `{"twoFactor":"admins"}`, map[string]string{"If-Match": `"` + v2 + `"`})); got["version"] != v2 {
		t.Fatalf("повтор admins сменил версию: %v", got)
	}
	if rec := e.call(http.MethodPatch, "/access/policy", `{"twoFactor":"all"}`, map[string]string{"If-Match": `"` + v2 + `"`}); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "VALIDATION_FAILED") {
		t.Fatalf("значение вне списка: %d %s", rec.Code, rec.Body)
	}
	off := read(e.call(http.MethodPatch, "/access/policy", `{"twoFactor":"off"}`, map[string]string{"If-Match": `"` + v2 + `"`}))
	if _, ok := off["twoFactor"]; ok || off["version"] == v2 {
		t.Fatalf("после PATCH off: %v", off)
	}
}

// TestUnlockHTTP: временная блокировка — 200 с lockedUntil=null и ETag новой версии снимка, история
// с логином; повтор — 200 без новой версии; неизвестный пользователь — 404.
func TestUnlockHTTP(t *testing.T) {
	e := newAccessWriteEnv(t)
	var target ngp.User
	err := e.system(context.Background(), func(ctx context.Context) error {
		page, err := e.conn.Users(ctx, ngp.UserPage{PageSize: 500})
		if err != nil {
			return err
		}
		for _, u := range page.Users {
			if u.Login == "olga" {
				target = u
			}
		}
		if target.ID == "" {
			return errors.New("нет пользователя olga")
		}
		target.LockedTill = time.Now().UTC().Add(time.Hour).Format("20060102T150405")
		return e.conn.ChangeSecurityConfig(ctx, ngp.SecurityChange{ModifiedUsers: []ngp.User{target}})
	})
	if err != nil {
		t.Fatal(err)
	}
	was := e.version(t, "/access")
	rec := e.call(http.MethodPost, "/access/users/"+target.ID+"/unlock", "", nil)
	var user struct {
		ID          string  `json:"id"`
		Login       string  `json:"login"`
		LockedUntil *string `json:"lockedUntil"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &user) != nil || user.ID != target.ID || user.LockedUntil != nil {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body)
	}
	now := e.version(t, "/access")
	if now == was || rec.Header().Get("ETag") != `"`+now+`"` {
		t.Fatalf("версия %q → %q, ETag %q", was, now, rec.Header().Get("ETag"))
	}
	var hist struct {
		Items []struct {
			UserID string `json:"userId"`
			Text   string `json:"text"`
		} `json:"items"`
	}
	if rec := e.call(http.MethodGet, "/access/history?limit=1", "", nil); json.Unmarshal(rec.Body.Bytes(), &hist) != nil || len(hist.Items) != 1 || hist.Items[0].UserID != target.ID || !strings.Contains(hist.Items[0].Text, "olga") {
		t.Fatalf("история: %+v", hist)
	}
	if again := e.call(http.MethodPost, "/access/users/"+target.ID+"/unlock", "", nil); again.Code != http.StatusOK || e.version(t, "/access") != now {
		t.Fatalf("повтор: %d %s", again.Code, again.Body)
	}
	if rec := e.call(http.MethodPost, "/access/users/9fff9999-0000-4000-8000-000000000000/unlock", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("неизвестный: %d %s", rec.Code, rec.Body)
	}
}

func TestAccessGroupsNotDeclared(t *testing.T) {
	e := newAccessWriteEnv(t)

	ref := e.call(http.MethodGet, "/reference", "", nil)
	if ref.Code != http.StatusOK {
		t.Fatalf("GET /reference: %d %s", ref.Code, ref.Body)
	}
	var reference struct {
		Capabilities struct {
			Operations []string `json:"operations"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(ref.Body.Bytes(), &reference); err != nil {
		t.Fatal(err)
	}
	for _, op := range reference.Capabilities.Operations {
		if op == "listAccessGroups" {
			t.Fatalf("listAccessGroups не должна объявляться в capabilities.operations")
		}
	}

	if rec := e.call(http.MethodGet, "/access/groups", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("GET /access/groups: %d %s, ожидали 404 NO_ROUTE", rec.Code, rec.Body)
	}

	version := e.version(t, "/access")
	body, _ := json.Marshal(map[string]any{
		"version":     version,
		"history":     []any{},
		"cellHistory": []any{},
		"changes": []map[string]any{{
			"kind":  "group",
			"id":    "9fff0002-0000-4000-8000-000000000001",
			"op":    "set",
			"value": map[string]any{"id": "9fff0002-0000-4000-8000-000000000001", "name": "Смена А"},
		}},
	})
	rec := e.call(http.MethodPost, "/access/apply", string(body), nil)
	var prob struct {
		Code  string `json:"code"`
		Field string `json:"field"`
	}
	if rec.Code != http.StatusUnprocessableEntity || json.Unmarshal(rec.Body.Bytes(), &prob) != nil || prob.Code != "NOT_SUPPORTED" || prob.Field != "changes" {
		t.Fatalf("POST /access/apply kind:group: %d %s, ожидали 422 NOT_SUPPORTED field=changes", rec.Code, rec.Body)
	}
}
