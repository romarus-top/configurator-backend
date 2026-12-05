package fakengp_test

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

func TestHostPlatformInfoPerNode(t *testing.T) {
	e, _ := loadedEnv(t)
	client := domainpb.NewDomainServiceClient(e.conn)
	token := e.login(t).GetTokenValue()
	for _, node := range []string{discoveryNode1, discoveryNode2, ""} {
		resp, err := client.GetHostPlatformInfo(withToken(token), &domainpb.GetHostPlatformInfoRequest{NodeName: node})
		if err != nil {
			t.Fatalf("GetHostPlatformInfo(%q): %v", node, err)
		}
		wantNode := node
		if wantNode == "" {
			wantNode = discoveryNode1
		}
		if resp.GetServerVersion() != "5.8.0.129-e10b8d3028" || resp.GetComputerName() != "fake-"+wantNode ||
			resp.GetAdditionalInfo()["addon__IPDriverPack"] != "3.94.571" || resp.GetAdditionalInfo()["addon__DetectorPack"] != "3.17.2.2" {
			t.Fatalf("узел %q: %v", node, resp)
		}
	}
}

func TestSetLogLevelDeferred(t *testing.T) {
	e, _ := loadedEnv(t)
	client := configpb.NewServerSettingsClient(e.conn)
	token := e.login(t).GetTokenValue()
	set, err := client.SetLogLevel(withToken(token), &configpb.SetLogLevelRequest{
		Nodes: []string{discoveryNode1, discoveryNode2, "missing-node"}, LogLevel: configpb.LogLevel_LOG_LEVEL_DEBUG,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.GetFailedNodes()) != 1 || set.GetFailedNodes()[0] != "missing-node" {
		t.Fatalf("failed_nodes = %v", set.GetFailedNodes())
	}
	immediate, err := client.GetLogLevel(withToken(token), &configpb.GetLogLevelRequest{Nodes: []string{discoveryNode1}})
	if err != nil {
		t.Fatal(err)
	}
	if immediate.GetNodeLogLevel()[discoveryNode1] != configpb.LogLevel_LOG_LEVEL_INFO {
		t.Fatalf("уровень сразу после ответа = %v", immediate.GetNodeLogLevel()[discoveryNode1])
	}
	deadline := time.Now().Add(time.Second)
	for {
		got, err := client.GetLogLevel(withToken(token), &configpb.GetLogLevelRequest{Nodes: []string{discoveryNode1, "missing-node"}})
		if err != nil {
			t.Fatal(err)
		}
		if got.GetNodeLogLevel()[discoveryNode1] == configpb.LogLevel_LOG_LEVEL_DEBUG {
			if len(got.GetFailedNodes()) != 1 || got.GetFailedNodes()[0] != "missing-node" {
				t.Fatalf("Get failed_nodes = %v", got.GetFailedNodes())
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("уровень не применился: %v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLogLevelResetOnRestart(t *testing.T) {
	e, server := loadedEnv(t)
	client := configpb.NewServerSettingsClient(e.conn)
	token := e.login(t).GetTokenValue()
	if _, err := client.SetLogLevel(withToken(token), &configpb.SetLogLevelRequest{Nodes: []string{discoveryNode1}, LogLevel: configpb.LogLevel_LOG_LEVEL_DEBUG}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(70 * time.Millisecond)
	for _, offline := range []bool{true, false} {
		postAdapterLikeControl(t, server, "/control/node-offline", fmt.Sprintf(`{"node":%q,"offline":%t}`, discoveryNode1, offline))
	}
	got, err := client.GetLogLevel(withToken(token), &configpb.GetLogLevelRequest{Nodes: []string{discoveryNode1}})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetNodeLogLevel()[discoveryNode1] != configpb.LogLevel_LOG_LEVEL_INFO {
		t.Fatalf("после перезапуска = %v", got.GetNodeLogLevel()[discoveryNode1])
	}
}

func TestEnumerateNodesGRPCEndpoints(t *testing.T) {
	e, _ := loadedEnv(t)
	resp, err := domainpb.NewDomainManagerClient(e.conn).EnumerateNodes(withToken(e.login(t).GetTokenValue()), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range append(resp.GetNodes(), resp.GetFreeNodes()...) {
		if len(node.GetGrpcEndpoints()) != 1 {
			t.Fatalf("узел %s endpoints = %v", node.GetName(), node.GetGrpcEndpoints())
		}
		host, port, err := net.SplitHostPort(node.GetGrpcEndpoints()[0])
		if err != nil || host == "" || port == "" {
			t.Fatalf("endpoint %q: host=%q port=%q err=%v", node.GetGrpcEndpoints()[0], host, port, err)
		}
	}
}

func selfInfoAt(t *testing.T, client domainpb.NgpNodeServiceClient, token, target string) (*domainpb.GetSelfInfoResponse, error) {
	t.Helper()
	ctx := withToken(token)
	if target != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-fakengp-target", target)
	}
	return client.GetSelfInfo(ctx, &domainpb.GetSelfInfoRequest{})
}

func TestSelfInfoByTarget(t *testing.T) {
	e, _ := loadedEnv(t)
	client := domainpb.NewNgpNodeServiceClient(e.conn)
	token := e.login(t).GetTokenValue()

	member, err := selfInfoAt(t, client, token, "10.20.1.10:20111")
	if err != nil {
		t.Fatal(err)
	}
	if member.GetStatus().GetNodeName() != discoveryNode1 || member.GetStatus().GetDomain() != "10000001-0000-4000-8000-000000000000" ||
		member.GetStatus().GetNativeBlEndpoints() != "10.20.1.10:20111" || member.GetDomainDisplayName() != "Домен 1" {
		t.Fatalf("член домена = %v", member)
	}
	for _, target := range []string{"10.30.0.12:20111", "10.77.0.2:20109"} {
		_, err := selfInfoAt(t, client, token, target)
		if status.Code(err) != codes.Unauthenticated || status.Convert(err).Message() != "invalid auth token" {
			t.Fatalf("свободный/чужой %s = %v", target, err)
		}
	}
	if _, err := client.GetSelfInfo(context.Background(), &domainpb.GetSelfInfoRequest{}); status.Code(err) != codes.Unauthenticated || status.Convert(err).Message() != "missing auth token" {
		t.Fatalf("без токена = %v", err)
	}
	for _, target := range []string{"198.51.100.1:20109", "10.77.0.1:20109"} {
		_, err := selfInfoAt(t, client, token, target)
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("мёртвый адрес %s = %v", target, err)
		}
	}
	started := time.Now()
	for i := 1; i <= 40; i++ {
		_, _ = selfInfoAt(t, client, token, fmt.Sprintf("198.51.100.%d:20109", i))
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("40 мёртвых адресов заняли %v", elapsed)
	}
}

func TestDomainDisplayNameChange(t *testing.T) {
	n := newNotifierEnv(t, 16)
	if err := n.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_SharedConfigChangedEvent}}}
	stream, _ := n.pull(t, "domain-name", filters)
	n.awaitActive(t, "domain-name", filters)
	changeDomainName(t, n, "  Новое имя домена  ")

	for i := 0; i < 2; i++ {
		packet, err := recvPacket(t, stream)
		if err != nil {
			t.Fatal(err)
		}
		if len(packet.GetItems()) != 1 {
			t.Fatalf("пакет %d = %v", i, packet)
		}
		var body eventspb.SharedConfigChangedEvent
		if err := packet.GetItems()[0].GetBody().UnmarshalTo(&body); err != nil {
			t.Fatal(err)
		}
		if body.GetName() != "DOMAIN/COMMON.CFG" || body.GetAction() != eventspb.SharedConfigChangedEvent_CHANGED {
			t.Fatalf("событие %d = %v", i, &body)
		}
	}
	assertDomainDisplayName(t, n, "  Новое имя домена  ")
}

func TestDomainDisplayNameEmptyIgnored(t *testing.T) {
	n := newNotifierEnv(t, 16)
	if err := n.server.Load(loadOneDomain(t, nil)); err != nil {
		t.Fatal(err)
	}
	filters := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_SharedConfigChangedEvent}}}
	stream, cancel := n.pull(t, "domain-name-empty", filters)
	n.awaitActive(t, "domain-name-empty", filters)
	changeDomainName(t, n, "")
	assertDomainDisplayName(t, n, "Домен 1")
	done := make(chan struct{})
	go func() {
		for {
			packet, err := stream.Recv()
			if err != nil || len(packet.GetItems()) > 0 {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
		t.Fatal("пустое имя породило событие")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
}

func changeDomainName(t *testing.T, n *notifierEnv, name string) {
	t.Helper()
	resp, err := n.env.cfg.ChangeConfig(withToken(n.token), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{
		Uid: "10000001-0000-4000-8000-000000000000", Type: "Domain",
		Properties: []*configpb.Property{{Id: "display_name", Value: &configpb.Property_ValueString{ValueString: name}}},
	}}})
	if err != nil || len(resp.GetFailed()) != 0 {
		t.Fatalf("ChangeConfig domain: resp=%v err=%v", resp, err)
	}
}

func assertDomainDisplayName(t *testing.T, n *notifierEnv, want string) {
	t.Helper()
	units, err := n.env.cfg.ListUnits(withToken(n.token), &configpb.ListUnitsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(units.GetUnits()) != 1 || len(units.GetUnits()[0].GetUnits()) != 1 || units.GetUnits()[0].GetUnits()[0].GetDisplayName() != want {
		t.Fatalf("ListUnits domain name: %v", units)
	}
	nodes, err := domainpb.NewDomainManagerClient(n.env.conn).EnumerateNodes(withToken(n.token), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if nodes.GetDomain().GetDisplayName() != want {
		t.Fatalf("EnumerateNodes domain = %v", nodes.GetDomain())
	}
	self, err := domainpb.NewNgpNodeServiceClient(n.env.conn).GetSelfInfo(withToken(n.token), &domainpb.GetSelfInfoRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if self.GetDomainDisplayName() != want {
		t.Fatalf("GetSelfInfo domain = %q", self.GetDomainDisplayName())
	}
}
