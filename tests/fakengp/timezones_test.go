package fakengp_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/tests/fakengp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
)

func zoneLeaf(id string, begin time.Time, seconds uint32) *tzpb.TZInterval {
	return &tzpb.TZInterval{Id: id, LengthSeconds: seconds, Start: &tzpb.TZStartPoint{
		Year: int32(begin.Year()), Month: int32(begin.Month()), DayOfMonth: int32(begin.Day()), DayOfWeek: -1,
		Hour: int32(begin.Hour()), Minute: int32(begin.Minute()), Second: int32(begin.Second()), Millisecond: int32(begin.Nanosecond() / int(time.Millisecond)),
	}}
}

func writeZones(t *testing.T, client tzpb.TimeZoneManagerClient, token string, req *tzpb.ChangeTimeZonesRequest) {
	t.Helper()
	resp, err := client.ChangeTimeZones(withToken(token), req)
	if err != nil || !proto.Equal(resp, &tzpb.ChangeTimeZonesResponse{}) {
		t.Fatalf("ChangeTimeZones: %v, %v", resp, err)
	}
}

func TestTimeZoneDeltas(t *testing.T) {
	e, server, security, admin := securityEnv(t, fakengp.Options{})
	client := tzpb.NewTimeZoneManagerClient(e.conn)
	role := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1"
	limited := limitedSecurityUser(t, e, security, admin, role, "zones.limited")
	events := p34Events(t, e, admin, "timezones-audit", eventspb.EEventType_ET_TimeZoneEvent, eventspb.EEventType_ET_Audit)

	begin := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	a, b, c := zoneLeaf("a", begin, 10), zoneLeaf("b", begin, 12), zoneLeaf("c", begin, 8)
	first := &tzpb.TimeZone{Id: "keep", Name: "до", Intervals: []*tzpb.TZInterval{a, b}}
	removed := &tzpb.TimeZone{Id: "replace", Intervals: []*tzpb.TZInterval{c}}
	initial := &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{first, removed}}
	if _, err := client.ChangeTimeZones(withToken(limited), initial); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("без SETTINGS_SETUP: %v", err)
	}
	writeZones(t, client, admin, initial)

	strip, err := client.ListTimeZones(withToken(limited), &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_STRIPPED})
	if err != nil || len(strip.GetItems()) != 2 || strip.GetItems()[0].GetName() != "до" || len(strip.GetItems()[0].GetIntervals()) != 0 {
		t.Fatalf("STRIPPED: %v, %v", strip, err)
	}
	full, err := client.ListTimeZones(withToken(limited), &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_FULL})
	if err != nil || len(full.GetItems()) != 2 || !proto.Equal(full.GetItems()[0], first) {
		t.Fatalf("FULL: %v, %v", full, err)
	}
	batch, err := client.BatchGetZones(withToken(limited), &tzpb.BatchGetTimeZonesRequest{ZoneIds: []string{"missing", "keep"}})
	if err != nil || len(batch.GetItems()) != 1 || !proto.Equal(batch.GetItems()[0], first) ||
		len(batch.GetNotFoundZones()) != 1 || batch.GetNotFoundZones()[0] != "missing" {
		t.Fatalf("BatchGetZones: %v, %v", batch, err)
	}

	_, err = security.SetGlobalPermissions(withToken(admin), &securitypb.SetGlobalPermissionsRequest{
		Permissions: map[string]*securitypb.GlobalPermissions{role: {FeatureAccess: []securitypb.EFeatureAccess{
			securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP,
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	a2, b2 := zoneLeaf("a", begin, 20), zoneLeaf("b", begin, 21)
	writeZones(t, client, limited, &tzpb.ChangeTimeZonesRequest{
		RemovedZones: []string{"replace"}, RemovedIntervals: []string{"a", "c"},
		ModifiedZones: []*tzpb.TimeZone{{Id: "keep", Name: "после", Intervals: []*tzpb.TZInterval{c}}}, ModifiedIntervals: []*tzpb.TZInterval{b2},
		AddedZones:     []*tzpb.TimeZone{{Id: "replace", Name: "новая"}},
		AddedIntervals: []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry{{TimezoneId: "replace", Value: a2}, {TimezoneId: "replace", Value: c}},
	})
	keep := &tzpb.TimeZone{Id: "keep", Name: "после", Intervals: []*tzpb.TZInterval{b2}}
	want := &tzpb.ListTimeZonesResponse{Items: []*tzpb.TimeZone{keep, {Id: "replace", Name: "новая", Intervals: []*tzpb.TZInterval{a2, c}}}}
	list := func() *tzpb.ListTimeZonesResponse {
		t.Helper()
		resp, err := client.ListTimeZones(withToken(admin), &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_FULL})
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	if got := list(); !proto.Equal(got, want) {
		t.Fatalf("состояние после дельты: %v, ожидалось %v", got, want)
	}

	d := zoneLeaf("d", begin, 8)
	for _, req := range []*tzpb.ChangeTimeZonesRequest{
		{RemovedZones: []string{"missing"}},
		{RemovedZones: []string{"replace"}, RemovedIntervals: []string{"missing"}},
		{RemovedIntervals: []string{"a"}, ModifiedIntervals: []*tzpb.TZInterval{a2}},
		{ModifiedZones: []*tzpb.TimeZone{{Id: "missing"}}, AddedZones: []*tzpb.TimeZone{{Id: "missing"}}},
		{ModifiedIntervals: []*tzpb.TZInterval{d}},
		{AddedIntervals: []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry{{TimezoneId: "keep", Value: c}}},
		{AddedZones: []*tzpb.TimeZone{{Id: "new", Intervals: []*tzpb.TZInterval{d}}},
			AddedIntervals: []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry{{TimezoneId: "keep", Value: d}}},
	} {
		if _, err := client.ChangeTimeZones(withToken(admin), req); status.Code(err) != codes.InvalidArgument {
			t.Fatalf("неверная дельта %v: %v", req, err)
		}
		if got := list(); !proto.Equal(got, want) {
			t.Fatalf("частично применена дельта %v: %v", req, got)
		}
	}
	server.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_TimeZoneEvent, EventName: "маркер"})
	for {
		select {
		case ev := <-events:
			if ev.GetEventType() == eventspb.EEventType_ET_Audit {
				t.Fatalf("правка зоны создала AuditEvent: %v", ev)
			}
			if ev.GetEventName() == "маркер" {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("маркер DomainNotifier не пришёл")
		}
	}
}

func p34Events(t *testing.T, e *env, token, id string, types ...eventspb.EEventType) <-chan *eventspb.Event {
	t.Helper()
	ctx, cancel := context.WithCancel(withToken(token))
	t.Cleanup(cancel)
	client := eventspb.NewDomainNotifierClient(e.conn)
	filters := &eventspb.EventFilters{}
	for _, kind := range types {
		filters.Include = append(filters.Include, &eventspb.EventFilter{EventType: kind})
	}
	stream, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: filters})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		_, err := client.UpdateSubscription(ctx, &eventspb.UpdateSubscriptionRequest{SubscriptionId: id, Filters: filters})
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("подписка %s: %v", id, err)
		}
		time.Sleep(time.Millisecond)
	}
	out := make(chan *eventspb.Event, 64)
	go func() {
		for {
			batch, err := stream.Recv()
			if err != nil {
				return
			}
			for _, event := range batch.GetItems() {
				select {
				case out <- event:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}

func zoneBoundary(t *testing.T, stream <-chan *eventspb.Event, id string, boundary tzpb.TimeZoneEvent_EBoundary) *tzpb.TimeZoneEvent {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-stream:
			var body tzpb.TimeZoneEvent
			if ev.GetBody().UnmarshalTo(&body) != nil || body.GetId() != id {
				continue
			}
			if body.GetBoundary() != boundary || body.GetNodeName() == "" || body.GetTime() == nil ||
				len(ev.GetSubjects()) != 1 || ev.GetSubjects()[0] != body.GetNodeName() || ev.GetExternal() {
				t.Fatalf("граница зоны %s: %v (%v)", id, &body, ev)
			}
			return &body
		case <-deadline:
			t.Fatalf("нет границы зоны %s %s", id, boundary)
		}
	}
}

func TestTimeZoneScheduler(t *testing.T) {
	loc := time.FixedZone("пояс теста", 3*3600) // пояс набора Europe/Moscow
	monday := time.Date(2026, 12, 14, 8, 0, 0, 0, loc)
	start := monday.Add(time.Minute)
	var clock atomic.Int64
	clock.Store(monday.UnixNano())
	e, server, _, token := securityEnv(t, fakengp.Options{Now: func() time.Time { return time.Unix(0, clock.Load()).In(loc) }})
	defer func() {
		if err := server.Load(loadOneDomain(t, nil)); err != nil {
			t.Error(err)
		}
	}()
	client := tzpb.NewTimeZoneManagerClient(e.conn)
	stream := p34Events(t, e, token, "tz-clock", eventspb.EEventType_ET_TimeZoneEvent)
	step := func(at time.Time) {
		clock.Store(at.UnixNano())
		server.TickTimezones()
	}
	tail := zoneLeaf("tail-leaf", start, 4)
	tail.PeriodSeconds = 4
	week := &tzpb.TZInterval{Id: "week-leaf", LengthSeconds: 2, Start: &tzpb.TZStartPoint{
		Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: 1, Hour: 8, Minute: 2, Second: 0, Millisecond: -1,
	}}
	writeZones(t, client, token, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{
		{Id: "abs", Intervals: []*tzpb.TZInterval{zoneLeaf("first", start, 2), zoneLeaf("second", start.Add(2*time.Second), 2)}},
		{Id: "tail", Intervals: []*tzpb.TZInterval{tail}}, {Id: "week", Intervals: []*tzpb.TZInterval{week}},
	}})
	step(start)
	if body := zoneBoundary(t, stream, "abs", tzpb.TimeZoneEvent_BEGINNING); !body.GetTime().AsTime().Equal(start) {
		t.Fatalf("время BEGINNING: %v", body)
	}
	zoneBoundary(t, stream, "tail", tzpb.TimeZoneEvent_BEGINNING)
	step(start.Add(2 * time.Second))
	step(start.Add(4 * time.Second))
	zoneBoundary(t, stream, "abs", tzpb.TimeZoneEvent_ENDING)
	step(monday.Add(2 * time.Minute))
	zoneBoundary(t, stream, "week", tzpb.TimeZoneEvent_BEGINNING)
	step(monday.Add(2*time.Minute + 2*time.Second))
	zoneBoundary(t, stream, "week", tzpb.TimeZoneEvent_ENDING)
	writeZones(t, client, token, &tzpb.ChangeTimeZonesRequest{RemovedZones: []string{"tail"}})
	zoneBoundary(t, stream, "tail", tzpb.TimeZoneEvent_ENDING)
}

func TestTimeZoneSystemClockAndReset(t *testing.T) {
	server := fakengp.New(fakengp.Options{Password: testPassword})
	if err := server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	dial, stop := fakengp.ServeBufconn(server)
	t.Cleanup(stop)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(dial), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	e := &env{conn: conn, auth: authpb.NewAuthenticationServiceClient(conn)}
	token := e.login(t).GetTokenValue()
	client := tzpb.NewTimeZoneManagerClient(conn)
	stream := p34Events(t, e, token, "tz-real-clock", eventspb.EEventType_ET_TimeZoneEvent)
	location := time.FixedZone("пояс набора Europe/Moscow", 3*3600)
	begin := time.Now().In(location).Add(300 * time.Millisecond)
	writeZones(t, client, token, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{{
		Id: "real", Intervals: []*tzpb.TZInterval{zoneLeaf("real-leaf", begin, 1)},
	}}})
	zoneBoundary(t, stream, "real", tzpb.TimeZoneEvent_BEGINNING)
	zoneBoundary(t, stream, "real", tzpb.TimeZoneEvent_ENDING)
	server.DropNextTimezoneUpdate()
	if rec := postControl(t, server.ControlHandler(), `{"fixture":"one-domain"}`); rec.Code != http.StatusOK {
		t.Fatalf("сброс зон: %d %s", rec.Code, rec.Body)
	}
	if res, err := client.ListTimeZones(withToken(token), &tzpb.ListTimeZonesRequest{}); err != nil || len(res.GetItems()) != 0 {
		t.Fatalf("зоны после сброса: %v, %v", res, err)
	}
	stream = p34Events(t, e, token, "tz-after-reset", eventspb.EEventType_ET_TimeZoneEvent)
	tail := zoneLeaf("real-tail", time.Now().In(location).Add(-time.Second), 1)
	tail.PeriodSeconds = 1
	writeZones(t, client, token, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{{Id: "real", Intervals: []*tzpb.TZInterval{tail}}}})
	zoneBoundary(t, stream, "real", tzpb.TimeZoneEvent_BEGINNING)
	writeZones(t, client, token, &tzpb.ChangeTimeZonesRequest{RemovedZones: []string{"real"}})
	zoneBoundary(t, stream, "real", tzpb.TimeZoneEvent_ENDING)
}

func TestTimeZoneLimit(t *testing.T) {
	e, _, _, token := securityEnv(t, fakengp.Options{TimezoneOperationLimit: 1})
	c := tzpb.NewTimeZoneManagerClient(e.conn)
	_, err := c.ChangeTimeZones(withToken(token), &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{{Id: "a"}, {Id: "b"}}})
	if status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("лимит операций: %v", err)
	}
}

func p34Macro(id, gate string, cond *logicpb.MacroCondition) *logicpb.MacroConfig {
	m := testMacro(id, "p34-"+id)
	m.Mode.Type = &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: gate}}
	m.Conditions[1] = cond
	m.Rules[1] = &logicpb.MacroRule{Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{
		Action: &logicpb.Action{Type: &logicpb.Action_WriteArchive{WriteArchive: &logicpb.WriteArchiveAction{}}}}}}
	return m
}

func p34Arm(t *testing.T, s *fakengp.Server, camera string) {
	t.Helper()
	body, err := anypb.New(&eventspb.CameraArmStateEvent{Camera: &eventspb.ComponentRef{AccessPoint: camera}, State: eventspb.CameraArmStateEvent_CS_Arm})
	if err != nil {
		t.Fatal(err)
	}
	s.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_CameraArmStateEvent, Body: body})
}

func p34Starts(t *testing.T, server *fakengp.Server, stream <-chan *eventspb.Event) map[string]*eventspb.Event {
	t.Helper()
	server.PublishEvent(&eventspb.Event{EventType: eventspb.EEventType_ET_MacroEvent, EventName: "маркер"})
	got := map[string]*eventspb.Event{}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-stream:
			if ev.GetEventName() == "маркер" {
				return got
			}
			var body eventspb.MacroEvent
			if ev.GetBody().UnmarshalTo(&body) == nil && body.GetPhase() == eventspb.MacroEvent_AEP_STARTED {
				id := body.GetMacro().GetGuid()
				if got[id] != nil || body.GetGuid() == "" || body.GetNodeInfo().GetName() == "" ||
					len(ev.GetSubjects()) == 0 || ev.GetSubjects()[0] != body.GetNodeInfo().GetName() {
					t.Fatalf("повтор или неверное событие макроса: %v", ev)
				}
				got[id] = ev
			}
		case <-deadline:
			t.Fatal("маркер после запуска макросов не пришёл")
		}
	}
}

// Фазы p34.go проходят по настоящим gRPC-потокам подделки.
// Событие охраны подаётся в DomainNotifier, чтобы проверка не зависела от камер стенда.
func TestP34TimeZoneProbeProtocol(t *testing.T) {
	loc := time.FixedZone("пояс теста", 3*3600)
	begin := time.Date(2026, 12, 14, 8, 0, 0, 0, loc)
	var clock atomic.Int64
	clock.Store(begin.Add(-time.Second).UnixNano())
	opts := fakengp.Options{Now: func() time.Time { return time.Unix(0, clock.Load()).In(loc) }}
	e1, primary, logic1, _, token1 := newMacrosEnv(t, opts)
	e2, secondary, logic2, _, token2 := newMacrosEnv(t, opts)
	h1, h2 := httptest.NewServer(primary.ControlHandler()), httptest.NewServer(secondary.ControlHandler())
	t.Cleanup(h1.Close)
	t.Cleanup(h2.Close)
	postReplicaConfig(t, h1.URL, fmt.Sprintf(`{"peer":%q,"primary":true}`, h2.URL))
	postReplicaConfig(t, h2.URL, fmt.Sprintf(`{"peer":%q}`, h1.URL))
	if rec := postControlPath(t, secondary.ControlHandler(), "/control/current-node", `{"node":"20000004-0000-4000-8000-000000000000"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("второй узел: %d %s", rec.Code, rec.Body)
	}
	tz1, tz2 := tzpb.NewTimeZoneManagerClient(e1.conn), tzpb.NewTimeZoneManagerClient(e2.conn)
	stream1 := p34Events(t, e1, token1, "p34-macro-node1", eventspb.EEventType_ET_MacroEvent)
	stream2 := p34Events(t, e2, token2, "p34-macro-node2", eventspb.EEventType_ET_MacroEvent)
	zones1 := p34Events(t, e1, token1, "p34-zone-node1", eventspb.EEventType_ET_TimeZoneEvent)
	zones2 := p34Events(t, e2, token2, "p34-zone-node2", eventspb.EEventType_ET_TimeZoneEvent)
	arm := &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Arm{Arm: &logicpb.ArmStateCondition{Zone: "cam", State: eventspb.CameraArmStateEvent_CS_Arm}}}
	condition := func(boundary logicpb.TimeZoneMacroCondition_ETimezonesBoundary) *logicpb.MacroCondition {
		return &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Timezone{
			Timezone: &logicpb.TimeZoneMacroCondition{TimezoneId: "gate", BoundaryCase: boundary},
		}}
	}
	const (
		startID        = "10000000-0000-4000-8000-000000000004"
		blockedStartID = "10000000-0000-4000-8000-000000000005"
		endID          = "10000000-0000-4000-8000-000000000006"
		blockedEndID   = "10000000-0000-4000-8000-000000000007"
	)
	beginning := condition(logicpb.TimeZoneMacroCondition_TB_BEGINING)
	ending := condition(logicpb.TimeZoneMacroCondition_TB_ENDING)
	endingCommon := p34Macro(endID, "", ending)
	endingCommon.Mode.Type = &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}
	endingCommon.Rules[1].GetAction().Action = &logicpb.Action{Type: &logicpb.Action_ArmState{
		ArmState: &logicpb.ArmStateAction{Zone: "cam-node2", NewState: true},
	}}
	waitZone := func(name string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			res, err := tz2.BatchGetZones(withToken(token2), &tzpb.BatchGetTimeZonesRequest{ZoneIds: []string{"gate"}})
			if err == nil && len(res.GetItems()) == 1 && res.GetItems()[0].GetName() == name {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("реплика зоны %q: %v, %v", name, res, err)
			}
			time.Sleep(time.Millisecond)
		}
	}

	if _, err := tz1.GetTimeZone(withToken(token1), &tzpb.GetTimeZoneRequest{}); err != nil {
		t.Fatal(err)
	}
	for _, m := range []*logicpb.MacroConfig{
		p34Macro(macroID1, "gate", arm), p34Macro(macroID2, "", arm), p34Macro(macroID3, "missing", arm),
		p34Macro(startID, "gate", beginning), p34Macro(blockedStartID, "missing", beginning),
		endingCommon, p34Macro(blockedEndID, "gate", ending),
	} {
		addTestMacro(t, logic1, token1, m)
	}
	writeZones(t, tz1, token1, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{
		{Id: "gate", Name: "before", Intervals: []*tzpb.TZInterval{zoneLeaf("gate-leaf", begin, 60)}}, {Id: "pulse"},
	}})
	waitZone("before")
	p34Arm(t, primary, "cam")
	if got := p34Starts(t, primary, stream1); len(got) != 1 || got[macroID2] == nil {
		t.Fatalf("закрытая, отсутствующая и пустая зоны: %v", got)
	}
	for _, id := range []string{macroID1, macroID3} {
		if _, err := logic1.LaunchMacro(withToken(token1), &logicpb.LaunchMacroRequest{MacroId: id}); err != nil {
			t.Fatalf("ручной запуск при закрытом затворе: %v", err)
		}
	}
	if got := p34Starts(t, primary, stream1); len(got) != 2 || got[macroID1] == nil || got[macroID3] == nil {
		t.Fatalf("события ручного запуска: %v", got)
	}
	_ = p34Starts(t, secondary, stream2)
	clock.Store(begin.UnixNano())
	primary.TickTimezones()
	secondary.TickTimezones()
	z1 := zoneBoundary(t, zones1, "gate", tzpb.TimeZoneEvent_BEGINNING)
	z2 := zoneBoundary(t, zones2, "gate", tzpb.TimeZoneEvent_BEGINNING)
	if z1.GetNodeName() == z2.GetNodeName() {
		t.Fatalf("две границы одного узла: %v и %v", z1, z2)
	}
	got1, got2 := p34Starts(t, primary, stream1), p34Starts(t, secondary, stream2)
	a, b := got1[startID], got2[startID]
	if len(got1) != 1 || len(got2) != 1 || a == nil || b == nil || a.GetExternal() || !b.GetExternal() ||
		!proto.Equal(a.GetBody(), b.GetBody()) {
		t.Fatalf("запуск на лидере и внешнее событие: %v, %v", got1, got2)
	}
	var started eventspb.MacroEvent
	if err := a.GetBody().UnmarshalTo(&started); err != nil || started.GetInitiatorType() != eventspb.MacroEvent_MIT_TIMEZONE_EVENT ||
		started.GetActionType() != eventspb.MacroEvent_RAT_WRITE_ARCHIVE {
		t.Fatalf("формат запуска по расписанию: %v, %v", &started, err)
	}
	p34Arm(t, secondary, "cam")
	if got := p34Starts(t, secondary, stream2); len(got) != 2 || got[macroID1] == nil || got[macroID2] == nil {
		t.Fatalf("открытый затвор второго узла: %v", got)
	}
	_ = p34Starts(t, primary, stream1)

	if rec := postControlPath(t, secondary.ControlHandler(), "/control/timezones/drop-next", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("drop-next: %d %s", rec.Code, rec.Body)
	}
	writeZones(t, tz2, token2, &tzpb.ChangeTimeZonesRequest{
		RemovedIntervals: []string{"gate-leaf"}, ModifiedZones: []*tzpb.TimeZone{{Id: "gate", Name: "after"}},
		AddedIntervals: []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry{{TimezoneId: "gate", Value: zoneLeaf("gate-leaf", begin.Add(time.Hour), 60)}},
	})
	waitZone("after")
	zoneBoundary(t, zones1, "gate", tzpb.TimeZoneEvent_ENDING)
	got1, got2 = p34Starts(t, primary, stream1), p34Starts(t, secondary, stream2)
	a, b = got1[endID], got2[endID]
	if len(got1) != 1 || len(got2) != 1 || a == nil || b == nil || a.GetExternal() || !b.GetExternal() ||
		!proto.Equal(a.GetBody(), b.GetBody()) {
		t.Fatalf("ENDING и закрытый затвор на границе: %v, %v", got1, got2)
	}
	var ended eventspb.MacroEvent
	if err := a.GetBody().UnmarshalTo(&ended); err != nil || ended.GetInitiatorType() != eventspb.MacroEvent_MIT_TIMEZONE_EVENT ||
		ended.GetActionType() != eventspb.MacroEvent_RAT_ARM_STATE || ended.GetCamera().GetAccessPoint() != "cam-node2" {
		t.Fatalf("формат действия на камере второго узла: %v, %v", &ended, err)
	}
	secondary.TickTimezones()
	p34Arm(t, secondary, "cam")
	if got := p34Starts(t, secondary, stream2); got[macroID1] == nil {
		t.Fatalf("второй узел потерял старую активность после пропуска доставки: %v", got)
	}
	writeZones(t, tz1, token1, &tzpb.ChangeTimeZonesRequest{ModifiedZones: []*tzpb.TimeZone{{Id: "pulse", Name: "импульс"}}})
	zoneBoundary(t, zones2, "gate", tzpb.TimeZoneEvent_ENDING)
	p34Arm(t, secondary, "cam")
	if got := p34Starts(t, secondary, stream2); len(got) != 1 || got[macroID2] == nil {
		t.Fatalf("импульс не закрыл затвор: %v", got)
	}

	writeZones(t, tz1, token1, &tzpb.ChangeTimeZonesRequest{RemovedZones: []string{"gate", "pulse"}})
	if _, err := logic2.ChangeMacros(withToken(token2), &logicpb.ChangeMacrosRequest{
		RemovedMacros: []string{macroID1, macroID2, macroID3, startID, blockedStartID, endID, blockedEndID},
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := tz1.ListTimeZones(withToken(token1), &tzpb.ListTimeZonesRequest{}); err != nil || len(got.GetItems()) != 0 {
		t.Fatalf("очистка зон: %v, %v", got, err)
	}
}
