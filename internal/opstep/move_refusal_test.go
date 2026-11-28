package opstep_test

import (
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/tests/fakengp"
	"github.com/romarus-top/configurator-backend/tests/fakengp/data"
)

func freeNodeName(t *testing.T, e *stepEnv) string {
	t.Helper()
	nodes, err := e.conn.EnumerateNodes(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range nodes {
		if !node.Allocated {
			return node.Name
		}
	}
	t.Fatalf("в наборе нет свободного узла: %+v", nodes)
	return ""
}

// Д1-3, В-В3: без права управлять доменом AddNode — gRPC PERMISSION_DENIED; шаг сразу отказывает
// PERMISSION_DENIED, а не уходит в неизвестный исход.
func TestMoveAddNodePermissionDeniedFails(t *testing.T) {
	e := newStepEnvNode(t, data.OneDomain, fakengp.Options{NoDomainManage: true}, "")
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": stepDomainID(t, e)}), freeNodeName(t, e))
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "PERMISSION_DENIED")
	if result.Unknown {
		t.Fatalf("отказ по праву — неизвестный исход: %+v", result)
	}
}

// Д1-3, В-В3: неизвестное имя узла без адресов — INVALID_ARGUMENT «Unknown endpoints»;
// шаг отказывает VALIDATION_FAILED на поле endpoints.
func TestMoveAddNodeUnknownEndpointsFails(t *testing.T) {
	e := newStepEnvNode(t, data.OneDomain, fakengp.Options{}, "")
	item := withItemTarget(stepItem(t, "move", map[string]any{"parentId": stepDomainID(t, e)}), "NoSuchNode")
	result := e.stepper(time.Second).Exec(e.ctx, e.conn, stepOp(item), item, oprun.Prepared{})
	assertStepCode(t, result, "fail", "VALIDATION_FAILED")
	if result.Unknown || result.Item.Params["field"] != "/endpoints" {
		t.Fatalf("отказ по адресам: %+v", result)
	}
}
