package ngp_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

type eventsEnv struct {
	conn    *ngp.Conn
	fake    *fakengp.Server
	session ngp.Session
	raw     eventspb.DomainNotifierClient
}

// startEventsFake поднимает поддельный NGP с частым пульсом heartbeat и входит учёткой root.
func startEventsFake(t *testing.T, heartbeat, ttl time.Duration) *eventsEnv {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := fakengp.New(fakengp.Options{Password: testPassword, TokenTTL: ttl, EventHeartbeat: heartbeat})
	if err := s.Load(st); err != nil {
		t.Fatal(err)
	}
	dialBuf, stop := fakengp.ServeBufconn(s)
	dial := []grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dialBuf(ctx, addr) }),
	}
	c, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"}, dial...)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	cc, err := grpc.NewClient("passthrough:///bufnet", dial...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cc.Close()
		c.Close()
		stop()
	})
	sess, err := c.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return &eventsEnv{conn: c, fake: s, session: sess, raw: eventspb.NewDomainNotifierClient(cc)}
}

func fastOptions(id string, sess ngp.Session) ngp.SubscribeOptions {
	return ngp.SubscribeOptions{
		ID:               id,
		Session:          sess,
		MinBackoff:       5 * time.Millisecond,
		MaxBackoff:       40 * time.Millisecond,
		HeartbeatTimeout: 300 * time.Millisecond,
	}
}

// next ждёт событие, пропуская пульс; false — канал закрыт.
func next(t *testing.T, ch <-chan ngp.Event) (ngp.Event, bool) {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return ngp.Event{}, false
			}
			// Снимок охраны (тип 21) приходит при каждом открытии подписки (ADR-022, пункт 4):
			// эти тесты его не проверяют.
			if ev.Kind == ngp.KindHeartbeat || ev.Kind == ngp.KindArm {
				continue
			}
			return ev, true
		case <-timeout:
			t.Fatal("нет события за 3 с")
		}
	}
}

func mustAny(t *testing.T, m proto.Message) *anypb.Any {
	t.Helper()
	a, err := anypb.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// waitResync ждёт resync первым событием. Событие до открытия подписки теряется,
// как у NGP, поэтому публикуем только после resync.
func waitResync(t *testing.T, ch <-chan ngp.Event) {
	t.Helper()
	ev, ok := next(t, ch)
	if !ok || ev.Kind != ngp.KindResync {
		t.Fatalf("первое событие = %+v (открыт=%v), ожидали resync", ev, ok)
	}
}

func TestSubscriptionIDStable(t *testing.T) {
	a := ngp.SubscriptionID("inst1", "user|1")
	if a != ngp.SubscriptionID("inst1", "user|1") {
		t.Fatal("идентификатор не детерминирован")
	}
	if !strings.HasPrefix(a, "cfg-inst1-") {
		t.Errorf("идентификатор %q без префикса cfg-<экземпляр>-", a)
	}
	if a == ngp.SubscriptionID("inst2", "user|1") || a == ngp.SubscriptionID("inst1", "user|2") {
		t.Error("разные экземпляры или ключи дают один идентификатор")
	}
}

func TestSubscribeConvertsWhitelistedEvents(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-convert", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)

	cases := []struct {
		ev   *eventspb.Event
		want ngp.Event
	}{
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_ConfigChangedEvent, External: true, Body: mustAny(t, &eventspb.ConfigChangedEvent{
				Name: "hosts/NODE1/DeviceIpint.1", NodeName: "NODE1", Action: eventspb.ConfigChangedEvent_REMOVED, Etag: ""})},
			want: ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceConfig, Name: "hosts/NODE1/DeviceIpint.1", Node: "NODE1", Action: ngp.ActionRemoved, External: true},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_SharedConfigChangedEvent, Body: mustAny(t, &eventspb.SharedConfigChangedEvent{
				Name: "groups/Group.1", Action: eventspb.SharedConfigChangedEvent_CHANGED, Etag: "e2"})},
			want: ngp.Event{Kind: ngp.KindConfig, Source: ngp.SourceShared, Name: "groups/Group.1", Action: ngp.ActionChanged, Etag: "e2"},
		},
		{
			// У CameraChangedEvent значения перечисления другие, чем у ConfigChangedEvent: REMOVED=2, CHANGED=3.
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_CameraChangedEvent, Body: mustAny(t, &eventspb.CameraChangedEvent{
				Id: "hosts/NODE1/DeviceIpint.1/SourceEndpoint.video:0:0", Action: eventspb.CameraChangedEvent_CHANGED})},
			want: ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceCamera, Name: "hosts/NODE1/DeviceIpint.1/SourceEndpoint.video:0:0", Action: ngp.ActionChanged},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_ComponentChangedEvent, Body: mustAny(t, &eventspb.ComponentChangedEvent{
				Id: "hosts/NODE1/AVDetector.1/EventSupplier", Action: eventspb.ComponentChangedEvent_ADDED})},
			want: ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceComponent, Name: "hosts/NODE1/AVDetector.1/EventSupplier", Action: ngp.ActionAdded},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_ArchiveChangedEvent, Body: mustAny(t, &eventspb.ArchiveChangedEvent{
				Id: "hosts/NODE1/MultimediaStorage.A/MultimediaStorage", Action: eventspb.ArchiveChangedEvent_REMOVED})},
			want: ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceArchive, Name: "hosts/NODE1/MultimediaStorage.A/MultimediaStorage", Action: ngp.ActionRemoved},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent, Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{
				GroupId: "g1"})},
			want: ngp.Event{Kind: ngp.KindTopology, Source: ngp.SourceMembership, Name: "g1"},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_HostStatusChangedEvent, Body: mustAny(t, &eventspb.HostStatus{
				NodeName: "NODE2", Domain: "d1", Status: eventspb.HostStatus_HOST_CRASHED})},
			want: ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: "NODE2", Node: "NODE2", Domain: "d1", Link: "offline"},
		},
		{
			// Д1-1: после DropNode узел вне домена — пустой domain, status опущен (HOST_STARTED).
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_HostStatusChangedEvent, Body: mustAny(t, &eventspb.HostStatus{
				NodeName: "NODE4", Domain: "d1-TRANSIENT"})},
			want: ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: "NODE4", Node: "NODE4", Domain: "d1-TRANSIENT", Link: "online"},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_HostStatusChangedEvent, Body: mustAny(t, &eventspb.HostStatus{
				NodeName: "NODE3", Status: eventspb.HostStatus_HOST_ALIEN})},
			want: ngp.Event{Kind: ngp.KindState, Source: ngp.SourceHost, Name: "NODE3", Node: "NODE3", Link: "unknown"},
		},
		{
			ev: &eventspb.Event{EventType: eventspb.EEventType_ET_ObjectActivatedEvent, Body: mustAny(t, &eventspb.ObjectActivatedEvent{
				IsActivated: false, ObjectIdExt: &eventspb.ComponentRef{AccessPoint: "hosts/NODE1/DeviceIpint.2/SourceEndpoint.video:0:0"},
				NodeInfo: &eventspb.NodeRef{Name: "NODE1"}})},
			want: ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: "hosts/NODE1/DeviceIpint.2/SourceEndpoint.video:0:0", Node: "NODE1", Link: "offline"},
		},
	}
	for _, tc := range cases {
		env.fake.PublishEvent(tc.ev)
		got, ok := next(t, ch)
		if !ok {
			t.Fatal("канал закрыт")
		}
		if got != tc.want {
			t.Errorf("тип %v: событие = %+v,\nожидали %+v", tc.ev.GetEventType(), got, tc.want)
		}
	}
}

func TestSubscribeSkipsNotWhitelisted(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-white", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	// Тип 4 не берём (В-26 «б»): поддельный NGP отбрасывает его по фильтру подписки.
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_IpDeviceStateChangedEvent,
		Body: mustAny(t, &eventspb.IpDeviceStateChangedEvent{})})
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent,
		Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{GroupId: "after"})})
	got, _ := next(t, ch)
	if got.Source != ngp.SourceMembership || got.Name != "after" {
		t.Fatalf("событие = %+v, ожидали только состав папки after", got)
	}
}

// Е1-1, Е1-8: префиксы кэша CacheableEvent и WithdrawCachedEvent и повтор RenewCachedEvent
// несут тело своего типа с event_type исходного события (../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:74-117).
// Адаптер пропускает их молча; тело после префикса применяется как обычно.
func TestSubscribeSkipsCachePrefixesSilently(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-prefix", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	ap := "hosts/NODE1/DeviceIpint.2/SourceEndpoint.video:0:0"
	body := &eventspb.Event{EventType: eventspb.EEventType_ET_ObjectActivatedEvent, EventName: "axxonsoft.bl.events.ObjectActivatedEvent",
		Body: mustAny(t, &eventspb.ObjectActivatedEvent{IsActivated: true, ObjectIdExt: &eventspb.ComponentRef{AccessPoint: ap},
			NodeInfo: &eventspb.NodeRef{Name: "NODE1"}}), Subjects: []string{ap}}
	env.fake.PublishCachedEvent(ap+"_ET_ObjectActivatedEvent_22", body)
	env.fake.RenewCachedEvents()
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_ObjectActivatedEvent, EventName: "axxonsoft.bl.events.WithdrawCachedEvent",
		Body: mustAny(t, &eventspb.WithdrawCachedEvent{Tag: ap + "_ET_ObjectActivatedEvent_22", Id: "u1"}), Subjects: []string{ap}})
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent,
		Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{GroupId: "after"})})

	got, _ := next(t, ch)
	if want := (ngp.Event{Kind: ngp.KindState, Source: ngp.SourceActivated, Name: ap, Node: "NODE1", Link: "online"}); got != want {
		t.Fatalf("первое событие = %+v, ожидали тело после префикса %+v", got, want)
	}
	if got, _ = next(t, ch); got.Source != ngp.SourceMembership || got.Name != "after" {
		t.Fatalf("событие = %+v, ожидали только состав папки after: префиксы и повтор кэша — не события", got)
	}
	if strings.Contains(logs.String(), "не разобрано") {
		t.Fatalf("предупреждение на префиксе кэша:\n%s", logs.String())
	}
}

func TestSubscribeReopensAfterServerDisconnect(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-reopen", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	env.fake.DisconnectEventChannels()
	// Разрыв = полная сверка: после переоткрытия — снова resync.
	waitResync(t, ch)
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent,
		Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{GroupId: "g"})})
	if got, _ := next(t, ch); got.Source != ngp.SourceMembership {
		t.Fatalf("после переоткрытия событие = %+v", got)
	}
}

func TestSubscribeReopensWhenHeartbeatMissing(t *testing.T) {
	// Поддельный NGP не шлёт пульс (час), адаптер ждёт 300 мс.
	env := startEventsFake(t, time.Hour, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-silent", env.session))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(800 * time.Millisecond)
	if n := env.fake.Calls()[eventspb.DomainNotifier_PullEvents_FullMethodName]; n < 2 {
		t.Fatalf("PullEvents вызван %d раз, ожидали переоткрытие после тишины", n)
	}
	// Открытый канал подтверждается первым пакетом: resync идёт перед событием.
	env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent,
		Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{GroupId: "g"})})
	waitResync(t, ch)
	// Снимок охраны (тип 21) подтверждает каждое переоткрытие за время тишины, поэтому resync бывает не один.
	got, _ := next(t, ch)
	for got.Kind == ngp.KindResync {
		got, _ = next(t, ch)
	}
	if got.Source != ngp.SourceMembership {
		t.Fatalf("событие = %+v", got)
	}
}

func TestSubscribeNoFalseBreakWithHeartbeat(t *testing.T) {
	env := startEventsFake(t, 30*time.Millisecond, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-alive", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	beats := 0
	deadline := time.After(900 * time.Millisecond)
loop:
	for {
		select {
		case ev := <-ch:
			if ev.Kind == ngp.KindArm {
				continue
			}
			if ev.Kind == ngp.KindHeartbeat {
				beats++
				continue
			}
			t.Fatalf("лишнее событие %+v", ev)
		case <-deadline:
			break loop
		}
	}
	if beats == 0 {
		t.Error("пульс не передан подписчику")
	}
	if n := env.fake.Calls()[eventspb.DomainNotifier_PullEvents_FullMethodName]; n != 1 {
		t.Errorf("PullEvents вызван %d раз при живом пульсе, ожидали 1", n)
	}
}

func TestSubscribeAlreadyExistsRetries(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	// Старый канал с тем же идентификатором ещё жив (NGP не успел его убрать).
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stale, err := env.raw.PullEvents(ngp.WithToken(ctx, env.session.Token), &eventspb.PullEventsRequest{SubscriptionId: "cfg-test-dup"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stale.Recv(); err != nil {
		t.Fatal(err)
	}
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-dup", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	if n := env.fake.Calls()[eventspb.DomainNotifier_DisconnectEventChannel_FullMethodName]; n == 0 {
		t.Error("на ALREADY_EXISTS адаптер не убрал свой старый канал")
	}
}

// Е1-2: адаптер сам рвёт канал по тишине, а NGP ещё ~1 с держит id занятым (ALREADY_EXISTS).
// Переподключение проходит ветку «ALREADY_EXISTS → DisconnectEventChannel → повтор».
func TestSubscribeReopenAfterOwnBreakPassesAlreadyExists(t *testing.T) {
	env := startEventsFake(t, time.Hour, time.Hour)
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-linger", env.session))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for env.fake.Calls()[eventspb.DomainNotifier_DisconnectEventChannel_FullMethodName] == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("за 3 с нет DisconnectEventChannel, PullEvents %d", env.fake.Calls()[eventspb.DomainNotifier_PullEvents_FullMethodName])
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Обычные события получает только открытый канал: публикуем, пока одно не дойдёт.
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case ev := <-ch:
			if ev.Kind == ngp.KindResync || ev.Kind == ngp.KindHeartbeat || ev.Kind == ngp.KindArm {
				continue
			}
			if ev.Source != ngp.SourceMembership {
				t.Fatalf("после переоткрытия событие = %+v", ev)
			}
			return
		case <-tick.C:
			if time.Now().After(deadline.Add(3 * time.Second)) {
				t.Fatal("после переоткрытия события нет")
			}
			env.fake.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_GroupMembershipChangedEvent,
				Body: mustAny(t, &eventspb.GroupMembershipChangedEvent{GroupId: "g"})})
		}
	}
}

func TestSubscribeRenewsToken(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, 2*time.Second)
	renewed := make(chan ngp.Session, 4)
	opts := fastOptions("cfg-test-renew", env.session)
	opts.RenewBefore = 1900 * time.Millisecond
	opts.OnSession = func(s ngp.Session) { renewed <- s }
	ch, err := env.conn.Subscribe(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	select {
	case s := <-renewed:
		if s.Token == "" || s.Token == env.session.Token {
			t.Fatalf("продление дало токен %q", s.Token)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("токен не продлён до срока")
	}
}

func TestSubscribeStopsWhenLoginRequired(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	bad := env.session
	bad.Token = "not-a-token"
	ch, err := env.conn.Subscribe(t.Context(), fastOptions("cfg-test-login", bad))
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := next(t, ch)
	if !ok || ev.Kind != ngp.KindStopped || !errors.Is(ev.Err, ngp.ErrLoginRequired) {
		t.Fatalf("событие = %+v (открыт=%v), ожидали stopped с ErrLoginRequired", ev, ok)
	}
	if _, ok := next(t, ch); ok {
		t.Error("канал не закрыт после stopped")
	}
}

func TestSubscribeClosesOnCancel(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	ch, err := env.conn.Subscribe(ctx, fastOptions("cfg-test-cancel", env.session))
	if err != nil {
		t.Fatal(err)
	}
	waitResync(t, ch)
	cancel()
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-time.After(2 * time.Second):
			t.Fatal("канал не закрыт после отмены")
		}
	}
}

func TestSubscribeRejectsEmptyID(t *testing.T) {
	env := startEventsFake(t, 20*time.Millisecond, time.Hour)
	if _, err := env.conn.Subscribe(t.Context(), ngp.SubscribeOptions{Session: env.session}); err == nil {
		t.Fatal("пустой ID принят: без него UpdateSubscription невозможен")
	}
}
