package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/problem"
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
	if op.RevertOf == nil && op.RedoOf == nil && spec.ParentID != "" {
		if result, refused := s.checkMoveParent(item, spec.ParentID); refused {
			return result
		}
	}
	key := s.moveNodeKey(item.TargetID)
	current, found, name, err := findNode(ctx, conn, key)
	if err != nil {
		return unknownResult(item)
	}
	if !found {
		name = key
	}
	if current == desired {
		return okResult(item)
	}
	// Бакенд жёстко связан со своим узлом NGP: исключённый узел перестаёт принимать вход бакенда
	// (на стенде — до перезапуска NGP, Г-10). Отказ — как защита от самоблокировки у учёток.
	if !desired && conn.Node() != "" && name == conn.Node() {
		return failResult(item, "SELF_LOCKOUT", map[string]any{"node": name})
	}
	status := ""
	if desired {
		status, err = conn.AddNode(ctx, name, spec.Endpoints)
	} else {
		status, err = conn.DropNode(ctx, name)
	}
	if err != nil {
		// В-В3: точный отказ NGP (право домена, адреса узла) не ждёт разбора — запись не началась.
		var p *problem.Problem
		if errors.As(err, &p) {
			switch p.Code {
			case problem.CodePermissionDenied:
				return failResult(item, problem.CodePermissionDenied, nil)
			case problem.CodeValidationFailed:
				return failResult(item, problem.CodeValidationFailed, map[string]any{"field": p.Field})
			}
		}
		return unknownResult(item)
	}
	if status != "OK" {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": status})
	}
	if err := waitNodeVisible(ctx, conn, name, desired); err != nil {
		// NGP принял запись, узел ещё в переходе: разбор проверит его через moveRecheck,
		// а не через всё окно Resolve (на стенде переход после AddNode бывал дольше 8 с).
		result := unknownResult(item)
		result.WaitUntil = time.Now().Add(moveRecheck)
		return result
	}
	if op.RevertOf != nil {
		item.Undo.Reverted = true
	}
	return okResult(item)
}

// moveAllocated сообщает, входит ли узел в домен и виден ли он в EnumerateNodes вообще.
func moveAllocated(ctx context.Context, conn *ngp.Conn, uid string) (allocated, found bool, err error) {
	allocated, found, _, err = findNode(ctx, conn, uid)
	return allocated, found, err
}

// findNode ищет узел в EnumerateNodes по имени или uid NGP и возвращает его членство и имя.
func findNode(ctx context.Context, conn *ngp.Conn, key string) (allocated, found bool, name string, err error) {
	nodes, err := conn.EnumerateNodes(ctx)
	if err != nil {
		return false, false, "", err
	}
	for _, node := range nodes {
		if node.Name == key || node.UID == key {
			return node.Allocated, true, node.Name, nil
		}
	}
	return false, false, "", nil
}

// moveNodeKey переводит цель шага move в ключ узла EnumerateNodes. Шаг POST /operations несёт внешний
// uid сервера — его видит WebUI в targetId (ПО-1); шаг moveUnit несёт уже имя узла NGP.
func (s *Stepper) moveNodeKey(target string) string {
	if s.idx != nil {
		if entry, err := s.idx.Get(target); err == nil && entry.Kind == "server" && entry.NGPUID != "" {
			return entry.NGPUID
		}
	}
	return target
}

// checkMoveParent проверяет домен приёма, как moveUnit (internal/httpapi/units_write.go): неизвестный
// домен — шаг fail NOT_FOUND (../consolem/tests/api-domains.js:160-163), не свой домен — PARENT_MISMATCH.
// Цель, которой нет в индексе (шаг moveUnit с именем узла, записанный до правки занятости), домен уже
// проверил moveUnit.
func (s *Stepper) checkMoveParent(item oprec.Item, parentID string) (oprun.StepResult, bool) {
	if s.idx == nil {
		return oprun.StepResult{}, false
	}
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return oprun.StepResult{}, false
	}
	parent, err := s.idx.Get(parentID)
	if err != nil || parent.Kind != "domain" {
		return failResult(item, "NOT_FOUND", map[string]any{"field": "/move"}), true
	}
	if entry.DomainID != parent.UID {
		return failResult(item, "PARENT_MISMATCH", map[string]any{"field": "/move"}), true
	}
	return oprun.StepResult{}, false
}

const (
	// moveVisiblePoll — шаг опроса EnumerateNodes после AddNode/DropNode внутри вызова.
	moveVisiblePoll = 100 * time.Millisecond
	// moveRecheck — через сколько разбор снова смотрит на узел, который ещё в переходе.
	moveRecheck = 2 * time.Second
)

// waitNodeVisible ждёт, пока узел снова появится в EnumerateNodes с нужным allocated.
// Стенд (Г-1, волна С2): AddNode отвечает OK, а EnumerateNodes и корень ListUnits от 0,1 до 18+ с
// не знают узла; после DropNode — 0,1–2,7 с. Пересборка индекса после шага в этом окне теряет сервер, и
// moveUnit отвечал 503 «объект не найден» при выполненной записи. Срок — срок вызова шага.
func waitNodeVisible(ctx context.Context, conn *ngp.Conn, uid string, desired bool) error {
	ticker := time.NewTicker(moveVisiblePoll)
	defer ticker.Stop()
	started := time.Now()
	for polls := 1; ; polls++ {
		allocated, found, err := moveAllocated(ctx, conn, uid)
		if err == nil && found && allocated == desired {
			slog.Info("узел виден после смены членства", "node", uid, "allocated", desired,
				"wait_ms", time.Since(started).Milliseconds(), "polls", polls)
			return nil
		}
		select {
		case <-ctx.Done():
			slog.Warn("узел не стал виден после смены членства за срок вызова", "node", uid, "allocated", desired,
				"wait_ms", time.Since(started).Milliseconds(), "polls", polls, "found", found, "last_allocated", allocated, "error", err)
			return ctx.Err()
		case <-ticker.C:
		}
	}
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
	current, found, err := moveAllocated(ctx, conn, s.moveNodeKey(item.TargetID))
	if err == nil && found && current == desired {
		return okResult(item)
	}
	if now.Before(waitUntil) {
		// Узла нет в EnumerateNodes — он в переходе после AddNode/DropNode (Г-1): смотрим снова скоро.
		if err == nil && !found {
			return waitResult(item, minTime(now.Add(moveRecheck), waitUntil))
		}
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
