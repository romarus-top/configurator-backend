// Пакет opstep исполняет шаги операций через NGP и разбирает их неизвестные исходы.
package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opplan"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitver"
)

const (
	defaultResolve = 120 * time.Second
	// Окно и шаг проверки после ответа NGP с отказом CONFIG_ERROR_UNKNOWN не от fanout (Р3-3).
	// NGP отвечает после фиксации пакета (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2534-2568),
	// так что ждать нужно только отставания чтения, а не срока Q.
	defaultAnsweredWindow  = 10 * time.Second
	defaultAnsweredRecheck = 2 * time.Second
)

// Stepper реализует oprun.Stepper. Запись операции и аренда остаются у Runner.
type Stepper struct {
	idx        *index.Index
	resolve    time.Duration
	answers    *Answers
	serverInfo ServerInfo
}

// ServerInfo — команды сервера 1.4; *serverinfo.Service подходит.
type ServerInfo interface {
	SetLogLevel(ctx context.Context, serverUID, level string) error
}

// Answers помнит intent, на который NGP уже ответил отказом CONFIG_ERROR_UNKNOWN не от fanout (Р3-3).
// Только в памяти экземпляра: после перезапуска или на другом экземпляре intent разбирается сроком Q.
// Обёртка, создающая Stepper на каждый вызов, держит один Answers на все вызовы (WithAnswers).
type Answers struct {
	window, recheck time.Duration
	mu              sync.Mutex
	byIntent        map[answerKey]answeredFailure
}

// NewAnswers создаёт реестр ответов с окном 10 с и шагом проверки 2 с.
func NewAnswers() *Answers {
	return &Answers{window: defaultAnsweredWindow, recheck: defaultAnsweredRecheck, byIntent: map[answerKey]answeredFailure{}}
}

type answerKey struct {
	op    string
	index int
	gen   int64
	at    time.Time
}

type answeredFailure struct {
	reason, description string
	deadline            time.Time // ноль — Resolve ещё не звали
}

// New создаёт исполнитель шагов над снимком индекса. resolve — срок Q ADR-010.
func New(idx *index.Index, resolve time.Duration) *Stepper {
	if resolve <= 0 {
		resolve = defaultResolve
	}
	return &Stepper{idx: idx, resolve: resolve, answers: NewAnswers()}
}

// WithAnswers подставляет общий реестр ответов NGP.
func (s *Stepper) WithAnswers(answers *Answers) *Stepper {
	if answers != nil {
		s.answers = answers
	}
	return s
}

func (s *Stepper) WithServerInfo(serverInfo ServerInfo) *Stepper {
	s.serverInfo = serverInfo
	return s
}

// WithWindow задаёт окно и шаг проверки после ответа NGP с отказом CONFIG_ERROR_UNKNOWN не от fanout.
func (a *Answers) WithWindow(window, recheck time.Duration) *Answers {
	a.mu.Lock()
	a.window, a.recheck = window, recheck
	a.mu.Unlock()
	return a
}

// WithAnswered — WithWindow для собственного реестра Stepper.
func (s *Stepper) WithAnswered(window, recheck time.Duration) *Stepper {
	s.answers.WithWindow(window, recheck)
	return s
}

func intentKey(op oprec.Op) (answerKey, bool) {
	if op.Intent == nil {
		return answerKey{}, false
	}
	return answerKey{op: op.ID, index: op.Intent.Index, gen: op.Intent.Gen, at: op.Intent.At}, true
}

// markAnswered запоминает, что NGP ответил на intent шага отказом, и возвращает момент первого Resolve.
func (s *Stepper) markAnswered(op oprec.Op, failure ngp.ChangeFailure) (time.Time, bool) {
	key, ok := intentKey(op)
	if !ok {
		return time.Time{}, false
	}
	s.answers.mu.Lock()
	defer s.answers.mu.Unlock()
	s.answers.byIntent[key] = answeredFailure{reason: failure.Reason, description: failure.Description}
	return op.Intent.At.Add(s.answers.recheck), true
}

// answeredDeadline — срок разбора intent после ответа NGP; первый вызов отсчитывает окно от now.
func (s *Stepper) answeredDeadline(op oprec.Op, now time.Time) (answeredFailure, time.Duration, bool) {
	key, ok := intentKey(op)
	if !ok {
		return answeredFailure{}, 0, false
	}
	s.answers.mu.Lock()
	defer s.answers.mu.Unlock()
	failure, ok := s.answers.byIntent[key]
	if !ok {
		return answeredFailure{}, 0, false
	}
	if failure.deadline.IsZero() {
		window := s.answers.window
		if window > s.resolve {
			window = s.resolve
		}
		failure.deadline = now.Add(window)
		s.answers.byIntent[key] = failure
	}
	return failure, s.answers.recheck, true
}

func (s *Stepper) forgetAnswered(op oprec.Op) {
	if key, ok := intentKey(op); ok {
		s.answers.mu.Lock()
		delete(s.answers.byIntent, key)
		s.answers.mu.Unlock()
	}
}

// Prepare проверяет состояние узла и сохраняет данные для intent.
func (s *Stepper) Prepare(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	if item.Action == "removed" {
		return oprun.Prepared{}, nil
	}
	if item.Action == "delete" {
		return s.prepareDelete(ctx, conn, op, item)
	}
	if item.Action == "move" {
		return s.prepareMove(ctx, conn, item)
	}
	if item.Action == "action" {
		return s.prepareAction(item)
	}
	if item.ParentRef != nil {
		if item.Action != "createUnit" || op.RevertOf != nil || op.RedoOf != nil {
			return oprun.Prepared{}, nil
		}
		body, err := parseCreateHeader(item)
		if err != nil {
			return oprun.Prepared{}, err
		}
		if body.Kind != "det" {
			return oprun.Prepared{}, nil
		}
		return s.prepareCreatedDetector(ctx, conn, op, item)
	}
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if entry.Status.Link == "offline" || s.nodeOffline(entry) {
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	if item.Action != "createUnit" || op.RevertOf != nil || op.RedoOf != nil {
		return oprun.Prepared{}, nil
	}
	body, err := parseCreateHeader(item)
	if err != nil {
		return oprun.Prepared{}, err
	}
	switch body.Kind {
	case "camera":
		return s.prepareCamera(ctx, conn, op, item, body)
	case "det":
		return s.prepareDetector(ctx, conn, op, item)
	default:
		return oprun.Prepared{}, nil
	}
}

func (s *Stepper) prepareDetector(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	spec, err := parseCreate(item)
	if err != nil {
		return oprun.Prepared{}, err
	}
	_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
	if err != nil {
		return oprun.Prepared{}, err
	}
	return prepareDetectorChannel(ctx, conn, op, item, channel, spec)
}

func (s *Stepper) prepareCreatedDetector(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	spec, err := parseCreate(item)
	if err != nil {
		return oprun.Prepared{}, err
	}
	parent, err := s.createdParent(ctx, conn, op, item)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if parent.channel.UID == "" {
		return oprun.Prepared{}, missingParent(item)
	}
	return prepareDetectorChannel(ctx, conn, op, item, parent.channel, spec)
}

func prepareDetectorChannel(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, channel ngp.Unit, spec opplan.CreateUnit) (oprun.Prepared, error) {
	children := detectorChildren(channel)
	before := childUIDs(children)
	if op.RetryOf != nil && len(item.Undo.Before) > 0 {
		var previous []string
		if json.Unmarshal(item.Undo.Before, &previous) == nil {
			matches := matchingChildren(children, previous, spec)
			if len(matches) == 1 {
				result := pairedCreated(ctx, conn, item, spec, matches[0], true)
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
	return s.idx.ServerOffline(entry.UID)
}

// Exec выполняет новый шаг, откат или повтор.
func (s *Stepper) Exec(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, p oprun.Prepared) oprun.StepResult {
	if denied, ok := s.denyFolderStep(ctx, conn, item); ok {
		return denied
	}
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
		return s.execFolders(ctx, conn, op, item)
	case "createUnit":
		return s.execCreateAny(ctx, conn, op, item, p)
	case "removed":
		return s.execRemoveRoot(ctx, conn, op, item)
	case "delete":
		return s.execDelete(ctx, conn, op, item, p)
	case "move":
		return s.execMove(ctx, conn, op, item)
	case "action":
		return s.execAction(ctx, conn, item)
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
	if op.RevertOf == nil && item.Action == "createUnit" {
		if answered, recheck, ok := s.answeredDeadline(op, now); ok {
			return s.resolveAnswered(ctx, conn, op, item, intent, now, answered, recheck)
		}
	}
	if op.RevertOf != nil && item.Action == "createUnit" {
		return s.resolveRemoved(ctx, conn, op, item, intent, now, waitUntil)
	}
	switch item.Action {
	case "patch":
		return s.resolvePatch(ctx, conn, op, item, intent, now, waitUntil)
	case "folders":
		if item.ParentRef != nil {
			return s.resolveCreatedFolders(ctx, conn, op, item, intent, now, waitUntil)
		}
		return s.resolveFolders(ctx, conn, item, intent, now, waitUntil)
	case "createUnit":
		return s.resolveCreatedRoot(ctx, conn, op, item, intent, now, waitUntil)
	case "removed":
		return s.resolveRemoveRoot(ctx, conn, op, item, intent, now, waitUntil)
	case "delete":
		return s.resolveDelete(ctx, conn, op, item, intent, now, waitUntil)
	case "move":
		return s.resolveMove(ctx, conn, op, item, intent, now, waitUntil)
	case "action":
		return s.resolveAction(ctx, conn, item, intent, now, waitUntil)
	default:
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
}

// resolveAnswered разбирает создание, на которое NGP уже ответил отказом CONFIG_ERROR_UNKNOWN не от
// fanout (Р3-3): ищет объект каждые recheck до deadline. Нашёлся — ok; нет — fail с причиной NGP.
func (s *Stepper) resolveAnswered(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now time.Time, answered answeredFailure, recheck time.Duration) oprun.StepResult {
	result := s.resolveCreatedRoot(ctx, conn, op, item, intent, now, answered.deadline)
	if result.Unknown {
		next := now.Add(recheck)
		if next.After(answered.deadline) {
			next = answered.deadline
		}
		result.WaitUntil = next
		return result
	}
	s.forgetAnswered(op)
	if result.Item.State == "fail" && result.Item.Params["reason"] == "unknownOutcome" {
		result.Item.Params = map[string]any{"reason": answered.reason, "description": answered.description}
	}
	return result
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
	item.State = "wait"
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
	if !ok || record.Pending == nil {
		// Незахваченную запись не освобождаем: например, камера, созданная шагом той же строки,
		// для шагов её детей по parentRef (createdId камеры — её внешний uid).
		return nil
	}
	return map[string]oprec.UnitUpdate{uid: {
		Record: record, Update: unitver.Update{Bump: bump}, Release: true,
	}}
}

// ownRelease — как unitRelease, но только для захвата owner: чужой захват не трогается.
func ownRelease(ctx context.Context, conn *ngp.Conn, uid, owner string) map[string]oprec.UnitUpdate {
	release := unitRelease(ctx, conn, uid, false)
	if update, ok := release[uid]; !ok || update.Record.Pending.Owner != owner {
		return nil
	}
	return release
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
