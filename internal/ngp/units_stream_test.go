package ngp_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type streamScript struct {
	responses []*configpb.ListUnitsResponse
	err       error
}

type scriptedConfigServer struct {
	configpb.UnimplementedConfigurationServiceServer
	t             *testing.T
	unitScripts   []streamScript
	pointScripts  []streamScript
	unitPortions  []int32
	pointPortions []int32
	unitRequests  [][]string
	pointRequests [][]string
}

func (s *scriptedConfigServer) ListUnitsStream(req *configpb.ListUnitsStreamRequest, stream configpb.ConfigurationService_ListUnitsStreamServer) error {
	call := len(s.unitRequests)
	s.unitRequests = append(s.unitRequests, append([]string(nil), req.GetUnitUids()...))
	s.unitPortions = append(s.unitPortions, req.GetPortionSize())
	if call >= len(s.unitScripts) {
		return status.Error(codes.Internal, "лишний вызов ListUnitsStream")
	}
	return serveUnitScript(stream, s.unitScripts[call])
}

func (s *scriptedConfigServer) ListUnitsByAccessPointsStream(req *configpb.ListUnitsByAccessPointsStreamRequest, stream configpb.ConfigurationService_ListUnitsByAccessPointsStreamServer) error {
	call := len(s.pointRequests)
	s.pointRequests = append(s.pointRequests, append([]string(nil), req.GetAccessPoints()...))
	s.pointPortions = append(s.pointPortions, req.GetPortionSize())
	if call >= len(s.pointScripts) {
		return status.Error(codes.Internal, "лишний вызов ListUnitsByAccessPointsStream")
	}
	return serveUnitScript(stream, s.pointScripts[call])
}

type unitResponseStream interface {
	Send(*configpb.ListUnitsResponse) error
}

func serveUnitScript(stream unitResponseStream, script streamScript) error {
	for _, resp := range script.responses {
		if err := stream.Send(resp); err != nil {
			return err
		}
	}
	return script.err
}

func startScriptedConfig(t *testing.T, server *scriptedConfigServer) *ngp.Conn {
	t.Helper()
	server.t = t
	listener := bufconn.Listen(1 << 20)
	grpcServer := grpc.NewServer()
	configpb.RegisterConfigurationServiceServer(grpcServer, server)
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
	return conn
}

func streamUnit(uid string) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{Uid: uid, AccessPoint: uid, Type: "Node"}
}

func TestListUnitsStreamRetriesOnlyUnreadWithSmallerPortions(t *testing.T) {
	unavailable := status.Error(codes.Unavailable, "временный отказ")
	tests := []struct {
		name            string
		scripts         []streamScript
		wantPortions    []int32
		wantRequests    [][]string
		wantUnits       int
		wantNotFound    []string
		wantUnreachable []string
		wantError       bool
		wantStatus      int
	}{
		{
			name: "успех с первой итерации",
			scripts: []streamScript{{responses: []*configpb.ListUnitsResponse{
				{Units: []*configpb.UnitDescriptor{streamUnit("u1"), streamUnit("u2")}},
			}}},
			wantPortions: []int32{1000}, wantRequests: [][]string{{"u1", "u2"}}, wantUnits: 2,
		},
		{
			name: "ошибка на 1000 и успех на 100",
			scripts: []streamScript{
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u1")}, MoreData: true}}, err: unavailable},
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u2")}}}},
			},
			wantPortions: []int32{1000, 100}, wantRequests: [][]string{{"u1", "u2"}, {"u2"}}, wantUnits: 2,
		},
		{
			name: "недочитанный uid дочитывается повтором",
			scripts: []streamScript{
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u1")}}}},
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u2")}}}},
			},
			wantPortions: []int32{1000, 100}, wantRequests: [][]string{{"u1", "u2"}, {"u2"}}, wantUnits: 2,
		},
		{
			name:         "три отказа называют недочитанные uid",
			scripts:      []streamScript{{err: unavailable}, {err: unavailable}, {err: unavailable}},
			wantPortions: []int32{1000, 100, 10}, wantRequests: [][]string{{"u1", "u2"}, {"u1", "u2"}, {"u1", "u2"}}, wantError: true,
		},
		{
			name:         "три неполных ответа без ошибки дают Problem",
			scripts:      []streamScript{{responses: []*configpb.ListUnitsResponse{{}}}, {responses: []*configpb.ListUnitsResponse{{}}}, {responses: []*configpb.ListUnitsResponse{{}}}},
			wantPortions: []int32{1000, 100, 10}, wantRequests: [][]string{{"u1", "u2"}, {"u1", "u2"}, {"u1", "u2"}}, wantError: true, wantStatus: 502,
		},
		{
			name: "not_found не повторяется",
			scripts: []streamScript{{responses: []*configpb.ListUnitsResponse{{
				Units: []*configpb.UnitDescriptor{streamUnit("u2")}, NotFoundObjects: []string{"u1"},
			}}}},
			wantPortions: []int32{1000}, wantRequests: [][]string{{"u1", "u2"}}, wantUnits: 1, wantNotFound: []string{"u1"},
		},
		{
			name: "unreachable повторяется и добавляется в итог",
			scripts: []streamScript{
				{responses: []*configpb.ListUnitsResponse{{UnreachableObjects: []string{"u1"}, Units: []*configpb.UnitDescriptor{streamUnit("u2")}}}},
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u1")}}}},
			},
			wantPortions: []int32{1000, 100}, wantRequests: [][]string{{"u1", "u2"}, {"u1"}}, wantUnits: 2, wantUnreachable: []string{"u1"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := &scriptedConfigServer{unitScripts: tc.scripts}
			conn := startScriptedConfig(t, server)
			units, notFound, unreachable, err := conn.ListUnitsStream(context.Background(), []string{"u1", "u2"}, 5)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "2") || !strings.Contains(err.Error(), "u1") || !strings.Contains(err.Error(), "u2") {
					t.Fatalf("ошибка = %v, ожидали число и первые недочитанные uid", err)
				}
				wantStatus := tc.wantStatus
				if wantStatus == 0 {
					wantStatus = 503
				}
				var p *problem.Problem
				if !errors.As(err, &p) || p.Status != wantStatus || p.Code != problem.CodeUpstreamUnavailable {
					t.Fatalf("Problem = %+v; ожидали %d UPSTREAM_UNAVAILABLE", p, wantStatus)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if len(units) != tc.wantUnits {
				t.Errorf("units = %d, ожидали %d", len(units), tc.wantUnits)
			}
			if strings.Join(notFound, ",") != strings.Join(tc.wantNotFound, ",") {
				t.Errorf("not_found = %v, ожидали %v", notFound, tc.wantNotFound)
			}
			if strings.Join(unreachable, ",") != strings.Join(tc.wantUnreachable, ",") {
				t.Errorf("unreachable = %v, ожидали %v", unreachable, tc.wantUnreachable)
			}
			if !equalInt32s(server.unitPortions, tc.wantPortions) {
				t.Errorf("portion_size = %v, ожидали %v", server.unitPortions, tc.wantPortions)
			}
			if !equalStringBatches(server.unitRequests, tc.wantRequests) {
				t.Errorf("запросы = %v, ожидали %v", server.unitRequests, tc.wantRequests)
			}
		})
	}
}

// Недоступный узел: адаптер повторяет его uid три круга, как клиент AxxonNext, но пишет одно WARN на чтение,
// а не по строке на круг (стенд О1: stand_o1_node_down.out.txt:34-36). Недочитанный доступный uid — по-прежнему WARN на круг.
func TestListUnitsStreamLogsUnreachableOnce(t *testing.T) {
	unreachableRound := func(uid string) streamScript {
		return streamScript{responses: []*configpb.ListUnitsResponse{{UnreachableObjects: []string{uid}}}}
	}
	for _, tc := range []struct {
		name        string
		scripts     []streamScript
		wantWarn    int
		wantRetries int
	}{
		{
			name: "только недоступные — одно WARN",
			scripts: []streamScript{
				{responses: []*configpb.ListUnitsResponse{{UnreachableObjects: []string{"u1"}, Units: []*configpb.UnitDescriptor{streamUnit("u2")}}}},
				unreachableRound("u1"), unreachableRound("u1"),
			},
			wantWarn: 1, wantRetries: 0,
		},
		{
			name: "недочитанный доступный — WARN на каждый круг",
			scripts: []streamScript{
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u1")}}}},
				{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("u2")}}}},
			},
			wantWarn: 1, wantRetries: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			prev := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(prev) })

			conn := startScriptedConfig(t, &scriptedConfigServer{unitScripts: tc.scripts})
			if _, _, _, err := conn.ListUnitsStream(context.Background(), []string{"u1", "u2"}, 5); err != nil {
				t.Fatal(err)
			}
			text := logs.String()
			if got := strings.Count(text, "level=WARN"); got != tc.wantWarn {
				t.Errorf("WARN = %d, ожидали %d:\n%s", got, tc.wantWarn, text)
			}
			if got := strings.Count(text, "порция уменьшается"); got != tc.wantRetries {
				t.Errorf("строк «порция уменьшается» = %d, ожидали %d:\n%s", got, tc.wantRetries, text)
			}
		})
	}
}

func TestListUnitsStreamDoesNotRetryTerminalErrors(t *testing.T) {
	for _, tc := range []struct {
		code       codes.Code
		wantStatus int
	}{
		{code: codes.Unauthenticated, wantStatus: 401},
		{code: codes.PermissionDenied, wantStatus: 403},
		{code: codes.InvalidArgument, wantStatus: 502},
		{code: codes.NotFound, wantStatus: 404},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			server := &scriptedConfigServer{unitScripts: []streamScript{{err: status.Error(tc.code, "терминальный отказ")}}}
			conn := startScriptedConfig(t, server)
			_, _, _, err := conn.ListUnitsStream(context.Background(), []string{"u1"}, 5)
			var p *problem.Problem
			if !errors.As(err, &p) || p.Status != tc.wantStatus {
				t.Fatalf("ошибка = %v, Problem = %+v; ожидали статус %d", err, p, tc.wantStatus)
			}
			if len(server.unitRequests) != 1 {
				t.Fatalf("вызовов = %d, ожидали один без повтора", len(server.unitRequests))
			}
			if tc.code == codes.Unauthenticated && !ngp.IsUnauthenticated(err) {
				t.Fatal("IsUnauthenticated не узнал Problem после UNAUTHENTICATED")
			}
		})
	}
}

func TestListUnitsByAccessPointsStreamUsesRetryPortions(t *testing.T) {
	server := &scriptedConfigServer{pointScripts: []streamScript{
		{err: status.Error(codes.Unavailable, "временный отказ")},
		{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("ap1")}}}},
	}}
	conn := startScriptedConfig(t, server)
	units, _, _, err := conn.ListUnitsByAccessPointsStream(context.Background(), []string{"ap1"}, 5)
	if err != nil || len(units) != 1 {
		t.Fatalf("units = %v, err = %v", units, err)
	}
	if !equalInt32s(server.pointPortions, []int32{1000, 100}) || !equalStringBatches(server.pointRequests, [][]string{{"ap1"}, {"ap1"}}) {
		t.Errorf("повторы: portions=%v requests=%v", server.pointPortions, server.pointRequests)
	}
}

func TestListUnitsByAccessPointsComplete(t *testing.T) {
	const missingAP = "hosts/node/DeviceIpint.1/SourceEndpoint.video:0:0"
	const missingUID = "hosts/node/DeviceIpint.1/VideoChannel.0"
	parent := streamUnit("parent")
	parent.Units = []*configpb.UnitDescriptor{streamUnit("child")}
	nested := streamScript{responses: []*configpb.ListUnitsResponse{{
		Units: []*configpb.UnitDescriptor{parent}, NotFoundObjects: []string{missingUID},
	}}}
	unreachable := streamScript{responses: []*configpb.ListUnitsResponse{{UnreachableObjects: []string{"wait"}}}}
	ready := streamScript{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("wait")}}}}
	empty := streamScript{responses: []*configpb.ListUnitsResponse{{}}}
	other := streamScript{responses: []*configpb.ListUnitsResponse{{Units: []*configpb.UnitDescriptor{streamUnit("other")}}}}
	partial := streamScript{responses: []*configpb.ListUnitsResponse{{
		Units: []*configpb.UnitDescriptor{streamUnit("wait")}, MoreData: true,
	}}, err: status.Error(codes.Unavailable, "прерванный поток")}
	failed := streamScript{err: status.Error(codes.Unavailable, "отказ RPC")}

	for _, tc := range []struct {
		name                        string
		scripts                     []streamScript
		requests                    [][]string
		units, notFound, unresolved []string
		wantError                   bool
	}{
		{name: "всё пришло", scripts: []streamScript{nested}, requests: [][]string{{"parent", "child", missingAP}},
			units: []string{"parent"}, notFound: []string{missingAP}},
		{name: "недоступна во всех попытках", scripts: []streamScript{unreachable, unreachable, unreachable},
			requests: [][]string{{"wait"}, {"wait"}, {"wait"}}, unresolved: []string{"wait"}},
		{name: "ответила после повтора", scripts: []streamScript{unreachable, ready},
			requests: [][]string{{"wait"}, {"wait"}}, units: []string{"wait"}},
		{name: "отсутствует во всех полях", scripts: []streamScript{other, empty, empty},
			requests: [][]string{{"wait"}, {"wait"}, {"wait"}}, units: []string{"other"}, unresolved: []string{"wait"}},
		{name: "частичный ответ и отказы повторов", scripts: []streamScript{partial, failed, failed},
			requests: [][]string{{"wait", "missing"}, {"missing"}, {"missing"}}, units: []string{"wait"}, unresolved: []string{"missing"}},
		{name: "отказ RPC целиком", scripts: []streamScript{failed, failed, failed},
			requests: [][]string{{"wait"}, {"wait"}, {"wait"}}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := &scriptedConfigServer{pointScripts: tc.scripts}
			conn := startScriptedConfig(t, server)
			got, err := conn.ListUnitsByAccessPointsComplete(t.Context(), tc.requests[0], 5)
			if (err != nil) != tc.wantError {
				t.Fatalf("ошибка = %v, ожидали ошибку: %v", err, tc.wantError)
			}
			var units []string
			for _, unit := range got.Units {
				units = append(units, unit.AccessPoint)
			}
			if !slices.Equal(units, tc.units) || !slices.Equal(got.NotFound, tc.notFound) || !slices.Equal(got.Unresolved, tc.unresolved) {
				t.Errorf("Units = %v, NotFound = %v, Unresolved = %v; ожидали %v, %v, %v",
					units, got.NotFound, got.Unresolved, tc.units, tc.notFound, tc.unresolved)
			}
			if !equalStringBatches(server.pointRequests, tc.requests) {
				t.Errorf("запросы = %v, ожидали %v", server.pointRequests, tc.requests)
			}
		})
	}
}

func equalInt32s(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func equalStringBatches(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if strings.Join(a[i], "\x00") != strings.Join(b[i], "\x00") {
			return false
		}
	}
	return true
}
