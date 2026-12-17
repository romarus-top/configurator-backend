package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/opstep"
	"configurator-backend/internal/serverdisks"
	"configurator-backend/internal/serverinfo"
	"configurator-backend/internal/sse"
	"configurator-backend/internal/unitver"
)

// OperationStepper выбирает снимок индекса операции и подставляет секреты только из памяти запроса.
type OperationStepper struct {
	resolve    time.Duration
	answers    *opstep.Answers // один на экземпляр: Stepper создаётся на каждый вызов (Р3-3)
	Source     IndexSource
	Sessions   Sessions
	Records    *oprec.Store
	Disks      *serverdisks.Cache
	ServerInfo *serverinfo.Service
	// Publisher получает разницу индекса после шага (Р-П5-1); nil — не публиковать.
	Publisher ChangePublisher
	// Gone — каскад удаления в правила (rules.Service.Gone): шаг delete любой операции — POST /operations,
	// DELETE /units/{uid}, POST /objects/delete — передаёт имена удалённого поддерева (X21, план 3.3, раздел 3.5;
	// Р8 доводки 0.11.1); nil — без каскада.
	Gone     func(ctx context.Context, names map[string]string, idx *index.Index) error
	mu       sync.RWMutex
	byOp     map[string]*index.Index
	byActor  map[string]*index.Index
	secrets  map[string]map[int]json.RawMessage
	sessions map[string]ngp.Session
	actors   map[string]string
}

func NewOperationStepper(resolve time.Duration) *OperationStepper {
	return &OperationStepper{
		resolve: resolve, answers: opstep.NewAnswers(), byOp: map[string]*index.Index{}, byActor: map[string]*index.Index{},
		secrets: map[string]map[int]json.RawMessage{}, sessions: map[string]ngp.Session{}, actors: map[string]string{},
	}
}

func (s *OperationStepper) Register(op oprec.Op, idx *index.Index, secrets map[int]json.RawMessage, session ngp.Session) {
	s.mu.Lock()
	s.byOp[op.ID] = idx
	s.byActor[op.Actor] = idx
	s.sessions[op.ID] = session
	s.actors[op.ID] = op.Actor
	if len(secrets) > 0 {
		s.secrets[op.ID] = secrets
	}
	s.mu.Unlock()
}

// Forget освобождает данные завершённой или потерянной операции.
func (s *OperationStepper) Forget(opID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	actor := s.actors[opID]
	delete(s.byOp, opID)
	delete(s.secrets, opID)
	delete(s.sessions, opID)
	delete(s.actors, opID)
	for _, otherActor := range s.actors {
		if otherActor == actor {
			return
		}
	}
	delete(s.byActor, actor)
}

func (s *OperationStepper) stepper(ctx context.Context, op oprec.Op) (*opstep.Stepper, error) {
	s.mu.RLock()
	idx := s.byOp[op.ID]
	if idx == nil {
		idx = s.byActor[op.Actor]
	}
	s.mu.RUnlock()
	if idx == nil && s.Source != nil && s.Sessions != nil {
		// Сеанс автора операции, а не пользователя стенда: после testActAs они разные (Т13).
		err := ExportSessionDo(s.Sessions)(ctx, op.Actor, func(ctx context.Context, session ngp.Session) error {
			var err error
			idx, err = s.Source.Index(ctx, session)
			if err != nil {
				return err
			}
			s.mu.Lock()
			s.byOp[op.ID] = idx
			s.byActor[op.Actor] = idx
			s.sessions[op.ID] = session
			s.actors[op.ID] = op.Actor
			s.mu.Unlock()
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	if idx == nil {
		return nil, errors.New("httpapi: индекс операции не зарегистрирован")
	}
	return opstep.New(idx, s.resolve).WithAnswers(s.answers).WithServerInfo(s.ServerInfo), nil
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
	stepper, err := s.stepper(ctx, op)
	if err != nil {
		return oprun.Prepared{}, err
	}
	prepared, err := stepper.Prepare(ctx, conn, op, s.item(op, item))
	if prepared.Final != nil {
		prepared.Final.Item.Req = item.Req
		// Объекта уже нет в NGP — шаг ok без вызова, но правила о нём ещё не знают.
		if item.Action == "delete" && prepared.Final.Item.State == "ok" {
			s.cascadeGone(ctx, op, item.TargetID)
		}
	}
	return prepared, err
}

func (s *OperationStepper) Exec(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	stepper, err := s.stepper(ctx, op)
	if err != nil {
		return oprun.StepResult{Item: item, Unknown: true}
	}
	result := stepper.Exec(ctx, conn, op, s.item(op, item), prepared)
	// Секрет нужен только вызову NGP; запись операции сохраняет тело без него.
	result.Item.Req = item.Req
	return s.refreshAfterStep(ctx, conn, op, item, result)
}

// refreshAfterStep пересобирает индекс после выполненного шага, который меняет объекты NGP.
// Нужен и после Resolve: шаг, ушедший в неизвестный исход и закрытый разбором, иначе оставляет
// индекс старым, и ответ строится по нему (Г-1: move отвечал allocated=false).
func (s *OperationStepper) refreshAfterStep(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, result oprun.StepResult) oprun.StepResult {
	if result.Unknown || result.Item.State != "ok" {
		return result
	}
	if item.Action == "delete" {
		s.cascadeGone(ctx, op, item.TargetID)
	}
	volumeNode := s.volumeNodeForStep(op, item)
	switch item.Action {
	case "patch", "folders", "createUnit", "removed", "delete", "move", "action":
		if err := s.refreshCreated(ctx, conn, op); err != nil {
			slog.Warn("индекс после шага не обновлён", "operation_id", op.ID, "error", err)
			result.Unknown = true
			return result
		}
		if item.Action == "move" {
			// ПО-6: шаг move своей версии не пишет, и в шаге оставалась версия до переноса из
			// expectedVersions. Версия шага — версия объекта после шага, как у GET.
			if version := s.versionAfterStep(op, item.TargetID); version != "" {
				result.Item.Version = version
			}
		}
	}
	if volumeNode != "" && s.Disks != nil {
		s.Disks.Invalidate(volumeNode)
	}
	s.publishReplicationChanged(op, item)
	return result
}

func (s *OperationStepper) publishReplicationChanged(op oprec.Op, item oprec.Item) {
	if s.Publisher == nil || item.Action != "patch" {
		return
	}
	publisher, ok := s.Publisher.(interface{ PublishAll(sse.Message) })
	if !ok {
		return
	}
	var body struct {
		Properties map[string]any `json:"properties"`
	}
	if json.Unmarshal(item.Req, &body) != nil {
		return
	}
	s.mu.RLock()
	idx := s.byOp[op.ID]
	s.mu.RUnlock()
	if idx == nil {
		return
	}
	target, err := idx.Get(item.TargetID)
	if err != nil {
		return
	}
	targets := map[string]bool{}
	if target.Kind == "storage" {
		if _, ok := body.Properties["replication"]; ok {
			targets[target.UID] = true
		}
	} else if target.Kind == "camera" {
		if _, ok := body.Properties["recordMode"]; !ok {
			return
		}
		page, err := idx.List(index.Filter{Kinds: []string{"storage"}}, "", 10000)
		if err != nil {
			return
		}
		for _, row := range page.Items {
			ids, _ := row.Entry.Properties["edgeCameraUIDs"].([]string)
			if slices.Contains(ids, target.UID) {
				targets[row.Entry.UID] = true
			}
		}
	}
	for uid := range targets {
		publisher.PublishAll(sse.Message{"type": "replication.changed", "entityId": uid})
	}
}

func (s *OperationStepper) volumeNodeForStep(op oprec.Op, item oprec.Item) string {
	s.mu.RLock()
	idx := s.byOp[op.ID]
	s.mu.RUnlock()
	if idx == nil {
		return ""
	}
	entry, err := idx.Get(item.TargetID)
	if err != nil {
		return ""
	}
	if item.Action == "createUnit" {
		var header struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(item.Req, &header) != nil {
			return ""
		}
		if header.Kind == "archive.local" && entry.Kind == "server" {
			return index.NodeNameOf(entry)
		}
		if header.Kind != "volume" || entry.Kind != "archive.local" {
			return ""
		}
	} else if entry.Kind != "volume" && entry.Kind != "archive.local" {
		return ""
	}
	if entry.Kind == "volume" {
		entry, err = idx.Get(entry.ParentID)
		if err != nil {
			return ""
		}
	}
	if entry.Kind != "archive.local" {
		return ""
	}
	server, err := idx.Get(entry.ParentID)
	if err != nil || server.Kind != "server" {
		return ""
	}
	return index.NodeNameOf(server)
}

// versionAfterStep — версия цели шага в индексе, пересобранном после шага. Цель — внешний uid;
// имя узла NGP встречается только в шагах move, записанных до правки занятости (POST /units/{uid}/move).
func (s *OperationStepper) versionAfterStep(op oprec.Op, target string) string {
	s.mu.RLock()
	idx := s.byOp[op.ID]
	s.mu.RUnlock()
	if idx == nil {
		return ""
	}
	if entry, err := idx.Get(target); err == nil {
		return entry.Version
	}
	if entry, ok := idx.ByNGP("hosts/" + target); ok {
		return entry.Version
	}
	return ""
}

func (s *OperationStepper) refreshCreated(ctx context.Context, conn *ngp.Conn, op oprec.Op) error {
	s.mu.RLock()
	previous := s.byOp[op.ID]
	s.mu.RUnlock()
	versions := unitver.New(unitver.Options{OpLookup: s.Records})
	var source index.SnapshotSource = conn
	if s.ServerInfo != nil {
		source = s.ServerInfo
	}
	s.mu.RLock()
	session := s.sessions[op.ID]
	s.mu.RUnlock()
	_, isUpdater := s.Source.(IndexUpdater)
	old, updated, err := rebuildIndex(ctx, s.Source, session, previous, func(ctx context.Context, previous *index.Index) (*index.Index, error) {
		return index.BuildVersioned(ctx, source, conn, versions, previous)
	})
	if updated == nil {
		return err
	}
	if err != nil && !errors.Is(err, index.ErrGone) {
		return err
	}
	// Шаг подставляет индекс раньше события NGP: пересборка по событию потом видит ноль
	// изменений, и без этой публикации entity.deleted и прочие не дошли бы до потока (Р-П5-1).
	if err == nil && isUpdater && s.Publisher != nil {
		s.Publisher.Publish(sharedStream, index.Diff(old.Shared(), updated.Shared()))
	}
	s.mu.Lock()
	s.byOp[op.ID] = updated
	s.byActor[op.Actor] = updated
	s.mu.Unlock()
	return nil
}

func (s *OperationStepper) Resolve(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time) oprun.StepResult {
	stepper, err := s.stepper(ctx, op)
	if err != nil {
		return oprun.StepResult{Item: item, Unknown: true}
	}
	result := stepper.Resolve(ctx, conn, op, s.item(op, item), intent, now)
	result.Item.Req = item.Req
	return s.refreshAfterStep(ctx, conn, op, item, result)
}

// cascadeGone передаёт правилам имена удалённого поддерева по индексу операции до пересборки:
// в нём удалённые объекты ещё есть. Сбой каскада шаг не меняет — объект уже удалён.
func (s *OperationStepper) cascadeGone(ctx context.Context, op oprec.Op, targetID string) {
	if s.Gone == nil {
		return
	}
	s.mu.RLock()
	idx := s.byOp[op.ID]
	if idx == nil {
		idx = s.byActor[op.Actor]
	}
	s.mu.RUnlock()
	if idx == nil {
		return
	}
	children, err := childrenByParent(idx)
	if err != nil {
		slog.Warn("httpapi: каскад удаления в правила без поддерева", "operation_id", op.ID, "error", err)
		return
	}
	names := map[string]string{}
	for _, uid := range subtreeIDs(children, targetID) {
		if entry, err := idx.Get(uid); err == nil {
			names[uid] = entry.Name
		}
	}
	if err := s.Gone(context.WithoutCancel(ctx), names, idx); err != nil {
		slog.Warn("httpapi: каскад удаления в правила не завершён", "operation_id", op.ID, "error", err)
	}
}
