package ngp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"configurator-backend/tests/fakengp"
)

func postAdapterText(t *testing.T, server *fakengp.Server, source, timestamp, text string) {
	t.Helper()
	body := fmt.Sprintf(`{"source":%q,"timestamp":%q,"text":%q}`, source, timestamp, text)
	recorder := httptest.NewRecorder()
	server.ControlHandler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/control/text-event", strings.NewReader(body)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("text-event: %d %s", recorder.Code, recorder.Body)
	}
}

func TestReadTextEventsAdapter(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	const source = "hosts/Node1/DeviceIpint.6/TextEventSource.0"
	postAdapterText(t, server, source, "20261113T145901.000", "первое")
	postAdapterText(t, server, source, "20261113T145902.000", "второе")
	postAdapterText(t, server, "hosts/Node1/DeviceIpint.7/TextEventSource.0", "20261113T145903.000", "другой источник")
	postAdapterText(t, server, source, "20261113T145904.000", "третье")
	from := time.Date(2026, 11, 13, 14, 59, 0, 0, time.UTC)
	to := time.Date(2026, 11, 13, 14, 59, 10, 0, time.UTC)
	events, err := conn.ReadTextEvents(ctx, source, from, to, 2)
	if err != nil || len(events) != 2 {
		t.Fatalf("ReadTextEvents = %+v, %v", events, err)
	}
	if events[0].Data[0].Text != "второе" || events[1].Data[0].Text != "третье" || events[0].Source != source || events[0].Timestamp.IsZero() {
		t.Fatalf("последние события = %+v", events)
	}
	all, err := conn.ReadTextEvents(ctx, "", from, to, 0)
	if err != nil || len(all) != 4 || all[0].Data[0].Text != "первое" || all[3].Data[0].Text != "третье" {
		t.Fatalf("доменное чтение = %+v, %v", all, err)
	}
}
