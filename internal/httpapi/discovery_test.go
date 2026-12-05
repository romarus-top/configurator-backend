package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/standreset"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
)

type discoveryKVFfake struct {
	mu      sync.Mutex
	seq     int
	records map[string]ngp.KVRecord
}

func newDiscoveryKV() *discoveryKVFfake {
	return &discoveryKVFfake{records: map[string]ngp.KVRecord{}}
}

func (k *discoveryKVFfake) KVGet(_ context.Context, items []ngp.KVRecord, _ bool) ([]ngp.KVRecord, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(items) == 0 {
		result := make([]ngp.KVRecord, 0, len(k.records))
		for _, record := range k.records {
			result = append(result, record)
		}
		return result, nil
	}
	result := []ngp.KVRecord{}
	for _, item := range items {
		if record, ok := k.records[item.Key]; ok {
			result = append(result, record)
		}
	}
	return result, nil
}

func (k *discoveryKVFfake) KVCommit(_ context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, record := range set {
		if current, ok := k.records[record.Key]; ok && current.Revision != record.Revision || !ok && record.Revision != "" {
			return ngp.KVCommitResult{Conflict: true}, nil
		}
	}
	result := ngp.KVCommitResult{}
	for _, record := range set {
		k.seq++
		record.Revision = strconv.Itoa(k.seq)
		k.records[record.Key] = record
		result.Updated = append(result.Updated, ngp.KVRecord{Key: record.Key, Revision: record.Revision})
	}
	return result, nil
}

type discoveryNGPFake struct {
	nodes    []ngp.NodeInfo
	devices  []ngp.DeviceDescription
	complete bool
}

func (f *discoveryNGPFake) EnumerateNodes(context.Context) ([]ngp.NodeInfo, error) {
	return append([]ngp.NodeInfo(nil), f.nodes...), nil
}
func (f *discoveryNGPFake) DiscoverNode(context.Context, string) error { return nil }
func (f *discoveryNGPFake) DeviceModel(context.Context, string, string) (int, error) {
	return 1, nil
}
func (f *discoveryNGPFake) DiscoveryProgress(ctx context.Context, node string) (<-chan ngp.Progress, error) {
	ch := make(chan ngp.Progress, 1)
	state := "RUNNING"
	if f.complete {
		state = "COMPLETED"
	}
	ch <- ngp.Progress{State: state, Promille: 1000, Devices: append([]ngp.DeviceDescription(nil), f.devices...)}
	if f.complete {
		close(ch)
	} else {
		go func() {
			<-ctx.Done()
			close(ch)
		}()
	}
	return ch, nil
}

func newDiscoveryHTTP(t *testing.T, client *discoveryNGPFake) (http.Handler, *discovery.Service) {
	t.Helper()
	if client.nodes == nil {
		client.nodes = []ngp.NodeInfo{{Name: "Сервер", State: "STARTED", Allocated: true}}
	}
	service := discovery.New(client, newDiscoveryKV(), discovery.Options{
		Instance: "http", IPScanMax: 1024, StartWait: 50 * time.Millisecond,
		ControlInterval: 5 * time.Millisecond, WriteInterval: time.Millisecond,
		Lease: 100 * time.Millisecond, RenewInterval: 20 * time.Millisecond,
	})
	t.Cleanup(service.Close)
	h, _ := newTestServerWith(t, Deps{
		Sessions: stubSessions{}, IndexSource: staticIndexSource{idx: handlerTestIndex(t)}, Discovery: service,
	})
	return h, service
}

func discoveryResponse(t *testing.T, recBody []byte) discovery.Doc {
	t.Helper()
	var doc discovery.Doc
	if err := json.Unmarshal(recBody, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestDiscoveryHTTPIdleAndProfileErrors(t *testing.T) {
	h, _ := newDiscoveryHTTP(t, &discoveryNGPFake{})
	rec := doReq(h, http.MethodGet, "/units/"+renderDomainUID+"/discovery", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET idle: %d %s", rec.Code, rec.Body)
	}
	doc := discoveryResponse(t, rec.Body.Bytes())
	if doc.State != "idle" || doc.DomainID != renderDomainUID || doc.IPScanMax != 1024 || len(doc.Candidates) != 0 {
		t.Fatalf("idle = %+v", doc)
	}
	wantProblem(t, doReq(h, http.MethodGet, "/units/missing/discovery", ""), http.StatusNotFound, "NOT_FOUND")
	rec = doReq(h, http.MethodDelete, "/units/"+renderCameraUID+"/discovery", "")
	wantProblem(t, rec, http.StatusUnprocessableEntity, "NOT_SUPPORTED")
	var p struct{ Field string }
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Field != "/kind" {
		t.Fatalf("field = %q", p.Field)
	}
	// Существующий домен без документа — idle, повторная остановка не обращается к NGP.
	if rec := doReq(h, http.MethodDelete, "/units/"+renderDomainUID+"/discovery", ""); rec.Code != http.StatusOK {
		t.Fatalf("DELETE idle: %d %s", rec.Code, rec.Body)
	}
}

func TestDiscoveryHTTPStartValidationAndBusy(t *testing.T) {
	h, _ := newDiscoveryHTTP(t, &discoveryNGPFake{})
	path := "/units/" + renderDomainUID + "/discovery"
	rec := doReq(h, http.MethodPost, path, `{"serverId":"`+renderNodeUID+`","category":"ip","idempotencyKey":"12345678"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	doc := discoveryResponse(t, rec.Body.Bytes())
	if doc.State != "searching" || doc.ServerID == nil || *doc.ServerID != renderNodeUID || doc.Category != "ip" {
		t.Fatalf("документ = %+v", doc)
	}
	wantProblem(t, doReq(h, http.MethodPost, path, ""), http.StatusConflict, "BUSY")
	for _, test := range []struct {
		body  string
		field string
	}{
		{`{"serverId":"another"}`, "/serverId"},
		{`{"category":"camera"}`, "/category"},
		{`{"domainId":"x"}`, "/domainId"},
		{`{"idempotencyKey":"short"}`, "/idempotencyKey"},
	} {
		rec := doReq(h, http.MethodPost, path, test.body)
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		var p struct{ Field string }
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if p.Field != test.field {
			t.Errorf("тело %s: field = %q, ожидали %q", test.body, p.Field, test.field)
		}
	}
}

func TestDiscoveryHTTPPages(t *testing.T) {
	client := &discoveryNGPFake{complete: true, devices: []ngp.DeviceDescription{
		{IPAddress: "192.0.2.1", IPPort: 80, MACAddress: "00:00:00:00:00:01", Vendor: "Alpha", Model: "One", SupportMode: "FULL_SUPPORT"},
		{IPAddress: "192.0.2.2", IPPort: 80, MACAddress: "00:00:00:00:00:02", Vendor: "Beta", Model: "Two", SupportMode: "PARTIAL_SUPPORT"},
	}}
	h, _ := newDiscoveryHTTP(t, client)
	path := "/units/" + renderDomainUID + "/discovery"
	if rec := doReq(h, http.MethodPost, path, ""); rec.Code != http.StatusAccepted {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body)
	}
	first := doReq(h, http.MethodGet, path+"?limit=1", "")
	if first.Code != http.StatusOK {
		t.Fatalf("первая страница: %d %s", first.Code, first.Body)
	}
	doc := discoveryResponse(t, first.Body.Bytes())
	if len(doc.Candidates) != 1 || doc.Total != 2 || doc.NextCursor == "" || doc.Candidates[0].Name != "Alpha One" || doc.Candidates[0].Support != "ok" {
		t.Fatalf("первая = %+v", doc)
	}
	second := doReq(h, http.MethodGet, path+"?limit=1&cursor="+doc.NextCursor, "")
	secondDoc := discoveryResponse(t, second.Body.Bytes())
	if second.Code != http.StatusOK || len(secondDoc.Candidates) != 1 || secondDoc.Candidates[0].ID == doc.Candidates[0].ID {
		t.Fatalf("вторая = %d %+v", second.Code, secondDoc)
	}
	for _, target := range []string{path + "?limit=0", path + "?limit=1001"} {
		rec := doReq(h, http.MethodGet, target, "")
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	}
	rec := doReq(h, http.MethodGet, path+"?cursor=bad", "")
	wantProblem(t, rec, http.StatusUnprocessableEntity, "INVALID_CURSOR")
}

func TestDiscoveryHTTPServiceUnavailable(t *testing.T) {
	h, _ := newTestServerWith(t, Deps{Sessions: stubSessions{}, IndexSource: staticIndexSource{idx: handlerTestIndex(t)}})
	rec := doReq(h, http.MethodGet, "/units/"+renderDomainUID+"/discovery", "")
	wantProblem(t, rec, http.StatusServiceUnavailable, "UPSTREAM_UNAVAILABLE")
}

func TestTakeCandidateRemovesAndSetsMAC(t *testing.T) {
	const mac = "00:00:00:00:00:21"
	e, candidateID := candidatePatchEnv(t, mac)
	body := cameraCreateBody("create-candidate", "")
	body = strings.Replace(body, `"domainId":"`+writeDomain+`"`, `"domainId":"`+writeDomain+`","candidateId":"`+candidateID+`"`, 1)
	var createRequest unitsCreateRequest
	if err := json.Unmarshal([]byte(body), &createRequest); err != nil {
		t.Fatal(err)
	}
	session, err := e.conn.Authenticate(e.ctx, "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	checked, err := e.operations.checkCreateRows(e.ctx, createRequest.Items, idx)
	if err != nil || len(checked[0].Plan) == 0 || checked[0].Plan[0].Create.Properties["mac"] != mac {
		t.Fatalf("MAC после проверки строки = %+v, %v", checked, err)
	}
	rec := doReq(e.h, http.MethodPost, "/units", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("createUnits candidateId: %d %s", rec.Code, rec.Body)
	}
	var created struct {
		Done []struct {
			Units []struct {
				Kind       string         `json:"kind"`
				Properties map[string]any `json:"properties"`
			} `json:"units"`
		} `json:"done"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || len(created.Done) != 1 || len(created.Done[0].Units) == 0 || len(created.Failed) != 0 {
		t.Fatalf("ответ создания: %s", rec.Body)
	}
	if got := created.Done[0].Units[0].Properties["mac"]; got != mac {
		added, _, _ := e.ngp.lastChange()
		var written any
		if len(added) > 0 {
			written = added[0].Props["mac_address"]
		}
		t.Fatalf("MAC созданной камеры = %v, ожидали %s; в последнем ChangeConfig %v, в пакете устройства %v", got, mac, written, readCreatedMAC(t, e))
	}
	after := doReq(e.h, http.MethodGet, "/units/"+writeDomain+"/discovery", "")
	afterDoc := discoveryResponse(t, after.Body.Bytes())
	if after.Code != http.StatusOK || len(afterDoc.Candidates) != 0 {
		t.Fatalf("находка после создания = %+v", afterDoc.Candidates)
	}

	unknown := cameraCreateBody("create-unknown-candidate", "")
	unknown = strings.Replace(unknown, `"domainId":"`+writeDomain+`"`, `"domainId":"`+writeDomain+`","candidateId":"`+candidateID+`"`, 1)
	rec = doReq(e.h, http.MethodPost, "/units", unknown)
	var refused struct {
		Failed []struct {
			Code  string `json:"code"`
			Field string `json:"field"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil || rec.Code != http.StatusOK || len(refused.Failed) != 1 {
		t.Fatalf("повтор candidateId: %d %s", rec.Code, rec.Body)
	}
	if refused.Failed[0].Code != "VALIDATION_FAILED" || refused.Failed[0].Field != "/candidateId" {
		t.Fatalf("отказ повторного candidateId = %+v", refused.Failed[0])
	}
}

// candidatePatchEnv — среда записи с поиском, у которого одна находка с MAC mac на writeServer.
func candidatePatchEnv(t *testing.T, mac string) (*patchEnv, string) {
	t.Helper()
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	client := &discoveryNGPFake{
		complete: true,
		nodes:    []ngp.NodeInfo{{Name: writeServer, State: "STARTED", Allocated: true}},
		devices: []ngp.DeviceDescription{{
			IPAddress: "192.0.2.201", IPPort: 80, MACAddress: mac,
			Vendor: "ACME", Model: "Camera1", SupportMode: "FULL_SUPPORT",
		}},
	}
	service := discovery.New(client, e.conn, discovery.Options{Instance: "create", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond, WriteInterval: time.Millisecond})
	t.Cleanup(service.Close)
	domain := discovery.Domain{UID: writeDomain, NGPUID: writeDomain, Servers: map[string]string{writeServer: writeServer}}
	doc, err := service.Start(e.ctx, "root", domain, discovery.StartRequest{})
	if err != nil || len(doc.Candidates) != 1 {
		t.Fatalf("находка перед созданием = %+v, %v", doc, err)
	}
	candidateID := doc.Candidates[0].ID
	e.operations.Discovery = service
	h, _ := newTestServerWith(t, Deps{
		Conn: e.conn, Sessions: e.sessions, IndexSource: e.source,
		Writer: e.writer, Operations: e.operations, Discovery: service,
	})
	e.h = h
	return e, candidateID
}

// В-124: строка с candidateId без archiveId ставит камеру на сервер находки без записи.
func TestCandidateWithoutArchiveGoesToCandidateServer(t *testing.T) {
	const mac = "00:00:00:00:00:22"
	e, candidateID := candidatePatchEnv(t, mac)
	body := `{"idempotencyKey":"create-candidate-noarchive","items":[{"kind":"camera","name":"Камера из поиска","domainId":"` + writeDomain +
		`","candidateId":"` + candidateID + `","properties":{"ip":"192.0.2.201","port":80,"vendor":"ACME","model":"Camera1"}}]}`
	rec := doReq(e.h, http.MethodPost, "/units", body)
	var created struct {
		Done []struct {
			Units []struct {
				Kind       string         `json:"kind"`
				Properties map[string]any `json:"properties"`
			} `json:"units"`
		} `json:"done"`
		Failed []any `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusOK || len(created.Done) != 1 || len(created.Done[0].Units) == 0 || len(created.Failed) != 0 {
		t.Fatalf("createUnits candidateId без archiveId: %d %s", rec.Code, rec.Body)
	}
	camera := created.Done[0].Units[0]
	if camera.Properties["serverId"] != writeServer || camera.Properties["mac"] != mac {
		t.Fatalf("камера из находки = %+v, ожидали serverId %s и MAC %s", camera.Properties, writeServer, mac)
	}
	// archiveId карточки читается из привязки NGP (kinds/source.go, archive_ref): пустое значение — привязки нет.
	if archive, ok := camera.Properties["archiveId"]; ok && archive != nil && archive != "" {
		t.Fatalf("камера из находки без archiveId получила хранилище %v", archive)
	}

	plain := `{"idempotencyKey":"create-plain-noarchive","items":[{"kind":"camera","name":"Без хранилища","domainId":"` + writeDomain +
		`","properties":{"ip":"192.0.2.202","port":80,"vendor":"ACME","model":"Camera1"}}]}`
	rec = doReq(e.h, http.MethodPost, "/units", plain)
	var refused struct {
		Failed []struct {
			Code  string `json:"code"`
			Field string `json:"field"`
		} `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &refused); err != nil || len(refused.Failed) != 1 || refused.Failed[0].Field != "/properties/archiveId" {
		t.Fatalf("камера без находки и без archiveId: %d %s", rec.Code, rec.Body)
	}
}

func readCreatedMAC(t *testing.T, e *patchEnv) any {
	t.Helper()
	units, _, _, err := e.conn.ListUnitsStream(e.ctx, []string{"hosts/" + writeServer}, 5)
	if err != nil {
		t.Fatal(err)
	}
	for _, root := range units {
		for _, device := range root.Children {
			if device.Type == "DeviceIpint" && device.DisplayName == "HTTP камера" {
				return device.Properties["mac_address"]
			}
		}
	}
	return nil
}

func TestDiscoveryResetClearsDocumentAndOwner(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	client := &discoveryNGPFake{nodes: []ngp.NodeInfo{{Name: writeServer, State: "STARTED", Allocated: true}}}
	service := discovery.New(client, e.conn, discovery.Options{Instance: "reset", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond})
	t.Cleanup(service.Close)
	domain := discovery.Domain{UID: writeDomain, NGPUID: writeDomain, Servers: map[string]string{writeServer: writeServer}}
	if doc, err := service.Start(e.ctx, "root", domain, discovery.StartRequest{}); err != nil || doc.State != "searching" {
		t.Fatalf("поиск перед сбросом = %+v, %v", doc, err)
	}
	control := httptest.NewServer(e.server.ControlHandler())
	t.Cleanup(control.Close)
	stand := standreset.HTTP{URL: control.URL}
	e.operations.Discovery = service
	h, _ := newTestServerWith(t, Deps{
		Conn: e.conn, Sessions: e.sessions, IndexSource: e.source,
		Writer: e.writer, Operations: e.operations, Discovery: service,
		Tests: TestSupport{Enabled: true, Resetter: stand, AfterReset: func(context.Context) { service.Reset() }},
	})
	if rec := doReq(h, http.MethodPost, "/test/reset", `{"fixture":"one-domain","freezeClock":false}`); rec.Code != http.StatusOK {
		t.Fatalf("сброс: %d %s", rec.Code, rec.Body)
	}
	rec := doReq(h, http.MethodGet, "/units/"+writeDomain+"/discovery", "")
	if doc := discoveryResponse(t, rec.Body.Bytes()); rec.Code != http.StatusOK || doc.State != "idle" || len(doc.Candidates) != 0 {
		t.Fatalf("поиск после сброса = %d %+v", rec.Code, doc)
	}
	// Локальный владелец тоже забыт: новый поиск не наследует старую аренду или поток.
	if rec := doReq(h, http.MethodPost, "/units/"+writeDomain+"/discovery", ""); rec.Code != http.StatusAccepted {
		t.Fatalf("новый поиск после сброса: %d %s", rec.Code, rec.Body)
	}
}
