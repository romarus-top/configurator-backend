package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/access"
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

	for _, path := range []string{"/access/users?limit=100", "/access/groups", "/access/history", "/access/cell-history"} {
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
	for _, operation := range []string{"getAccess", "listAccessUsers", "listAccessGroups", "listAccessHistory", "listAccessCellHistory", "listRoleObjects"} {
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
