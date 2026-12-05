package fakengp_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	"configurator-backend/tests/fakengp"
)

const (
	discoveryNode1 = "20000001-0000-4000-8000-000000000000"
	discoveryNode2 = "20000004-0000-4000-8000-000000000000"
)

type discoveryControlNode struct {
	State    string `json:"state"`
	Promille int32  `json:"promille"`
	Devices  int    `json:"devices"`
	Readers  int    `json:"readers"`
}

type discoveryControlState struct {
	Nodes map[string]discoveryControlNode `json:"nodes"`
}

func newDiscoveryEnv(t *testing.T, patch []byte, control string) (*env, *fakengp.Server, discoverypb.DiscoveryServiceClient, string) {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword})
	if err := server.Load(loadOneDomain(t, patch)); err != nil {
		t.Fatal(err)
	}
	if control != "" {
		rec := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/discovery", httpBody(control)))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("POST /control/discovery: %d %s", rec.Code, rec.Body)
		}
	}
	return e, server, discoverypb.NewDiscoveryServiceClient(e.conn), e.login(t).GetTokenValue()
}

func httpBody(body string) io.Reader {
	return strings.NewReader(body)
}

func discoveryState(t *testing.T, server *fakengp.Server) discoveryControlState {
	t.Helper()
	var state discoveryControlState
	getControlJSON(t, server.ControlHandler(), "/control/discovery", &state)
	return state
}

func startDiscovery(t *testing.T, client discoverypb.DiscoveryServiceClient, token, node string) {
	t.Helper()
	if _, err := client.DiscoverNode(withToken(token), &discoverypb.DiscoveryRequest{Node: node}); err != nil {
		t.Fatalf("DiscoverNode(%s): %v", node, err)
	}
}

func progressStream(t *testing.T, client discoverypb.DiscoveryServiceClient, token, node string) (discoverypb.DiscoveryService_GetNodeDiscoveryProgressClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken(token))
	stream, err := client.GetNodeDiscoveryProgress(ctx, &discoverypb.DiscoveryRequest{Node: node})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(cancel)
	return stream, cancel
}

func recvProgress(t *testing.T, stream discoverypb.DiscoveryService_GetNodeDiscoveryProgressClient) *discoverypb.GetDiscoveryProgressResponse {
	t.Helper()
	type result struct {
		packet *discoverypb.GetDiscoveryProgressResponse
		err    error
	}
	resultCh := make(chan result, 1)
	go func() {
		packet, err := stream.Recv()
		resultCh <- result{packet: packet, err: err}
	}()
	select {
	case got := <-resultCh:
		if got.err != nil {
			t.Fatalf("progress Recv: %v", got.err)
		}
		return got.packet
	case <-time.After(2 * time.Second):
		t.Fatal("таймаут пакета хода поиска")
		return nil
	}
}

func waitDiscoveryState(t *testing.T, server *fakengp.Server, node, want string) discoveryControlNode {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state := discoveryState(t, server).Nodes[node]
		if state.State == want {
			return state
		}
		if time.Now().After(deadline) {
			t.Fatalf("состояние %s = %+v, ожидали %s", node, state, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func discoveryNetworkPatch() []byte {
	return []byte(`{"network":[
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000001-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.11","port":80,"mac":"00:00:00:00:00:11","vendor":"Alpha","model":"One","support":"ok"},
		{"domainIds":["10000001-0000-4000-8000-000000000000"],"serverIds":["20000001-0000-4000-8000-000000000000"],"type":"camera","ip":"192.0.2.12","port":80,"mac":"00:00:00:00:00:12","vendor":"Beta","model":"Two","support":"manual"}
	]}`)
}

func TestDiscoveryRepeatJoinsRunning(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":30,"watchdogMs":1000}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	defer cancel()
	for {
		packet := recvProgress(t, stream)
		if packet.GetPromille() == 500 {
			break
		}
		if packet.GetState() != discoverypb.EProgressState_PROGRESS_STATE_RUNNING {
			t.Fatalf("до повтора состояние = %v, promille = %d", packet.GetState(), packet.GetPromille())
		}
	}
	startDiscovery(t, client, token, discoveryNode1)
	for {
		packet := recvProgress(t, stream)
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_RUNNING && packet.GetPromille() == 0 {
			t.Fatal("повторный DiscoverNode перезапустил общий поиск")
		}
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			if packet.GetPromille() != 1000 || len(packet.GetDeviceDescription()) != 2 {
				t.Fatalf("итог после повтора = %v", packet)
			}
			return
		}
	}
}

func TestDiscoveryWatchdogStopsAfter3s(t *testing.T) {
	_, server, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":1000,"readerLingerMs":30,"watchdogMs":50}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	if got := recvProgress(t, stream).GetState(); got != discoverypb.EProgressState_PROGRESS_STATE_RUNNING {
		t.Fatalf("первое состояние = %v", got)
	}
	started := time.Now()
	cancel()
	stopped := waitDiscoveryState(t, server, discoveryNode1, "INTERRUPTED")
	if stopped.Devices != 0 {
		t.Fatalf("находки при остановке = %d", stopped.Devices)
	}
	if elapsed := time.Since(started); elapsed < 70*time.Millisecond {
		t.Fatalf("поиск остановлен через %v, раньше ReaderLinger+watchdog", elapsed)
	}
	terminal, closeTerminal := progressStream(t, client, token, discoveryNode1)
	defer closeTerminal()
	if got := recvProgress(t, terminal).GetState(); got != discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED {
		t.Fatalf("итог = %v", got)
	}
	if _, err := terminal.Recv(); err != io.EOF {
		t.Fatalf("конец потока после INTERRUPTED = %v, ожидали EOF", err)
	}
}

func TestDiscoveryNewStartClearsCache(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":10,"watchdogMs":1000}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	for {
		packet := recvProgress(t, stream)
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			if len(packet.GetDeviceDescription()) != 2 {
				t.Fatalf("находок до нового запуска = %d", len(packet.GetDeviceDescription()))
			}
			break
		}
	}
	cancel()
	startDiscovery(t, client, token, discoveryNode1)
	fresh, closeFresh := progressStream(t, client, token, discoveryNode1)
	defer closeFresh()
	packet := recvProgress(t, fresh)
	if packet.GetState() != discoverypb.EProgressState_PROGRESS_STATE_RUNNING || packet.GetPromille() != 0 || len(packet.GetDeviceDescription()) != 0 {
		t.Fatalf("новый поиск сохранил прежний итог: %v", packet)
	}
}

func TestDiscoveryRestartInterrupted(t *testing.T) {
	_, server, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":10,"watchdogMs":1000}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	for recvProgress(t, stream).GetState() != discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
	}
	cancel()
	for _, offline := range []bool{true, false} {
		rec := httptest.NewRecorder()
		server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/node-offline", httpBody(fmt.Sprintf(`{"node":%q,"offline":%t}`, discoveryNode1, offline))))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("node-offline %t: %d %s", offline, rec.Code, rec.Body)
		}
	}
	fresh, closeFresh := progressStream(t, client, token, discoveryNode1)
	defer closeFresh()
	packet := recvProgress(t, fresh)
	if packet.GetState() != discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED || packet.GetPromille() != 0 || len(packet.GetDeviceDescription()) != 0 {
		t.Fatalf("после возврата узла = %v", packet)
	}
}

func TestDiscoveryNeverRanStreamDoesNotEnd(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, nil, `{"readerLingerMs":1}`)
	stream, cancel := progressStream(t, client, token, discoveryNode2)
	defer cancel()
	packet := recvProgress(t, stream)
	if packet.GetState() != discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED || packet.GetPromille() != 0 || len(packet.GetDeviceDescription()) != 0 {
		t.Fatalf("NEVER_RAN = %v", packet)
	}
	done := make(chan error, 1)
	go func() {
		_, err := stream.Recv()
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("поток NEVER_RAN завершился: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
}

func TestDiscoveryProgressPromille(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":25,"watchdogMs":1000}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	defer cancel()
	seenHalf := false
	for {
		packet := recvProgress(t, stream)
		if packet.GetPromille() == 500 {
			seenHalf = true
			if len(packet.GetDeviceDescription()) != 1 {
				t.Fatalf("при promille=500 находок = %d", len(packet.GetDeviceDescription()))
			}
		}
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			if !seenHalf || packet.GetPromille() != 1000 || len(packet.GetDeviceDescription()) != 2 {
				t.Fatalf("итог = %v, promille=500 виден: %t", packet, seenHalf)
			}
			return
		}
	}
}

func TestDiscoveryUnavailableNode(t *testing.T) {
	_, server, client, token := newDiscoveryEnv(t, nil, "")
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/node-offline", httpBody(`{"node":"`+discoveryNode1+`","offline":true}`)))
	if rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body.String())
	}
	_, err := client.DiscoverNode(withToken(token), &discoverypb.DiscoveryRequest{Node: discoveryNode1})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("DiscoverNode offline = %v", err)
	}
	stream, err := client.GetNodeDiscoveryProgress(withToken(token), &discoverypb.DiscoveryRequest{Node: discoveryNode1})
	if err == nil {
		_, err = stream.Recv()
	}
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("GetNodeDiscoveryProgress offline = %v", err)
	}
}

func TestDiscoveryLimitStopsRemainingTools(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":1000,"limitMs":30,"watchdogMs":1000}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	defer cancel()
	for {
		packet := recvProgress(t, stream)
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			if packet.GetPromille() != 1000 || len(packet.GetDeviceDescription()) != 0 {
				t.Fatalf("предел добавил находки незавершённых инструментов: %v", packet)
			}
			return
		}
	}
}

func TestDiscoveryActiveReaderFeedsWatchdog(t *testing.T) {
	_, _, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":150,"watchdogMs":40}`)
	startDiscovery(t, client, token, discoveryNode1)
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	defer cancel()
	for {
		packet := recvProgress(t, stream)
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED {
			t.Fatal("поиск остановлен, хотя читатель продолжал опросы")
		}
		if packet.GetState() == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
			return
		}
	}
}

// П2 (приёмка 3.1, П0-2): узел кончился между снимком и проверкой состояния. Настоящий NGP
// решает о конце потока по отправленному снимку (DiscoveryService.cpp:304-326), поэтому
// последний пакет потока всегда конечный; подделка не должна закрывать поток после RUNNING.
func TestDiscoveryStreamEndsWithTerminalPacket(t *testing.T) {
	_, server, client, token := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":60000,"watchdogMs":60000}`)
	startDiscovery(t, client, token, discoveryNode1)
	var once sync.Once
	fakengp.SetDiscoveryAfterSnapshot(server, func(node string) {
		once.Do(func() { fakengp.FinishDiscoveryNow(server, node) })
	})
	stream, cancel := progressStream(t, client, token, discoveryNode1)
	defer cancel()
	var last *discoverypb.GetDiscoveryProgressResponse
	for {
		packet, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("progress Recv: %v", err)
		}
		last = packet
	}
	if last == nil || last.GetState() != discoverypb.EProgressState_PROGRESS_STATE_COMPLETED {
		t.Fatalf("последний пакет перед концом потока = %v, want COMPLETED", last)
	}
}
