package ngp_test

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	primitivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
)

type changeConfigServer struct {
	configpb.UnimplementedConfigurationServiceServer
	mu       sync.Mutex
	request  *configpb.ChangeConfigRequest
	response *configpb.ChangeConfigResponse
	err      error
}

func (s *changeConfigServer) ChangeConfig(_ context.Context, req *configpb.ChangeConfigRequest) (*configpb.ChangeConfigResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.request = proto.Clone(req).(*configpb.ChangeConfigRequest)
	return s.response, s.err
}

func (s *changeConfigServer) lastRequest() *configpb.ChangeConfigRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.request
}

func startChangeConfigAdapter(t *testing.T, server *changeConfigServer) *ngp.Conn {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	configpb.RegisterConfigurationServiceServer(grpcServer, server)
	go grpcServer.Serve(listener)
	conn, err := ngp.Dial(ngp.Config{Addr: "passthrough:///bufnet"},
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		grpcServer.Stop()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		grpcServer.Stop()
	})
	return conn
}

func TestChangeConfigUnknownIsResultNotError(t *testing.T) {
	server := &changeConfigServer{response: &configpb.ChangeConfigResponse{
		Failed: []*configpb.Unit{{Uid: "hosts/node/DeviceIpint.1/VideoChannel.1", Type: "VideoChannel"}},
		FailedReason: []*configpb.DetailedConfigurationError{{
			Code:        configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN,
			Description: "fanout request has failed",
			Properties:  []string{"display_name"},
		}},
	}}
	conn := startChangeConfigAdapter(t, server)
	result, err := conn.ChangeConfig(t.Context(), nil, []ngp.UnitChange{{
		UID:  "hosts/node/DeviceIpint.1/VideoChannel.1",
		Type: "VideoChannel",
		Props: map[string]any{
			"display_name": "Камера",
			"enabled":      true,
			"port":         int32(80),
			"display_id":   int64(4),
			"fps":          float64(25),
		},
	}}, nil)
	if err != nil {
		t.Fatalf("ChangeConfig: %v", err)
	}
	if len(result.Failed) != 1 {
		t.Fatalf("failed = %+v, ожидали одну запись", result.Failed)
	}
	failure := result.Failed[0]
	if failure.UID != "hosts/node/DeviceIpint.1/VideoChannel.1" || failure.Type != "VideoChannel" ||
		failure.Reason != "CONFIG_ERROR_UNKNOWN" || failure.Description != "fanout request has failed" ||
		len(failure.Properties) != 1 || failure.Properties[0] != "display_name" {
		t.Fatalf("failure = %+v", failure)
	}

	want := &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
		Uid:  "hosts/node/DeviceIpint.1/VideoChannel.1",
		Type: "VideoChannel",
		Properties: []*configpb.Property{
			{Id: "display_id", Value: &configpb.Property_ValueInt64{ValueInt64: 4}},
			{Id: "display_name", Value: &configpb.Property_ValueString{ValueString: "Камера"}},
			{Id: "enabled", Value: &configpb.Property_ValueBool{ValueBool: true}},
			{Id: "fps", Value: &configpb.Property_ValueDouble{ValueDouble: 25}},
			{Id: "port", Value: &configpb.Property_ValueInt32{ValueInt32: 80}},
		},
	}}}
	if got := server.lastRequest(); !proto.Equal(got, want) {
		t.Fatalf("запрос ChangeConfig:\n got: %v\nwant: %v", got, want)
	}
}

func TestChangeConfigUnsupportedPropertyTypeBeforeCall(t *testing.T) {
	server := &changeConfigServer{response: &configpb.ChangeConfigResponse{}}
	conn := startChangeConfigAdapter(t, server)
	_, err := conn.ChangeConfig(t.Context(), nil, []ngp.UnitChange{{
		UID: "uid", Type: "VideoChannel", Props: map[string]any{"bad": 42},
	}}, nil)
	if err == nil {
		t.Fatal("int должен отклоняться до вызова: контракт допускает только int32/int64")
	}
	if server.lastRequest() != nil {
		t.Fatalf("RPC всё же вызван: %v", server.lastRequest())
	}
}

func TestChangeConfigGRPCErrorBecomesProblem(t *testing.T) {
	server := &changeConfigServer{err: status.Error(codes.PermissionDenied, "denied")}
	conn := startChangeConfigAdapter(t, server)
	_, err := conn.ChangeConfig(t.Context(), nil, []ngp.UnitChange{{UID: "uid", Type: "VideoChannel"}}, nil)
	var p *problem.Problem
	if !errors.As(err, &p) || p.Status != 403 || p.Code != problem.CodePermissionDenied {
		t.Fatalf("ошибка = %#v, ожидали Problem 403 PERMISSION_DENIED", err)
	}
}

func TestChangeConfigSimplePolygon(t *testing.T) {
	server := &changeConfigServer{response: &configpb.ChangeConfigResponse{}}
	conn := startChangeConfigAdapter(t, server)
	_, err := conn.ChangeConfig(t.Context(), []ngp.UnitAdd{{
		ParentUID: "hosts/node/DeviceIpint.1/VideoChannel.0", Type: "PrivacyMask",
		Props: map[string]any{
			"privacy_mask":      ngp.SimplePolygon{Points: []ngp.Point{{X: 0.1, Y: 0.2}, {X: 0.3, Y: 0.2}, {X: 0.3, Y: 0.4}}},
			"privacy_mask_type": int32(1),
		},
	}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	request := server.lastRequest()
	if len(request.GetAdded()) != 1 || len(request.GetAdded()[0].GetUnits()) != 1 {
		t.Fatalf("added = %v", request.GetAdded())
	}
	properties := request.GetAdded()[0].GetUnits()[0].GetProperties()
	want := []*configpb.Property{
		{Id: "privacy_mask", Value: &configpb.Property_ValueSimplePolygon{ValueSimplePolygon: &primitivepb.SimplePolygon{Points: []*primitivepb.Point{
			{X: 0.1, Y: 0.2}, {X: 0.3, Y: 0.2}, {X: 0.3, Y: 0.4},
		}}}},
		{Id: "privacy_mask_type", Value: &configpb.Property_ValueInt32{ValueInt32: 1}},
	}
	if len(properties) != 2 || !proto.Equal(properties[0], want[0]) || !proto.Equal(properties[1], want[1]) {
		t.Fatalf("свойства = %v, ожидали %v", properties, want)
	}
}
