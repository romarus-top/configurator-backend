package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const emptyFolderUID = "41000000-0000-4000-8000-000000000000"

type staticIndexSource struct {
	idx *index.Index
	err error
}

func (s staticIndexSource) Index(context.Context, ngp.Session) (*index.Index, error) {
	return s.idx, s.err
}

func handlerTestIndex(t *testing.T) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: renderDomainUID, Name: "Домен"},
		Nodes:   []index.Node{{UID: renderNodeUID, Name: "Сервер", Allocated: true}},
		Devices: []index.Device{{UID: renderDeviceUID, NodeUID: renderNodeUID}},
		Cameras: []index.Camera{{
			AccessPoint: renderCameraUID, DeviceID: renderDeviceUID, Name: "Камера",
			DisplayID: "1", IPAddress: "192.0.2.1", Port: 554, Vendor: "Axis", Model: "P3245",
			GroupIDs: []string{renderFolderUID}, Enabled: true,
		}},
		Groups: []index.Group{
			{UID: renderFolderUID, Name: "Папка"},
			{UID: emptyFolderUID, Name: "Пустая папка"},
		},
		Storages: []index.Storage{{
			UID: renderStorageUID, NodeUID: renderNodeUID, Name: "Архив", RetentionDays: 30, Storage: "local",
		}},
		Volumes:  []index.Volume{{UID: renderVolumeUID, StorageUID: renderStorageUID, Name: "Том"}},
		Bindings: []index.Binding{{StorageUID: renderStorageUID, CameraRef: renderCameraUID}},
		Detectors: []index.Detector{{
			UID: renderDetectorUID, Name: "Движение", CameraAP: renderCameraUID, Enabled: true,
		}},
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	return idx
}

func serveHandler(h http.Handler, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestTreeChildrenUnknownParent404(t *testing.T) {
	h := getTreeChildren(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/tree/children?layout=folders&parentId=missing")
	requireHandlerProblem(t, rr, http.StatusNotFound, "NOT_FOUND", "")
}

func TestTreeChildrenBadLayout422(t *testing.T) {
	h := getTreeChildren(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/tree/children?layout=unknown")
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "layout")
}

func TestTreeChildrenBadCursor422(t *testing.T) {
	h := getTreeChildren(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/tree/children?layout=folders&cursor=broken")
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "INVALID_CURSOR", "cursor")
}

func TestTreePathsOverIdsMax422(t *testing.T) {
	h := getTreePaths(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	ids := strings.TrimSuffix(strings.Repeat("same,", idsMax+1), ",")
	rr := serveHandler(h, "/tree/paths?layout=folders&ids="+ids)
	requireHandlerProblem(t, rr, http.StatusUnprocessableEntity, "VALIDATION_FAILED", "ids")
}

func TestTreeChildrenHasChildren(t *testing.T) {
	h := getTreeChildren(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	for _, tt := range []struct {
		name   string
		target string
		id     string
		want   bool
	}{
		{name: "domain", target: "/tree/children?layout=folders", id: renderDomainUID, want: true},
		{name: "folder with member", target: "/tree/children?layout=folders&parentId=" + renderDomainUID, id: renderFolderUID, want: true},
		{name: "empty folder", target: "/tree/children?layout=folders&parentId=" + renderDomainUID, id: emptyFolderUID, want: false},
		{name: "camera with detector", target: "/tree/children?layout=detectors&parentId=" + renderNodeUID, id: renderCameraUID, want: true},
		{name: "detector", target: "/tree/children?layout=detectors&parentId=" + renderCameraUID, id: renderDetectorUID, want: false},
		{name: "volume", target: "/tree/children?layout=archives&parentId=" + renderStorageUID, id: renderVolumeUID, want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveHandler(h, tt.target)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
			}
			body := decodeHandlerResponse(t, rr, "getTreeChildren")
			item := responseItemByID(t, body, "id", tt.id)
			if got := item["hasChildren"]; got != tt.want {
				t.Errorf("hasChildren = %#v, ожидали %v", got, tt.want)
			}
		})
	}
}

func TestTreeChildrenPaginationAndParentCount(t *testing.T) {
	h := getTreeChildren(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/tree/children?layout=folders&parentId="+renderDomainUID+"&limit=1")
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "getTreeChildren")
	if len(body["items"].([]any)) != 1 || body["nextCursor"] == "" || body["parentCount"] != float64(2) {
		t.Fatalf("страница = %#v, ожидали одну строку, nextCursor и parentCount=2", body)
	}
}

func TestTreePathsResponse(t *testing.T) {
	h := getTreePaths(staticIndexSource{idx: handlerTestIndex(t)}, stubSessions{})
	rr := serveHandler(h, "/tree/paths?layout=folders&ids=missing,"+renderCameraUID)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rr.Code, rr.Body.String())
	}
	body := decodeHandlerResponse(t, rr, "getTreePaths")
	items := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items = %#v, ожидали только существующий id", items)
	}
	path := items[0].(map[string]any)
	chains := path["chains"].([]any)
	if path["id"] != renderCameraUID || len(chains) != 1 {
		t.Fatalf("path = %#v", path)
	}
	chain := chains[0].([]any)
	want := []string{renderDomainUID, renderFolderUID, renderCameraUID}
	if len(chain) != len(want) {
		t.Fatalf("chain = %#v, ожидали %v", chain, want)
	}
	for n, step := range chain {
		if step.(map[string]any)["id"] != want[n] {
			t.Errorf("шаг %d = %#v, ожидали id %q", n, step, want[n])
		}
	}
}

func TestTreeIndexSourceError(t *testing.T) {
	h := getTreeChildren(staticIndexSource{err: errors.New("источник недоступен")}, stubSessions{})
	rr := serveHandler(h, "/tree/children?layout=folders")
	requireHandlerProblem(t, rr, http.StatusBadGateway, "UPSTREAM_UNAVAILABLE", "")
}

type handlerSchema struct {
	Ref        string                     `json:"$ref"`
	Required   []string                   `json:"required"`
	Properties map[string]json.RawMessage `json:"properties"`
	Items      *handlerSchema             `json:"items"`
	// AdditionalProperties — false или схема значений (Unit.secrets); проверке нужен только false.
	AdditionalProperties json.RawMessage `json:"additionalProperties"`
}

type handlerAPIDoc struct {
	Components struct {
		Schemas map[string]handlerSchema `json:"schemas"`
	} `json:"components"`
	// Paths — операции по пути и методу. Ключи пути вне методов (x-layer с 0.24.0, parameters) пропускаются.
	Paths map[string]map[string]handlerOperation `json:"-"`
}

type handlerOperation struct {
	OperationID string `json:"operationId"`
	Responses   map[string]struct {
		Content map[string]struct {
			Schema handlerSchema `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

var handlerMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true, "head": true, "options": true}

func readHandlerAPIDoc(t *testing.T) handlerAPIDoc {
	t.Helper()
	data, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatalf("прочитать снимок OpenAPI: %v", err)
	}
	var doc handlerAPIDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("разобрать снимок OpenAPI: %v", err)
	}
	var raw struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("разобрать пути OpenAPI: %v", err)
	}
	doc.Paths = make(map[string]map[string]handlerOperation, len(raw.Paths))
	for path, item := range raw.Paths {
		doc.Paths[path] = map[string]handlerOperation{}
		for method, body := range item {
			if !handlerMethods[method] {
				continue
			}
			var op handlerOperation
			if err := json.Unmarshal(body, &op); err != nil {
				t.Fatalf("разобрать %s %s: %v", method, path, err)
			}
			doc.Paths[path][method] = op
		}
	}
	return doc
}

func decodeHandlerResponse(t *testing.T, rr *httptest.ResponseRecorder, operationID string) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("разобрать ответ: %v; body = %s", err, rr.Body.String())
	}
	doc := readHandlerAPIDoc(t)
	for _, methods := range doc.Paths {
		for _, operation := range methods {
			if operation.OperationID != operationID {
				continue
			}
			response, ok := operation.Responses["200"]
			if !ok {
				t.Fatalf("у %s нет ответа 200", operationID)
			}
			schema := response.Content["application/json"].Schema
			assertHandlerSchemaKeys(t, doc, schema, body, operationID)
			return body
		}
	}
	t.Fatalf("в снимке нет операции %s", operationID)
	return nil
}

func assertHandlerSchemaKeys(t *testing.T, doc handlerAPIDoc, schema handlerSchema, value any, path string) {
	t.Helper()
	if schema.Ref != "" {
		name := strings.TrimPrefix(schema.Ref, "#/components/schemas/")
		var ok bool
		schema, ok = doc.Components.Schemas[name]
		if !ok {
			t.Fatalf("%s: нет схемы %s", path, name)
		}
	}
	if object, ok := value.(map[string]any); ok {
		for key := range object {
			raw, known := schema.Properties[key]
			if !known {
				if string(schema.AdditionalProperties) == "false" {
					t.Errorf("%s: лишний ключ %q", path, key)
				}
				continue
			}
			var property handlerSchema
			if err := json.Unmarshal(raw, &property); err != nil {
				t.Fatalf("%s.%s: разобрать схему: %v", path, key, err)
			}
			assertHandlerSchemaKeys(t, doc, property, object[key], path+"."+key)
		}
		for _, key := range schema.Required {
			if _, ok := object[key]; !ok {
				t.Errorf("%s: нет обязательного ключа %q", path, key)
			}
		}
	}
	if array, ok := value.([]any); ok && schema.Items != nil {
		for _, item := range array {
			assertHandlerSchemaKeys(t, doc, *schema.Items, item, path+"[]")
		}
	}
}

func responseItemByID(t *testing.T, body map[string]any, field, id string) map[string]any {
	t.Helper()
	items, ok := body["items"].([]any)
	if !ok {
		t.Fatalf("items = %#v, ожидали массив", body["items"])
	}
	for _, raw := range items {
		item := raw.(map[string]any)
		if item[field] == id {
			return item
		}
	}
	t.Fatalf("в items нет %s=%q: %#v", field, id, items)
	return nil
}

func requireHandlerProblem(t *testing.T, rr *httptest.ResponseRecorder, status int, code, field string) {
	t.Helper()
	if rr.Code != status {
		t.Fatalf("status = %d, ожидали %d; body = %s", rr.Code, status, rr.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("разобрать Problem: %v", err)
	}
	doc := readHandlerAPIDoc(t)
	assertHandlerSchemaKeys(t, doc, doc.Components.Schemas["Problem"], body, "Problem")
	if body["code"] != code {
		t.Errorf("code = %#v, ожидали %q", body["code"], code)
	}
	if field == "" {
		if _, ok := body["field"]; ok {
			t.Errorf("field = %#v, ожидали отсутствие поля", body["field"])
		}
	} else if body["field"] != field {
		t.Errorf("field = %#v, ожидали %q", body["field"], field)
	}
}
