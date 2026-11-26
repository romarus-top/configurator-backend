package fakengp_test

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func lingerNotifierEnv(t *testing.T, linger time.Duration) *notifierEnv {
	t.Helper()
	e, server := newEnvWithOptions(t, fakengp.Options{
		Users:              []fakengp.User{testUser},
		Password:           testPassword,
		EventHeartbeat:     15 * time.Millisecond,
		SubscriptionLinger: linger,
	})
	return &notifierEnv{
		env:    e,
		server: server,
		client: eventspb.NewDomainNotifierClient(e.conn),
		token:  e.login(t).GetTokenValue(),
	}
}

// openCode открывает PullEvents и возвращает код первого Recv: OK, если пришёл пакет.
func openCode(t *testing.T, n *notifierEnv, id string) codes.Code {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken(n.token))
	t.Cleanup(cancel)
	stream, err := n.client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: includeConfig()})
	if err == nil {
		_, err = recvPacket(t, stream)
	}
	return status.Code(err)
}

// release освобождает id после разрыва со стороны клиента, как адаптер на ALREADY_EXISTS:
// без этого стенд держит id ~1 с (Е1-2).
func (n *notifierEnv) release(t *testing.T, id string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(withToken(n.token), time.Second)
	defer cancel()
	if _, err := n.client.DisconnectEventChannel(ctx, &eventspb.DisconnectEventChannelRequest{SubscriptionId: id}); err != nil {
		t.Fatalf("DisconnectEventChannel %q: %v", id, err)
	}
}

// Е1-2: после разрыва со стороны клиента стенд ~1 с отвечает тем же id ALREADY_EXISTS (1051 и 1082 мс);
// DisconnectEventChannel освобождает id сразу
// (../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:245-257).
func TestPullEventsIDLingersAfterClientEnd(t *testing.T) {
	n := lingerNotifierEnv(t, 500*time.Millisecond)
	_, cancel := n.pull(t, "linger", includeConfig())
	n.awaitActive(t, "linger", includeConfig())
	cancel()
	time.Sleep(50 * time.Millisecond)
	if got := openCode(t, n, "linger"); got != codes.AlreadyExists {
		t.Fatalf("код повторного PullEvents в окне занятости = %v, ждали AlreadyExists", got)
	}
	ctx, stop := context.WithTimeout(withToken(n.token), time.Second)
	defer stop()
	if _, err := n.client.DisconnectEventChannel(ctx, &eventspb.DisconnectEventChannelRequest{SubscriptionId: "linger"}); err != nil {
		t.Fatalf("DisconnectEventChannel: %v", err)
	}
	if got := openCode(t, n, "linger"); got != codes.OK {
		t.Fatalf("код PullEvents после DisconnectEventChannel = %v", got)
	}
}

func TestPullEventsIDFreedAfterLinger(t *testing.T) {
	n := lingerNotifierEnv(t, 100*time.Millisecond)
	_, cancel := n.pull(t, "freed", includeConfig())
	n.awaitActive(t, "freed", includeConfig())
	cancel()
	time.Sleep(250 * time.Millisecond)
	if got := openCode(t, n, "freed"); got != codes.OK {
		t.Fatalf("код PullEvents после окна занятости = %v", got)
	}
}

// М1-4: subjects ConfigChangedEvent — имя пакета, тип и короткое имя узла
// (../ngp.axxon/BL/NativeBL/EventTypeTraits.h:786-799). Фильтр по короткому узлу пропускает событие,
// по «hosts/узел» — нет, как на стенде (docs/dev-notes/работа/stand_m1_events.out.txt:15).
func TestConfigChangedSubjectFilterByShortNode(t *testing.T) {
	n := loadedNotifierEnv(t)
	short := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: fakeServerUID}}}
	long := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: "hosts/" + fakeServerUID}}}
	byType := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: "DeviceIpint"}}}
	shortStream, _ := n.pull(t, "subject-short", short)
	longStream, longCancel := n.pull(t, "subject-long", long)
	typeStream, _ := n.pull(t, "subject-type", byType)
	n.awaitActive(t, "subject-short", short)
	n.awaitActive(t, "subject-long", long)
	n.awaitActive(t, "subject-type", byType)
	resp, err := changeConfig(t, n.env, n.token, &configpb.Unit{
		Uid: fakeDeviceUID + "/VideoChannel.0", Type: "VideoChannel",
		Properties: []*configpb.Property{stringChangeProperty("display_name", "Фильтр узла")},
	})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig: resp=%v err=%v", resp, err)
	}
	for name, stream := range map[string]eventStream{"узел": shortStream, "тип": typeStream} {
		event := nextEvent(t, stream)
		want := []string{fakeDeviceUID, "DeviceIpint", fakeServerUID}
		got := event.GetSubjects()
		if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
			t.Fatalf("фильтр %s: subjects = %v, ждали %v", name, got, want)
		}
	}
	expectNoEvent(t, longStream, longCancel)
}
