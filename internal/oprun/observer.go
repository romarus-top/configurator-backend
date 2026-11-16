package oprun

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/sse"
)

// LocalOperations отличает операции, уже опубликованные исполнителем этого экземпляра.
type LocalOperations struct {
	mu  sync.Mutex
	ids map[string]bool
}

func NewLocalOperations() *LocalOperations {
	return &LocalOperations{ids: map[string]bool{}}
}

func (l *LocalOperations) Mark(id string) {
	l.mu.Lock()
	l.ids[id] = true
	l.mu.Unlock()
}

func (l *LocalOperations) Has(id string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ids[id]
}

type localPublisher struct {
	base  ChangePublisher
	local *LocalOperations
}

// NewLocalPublisher помечает события своего исполнителя, чтобы опрос не повторял их.
func NewLocalPublisher(base ChangePublisher, local *LocalOperations) ChangePublisher {
	return localPublisher{base: base, local: local}
}

func (p localPublisher) PublishAll(message sse.Message) {
	if id, _ := message["entityId"].(string); id != "" {
		p.local.Mark(id)
	}
	if p.base != nil {
		p.base.PublishAll(message)
	}
}

// Observer публикует ход операций других экземпляров по опросу ops/.
type Observer struct {
	Sessions  Sessions
	KV        oprec.KV
	Records   *oprec.Store
	Publisher ChangePublisher
	Local     *LocalOperations

	mu       sync.Mutex
	seen     map[string]map[int]string
	finished map[string]bool
}

// Poll выполняет один проход и выпускает по одному progress на новый итог шага.
func (o *Observer) Poll(ctx context.Context) error {
	var records []ngp.KVRecord
	err := o.Sessions.Do(ctx, func(ctx context.Context, _ ngp.Session) error {
		var err error
		records, err = o.KV.KVGet(ctx, nil, false)
		return err
	})
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.seen == nil {
		o.seen = map[string]map[int]string{}
		o.finished = map[string]bool{}
	}
	for _, record := range records {
		if !strings.HasPrefix(record.Key, oprec.OpPrefix) || record.Revision == "" {
			continue
		}
		var op oprec.Op
		if err := json.Unmarshal(record.Value, &op); err != nil {
			return fmt.Errorf("oprun: наблюдение %s: %w", record.Key, err)
		}
		if o.Local != nil && o.Local.Has(op.ID) {
			continue
		}
		states := o.seen[op.ID]
		if states == nil {
			states = map[int]string{}
			o.seen[op.ID] = states
		}
		for _, item := range op.Items {
			if !terminalItem(item.State) || states[item.Index] == item.State {
				continue
			}
			previous := states[item.Index]
			states[item.Index] = item.State
			if item.State == "cancel" && (previous == "" || previous == "wait") {
				continue
			}
			if previous == "ok" || previous == "fail" || previous == "cancel" {
				continue
			}
			o.publishProgress(op, item)
		}
		if op.State == "done" && !o.finished[op.ID] {
			o.finished[op.ID] = true
			o.publishFinished(op)
		}
	}
	return nil
}

func terminalItem(state string) bool {
	return state == "ok" || state == "fail" || state == "cancel"
}

func (o *Observer) publishProgress(op oprec.Op, item oprec.Item) {
	if o.Publisher == nil {
		return
	}
	done := 0
	for _, current := range op.Items {
		if current.Index <= item.Index && terminalItem(current.State) {
			done++
		}
	}
	o.Publisher.PublishAll(sse.Message{
		"type": "operation.progress", "kind": "operation", "entityId": op.ID,
		"payload": map[string]any{"item": item, "done": done, "total": len(op.Items)},
	})
}

func (o *Observer) publishFinished(op oprec.Op) {
	if o.Publisher == nil {
		return
	}
	o.Publisher.PublishAll(sse.Message{
		"type": "operation.finished", "kind": "operation", "entityId": op.ID,
		"payload": map[string]any{
			"state": op.State, "ok": countItems(op.Items, "ok"),
			"failed": countItems(op.Items, "fail"), "cancelled": countItems(op.Items, "cancel"),
		},
	})
}
