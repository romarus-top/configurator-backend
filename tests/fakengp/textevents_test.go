package fakengp_test

import (
	"fmt"
	"io"
	"testing"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	"configurator-backend/tests/fakengp"
)

const (
	textSourceA = "hosts/Node1/DeviceIpint.6/TextEventSource.0"
	textSourceB = "hosts/Node1/DeviceIpint.7/TextEventSource.0"
)

func postTextEvent(t *testing.T, server *fakengp.Server, source, timestamp, text string) string {
	t.Helper()
	body := fmt.Sprintf(`{"source":%q,"timestamp":%q,"text":%q}`, source, timestamp, text)
	rec := postControlPath(t, server.ControlHandler(), "/control/text-event", body)
	if rec.Code != 200 {
		t.Fatalf("text-event: %d %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

func readTextEvents(t *testing.T, e *env, req *eventspb.ReadTextEventsRequest) *eventspb.ReadTextEventsResponse {
	t.Helper()
	stream, err := eventspb.NewEventHistoryServiceClient(e.conn).ReadTextEvents(withToken(e.login(t).GetTokenValue()), req)
	if err != nil {
		t.Fatalf("ReadTextEvents: %v", err)
	}
	var out *eventspb.ReadTextEventsResponse
	for {
		page, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("ReadTextEvents Recv: %v", err)
		}
		if out != nil {
			t.Fatal("ReadTextEvents вернул больше одной страницы для одного offset")
		}
		out = page
	}
	return out
}

func textRange(begin, end string) *primitive.TimeRange {
	return &primitive.TimeRange{BeginTime: begin, EndTime: end}
}

func TestReadTextEventsOrder(t *testing.T) {
	e, server := newEnvServer(t)
	empty := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{Range: textRange("20261113T145900.000", "20261113T145910.000")})
	if len(empty.GetItems()) != 0 || empty.GetNextOffset() != nil {
		t.Fatalf("пустой журнал = %v", empty)
	}
	postTextEvent(t, server, textSourceA, "20261113T145902.000", "второе")
	postTextEvent(t, server, textSourceA, "20261113T145901.000", "первое")
	postTextEvent(t, server, textSourceA, "20261113T145903.000", "третье")

	first := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{
		Range: textRange("20261113T145900.000", "20261113T145910.000"), Limit: 2,
	})
	if len(first.GetItems()) != 2 || first.GetItems()[0].GetData()[0].GetText() != "первое" || first.GetItems()[1].GetData()[0].GetText() != "второе" || first.GetNextOffset().GetValue() != 2 {
		t.Fatalf("первая страница = %v", first)
	}
	second := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{
		Range: textRange("20261113T145900.000", "20261113T145910.000"), Limit: 2, Offset: first.GetNextOffset().GetValue(),
	})
	if len(second.GetItems()) != 1 || second.GetItems()[0].GetData()[0].GetText() != "третье" || second.GetNextOffset() != nil {
		t.Fatalf("вторая страница = %v", second)
	}
	descending := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{
		Range: textRange("20261113T145900.000", "20261113T145910.000"), Limit: 2, Descending: true,
	})
	if len(descending.GetItems()) != 2 || descending.GetItems()[0].GetData()[0].GetText() != "третье" || descending.GetItems()[1].GetData()[0].GetText() != "второе" {
		t.Fatalf("обратный порядок = %v", descending)
	}
}

func TestReadTextEventsBySource(t *testing.T) {
	e, server := newEnvServer(t)
	postTextEvent(t, server, textSourceA, "20261113T145901.000", "хлеб")
	postTextEvent(t, server, textSourceB, "20261113T145902.000", "молоко")
	filters := &eventspb.SearchTextFilterArray{Filters: []*eventspb.SearchTextFilter{{Subjects: []string{textSourceA}}}}
	filtered := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{
		Range: textRange("20261113T145900.000", "20261113T145910.000"), Filters: filters,
	})
	if len(filtered.GetItems()) != 1 || filtered.GetItems()[0].GetTextSource().GetAccessPoint() != textSourceA {
		t.Fatalf("фильтр источника = %v", filtered)
	}
	all := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{Range: textRange("20261113T145900.000", "20261113T145910.000")})
	if len(all.GetItems()) != 2 {
		t.Fatalf("доменный запрос = %v", all)
	}
}

func TestTextEventPublished(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_TextEvent)
	stream, _ := n.pull(t, "text", filters)
	n.awaitActive(t, "text", filters)
	rec := postControlPath(t, n.server.ControlHandler(), "/control/text-event",
		`{"source":"`+textSourceA+`","timestamp":"20261113T145901.000","text":"чек","json":"{\"item\":1}","linkedCameras":["hosts/Node1/DeviceIpint.6/SourceEndpoint.video:0:0"]}`)
	if rec.Code != 200 {
		t.Fatalf("text-event: %d %s", rec.Code, rec.Body)
	}
	event := nextEvent(t, stream)
	if event.GetEventType() != eventspb.EEventType_ET_TextEvent {
		t.Fatalf("тип = %v", event.GetEventType())
	}
	var body eventspb.TextEvent
	if err := event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	if body.GetTextSource().GetAccessPoint() != textSourceA || len(body.GetData()) != 1 || body.GetData()[0].GetText() != "чек" || body.GetData()[0].GetJson() != `{"item":1}` {
		t.Fatalf("TextEvent = %v", &body)
	}
	wantSubjects := map[string]bool{"SingleTuple": true, textSourceA: true, "hosts/Node1/DeviceIpint.6/SourceEndpoint.video:0:0": true}
	for _, subject := range event.GetSubjects() {
		delete(wantSubjects, subject)
	}
	if len(wantSubjects) != 0 {
		t.Fatalf("subjects = %v, не хватает %v", event.GetSubjects(), wantSubjects)
	}
}

// TestTextEventsClearedByReset: /control/reset очищает журнал кассы от прежних строк.
func TestTextEventsClearedByReset(t *testing.T) {
	e, server := newEnvServer(t)
	postTextEvent(t, server, textSourceA, "20261113T145901.000", "чек 1")
	if rec := postControlPath(t, server.ControlHandler(), "/control/reset", `{"fixture":"one-domain"}`); rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	got := readTextEvents(t, e, &eventspb.ReadTextEventsRequest{Range: textRange("20261113T145900.000", "20261113T145910.000")})
	// После сброса остаётся только пример чека касс набора (pos_source.go), строки прежнего источника — нет.
	for _, item := range got.GetItems() {
		if item.GetTextSource().GetAccessPoint() == textSourceA {
			t.Fatalf("после сброса журнал = %v", got.GetItems())
		}
	}
}
