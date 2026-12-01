package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitid"
	"configurator-backend/internal/unitver"
)

type deleteIntent struct {
	UID     string   `json:"uid"`
	Type    string   `json:"type"`
	Deleted []string `json:"deleted"`
	// Erase — стереть файлы томов (контракт: без keepFiles файлы удаляются, vms.volume/1 1.6,
	// vms.archive/1 1.2). Volumes — тома хранилища в NGP: со стиранием NGP удаляет хранилище только
	// без томов (ACR-85002, стенд-2.1-пробы.md:151), поэтому шаг снимает их по одному до хранилища.
	Erase   bool     `json:"erase,omitempty"`
	Volumes []string `json:"volumes,omitempty"`
}

// keepFilesKinds — виды, которые объявляют deleteOptions.keepFiles
// (../consolem/api/profiles/vms.volume.md:56, vms.archive.md:29).
var keepFilesKinds = map[string]bool{"volume": true, "archive.local": true, "archive.network": true, "archive.cloud": true}

// DeleteParams проверяет параметры удаления вида. field — имя первого незнакомого параметра или
// keepFiles не boolean; пусто — параметры верны. Без deleteOptions незнаком любой параметр
// (../consolem/api/BACKEND.md:165).
func DeleteParams(kind string, params map[string]any) (keepFiles bool, field string) {
	for _, name := range slices.Sorted(maps.Keys(params)) {
		if name != "keepFiles" || !keepFilesKinds[kind] {
			return false, name
		}
		value, ok := params[name].(bool)
		if !ok {
			return false, name
		}
		keepFiles = value
	}
	return keepFiles, ""
}

func (s *Stepper) prepareDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	if op.RevertOf != nil {
		return oprun.Prepared{}, nil
	}
	var params map[string]any
	if len(item.Req) > 0 {
		if err := json.Unmarshal(item.Req, &params); err != nil {
			return oprun.Prepared{}, fmt.Errorf("opstep: параметры удаления: %w", err)
		}
	}
	entry, err := s.idx.Get(item.TargetID)
	keepFiles, field := DeleteParams(entry.Kind, params)
	if field != "" {
		result := failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/params/" + field})
		return oprun.Prepared{Final: &result}, nil
	}
	if err != nil {
		result := okResult(item)
		return oprun.Prepared{Final: &result}, nil
	}
	if entry.Kind == "volume" && s.lastVolume(op, item, entry) {
		result := failResult(item, "LAST_VOLUME", map[string]any{"field": "/uid"})
		return oprun.Prepared{Final: &result}, nil
	}
	if entry.Kind == "stream" {
		streamID, _ := entry.Properties["streamId"].(string)
		if entry.Order <= 1 || streamID == "main" || streamID == "0" {
			result := failResult(item, "NOT_SUPPORTED", map[string]any{"field": "/properties/streamId"})
			return oprun.Prepared{Final: &result}, nil
		}
		if camera, getErr := s.idx.Get(entry.ParentID); getErr == nil {
			recorded, readErr := s.recordedStream(ctx, conn, camera)
			if readErr != nil {
				return oprun.Prepared{}, readErr
			}
			if recorded == streamID {
				result := failResult(item, "VALIDATION_FAILED", map[string]any{"field": "/properties/stream"})
				return oprun.Prepared{Final: &result}, nil
			}
		}
	}
	if s.entryOffline(entry) {
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	deleted := s.subtree(item.TargetID)
	rootUID := entry.NGPUID
	if entry.WriteUID != "" {
		rootUID = entry.WriteUID
	}
	if entry.Kind == "stream" && entry.WriteUID == "" {
		_, channel, readErr := s.freshChannel(ctx, conn, entry.ParentID)
		if readErr != nil {
			return oprun.Prepared{}, readErr
		}
		position := -1
		for _, child := range channel.Children {
			if child.Type == "Streaming" {
				position++
			}
			if child.Type == "Streaming" && (position == entry.Order-1 || child.AccessPoint == entry.NGPUID || extid.FromNGP(child.UID) == item.TargetID || child.DisplayID == entry.Properties["streamId"] || child.Properties["streamId"] == entry.Properties["streamId"]) {
				rootUID = child.UID
				break
			}
		}
	}
	rootType := ngpTypeForDelete(entry.Kind)
	if entry.Kind == "camera" {
		read, err := s.readCamera(ctx, conn, item.TargetID)
		if errors.Is(err, index.ErrNotFound) {
			result := okResult(item)
			return oprun.Prepared{Final: &result}, nil
		}
		if err != nil {
			return oprun.Prepared{}, err
		}
		rootUID = read.fresh.DeviceUID
		_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
		if err != nil {
			return oprun.Prepared{}, err
		}
		seen := map[string]bool{}
		for _, uid := range deleted {
			seen[uid] = true
		}
		for _, detector := range detectorChildren(channel) {
			uid := extid.FromNGP(detector.UID)
			if !seen[uid] {
				deleted = append(deleted, uid)
				seen[uid] = true
			}
		}
	}
	versions := unitver.New(unitver.Options{OpLookup: oprec.New()})
	records, err := versions.Read(ctx, conn)
	if err != nil {
		return oprun.Prepared{}, err
	}
	for _, uid := range deleted {
		record, ok := records[uid]
		if !ok || record.Pending == nil || record.Pending.Owner == "op/"+op.ID {
			continue
		}
		busy := versions.State(record, "") == unitver.PendingActive
		if !busy {
			busy, err = versions.OpBusy(ctx, conn, record, uid)
			if err != nil {
				return oprun.Prepared{}, err
			}
		}
		if busy {
			result := failResult(item, "BUSY", map[string]any{"targetId": uid})
			return oprun.Prepared{Final: &result}, nil
		}
	}
	intent := deleteIntent{UID: rootUID, Type: rootType, Deleted: deleted}
	if rootType == "ArchiveVolume" || rootType == "MultimediaStorage" {
		intent.Erase = !keepFiles
	}
	if rootType == "MultimediaStorage" && intent.Erase {
		for _, uid := range deleted {
			if child, getErr := s.idx.Get(uid); getErr == nil && child.Kind == "volume" && child.NGPUID != "" {
				intent.Volumes = append(intent.Volumes, child.NGPUID)
			}
		}
	}
	exists, err := s.deleteExists(ctx, conn, item, intent)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if !exists {
		result := okResult(item)
		return oprun.Prepared{Final: &result}, nil
	}
	return oprun.Prepared{Before: []string{string(rawJSON(intent))}}, nil
}

// recordedStream — поток, который пишет основной архив камеры, по свежей привязке ArchiveContext из NGP
// (ADR-024, симптом 5: правка поля stream на другом экземпляре ещё не дошла до индекса). Свежее чтение
// камеры (readCamera) поля архива берёт из индекса (index.withArchiveFields), поэтому привязку шаг читает
// сам, прямым uid (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:837-858); stream_index — DisplayId
// записываемого потока (там же, :650-660). Основной архив и его uid —
// из индекса: новую привязку к другому хранилищу шаг не увидит. Привязки нет в ответе (снята или нет
// права FEATURE_ACCESS_ARCHIVES_SETUP) — остаётся значение индекса: лишний отказ безопаснее удаления
// записываемого потока.
func (s *Stepper) recordedStream(ctx context.Context, conn *ngp.Conn, camera index.Entry) (any, error) {
	indexed := camera.Properties["stream"]
	if len(camera.Archives) == 0 {
		return indexed, nil
	}
	archive, err := s.idx.Get(camera.Archives[0])
	if err != nil {
		return indexed, nil
	}
	source, ok := kinds.Source("camera", "stream")
	if !ok {
		return indexed, nil
	}
	uid := ngp.ArchiveContextUID(archive.NGPUID, camera.NGPUID)
	units, _, unreachable, err := conn.ListUnitsStream(ctx, []string{uid}, 0x1)
	if err != nil {
		return nil, fmt.Errorf("opstep: чтение привязки записи: %w", err)
	}
	if len(unreachable) > 0 {
		return nil, fmt.Errorf("opstep: привязка записи недоступна: %v", unreachable)
	}
	for _, unit := range units {
		if unit.UID == uid && unit.Type == "ArchiveContext" {
			return unit.Properties[source.Name], nil
		}
	}
	return indexed, nil
}

func ngpTypeForDelete(kind string) string {
	switch kind {
	case "camera":
		return "DeviceIpint"
	case "det":
		return "AVDetector"
	case "stream":
		return "Streaming"
	case "archive.local", "archive.cloud", "archive.network":
		return "MultimediaStorage"
	case "volume":
		return "ArchiveVolume"
	default:
		return kind
	}
}

func (s *Stepper) subtree(root string) []string {
	children := map[string][]string{}
	page, err := s.idx.List(index.Filter{}, "", 10000)
	if err != nil {
		return []string{root}
	}
	for _, item := range page.Items {
		children[item.Entry.ParentID] = append(children[item.Entry.ParentID], item.Entry.UID)
	}
	result := []string{}
	var visit func(string)
	visit = func(uid string) {
		result = append(result, uid)
		for _, child := range children[uid] {
			visit(child)
		}
	}
	visit(root)
	return result
}

func (s *Stepper) entryOffline(entry index.Entry) bool {
	if entry.Status.Link == "offline" || s.idx.ServerOffline(entry.UID) {
		return true
	}
	current := entry
	for range 16 {
		if current.Kind == "server" {
			return current.Status.Link == "offline"
		}
		if current.ParentID == "" {
			return false
		}
		parent, err := s.idx.Get(current.ParentID)
		if err != nil {
			return false
		}
		current = parent
	}
	return false
}

func decodeDeleteIntent(values []string) deleteIntent {
	var intent deleteIntent
	if len(values) > 0 {
		_ = json.Unmarshal([]byte(values[0]), &intent)
	}
	return intent
}

func deleteRootExists(ctx context.Context, conn *ngp.Conn, kind string, intent deleteIntent) (bool, error) {
	if kind == "folder" {
		groups, err := conn.ListGroups(ctx)
		if err != nil {
			return false, err
		}
		for _, group := range groups {
			if group.UID == intent.UID {
				return true, nil
			}
		}
		return false, nil
	}
	units, notFound, unreachable, err := conn.ListUnitsStream(ctx, []string{intent.UID}, 0)
	if err != nil {
		return false, err
	}
	if len(units) == 1 {
		return true, nil
	}
	if len(notFound) > 0 && len(unreachable) == 0 {
		return false, nil
	}
	return false, errDeleteRead
}

func (s *Stepper) deleteExists(ctx context.Context, conn *ngp.Conn, item oprec.Item, intent deleteIntent) (bool, error) {
	if itemKind(s, item) != "stream" {
		return deleteRootExists(ctx, conn, itemKind(s, item), intent)
	}
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return false, err
	}
	_, channel, err := s.freshChannel(ctx, conn, entry.ParentID)
	if err != nil {
		return false, err
	}
	for _, child := range channel.Children {
		if child.Type == "Streaming" && (child.UID == intent.UID || child.AccessPoint == intent.UID || child.DisplayID == entry.Properties["streamId"] || child.Properties["streamId"] == entry.Properties["streamId"]) {
			return true, nil
		}
	}
	return false, nil
}

func (s *Stepper) execDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	intent := decodeDeleteIntent(prepared.Before)
	if intent.UID == "" {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	exists, err := s.deleteExists(ctx, conn, item, intent)
	if err != nil {
		return unknownResult(item)
	}
	if !exists {
		return s.deleteResult(ctx, conn, op, item, intent)
	}
	var removeErr error
	if itemKind(s, item) == "folder" {
		err = conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: intent.UID}})
		removeErr = err
	} else {
		removeErr = s.removeRoot(ctx, conn, intent)
	}
	exists, err = s.deleteExists(ctx, conn, item, intent)
	if err != nil {
		return unknownResult(item)
	}
	// Объекта нет — удаление состоялось, даже если NGP ответил отказом: удаление хранилища
	// фиксируется до удаления файлов томов, и сбой remove_file даёт failed при уже удалённом
	// хранилище (находка Т1-4, ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:292-296,
	// stand_t1_volumes.out.txt:112-113, :122).
	if !exists {
		return s.deleteResult(ctx, conn, op, item, intent)
	}
	if removeErr != nil {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "removeFailed"})
	}
	return unknownResult(item)
}

// removeRoot удаляет корень шага. Со стиранием тома хранилища снимаются по одному до хранилища
// (ACR-85002); том, которого уже нет (повтор после неизвестного исхода), пропускается.
func (s *Stepper) removeRoot(ctx context.Context, conn *ngp.Conn, intent deleteIntent) error {
	remove := ngp.UnitRemove{UID: intent.UID, Type: intent.Type}
	if intent.Erase {
		remove = ngp.RemoveErasingData(intent.UID, intent.Type)
	}
	for _, volume := range intent.Volumes {
		exists, err := deleteRootExists(ctx, conn, "volume", deleteIntent{UID: volume})
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		result, err := conn.Remove(ctx, []ngp.UnitRemove{ngp.RemoveErasingData(volume, "ArchiveVolume")})
		if err == nil && len(result.Failed) > 0 {
			err = errDeleteFailed
		}
		if err != nil {
			// Т1-4: NGP мог удалить том и ответить ошибкой — решает перечитывание.
			if exists, readErr := deleteRootExists(ctx, conn, "volume", deleteIntent{UID: volume}); readErr != nil || exists {
				return err
			}
		}
	}
	result, err := conn.Remove(ctx, []ngp.UnitRemove{remove})
	if err == nil && len(result.Failed) > 0 {
		err = errDeleteFailed
	}
	return err
}

// lastVolume — LAST_VOLUME (vms.volume/1 1.6): после шага у хранилища не осталось бы томов, а само
// хранилище эта операция не удаляет. NGP последний том удаляет без отказа (стенд-2.1-пробы.md:151),
// поэтому правило — бакенда. Тома, которые удалили прежние шаги этой операции, уже не считаются;
// шаг хранилища дальше в операции снимает запрет, только если он ещё ждёт и его параметры верны
// (../consolem/tests/api-storage.js:430-452).
func (s *Stepper) lastVolume(op oprec.Op, item oprec.Item, entry index.Entry) bool {
	removed := map[string]bool{}
	storageStep := false
	for _, other := range op.Items {
		if other.Index == item.Index {
			continue
		}
		if other.Action == "delete" && other.State == "ok" {
			removed[other.TargetID] = true
		}
		if other.TargetID == entry.ParentID && other.Action == "delete" && other.State == "wait" && other.Index > item.Index {
			var params map[string]any
			if len(other.Req) > 0 && json.Unmarshal(other.Req, &params) != nil {
				continue
			}
			if _, field := DeleteParams(itemKindOf(s, entry.ParentID), params); field == "" {
				storageStep = true
			}
		}
	}
	if storageStep {
		return false
	}
	page, err := s.idx.List(index.Filter{Kinds: []string{"volume"}}, "", 10000)
	if err != nil {
		return false
	}
	for _, candidate := range page.Items {
		if candidate.Entry.ParentID == entry.ParentID && candidate.Entry.UID != entry.UID && !removed[candidate.Entry.UID] {
			return false
		}
	}
	return true
}

func itemKindOf(s *Stepper, uid string) string {
	entry, err := s.idx.Get(uid)
	if err != nil {
		return ""
	}
	return entry.Kind
}

var (
	errDeleteFailed = &deleteFailedError{}
	errDeleteRead   = &deleteReadError{}
)

type deleteFailedError struct{}

func (*deleteFailedError) Error() string { return "NGP вернул failed при удалении" }

type deleteReadError struct{}

func (*deleteReadError) Error() string {
	return "NGP не подтвердил отсутствие объекта"
}

func itemKind(s *Stepper, item oprec.Item) string {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return ""
	}
	return entry.Kind
}

func (s *Stepper) deleteResult(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent deleteIntent) oprun.StepResult {
	result := okResult(item)
	reservation := ""
	if itemKind(s, item) == "camera" {
		entry, err := s.idx.Get(item.TargetID)
		if err == nil {
			identifier, _ := entry.Properties["identifier"].(string)
			if n, parseErr := strconv.Atoi(identifier); parseErr == nil && n > 0 {
				reservation = unitid.Key(n)
			}
		}
	}
	// Чистка — CAS по ревизиям записей, прочитанным здесь. Наблюдатель индекса может изменить
	// запись до Commit итога; тогда Runner зовёт Refresh и пишет чистку по свежим ревизиям.
	prepare := func(ctx context.Context) ([]ngp.KVRecord, []string, error) {
		records, err := unitver.New(unitver.Options{}).Read(ctx, conn)
		if err != nil {
			return nil, nil, err
		}
		cleanup, err := unitver.New(unitver.Options{}).PrepareCleanup(records, intent.Deleted, "op/"+op.ID)
		if err != nil {
			return nil, nil, err
		}
		remove := cleanup.Remove
		if reservation != "" {
			remove = append(remove, reservation)
		}
		return cleanup.Set, remove, nil
	}
	set, remove, err := prepare(ctx)
	if err != nil {
		return unknownResult(item)
	}
	result.Set, result.Remove, result.Refresh = set, remove, prepare
	return result
}

func (s *Stepper) resolveDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	stored := decodeDeleteIntent(intent.Before)
	if stored.UID == "" {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	exists, err := deleteRootExists(ctx, conn, itemKind(s, item), stored)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	if !exists {
		return s.deleteResult(ctx, conn, op, item, stored)
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}
