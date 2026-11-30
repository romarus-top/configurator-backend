package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/standreset"
)

func TestGetUnitETagEqualsVersion(t *testing.T) {
	idx := handlerTestIndex(t)
	entry, err := idx.Get(renderCameraUID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	h := getUnit(staticIndexSource{idx: idx}, stubSessions{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/units/"+renderCameraUID, nil)
	req.SetPathValue("uid", renderCameraUID)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "getUnit")
	wantETag := `"` + entry.Version + `"`
	if got := rr.Header().Get("ETag"); got != wantETag {
		t.Errorf("ETag = %q, ожидали %q", got, wantETag)
	}
	if body["version"] != entry.Version || body["uid"] != renderCameraUID {
		t.Errorf("Unit = %#v, ожидали uid и version объекта", body)
	}
}

func TestGetUnitUnknown404(t *testing.T) {
	h := getUnit(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/units/missing", nil)
	req.SetPathValue("uid", "missing")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	requireHandlerProblem(t, rr, http.StatusNotFound, "NOT_FOUND", "")
}

func TestListUnitsTotalOnlyWithoutFilter(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil)
	for _, tt := range []struct {
		name      string
		target    string
		wantTotal bool
	}{
		{name: "without filter", target: "/units", wantTotal: true},
		{name: "query", target: "/units?q=Axis"},
		{name: "kind", target: "/units?kind=camera"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveHandler(h, tt.target)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			body := decodeHandlerResponse(t, rr, "listUnits")
			total, ok := body["total"]
			if ok != tt.wantTotal {
				t.Fatalf("total = %#v, present = %v; ожидали present=%v", total, ok, tt.wantTotal)
			}
			if tt.wantTotal && total != float64(8) {
				t.Errorf("total = %#v, ожидали 8", total)
			}
		})
	}
}

func TestListUnitsMatchField(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil)
	target := "/units?" + url.Values{"q": {"Axis"}, "fields": {"vendor"}}.Encode()
	rr := serveHandler(h, target)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "listUnits")
	items := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %#v, ожидали одну камеру", items)
	}
	item := items[0].(map[string]any)
	match, ok := item["match"].(map[string]any)
	if !ok || match["field"] != "vendor" {
		t.Errorf("match = %#v, ожидали {field: vendor}", item["match"])
	}
	if _, ok := item["match"]; !ok {
		t.Error("у строки поиска нет match")
	}
}

func TestListUnitsBadCursor422(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil)
	rr := serveHandler(h, "/units?cursor=broken")
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "INVALID_CURSOR", "cursor")
}

func TestListUnitsPagination(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil)
	rr := serveHandler(h, "/units?limit=1")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "listUnits")
	items := body["items"].([]any)
	if len(items) != 1 || body["nextCursor"] == "" {
		t.Fatalf("страница = %#v, ожидали одну строку и nextCursor", body)
	}
	firstUID := items[0].(map[string]any)["uid"]

	target := "/units?" + url.Values{"limit": {"1"}, "cursor": {body["nextCursor"].(string)}}.Encode()
	rr = serveHandler(h, target)
	body = decodeHandlerResponse(t, rr, "listUnits")
	items = body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["uid"] == firstUID {
		t.Fatalf("вторая страница = %#v, ожидали следующий объект", body)
	}
}

func TestUnitsIndexSourceError(t *testing.T) {
	h := listUnits(staticIndexSource{err: errors.New("источник недоступен")}, stubSessions{}, nil)
	rr := serveHandler(h, "/units")
	requireHandlerProblem(t, rr, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "")
}

func TestGetUnitDomainStateSummary(t *testing.T) {
	h := getUnit(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/units/"+renderDomainUID, nil)
	req.SetPathValue("uid", renderDomainUID)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "getUnit")
	status, _ := body["status"].(map[string]any)
	observed, _ := status["observed"].(map[string]any)
	summary, ok := observed["stateSummary"].(map[string]any)
	if !ok {
		t.Fatalf("status.observed.stateSummary = %#v, ожидали объект", observed["stateSummary"])
	}
	if summary["total"] != float64(1) || summary["offline"] != float64(0) || summary["silent"] != float64(0) {
		t.Errorf("stateSummary = %#v, ожидали total=1 offline=0 silent=0", summary)
	}
	at, _ := summary["at"].(string)
	if _, err := time.Parse(time.RFC3339Nano, at); err != nil {
		t.Errorf("stateSummary.at = %q: %v", at, err)
	}
	if _, ok := summary["unread"]; ok {
		t.Errorf("unread без флага стенда = %#v, ожидали отсутствие", summary["unread"])
	}
	for _, name := range []string{"fault", "licenseExceeded"} {
		if _, ok := observed[name]; ok {
			t.Errorf("status.observed.%s не должен заполняться", name)
		}
	}
}

func TestGetUnitDomainStandFlags(t *testing.T) {
	for _, test := range []struct {
		name       string
		stand      stubStandState
		wantUnread any
		wantStatus bool
	}{
		{name: "unread", stand: stubStandState{unread: 3}, wantUnread: float64(3), wantStatus: true},
		{name: "summaryOff", stand: stubStandState{summaryOff: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := WithStandState(getUnit(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil, nil), &test.stand, true)
			req := httptest.NewRequest(http.MethodGet, "/units/"+renderDomainUID, nil)
			req.SetPathValue("uid", renderDomainUID)
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			body := decodeHandlerResponse(t, rr, "getUnit")
			status, hasStatus := body["status"].(map[string]any)
			if hasStatus != test.wantStatus {
				t.Fatalf("status = %#v, присутствие %v; ожидали %v", body["status"], hasStatus, test.wantStatus)
			}
			if !test.wantStatus {
				return
			}
			observed := status["observed"].(map[string]any)
			summary := observed["stateSummary"].(map[string]any)
			if got := summary["unread"]; got != test.wantUnread {
				t.Errorf("unread = %#v, ожидали %#v", got, test.wantUnread)
			}
		})
	}
}

func TestGetUnitDomainStandFlagsDisabled(t *testing.T) {
	stand := &stubStandState{unread: 3, summaryOff: true}
	h := WithStandState(getUnit(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil, nil), stand, false)
	req := httptest.NewRequest(http.MethodGet, "/units/"+renderDomainUID, nil)
	req.SetPathValue("uid", renderDomainUID)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	body := decodeHandlerResponse(t, rr, "getUnit")
	status := body["status"].(map[string]any)
	observed := status["observed"].(map[string]any)
	summary := observed["stateSummary"].(map[string]any)
	if _, ok := summary["unread"]; ok {
		t.Errorf("unread прочитан без CONFIGURATOR_TEST_SUPPORT: %#v", summary["unread"])
	}
	if stand.calls != 0 {
		t.Errorf("State вызван %d раз без CONFIGURATOR_TEST_SUPPORT", stand.calls)
	}
}

// Повторный параметр запроса — последнее значение, как у эталона (../consolem/api/server.js:6790).
// Харнес consolem дописывает &cursor= к пути, где cursor уже есть (../consolem/tests/harness.js:135-136);
// с первым значением обход страниц не кончался, и приёмка висела 900 с.
func TestListUnitsRepeatedCursorTakesLast(t *testing.T) {
	h := withLastQueryValues(listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil))
	page := func(target string) map[string]any {
		t.Helper()
		rr := serveHandler(h, target)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", target, rr.Code, rr.Body.String())
		}
		return decodeHandlerResponse(t, rr, "listUnits")
	}
	first := page("/units?limit=1")
	c1, _ := first["nextCursor"].(string)
	if c1 == "" {
		t.Fatalf("первая страница без nextCursor: %#v", first)
	}
	second := page("/units?" + url.Values{"limit": {"1"}, "cursor": {c1}}.Encode())
	c2, _ := second["nextCursor"].(string)
	if c2 == "" {
		t.Fatalf("вторая страница без nextCursor: %#v", second)
	}
	want := page("/units?" + url.Values{"limit": {"1"}, "cursor": {c2}}.Encode())
	got := page("/units?limit=1&cursor=" + url.QueryEscape(c1) + "&cursor=" + url.QueryEscape(c2))
	if !reflect.DeepEqual(got["items"], want["items"]) {
		t.Fatalf("cursor=c1&cursor=c2: items = %#v, ожидали страницу по c2 %#v", got["items"], want["items"])
	}
}

// В-81 (решение владельца 2026-11-30): на стенде под ключом служебных операций объекты из
// stand.hiddenIds не попадают ни в один перечень /units, кроме ids=; total считается без фильтра
// (../consolem/api/BACKEND.md:474; ../consolem/tests/api-pages.js:181-196).
func TestListUnitsStandHiddenIDs(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, nil)
	stand := standreset.State{Generation: 1, HiddenIDs: []string{renderCameraUID}}
	list := func(h http.Handler, target string) map[string]any {
		t.Helper()
		rr := serveHandler(h, target)
		if rr.Code != http.StatusOK {
			t.Fatalf("%s: status = %d, body = %s", target, rr.Code, rr.Body.String())
		}
		return decodeHandlerResponse(t, rr, "listUnits")
	}
	has := func(body map[string]any) bool {
		for _, item := range body["items"].([]any) {
			if item.(map[string]any)["uid"] == renderCameraUID {
				return true
			}
		}
		return false
	}
	if !has(list(h, "/units?kind=camera")) {
		t.Fatal("без состояния стенда камера должна быть в перечне")
	}
	hidden := WithStandState(h, fixedStand(stand), true)
	if has(list(hidden, "/units?kind=camera")) {
		t.Error("скрытая камера в перечне kind=camera")
	}
	all := list(hidden, "/units")
	if has(all) {
		t.Error("скрытая камера в перечне без фильтра")
	}
	if all["total"] != float64(8) {
		t.Errorf("total = %#v, ожидали 8: total считается без фильтра скрытия", all["total"])
	}
	if !has(list(hidden, "/units?ids="+renderCameraUID)) {
		t.Error("на ids= скрытое не отбирается")
	}
}
