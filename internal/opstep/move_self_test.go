package opstep_test

import (
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

// Бакенд жёстко связан со своим узлом NGP (решение владельца 2026-11-24, Г-10): исключить этот узел из
// домена — отрезать бакенд от NGP. Шаг отказывает 409 SELF_LOCKOUT и DropNode не вызывает.
func TestMoveRefusesToExcludeOwnNode(t *testing.T) {
	probe := newStepEnv(t)
	own, other := "", ""
	nodes, err := probe.conn.EnumerateNodes(probe.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if !node.Allocated {
			continue
		}
		if own == "" {
			own = node.Name
		} else if other == "" {
			other = node.Name
		}
	}
	if own == "" || other == "" {
		t.Fatalf("в наборе нужны два распределённых узла: %+v", nodes)
	}

	e := newStepEnvNode(t, data.OneDomain, fakengp.Options{}, own)
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": nil}), own)
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "SELF_LOCKOUT")
	after, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range after {
		if node.Name == own && !node.Allocated {
			t.Fatalf("свой узел %s исключён из домена после отказа", own)
		}
	}

	item = withItemTarget(stepItem(t, "move", map[string]any{"parentId": nil}), other)
	result = e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "ok", "")
}
