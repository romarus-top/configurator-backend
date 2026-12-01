package ngp_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	mmexport "configurator-backend/gen/ngp/axxonsoft/bl/mmexport"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
	"configurator-backend/tests/fakengp/data"
)

type pageOneClientStream struct{ grpc.ClientStream }

func (s *pageOneClientStream) SendMsg(message any) error {
	if req, ok := message.(*mmexport.ListSessionsRequest); ok {
		req.PageSize = 1
	}
	return s.ClientStream.SendMsg(message)
}

func startSecondExportAdapter(t *testing.T) (*ngp.Conn, *fakengp.Server, context.Context, *grpc.ClientConn) {
	t.Helper()
	st, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := fakengp.New(fakengp.Options{Password: testPassword})
	if err := server.Load(st); err != nil {
		t.Fatal(err)
	}
	postAdapterControl(t, server, "/control/current-node", `{"node":"20000004-0000-4000-8000-000000000000"}`)
	dial, stop := fakengp.ServeBufconn(server)
	t.Cleanup(stop)
	transport := grpc.WithTransportCredentials(insecure.NewCredentials())
	contextDialer := grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) { return dial(ctx, addr) })
	pageSizeOne := grpc.WithChainStreamInterceptor(func(ctx context.Context, desc *grpc.StreamDesc, cc *grpc.ClientConn, method string, streamer grpc.Streamer, opts ...grpc.CallOption) (grpc.ClientStream, error) {
		stream, err := streamer(ctx, desc, cc, method, opts...)
		if err != nil {
			return nil, err
		}
		return &pageOneClientStream{ClientStream: stream}, nil
	})
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet-export-second"}, transport, contextDialer, pageSizeOne)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	session, err := conn.Authenticate(t.Context(), "root", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := grpc.NewClient("passthrough:///bufnet-export-second-raw", transport, contextDialer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	return conn, server, ngp.WithToken(t.Context(), session.Token), raw
}

func TestExportListTwoNodesPaged(t *testing.T) {
	conn1, server1, ctx1 := startAdapterFake(t, nil, fakengp.Options{})
	conn2, server2, ctx2, raw2 := startSecondExportAdapter(t)
	control1 := httptest.NewServer(server1.ControlHandler())
	control2 := httptest.NewServer(server2.ControlHandler())
	t.Cleanup(control1.Close)
	t.Cleanup(control2.Close)
	postAdapterControl(t, server1, "/control/replicas", fmt.Sprintf(`{"peer":%q}`, control2.URL))
	postAdapterControl(t, server2, "/control/replicas", fmt.Sprintf(`{"peer":%q}`, control1.URL))
	first, err := conn1.ExportStart(ctx1, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}
	second, err := conn2.ExportStart(ctx2, adapterExportOptions())
	if err != nil {
		t.Fatal(err)
	}

	stream, err := mmexport.NewExportServiceClient(raw2).ListSessions(ctx2, &mmexport.ListSessionsRequest{PageSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	var pages []*mmexport.ListSessionsResponse
	for {
		page, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, page)
	}
	if len(pages) != 2 || len(pages[0].GetSessions()) != 1 || len(pages[1].GetSessions()) != 1 ||
		pages[0].GetNextPageToken() != "" || pages[1].GetNextPageToken() != "" {
		t.Fatalf("broadcast-страницы = %v", pages)
	}

	sessions, err := conn2.ExportList(ctx2)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, session := range sessions {
		found[session.ID] = true
	}
	if len(sessions) != 2 || !found[first] || !found[second] {
		t.Fatalf("ExportList = %+v, want %s и %s", sessions, first, second)
	}
}

func TestExportListEmpty(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	sessions, err := conn.ExportList(ctx)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("ExportList пустого домена = %+v, %v", sessions, err)
	}
}

func TestReadTextEventsEmptyStreamAdapter(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	events, err := conn.ReadTextEvents(ctx, "missing", time.Now().Add(-time.Minute), time.Now(), 0)
	if err != nil || len(events) != 0 {
		t.Fatalf("ReadTextEvents пустого потока = %+v, %v", events, err)
	}
}
