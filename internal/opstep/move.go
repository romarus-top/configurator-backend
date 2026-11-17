package opstep

import (
	"context"
	"encoding/json"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
)

type moveSpec struct {
	ParentID  string         `json:"parentId"`
	Endpoints []string       `json:"endpoints"`
	Params    map[string]any `json:"params"`
}

func parseMove(item oprec.Item) (moveSpec, error) {
	var spec moveSpec
	if err := json.Unmarshal(item.Req, &spec); err != nil {
		return moveSpec{}, err
	}
	return spec, nil
}

func (s *Stepper) prepareMove(ctx context.Context, conn *ngp.Conn, item oprec.Item) (oprun.Prepared, error) {
	if _, err := s.idx.Get(item.TargetID); err == nil {
		return oprun.Prepared{}, nil
	}
	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		return oprun.Prepared{}, err
	}
	for _, node := range nodes {
		if node.Name == item.TargetID || node.UID == item.TargetID {
			if node.State == "STOPPED" || node.State == "CRASHED" {
				result := failResult(item, "SERVER_OFFLINE", nil)
				return oprun.Prepared{Final: &result}, nil
			}
			return oprun.Prepared{}, nil
		}
	}
	result := failResult(item, "NOT_FOUND", nil)
	return oprun.Prepared{Final: &result}, nil
}

func (s *Stepper) execMove(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	spec, err := parseMove(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	desired := spec.ParentID != ""
	if op.RevertOf != nil {
		desired = boolField(item.Undo.Before, "allocated")
	} else if op.RedoOf != nil {
		desired = boolField(item.Undo.After, "allocated")
	} else {
		item.Undo.Before = rawJSON(map[string]any{"allocated": !desired})
		item.Undo.After = rawJSON(map[string]any{"allocated": desired})
	}
	current, err := moveAllocated(ctx, conn, item.TargetID)
	if err != nil {
		return unknownResult(item)
	}
	if current == desired {
		return okResult(item)
	}
	status := ""
	if desired {
		status, err = conn.AddNode(ctx, item.TargetID, spec.Endpoints)
	} else {
		status, err = conn.DropNode(ctx, item.TargetID)
	}
	if err != nil {
		return unknownResult(item)
	}
	if status != "OK" {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": status})
	}
	if op.RevertOf != nil {
		item.Undo.Reverted = true
	}
	return okResult(item)
}

func moveAllocated(ctx context.Context, conn *ngp.Conn, uid string) (bool, error) {
	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		return false, err
	}
	for _, node := range nodes {
		if node.Name == uid || node.UID == uid {
			return node.Allocated, nil
		}
	}
	return false, nil
}

func boolField(raw json.RawMessage, name string) bool {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	value, _ := fields[name].(bool)
	return value
}

func (s *Stepper) resolveMove(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	spec, err := parseMove(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	desired := spec.ParentID != ""
	if op.RevertOf != nil {
		desired = boolField(item.Undo.Before, "allocated")
	} else if op.RedoOf != nil {
		desired = boolField(item.Undo.After, "allocated")
	}
	current, err := moveAllocated(ctx, conn, item.TargetID)
	if err == nil && current == desired {
		return okResult(item)
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}
