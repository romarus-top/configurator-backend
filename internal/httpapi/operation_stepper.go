package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/opstep"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

// OperationStepper выбирает снимок индекса операции и подставляет секреты только из памяти запроса.
type OperationStepper struct {
	resolve  time.Duration
	Source   IndexSource
	Records  *oprec.Store
	mu       sync.RWMutex
	byOp     map[string]*index.Index
	byActor  map[string]*index.Index
	secrets  map[string]map[int]json.RawMessage
	sessions map[string]ngp.Session
}

func NewOperationStepper(resolve time.Duration) *OperationStepper {
	return &OperationStepper{
		resolve: resolve, byOp: map[string]*index.Index{}, byActor: map[string]*index.Index{},
		secrets: map[string]map[int]json.RawMessage{}, sessions: map[string]ngp.Session{},
	}
}

func (s *OperationStepper) Register(op oprec.Op, idx *index.Index, secrets map[int]json.RawMessage, session ngp.Session) {
	s.mu.Lock()
	s.byOp[op.ID] = idx
	s.byActor[op.Actor] = idx
	s.sessions[op.ID] = session
	if len(secrets) > 0 {
		s.secrets[op.ID] = secrets
	}
	s.mu.Unlock()
}

func (s *OperationStepper) stepper(op oprec.Op) (*opstep.Stepper, error) {
	s.mu.RLock()
	idx := s.byOp[op.ID]
	if idx == nil {
		idx = s.byActor[op.Actor]
	}
	s.mu.RUnlock()
	if idx == nil {
		return nil, errors.New("httpapi: индекс операции не зарегистрирован")
	}
	return opstep.New(idx, s.resolve), nil
}

func (s *OperationStepper) item(op oprec.Op, item oprec.Item) oprec.Item {
	s.mu.RLock()
	secret := s.secrets[op.ID][item.Index]
	s.mu.RUnlock()
	if len(secret) > 0 {
		item.Req = secret
	}
	return item
}

func (s *OperationStepper) Prepare(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	stepper, err := s.stepper(op)
	if err != nil {
		return oprun.Prepared{}, err
	}
	return stepper.Prepare(ctx, conn, op, s.item(op, item))
}

func (s *OperationStepper) Exec(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	stepper, err := s.stepper(op)
	if err != nil {
		return oprun.StepResult{Item: item, Unknown: true}
	}
	result := stepper.Exec(ctx, conn, op, s.item(op, item), prepared)
	if result.Item.State == "ok" && (item.Action == "patch" || item.Action == "folders" || item.Action == "createUnit" || item.Action == "removed") {
		if err := s.refreshCreated(ctx, conn, op); err != nil {
			slog.Warn("индекс после создания детектора не обновлён", "operation_id", op.ID, "error", err)
			result.Unknown = true
		}
	}
	return result
}

func (s *OperationStepper) refreshCreated(ctx context.Context, conn *ngp.Conn, op oprec.Op) error {
	s.mu.RLock()
	previous := s.byOp[op.ID]
	s.mu.RUnlock()
	versions := unitver.New(unitver.Options{OpLookup: s.Records})
	updated, err := index.BuildVersioned(ctx, conn, conn, versions, previous)
	if err != nil {
		return err
	}
	s.mu.RLock()
	session := s.sessions[op.ID]
	s.mu.RUnlock()
	if updater, ok := s.Source.(IndexUpdater); ok {
		_, _, err := updater.Update(ctx, session, func(*index.Index) *index.Index {
			return updated
		})
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.byOp[op.ID] = updated
	s.byActor[op.Actor] = updated
	s.mu.Unlock()
	return nil
}

func (s *OperationStepper) Resolve(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time) oprun.StepResult {
	stepper, err := s.stepper(op)
	if err != nil {
		return oprun.StepResult{Item: item, Unknown: true}
	}
	return stepper.Resolve(ctx, conn, op, s.item(op, item), intent, now)
}
