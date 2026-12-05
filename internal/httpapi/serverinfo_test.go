package httpapi

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/unitver"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestServerPropsFromPlatform(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	rec := doReq(e.h, http.MethodGet, "/units?kind=server", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("listUnits: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			UID        string         `json:"uid"`
			Properties map[string]any `json:"properties"`
			Status     struct {
				Link string `json:"link"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	hostnames := map[string]bool{}
	for _, server := range body.Items {
		for _, name := range []string{"version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "state", "stateText", "logLevel"} {
			if _, ok := server.Properties[name].(string); !ok {
				t.Errorf("сервер %s: %s = %#v, ожидали строку", server.UID, name, server.Properties[name])
			}
		}
		if server.Status.Link == "online" {
			if server.Properties["version"] != "5.8.0.129-e10b8d3028" || server.Properties["clientVersion"] != server.Properties["version"] {
				t.Errorf("сервер %s: версии = %#v/%#v", server.UID, server.Properties["version"], server.Properties["clientVersion"])
			}
			if server.Properties["driversPackVersion"] != "3.94.571" || server.Properties["detectorPackVersion"] != "3.17.2.2" {
				t.Errorf("сервер %s: версии пакетов = %#v/%#v", server.UID, server.Properties["driversPackVersion"], server.Properties["detectorPackVersion"])
			}
			if server.Properties["logLevel"] != "INFO" || server.Properties["state"] != "active" {
				t.Errorf("сервер %s: logLevel/state = %#v/%#v", server.UID, server.Properties["logLevel"], server.Properties["state"])
			}
		}
		hostname, _ := server.Properties["hostname"].(string)
		hostnames[hostname] = true
	}
	if len(hostnames) < 2 {
		t.Fatalf("имена компьютеров не различаются: %s", rec.Body)
	}
}

func TestServerPropsReadOnlyPatch(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	_, version := e.get(t, writeServer)
	for _, name := range []string{"version", "clientVersion", "driversPackVersion", "detectorPackVersion", "hostname", "state", "stateText", "logLevel"} {
		rec := e.patch(writeServer, version, `{"properties":{"`+name+`":"changed"}}`)
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		var body struct {
			Field string `json:"field"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Field != "/properties/"+name {
			t.Errorf("PATCH %s: %s", name, rec.Body)
		}
	}
}

func TestSetLogLevelControlRead(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	before, oldVersion := e.get(t, writeServer)
	if before["properties"].(map[string]any)["logLevel"] != "INFO" {
		t.Fatalf("начальный уровень: %s", before)
	}
	rec := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/setLogLevel", `{"params":{"level":"DEBUG"}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"result":{"level":"DEBUG"}`) {
		t.Fatalf("setLogLevel: %d %s", rec.Code, rec.Body)
	}
	after, newVersion := e.get(t, writeServer)
	if after["properties"].(map[string]any)["logLevel"] != "DEBUG" {
		t.Fatalf("контрольное чтение: %s", after)
	}
	if newVersion == oldVersion {
		t.Fatalf("версия не изменилась: %q", newVersion)
	}
	if got := e.record(t, writeServer).Props["logLevel"]; got != "DEBUG" {
		t.Fatalf("подтверждённый уровень не записан для другого экземпляра: %#v", got)
	}
	invalid := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/setLogLevel", `{"params":{"level":"NOISY"}}`)
	wantProblem(t, invalid, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
	var body struct {
		Field string `json:"field"`
	}
	if err := json.Unmarshal(invalid.Body.Bytes(), &body); err != nil || body.Field != "/params/level" {
		t.Fatalf("неверный уровень: %s", invalid.Body)
	}
	restored := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/setLogLevel", `{"params":{"level":"INFO"}}`)
	if restored.Code != http.StatusOK {
		t.Fatalf("после неверного уровня сервер остался занят: %d %s", restored.Code, restored.Body)
	}
	_, restoredVersion := e.get(t, writeServer)
	if restoredVersion == oldVersion || restoredVersion == newVersion {
		t.Fatalf("A→B→A вернуло прежнюю версию: %q, %q, %q", oldVersion, newVersion, restoredVersion)
	}
}

// В-127: неверный уровень отклоняется до создания операции — 422 в ответе на запрос,
// а не итогом шага; в журнале операций записи нет.
func TestSetLogLevelInvalidRejectedBeforeOperation(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	countOperations := func() int {
		rec := doReq(e.h, http.MethodGet, "/operations", "")
		var body struct {
			Items []json.RawMessage `json:"items"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
			t.Fatalf("операции: %d %s", rec.Code, rec.Body)
		}
		return len(body.Items)
	}
	before := countOperations()
	for _, params := range []string{`{"level":"NOISY"}`, `{}`, `{"level":7}`, `{"level":{}}`, `{"level":["INFO"]}`} {
		rec := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/setLogLevel", `{"params":`+params+`}`)
		wantProblem(t, rec, http.StatusUnprocessableEntity, "VALIDATION_FAILED")
		var body struct {
			Field string `json:"field"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Field != "/params/level" {
			t.Fatalf("%s: поле ошибки: %s", params, rec.Body)
		}
	}
	if after := countOperations(); after != before {
		t.Fatalf("неверный уровень создал операцию: было %d, стало %d", before, after)
	}
}

type serverProbeTarget struct {
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

type serverProbeItem struct {
	IP       string  `json:"ip"`
	Port     int     `json:"port"`
	Status   string  `json:"status"`
	ServerID *string `json:"serverId"`
	DomainID *string `json:"domainId"`
}

func TestProbeStatuses(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	session, err := e.conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := e.source.Index(e.ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	free := freeServer(t, idx)
	var inDomain, unallocated serverProbeTarget
	for _, node := range nodes {
		if len(node.GRPCEndpoints) == 0 {
			continue
		}
		target := probeTargetEndpoint(t, node.GRPCEndpoints[0])
		switch {
		case node.Name == writeServer:
			inDomain = target
		case node.UID == free.NGPUID:
			unallocated = target
		}
	}
	if inDomain.IP == "" || unallocated.IP == "" {
		t.Fatalf("адреса серверов не найдены: in=%#v free=%#v", inDomain, unallocated)
	}
	targets := []serverProbeTarget{inDomain, unallocated, {IP: "10.77.0.1", Port: 20111}, {IP: "10.77.0.2", Port: 20111}}
	body, err := json.Marshal(map[string]any{"params": map[string]any{"targets": targets}})
	if err != nil {
		t.Fatal(err)
	}
	unit := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/probe", string(body))
	if unit.Code != http.StatusOK {
		t.Fatalf("unit probe: %d %s", unit.Code, unit.Body)
	}
	kind := doReq(e.h, http.MethodPost, "/kinds/server/actions/probe", string(body))
	if kind.Code != http.StatusOK {
		t.Fatalf("kind probe: %d %s", kind.Code, kind.Body)
	}
	if !reflect.DeepEqual(unit.Body.Bytes(), kind.Body.Bytes()) {
		t.Fatalf("unit и kind различаются:\n%s\n%s", unit.Body, kind.Body)
	}
	var response struct {
		Result struct {
			Items []serverProbeItem `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal(unit.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	items := response.Result.Items
	if len(items) != 4 {
		t.Fatalf("items = %d, ожидали 4: %s", len(items), unit.Body)
	}
	if items[0].Status != "in-domain" || items[0].ServerID == nil || *items[0].ServerID != writeServer || items[0].DomainID == nil || *items[0].DomainID != writeDomain {
		t.Errorf("in-domain: %+v", items[0])
	}
	if items[1].Status != "found" || items[1].ServerID == nil || *items[1].ServerID != free.UID {
		t.Errorf("свободный известный: %+v", items[1])
	}
	if items[2].Status != "dead" {
		t.Errorf("молчащий: %+v", items[2])
	}
	if items[3].Status != "found" || items[3].ServerID != nil {
		t.Errorf("новый отвечающий: %+v", items[3])
	}
	repeat := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/probe", string(body))
	if repeat.Code != http.StatusOK || !reflect.DeepEqual(repeat.Body.Bytes(), unit.Body.Bytes()) {
		t.Fatalf("повтор probe: %d %s", repeat.Code, repeat.Body)
	}
}

func TestProbeTooMany422(t *testing.T) {
	e := newPatchEnv(t, fakengp.Options{}, unitver.Options{})
	targets := make([]serverProbeTarget, 1025)
	for i := range targets {
		targets[i] = serverProbeTarget{IP: "10.78.0.1", Port: 20111}
	}
	body, err := json.Marshal(map[string]any{"params": map[string]any{"targets": targets}})
	if err != nil {
		t.Fatal(err)
	}
	rec := doReq(e.h, http.MethodPost, "/units/"+writeServer+"/actions/probe", string(body))
	wantProblem(t, rec, http.StatusUnprocessableEntity, "IP_RANGE_TOO_LARGE")
}

func probeTargetEndpoint(t *testing.T, endpoint string) serverProbeTarget {
	t.Helper()
	host, rawPort, err := net.SplitHostPort(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		t.Fatal(err)
	}
	return serverProbeTarget{IP: host, Port: port}
}

type httpTargetCredentials struct{ target string }

func (c httpTargetCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-fakengp-target": c.target}, nil
}
func (httpTargetCredentials) RequireTransportSecurity() bool { return false }

type httpTargetDialer struct {
	dial  func(context.Context, string) (net.Conn, error)
	mu    sync.Mutex
	conns []*ngp.Conn
}

func (d *httpTargetDialer) DialNode(_ context.Context, endpoint string) (*ngp.Conn, error) {
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet-serverinfo"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return d.dial(ctx, addr) }),
		grpc.WithPerRPCCredentials(httpTargetCredentials{target: endpoint}),
	)
	if err == nil {
		d.mu.Lock()
		d.conns = append(d.conns, conn)
		d.mu.Unlock()
	}
	return conn, err
}

func (d *httpTargetDialer) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, conn := range d.conns {
		_ = conn.Close()
	}
}
