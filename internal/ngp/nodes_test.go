package ngp_test

import (
	"context"
	"errors"
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/problem"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func TestAdapterFreeNodes(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	nodes, err := conn.FreeNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	store, err := fakengp.LoadFixture(data.OneDomain, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != len(store.FreeNodes) || len(nodes) != 12 {
		t.Fatalf("свободных узлов = %d, ожидали 12", len(nodes))
	}
	for i, unit := range store.FreeNodes {
		if nodes[i].Name != unit.UID || nodes[i].DisplayName != unit.Name {
			t.Errorf("nodes[%d] = %+v, ожидали name=%q display_name=%q", i, nodes[i], unit.UID, unit.Name)
		}
	}
}

func TestAdapterEnumerateNodesReadsState(t *testing.T) {
	conn, _, ctx := startAdapterFake(t, nil, fakengp.Options{})

	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 24 {
		t.Fatalf("EnumerateNodes вернул %d узлов, ожидали 24", len(nodes))
	}
	// Набор one-domain: 4 сервера со status.link=offline поддельный NGP отдаёт STOPPED (задача F2).
	allocated, stopped := 0, 0
	for _, node := range nodes {
		if node.UID == "" || (node.State != "STARTED" && node.State != "STOPPED") {
			t.Errorf("узел = %+v, ожидали UID и STARTED или STOPPED", node)
		}
		if node.State == "STOPPED" {
			stopped++
		}
		if node.Allocated {
			allocated++
		}
	}
	if allocated != 12 {
		t.Errorf("выделенных узлов = %d, ожидали 12", allocated)
	}
	if stopped != 4 {
		t.Errorf("остановленных узлов = %d, ожидали 4", stopped)
	}
}

func TestAdapterFreeNodesError(t *testing.T) {
	conn, _, _ := startAdapterFake(t, nil, fakengp.Options{})

	_, err := conn.FreeNodes(ngp.WithToken(context.Background(), "invalid-token"))
	var p *problem.Problem
	if !errors.As(err, &p) {
		t.Fatalf("err = %T %v, ожидали *problem.Problem", err, err)
	}
	if p.Status != 401 || p.Code != problem.CodeUnauthorized {
		t.Errorf("Problem = %+v, ожидали 401 UNAUTHORIZED", p)
	}
}
