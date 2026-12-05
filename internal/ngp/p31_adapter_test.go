package ngp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	p31Node1 = "20000001-0000-4000-8000-000000000000"
	p31Node2 = "20000004-0000-4000-8000-000000000000"
)

type targetCredentials struct{ target string }

func (c targetCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-fakengp-target": c.target}, nil
}
func (targetCredentials) RequireTransportSecurity() bool { return false }

type targetDialer struct {
	dial  func(context.Context, string) (net.Conn, error)
	mu    sync.Mutex
	calls int
	conns []*ngp.Conn
}

func (d *targetDialer) DialNode(_ context.Context, endpoint string) (*ngp.Conn, error) {
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet-node"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return d.dial(ctx, addr) }),
		grpc.WithPerRPCCredentials(targetCredentials{target: endpoint}),
	)
	if err == nil {
		d.mu.Lock()
		d.calls++
		d.conns = append(d.conns, conn)
		d.mu.Unlock()
	}
	return conn, err
}

func (d *targetDialer) Calls() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

func startP31Adapter(t *testing.T, patch []byte, opts fakengp.Options) (*ngp.Conn, *fakengp.Server, context.Context, *targetDialer) {
	t.Helper()
	if opts.Password == "" {
		opts.Password = testPassword
	}
	server := fakengp.New(opts)
	if err := server.Load(loadAdapterFixture(t, patch)); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	target := &targetDialer{dial: dial}
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet-p31", NodeDialer: target},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dial(ctx, addr) }),
	)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		target.mu.Lock()
		for _, nodeConn := range target.conns {
			nodeConn.Close()
		}
		target.mu.Unlock()
		stop()
	})
	session, err := conn.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return conn, server, ngp.WithToken(t.Context(), session.Token), target
}

func loadAdapterFixture(t *testing.T, patch []byte) *fakengp.Store {
	t.Helper()
	store, err := fakengp.LoadFixture(oneDomainFixture(t), patch)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func oneDomainFixture(t *testing.T) []byte {
	t.Helper()
	return data.OneDomain
}

func TestAdapterDiscoveryAndDeviceModel(t *testing.T) {
	patch := []byte(`{"network":[{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000001-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.21","port":80,"vendor":"Alpha","model":"Cam","support":"ok"}]}`)
	conn, _, ctx, _ := startP31Adapter(t, patch, fakengp.Options{})
	if err := conn.DiscoverNode(ctx, p31Node1); err != nil {
		t.Fatal(err)
	}
	progress, err := conn.DiscoveryProgress(ctx, p31Node1)
	if err != nil {
		t.Fatal(err)
	}
	for packet := range progress {
		if packet.Err != nil {
			t.Fatal(packet.Err)
		}
		if packet.State == "COMPLETED" {
			if packet.Promille != 1000 || len(packet.Devices) != 1 || packet.FinishedTime == 0 ||
				len(packet.Devices[0].Categories) != 1 || packet.Devices[0].Categories[0] != "IP_DEVICE" {
				t.Fatalf("итог = %+v", packet)
			}
			break
		}
	}
	channels, err := conn.DeviceModel(ctx, "Alpha", "Cam")
	if err != nil || channels != 1 {
		t.Fatalf("DeviceModel = %d, %v", channels, err)
	}
}

func TestAdapterDiscoveryCancelStopsAfterLinger(t *testing.T) {
	conn, server, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/discovery", `{"toolMs":1000,"readerLingerMs":30,"watchdogMs":50}`)
	if err := conn.DiscoverNode(ctx, p31Node1); err != nil {
		t.Fatal(err)
	}
	progressCtx, cancel := context.WithCancel(ctx)
	progress, err := conn.DiscoveryProgress(progressCtx, p31Node1)
	if err != nil {
		t.Fatal(err)
	}
	packet := <-progress
	if packet.State != "RUNNING" {
		cancel()
		t.Fatalf("первый пакет = %+v", packet)
	}
	cancel()
	deadline := time.Now().Add(time.Second)
	for range progress {
	}
	for {
		rec := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/discovery", nil))
		var state struct {
			Nodes map[string]struct {
				State   string `json:"state"`
				Readers int    `json:"readers"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
			t.Fatal(err)
		}
		node := state.Nodes[p31Node1]
		if node.State == "INTERRUPTED" && node.Readers == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("после отмены канала узел = %+v", node)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAdapterLicenses(t *testing.T) {
	patch := []byte(`{"licenses":[{"kind":"cameras","used":2,"total":7}]}`)
	conn, _, ctx, _ := startP31Adapter(t, patch, fakengp.Options{})
	global, err := conn.GlobalRestrictions(ctx)
	if err != nil || len(global) != 1 || global[0].Feature != "DeviceIpint" || global[0].Count != 7 {
		t.Fatalf("GlobalRestrictions = %+v, %v", global, err)
	}
	nodes, err := conn.NodeRestrictions(ctx, []string{p31Node1, "missing"})
	if err != nil || len(nodes) != 2 {
		t.Fatalf("NodeRestrictions = %+v, %v", nodes, err)
	}
	if len(nodes[0].Acquired) != 2 || nodes[0].Acquired[0].Count != 1 || len(nodes[0].Total) != 0 {
		t.Fatalf("узел 1 = %+v", nodes[0])
	}
	if nodes[1].Failure == nil || nodes[1].Failure.Code != 14 || nodes[1].Failure.Message != "Node hasn't been started or crashed" {
		t.Fatalf("отказ узла = %+v", nodes[1])
	}
}

func TestAdapterHostPlatformAndLogLevels(t *testing.T) {
	conn, _, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	platform, err := conn.HostPlatformInfo(ctx, p31Node2)
	if err != nil || platform.ServerVersion != "5.8.0.129-e10b8d3028" || platform.ComputerName != "fake-"+p31Node2 ||
		platform.AdditionalInfo["addon__IPDriverPack"] != "3.94.571" {
		t.Fatalf("HostPlatformInfo = %+v, %v", platform, err)
	}
	failed, err := conn.SetLogLevel(ctx, []string{p31Node1, "missing"}, "LOG_LEVEL_DEBUG")
	if err != nil || len(failed) != 1 || failed[0] != "missing" {
		t.Fatalf("SetLogLevel failed = %v, %v", failed, err)
	}
	levels, failed, err := conn.LogLevels(ctx, []string{p31Node1, "missing"})
	if err != nil || len(failed) != 1 || levels[p31Node1] != "LOG_LEVEL_INFO" {
		t.Fatalf("сразу LogLevels = %v, %v, %v", levels, failed, err)
	}
	time.Sleep(70 * time.Millisecond)
	levels, _, err = conn.LogLevels(ctx, []string{p31Node1})
	if err != nil || levels[p31Node1] != "LOG_LEVEL_DEBUG" {
		t.Fatalf("после применения LogLevels = %v, %v", levels, err)
	}
}

func TestAdapterSelfInfoAndNodeDialerCache(t *testing.T) {
	conn, _, ctx, dialer := startP31Adapter(t, nil, fakengp.Options{})
	for i := 0; i < 2; i++ {
		info, err := conn.SelfInfoAt(ctx, nil, "10.20.1.10:20111")
		if err != nil {
			t.Fatal(err)
		}
		if info.NodeName != p31Node1 || info.Domain != "10000001-0000-4000-8000-000000000000" ||
			info.DomainDisplayName != "Домен 1" || info.NativeBLEndpoints != "10.20.1.10:20111" {
			t.Fatalf("SelfInfo = %+v", info)
		}
	}
	// Адрес для SelfInfoAt вводит пользователь: каждое обращение — своё соединение, без кэша.
	if dialer.Calls() != 2 {
		t.Fatalf("соединений SelfInfoAt = %d, ожидали 2 без кэша", dialer.Calls())
	}
	// Прямые вызовы узла домена идут через кэш: два DiscoverNode — одно соединение.
	for i := 0; i < 2; i++ {
		if err := conn.DiscoverNode(ctx, p31Node2); err != nil {
			t.Fatal(err)
		}
	}
	if dialer.Calls() != 3 {
		t.Fatalf("соединений после двух DiscoverNode = %d, ожидали 3 (кэш узла)", dialer.Calls())
	}
}

func TestAdapterSetDomainDisplayName(t *testing.T) {
	conn, _, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	result, err := conn.SetDomainDisplayName(ctx, "Новый домен")
	if err != nil || len(result.Failed) != 0 {
		t.Fatalf("SetDomainDisplayName = %+v, %v", result, err)
	}
	units, _, _, err := conn.ListUnitsStream(ctx, []string{"root"}, 0)
	if err != nil || len(units) != 1 {
		t.Fatal(err)
	}
	found := false
	for _, child := range units[0].Children {
		if child.Type == "Domain" && child.DisplayName == "Новый домен" {
			found = true
		}
	}
	if !found {
		t.Fatalf("домен после правки = %+v", units[0].Children)
	}
}

func TestAdapterEnumerateNodesEndpoints(t *testing.T) {
	conn, _, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if len(node.GRPCEndpoints) != 1 {
			t.Fatalf("узел %s endpoints = %v", node.Name, node.GRPCEndpoints)
		}
	}
}

func TestAdapterDiscoveryNodeWithoutEndpointIsUnavailable(t *testing.T) {
	conn, _, ctx, _ := startP31Adapter(t, nil, fakengp.Options{})
	err := conn.DiscoverNode(ctx, "node-without-grpc-endpoint")
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != 503 || p.Code != problem.CodeUpstreamUnavailable {
		t.Fatalf("DiscoverNode без endpoint = %T %v, ожидали 503 UPSTREAM_UNAVAILABLE", err, err)
	}
}
