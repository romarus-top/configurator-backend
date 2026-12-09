package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opplan"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/serverinfo"
	"configurator-backend/internal/unitver"
)

// OperationService связывает HTTP с записями и исполнителем операций.
type OperationService struct {
	Records    *oprec.Store
	Runner     *oprun.Runner
	KV         oprec.KV
	Source     IndexSource
	Catalog    *kinds.Catalog
	Stepper    *OperationStepper
	ServerInfo *serverinfo.Service
	// Discovery проверяет и снимает находки candidateId при создании.
	Discovery CandidateDiscovery
	// Rules подключает удаление правил тем же deleteObjects и его идемпотентностью.
	Rules *rules.Service
	Now   func() time.Time
	// Miss — ожидание индекса при промахе на пути записи (ADR-024); nil — не ждать.
	Miss *MissWaiter
	// Rights — право сеанса на объекты операций: чужие cancel и retry-failed без него — 403
	// (Т13, ответ 105437Z); nil — право не проверяется.
	Rights SetupRightsChecker
	// CancelWait — сколько cancel ждёт, пока исполнитель закончит отменённую операцию и отпустит
	// её объекты; 0 — defaultCancelWait.
	CancelWait time.Duration
}

// defaultCancelWait — предел ожидания конца отменённой операции. Исполнитель отменяет оставшиеся
// шаги после текущего: обычно это доли секунды, а шаг с вызовом NGP ограничен своим сроком.
const defaultCancelWait = 5 * time.Second

// SetupRightsChecker — право настройки устройств сеанса; *ngp.Conn подходит.
type SetupRightsChecker interface {
	CanSetupDevices(ctx context.Context) (bool, error)
}

// foreignDenied — 403 PERMISSION_DENIED на cancel и retry-failed чужой операции без права на её
// объекты. Право на объекты судим, как эталон: право настройки оборудования (FEATURE_ACCESS_DEVICES_SETUP
// или unrestricted, ../consolem/tests/api-hardware.js:645-648). Своя операция не проверяется.
func (s *OperationService) foreignDenied(ctx context.Context, op oprec.Op, session ngp.Session) error {
	if op.Actor == session.Login || s.Rights == nil {
		return nil
	}
	can, err := s.Rights.CanSetupDevices(ctx)
	if err != nil {
		return err
	}
	if !can {
		return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на объекты чужой операции")
	}
	return nil
}

// indexWith — индекс запроса; если uids в нём нет, после недавней записи ждёт их до Miss.Wait.
func (s *OperationService) indexWith(ctx context.Context, session ngp.Session, uids ...string) (*index.Index, error) {
	idx, err := s.Source.Index(ctx, session)
	if err != nil {
		return nil, err
	}
	idx, _ = s.Miss.Await(ctx, s.Source, session, idx, uids)
	return idx, nil
}

func (s *OperationService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	if s.Runner != nil && s.Runner.Clock != nil {
		return s.Runner.Clock.Now()
	}
	return time.Now()
}

func operationID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b[0:4]) + "-" + hex.EncodeToString(b[4:6]) + "-" + hex.EncodeToString(b[6:8]) + "-" + hex.EncodeToString(b[8:10]) + "-" + hex.EncodeToString(b[10:16])
}

func operationHandlers(service *OperationService, sessions Sessions) map[string]http.Handler {
	return map[string]http.Handler{
		"listOperations":       operationHandler(service, sessions, (*OperationService).list),
		"createOperation":      operationHandler(service, sessions, (*OperationService).create),
		"getOperation":         operationHandler(service, sessions, (*OperationService).get),
		"cancelOperation":      operationHandler(service, sessions, (*OperationService).cancel),
		"retryFailedOperation": operationHandler(service, sessions, (*OperationService).retryFailed),
		"revertOperation":      operationHandler(service, sessions, (*OperationService).revert),
		"redoOperation":        operationHandler(service, sessions, (*OperationService).redo),
	}
}

func operationHandler(service *OperationService, sessions Sessions, fn func(*OperationService, *http.Request, ngp.Session) (any, int, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil || service.Records == nil || service.Runner == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "операции не настроены"))
			return
		}
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			value, status, err := fn(service, r.WithContext(ctx), session)
			if err != nil {
				return err
			}
			w.Header().Set("Content-Type", "application/json")
			if tagged, ok := value.(eTaggedResponse); ok {
				w.Header().Set("ETag", `"`+tagged.Version+`"`)
				value = tagged.Body
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(value)
			return nil
		})
		if err != nil {
			writeOperationError(w, err)
		}
	})
}

func writeOperationError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	// Ошибка без кода контракта уходит клиенту общим 502: причину видно только в логе.
	slog.Error("операция: ошибка без кода контракта", "error", err)
	problem.Write(w, ngp.ToProblem(err))
}

func (s *OperationService) create(r *http.Request, session ngp.Session) (any, int, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "тело операции не прочитано")
	}
	var req opplan.OperationRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, err.Error())
	}
	if len(req.IdempotencyKey) < 8 {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "idempotencyKey короче восьми символов")
	}
	now := s.now()
	existing, wait, err := s.Records.LookupIdem(r.Context(), s.KV, oprec.IdemKey(session.Login, req.IdempotencyKey), oprec.BodyHash(json.RawMessage(body)), now)
	if err != nil {
		return nil, 0, err
	}
	if existing != nil {
		status := http.StatusAccepted
		if existing.State == "done" && wait {
			status = http.StatusOK
		}
		return s.render(r.Context(), *existing, session.Login), status, nil
	}
	idx, err := s.Source.Index(r.Context(), session)
	if err != nil {
		return nil, 0, err
	}
	var missing []string
	plan, validation := opplan.Validate(req, operationPlanSource{idx: idx, catalog: s.Catalog, missing: &missing}, 500)
	// ADR-024: план ссылается на объект, созданный мгновение назад на другом экземпляре (цель,
	// папка, x-ref createUnit), — после недавней записи ждём его в индексе и проверяем план заново.
	// Новый индекс получают и шаги.
	if next, waited := s.Miss.Await(r.Context(), s.Source, session, idx, missing); waited {
		idx = next
		plan, validation = opplan.Validate(req, operationPlanSource{idx: idx, catalog: s.Catalog}, 500)
	}
	if validation != nil {
		return nil, 0, validation
	}
	unitRecs, err := s.unitRecords(r.Context(), plan)
	if err != nil {
		return nil, 0, err
	}
	for uid, expected := range req.ExpectedVersions {
		entry, err := idx.Get(uid)
		if err != nil {
			continue
		}
		stored := unitRecs[uid]
		if stored.Revision == "" {
			stored = unitver.Record{} // новая запись цели patch (unitRecords): версия — прежняя, без записи
		}
		current := index.ApplyRecord(entry, stored)
		if current.Version != expected {
			pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
			pr.Current = renderUnit(current)
			return nil, 0, pr
		}
	}
	for _, item := range plan.Items {
		if item.Request.Patch != nil || item.Request.Folders != nil {
			if req.ExpectedVersions[item.Request.UID] == "" {
				return nil, 0, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужна версия цели")
			}
		}
	}
	op, secrets := buildOperation(plan, session.Login, now)
	idem := oprec.Idem{Key: oprec.IdemKey(session.Login, req.IdempotencyKey), BodyHash: oprec.BodyHash(json.RawMessage(body)), At: now, Wait: req.Wait}
	created, existing, err := s.Records.Create(r.Context(), s.KV, op, idem, unitRecs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if !created {
		return s.render(r.Context(), *existing, session.Login), http.StatusAccepted, nil
	}
	return s.start(r.Context(), *existing, idx, secrets, req.Wait, session)
}

func (s *OperationService) unitRecords(ctx context.Context, plan opplan.Plan) (map[string]unitver.Record, error) {
	uids := map[string]bool{}
	for _, item := range plan.Items {
		uids[item.Request.UID] = true
	}
	versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
	recs, err := versions.ReadKeys(ctx, s.KV, slices.Sorted(maps.Keys(uids)))
	if err != nil {
		return nil, err
	}
	// oprec.Create захватывает ключи карты. Шаг patch пишет итог в запись версии (unitver.PrepareFinish),
	// поэтому его цель без записи в SharedKV (домен после /test/reset) получает новую запись под захватом, иначе итог
	// шага — ErrLost (ПП-1 приёмки 3.1). Остальным целям запись не создаём: захват сменил бы версию
	// объекта без правки (шаг move своей версии не пишет, ПО-6).
	for _, item := range plan.Items {
		if _, ok := recs[item.Request.UID]; !ok && len(item.Request.Patch) > 0 {
			fresh, err := unitver.NewRecord()
			if err != nil {
				return nil, err
			}
			recs[item.Request.UID] = fresh
		}
	}
	return recs, nil
}

func buildOperation(plan opplan.Plan, actor string, now time.Time) (oprec.Op, map[int]json.RawMessage) {
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: actor, CreatedAt: now, State: "running"}
	secrets := map[int]json.RawMessage{}
	for i, item := range plan.Items {
		action, req := operationAction(item.Request)
		state := "wait"
		op.Items = append(op.Items, oprec.Item{
			Index: i, TargetID: item.Request.UID, Action: action, Req: redactJSON(req), State: state,
			Version: plan.Request.ExpectedVersions[item.Request.UID],
		})
		if hasPassword(req) {
			secrets[i] = req
		}
	}
	return op, secrets
}

func operationAction(item opplan.OperationItemRequest) (string, json.RawMessage) {
	switch {
	case len(item.Patch) > 0:
		return "patch", item.Patch
	case item.Folders != nil:
		data, _ := json.Marshal(item.Folders)
		return "folders", data
	case len(item.CreateUnit) > 0:
		return "createUnit", item.CreateUnit
	case len(item.CreateRule) > 0:
		// Шаг без исполнителя: opstep.Exec отвечает NOT_SUPPORTED (ruleSteps не объявлена, К3).
		return "createRule", item.CreateRule
	case item.Action != nil:
		// Та же форма шага, что у runUnitAction (actionOperation): её читают opstep.execAction и formatRunning.
		return "action", rawJSONValue(map[string]any{"id": *item.Action, "params": item.Params})
	case item.Delete != nil:
		// ../consolem/api/BACKEND.md:165: параметры delete проверяет шаг по deleteOptions вида.
		// Без параметров Req пустой, как до 0.47.0: записи операций не меняют форму.
		if len(item.Params) == 0 {
			return "delete", nil
		}
		return "delete", rawJSONValue(item.Params)
	default:
		// Та же форма шага, что у moveUnit (unitMoveRequest): её читает opstep.parseMove (ПО-1).
		// move запроса — uid домена или null; params (fingerprint) едут в шаг.
		var parent *string
		_ = json.Unmarshal(item.Move, &parent)
		return "move", rawJSONValue(unitMoveRequest{ParentID: parent, Params: item.Params})
	}
}

func redactJSON(raw json.RawMessage) json.RawMessage {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return nil
	}
	return rawJSONValue(redactValue(value))
}

func redactValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, item := range value {
			if key == "password" {
				out[key] = nil
				continue
			}
			out[key] = redactValue(item)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, item := range value {
			out[i] = redactValue(item)
		}
		return out
	default:
		return value
	}
}

func hasPassword(raw json.RawMessage) bool {
	var value any
	return json.Unmarshal(raw, &value) == nil && hasPasswordValue(value)
}

func hasPasswordValue(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for key, item := range value {
			if key == "password" || hasPasswordValue(item) {
				return true
			}
		}
	case []any:
		for _, item := range value {
			if hasPasswordValue(item) {
				return true
			}
		}
	}
	return false
}

func rawJSONValue(value any) json.RawMessage {
	data, _ := json.Marshal(value)
	return data
}

func backgroundOperation(op oprec.Op) oprec.Op {
	op.Items = slices.Clone(op.Items)
	op.Pre = slices.Clone(op.Pre)
	return op
}

func (s *OperationService) start(ctx context.Context, op oprec.Op, idx *index.Index, secrets map[int]json.RawMessage, wait bool, session ngp.Session) (any, int, error) {
	s.Stepper.Register(op, idx, secrets, session)
	if wait && instantOperation(op) {
		finished, err := s.Runner.Run(context.Background(), op)
		if err != nil {
			return nil, 0, err
		}
		return s.render(ctx, finished, session.Login), http.StatusOK, nil
	}
	s.Runner.Start(backgroundOperation(op))
	return s.render(ctx, op, session.Login), http.StatusAccepted, nil
}

func instantOperation(op oprec.Op) bool {
	for _, item := range op.Items {
		if item.Action != "patch" && item.Action != "folders" {
			return false
		}
	}
	return true
}

func (s *OperationService) list(r *http.Request, session ngp.Session) (any, int, error) {
	records, err := s.KV.KVGet(r.Context(), nil, false)
	if err != nil {
		return nil, 0, err
	}
	var operations []oprec.Op
	for _, record := range records {
		if !strings.HasPrefix(record.Key, oprec.OpPrefix) || record.Revision == "" {
			continue
		}
		var op oprec.Op
		if json.Unmarshal(record.Value, &op) == nil {
			operations = append(operations, op)
		}
	}
	slices.SortFunc(operations, func(a, b oprec.Op) int {
		if a.CreatedAt.Equal(b.CreatedAt) {
			return strings.Compare(b.ID, a.ID)
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		return 1
	})
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1000 {
			return nil, 0, operationInvalidCursor("limit")
		}
		limit = value
	}
	offset := 0
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > len(operations) {
			return nil, 0, operationInvalidCursor("cursor")
		}
		offset = value
	}
	end := min(offset+limit, len(operations))
	result := make([]any, 0, end-offset)
	for _, op := range operations[offset:end] {
		result = append(result, s.render(r.Context(), op, session.Login))
	}
	page := map[string]any{"items": result}
	if end < len(operations) {
		page["nextCursor"] = strconv.Itoa(end)
	}
	return page, http.StatusOK, nil
}

func operationInvalidCursor(field string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой: читайте с начала")
	p.Field = field
	return p
}

func (s *OperationService) get(r *http.Request, session ngp.Session) (any, int, error) {
	op, err := s.Records.Read(r.Context(), s.KV, r.PathValue("operationId"))
	if err != nil {
		return nil, 0, err
	}
	return s.render(r.Context(), op, session.Login), http.StatusOK, nil
}

func (s *OperationService) cancel(r *http.Request, session ngp.Session) (any, int, error) {
	op, err := s.Records.Read(r.Context(), s.KV, r.PathValue("operationId"))
	if err != nil {
		return nil, 0, err
	}
	if err := s.foreignDenied(r.Context(), op, session); err != nil {
		return nil, 0, err
	}
	if op.State == "done" || op.CancelRequested {
		return nil, 0, problem.New(http.StatusConflict, problem.CodeBusy, "Операция уже закончена или отменяется")
	}
	if _, err := s.Records.Cancel(r.Context(), s.KV, op, op.Revision); err != nil {
		return nil, 0, err
	}
	op, err = s.awaitCancelled(r.Context(), op.ID)
	if err != nil {
		return nil, 0, err
	}
	if op.State == "done" {
		return s.render(r.Context(), op, session.Login), http.StatusOK, nil
	}
	for i := range op.Items {
		if op.Items[i].State == "wait" || op.Items[i].State == "" {
			op.Items[i].State = "cancel"
			op.Items[i].Code = nil
		}
	}
	op.State = "done"
	finished := s.now()
	op.FinishedAt = &finished
	return s.render(r.Context(), op, session.Login), http.StatusOK, nil
}

// awaitCancelled ждёт, пока исполнитель закончит отменённую операцию: до этого её объекты захвачены,
// и следующая операция над ними получила бы 409 BUSY, хотя ответ cancel уже назвал её законченной
// (строка «Чужая операция: cancel …», ../consolem/tests/api-hardware.js:695-701). Ожидание — не дольше
// CancelWait и срока аренды исполнителя: операцию без живого исполнителя доведёт перехват аренды.
func (s *OperationService) awaitCancelled(ctx context.Context, id string) (oprec.Op, error) {
	wait := s.CancelWait
	if wait <= 0 {
		wait = defaultCancelWait
	}
	until := time.Now().Add(wait)
	for {
		op, err := s.Records.Read(ctx, s.KV, id)
		if err != nil || op.State == "done" {
			return op, err
		}
		now := time.Now()
		if now.After(until) || op.Lease == nil || now.After(op.Lease.Deadline) {
			return op, nil
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return op, ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *OperationService) retryFailed(r *http.Request, session ngp.Session) (any, int, error) {
	op, err := s.Records.Read(r.Context(), s.KV, r.PathValue("operationId"))
	if err != nil {
		return nil, 0, err
	}
	if err := s.foreignDenied(r.Context(), op, session); err != nil {
		return nil, 0, err
	}
	if op.State != "done" || !slices.ContainsFunc(op.Items, func(item oprec.Item) bool { return item.State == "fail" }) {
		return nil, 0, problem.New(http.StatusConflict, problem.CodeBusy, "Нет неудачных шагов для повтора")
	}
	now := s.now()
	// Повтор — операция того, кто повторил (Т13): он может быть не автором исходной.
	retry := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, CreatedAt: now, State: "running", RetryOf: &op.ID}
	for _, item := range op.Items {
		if item.State != "fail" {
			continue
		}
		item.Index = len(retry.Items)
		item.State = "wait"
		item.Code = nil
		item.Version = retryVersion(op.Items, item)
		if hasPassword(item.Req) {
			item.Action = "unsupported"
		}
		retry.Items = append(retry.Items, item)
	}
	idx, err := s.indexWith(r.Context(), session, stepTargets(retry.Items)...)
	if err != nil {
		return nil, 0, err
	}
	recs, err := s.unitRecords(r.Context(), opplan.Plan{Items: operationPlanItems(retry.Items)})
	if err != nil {
		return nil, 0, err
	}
	idem := oprec.Idem{Key: oprec.IdemKey(retry.Actor, "retry/"+retry.ID), BodyHash: oprec.BodyHash(retry.ID), At: now}
	created, stored, err := s.Records.Create(r.Context(), s.KV, retry, idem, recs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if !created {
		return nil, 0, problem.New(http.StatusConflict, problem.CodeBusy, "Повтор уже создан")
	}
	return s.start(r.Context(), *stored, idx, nil, false, session)
}

func retryVersion(items []oprec.Item, failed oprec.Item) string {
	version := failed.Version
	for _, item := range items {
		if item.Index < failed.Index && item.TargetID == failed.TargetID && item.State == "ok" && item.Version != "" {
			version = item.Version
		}
	}
	return version
}

// stepTargets — объекты, которые шаги ищут в индексе: цели и созданные объекты. Повтор, откат и
// redo операции, только что завершённой на другом экземпляре, ждут их в индексе (ADR-024).
func stepTargets(items []oprec.Item) []string {
	var uids []string
	for _, item := range items {
		uids = append(uids, item.TargetID)
		if item.CreatedID != nil {
			uids = append(uids, *item.CreatedID)
		}
	}
	return uids
}

func operationPlanItems(items []oprec.Item) []opplan.Item {
	plan := make([]opplan.Item, 0, len(items))
	for _, item := range items {
		plan = append(plan, opplan.Item{Request: opplan.OperationItemRequest{UID: item.TargetID}})
	}
	return plan
}

func (s *OperationService) revert(r *http.Request, session ngp.Session) (any, int, error) {
	return s.revertRedo(r, session, false)
}

func (s *OperationService) redo(r *http.Request, session ngp.Session) (any, int, error) {
	return s.revertRedo(r, session, true)
}

func (s *OperationService) revertRedo(r *http.Request, session ngp.Session, redo bool) (any, int, error) {
	op, err := s.Records.Read(r.Context(), s.KV, r.PathValue("operationId"))
	if err != nil {
		return nil, 0, err
	}
	history, err := s.Records.ReadHistory(r.Context(), s.KV)
	if err != nil {
		return nil, 0, err
	}
	now := s.now()
	newOp := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: op.Actor, CreatedAt: now, State: "running"}
	if redo {
		newOp.RedoOf = &op.ID
		history, err = s.Records.StartRedo(r.Context(), s.KV, op, history, newOp.ID, now, session.Login)
	} else {
		newOp.RevertOf = &op.ID
		history, err = s.Records.StartRevert(r.Context(), s.KV, op, history, newOp.ID, now, session.Login)
	}
	if err != nil {
		return nil, 0, err
	}
	if redo {
		for _, item := range op.Items {
			if item.State == "ok" {
				item.Index = len(newOp.Items)
				item.State = "wait"
				newOp.Items = append(newOp.Items, item)
			}
		}
	} else {
		for i := len(op.Items) - 1; i >= 0; i-- {
			item := op.Items[i]
			if item.State == "ok" {
				item.Index = len(newOp.Items)
				item.State = "wait"
				newOp.Items = append(newOp.Items, item)
			}
		}
	}
	idx, err := s.indexWith(r.Context(), session, stepTargets(newOp.Items)...)
	if err != nil {
		return nil, 0, err
	}
	recs, err := s.unitRecords(r.Context(), opplan.Plan{Items: operationPlanItems(newOp.Items)})
	if err != nil {
		return nil, 0, err
	}
	idem := oprec.Idem{Key: oprec.IdemKey(op.Actor, "history/"+newOp.ID), BodyHash: oprec.BodyHash(newOp.ID), At: now}
	created, stored, err := s.Records.Create(r.Context(), s.KV, newOp, idem, recs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if !created {
		return nil, 0, problem.New(http.StatusConflict, problem.CodeBusy, "Откат или повтор уже создан")
	}
	return s.start(r.Context(), *stored, idx, nil, false, session)
}

// render — операция в ответе. viewer — логин того, кто смотрит: revertible и redoable
// считаются по его стопке (Т13).
func (s *OperationService) render(ctx context.Context, op oprec.Op, viewer string) map[string]any {
	history, _ := s.Records.ReadHistory(ctx, s.KV)
	items := make([]any, 0, len(op.Items))
	for _, item := range op.Items {
		state := item.State
		if state == "" {
			state = "wait"
		}
		out := map[string]any{"index": item.Index, "targetId": item.TargetID, "state": state, "code": item.Code}
		if item.Version != "" {
			out["version"] = item.Version
		}
		if item.CreatedID != nil {
			out["createdId"] = *item.CreatedID
		}
		if item.Params != nil {
			out["params"] = item.Params
		}
		items = append(items, out)
	}
	return map[string]any{
		"id": op.ID, "actor": op.Actor, "state": op.State, "createdAt": op.CreatedAt, "finishedAt": op.FinishedAt,
		"revertOf": op.RevertOf, "retryOf": op.RetryOf, "redoOf": op.RedoOf,
		"total": len(op.Items), "done": countOperationItems(op.Items, "ok", "fail", "cancel"),
		"ok": countOperationItems(op.Items, "ok"), "failed": countOperationItems(op.Items, "fail"),
		"cancelled": countOperationItems(op.Items, "cancel"), "items": items, "single": op.Single,
		"revertible": oprec.RevertReason(op, history, s.now(), viewer) == "", "redoable": oprec.RedoReason(op, history, s.now(), viewer) == "",
	}
}

func countOperationItems(items []oprec.Item, states ...string) int {
	count := 0
	for _, item := range items {
		if slices.Contains(states, item.State) {
			count++
		}
	}
	return count
}

type operationPlanSource struct {
	idx     *index.Index
	catalog *kinds.Catalog
	missing *[]string // uid, которых нет в индексе; nil — не запоминать
}

func (s operationPlanSource) Unit(uid string) (index.Entry, bool) {
	entry, err := s.idx.Get(uid)
	if err != nil && s.missing != nil {
		*s.missing = append(*s.missing, uid)
	}
	return entry, err == nil
}
func (s operationPlanSource) Kind(code string) ([]byte, bool) {
	if s.catalog == nil {
		return nil, false
	}
	return s.catalog.Kind(code)
}
