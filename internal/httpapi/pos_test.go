package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/standreset"
	"configurator-backend/tests/fakengp"
)

const (
	posUID = "30009998-0000-4000-8000-000000000000"
	camUID = "30009997-0000-4000-8000-000000000000"
)

type posReaderFake struct {
	source string
	limit  int
	events []ngp.TextEvent
}

func (f *posReaderFake) ReadTextEvents(_ context.Context, source string, _, _ time.Time, limit int) ([]ngp.TextEvent, error) {
	f.source, f.limit = source, limit
	return f.events, nil
}

func posTestIndex(t *testing.T) *index.Index {
	t.Helper()
	base, err := index.Build(index.Snapshot{Domain: index.Domain{UID: "domain", Name: "Домен"}})
	if err != nil {
		t.Fatal(err)
	}
	idx, _, err := index.Patch(base, index.Delta{Entries: []index.Entry{
		{UID: posUID, Kind: "eventsrc", Name: "Касса", NGPUID: "hosts/Node1/DeviceIpint.6/TextEventSource.0"},
		{UID: camUID, Kind: "camera", Name: "Камера", NGPUID: "camera-ap"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func posTestHandler(t *testing.T, reader *posReaderFake) http.Handler {
	t.Helper()
	return listUnitPosRaw(reader, stubSessions{}, staticIndexSource{idx: posTestIndex(t)})
}

func posRequest(h http.Handler, uid, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/units/"+uid+"/pos/raw"+query, nil)
	req.SetPathValue("uid", uid)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPosRawOrderLimit(t *testing.T) {
	reader := &posReaderFake{events: []ngp.TextEvent{
		{Data: []ngp.TextTuple{{Timestamp: time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC), Text: "первый"}, {Timestamp: time.Date(2026, 12, 1, 11, 0, 1, 0, time.UTC), Text: "второй"}}},
		{Data: []ngp.TextTuple{{Timestamp: time.Date(2026, 12, 1, 11, 0, 2, 0, time.UTC), Text: "третий"}}},
	}}
	h := posTestHandler(t, reader)
	rec := posRequest(h, posUID, "?limit=2")
	if rec.Code != http.StatusOK {
		t.Fatalf("POS: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			At   time.Time `json:"at"`
			Text string    `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 2 || body.Items[0].Text != "второй" || body.Items[1].Text != "третий" || body.Items[0].At.After(body.Items[1].At) {
		t.Fatalf("items = %+v", body.Items)
	}
	if reader.source != "hosts/Node1/DeviceIpint.6/TextEventSource.0" || reader.limit != 200 {
		t.Fatalf("ReadTextEvents source=%q limit=%d", reader.source, reader.limit)
	}
	for _, query := range []string{"?limit=0", "?limit=201", "?limit=abc"} {
		rec := posRequest(h, posUID, query)
		wantProblem(t, rec, 422, "VALIDATION_FAILED")
		assertField(t, rec, "/limit")
	}
	wantProblem(t, posRequest(h, camUID, ""), 422, "NOT_SUPPORTED")
	wantProblem(t, posRequest(h, "missing", ""), 404, "NOT_FOUND")
}

func TestPosRawOrderLimitNGP(t *testing.T) {
	server := fakengp.New(fakengp.Options{Password: devPassword, Users: []fakengp.User{{ID: "root-id", Login: "root", Enabled: true}}})
	dial, stop := fakengp.ServeBufconn(server)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) { return dial(ctx, address) }))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); stop() })
	session, err := conn.Authenticate(t.Context(), "root", devPassword)
	if err != nil {
		t.Fatal(err)
	}
	control := httptest.NewServer(server.ControlHandler())
	t.Cleanup(control.Close)
	h, _ := newTestServerWith(t, Deps{
		Conn: conn, Sessions: fixedSessions{session: session}, IndexSource: staticIndexSource{idx: posTestIndex(t)},
		Tests: TestSupport{Enabled: true, Events: standreset.HTTP{URL: control.URL}},
	})
	for i, text := range []string{"первый", "второй", "третий"} {
		body := fmt.Sprintf(`{"type":"pos.raw","deviceId":%q,"at":"2026-11-13T14:59:0%dZ","text":%q}`, posUID, i+1, text)
		if rec := doReq(h, http.MethodPost, "/test/events", body); rec.Code != http.StatusOK {
			t.Fatalf("POST /test/events: %d %s", rec.Code, rec.Body)
		}
	}
	rec := doReq(h, http.MethodGet, "/units/"+posUID+"/pos/raw?limit=2", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POS через NGP: %d %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []struct {
			At   time.Time `json:"at"`
			Text string    `json:"text"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 2 || body.Items[0].Text != "второй" || body.Items[1].Text != "третий" {
		t.Fatalf("items = %+v", body.Items)
	}
	if rec := doReq(h, http.MethodPost, "/test/events", `{"type":"pos.raw","deviceId":"`+posUID+`","clear":true}`); rec.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
	rec = doReq(h, http.MethodGet, "/units/"+posUID+"/pos/raw", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Items) != 0 {
		t.Fatalf("после clear: %d %s", rec.Code, rec.Body)
	}
	for i := 0; i < 210; i++ {
		event := fmt.Sprintf(`{"type":"pos.raw","deviceId":%q,"text":"строка %d"}`, posUID, i)
		if rec := doReq(h, http.MethodPost, "/test/events", event); rec.Code != http.StatusOK {
			t.Fatalf("строка %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec = doReq(h, http.MethodGet, "/units/"+posUID+"/pos/raw?limit=200", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 200 || body.Items[0].Text != "строка 10" || body.Items[199].Text != "строка 209" {
		t.Fatalf("журнал из 210 строк: первые=%+v последние=%+v", body.Items[:min(1, len(body.Items))], body.Items[max(0, len(body.Items)-1):])
	}
	wantProblem(t, doReq(h, http.MethodPost, "/test/events", `{"type":"pos.raw","deviceId":"`+posUID+`","text":""}`), 422, "VALIDATION_FAILED")
	wantProblem(t, doReq(h, http.MethodPost, "/test/events", `{"type":"pos.raw","deviceId":"`+camUID+`","text":"x"}`), 422, "NOT_SUPPORTED")
}
