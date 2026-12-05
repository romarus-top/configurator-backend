package fakengp_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	"configurator-backend/tests/fakengp"
)

func postDiscoveryControl(t *testing.T, server *fakengp.Server, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/control/discovery", httpBody(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /control/discovery: %d %s", rec.Code, rec.Body)
	}
}

func TestDiscoveryOtherReaderExtends(t *testing.T) {
	_, server, client, token := newDiscoveryEnv(t, nil, `{"toolMs":1000,"watchdogMs":40,"otherReader":{"node":"`+discoveryNode1+`","on":true}}`)
	startDiscovery(t, client, token, discoveryNode1)
	time.Sleep(100 * time.Millisecond)
	if got := discoveryState(t, server).Nodes[discoveryNode1].State; got != "RUNNING" {
		t.Fatalf("при внешнем читателе состояние = %s", got)
	}
	postDiscoveryControl(t, server, `{"otherReader":{"node":"`+discoveryNode1+`","on":false}}`)
	waitDiscoveryState(t, server, discoveryNode1, "INTERRUPTED")
}

func TestDiscoveryReadersSharedByReplicas(t *testing.T) {
	e1, primary, client1, token1 := newDiscoveryEnv(t, nil, `{"toolMs":1000,"watchdogMs":1000}`)
	_, secondary, client2, token2 := newDiscoveryEnv(t, nil, "")
	control1 := httptest.NewServer(primary.ControlHandler())
	control2 := httptest.NewServer(secondary.ControlHandler())
	t.Cleanup(control1.Close)
	t.Cleanup(control2.Close)
	postAdapterLikeControl(t, primary, "/control/replicas", fmt.Sprintf(`{"peer":%q,"primary":true}`, control2.URL))
	postAdapterLikeControl(t, secondary, "/control/replicas", fmt.Sprintf(`{"peer":%q}`, control1.URL))

	startDiscovery(t, client2, token2, discoveryNode1)
	stream1, cancel1 := progressStream(t, client1, token1, discoveryNode1)
	stream2, cancel2 := progressStream(t, client2, token2, discoveryNode1)
	if got := recvProgress(t, stream1).GetState(); got != discoverypb.EProgressState_PROGRESS_STATE_RUNNING {
		t.Fatalf("primary state = %v", got)
	}
	if got := recvProgress(t, stream2).GetState(); got != discoverypb.EProgressState_PROGRESS_STATE_RUNNING {
		t.Fatalf("secondary state = %v", got)
	}
	deadline := time.Now().Add(time.Second)
	for discoveryState(t, primary).Nodes[discoveryNode1].Readers != 2 {
		if time.Now().After(deadline) {
			t.Fatalf("читатели primary = %+v, ожидали 2", discoveryState(t, primary).Nodes[discoveryNode1])
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel1()
	for discoveryState(t, primary).Nodes[discoveryNode1].Readers != 1 {
		if time.Now().After(deadline) {
			t.Fatal("после ухода читателя primary осталось не 1 читатель")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel2()
	for discoveryState(t, primary).Nodes[discoveryNode1].Readers != 0 {
		if time.Now().After(deadline) {
			t.Fatal("после ухода читателя secondary осталось не 0 читателей")
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = e1
}

func postAdapterLikeControl(t *testing.T, server *fakengp.Server, path, body string) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, httpBody(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
	}
}

// П2: поток через реплику — та же гонка снимка и конца хода, что в TestDiscoveryStreamEndsWithTerminalPacket.
func TestDiscoveryReplicaStreamEndsWithTerminalPacket(t *testing.T) {
	_, primary, _, _ := newDiscoveryEnv(t, discoveryNetworkPatch(), `{"toolMs":60000,"watchdogMs":60000}`)
	_, secondary, client2, token2 := newDiscoveryEnv(t, discoveryNetworkPatch(), "")
	control1 := httptest.NewServer(primary.ControlHandler())
	control2 := httptest.NewServer(secondary.ControlHandler())
	t.Cleanup(control1.Close)
	t.Cleanup(control2.Close)
	postAdapterLikeControl(t, primary, "/control/replicas", fmt.Sprintf(`{"peer":%q,"primary":true}`, control2.URL))
	postAdapterLikeControl(t, secondary, "/control/replicas", fmt.Sprintf(`{"peer":%q}`, control1.URL))

	startDiscovery(t, client2, token2, discoveryNode1)
	var once sync.Once
	fakengp.SetDiscoveryAfterSnapshot(primary, func(node string) {
		once.Do(func() { fakengp.FinishDiscoveryNow(primary, node) })
	})
	stream, cancel := progressStream(t, client2, token2, discoveryNode1)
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
		t.Fatalf("последний пакет реплики = %v, want COMPLETED", last)
	}
}
