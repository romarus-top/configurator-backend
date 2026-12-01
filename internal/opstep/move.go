package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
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
	if entry, err := s.idx.Get(item.TargetID); err == nil && entry.Kind == "folder" {
		return s.execMoveFolder(ctx, conn, op, item, entry)
	}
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
// домен — шаг fail NOT_FOUND (../consolem/tests/api-domains.js:188-191), не свой домен — PARENT_MISMATCH.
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
	if entry, err := s.idx.Get(item.TargetID); err == nil && entry.Kind == "folder" {
		return s.resolveMoveFolder(ctx, conn, op, item, entry, now, waitUntil)
	}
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

func (s *Stepper) execMoveFolder(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry) oprun.StepResult {
	spec, err := parseMove(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	desired := s.moveFolderDesired(spec, op, item)
	if result, refused := s.checkFolderMoveParent(item, entry, desired); refused {
		return result
	}
	groups, err := conn.ListGroups(ctx)
	if err != nil {
		return unknownResult(item)
	}
	group, found := findFolderGroup(groups, entry.NGPUID)
	if !found {
		return failResult(item, "NOT_FOUND", nil)
	}
	// Текущего родителя судим по группам NGP, а не по индексу экземпляра: индекс ещё может не знать
	// перенос, сделанный другим экземпляром долю секунды назад (А6-4). Родитель, которого нет в
	// индексе (новая папка другого экземпляра), — запасной вариант: родитель из индекса.
	current, known := s.folderParentFromNGP(group.parent)
	if !known {
		current = entry.ParentID
	}
	if op.RevertOf == nil && op.RedoOf == nil {
		item.Undo.Before = rawJSON(map[string]any{"parentId": nullableFolderParent(current)})
		item.Undo.After = rawJSON(map[string]any{"parentId": nullableFolderParent(desired)})
	} else {
		expected := stringField(item.Undo.After, "parentId")
		if op.RedoOf != nil {
			expected = stringField(item.Undo.Before, "parentId")
		}
		if current != expected {
			return failResult(item, "VERSION_MISMATCH", nil)
		}
	}
	if current == desired {
		if op.RevertOf != nil {
			item.Undo.Reverted = true
		}
		return okResult(item)
	}
	parentID := desired
	if desired != "" {
		parent, err := s.idx.Get(desired)
		if err != nil {
			return failResult(item, "NOT_FOUND", map[string]any{"field": "/parentId"})
		}
		parentID = parent.NGPUID
	}
	// Индекс операции закреплён при регистрации и не видит переносов других экземпляров (А6-1).
	// Цикл проверяем ещё раз по только что прочитанным группам: NGP отвечает на цикл INTERNAL,
	// и без этой проверки шаг считал бы отказ неизвестным исходом и повторял ChangeGroups.
	if ngpGroupCycle(groups, entry.NGPUID, parentID) {
		return failResult(item, "PARENT_MISMATCH", map[string]any{"field": "/parentId"})
	}
	if err := conn.ChangeGroup(ctx, ngp.Group{UID: entry.NGPUID, Name: group.name, Description: group.description, ParentID: parentID}); err != nil {
		var p *problem.Problem
		if errors.As(err, &p) && p.Code == problem.CodePermissionDenied {
			return failResult(item, problem.CodePermissionDenied, nil)
		}
		return unknownResult(item)
	}
	if op.RevertOf != nil {
		item.Undo.Reverted = true
	}
	return okResult(item)
}

func (s *Stepper) moveFolderDesired(spec moveSpec, op oprec.Op, item oprec.Item) string {
	if op.RevertOf != nil {
		return stringField(item.Undo.Before, "parentId")
	}
	if op.RedoOf != nil {
		return stringField(item.Undo.After, "parentId")
	}
	return spec.ParentID
}

func (s *Stepper) checkFolderMoveParent(item oprec.Item, entry index.Entry, parentID string) (oprun.StepResult, bool) {
	if s.entryOffline(entry) {
		return failResult(item, "SERVER_OFFLINE", nil), true
	}
	if parentID == "" {
		return oprun.StepResult{}, false
	}
	parent, err := s.idx.Get(parentID)
	if err != nil {
		return failResult(item, "NOT_FOUND", map[string]any{"field": "/parentId"}), true
	}
	if parent.DomainID != entry.DomainID {
		return failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/parentId"}), true
	}
	if parent.Kind != "folder" {
		return failResult(item, "PARENT_MISMATCH", map[string]any{"field": "/parentId"}), true
	}
	for current := parent; ; {
		if current.UID == entry.UID {
			return failResult(item, "PARENT_MISMATCH", map[string]any{"field": "/parentId"}), true
		}
		if current.ParentID == "" {
			break
		}
		current, err = s.idx.Get(current.ParentID)
		if err != nil {
			break
		}
	}
	return oprun.StepResult{}, false
}

type folderGroupState struct {
	name, description, parent string
}

func findFolderGroup(groups []ngp.Group, ngpUID string) (folderGroupState, bool) {
	for _, group := range groups {
		if group.UID == ngpUID {
			return folderGroupState{name: group.Name, description: group.Description, parent: group.ParentID}, true
		}
	}
	return folderGroupState{}, false
}

// ngpGroupCycle сообщает, что группа ngpParent — сама ngpUID или её потомок в наборе NGP groups.
func ngpGroupCycle(groups []ngp.Group, ngpUID, ngpParent string) bool {
	parents := make(map[string]string, len(groups))
	for _, group := range groups {
		parents[group.UID] = group.ParentID
	}
	for current, steps := ngpParent, 0; current != "" && steps <= len(groups); steps++ {
		if current == ngpUID {
			return true
		}
		current = parents[current]
	}
	return false
}

func (s *Stepper) folderExternalParent(ngpParent string) string {
	parent, _ := s.folderParentFromNGP(ngpParent)
	return parent
}

// folderParentFromNGP переводит родителя группы NGP во внешний uid папки; known=false — родитель
// есть в NGP, но не папка индекса.
func (s *Stepper) folderParentFromNGP(ngpParent string) (uid string, known bool) {
	if ngpParent == "" {
		return "", true
	}
	if parent, ok := s.idx.ByNGP(ngpParent); ok && parent.Kind == "folder" {
		return parent.UID, true
	}
	return "", false
}

func (s *Stepper) resolveMoveFolder(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry, now, waitUntil time.Time) oprun.StepResult {
	spec, err := parseMove(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	desired := s.moveFolderDesired(spec, op, item)
	groups, err := conn.ListGroups(ctx)
	if err == nil {
		group, found := findFolderGroup(groups, entry.NGPUID)
		if found && s.folderExternalParent(group.parent) == desired {
			if op.RevertOf != nil {
				item.Undo.Reverted = true
			}
			return okResult(item)
		}
		// Папка не у нужного родителя, а нужный родитель уже её потомок: NGP цикл не примет,
		// исход окончательный — не ждём срока и не повторяем шаг (А6-1).
		if found && desired != "" {
			if parent, err := s.idx.Get(desired); err == nil && ngpGroupCycle(groups, entry.NGPUID, parent.NGPUID) {
				return failResult(item, "PARENT_MISMATCH", map[string]any{"field": "/parentId"})
			}
		}
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

func nullableFolderParent(uid string) any {
	if uid == "" {
		return nil
	}
	return uid
}

func stringField(raw json.RawMessage, name string) string {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil {
		return ""
	}
	value, _ := fields[name].(string)
	return value
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
