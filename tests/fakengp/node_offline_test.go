package fakengp_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

// О1-1, В-А1: node-offline повторяет прогон с лицензией (stand_lic_o1_cameras.out.txt:83, :237-242):
// отказ — HOST_STOPPED и STOPPED; возврат — HOST_FORBIDDEN и FORBIDDEN, затем событие без status и STARTED.
func TestNodeOfflinePublishesHostStatusAndNodeState(t *testing.T) {
	const forbidden = 300 * time.Millisecond
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword, NodeReturnForbidden: forbidden,
		EventHeartbeat: hostStatusHeartbeat})
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	token := e.login(t).GetTokenValue()
	stream := pullHostStatus(t, e, token, "o1-1")
	h := server.ControlHandler()
	nodeOffline := func(offline bool) {
		t.Helper()
		body := `{"node":"` + fakeServerUID + `","offline":false}`
		if offline {
			body = `{"node":"` + fakeServerUID + `","offline":true}`
		}
		if rec := postControlPath(t, h, "/control/node-offline", body); rec.Code != http.StatusNoContent {
			t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
		}
	}

	nodeOffline(true)
	if got := nextHostStatus(t, stream); got.GetStatus() != eventspb.HostStatus_HOST_STOPPED || got.GetDomain() == "" {
		t.Fatalf("после отказа: %v, ждали HOST_STOPPED с доменом", got)
	}
	if got := enumerateState(t, e, token, fakeServerUID); got != domainpb.NodeStateEnum_STOPPED {
		t.Fatalf("EnumerateNodes после отказа: %v, ждали STOPPED", got)
	}
	nodeOffline(true) // повтор не меняет состояния и событий не даёт

	nodeOffline(false)
	if got := nextHostStatus(t, stream); got.GetStatus() != eventspb.HostStatus_HOST_FORBIDDEN {
		t.Fatalf("после возврата: %v, ждали HOST_FORBIDDEN (повтор отказа не должен слать событие)", got)
	}
	if got := enumerateState(t, e, token, fakeServerUID); got != domainpb.NodeStateEnum_FORBIDDEN {
		t.Fatalf("EnumerateNodes в окне NodeReturnForbidden: %v, ждали FORBIDDEN", got)
	}
	started := nextHostStatus(t, stream)
	if started.GetStatus() != eventspb.HostStatus_HOST_STARTED {
		t.Fatalf("конец возврата: %v, ждали HOST_STARTED", started)
	}
	if got := enumerateState(t, e, token, fakeServerUID); got != domainpb.NodeStateEnum_STARTED {
		t.Fatalf("EnumerateNodes после возврата: %v, ждали STARTED", got)
	}
}

func TestNodeOfflineReturnWithoutForbiddenWindow(t *testing.T) {
	e, server := newHostStatusEnv(t)
	token := e.login(t).GetTokenValue()
	stream := pullHostStatus(t, e, token, "o1-2")
	h := server.ControlHandler()
	var got []string
	for _, body := range []string{`{"node":"` + fakeServerUID + `","offline":false}`, `{"node":"` + fakeServerUID + `","offline":true}`, `{"node":"` + fakeServerUID + `","offline":false}`} {
		if rec := postControlPath(t, h, "/control/node-offline", body); rec.Code != http.StatusNoContent {
			t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
		}
	}
	for len(got) < 3 {
		got = append(got, nextHostStatus(t, stream).GetStatus().String())
	}
	// Первый offline=false на работающем узле событий не даёт.
	if want := []string{"HOST_STOPPED", "HOST_FORBIDDEN", "HOST_STARTED"}; !slices.Equal(got, want) {
		t.Fatalf("события: %v, ждали %v", got, want)
	}
	if state := enumerateState(t, e, token, fakeServerUID); state != domainpb.NodeStateEnum_STARTED {
		t.Fatalf("EnumerateNodes: %v, ждали STARTED", state)
	}
}

func TestNodeOfflineStateClearedByReset(t *testing.T) {
	e, server := newChangeEnvWithServer(t)
	token := e.login(t).GetTokenValue()
	h := server.ControlHandler()
	if rec := postControlPath(t, h, "/control/node-offline", `{"node":"`+fakeServerUID+`","offline":true}`); rec.Code != http.StatusNoContent {
		t.Fatalf("node-offline: %d %s", rec.Code, rec.Body)
	}
	if rec := postControlPath(t, h, "/control/reset", `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if state := enumerateState(t, e, token, fakeServerUID); state != domainpb.NodeStateEnum_STARTED {
		t.Fatalf("EnumerateNodes после сброса: %v, ждали STARTED", state)
	}
}

// hostStatusHeartbeat — частый пустой пакет. У подписки типа 18 нет кэшированных событий, и её первый пакет —
// heartbeat (tests/fakengp/notifier.go:203-221); при 5 с по умолчанию каждый тест ждал его 5 с.
const hostStatusHeartbeat = 15 * time.Millisecond

// newHostStatusEnv — как newChangeEnvWithServer, но с частым heartbeat для подписки типа 18.
func newHostStatusEnv(t *testing.T) (*env, *fakengp.Server) {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword, EventHeartbeat: hostStatusHeartbeat})
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	return e, server
}

// hostStream — поток типа 18; события одного пакета отдаются по одному.
type hostStream struct {
	stream  eventspb.DomainNotifier_PullEventsClient
	pending []*eventspb.HostStatus
}

func pullHostStatus(t *testing.T, e *env, token, id string) *hostStream {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken(token))
	t.Cleanup(cancel)
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_HostStatusChangedEvent}}}
	stream, err := eventspb.NewDomainNotifierClient(e.conn).PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: filters})
	if err != nil {
		t.Fatalf("PullEvents: %v", err)
	}
	if _, err := stream.Recv(); err != nil { // первый пакет — подписка открыта
		t.Fatalf("Recv: %v", err)
	}
	return &hostStream{stream: stream}
}

// nextHostStatus отдаёт следующее событие типа 18; пакеты без событий (heartbeat) пропускает.
func nextHostStatus(t *testing.T, hs *hostStream) *eventspb.HostStatus {
	t.Helper()
	for len(hs.pending) == 0 {
		packet, err := hs.stream.Recv()
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		for _, item := range packet.GetItems() {
			host := &eventspb.HostStatus{}
			if err := item.GetBody().UnmarshalTo(host); err != nil {
				t.Fatalf("событие %v: %v", item, err)
			}
			if host.GetNodeName() != fakeServerUID {
				t.Fatalf("событие чужого узла: %v", host)
			}
			hs.pending = append(hs.pending, host)
		}
	}
	host := hs.pending[0]
	hs.pending = hs.pending[1:]
	return host
}

func enumerateState(t *testing.T, e *env, token, node string) domainpb.NodeStateEnum_NodeState {
	t.Helper()
	resp, err := domainpb.NewDomainManagerClient(e.conn).EnumerateNodes(withToken(token), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range resp.GetNodes() {
		if n.GetName() == node {
			return n.GetState()
		}
	}
	t.Fatalf("узла %s нет в EnumerateNodes", node)
	return 0
}
