package ngp_test

import (
	"context"
	"net"
	"reflect"
	"slices"
	"testing"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/ngp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type historyRequest struct {
	request *events.ReadEventsRequest
	caller  []string
}

type journalHistoryServer struct {
	events.UnimplementedEventHistoryServiceServer
	calls chan historyRequest
}

func (s journalHistoryServer) ReadEvents(req *events.ReadEventsRequest, stream events.EventHistoryService_ReadEventsServer) error {
	s.calls <- historyRequest{req, metadata.ValueFromIncomingContext(stream.Context(), "auth_token")}
	first := &events.ReadEventsResponse{
		Items:      []*events.Event{{EventType: events.EEventType_ET_Audit}},
		NextOffset: wrapperspb.UInt64(1000),
	}
	if err := stream.Send(first); err != nil {
		return err
	}
	return stream.Send(&events.ReadEventsResponse{UnreachableSubjects: []string{"camera-B"}})
}

func TestReadEventsKeepsNodePortionsAndMicroseconds(t *testing.T) {
	server := journalHistoryServer{calls: make(chan historyRequest, 2)}
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	events.RegisterEventHistoryServiceServer(grpcServer, server)
	go func() { _ = grpcServer.Serve(listener) }()
	t.Cleanup(grpcServer.Stop)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	at := time.Date(2026, 12, 12, 7, 0, 0, 123456000, time.UTC)
	ctx, cancel := context.WithTimeout(ngp.WithToken(t.Context(), "journal-user"), 3*time.Second)
	defer cancel()
	var portions []ngp.EventPortion
	err = conn.ReadEvents(ctx, ngp.EventQuery{
		From: at, Until: at.Add(time.Microsecond), Nodes: []string{"A", "B"}, Subjects: []string{"camera-A", "camera-B"},
	}, func(p ngp.EventPortion) error {
		portions = append(portions, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(portions) != 2 || len(portions[0].Items) != 1 || !slices.Equal(portions[1].UnreachableSubjects, []string{"camera-B"}) {
		t.Fatalf("порции = %+v", portions)
	}
	call := <-server.calls
	req := call.request
	if len(server.calls) != 0 || !slices.Equal(call.caller, []string{"journal-user"}) {
		t.Fatalf("метаданные вызова = %+v, лишних вызовов %d", call.caller, len(server.calls))
	}
	if !req.GetDescending() || req.GetLimit() != 0 || req.GetOffset() != 0 ||
		req.GetRange().GetBeginTime() != "20261212T070000.123456" ||
		req.GetRange().GetEndTime() != "20261212T070000.123457" {
		t.Fatalf("неверный запрос ReadEvents: %v", req)
	}
	var nodes []string
	for _, node := range req.GetNodeDescriptions() {
		nodes = append(nodes, node.GetNodeName())
	}
	if !slices.Equal(nodes, []string{"A", "B"}) {
		t.Fatalf("узлы = %v", nodes)
	}
	bySubject := map[string]map[events.EEventType]bool{}
	for _, filter := range req.GetFilters().GetFilters() {
		if len(filter.GetSubjects()) != 1 || filter.GetType() == 0 {
			t.Fatalf("операнды отбора = %v", filter)
		}
		ap := filter.GetSubjects()[0]
		if bySubject[ap] == nil {
			bySubject[ap] = map[events.EEventType]bool{}
		}
		bySubject[ap][filter.GetType()] = true
	}
	if len(bySubject) != 2 || len(bySubject["camera-A"]) != 24 || !reflect.DeepEqual(bySubject["camera-A"], bySubject["camera-B"]) {
		t.Fatalf("типы событий на AP = %v", bySubject)
	}
}
