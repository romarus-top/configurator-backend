// Пакет opstep исполняет шаги операций через NGP и разбирает их неизвестные исходы.
package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

const defaultResolve = 120 * time.Second

// Stepper реализует oprun.Stepper. Запись операции и аренда остаются у Runner.
type Stepper struct {
	idx     *index.Index
	resolve time.Duration
}

// New создаёт исполнитель шагов над снимком индекса. resolve — срок Q ADR-010.
func New(idx *index.Index, resolve time.Duration) *Stepper {
	if resolve <= 0 {
		resolve = defaultResolve
	}
	return &Stepper{idx: idx, resolve: resolve}
}

// Prepare проверяет состояние узла и сохраняет детей канала для createUnit.
func (s *Stepper) Prepare(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if s.nodeOffline(entry) {
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	if item.Action != "createUnit" || op.RevertOf != nil || op.RedoOf != nil {
		return oprun.Prepared{}, nil
	}
	spec, err := parseCreate(item)
	if err != nil {
		return oprun.Prepared{}, err
	}
	_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
	if err != nil {
		return oprun.Prepared{}, err
	}
	children := detectorChildren(channel)
	before := childUIDs(children)
	if op.RetryOf != nil && len(item.Undo.Before) > 0 {
		var previous []string
		if json.Unmarshal(item.Undo.Before, &previous) == nil {
			matches := matchingChildren(children, previous, spec)
			if len(matches) == 1 {
				result := createdResult(ctx, conn, item, matches[0], true)
				return oprun.Prepared{Final: &result, Before: before}, nil
			}
			if len(matches) > 1 {
				result := failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
				return oprun.Prepared{Final: &result, Before: before}, nil
			}
		}
	}
	return oprun.Prepared{Before: before}, nil
}

func (s *Stepper) nodeOffline(entry index.Entry) bool {
	serverID, _ := entry.Properties["serverId"].(string)
	if serverID == "" {
		return false
	}
	server, err := s.idx.Get(serverID)
	return err == nil && server.Status.Link == "offline"
}

// Exec выполняет новый шаг, откат или повтор.
func (s *Stepper) Exec(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, p oprun.Prepared) oprun.StepResult {
	if op.RevertOf != nil {
		return s.execRevert(ctx, conn, op, item, p)
	}
	if op.RedoOf != nil {
		return s.execRedo(ctx, conn, op, item, p)
	}
	switch item.Action {
	case "patch":
		return s.execPatch(ctx, conn, op, item, false)
	case "folders":
		return s.execFolders(ctx, conn, item)
	case "createUnit":
		return s.execCreate(ctx, conn, item, p)
	case "removed":
		return s.execRevertCreated(ctx, conn, item)
	default:
		return failResult(item, "NOT_SUPPORTED", map[string]any{"reason": item.Action})
	}
}

// Resolve разбирает intent по ADR-010, п. 5. Ожидание не блокирует горутину.
func (s *Stepper) Resolve(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time) (result oprun.StepResult) {
	defer func() {
		if result.Unknown || result.Reexec {
			return
		}
		if result.Item.State == "fail" {
			result.Hold = true
		}
		if result.Item.State == "ok" && (item.Action == "removed" || (item.Action == "createUnit" && op.RevertOf != nil)) {
			result.Hold = true
		}
	}()
	waitUntil := intent.At.Add(s.resolve)
	if op.RevertOf != nil && item.Action == "createUnit" {
		return s.resolveRemoved(ctx, conn, op, item, intent, now, waitUntil)
	}
	switch item.Action {
	case "patch":
		return s.resolvePatch(ctx, conn, op, item, intent, now, waitUntil)
	case "folders":
		return s.resolveFolders(ctx, conn, item, intent, now, waitUntil)
	case "createUnit":
		return s.resolveCreate(ctx, conn, item, intent, now, waitUntil)
	case "removed":
		return s.resolveRemoved(ctx, conn, op, item, intent, now, waitUntil)
	default:
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
}

func okResult(item oprec.Item) oprun.StepResult {
	item.State = "ok"
	item.Code = nil
	item.Params = nil
	return oprun.StepResult{Item: item}
}

func failResult(item oprec.Item, code string, params map[string]any) oprun.StepResult {
	item.State = "fail"
	item.Code = &code
	item.Params = params
	return oprun.StepResult{Item: item}
}

func waitResult(item oprec.Item, until time.Time) oprun.StepResult {
	return oprun.StepResult{Item: item, Unknown: true, WaitUntil: until}
}

func unknownResult(item oprec.Item) oprun.StepResult {
	return oprun.StepResult{Item: item, Unknown: true}
}

func reexecResult() oprun.StepResult {
	return oprun.StepResult{Reexec: true}
}

func rawJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	return data
}

func unitRelease(ctx context.Context, conn *ngp.Conn, uid string, bump bool) map[string]oprec.UnitUpdate {
	records, err := unitver.New(unitver.Options{}).ReadKeys(ctx, conn, []string{uid})
	if err != nil {
		return nil
	}
	record, ok := records[uid]
	if !ok {
		return nil
	}
	return map[string]oprec.UnitUpdate{uid: {
		Record: record, Update: unitver.Update{Bump: bump}, Release: true,
	}}
}

func versionNext(record unitver.Record) string {
	if record.Epoch == "" || record.N < 1 {
		return ""
	}
	record.N++
	return unitver.Version(record)
}

func isContextError(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded)
}

func unsupported(item oprec.Item, reason string) oprun.StepResult {
	return failResult(item, "NOT_SUPPORTED", map[string]any{"reason": reason})
}

func missingParent(item oprec.Item) error {
	return fmt.Errorf("opstep: родитель %s шага %d не найден", item.TargetID, item.Index)
}
