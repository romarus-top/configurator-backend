package fakengp_test

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
)

func TestEnumerateNodesOneDomain(t *testing.T) {
	e, server := loadedEnv(t)
	store := loadOneDomain(t, nil)
	client := domainpb.NewDomainManagerClient(e.conn)

	resp, err := client.EnumerateNodes(withToken(e.login(t).GetTokenValue()), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.GetDomain(); got.GetName() != store.Domain || got.GetDisplayName() != store.Domain || !got.GetActivated() {
		t.Errorf("domain = %v, ожидали имя %q и activated=true", got, store.Domain)
	}
	if len(resp.GetNodes()) != 12 || len(resp.GetFreeNodes()) != 12 {
		t.Fatalf("nodes/free_nodes = %d/%d, ожидали 12/12", len(resp.GetNodes()), len(resp.GetFreeNodes()))
	}
	assertEnumerateNodes(t, resp.GetNodes(), allocatedFixtureNodes(store))
	assertEnumerateNodes(t, resp.GetFreeNodes(), store.FreeNodes)
	if got := server.Calls()[domainpb.DomainManager_EnumerateNodes_FullMethodName]; got != 1 {
		t.Errorf("EnumerateNodes в Calls = %d, ожидали 1", got)
	}
}

func TestEnumerateNodesStateFromFixture(t *testing.T) {
	e, _ := loadedEnv(t)
	resp, err := domainpb.NewDomainManagerClient(e.conn).EnumerateNodes(withToken(e.login(t).GetTokenValue()), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	stopped := 0
	for _, node := range append(resp.GetNodes(), resp.GetFreeNodes()...) {
		if node.GetState() == domainpb.NodeStateEnum_STOPPED {
			stopped++
		}
		switch node.GetName() {
		case "20000001-0000-4000-8000-000000000000":
			if node.GetState() != domainpb.NodeStateEnum_STARTED {
				t.Errorf("онлайн-узел имеет состояние %v", node.GetState())
			}
		case "20000005-0000-4000-8000-000000000000", "20000028-0000-4000-8000-000000000000",
			"20000017-0000-4000-8000-000000000000", "20000024-0000-4000-8000-000000000000":
			if node.GetState() != domainpb.NodeStateEnum_STOPPED {
				t.Errorf("офлайн-узел %s имеет состояние %v", node.GetName(), node.GetState())
			}
		}
	}
	if stopped != 4 {
		t.Fatalf("узлов STOPPED = %d, want 4", stopped)
	}
}

func TestEnumerateNodesWithoutFixture(t *testing.T) {
	e, _ := newEnvWithOptions(t, fakengp.Options{
		Users: []fakengp.User{testUser}, Password: testPassword, DomainName: "Домен", Nodes: []string{"NODE-A", "NODE-B"},
	})
	client := domainpb.NewDomainManagerClient(e.conn)

	resp, err := client.EnumerateNodes(withToken(e.login(t).GetTokenValue()), &domainpb.EnumerateNodesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.GetDomain(); got.GetName() != "Домен" || got.GetDisplayName() != "Домен" || !got.GetActivated() {
		t.Errorf("domain = %v, ожидали Домен и activated=true", got)
	}
	if len(resp.GetNodes()) != 2 || len(resp.GetFreeNodes()) != 0 {
		t.Fatalf("nodes/free_nodes = %d/%d, ожидали 2/0", len(resp.GetNodes()), len(resp.GetFreeNodes()))
	}
	for i, name := range []string{"NODE-A", "NODE-B"} {
		node := resp.GetNodes()[i]
		if node.GetName() != name || node.GetDisplayName() != name || node.GetState() != domainpb.NodeStateEnum_STARTED {
			t.Errorf("nodes[%d] = %v, ожидали %q и STARTED", i, node, name)
		}
	}
}

func TestEnumerateNodesWithoutToken(t *testing.T) {
	e := newEnv(t)
	client := domainpb.NewDomainManagerClient(e.conn)

	_, err := client.EnumerateNodes(context.Background(), &domainpb.EnumerateNodesRequest{})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("код = %v, ожидали UNAUTHENTICATED; err = %v", status.Code(err), err)
	}
}

func allocatedFixtureNodes(store *fakengp.Store) []fakengp.Unit {
	var nodes []fakengp.Unit
	for _, unit := range store.Units {
		if unit.Kind == "server" && unit.Props["allocated"] == true {
			nodes = append(nodes, unit)
		}
	}
	return nodes
}

func assertEnumerateNodes(t *testing.T, got []*domainpb.Node, want []fakengp.Unit) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("узлов = %d, ожидали %d", len(got), len(want))
	}
	for i, unit := range want {
		node := got[i]
		wantState := domainpb.NodeStateEnum_STARTED
		switch unit.UID {
		case "20000005-0000-4000-8000-000000000000", "20000028-0000-4000-8000-000000000000",
			"20000017-0000-4000-8000-000000000000", "20000024-0000-4000-8000-000000000000":
			wantState = domainpb.NodeStateEnum_STOPPED
		}
		if node.GetName() != unit.UID || node.GetDisplayName() != unit.Name || node.GetState() != wantState {
			t.Errorf("узел %d = %v, ожидали name=%q display_name=%q state=%v", i, node, unit.UID, unit.Name, wantState)
		}
	}
}
