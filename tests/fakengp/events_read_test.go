package fakengp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

const (
	probeJournalTime  = "20060102T150405.000"
	journalNode1      = "20000001-0000-4000-8000-000000000000"
	journalNode2      = "20000006-0000-4000-8000-000000000000"
	journalCameraAP   = "30000013-0000-4000-8000-000000000000"
	journalDetectorAP = "30000016-0000-4000-8000-000000000000/EventSupplier"
)

var journalTestBase = time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

type journalTestClient struct {
	eventspb.EventHistoryServiceClient
	ctx     context.Context
	control http.Handler
}

func journalTestEnv(t *testing.T, nodes ...string) journalTestClient {
	t.Helper()
	e, s := newEnvWithOptions(t, fakengp.Options{Users: []fakengp.User{testUser}, Password: testPassword, Nodes: nodes})
	return journalTestClient{eventspb.NewEventHistoryServiceClient(e.conn), withToken(e.login(t).GetTokenValue()), s.ControlHandler()}
}

func journalRead(t *testing.T, c journalTestClient, req *eventspb.ReadEventsRequest, want codes.Code) []*eventspb.ReadEventsResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	st, err := c.ReadEvents(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	var packets []*eventspb.ReadEventsResponse
	for {
		resp, err := st.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) && want == codes.OK || !errors.Is(err, io.EOF) && status.Code(err) == want {
				return packets
			}
			t.Fatalf("конец потока = %v, ожидается %v", err, want)
		}
		packets = append(packets, resp)
	}
}

func journalRange(begin, end time.Time) *primitive.TimeRange {
	return &primitive.TimeRange{BeginTime: begin.UTC().Format(probeJournalTime), EndTime: end.UTC().Format(probeJournalTime)}
}

func journalControl(t *testing.T, c journalTestClient, path, body string, want int) {
	t.Helper()
	if resp := postControlPath(t, c.control, "/control/"+path, body); resp.Code != want {
		t.Fatalf("%s: HTTP %d, ожидали %d: %s", path, resp.Code, want, resp.Body)
	}
}

func journalInsert(t *testing.T, c journalTestClient, node string, at time.Time, typ eventspb.EEventType, body proto.Message, subjects ...string) {
	t.Helper()
	packed, err := anypb.New(body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&eventspb.Event{EventType: typ, Body: packed, Subjects: subjects})
	if err != nil {
		t.Fatal(err)
	}
	journalControl(t, c, "journal/insert", fmt.Sprintf(`{"node":%q,"at":%q,"event":%s}`, node, at.UTC().Format(time.RFC3339Nano), raw), http.StatusNoContent)
}

func journalItems(packets []*eventspb.ReadEventsResponse) []*eventspb.Event {
	var items []*eventspb.Event
	for _, packet := range packets {
		items = append(items, packet.GetItems()...)
	}
	return items
}

func journalAudit(t *testing.T, item *eventspb.Event) *eventspb.AuditEvent {
	t.Helper()
	body := new(eventspb.AuditEvent)
	if err := item.GetBody().UnmarshalTo(body); err != nil {
		t.Fatal(err)
	}
	return body
}

// Запросы фазы read, tests/stand/probe/p4.go:268-337. Два ряда по узлам разной длины.
func TestJournalReadProbe(t *testing.T) {
	c := journalTestEnv(t, "Node1", "Node2")
	const ap1 = "hosts/Node1/DeviceIpint.1"
	const ap2 = "hosts/Node2/DeviceIpint.1"
	sizes := map[string]int{"Node1": 3001, "Node2": 1381}
	for _, node := range []string{"Node1", "Node2"} {
		for i := range sizes[node] {
			at := journalTestBase.Add(time.Duration(i) * time.Millisecond)
			journalInsert(t, c, node, at, eventspb.EEventType_ET_Audit,
				&eventspb.AuditEvent{Guid: fmt.Sprintf("%s/%d", node, i), NodeInfo: &eventspb.NodeRef{Name: node}}, "hosts/"+node+"/DeviceIpint.1")
		}
	}
	wide := journalRange(journalTestBase, journalTestBase.Add(time.Hour))
	for _, tc := range []struct {
		name          string
		desc          bool
		limit, offset uint64
		wantSizes     []int
	}{
		{"asc", false, 0, 0, []int{1000, 1000, 1000, 381, 1000, 1}},
		{"desc", true, 0, 0, []int{1000, 1000, 1000, 381, 1000, 1}},
		{"limit-1", true, 1, 0, []int{1, 1, 0, 0}},
		{"limit-5", true, 5, 0, []int{5, 5, 0, 0}},
		{"limit-999", true, 999, 0, []int{999, 999, 0, 0}},
		{"limit-1000", true, 1000, 0, []int{1000, 1000, 0, 0}},
		{"limit-1001", true, 1001, 0, []int{1000, 1000, 1, 1}},
		{"limit-2500", true, 2500, 0, []int{1000, 1000, 1000, 381, 500}},
		{"offset-1000", true, 1000, 1000, []int{1000, 381, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := journalRead(t, c, &eventspb.ReadEventsRequest{Range: wide, Descending: tc.desc, Limit: tc.limit, Offset: tc.offset}, codes.OK)
			var packetSizes []int
			offsets := map[string]uint64{"Node1": tc.offset, "Node2": tc.offset}
			for i, packet := range got {
				items := packet.GetItems()
				packetSizes = append(packetSizes, len(items))
				if len(items) == 0 {
					if packet.GetNextOffset() != nil || len(packet.GetUnreachableSubjects()) != 0 {
						t.Fatalf("пустая порция %d: %v", i, packet)
					}
					continue
				}
				node := journalAudit(t, items[0]).GetNodeInfo().GetName()
				for _, item := range items {
					index := int(offsets[node])
					if tc.desc {
						index = sizes[node] - 1 - index
					}
					want := fmt.Sprintf("%s/%d", node, index)
					if guid := journalAudit(t, item).GetGuid(); guid != want {
						t.Fatalf("GUID порции %d = %s, хотели %s", i, guid, want)
					}
					offsets[node]++
				}
				if next := packet.GetNextOffset(); next == nil || next.GetValue() != offsets[node] || len(packet.GetUnreachableSubjects()) != 0 {
					t.Fatalf("смещение порции %d: %v, ожидается %d", i, next, offsets[node])
				}
				if i < 4 && ((i%2 == 0) != (node == "Node1")) {
					t.Fatalf("порция %d от узла %s", i, node)
				}
			}
			if !slices.Equal(packetSizes, tc.wantSizes) {
				t.Fatalf("размеры порций %v, ожидается %v", packetSizes, tc.wantSizes)
			}
		})
	}
	for _, tc := range []struct {
		name          string
		req           *eventspb.ReadEventsRequest
		packets, rows int
	}{
		{"пустой интервал", &eventspb.ReadEventsRequest{Range: journalRange(journalTestBase.Add(time.Hour), journalTestBase.Add(2*time.Hour))}, 2, 0},
		{"без end_time", &eventspb.ReadEventsRequest{Range: &primitive.TimeRange{BeginTime: wide.BeginTime}}, 2, 0},
		{"именованный узел", &eventspb.ReadEventsRequest{Range: wide, NodeDescriptions: []*eventspb.NodeDescription{{NodeName: "Node2"}}}, 2, 1381},
		{"именованный недоступный узел", &eventspb.ReadEventsRequest{Range: wide, NodeDescriptions: []*eventspb.NodeDescription{{NodeName: "Node3"}}}, 1, 0},
		{"AP", &eventspb.ReadEventsRequest{Range: wide, Filters: journalFilters(&eventspb.SearchFilter{Subjects: []string{ap2}})}, 2, 1381},
		{"AP двух узлов", &eventspb.ReadEventsRequest{Range: wide, Filters: journalFilters(&eventspb.SearchFilter{Subjects: []string{ap1}}, &eventspb.SearchFilter{Subjects: []string{ap2}})}, 6, 4382},
		{"граница", &eventspb.ReadEventsRequest{Range: journalRange(journalTestBase.Add(3*time.Second), journalTestBase.Add(3001*time.Millisecond))}, 2, 1},
		{"перед границей", &eventspb.ReadEventsRequest{Range: journalRange(journalTestBase.Add(2999*time.Millisecond), journalTestBase.Add(3*time.Second))}, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := journalRead(t, c, tc.req, codes.OK)
			if len(got) != tc.packets || len(journalItems(got)) != tc.rows {
				t.Fatalf("порций %d, записей %d, ожидается %d/%d", len(got), len(journalItems(got)), tc.packets, tc.rows)
			}
		})
	}
	// Последняя запись Node1 имеет ровно эту метку. Окно в микросекунду
	// включает её на нижней границе и исключает на верхней.
	at := journalTestBase.Add(3 * time.Second)
	req := &eventspb.ReadEventsRequest{Range: &primitive.TimeRange{
		BeginTime: at.Format("20060102T150405.000000"),
		EndTime:   at.Add(time.Microsecond).Format("20060102T150405.000000"),
	}}
	if got := journalItems(journalRead(t, c, req, codes.OK)); len(got) != 1 || journalAudit(t, got[0]).GetGuid() != "Node1/3000" {
		t.Fatalf("микросекундное окно вернуло %d записей", len(got))
	}

	journalControl(t, c, "journal/node-failure", `{"node":"Node1","after":1}`, http.StatusNoContent)
	got := journalRead(t, c, &eventspb.ReadEventsRequest{Range: wide}, codes.OK)
	if len(got) != 4 || !proto.Equal(got[2], &eventspb.ReadEventsResponse{}) || len(got[3].GetItems()) != 381 ||
		journalAudit(t, got[3].GetItems()[0]).GetNodeInfo().GetName() != "Node2" {
		t.Fatalf("порции здорового узла после сбоя: %d пакетов", len(got))
	}
}

func journalFilters(filters ...*eventspb.SearchFilter) *eventspb.SearchFilterArray {
	return &eventspb.SearchFilterArray{Filters: filters}
}

func TestJournalReadFiltersAndFailures(t *testing.T) {
	c := journalTestEnv(t)
	journalControl(t, c, "reset", `{"fixture":"one-domain"}`, http.StatusOK)
	rng := journalRange(journalTestBase, journalTestBase.Add(time.Hour))
	auditType := eventspb.EEventType_ET_Audit
	detectorType := eventspb.EEventType_ET_DetectorEvent
	for _, node := range []string{journalNode1, journalNode2} {
		for i := range 3 {
			journalInsert(t, c, node, journalTestBase.Add(time.Duration(i)*time.Second), auditType,
				&eventspb.AuditEvent{Guid: fmt.Sprintf("%s/%d", node, i)}, "hosts/"+node)
		}
	}
	journalInsert(t, c, journalNode1, journalTestBase, detectorType, &eventspb.DetectorEvent{Guid: "motion", OriginExt: &eventspb.ComponentRef{AccessPoint: journalCameraAP}}, journalCameraAP, journalDetectorAP)
	for _, tc := range []struct {
		name    string
		filters []*eventspb.SearchFilter
		n       int
	}{
		{"тип", []*eventspb.SearchFilter{{Type: auditType}}, 6},
		{"тип и обе AP", []*eventspb.SearchFilter{{Type: detectorType, Subjects: []string{journalCameraAP, journalDetectorAP}}}, 1},
		{"другая AP", []*eventspb.SearchFilter{{Type: detectorType, Subjects: []string{journalCameraAP, "hosts/" + journalNode1 + "/other"}}}, 0},
		{"отбросили фильтр без AP", []*eventspb.SearchFilter{{Type: auditType}, {Type: detectorType, Subjects: []string{journalCameraAP}}}, 1},
		{"явный узел сохраняет фильтр без AP", []*eventspb.SearchFilter{{Type: auditType}, {Type: detectorType, Subjects: []string{journalCameraAP}}}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := &eventspb.ReadEventsRequest{Range: rng, Filters: journalFilters(tc.filters...)}
			if tc.n == 4 {
				req.NodeDescriptions = []*eventspb.NodeDescription{{NodeName: journalNode2}}
			}
			if got := len(journalItems(journalRead(t, c, req, codes.OK))); got != tc.n {
				t.Fatalf("записей %d, ожидается %d", got, tc.n)
			}
		})
	}

	ap := "hosts/" + journalNode2
	ap2 := ap + "/DeviceIpint.1"
	target := &eventspb.ReadEventsRequest{Range: rng, Filters: journalFilters(&eventspb.SearchFilter{Subjects: []string{ap}}, &eventspb.SearchFilter{Subjects: []string{ap2}})}
	journalControl(t, c, "node-offline", fmt.Sprintf(`{"node":%q,"offline":true}`, journalNode2), http.StatusNoContent)
	broad := &eventspb.ReadEventsRequest{Range: rng}
	before := len(journalRead(t, c, broad, codes.OK))
	got := journalRead(t, c, target, codes.OK)
	if len(got) != 1 || len(got[0].GetItems()) != 0 || got[0].GetNextOffset() != nil || !slices.Equal(got[0].GetUnreachableSubjects(), []string{ap, ap2}) {
		t.Fatalf("отказ по AP: %v", got)
	}
	quiet := journalRead(t, c, broad, codes.OK)
	if len(journalItems(quiet)) != 4 {
		t.Fatal("записи выключенного узла остались в доменном чтении")
	}
	for _, packet := range quiet {
		if len(packet.GetUnreachableSubjects()) != 0 {
			t.Fatal("чтение без AP сообщило об отказе узла")
		}
	}
	journalControl(t, c, "node-offline", fmt.Sprintf(`{"node":%q,"offline":false}`, journalNode2), http.StatusNoContent)
	if after := journalRead(t, c, broad, codes.OK); len(after) != before+1 || len(journalItems(after)) != 7 {
		t.Fatalf("возврат узла: %d порций, %d строк", len(after), len(journalItems(after)))
	}

	target.Limit = 1
	journalControl(t, c, "journal/node-failure", fmt.Sprintf(`{"node":%q,"after":1}`, journalNode2), http.StatusNoContent)
	got = journalRead(t, c, target, codes.OK)
	if len(got) != 2 || len(got[0].GetItems()) != 1 || len(got[1].GetItems()) != 0 || got[1].GetNextOffset() != nil || !slices.Equal(got[1].GetUnreachableSubjects(), []string{ap, ap2}) {
		t.Fatalf("отказ после порции: %v", got)
	}
	broad.Limit = 1
	got = journalRead(t, c, broad, codes.OK)
	if len(journalItems(got)) != 2 || len(got) < 4 || !proto.Equal(got[len(got)-1], &eventspb.ReadEventsResponse{}) {
		t.Fatalf("отказ в доменном потоке без AP: %v", got)
	}
	journalControl(t, c, "journal/stream-failure", `{"after":1}`, http.StatusNoContent)
	if got = journalRead(t, c, target, codes.Unavailable); len(got) != 1 || len(got[0].GetItems()) != 1 {
		t.Fatalf("пакеты до обрыва: %v", got)
	}
	journalControl(t, c, "node-offline", fmt.Sprintf(`{"node":%q,"offline":true}`, journalNode2), http.StatusNoContent)
	journalControl(t, c, "reset", `{"fixture":"one-domain"}`, http.StatusOK)
	got = journalRead(t, c, target, codes.OK)
	if len(got) != 1 || !proto.Equal(got[0], &eventspb.ReadEventsResponse{}) {
		t.Fatalf("сбой остался после сброса: %v", got)
	}
}

func TestJournalFixtureAndLateInsert(t *testing.T) {
	c := journalTestEnv(t)
	journalControl(t, c, "reset", `{"fixture":"one-domain"}`, http.StatusOK)
	read := func() []*eventspb.Event {
		return journalItems(journalRead(t, c, &eventspb.ReadEventsRequest{Range: journalRange(journalTestBase, time.Now().Add(time.Hour)), Descending: true}, codes.OK))
	}
	var source struct {
		Journal []struct{ ID, Text, Source string }
	}
	if err := json.Unmarshal(data.OneDomain, &source); err != nil {
		t.Fatal(err)
	}
	// Исходные 18 записей — по номеру; записи детекторов (source: det) — по deviceId.
	wantTypes := map[string]eventspb.EEventType{
		"c0000004": eventspb.EEventType_ET_Audit,
		"c0000005": eventspb.EEventType_ET_DetectorEvent,
		"c0000006": eventspb.EEventType_ET_TimeSyncEvent,
		"c0000007": eventspb.EEventType_ET_Audit,
		"c0000008": eventspb.EEventType_ET_IpDeviceStateChangedEvent,
		"c0000009": eventspb.EEventType_ET_ExportEvent,
		"c0000010": eventspb.EEventType_ET_Audit,
		"c0000011": eventspb.EEventType_ET_DetectorEvent,
		"c0000012": eventspb.EEventType_ET_IpDeviceStateChangedEvent,
		"c0000014": eventspb.EEventType_ET_IpDeviceStateChangedEvent,
		"c0000015": eventspb.EEventType_ET_StorageVolumeHealth,
		"c0000016": eventspb.EEventType_ET_Audit,
		"c0000017": eventspb.EEventType_ET_DetectorEvent,
		"c0000018": eventspb.EEventType_ET_Audit,
		"c0000019": eventspb.EEventType_ET_Audit,
		"c0000020": eventspb.EEventType_ET_ACFAEvent,
		"c0000022": eventspb.EEventType_ET_Audit,
		"c0000024": eventspb.EEventType_ET_StorageVolumeHealth,
	}
	got := read()
	size := len(source.Journal)
	if len(got) != size || size < len(wantTypes) {
		t.Fatalf("история %d, исходный набор %d, известных записей %d", len(got), size, len(wantTypes))
	}
	for _, row := range source.Journal {
		number, _, _ := strings.Cut(row.ID, "-")
		want, known := wantTypes[number]
		if row.Source == "det" {
			want, known = eventspb.EEventType_ET_DetectorEvent, true
		}
		if !known {
			t.Fatalf("%s: для новой записи набора не задан тип события", row.ID)
		}
		var item *eventspb.Event
		for _, ev := range got {
			if historyTestGUID(t, ev) == row.ID {
				item = ev
				break
			}
		}
		if item == nil || item.GetEventType() != want || item.GetLocalization().GetText() != row.Text {
			t.Fatalf("%s: неверное тело или текст: %v", row.ID, item)
		}
	}
	twice := source.Journal[4].ID
	journalControl(t, c, "journal/duplicate", fmt.Sprintf(`{"guid":%q}`, twice), http.StatusNoContent)
	late := journalTestBase.Add(time.Hour)
	journalInsert(t, c, journalNode2, late, eventspb.EEventType_ET_Audit, &eventspb.AuditEvent{Guid: "late"}, "hosts/"+journalNode2)
	var copies []*eventspb.Event
	got = read()
	for _, item := range got {
		if historyTestGUID(t, item) == twice {
			copies = append(copies, item)
		}
	}
	if len(got) != size+2 || len(copies) != 2 || !proto.Equal(copies[0], copies[1]) {
		t.Fatalf("после поздней вставки и повтора: %d записей, %d копий", len(got), len(copies))
	}
	if body := journalAudit(t, got[len(got)-1]); body.GetGuid() != "late" || body.GetTimestamp() != late.Format("20060102T150405.000000") {
		t.Fatalf("поздняя запись: %v", body)
	}
	journalControl(t, c, "reset", `{"fixture":"one-domain"}`, http.StatusOK)
	if got := read(); len(got) != size {
		t.Fatalf("после сброса %d записей", len(got))
	}
}

func historyTestGUID(t *testing.T, ev *eventspb.Event) string {
	t.Helper()
	if ev.GetEventType() == eventspb.EEventType_ET_TimeSyncEvent {
		if !strings.HasSuffix(ev.GetBody().GetTypeUrl(), "/axxonsoft.bl.events.TimeSyncEvent") {
			t.Fatalf("тип Any синхронизации: %s", ev.GetBody().GetTypeUrl())
		}
		for raw := ev.GetBody().GetValue(); len(raw) > 0; {
			n, typ, size := protowire.ConsumeField(raw)
			if size < 0 {
				t.Fatal("TimeSyncEvent не декодируется")
			}
			if n == 1 && typ == protowire.BytesType {
				_, _, tagSize := protowire.ConsumeTag(raw)
				id, consumed := protowire.ConsumeString(raw[tagSize:size])
				if consumed < 0 {
					t.Fatal("значение GUID TimeSyncEvent не декодируется")
				}
				return id
			}
			raw = raw[size:]
		}
		t.Fatal("GUID TimeSyncEvent отсутствует")
	}
	body, err := ev.GetBody().UnmarshalNew()
	if err != nil {
		t.Fatal(err)
	}
	msg := body.ProtoReflect()
	return msg.Get(msg.Descriptor().Fields().ByName("guid")).String()
}

func TestJournalReadCameraACL(t *testing.T) {
	e, s := newEnvServer(t)
	if err := s.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	admin := e.login(t).GetTokenValue()
	sec := securitypb.NewSecurityServiceClient(e.conn)
	role := "12000000-0000-4000-8000-000000000011"
	token := limitedSecurityUser(t, e, sec, admin, role, "journal-reader")
	c := journalTestClient{eventspb.NewEventHistoryServiceClient(e.conn), withToken(token), s.ControlHandler()}
	cam := &eventspb.ComponentRef{AccessPoint: journalCameraAP}
	for _, item := range []struct {
		typ  eventspb.EEventType
		body proto.Message
	}{
		{eventspb.EEventType_ET_DetectorEvent, &eventspb.DetectorEvent{Guid: "det", OriginExt: cam}},
		{eventspb.EEventType_ET_Alert, &eventspb.Alert{Guid: "alert", Camera: cam}},
		{eventspb.EEventType_ET_Bookmark, &eventspb.Bookmark{Guid: "mark", Camera: cam}},
		{eventspb.EEventType_ET_MacroEvent, &eventspb.MacroEvent{Guid: "macro", Camera: cam}},
		{eventspb.EEventType_ET_MacroEvent, &eventspb.MacroEvent{Guid: "macro-no-camera"}},
		{eventspb.EEventType_ET_Audit, &eventspb.AuditEvent{Guid: "audit", Components: []*eventspb.ComponentRef{cam}}},
		{eventspb.EEventType_ET_IpDeviceStateChangedEvent, &eventspb.IpDeviceStateChangedEvent{Guid: "status", ObjectIdExt: cam}},
	} {
		journalInsert(t, c, journalNode1, journalTestBase, item.typ, item.body, journalCameraAP)
	}
	req := &eventspb.ReadEventsRequest{Range: journalRange(journalTestBase, journalTestBase.Add(time.Second)), Filters: journalFilters(&eventspb.SearchFilter{Subjects: []string{journalCameraAP}})}
	got := journalRead(t, c, req, codes.OK)
	var ids []string
	for _, item := range journalItems(got) {
		ids = append(ids, historyTestGUID(t, item))
	}
	if !reflect.DeepEqual(ids, []string{"macro-no-camera", "audit", "status"}) || len(got) != 1 || got[0].GetNextOffset().GetValue() != 7 {
		t.Fatalf("видимые GUID %v, порции %v", ids, got)
	}
	c.ctx = withToken(admin)
	if got := len(journalItems(journalRead(t, c, req, codes.OK))); got != 7 {
		t.Fatalf("администратор получил %d из 7 записей", got)
	}
}

func TestInjectNgpJournalExportEvent(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 12, 15, 5, 0, 123456000, time.UTC).UnixNano())
	e, s := newEnvWithOptions(t, fakengp.Options{
		Users: []fakengp.User{testUser}, Password: testPassword,
		Now: func() time.Time { return time.Unix(0, clock.Load()).In(time.FixedZone("test", 5*3600)) },
	})
	c := journalTestClient{eventspb.NewEventHistoryServiceClient(e.conn), withToken(e.login(t).GetTokenValue()), s.ControlHandler()}
	journalControl(t, c, "journal/audit-delay", `{"delayMs":500}`, http.StatusNoContent)
	inject := auditpb.NewAuditEventInjectorClient(e.conn)
	req := &auditpb.InjectNgpJournalExportEventRequest{Start: "2026-12-12T00:00:00+05:00", End: "исходная строка"}
	now := time.Unix(0, clock.Load()).UTC()
	ctx := metadata.AppendToOutgoingContext(c.ctx, "x-ngp-request-origin-address", "2001:db8::10")
	for _, callCtx := range []context.Context{ctx, c.ctx} {
		resp, err := inject.InjectNgpJournalExportEvent(callCtx, req)
		if err != nil || proto.Size(resp) != 0 {
			t.Fatalf("инъекция: %v, %v", resp, err)
		}
	}
	readReq := &eventspb.ReadEventsRequest{Range: journalRange(now.Add(-time.Hour), now.Add(time.Hour))}
	for _, delay := range []time.Duration{0, 499 * time.Millisecond} {
		clock.Store(now.Add(delay).UnixNano())
		if got := journalItems(journalRead(t, c, readReq, codes.OK)); len(got) != 0 {
			t.Fatalf("аудит виден через %v", delay)
		}
	}
	clock.Store(now.Add(500 * time.Millisecond).UnixNano())
	items := journalItems(journalRead(t, c, readReq, codes.OK))
	if len(items) != 2 {
		t.Fatalf("записей аудита = %d", len(items))
	}
	a, b := journalAudit(t, items[0]), journalAudit(t, items[1])
	if a.GetGuid() == "" || b.GetGuid() == "" || a.GetGuid() == b.GetGuid() || a.GetIpAddress() != "2001:db8::10" || b.GetIpAddress() != "bufconn" {
		t.Fatalf("GUID или адрес аудита: %v, %v", a, b)
	}
	for _, event := range []*eventspb.AuditEvent{a, b} {
		params := event.GetParams()
		if event.GetTimestamp() != "20261212T150500.123456" || event.GetOperation() != eventspb.AuditEvent_AE_JOURNAL_EXPORT ||
			event.GetUser().GetName() != testUser.Login || event.GetNodeInfo().GetName() == "" ||
			len(params) != 2 || params[0].GetName() != "start" || params[0].GetValue() != req.Start ||
			params[1].GetName() != "end" || params[1].GetValue() != req.End {
			t.Fatalf("поля аудита: %v", event)
		}
	}
	journalRead(t, journalTestClient{c.EventHistoryServiceClient, ctx, c.control}, readReq, codes.OK)
	rec := httptest.NewRecorder()
	c.control.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/control/calls?details=1", nil))
	var calls struct {
		Origins []struct {
			Method  string
			Address string
		}
	}
	if err := json.NewDecoder(bytes.NewReader(rec.Body.Bytes())).Decode(&calls); err != nil || len(calls.Origins) < 2 {
		t.Fatalf("журнал адресов: %s, %v", rec.Body, err)
	}
	for _, method := range []string{auditpb.AuditEventInjector_InjectNgpJournalExportEvent_FullMethodName, eventspb.EventHistoryService_ReadEvents_FullMethodName} {
		if !slices.ContainsFunc(calls.Origins, func(call struct {
			Method  string
			Address string
		}) bool {
			return call.Method == method && call.Address == "2001:db8::10"
		}) {
			t.Fatalf("нет адреса вызова %s", method)
		}
	}
}
