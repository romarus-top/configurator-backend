package discovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/discovery"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/sse"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	testDomain = "10000001-0000-4000-8000-000000000000"
	testNode1  = "20000001-0000-4000-8000-000000000000"
	testNode2  = "20000004-0000-4000-8000-000000000000"
	testSecret = "discovery-test-password"
)

type targetCredentials struct{ target string }

func (c targetCredentials) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-fakengp-target": c.target}, nil
}
func (targetCredentials) RequireTransportSecurity() bool { return false }

type discoveryFixture struct {
	conn    *ngp.Conn
	server  *fakengp.Server
	ctx     context.Context
	service *discovery.Service
	pub     *publisherFake
}

type publisherFake struct {
	mu       sync.Mutex
	messages []sse.Message
}

func (p *publisherFake) PublishAll(msg sse.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.messages = append(p.messages, msg)
}

func (p *publisherFake) count(typ string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, msg := range p.messages {
		if msg["type"] == typ {
			n++
		}
	}
	return n
}

func newDiscoveryFixture(t *testing.T, network string, control string) *discoveryFixture {
	t.Helper()
	server := fakengp.New(fakengp.Options{Password: testSecret})
	store, err := fakengp.LoadFixture(data.OneDomain, []byte(network))
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Load(store); err != nil {
		t.Fatal(err)
	}
	if control != "" {
		rec := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/discovery", strings.NewReader(control)))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("настройка поиска: %d %s", rec.Code, rec.Body)
		}
	}
	dial, stop := fakengp.ServeBufconn(server)
	dialer := ngp.NodeDialerFunc(func(_ context.Context, endpoint string) (*ngp.Conn, error) {
		return ngp.Dial(ngp.Config{Addr: "passthrough:///discovery-node"},
			grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dial(ctx, "") }),
			grpc.WithPerRPCCredentials(targetCredentials{target: endpoint}))
	})
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///discovery-main", NodeDialer: dialer},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return dial(ctx, "") }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	session, err := conn.Authenticate(t.Context(), "root", testSecret)
	if err != nil {
		conn.Close()
		stop()
		t.Fatal(err)
	}
	pub := &publisherFake{}
	service := discovery.New(conn, conn, discovery.Options{
		Instance: "A", Publisher: pub, IPScanMax: 1024,
		Lease: 200 * time.Millisecond, RenewInterval: 50 * time.Millisecond,
		ControlInterval: 10 * time.Millisecond, WriteInterval: 10 * time.Millisecond,
		StartWait: 100 * time.Millisecond, StopWait: 70 * time.Millisecond,
		StopTimeout: 500 * time.Millisecond, SearchTimeout: 3 * time.Second,
	})
	ctx := ngp.WithToken(t.Context(), session.Token)
	f := &discoveryFixture{conn: conn, server: server, ctx: ctx, service: service, pub: pub}
	t.Cleanup(func() {
		service.Close()
		conn.Close()
		stop()
	})
	return f
}

func (f *discoveryFixture) domain(node string) discovery.Domain {
	return discovery.Domain{UID: testDomain, NGPUID: testDomain, Servers: map[string]string{testNode1: testNode1, testNode2: testNode2}}
}

func (f *discoveryFixture) start(node string) (discovery.Doc, error) {
	var serverID *string
	if node != "" {
		serverID = &node
	}
	return f.service.Start(f.ctx, "root", f.domain(node), discovery.StartRequest{ServerID: serverID})
}

func waitFor(t *testing.T, what string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !fn() {
		if time.Now().After(deadline) {
			t.Fatalf("не дождались: %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func requireProblem(t *testing.T, err error, status int, code string) *problem.Problem {
	t.Helper()
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != status || p.Code != code {
		t.Fatalf("ошибка = %T %v, ожидали %d %s", err, err, status, code)
	}
	return p
}

func TestCandidateIDStable(t *testing.T) {
	withMAC := discovery.CandidateID(testNode1, "AA:BB:CC:00:00:01", "192.0.2.1", 80)
	if withMAC != discovery.CandidateID(testNode1, "aa:bb:cc:00:00:01", "192.0.2.2", 8080) {
		t.Fatal("id при одном узле и MAC изменился от IP или регистра MAC")
	}
	withoutMAC := discovery.CandidateID(testNode1, "", "192.0.2.1", 80)
	if withoutMAC != discovery.CandidateID(testNode1, "", "192.0.2.1", 80) ||
		withoutMAC == discovery.CandidateID(testNode1, "", "192.0.2.1", 81) ||
		withoutMAC == discovery.CandidateID(testNode2, "", "192.0.2.1", 80) {
		t.Fatal("id без MAC не отличает адрес, порт и узел")
	}
	if len(withMAC) != 36 || withMAC[14] != '5' {
		t.Fatalf("id = %q, ожидали UUID v5", withMAC)
	}
}

func TestStartBusyWhileSearching(t *testing.T) {
	f := newDiscoveryFixture(t, `{"network":[{"domainIds":["`+testDomain+`"],"serverIds":["`+testNode1+`"],"ip":"192.0.2.11","port":80,"vendor":"Alpha","model":"One","support":"ok"}]}`, `{"toolMs":1000,"watchdogMs":1000}`)
	doc, err := f.start(testNode1)
	if err != nil || doc.State != "searching" || doc.DomainID != testDomain || doc.IPScanMax != 1024 {
		t.Fatalf("Start = %+v, %v", doc, err)
	}
	_, err = f.start(testNode1)
	requireProblem(t, err, http.StatusConflict, problem.CodeBusy)
}

func TestStopWaitsInterrupted(t *testing.T) {
	f := newDiscoveryFixture(t, `{"network":[{"domainIds":["`+testDomain+`"],"serverIds":["`+testNode1+`"],"ip":"192.0.2.11","port":80,"mac":"00:00:00:00:00:11","vendor":"Alpha","model":"One","support":"ok"}]}`, `{"toolMs":1000,"readerLingerMs":20,"watchdogMs":30}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	doc, err := f.service.Stop(f.ctx, f.domain(testNode1))
	if err != nil || doc.State != "stopped" || doc.FinishedAt == nil {
		t.Fatalf("Stop = %+v, %v", doc, err)
	}
	state := discoveryNodeState(t, f.server, testNode1)
	if state != "INTERRUPTED" {
		t.Fatalf("состояние NGP = %s, ожидали INTERRUPTED", state)
	}
}

func TestStopOtherClient409(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":1000,"readerLingerMs":10,"watchdogMs":20,"otherReader":{"node":"`+testNode1+`","on":true}}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	_, err := f.service.Stop(f.ctx, f.domain(testNode1))
	if err == nil {
		doc, getErr := f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		t.Fatalf("первый DELETE при другом читателе не дал 409: doc=%+v, getErr=%v, NGP=%s", doc, getErr, discoveryNodeState(t, f.server, testNode1))
	}
	p := requireProblem(t, err, http.StatusConflict, problem.CodeBusy)
	if p.Params["reason"] != "otherClient" {
		t.Fatalf("params = %v, ожидали otherClient", p.Params)
	}
	type stopResult struct {
		doc discovery.Doc
		err error
	}
	finished := make(chan stopResult, 1)
	go func() {
		doc, err := f.service.Stop(f.ctx, f.domain(testNode1))
		finished <- stopResult{doc: doc, err: err}
	}()
	waitFor(t, "stopRequested второго DELETE", func() bool {
		records, err := f.conn.KVGet(f.ctx, []ngp.KVRecord{{Key: discovery.Prefix + testDomain}}, false)
		if err != nil || len(records) == 0 {
			return false
		}
		var raw struct {
			StopRequested json.RawMessage `json:"stopRequested"`
		}
		return json.Unmarshal(records[0].Value, &raw) == nil && len(raw.StopRequested) > 0 && string(raw.StopRequested) != "null"
	})
	rec := httptest.NewRecorder()
	f.server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/discovery", strings.NewReader(`{"otherReader":{"node":"`+testNode1+`","on":false}}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("снятие другого читателя: %d %s", rec.Code, rec.Body)
	}
	result := <-finished
	if result.err != nil || result.doc.State != "stopped" {
		t.Fatalf("повторная остановка после otherClient = %+v, %v", result.doc, result.err)
	}
}

func TestHolderLostStopped(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":1000,"readerLingerMs":10,"watchdogMs":20}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	f.service.Close()
	secondPub := &publisherFake{}
	second := discovery.New(f.conn, f.conn, discovery.Options{
		Instance: "B", Publisher: secondPub, Lease: 80 * time.Millisecond,
		RenewInterval: 20 * time.Millisecond, ControlInterval: 5 * time.Millisecond,
		WriteInterval: 5 * time.Millisecond, StartWait: 100 * time.Millisecond,
		StopTimeout: 500 * time.Millisecond, SearchTimeout: 3 * time.Second,
	})
	defer second.Close()
	waitFor(t, "второй экземпляр перехватил аренду и завершил поиск", func() bool {
		if err := second.Poll(f.ctx); err != nil {
			t.Fatal(err)
		}
		doc, err := second.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && doc.State == "stopped"
	})
	if got := secondPub.count("discovery.finished"); got != 1 {
		t.Fatalf("discovery.finished на втором экземпляре = %d, ожидали 1", got)
	}
}

func TestEventsOnceAcrossInstances(t *testing.T) {
	f := newDiscoveryFixture(t, `{"network":[
		{"domainIds":["`+testDomain+`"],"serverIds":["`+testNode1+`"],"ip":"192.0.2.11","port":80,"mac":"00:00:00:00:00:11","vendor":"Alpha","model":"One","support":"ok"},
		{"domainIds":["`+testDomain+`"],"serverIds":["`+testNode1+`"],"ip":"192.0.2.12","port":80,"mac":"00:00:00:00:00:12","vendor":"Beta","model":"Two","support":"manual"}
	]}`, `{"toolMs":30,"watchdogMs":1000}`)
	secondPub := &publisherFake{}
	second := discovery.New(f.conn, f.conn, discovery.Options{Instance: "B", Publisher: secondPub, ControlInterval: 5 * time.Millisecond})
	defer second.Close()
	if err := second.Poll(f.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "итог на первом экземпляре", func() bool {
		doc, err := f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && doc.State == "done" && len(doc.Candidates) == 2
	})
	waitFor(t, "события на втором экземпляре", func() bool {
		if err := second.Poll(f.ctx); err != nil {
			t.Fatal(err)
		}
		return secondPub.count("discovery.progress") == 2 && secondPub.count("discovery.finished") == 1
	})
	for i := 0; i < 3; i++ {
		if err := f.service.Poll(f.ctx); err != nil {
			t.Fatal(err)
		}
		if err := second.Poll(f.ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.pub.count("discovery.progress"); got != 2 {
		t.Fatalf("progress владельца = %d, ожидали 2", got)
	}
	if got := f.pub.count("discovery.finished"); got != 1 {
		t.Fatalf("finished владельца = %d, ожидали 1", got)
	}
	if got := secondPub.count("discovery.progress"); got != 2 {
		t.Fatalf("progress наблюдателя = %d, ожидали 2", got)
	}
	if got := secondPub.count("discovery.finished"); got != 1 {
		t.Fatalf("finished наблюдателя = %d, ожидали 1", got)
	}
}

func TestTakeCandidateRemoves(t *testing.T) {
	f := newDiscoveryFixture(t, `{"network":[{"domainIds":["`+testDomain+`"],"serverIds":["`+testNode1+`"],"ip":"192.0.2.11","port":80,"mac":"00:00:00:00:00:11","vendor":"Alpha","model":"One","support":"ok"}]}`, `{"toolMs":10,"watchdogMs":1000}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "находка", func() bool {
		doc, err := f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && len(doc.Candidates) == 1
	})
	doc, _ := f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
	candidate, err := f.service.Take(f.ctx, f.domain(testNode1), doc.Candidates[0].ID)
	if err != nil || candidate.MAC != "00:00:00:00:00:11" {
		t.Fatalf("Take = %+v, %v", candidate, err)
	}
	doc, err = f.service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
	if err != nil || len(doc.Candidates) != 0 {
		t.Fatalf("после Take candidates = %+v, %v", doc.Candidates, err)
	}
}

func discoveryNodeState(t *testing.T, server *fakengp.Server, node string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/discovery", nil))
	var body struct {
		Nodes map[string]struct {
			State string `json:"state"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Nodes[node].State
}

func TestSearchTimeoutFinishesDone(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":1000,"watchdogMs":1000}`)
	service := discovery.New(f.conn, f.conn, discovery.Options{
		Instance: "timeout", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond,
		WriteInterval: time.Millisecond, SearchTimeout: 50 * time.Millisecond,
		Lease: 200 * time.Millisecond, RenewInterval: 20 * time.Millisecond,
	})
	defer service.Close()
	if _, err := service.Start(f.ctx, "root", f.domain(testNode1), discovery.StartRequest{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "собственный предел поиска", func() bool {
		doc, err := service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && doc.State == "done" && doc.Progress == 100
	})
}

func TestStopWaitsInterruptedAllNodes(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":1000,"readerLingerMs":10,"watchdogMs":20}`)
	if _, err := f.start(""); err != nil {
		t.Fatal(err)
	}
	doc, err := f.service.Stop(f.ctx, f.domain(""))
	if err != nil || doc.State != "stopped" {
		t.Fatalf("остановка всей области = %+v, %v", doc, err)
	}
}

func TestStopControlDoesNotFeedWatchdog(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":1000,"readerLingerMs":50,"watchdogMs":100}`)
	service := discovery.New(f.conn, f.conn, discovery.Options{
		Instance: "control", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond,
		WriteInterval: time.Millisecond, StopWait: 100 * time.Millisecond, StopTimeout: 500 * time.Millisecond,
		Lease: 200 * time.Millisecond, RenewInterval: 20 * time.Millisecond,
	})
	defer service.Close()
	if _, err := service.Start(f.ctx, "root", f.domain(testNode1), discovery.StartRequest{}); err != nil {
		t.Fatal(err)
	}
	doc, err := service.Stop(f.ctx, f.domain(testNode1))
	if err != nil || doc.State != "stopped" {
		t.Fatalf("контрольные чтения не дали сторожу сработать: %+v, %v", doc, err)
	}
}

// truncatedProgress обрывает поток хода узла после первого пакета, как поток без конечного пакета.
type truncatedProgress struct{ *ngp.Conn }

func (c truncatedProgress) DiscoveryProgress(ctx context.Context, node string) (<-chan ngp.Progress, error) {
	upstream, err := c.Conn.DiscoveryProgress(ctx, node)
	if err != nil {
		return nil, err
	}
	result := make(chan ngp.Progress, 1)
	go func() {
		defer close(result)
		if packet, ok := <-upstream; ok {
			result <- packet
		}
	}()
	return result, nil
}

// П2 (приёмка 3.1, П0-2): поток узла закрылся без COMPLETED/INTERRUPTED. Узел получает error: closed и,
// как узел с ошибкой (ADR-029, решение п. 3), в итог не попадает; документ закрывается сразу, а не
// по собственному пределу поиска.
func TestClosedStreamFinishesDone(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":60000,"watchdogMs":60000}`)
	service := discovery.New(truncatedProgress{f.conn}, f.conn, discovery.Options{
		Instance: "closed", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond,
		WriteInterval: time.Millisecond, SearchTimeout: time.Minute,
		Lease: 200 * time.Millisecond, RenewInterval: 20 * time.Millisecond,
	})
	defer service.Close()
	if _, err := service.Start(f.ctx, "root", f.domain(testNode1), discovery.StartRequest{ServerID: ptr(testNode1)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "итог после закрытого потока", func() bool {
		doc, err := service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && doc.State == "done"
	})
}

// holdFirstPollKV задерживает возврат первого полного KVGet(keys==nil), чтобы Start успел
// записать документ и запустить владельца до завершения Poll.
type holdFirstPollKV struct {
	discovery.KV
	entered chan struct{}
	release chan struct{}
	once    bool
}

func (h *holdFirstPollKV) KVGet(ctx context.Context, keys []ngp.KVRecord, wait bool) ([]ngp.KVRecord, error) {
	records, err := h.KV.KVGet(ctx, keys, wait)
	if len(keys) == 0 && !h.once {
		h.once = true
		close(h.entered)
		<-h.release
	}
	return records, err
}

// Волна П1 (0.11.2): Poll, прочитавший пустой KVGet до Start, не должен снимать владельца,
// запущенного параллельным Start во время этого KVGet.
func TestPollDoesNotCancelOwnerStartedDuringKVGet(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":60,"watchdogMs":5000}`)
	kv := &holdFirstPollKV{KV: f.conn, entered: make(chan struct{}), release: make(chan struct{})}
	service := discovery.New(f.conn, kv, discovery.Options{
		Instance: "race", StartWait: 50 * time.Millisecond, ControlInterval: 5 * time.Millisecond,
		WriteInterval: time.Millisecond, SearchTimeout: 5 * time.Second,
		Lease: 500 * time.Millisecond, RenewInterval: 50 * time.Millisecond,
	})
	defer service.Close()

	pollDone := make(chan error, 1)
	go func() { pollDone <- service.Poll(f.ctx) }()
	<-kv.entered

	if _, err := service.Start(f.ctx, "root", f.domain(testNode1), discovery.StartRequest{ServerID: ptr(testNode1)}); err != nil {
		t.Fatal(err)
	}
	close(kv.release)
	if err := <-pollDone; err != nil {
		t.Fatal(err)
	}

	waitFor(t, "поиск завершился done, а не был снят устаревшим Poll", func() bool {
		doc, err := service.Get(f.ctx, f.domain(testNode1), discovery.Page{})
		return err == nil && doc.State == "done"
	})
}

func ptr(value string) *string { return &value }

// ПК-3 (стенд 2026-12-11): владелец, ждущий остановки, не продлевал аренду. Ожидание INTERRUPTED
// длиннее остатка аренды, второй экземпляр перехватывал аренду и снова читал ход — сторож NGP не
// срабатывал, DELETE отвечал 409 otherClient. Аренда владельца должна пережить ожидание остановки.
func TestStopKeepsLeaseAgainstSecondInstance(t *testing.T) {
	f := newDiscoveryFixture(t, "", `{"toolMs":5000,"readerLingerMs":50,"watchdogMs":300}`)
	if _, err := f.start(testNode1); err != nil {
		t.Fatal(err)
	}
	second := discovery.New(f.conn, f.conn, discovery.Options{
		Instance: "B", Publisher: &publisherFake{}, Lease: 200 * time.Millisecond,
		RenewInterval: 50 * time.Millisecond, ControlInterval: 10 * time.Millisecond,
		WriteInterval: 10 * time.Millisecond, StartWait: 100 * time.Millisecond,
		StopWait: 70 * time.Millisecond, StopTimeout: 500 * time.Millisecond, SearchTimeout: 3 * time.Second,
	})
	defer second.Close()
	polling, stopPolling := context.WithCancel(f.ctx)
	defer stopPolling()
	go func() {
		for polling.Err() == nil {
			_ = second.Poll(polling)
			time.Sleep(10 * time.Millisecond)
		}
	}()
	doc, err := f.service.Stop(f.ctx, f.domain(testNode1))
	if err != nil || doc.State != "stopped" {
		t.Fatalf("остановка при втором экземпляре = %+v, %v; NGP=%s", doc, err, discoveryNodeState(t, f.server, testNode1))
	}
}
