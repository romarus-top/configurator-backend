package fakengp_test

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

type notifierEnv struct {
	env    *env
	server *fakengp.Server
	client eventspb.DomainNotifierClient
	token  string
}

type eventStream interface {
	Recv() (*eventspb.Events, error)
}

type recvResult struct {
	packet *eventspb.Events
	err    error
}

type sendGateStream struct {
	grpc.ServerStream
	entered chan struct{}
	release chan struct{}
}

func (s *sendGateStream) SendMsg(message any) error {
	if packet, ok := message.(*eventspb.Events); ok && len(packet.GetItems()) == 1 &&
		packet.GetItems()[0].GetEventName() == "second" {
		close(s.entered)
		<-s.release
	}
	return s.ServerStream.SendMsg(message)
}

func newNotifierEnv(t *testing.T, queueSize int) *notifierEnv {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{
		Users:          []fakengp.User{testUser},
		Password:       testPassword,
		EventHeartbeat: 15 * time.Millisecond,
		EventQueueSize: queueSize,
	})
	return &notifierEnv{
		env:    e,
		server: server,
		client: eventspb.NewDomainNotifierClient(e.conn),
		token:  e.login(t).GetTokenValue(),
	}
}

func includeConfig() *eventspb.EventFilters {
	return &eventspb.EventFilters{Include: []*eventspb.EventFilter{
		{EventType: eventspb.EEventType_ET_ConfigChangedEvent},
	}}
}

func (n *notifierEnv) pull(t *testing.T, id string, filters *eventspb.EventFilters) (eventspb.DomainNotifier_PullEventsClient, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken(n.token))
	stream, err := n.client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: filters})
	if err != nil {
		cancel()
		t.Fatalf("PullEvents: %v", err)
	}
	t.Cleanup(cancel)
	return stream, cancel
}

func (n *notifierEnv) update(id string, filters *eventspb.EventFilters) error {
	ctx, cancel := context.WithTimeout(withToken(n.token), time.Second)
	defer cancel()
	_, err := n.client.UpdateSubscription(ctx, &eventspb.UpdateSubscriptionRequest{
		SubscriptionId: id,
		Filters:        filters,
	})
	return err
}

func (n *notifierEnv) awaitActive(t *testing.T, id string, filters *eventspb.EventFilters) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		err := n.update(id, filters)
		if err == nil {
			return
		}
		if status.Code(err) != codes.NotFound {
			t.Fatalf("UpdateSubscription: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("подписка %q не открылась: %v", id, err)
		}
		time.Sleep(time.Millisecond)
	}
}

func (n *notifierEnv) awaitRemoved(t *testing.T, id string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for {
		err := n.update(id, includeConfig())
		if status.Code(err) == codes.NotFound {
			return
		}
		if err != nil {
			t.Fatalf("UpdateSubscription после разрыва: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("подписка %q не удалена после разрыва", id)
		}
		time.Sleep(time.Millisecond)
	}
}

func recvPacket(t *testing.T, stream eventStream) (*eventspb.Events, error) {
	t.Helper()
	result := make(chan recvResult, 1)
	go func() {
		packet, err := stream.Recv()
		result <- recvResult{packet: packet, err: err}
	}()
	select {
	case r := <-result:
		return r.packet, r.err
	case <-time.After(2 * time.Second):
		t.Fatal("таймаут ожидания пакета событий")
		return nil, nil
	}
}

func expectEvent(t *testing.T, stream eventStream, name string) {
	t.Helper()
	for {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		if len(packet.GetItems()) == 0 {
			continue
		}
		if len(packet.GetItems()) != 1 || packet.GetItems()[0].GetEventName() != name {
			t.Fatalf("пакет = %v, ждали только событие %q", packet, name)
		}
		return
	}
}

func expectHeartbeat(t *testing.T, stream eventStream) {
	t.Helper()
	packet, err := recvPacket(t, stream)
	if err != nil {
		t.Fatalf("Recv heartbeat: %v", err)
	}
	if len(packet.GetItems()) != 0 {
		t.Fatalf("вместо пустого heartbeat пришёл пакет %v", packet)
	}
}

func expectStreamEnd(t *testing.T, stream eventStream) {
	t.Helper()
	_, err := recvPacket(t, stream)
	if err == nil {
		t.Fatal("поток остался открыт после отключения")
	}
	if err != io.EOF && status.Code(err) != codes.OK {
		t.Fatalf("завершение потока: %v", err)
	}
}

func testEvent(name string, eventType eventspb.EEventType, subjects ...string) *eventspb.Event {
	return &eventspb.Event{EventType: eventType, EventName: name, Subjects: subjects}
}

func TestPullEventsNoReplayAfterReconnect(t *testing.T) {
	n := newNotifierEnv(t, 0)
	_, cancel := n.pull(t, "reconnect", includeConfig())
	n.awaitActive(t, "reconnect", includeConfig())
	cancel()
	n.awaitRemoved(t, "reconnect")

	n.server.PublishEvent(testEvent("lost", eventspb.EEventType_ET_ConfigChangedEvent, "packet"))

	reopened, _ := n.pull(t, "reconnect", includeConfig())
	n.awaitActive(t, "reconnect", includeConfig())
	expectHeartbeat(t, reopened)
}

func TestPullEventsDuplicateIDAlreadyExists(t *testing.T) {
	n := newNotifierEnv(t, 0)
	_, _ = n.pull(t, "duplicate", includeConfig())
	n.awaitActive(t, "duplicate", includeConfig())

	stream, err := n.client.PullEvents(withToken(n.token), &eventspb.PullEventsRequest{
		SubscriptionId: "duplicate",
		Filters:        includeConfig(),
	})
	if err == nil {
		_, err = recvPacket(t, stream)
	}
	if status.Code(err) != codes.AlreadyExists {
		t.Fatalf("код повторного PullEvents = %v, ошибка %v", status.Code(err), err)
	}
}

func TestPullEventsEmptyIncludeDeliversNothing(t *testing.T) {
	n := newNotifierEnv(t, 0)
	stream, _ := n.pull(t, "empty", &eventspb.EventFilters{})
	n.awaitActive(t, "empty", &eventspb.EventFilters{})
	n.server.PublishEvent(testEvent("hidden", eventspb.EEventType_ET_ConfigChangedEvent))
	expectHeartbeat(t, stream)
}

func TestPullEventsIncludeExcludeAndSubject(t *testing.T) {
	n := newNotifierEnv(t, 0)
	filters := &eventspb.EventFilters{
		Include: []*eventspb.EventFilter{
			{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: "packet-a"},
			{EventType: eventspb.EEventType_ET_ArchiveChangedEvent},
		},
		Exclude: []*eventspb.EventFilter{
			{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: "blocked"},
			{EventType: eventspb.EEventType_ET_ArchiveChangedEvent},
		},
	}
	stream, _ := n.pull(t, "filters", filters)
	n.awaitActive(t, "filters", filters)
	n.server.PublishEvent(testEvent("wrong-subject", eventspb.EEventType_ET_ConfigChangedEvent, "packet-b"))
	n.server.PublishEvent(testEvent("wrong-type", eventspb.EEventType_ET_CameraChangedEvent, "packet-a"))
	n.server.PublishEvent(testEvent("excluded-type", eventspb.EEventType_ET_ArchiveChangedEvent, "packet-a"))
	n.server.PublishEvent(testEvent("excluded-subject", eventspb.EEventType_ET_ConfigChangedEvent, "blocked"))
	n.server.PublishEvent(testEvent("wanted", eventspb.EEventType_ET_ConfigChangedEvent, "other", "packet-a"))
	expectEvent(t, stream, "wanted")
	expectHeartbeat(t, stream)
}

func TestPullEventsCurrentNodeOnlyAndMasks(t *testing.T) {
	n := newNotifierEnv(t, 0)
	filters := &eventspb.EventFilters{
		Include:      []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_ConfigChangedEvent, CurrentNodeEventsOnly: true}},
		RequiredMask: 0x3,
		ExcludedMask: 0x4,
	}
	stream, _ := n.pull(t, "origin-mask", filters)
	n.awaitActive(t, "origin-mask", filters)
	external := testEvent("external", eventspb.EEventType_ET_ConfigChangedEvent)
	external.External = true
	external.Mask = 0x3
	n.server.PublishEvent(external)
	missingBits := testEvent("missing-bits", eventspb.EEventType_ET_ConfigChangedEvent)
	missingBits.Mask = 0x1
	n.server.PublishEvent(missingBits)
	excludedBits := testEvent("excluded-bits", eventspb.EEventType_ET_ConfigChangedEvent)
	excludedBits.Mask = 0x7
	n.server.PublishEvent(excludedBits)
	wanted := testEvent("wanted", eventspb.EEventType_ET_ConfigChangedEvent)
	wanted.Mask = 0x3
	n.server.PublishEvent(wanted)
	expectEvent(t, stream, "wanted")
	expectHeartbeat(t, stream)
}

func TestUpdateSubscriptionChangesFiltersAndReplaysCache(t *testing.T) {
	n := newNotifierEnv(t, 0)
	stream, _ := n.pull(t, "update", includeConfig())
	n.awaitActive(t, "update", includeConfig())
	n.server.PublishCachedEvent("camera", testEvent("cached-state", eventspb.EEventType_ET_ObjectActivatedEvent, "camera"))
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{
		{EventType: eventspb.EEventType_ET_ObjectActivatedEvent},
	}}
	if err := n.update("update", filters); err != nil {
		t.Fatalf("UpdateSubscription: %v", err)
	}
	expectEvent(t, stream, "cached-state")
	n.server.PublishEvent(testEvent("old-filter", eventspb.EEventType_ET_ConfigChangedEvent))
	n.server.PublishEvent(testEvent("new-filter", eventspb.EEventType_ET_ObjectActivatedEvent))
	expectEvent(t, stream, "new-filter")
	expectHeartbeat(t, stream)
}

func TestUpdateSubscriptionUnknownIDNotFound(t *testing.T) {
	n := newNotifierEnv(t, 0)
	if err := n.update("missing", includeConfig()); status.Code(err) != codes.NotFound {
		t.Fatalf("код UpdateSubscription = %v, ошибка %v", status.Code(err), err)
	}
}

func TestPullEventsHeartbeat(t *testing.T) {
	n := newNotifierEnv(t, 0)
	stream, _ := n.pull(t, "heartbeat", includeConfig())
	n.awaitActive(t, "heartbeat", includeConfig())
	expectHeartbeat(t, stream)
	expectHeartbeat(t, stream)
}

func TestPullEventsQueueOverflowDropsNewest(t *testing.T) {
	server := fakengp.New(fakengp.Options{
		Users:          []fakengp.User{testUser},
		Password:       testPassword,
		EventHeartbeat: 15 * time.Millisecond,
		EventQueueSize: 1,
	})
	listener := bufconn.Listen(1 << 20)
	entered := make(chan struct{})
	release := make(chan struct{})
	grpcServer := server.GRPCServer(grpc.ChainStreamInterceptor(
		func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
			if info.FullMethod == eventspb.DomainNotifier_PullEvents_FullMethodName {
				stream = &sendGateStream{ServerStream: stream, entered: entered, release: release}
			}
			return handler(srv, stream)
		}))
	go grpcServer.Serve(listener)
	t.Cleanup(grpcServer.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet-overflow",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	login, err := authpb.NewAuthenticationServiceClient(conn).AuthenticateEx2(context.Background(),
		&authpb.AuthenticateRequest{UserName: testUser.Login, Password: testPassword})
	if err != nil {
		t.Fatal(err)
	}
	n := &notifierEnv{
		server: server,
		client: eventspb.NewDomainNotifierClient(conn),
		token:  login.GetTokenValue(),
	}
	stream, _ := n.pull(t, "overflow", includeConfig())
	n.awaitActive(t, "overflow", includeConfig())
	n.server.PublishEvent(testEvent("first", eventspb.EEventType_ET_ConfigChangedEvent))
	expectEvent(t, stream, "first")

	n.server.PublishEvent(testEvent("second", eventspb.EEventType_ET_ConfigChangedEvent))
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("отправитель не заблокирован на втором событии")
	}
	n.server.PublishEvent(testEvent("third", eventspb.EEventType_ET_ConfigChangedEvent))
	n.server.PublishEvent(testEvent("dropped", eventspb.EEventType_ET_ConfigChangedEvent))
	close(release)

	expectEvent(t, stream, "second")
	expectEvent(t, stream, "third")
	expectHeartbeat(t, stream)
}

func TestDisconnectEventChannel(t *testing.T) {
	n := newNotifierEnv(t, 0)
	stream, _ := n.pull(t, "disconnect", includeConfig())
	n.awaitActive(t, "disconnect", includeConfig())
	ctx, cancel := context.WithTimeout(withToken(n.token), time.Second)
	defer cancel()
	_, err := n.client.DisconnectEventChannel(ctx, &eventspb.DisconnectEventChannelRequest{SubscriptionId: "disconnect"})
	if err != nil {
		t.Fatalf("DisconnectEventChannel: %v", err)
	}
	expectStreamEnd(t, stream)
	n.awaitRemoved(t, "disconnect")

	_, err = n.client.DisconnectEventChannel(ctx, &eventspb.DisconnectEventChannelRequest{SubscriptionId: "missing"})
	if err != nil {
		t.Fatalf("DisconnectEventChannel для отсутствующего id: %v", err)
	}
}

func TestDisconnectAll(t *testing.T) {
	n := newNotifierEnv(t, 0)
	first, _ := n.pull(t, "all-1", includeConfig())
	second, _ := n.pull(t, "all-2", includeConfig())
	n.awaitActive(t, "all-1", includeConfig())
	n.awaitActive(t, "all-2", includeConfig())
	n.server.DisconnectEventChannels()
	expectStreamEnd(t, first)
	expectStreamEnd(t, second)
	n.awaitRemoved(t, "all-1")
	n.awaitRemoved(t, "all-2")
}

func TestPullEventsCachedStateReplayedAndReplaced(t *testing.T) {
	n := newNotifierEnv(t, 0)
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{
		{EventType: eventspb.EEventType_ET_ObjectActivatedEvent},
	}}
	n.server.PublishCachedEvent("camera", testEvent("old-state", eventspb.EEventType_ET_ObjectActivatedEvent))
	n.server.PublishCachedEvent("camera", testEvent("current-state", eventspb.EEventType_ET_ObjectActivatedEvent))

	stream, cancel := n.pull(t, "cached", filters)
	expectEvent(t, stream, "current-state")
	expectHeartbeat(t, stream)
	cancel()
	n.awaitRemoved(t, "cached")

	reopened, _ := n.pull(t, "cached", filters)
	expectEvent(t, reopened, "current-state")
	expectHeartbeat(t, reopened)
}
