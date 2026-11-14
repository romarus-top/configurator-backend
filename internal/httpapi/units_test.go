package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestGetUnitETagEqualsVersion(t *testing.T) {
	idx := handlerTestIndex(t)
	entry, err := idx.Get(renderCameraUID)
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	h := getUnit(staticIndexSource{idx: idx}, stubSessions{})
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
	h := getUnit(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	req := httptest.NewRequest(http.MethodGet, "/units/missing", nil)
	req.SetPathValue("uid", "missing")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	requireHandlerProblem(t, rr, http.StatusNotFound, "NOT_FOUND", "")
}

func TestListUnitsTotalOnlyWithoutFilter(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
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
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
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
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/units?cursor=broken")
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "INVALID_CURSOR", "cursor")
}

func TestListUnitsPagination(t *testing.T) {
	h := listUnits(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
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
	h := listUnits(staticIndexSource{err: errors.New("источник недоступен")}, stubSessions{})
	rr := serveHandler(h, "/units")
	requireHandlerProblem(t, rr, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "")
}
