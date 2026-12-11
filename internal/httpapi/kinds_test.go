package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
)

func testCatalog(t *testing.T) *kinds.Catalog {
	t.Helper()
	catalog, err := kinds.Load()
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func serveWithHeader(h http.Handler, target, name, value string, pathValues ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if name != "" {
		req.Header.Set(name, value)
	}
	for i := 0; i+1 < len(pathValues); i += 2 {
		req.SetPathValue(pathValues[i], pathValues[i+1])
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestKindsETag304(t *testing.T) {
	catalog := testCatalog(t)
	h := listKinds(catalog, stubSessions{})

	first := serveWithHeader(h, "/kinds", "", "")
	if first.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", first.Code, first.Body.String())
	}
	etag := first.Header().Get("ETag")
	if etag != catalog.ETag() || etag == "" {
		t.Fatalf("ETag = %q, ожидали %q", etag, catalog.ETag())
	}
	if !bytes.Equal(first.Body.Bytes(), catalog.List()) {
		t.Error("тело /kinds не совпадает с байтами каталога")
	}
	body := decodeHandlerResponse(t, first, "listKinds")
	if items, _ := body["items"].([]any); len(items) != 10 {
		t.Errorf("видов %d, ожидали 10", len(items))
	}

	for _, tt := range []struct {
		name, header string
		want         int
	}{
		{"свой тег", etag, http.StatusNotModified},
		{"список с нашим тегом", `"other", ` + etag, http.StatusNotModified},
		{"звёздочка", "*", http.StatusNotModified},
		{"чужой тег", `"0000000000000000"`, http.StatusOK},
		{"слабый тег", "W/" + etag, http.StatusNotModified},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveWithHeader(h, "/kinds", "If-None-Match", tt.header)
			if rr.Code != tt.want {
				t.Fatalf("status = %d, ожидали %d", rr.Code, tt.want)
			}
			if got := rr.Header().Get("ETag"); got != etag {
				t.Errorf("ETag = %q, ожидали %q", got, etag)
			}
			if got := rr.Header().Get("Vary"); got != "Accept-Language" {
				t.Errorf("Vary = %q, ожидали Accept-Language", got)
			}
			if tt.want == http.StatusNotModified && rr.Body.Len() != 0 {
				t.Errorf("у 304 есть тело: %q", rr.Body.String())
			}
		})
	}
}

func TestGetKind(t *testing.T) {
	catalog := testCatalog(t)
	h := getKind(catalog, stubSessions{})
	rr := serveWithHeader(h, "/kinds/camera", "", "", "kind", "camera")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	want, _ := catalog.KindETag("camera")
	if got := rr.Header().Get("ETag"); got != want || got == catalog.ETag() {
		t.Errorf("ETag = %q, ожидали свой тег вида %q", got, want)
	}
	body := decodeHandlerResponse(t, rr, "getKind")
	if body["kind"] != "camera" {
		t.Errorf("kind = %v", body["kind"])
	}
	if got := rr.Header().Get("Vary"); got != "Accept-Language" {
		t.Errorf("Vary = %q, ожидали Accept-Language", got)
	}
	again := serveWithHeader(h, "/kinds/camera", "If-None-Match", want, "kind", "camera")
	if again.Code != http.StatusNotModified || again.Body.Len() != 0 || again.Header().Get("ETag") != want {
		t.Errorf("If-None-Match своего тега: %d, тело %q, ETag %q", again.Code, again.Body.String(), again.Header().Get("ETag"))
	}
	if again.Header().Get("Vary") != "Accept-Language" {
		t.Errorf("у 304 нет Vary: Accept-Language")
	}
	other := serveWithHeader(h, "/kinds/camera", "If-None-Match", catalog.ETag(), "kind", "camera")
	if other.Code != http.StatusOK {
		t.Errorf("чужой тег (ETag перечня): %d, ожидали 200", other.Code)
	}
}

func TestGetKindNotFound(t *testing.T) {
	h := getKind(testCatalog(t), stubSessions{})
	rr := serveWithHeader(h, "/kinds/no.such", "", "", "kind", "no.such")
	requireHandlerProblem(t, rr, http.StatusNotFound, "NOT_FOUND", "")
}

func TestUnitSchemaNotSupported(t *testing.T) {
	h := getUnitSchema(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, testCatalog(t), nil)
	rr := serveWithHeader(h, "/units/"+renderNodeUID+"/schema", "", "", "uid", renderNodeUID)
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "NOT_SUPPORTED", "")

	rr = serveWithHeader(h, "/units/missing/schema", "", "", "uid", "missing")
	requireHandlerProblem(t, rr, http.StatusNotFound, "NOT_FOUND", "")
}

// TestUnitSchemaCameraWithoutWriter — запись не настроена: схема камеры — схема вида без условий и без drv.*.
func TestUnitSchemaCameraWithoutWriter(t *testing.T) {
	h := getUnitSchema(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{}, testCatalog(t), nil)
	rr := serveWithHeader(h, "/units/"+renderCameraUID+"/schema", "", "", "uid", renderCameraUID)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d; body = %s", rr.Code, rr.Body)
	}
	var schema map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &schema); err != nil {
		t.Fatal(err)
	}
	if schema["allOf"] != nil || schema["if"] != nil {
		t.Fatalf("в схеме объекта остались условия: allOf=%v if=%v", schema["allOf"] != nil, schema["if"] != nil)
	}
	etag := rr.Header().Get("ETag")
	if etag == "" {
		t.Fatal("нет ETag")
	}
	again := serveWithHeader(h, "/units/"+renderCameraUID+"/schema", "If-None-Match", etag, "uid", renderCameraUID)
	if again.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d, ожидали 304", again.Code)
	}
}

// failingSessions — вход невозможен: NGP недоступен и сессии нет.
type failingSessions struct{}

func (failingSessions) Do(context.Context, func(context.Context, ngp.Session) error) error {
	return errors.New("нет сессии")
}

func TestKindsNeedLogin(t *testing.T) {
	rr := serveWithHeader(listKinds(testCatalog(t), failingSessions{}), "/kinds", "", "")
	if rr.Code == http.StatusOK {
		t.Fatal("без входа /kinds ответил 200")
	}
}
