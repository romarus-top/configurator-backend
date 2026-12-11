package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"configurator-backend/internal/schedules"
	"configurator-backend/internal/standreset"
)

func TestScheduleAndModeRoutes(t *testing.T) {
	var fake restartableFake
	fake.start(t)
	t.Cleanup(func() { stopTreeFake(t, &fake) })
	conn := fake.conn(t)
	sessions := NewDevLogin(conn, "root", devPassword, time.Now)
	system := NewSystemLogin(conn, "root", devPassword, time.Now)
	fixture, err := os.ReadFile("../../tests/fakengp/data/one-domain.json")
	if err != nil {
		t.Fatal(err)
	}
	seed := &standreset.Schedules{Fixture: fixture, Store: conn, Do: SystemDo(system)}
	if err := seed.ResetPatch(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	svc := schedules.New(conn, nil)
	svc.Now = func() time.Time { return time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC) }
	h, _ := newTestServerWith(t, Deps{Sessions: sessions, Schedules: svc})
	call := func(method, path, body, match string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("If-Match", match)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	check := func(rec *httptest.ResponseRecorder, status int) map[string]any {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("статус = %d, нужен %d: %s", rec.Code, status, rec.Body)
		}
		if status == 204 {
			if rec.Body.Len() != 0 {
				t.Fatalf("пустой ответ: %s", rec.Body)
			}
			return nil
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if v, ok := body["version"].(string); ok && rec.Header().Get("ETag") != `"`+v+`"` {
			t.Fatalf("ETag = %q, версия = %q", rec.Header().Get("ETag"), v)
		}
		return body
	}
	const input = `{"name":"Смена","kind":"week","week":[[["09:00","18:00"]],[],[],[],[],[],[]],"overrides":[],"valid":{"from":"","to":""},"cycle":{"length":4,"start":"2026-10-01","days":[]},"dates":[],"astro":{"window":"night","offsetStartMin":0,"offsetEndMin":0,"lat":55.75,"lon":37.62,"utcOffsetHours":3},"owner":null}`
	wantProblem(t, call("POST", "/schedules", `{}`, ""), 422, "VALIDATION_FAILED")
	wantProblem(t, call("POST", "/schedules", strings.Replace(input, "09:00", "24:31", 1), ""), 422, "VALIDATION_FAILED")
	wantProblem(t, call("POST", "/schedules", strings.Replace(input, `"kind":"week"`, `"kind":"astro"`, 1), ""), 422, "NOT_SUPPORTED")
	created := call("POST", "/schedules", input, "")
	doc := check(created, 201)
	if owner, ok := doc["owner"]; !ok || owner != nil {
		t.Fatalf("owner: %v", doc)
	}
	path, etag := "/schedules/"+doc["id"].(string), created.Header().Get("ETag")
	if list := check(call("GET", "/schedules", "", ""), 200); len(list["items"].([]any)) != 11 {
		t.Fatalf("список: %v", list)
	}
	if got := check(call("GET", path, "", ""), 200); !reflect.DeepEqual(got, doc) {
		t.Fatalf("чтение: %v", got)
	}
	wantProblem(t, call("PUT", path, input, ""), 428, "PRECONDITION_REQUIRED")
	stale := call("PUT", path, input, `"stale"`)
	wantProblem(t, stale, 412, "VERSION_MISMATCH")
	if current := check(stale, 412)["current"]; !reflect.DeepEqual(current, doc) {
		t.Fatalf("current: %v", current)
	}
	updated := call("PUT", path, strings.Replace(input, "Смена", "Вторая смена", 1), etag)
	check(updated, 200)
	check(call("DELETE", path, "", updated.Header().Get("ETag")), 204)
	wantProblem(t, call("GET", path, "", ""), 404, "NOT_FOUND")
	modes := call("GET", "/modes", "", "")
	m := check(modes, 200)
	items := append(m["items"].([]any), map[string]any{"id": "f0009999-0003-4000-8000-000000000000", "name": "Вручную", "scheduleId": nil, "color": nil})
	body, _ := json.Marshal(map[string]any{"items": items})
	wantProblem(t, call("PUT", "/modes", string(body), ""), 428, "PRECONDITION_REQUIRED")
	check(call("PUT", "/modes", string(body), modes.Header().Get("ETag")), 200)
	wantProblem(t, call("POST", "/modes/current", `{"until":null}`, ""), 422, "VALIDATION_FAILED")
	wantProblem(t, call("POST", "/modes/current", `{"modeId":null,"until":"не дата"}`, ""), 422, "VALIDATION_FAILED")
	manual := check(call("POST", "/modes/current", `{"modeId":"f0009999-0003-4000-8000-000000000000"}`, ""), 200)
	if len(manual) != 5 || manual["by"] != "root" || manual["source"] != "manual" || manual["until"] != "2026-12-07T20:00:00Z" {
		t.Fatalf("ручное включение: %v", manual)
	}
	if current := check(call("GET", "/modes/current", "", ""), 200); !reflect.DeepEqual(current, manual) {
		t.Fatalf("ручной режим: %v", current)
	}
	if current := check(call("POST", "/modes/current", `{"modeId":null}`, ""), 200); current["source"] != "schedule" || current["manual"] != nil {
		t.Fatalf("отмена: %v", current)
	}
	if rec := call(http.MethodGet, "/modes/current", "", ""); rec.Header().Get("ETag") != "" {
		t.Fatalf("ETag ручного режима: %v", rec.Header())
	}
}
