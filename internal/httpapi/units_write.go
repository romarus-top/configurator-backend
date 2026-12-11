package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/opstep"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/unitcreate"
	"configurator-backend/internal/unitpatch"
	"configurator-backend/internal/unitver"
)

type unitsCreateRequest struct {
	IdempotencyKey string                  `json:"idempotencyKey"`
	Items          []unitcreate.UnitCreate `json:"items"`
}

type objectsDeleteRequest struct {
	IdempotencyKey string `json:"idempotencyKey"`
	Items          []struct {
		ID      string         `json:"id"`
		Version string         `json:"version"`
		Options map[string]any `json:"options"`
	} `json:"items"`
}

func unitsWriteHandlers(service *OperationService, sessions Sessions) map[string]http.Handler {
	return map[string]http.Handler{
		"createUnits":   operationHandler(service, sessions, (*OperationService).createUnits),
		"deleteUnit":    operationHandler(service, sessions, (*OperationService).deleteUnit),
		"deleteObjects": operationHandler(service, sessions, (*OperationService).deleteObjects),
		"getCreatable":  operationHandler(service, sessions, (*OperationService).getCreatable),
		"validateUnits": operationHandler(service, sessions, (*OperationService).validateUnits),
		"moveUnit":      operationHandler(service, sessions, (*OperationService).moveUnit),
		"runUnitAction": operationHandler(service, sessions, (*OperationService).runUnitAction),
		"runKindAction": operationHandler(service, sessions, (*OperationService).runKindAction),
	}
}

func decodeWriteBody(r *http.Request, target any) error {
	body, err := rawRequestBody(r)
	if err != nil {
		return err
	}
	return decodeWriteBytes(body, target)
}

// decodeOptionalWriteBody — тело, необязательное по контракту: без него target не меняется.
func decodeOptionalWriteBody(r *http.Request, target any) error {
	body, err := rawRequestBody(r)
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		return err
	}
	return decodeWriteBytes(body, target)
}

func decodeWriteBytes(body []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, err.Error())
	}
	return nil
}

func namedBodyHash(operation string, body []byte) string {
	wrapped, _ := json.Marshal(map[string]json.RawMessage{operation: body})
	return oprec.BodyHash(wrapped)
}

func rawRequestBody(r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 {
		return nil, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "тело запроса не прочитано")
	}
	return body, nil
}

func (s *OperationService) createUnits(r *http.Request, session ngp.Session) (any, int, error) {
	body, err := rawRequestBody(r)
	if err != nil {
		return nil, 0, err
	}
	var req unitsCreateRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, err.Error())
	}
	if len(req.Items) == 0 {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "items пуст")
	}
	if len(req.IdempotencyKey) > 0 && len(req.IdempotencyKey) < 8 {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "idempotencyKey короче восьми символов")
	}
	hash := namedBodyHash("createUnits", body)
	now := s.now()
	if req.IdempotencyKey != "" {
		existing, _, err := s.Records.LookupIdem(r.Context(), s.KV, oprec.IdemKey(session.Login, req.IdempotencyKey), hash, now)
		if err != nil {
			return nil, 0, err
		}
		if existing != nil {
			if existing.State != "done" {
				return s.render(r.Context(), *existing, session.Login), http.StatusAccepted, nil
			}
			// Операцию мог выполнить другой экземпляр: его итога в индексе ещё нет (симптом 3 ADR-024).
			idx, err := s.indexWith(r.Context(), session, createdUIDs(*existing)...)
			if err != nil {
				return nil, 0, err
			}
			response, err := s.renderCreatedUnits(r.Context(), *existing, req.Items, idx, session, false)
			return response, http.StatusOK, err
		}
	}
	idx, checked, err := s.checkCreate(r.Context(), session, req.Items)
	if err != nil {
		return nil, 0, err
	}
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, Single: true, CreatedAt: now, State: "running"}
	secrets := map[int]json.RawMessage{}
	for i, result := range checked {
		row := i
		if result.Failed != nil {
			params := maps.Clone(result.Failed.Params)
			if params == nil {
				params = map[string]any{}
			}
			params["field"] = result.Failed.Field
			code := result.Failed.Code
			op.Pre = append(op.Pre, oprec.Item{Index: len(op.Pre), Row: &row, Action: "createUnit", State: "fail", Code: &code, Params: params})
			continue
		}
		for _, step := range result.Plan {
			item := oprec.Item{Index: len(op.Items), Row: &row, ParentRef: step.ParentRef, State: "wait"}
			if step.Create != nil {
				item.Action = "createUnit"
				item.TargetID = createTarget(*step.Create)
				item.Req = rawJSONValue(redactValue(map[string]any{
					"kind": step.Create.Kind, "name": stringValue(step.Create.Name), "properties": step.Create.Properties,
				}))
				if hasPassword(item.Req) {
					secrets[item.Index] = rawJSONValue(map[string]any{
						"kind": step.Create.Kind, "name": stringValue(step.Create.Name), "properties": step.Create.Properties,
					})
				}
			} else {
				item.Action = "folders"
				item.Req = rawJSONValue(step.Folders)
			}
			op.Items = append(op.Items, item)
		}
	}
	idem := oprec.Idem{BodyHash: hash, At: now, Wait: true}
	if req.IdempotencyKey != "" {
		idem.Key = oprec.IdemKey(session.Login, req.IdempotencyKey)
	}
	// Цели шагов захватываются в unitver вместе с операцией, как в POST /operations (unitRecords):
	// шаг под существующим родителем (детектор под камерой) отпускает захват родителя
	// (opstep/detector.go, unitRelease), и без захвата итог шага — ErrLost.
	targets := map[string]bool{}
	for _, item := range op.Items {
		if item.TargetID != "" {
			targets[item.TargetID] = true
		}
	}
	versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
	unitRecs, err := versions.ReadKeys(r.Context(), s.KV, slices.Sorted(maps.Keys(targets)))
	if err != nil {
		return nil, 0, err
	}
	created, existing, err := s.Records.Create(r.Context(), s.KV, op, idem, unitRecs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if !created {
		return s.render(r.Context(), *existing, session.Login), http.StatusAccepted, nil
	}
	finished, err := s.runDirect(*existing, idx, secrets, session)
	if err != nil {
		return nil, 0, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
	}
	// Камера уже создана: отказ снять находку (её снял другой запрос, SharedKV недоступен) не делает
	// создание ошибкой — находка останется в списке до следующего поиска.
	if err := s.takeCreatedCandidates(r.Context(), idx, req.Items, finished); err != nil {
		slog.Warn("поиск: находка не снята после создания", "operation", finished.ID, "error", err)
	}
	current, err := s.Source.Index(r.Context(), session)
	if err != nil {
		return nil, 0, err
	}
	response, err := s.renderCreatedUnits(r.Context(), finished, req.Items, current, session, true)
	if err != nil {
		return nil, 0, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
	}
	return response, http.StatusOK, nil
}

// checkCreate проверяет строки по индексу. Проверка не нашла объект, на который ссылается
// запрос (родитель, домен, папка, хранилище, x-ref схемы), — после недавней записи она ждёт его
// в индексе и повторяется (симптом 1 ADR-024).
func (s *OperationService) checkCreate(ctx context.Context, session ngp.Session, items []unitcreate.UnitCreate) (*index.Index, []unitcreate.RowResult, error) {
	idx, err := s.Source.Index(ctx, session)
	if err != nil {
		return nil, nil, err
	}
	recorder := &missRecorder{Index: idx}
	checked, err := s.checkCreateRows(ctx, items, recorder)
	if err != nil {
		return nil, nil, err
	}
	if next, waited := s.Miss.Await(ctx, s.Source, session, idx, recorder.missing); waited {
		idx = next
		if checked, err = s.checkCreateRows(ctx, items, idx); err != nil {
			return nil, nil, err
		}
	}
	if err := s.checkAttachExisting(ctx, idx, items, checked); err != nil {
		return nil, nil, err
	}
	return idx, checked, nil
}

// createdUIDs — uid объектов, созданных операцией.
func createdUIDs(op oprec.Op) []string {
	var uids []string
	for _, item := range op.Items {
		if item.CreatedID != nil {
			uids = append(uids, *item.CreatedID)
		}
	}
	return uids
}

func createTarget(row unitcreate.UnitCreate) string {
	if row.ParentID != nil {
		return *row.ParentID
	}
	if server, _ := row.Properties["serverId"].(string); server != "" {
		return server
	}
	return row.DomainID
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *OperationService) runDirect(op oprec.Op, idx *index.Index, secrets map[int]json.RawMessage, session ngp.Session) (oprec.Op, error) {
	s.Stepper.Register(op, idx, secrets, session)
	return s.Runner.Run(context.Background(), op)
}

type createdUnitsResponse struct {
	Done   []createdRow       `json:"done"`
	Failed []createdRowFailed `json:"failed"`
}

type createdRow struct {
	Index int              `json:"index"`
	Units []map[string]any `json:"units"`
}

type createdRowFailed struct {
	Index  int            `json:"index"`
	Code   string         `json:"code"`
	Field  string         `json:"field,omitempty"`
	Params map[string]any `json:"params,omitempty"`
}

// states дописывает созданным томам состояние из NGP (Т2-1); nil — объекты как в индексе.
func renderCreatedUnits(op oprec.Op, rows []unitcreate.UnitCreate, idx *index.Index, states func([]index.Entry) []index.Entry) (createdUnitsResponse, error) {
	response := createdUnitsResponse{Done: []createdRow{}, Failed: []createdRowFailed{}}
	for row, spec := range rows {
		items := rowItems(op, row)
		failed := firstFailed(items)
		if failed != nil {
			code := "UPSTREAM_UNAVAILABLE"
			if failed.Code != nil {
				code = *failed.Code
			}
			params := maps.Clone(failed.Params)
			field, _ := params["field"].(string)
			delete(params, "field")
			if field == "" {
				field = createdFailureField(op, *failed, spec)
			}
			if len(params) == 0 {
				params = nil
			}
			response.Failed = append(response.Failed, createdRowFailed{Index: row, Code: code, Field: field, Params: params})
			continue
		}
		created := createdRow{Index: row, Units: []map[string]any{}}
		var entries []index.Entry
		for _, item := range items {
			if item.Action != "createUnit" || item.CreatedID == nil {
				continue
			}
			entry, err := createdEntry(idx, item)
			if err != nil {
				return createdUnitsResponse{}, fmt.Errorf("шаг %d %s %s: %w", item.Index, item.Action, *item.CreatedID, err)
			}
			entries = append(entries, entry)
		}
		if states != nil {
			entries = states(entries)
		}
		for _, entry := range entries {
			unit := renderUnit(entry)
			unit["hasChildren"] = unitHasChildren(idx, entry)
			created.Units = append(created.Units, unit)
		}
		response.Done = append(response.Done, created)
	}
	return response, nil
}

// rebuild разрешает пересобрать индекс, если в нём нет созданных объектов; повтор его не просит.
func (s *OperationService) renderCreatedUnits(ctx context.Context, op oprec.Op, rows []unitcreate.UnitCreate, idx *index.Index, session ngp.Session, rebuild bool) (createdUnitsResponse, error) {
	var states func([]index.Entry) []index.Entry
	if s.Runner != nil && s.Runner.Conn != nil {
		// ctx уже несёт токен сессии: обработчик вызывается внутри Sessions.Do (operations.go:76).
		states = func(entries []index.Entry) []index.Entry {
			return readVolumeStatesSettled(ctx, s.Runner.Conn, idx, entries, createdVolumeStateWait)
		}
	}
	response, err := renderCreatedUnits(op, rows, idx, states)
	if err == nil {
		return response, nil
	}
	// Повтор по idempotencyKey: операцию мог выполнить другой экземпляр, и ожидание не дождалось
	// её итога. Тогда прежний отказ: пересборка индекса домена целиком стоила бы минуты на большом
	// домене (ADR-024, вопрос 5; ответ владельца 2026-11-28).
	if !rebuild {
		return createdUnitsResponse{}, err
	}
	if refreshErr := s.Stepper.refreshCreated(ctx, s.Runner.Conn, op); refreshErr != nil {
		return createdUnitsResponse{}, err
	}
	current, sourceErr := s.Source.Index(ctx, session)
	if sourceErr != nil {
		return createdUnitsResponse{}, sourceErr
	}
	if states != nil {
		states = func(entries []index.Entry) []index.Entry {
			return readVolumeStatesSettled(ctx, s.Runner.Conn, current, entries, createdVolumeStateWait)
		}
	}
	return renderCreatedUnits(op, rows, current, states)
}

func createdEntry(idx *index.Index, item oprec.Item) (index.Entry, error) {
	entry, err := idx.Get(*item.CreatedID)
	if err == nil {
		// Номер созданной камеры индекс берёт из ListCameras.display_id (К-20, поправка Б1-2); пока
		// ListCameras его не отдал, ответ показывает номер строки (резерв или запрос) — П13-21.
		if entry.Kind == "camera" {
			if _, exists := entry.Properties["identifier"]; !exists {
				var undo map[string]any
				_ = json.Unmarshal(item.Undo.Before, &undo)
				if identifier, _ := undo["identifier"].(string); identifier != "" {
					entry.Properties["identifier"] = identifier
				}
			}
		}
		return entry, nil
	}
	var body struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(item.Req, &body) != nil || body.Kind != "camera" {
		return index.Entry{}, err
	}
	var undo map[string]any
	_ = json.Unmarshal(item.Undo.Before, &undo)
	identifier, _ := undo["identifier"].(string)
	if entry, ok := idx.ByIdentifierAndServer(identifier, item.TargetID); ok {
		return entry, nil
	}
	return index.Entry{}, fmt.Errorf("камера %s на %s не найдена: %w", identifier, item.TargetID, err)
}

func rowItems(op oprec.Op, row int) []oprec.Item {
	items := make([]oprec.Item, 0, len(op.Pre)+len(op.Items))
	for _, item := range append(slices.Clone(op.Pre), op.Items...) {
		if item.Row != nil && *item.Row == row {
			items = append(items, item)
		}
	}
	return items
}

func firstFailed(items []oprec.Item) *oprec.Item {
	for i := range items {
		if items[i].State == "fail" && items[i].Action != "removed" {
			return &items[i]
		}
	}
	return nil
}

func createdFailureField(op oprec.Op, failed oprec.Item, spec unitcreate.UnitCreate) string {
	if failed.Action == "folders" {
		return "/folders/0"
	}
	local := 0
	for _, item := range rowItems(op, *failed.Row) {
		if item.Action != "createUnit" && item.Action != "folders" {
			continue
		}
		if item.Index == failed.Index {
			path := createStepPath(spec, local)
			if failed.Code != nil && *failed.Code == "DISK_TAKEN" {
				path += "/properties/disk"
			}
			return path
		}
		local++
	}
	return ""
}

func createStepPath(spec unitcreate.UnitCreate, wanted int) string {
	local := 0
	var visit func(unitcreate.UnitCreate, string) string
	visit = func(row unitcreate.UnitCreate, at string) string {
		if local == wanted {
			return at
		}
		local++
		if len(row.Folders) > 0 {
			if local == wanted {
				return "/folders/0"
			}
			local++
		}
		for i, child := range row.Children {
			if path := visit(child, at+"/children/"+strconv.Itoa(i)); path != "" {
				return path
			}
		}
		return ""
	}
	return visit(spec, "")
}

func (s *OperationService) deleteUnit(r *http.Request, session ngp.Session) (any, int, error) {
	ifMatch, ok := parseIfMatch(r.Header.Get("If-Match"))
	if !ok {
		return nil, 0, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match с версией объекта")
	}
	uid := r.PathValue("uid")
	idx, err := s.indexWith(r.Context(), session, uid)
	if err != nil {
		return nil, 0, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Объект не найден")
	}
	// ../consolem/api/BACKEND.md:165: без deleteOptions незнаком любой параметр, кроме moveTo;
	// keepFiles — у тома и хранилищ (vms.volume/1 1.6, vms.archive/1 1.2), только true или false.
	params := map[string]any{}
	for name, values := range r.URL.Query() {
		if name == "moveTo" {
			continue
		}
		value := any(strings.Join(values, ","))
		if parsed, err := strconv.ParseBool(values[0]); err == nil && len(values) == 1 && (values[0] == "true" || values[0] == "false") {
			value = parsed
		}
		params[name] = value
	}
	if _, field := opstep.DeleteParams(entry.Kind, params); field != "" {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Параметр удаления не поддерживается")
		p.Field = field
		return nil, 0, p
	}
	deleteReq, err := json.Marshal(params)
	if err != nil {
		return nil, 0, err
	}
	if err := requireCapability(s, entry.Kind, "delete"); err != nil {
		return nil, 0, err
	}
	if err := s.folderAdmin(r.Context(), entry); err != nil {
		return nil, 0, err
	}
	children, err := childrenByParent(idx)
	if err != nil {
		return nil, 0, err
	}
	uids := subtreeIDs(children, uid)
	versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
	recs, err := versions.ReadKeys(r.Context(), s.KV, uids)
	if err != nil {
		return nil, 0, err
	}
	for _, uid := range uids {
		if _, ok := recs[uid]; !ok {
			recs[uid] = unitver.Record{}
		}
	}
	current := index.ApplyRecord(entry, recs[uid])
	if current.Version != ifMatch {
		pr := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
		pr.Current = renderUnit(current)
		return nil, 0, pr
	}
	if held, err := s.heldFolder(r.Context(), idx, uids); err != nil {
		return nil, 0, err
	} else if held != "" {
		return nil, 0, heldFolderProblem(held)
	}
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, Single: true, CreatedAt: s.now(), State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: uid, Action: "delete", Req: json.RawMessage(deleteReq), State: "wait", Version: ifMatch,
	}}}
	_, existing, err := s.Records.Create(r.Context(), s.KV, op, oprec.Idem{}, recs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	finished, err := s.runDirect(*existing, idx, nil, session)
	if err != nil {
		return nil, 0, err
	}
	if failed := firstFailed(finished.Items); failed != nil {
		return nil, 0, itemProblem(*failed)
	}
	return nil, http.StatusNoContent, nil
}

func (s *OperationService) deleteObjects(r *http.Request, session ngp.Session) (any, int, error) {
	body, err := rawRequestBody(r)
	if err != nil {
		return nil, 0, err
	}
	var req objectsDeleteRequest
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, err.Error())
	}
	if len(req.IdempotencyKey) < 8 || len(req.Items) == 0 || len(req.Items) > 500 {
		return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "неверный ключ или число объектов")
	}
	hash := namedBodyHash("deleteObjects", body)
	now := s.now()
	existing, _, err := s.Records.LookupIdem(r.Context(), s.KV, oprec.IdemKey(session.Login, req.IdempotencyKey), hash, now)
	if err != nil {
		return nil, 0, err
	}
	if existing != nil {
		return renderDeletedObjects(*existing), http.StatusOK, nil
	}
	rowIDs := make([]string, 0, len(req.Items))
	for _, row := range req.Items {
		rowIDs = append(rowIDs, row.ID)
	}
	idx, err := s.indexWith(r.Context(), session, rowIDs...)
	if err != nil {
		return nil, 0, err
	}
	children, err := childrenByParent(idx)
	if err != nil {
		return nil, 0, err
	}
	idSet := map[string]bool{}
	for _, row := range req.Items {
		if _, getErr := idx.Get(row.ID); getErr == nil {
			for _, uid := range subtreeIDs(children, row.ID) {
				idSet[uid] = true
			}
		}
	}
	ids := slices.Sorted(maps.Keys(idSet))
	versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
	allRecs, err := versions.ReadKeys(r.Context(), s.KV, ids)
	if err != nil {
		return nil, 0, err
	}
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, CreatedAt: now, State: "running"}
	covered := map[string]bool{}
	unitRecs := map[string]unitver.Record{}
	for i, row := range req.Items {
		rowNumber := i
		entry, getErr := idx.Get(row.ID)
		if getErr != nil && s.Rules != nil {
			// Правило не входит в индекс объектов: его существование проверяется парой SharedKV + MacroConfig.
			if len(row.Options) > 0 {
				_, ruleErr := s.Rules.Get(r.Context(), session, row.ID, nil)
				if ruleErr == nil {
					op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "VALIDATION_FAILED", map[string]any{"field": "options"}))
					continue
				}
			} else {
				ruleErr := s.Rules.Delete(r.Context(), session, row.ID, row.Version)
				if ruleErr == nil {
					op.Pre = append(op.Pre, oprec.Item{Index: len(op.Pre), Row: &rowNumber, TargetID: row.ID, Action: "delete", State: "ok"})
					continue
				}
				op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, deleteRuleFailureCode(ruleErr), nil))
				continue
			}
		}
		if getErr != nil {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "NOT_FOUND", nil))
			continue
		}
		// ../consolem/api/BACKEND.md:165: без deleteOptions любой непустой options отклоняет только свою строку;
		// keepFiles — у тома и хранилищ (opstep.DeleteParams).
		if _, field := opstep.DeleteParams(entry.Kind, row.Options); field != "" {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "VALIDATION_FAILED", map[string]any{"field": field}))
			continue
		}
		rowReq := json.RawMessage(`{}`)
		if len(row.Options) > 0 {
			if rowReq, err = json.Marshal(row.Options); err != nil {
				return nil, 0, err
			}
		}
		current := index.ApplyRecord(entry, allRecs[row.ID])
		if current.Version != row.Version {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "VERSION_MISMATCH", nil))
			continue
		}
		if held, err := s.heldFolder(r.Context(), idx, subtreeIDs(children, row.ID)); err != nil {
			return nil, 0, err
		} else if held != "" {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "BUSY", map[string]any{"targetId": held}))
			continue
		}
		if !hasCapability(s, entry.Kind, "delete") {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "NOT_SUPPORTED", map[string]any{"capability": "delete"}))
			continue
		}
		if covered[row.ID] {
			op.Pre = append(op.Pre, oprec.Item{Index: len(op.Pre), Row: &rowNumber, TargetID: row.ID, Action: "cascade", State: "ok"})
			continue
		}
		uids := subtreeIDs(children, row.ID)
		recs := map[string]unitver.Record{}
		for _, uid := range uids {
			recs[uid] = allRecs[uid]
		}
		_, _, conflictUID, acquireErr := versions.PrepareAcquire(r.Context(), s.KV, recs, uids, "op/"+op.ID)
		if acquireErr != nil {
			return nil, 0, acquireErr
		}
		if conflictUID != "" {
			op.Pre = append(op.Pre, failedDeleteItem(len(op.Pre), rowNumber, row.ID, "BUSY", map[string]any{"targetId": conflictUID}))
			continue
		}
		for _, uid := range uids {
			covered[uid] = true
			unitRecs[uid] = recs[uid]
		}
		op.Items = append(op.Items, oprec.Item{Index: len(op.Items), Row: &rowNumber, TargetID: row.ID, Action: "delete", Req: rowReq, State: "wait", Version: row.Version})
	}
	idem := oprec.Idem{Key: oprec.IdemKey(session.Login, req.IdempotencyKey), BodyHash: hash, At: now, Wait: true}
	created, existing, err := s.Records.Create(r.Context(), s.KV, op, idem, unitRecs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if !created {
		return renderDeletedObjects(*existing), http.StatusOK, nil
	}
	finished, err := s.runDirect(*existing, idx, nil, session)
	if err != nil {
		return nil, 0, err
	}
	return renderDeletedObjects(finished), http.StatusOK, nil
}

func deleteRuleFailureCode(err error) string {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Code
	}
	return "UPSTREAM_UNAVAILABLE"
}

// heldFolder — папка поддерева, в которую невыполненный шаг работающей операции кладёт объект (К5).
// Операции читаются, только если в поддереве есть папка: остальные удаления SharedKV не перебирают.
func (s *OperationService) heldFolder(ctx context.Context, idx *index.Index, uids []string) (string, error) {
	var folders []string
	for _, uid := range uids {
		if entry, err := idx.Get(uid); err == nil && entry.Kind == "folder" {
			folders = append(folders, uid)
		}
	}
	if len(folders) == 0 {
		return "", nil
	}
	return s.Records.PendingFolderTarget(ctx, s.KV, folders)
}

func heldFolderProblem(uid string) *problem.Problem {
	p := problem.New(http.StatusConflict, problem.CodeBusy, "В папку кладёт объект ещё не выполненный шаг операции")
	p.Params = map[string]any{"targetId": uid}
	return p
}

func failedDeleteItem(index, row int, uid, code string, params map[string]any) oprec.Item {
	return oprec.Item{Index: index, Row: &row, TargetID: uid, Action: "delete", State: "fail", Code: &code, Params: params}
}

// deletedFailed — строка отказа POST /objects/delete. Порядок полей — как в контракте ({id, code}):
// тесты consolem сравнивают строки JSON целиком (api-storage.js:436), а map[string]any сортирует ключи.
type deletedFailed struct {
	ID   string `json:"id"`
	Code string `json:"code"`
}

func renderDeletedObjects(op oprec.Op) map[string]any {
	done := []string{}
	failed := []deletedFailed{}
	rows := []oprec.Item{}
	for _, item := range append(slices.Clone(op.Pre), op.Items...) {
		if item.Row != nil {
			rows = append(rows, item)
		}
	}
	// Порядок строк запроса: каскад дочернего объекта лежит в Pre, но идёт после строки родителя
	// (../consolem/tests/api-bulk.js:28).
	slices.SortStableFunc(rows, func(a, b oprec.Item) int { return *a.Row - *b.Row })
	for _, item := range rows {
		if item.State == "ok" {
			done = append(done, item.TargetID)
			continue
		}
		if item.State == "fail" && item.Action != "removed" {
			code := "UPSTREAM_UNAVAILABLE"
			if item.Code != nil {
				code = *item.Code
			}
			failed = append(failed, deletedFailed{ID: item.TargetID, Code: code})
		}
	}
	return map[string]any{"done": done, "failed": failed}
}

func childrenByParent(idx *index.Index) (map[string][]string, error) {
	page, err := idx.List(index.Filter{}, "", 10000)
	if err != nil {
		return nil, err
	}
	if page.NextCursor != "" {
		return nil, errors.New("httpapi: список объектов домена обрезан")
	}
	children := map[string][]string{}
	for _, item := range page.Items {
		children[item.Entry.ParentID] = append(children[item.Entry.ParentID], item.Entry.UID)
	}
	return children, nil
}

func subtreeIDs(children map[string][]string, root string) []string {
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

func hasCapability(s *OperationService, kind, capability string) bool {
	raw, ok := s.Catalog.Kind(kind)
	if !ok {
		return false
	}
	var doc struct {
		Capabilities []string `json:"capabilities"`
	}
	return json.Unmarshal(raw, &doc) == nil && slices.Contains(doc.Capabilities, capability)
}

func requireCapability(s *OperationService, kind, capability string) error {
	if hasCapability(s, kind, capability) {
		return nil
	}
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Возможность вида не поддерживается")
	p.Field = "/kind"
	p.Params = map[string]any{"capability": capability}
	return p
}

func itemProblem(item oprec.Item) error {
	code := "UPSTREAM_UNAVAILABLE"
	if item.Code != nil {
		code = *item.Code
	}
	status := http.StatusUnprocessableEntity
	switch code {
	case "BUSY", "SELF_LOCKOUT", "SERVER_OFFLINE", "DEVICE_OFFLINE":
		status = http.StatusConflict
	case "VERSION_MISMATCH":
		status = http.StatusPreconditionFailed
	case "NOT_FOUND":
		status = http.StatusNotFound
	case "PERMISSION_DENIED":
		// В-В3: AddNode и DropNode без права управлять доменом (Д1-3).
		status = http.StatusForbidden
	case "UPSTREAM_UNAVAILABLE":
		status = http.StatusServiceUnavailable
	}
	p := problem.New(status, code, "Шаг операции не выполнен")
	p.Params = maps.Clone(item.Params)
	if field, _ := p.Params["field"].(string); field != "" {
		p.Field = field
		delete(p.Params, "field")
	}
	return p
}

type eTaggedResponse struct {
	Body    any
	Version string
}

func (s *OperationService) getCreatable(r *http.Request, session ngp.Session) (any, int, error) {
	idx, err := s.Source.Index(r.Context(), session)
	if err != nil {
		return nil, 0, err
	}
	parent, err := idx.Get(r.PathValue("uid"))
	if err != nil {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Объект не найден")
	}
	var catalog struct {
		Items []struct {
			Kind          string          `json:"kind"`
			CreateParents []*string       `json:"createParents"`
			Capabilities  []string        `json:"capabilities"`
			Schema        json.RawMessage `json:"schema"`
		} `json:"items"`
	}
	if err := json.Unmarshal(s.Catalog.List(), &catalog); err != nil {
		return nil, 0, err
	}
	parentKind := &parent.Kind
	if parent.Kind == "domain" {
		parentKind = nil
	}
	items := []map[string]any{}
	for _, kind := range catalog.Items {
		if !slices.Contains(kind.Capabilities, "create") || !hasParentKind(kind.CreateParents, parentKind) {
			continue
		}
		item := map[string]any{"kind": kind.Kind, "allowed": true}
		if len(kind.Schema) > 0 {
			item["schema"] = kind.Schema
		}
		items = append(items, item)
	}
	return map[string]any{"items": items}, http.StatusOK, nil
}

func hasParentKind(parents []*string, wanted *string) bool {
	for _, parent := range parents {
		if parent == nil && wanted == nil || parent != nil && wanted != nil && *parent == *wanted {
			return true
		}
	}
	return false
}

type unitRefLookup struct {
	idx     *index.Index
	catalog *kinds.Catalog
	missing *[]string // uid, которых нет в индексе; nil — не запоминать
}

func (l unitRefLookup) Exists(uid string, ref unitpatch.Ref) bool {
	entry, err := l.idx.Get(uid)
	if err != nil && l.missing != nil {
		*l.missing = append(*l.missing, uid)
	}
	if err != nil || len(ref.Kinds) > 0 && !slices.Contains(ref.Kinds, entry.Kind) {
		return false
	}
	if len(ref.Implements) == 0 {
		return true
	}
	raw, ok := l.catalog.Kind(entry.Kind)
	if !ok {
		return false
	}
	var doc struct {
		Implements []string `json:"implements"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return false
	}
	for _, profile := range ref.Implements {
		if slices.Contains(doc.Implements, profile) {
			return true
		}
	}
	return false
}

type unitsValidateRequest struct {
	Items []struct {
		UID    string                 `json:"uid"`
		Patch  json.RawMessage        `json:"patch"`
		Create *unitcreate.UnitCreate `json:"create"`
	} `json:"items"`
}

type validateRowResult struct {
	Index  int                    `json:"index"`
	OK     bool                   `json:"ok"`
	Errors []problem.ProblemError `json:"errors,omitempty"`
}

func (s *OperationService) validateUnits(r *http.Request, session ngp.Session) (any, int, error) {
	var req unitsValidateRequest
	if err := decodeWriteBody(r, &req); err != nil {
		return nil, 0, err
	}
	for i, row := range req.Items {
		if row.Create != nil && len(row.Patch) > 0 || row.Create == nil && (row.UID == "" || len(row.Patch) == 0) {
			p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "В строке либо правка, либо создание")
			p.Field = "/items/" + strconv.Itoa(i)
			return nil, 0, p
		}
	}
	idx, err := s.Source.Index(r.Context(), session)
	if err != nil {
		return nil, 0, err
	}
	var missing []string
	results, err := s.validateRows(r.Context(), req, idx, &missing)
	if err != nil {
		return nil, 0, err
	}
	// ADR-024: строка ссылается на объект, созданный мгновение назад на другом экземпляре, —
	// после недавней записи ждём его в индексе и проверяем строки заново, как POST /units.
	if next, waited := s.Miss.Await(r.Context(), s.Source, session, idx, missing); waited {
		if results, err = s.validateRows(r.Context(), req, next, nil); err != nil {
			return nil, 0, err
		}
	}
	return map[string]any{"items": results}, http.StatusOK, nil
}

// validateRows проверяет строки POST /units/validate по индексу; missing (если не nil) получает
// uid, которых проверка не нашла.
func (s *OperationService) validateRows(ctx context.Context, req unitsValidateRequest, idx *index.Index, missing *[]string) ([]validateRowResult, error) {
	results := make([]validateRowResult, 0, len(req.Items))
	for i, row := range req.Items {
		result := validateRowResult{Index: i}
		if row.Create != nil {
			recorder := &missRecorder{Index: idx}
			checked, err := unitcreate.Check([]unitcreate.UnitCreate{*row.Create}, recorder, s.Catalog)
			if err != nil {
				return nil, err
			}
			if missing != nil {
				*missing = append(*missing, recorder.missing...)
			}
			result.OK = checked[0].Failed == nil
			if checked[0].Failed != nil {
				result.Errors = []problem.ProblemError{{Code: checked[0].Failed.Code, Field: checked[0].Failed.Field, Params: checked[0].Failed.Params}}
			}
		} else {
			entry, getErr := idx.Get(row.UID)
			if getErr != nil {
				if missing != nil {
					*missing = append(*missing, row.UID)
				}
				result.Errors = []problem.ProblemError{{Code: "NOT_FOUND"}}
			} else {
				kindJSON, _ := s.Catalog.Kind(entry.Kind)
				body, driver := row.Patch, map[string]any(nil)
				if entry.Kind == "camera" {
					body, driver = drvparams.SplitBody(row.Patch)
				}
				_, validation := unitpatch.Validate(kindJSON, patchWritable(entry.Kind), nil, entry.Properties, body, unitRefLookup{idx: idx, catalog: s.Catalog, missing: missing})
				if validation == nil && len(driver) > 0 {
					// drv.* — как в PATCH: по свежему чтению параметров драйвера под сессией запроса.
					fields, err := drvparams.ReadCamera(ctx, s.Runner.Conn, idx, entry)
					if err != nil {
						return nil, err
					}
					_, validation = drvparams.Check(fields, driver)
				}
				result.OK = validation == nil
				if validation != nil {
					result.Errors = validation.Errors
					if len(result.Errors) == 0 {
						result.Errors = []problem.ProblemError{{Code: validation.Code, Field: validation.Field, Params: validation.Params}}
					}
				}
			}
		}
		results = append(results, result)
	}
	return results, nil
}

type unitMoveRequest struct {
	ParentID  *string        `json:"parentId"`
	Endpoints []string       `json:"endpoints,omitempty"`
	Params    map[string]any `json:"params,omitempty"`
}

func checkFolderMoveHTTP(idx *index.Index, entry index.Entry, parentID string) error {
	parent, err := idx.Get(parentID)
	if err != nil {
		return problem.New(http.StatusNotFound, problem.CodeNotFound, "Родительская папка не найдена")
	}
	if parent.DomainID != entry.DomainID {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Папку нельзя перенести в другой домен")
		p.Field = "/parentId"
		return p
	}
	if parent.Kind != "folder" {
		p := problem.New(http.StatusUnprocessableEntity, "PARENT_MISMATCH", "Родителем папки может быть только папка")
		p.Field = "/parentId"
		return p
	}
	for current := parent; ; {
		if current.UID == entry.UID {
			p := problem.New(http.StatusUnprocessableEntity, "PARENT_MISMATCH", "Папку нельзя перенести под себя или потомка")
			p.Field = "/parentId"
			return p
		}
		if current.ParentID == "" {
			return nil
		}
		current, err = idx.Get(current.ParentID)
		if err != nil {
			return nil
		}
	}
}

// folderAdmin — папки ведёт только «Администратор» (роль с unr, api-access.js:300, :323): право
// проверяется до If-Match и до записи в NGP, которое пускает к группам по FEATURE_ACCESS_DEVICES_SETUP
// (../ngp.axxon/BL/NativeBL/GroupManager.cpp:567-571). Шаг операции проверяет то же (opstep.denyFolderStep).
func (s *OperationService) folderAdmin(ctx context.Context, entry index.Entry) error {
	if entry.Kind != "folder" {
		return nil
	}
	admin, err := s.Runner.Conn.IsAdmin(ctx)
	if err != nil {
		return err
	}
	if !admin {
		return problem.New(http.StatusForbidden, problem.CodePermissionDenied, "Папки ведёт только «Администратор»")
	}
	return nil
}

func (s *OperationService) moveUnit(r *http.Request, session ngp.Session) (any, int, error) {
	ifMatch, ok := parseIfMatch(r.Header.Get("If-Match"))
	if !ok {
		return nil, 0, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match с версией объекта")
	}
	var req unitMoveRequest
	if err := decodeWriteBody(r, &req); err != nil {
		return nil, 0, err
	}
	uid := r.PathValue("uid")
	refs := []string{uid}
	if req.ParentID != nil {
		refs = append(refs, *req.ParentID)
	}
	idx, err := s.indexWith(r.Context(), session, refs...)
	if err != nil {
		return nil, 0, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Объект не найден")
	}
	if err := requireCapability(s, entry.Kind, "move"); err != nil {
		return nil, 0, err
	}
	if err := s.folderAdmin(r.Context(), entry); err != nil {
		return nil, 0, err
	}
	if entry.Kind == "folder" {
		if req.ParentID != nil {
			if err := checkFolderMoveHTTP(idx, entry, *req.ParentID); err != nil {
				return nil, 0, err
			}
		}
	} else if req.ParentID != nil {
		parent, getErr := idx.Get(*req.ParentID)
		if getErr != nil || parent.Kind != "domain" || parent.UID != entry.DomainID {
			p := problem.New(http.StatusUnprocessableEntity, "PARENT_MISMATCH", "Сервер принимают только в домен")
			p.Field = "/parentId"
			return nil, 0, p
		}
	}
	if entry.Kind != "server" && entry.Kind != "folder" {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Перенос поддерживается только для сервера и папки")
		p.Field = "/kind"
		p.Params = map[string]any{"capability": "move"}
		return nil, 0, p
	}
	versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
	recs, err := versions.ReadKeys(r.Context(), s.KV, []string{uid})
	if err != nil {
		return nil, 0, err
	}
	current := index.ApplyRecord(entry, recs[uid])
	if current.Version != ifMatch {
		p := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Объект изменился с момента чтения")
		p.Current = renderUnit(current)
		return nil, 0, p
	}
	// Цель шага — внешний uid, как в POST /operations: по TargetID строятся захваты отката, повтора и
	// retryFailed и holds операции. Имя узла NGP шаг находит сам (opstep, moveNodeKey).
	op := oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, Single: true, CreatedAt: s.now(), State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: uid, Action: "move", Req: rawJSONValue(req), State: "wait", Version: ifMatch,
	}}}
	_, existing, err := s.Records.Create(r.Context(), s.KV, op, oprec.Idem{}, recs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	finished, err := s.runDirect(*existing, idx, nil, session)
	if err != nil {
		return nil, 0, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
	}
	if failed := firstFailed(finished.Items); failed != nil {
		return nil, 0, itemProblem(*failed)
	}
	currentIndex, err := s.Source.Index(r.Context(), session)
	if err != nil {
		return nil, 0, err
	}
	updated, err := currentIndex.Get(uid)
	if err != nil {
		return nil, 0, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, err.Error())
	}
	response := renderUnit(updated)
	response["hasChildren"] = unitHasChildren(currentIndex, updated)
	response["version"] = updated.Version
	return eTaggedResponse{Body: response, Version: updated.Version}, http.StatusOK, nil
}

type unitActionRequest struct {
	Params         map[string]any `json:"params"`
	IdempotencyKey string         `json:"idempotencyKey"`
}

type actionDescriptor struct {
	ID        string   `json:"id"`
	Execution string   `json:"execution"`
	Scope     []string `json:"scope"`
	RuleOnly  bool     `json:"ruleOnly"`
	Params    struct {
		Required   []string `json:"required"`
		Properties map[string]struct {
			Enum []any `json:"enum"`
		} `json:"properties"`
	} `json:"params"`
}

// enumContains сравнивает только скалярные значения JSON: объект или массив в параметре
// не равен ни одному значению перечня, а == на них паникует.
func enumContains(allowed []any, value any) bool {
	switch value.(type) {
	case string, float64, bool, nil:
		return slices.Contains(allowed, value)
	}
	return false
}

// enumParamsProblem проверяет параметры с перечнем значений из описания действия до создания
// операции (В-127): неверное значение — 422 в ответе на запрос, а не итогом шага.
// Обязательность параметров без перечня проверяет шаг, как раньше.
func (d actionDescriptor) enumParamsProblem(params map[string]any) error {
	names := slices.Sorted(maps.Keys(d.Params.Properties))
	for _, name := range names {
		allowed := d.Params.Properties[name].Enum
		if len(allowed) == 0 {
			continue
		}
		value, present := params[name]
		if !present && !slices.Contains(d.Params.Required, name) {
			continue
		}
		if present && enumContains(allowed, value) {
			continue
		}
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Недопустимое значение параметра")
		p.Field = "/params/" + name
		return p
	}
	return nil
}

func (s *OperationService) actionDescriptor(kind, action string) (actionDescriptor, bool) {
	raw, ok := s.Catalog.Kind(kind)
	if !ok {
		return actionDescriptor{}, false
	}
	var doc struct {
		Actions []actionDescriptor `json:"actions"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return actionDescriptor{}, false
	}
	for _, descriptor := range doc.Actions {
		if descriptor.ID == action && !descriptor.RuleOnly {
			return descriptor, true
		}
	}
	return actionDescriptor{}, false
}

func (s *OperationService) runUnitAction(r *http.Request, session ngp.Session) (any, int, error) {
	var req unitActionRequest
	if err := decodeWriteBody(r, &req); err != nil {
		return nil, 0, err
	}
	uid := r.PathValue("uid")
	serverRef, _ := req.Params["serverId"].(string)
	idx, err := s.indexWith(r.Context(), session, uid, serverRef)
	if err != nil {
		return nil, 0, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Объект не найден")
	}
	action := r.PathValue("action")
	if action == "format" {
		storage, getErr := idx.Get(entry.ParentID)
		if getErr == nil && storage.Properties["storage"] == "object" {
			return nil, 0, problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "NGP не форматирует object-том")
		}
	}
	descriptor, ok := s.actionDescriptor(entry.Kind, action)
	if !ok || len(descriptor.Scope) > 0 && !slices.Contains(descriptor.Scope, "unit") {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Команда не найдена")
	}
	if err := descriptor.enumParamsProblem(req.Params); err != nil {
		return nil, 0, err
	}
	if entry.Kind == "server" && action == "probe" {
		return s.probeServer(r.Context(), req.Params)
	}
	params := maps.Clone(req.Params)
	if action == "probe" {
		serverID, _ := params["serverId"].(string)
		if serverID == "" {
			serverID, _ = entry.Properties["serverId"].(string)
		}
		if serverID != "" {
			node, err := s.probeNode(r.Context(), idx, serverID)
			if err != nil {
				return nil, 0, err
			}
			params["serverId"] = node
		}
	}
	op, err := s.actionOperation(session, uid, action, params, descriptor.Execution == "longRunning")
	if err != nil {
		return nil, 0, err
	}
	var recs map[string]unitver.Record
	if descriptor.Execution == "longRunning" || entry.Kind == "server" && action == "setLogLevel" {
		versions := unitver.New(unitver.Options{OpLookup: s.Records, Now: s.now})
		recs, err = versions.ReadKeys(r.Context(), s.KV, []string{uid})
		if err != nil {
			return nil, 0, err
		}
		if _, ok := recs[uid]; !ok {
			recs[uid] = unitver.Record{}
		}
	}
	_, existing, err := s.Records.Create(r.Context(), s.KV, op, oprec.Idem{}, recs, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	if descriptor.Execution == "longRunning" {
		s.Stepper.Register(*existing, idx, nil, session)
		s.Runner.Start(backgroundOperation(*existing))
		return s.render(r.Context(), *existing, session.Login), http.StatusAccepted, nil
	}
	finished, err := s.runDirect(*existing, idx, nil, session)
	if err != nil {
		return nil, 0, err
	}
	if failed := firstFailed(finished.Items); failed != nil {
		return nil, 0, itemProblem(*failed)
	}
	return map[string]any{"result": actionResult(finished.Items[0])}, http.StatusOK, nil
}

func (s *OperationService) runKindAction(r *http.Request, session ngp.Session) (any, int, error) {
	var req unitActionRequest
	if err := decodeWriteBody(r, &req); err != nil {
		return nil, 0, err
	}
	kind := r.PathValue("kind")
	action := r.PathValue("action")
	descriptor, ok := s.actionDescriptor(kind, action)
	if !ok || !slices.Contains(descriptor.Scope, "kind") {
		return nil, 0, problem.New(http.StatusNotFound, problem.CodeNotFound, "Команда вида не найдена")
	}
	serverRef, _ := req.Params["serverId"].(string)
	idx, err := s.indexWith(r.Context(), session, serverRef)
	if err != nil {
		return nil, 0, err
	}
	if body, direct, err := s.directKindAction(r.Context(), idx, kind, action, req.Params); direct {
		if err != nil {
			return nil, 0, err
		}
		return body, http.StatusOK, nil
	}
	target, params, err := s.kindActionTarget(r.Context(), idx, kind, req.Params)
	if err != nil {
		return nil, 0, err
	}
	op, err := s.actionOperation(session, target, action, params, false)
	if err != nil {
		return nil, 0, err
	}
	_, existing, err := s.Records.Create(r.Context(), s.KV, op, oprec.Idem{}, nil, s.Runner.Instance)
	if err != nil {
		return nil, 0, err
	}
	finished, err := s.runDirect(*existing, idx, nil, session)
	if err != nil {
		return nil, 0, err
	}
	if failed := firstFailed(finished.Items); failed != nil {
		return nil, 0, itemProblem(*failed)
	}
	return map[string]any{"result": actionResult(finished.Items[0])}, http.StatusOK, nil
}

func (s *OperationService) kindActionTarget(ctx context.Context, idx *index.Index, kind string, input map[string]any) (string, map[string]any, error) {
	params := maps.Clone(input)
	if kind != "camera" {
		return "", nil, problem.New(http.StatusNotFound, problem.CodeNotFound, "Команда вида не найдена")
	}
	serverID, _ := params["serverId"].(string)
	if serverID == "" {
		page, err := idx.List(index.Filter{Kinds: []string{"server"}}, "", 10000)
		if err != nil {
			return "", nil, err
		}
		for _, item := range page.Items {
			allocated, _ := item.Entry.Properties["allocated"].(bool)
			if allocated && item.Entry.Status.Link != "offline" {
				serverID = item.Entry.UID
				break
			}
		}
	}
	if serverID == "" {
		return "", nil, problem.New(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Нет сервера для probe")
	}
	node, err := s.probeNode(ctx, idx, serverID)
	if err != nil {
		return "", nil, err
	}
	params["serverId"] = node
	return node, params, nil
}

func (s *OperationService) probeNode(ctx context.Context, idx *index.Index, serverUID string) (string, error) {
	server, err := idx.Get(serverUID)
	if err == nil && server.Kind != "server" {
		return "", problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "serverId не сервер")
	}
	nodes, err := s.Runner.Conn.EnumerateNodes(ctx)
	if err != nil {
		return "", err
	}
	for _, node := range nodes {
		if node.UID == serverUID || node.Name == serverUID || err == nil && (node.UID == server.NGPUID || node.Name == server.NGPUID) {
			return node.Name, nil
		}
	}
	return "", problem.New(http.StatusNotFound, problem.CodeNotFound, "Сервер для probe не найден")
}

func (s *OperationService) actionOperation(session ngp.Session, uid, action string, params map[string]any, noUndo bool) (oprec.Op, error) {
	if action == "probe" {
		mapped, err := probeParams(params)
		if err != nil {
			return oprec.Op{}, err
		}
		params = mapped
	}
	return oprec.Op{V: oprec.FormatV, ID: operationID(), Actor: session.Login, Single: true, NoUndo: noUndo, CreatedAt: s.now(), State: "running", Items: []oprec.Item{{
		Index: 0, TargetID: uid, Action: "action", Req: rawJSONValue(map[string]any{"id": action, "params": params}), State: "wait",
	}}}, nil
}

func probeParams(params map[string]any) (map[string]any, error) {
	ip, _ := params["ip"].(string)
	port, ok := numericParam(params["port"])
	vendor, _ := params["vendor"].(string)
	if ip == "" || !ok || vendor == "" {
		p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Нужны ip, port и vendor")
		p.Field = "/params/ip"
		return nil, p
	}
	return map[string]any{"connectionInfo": ip + ":" + strconv.Itoa(port), "brand": vendor, "node": params["serverId"]}, nil
}

func numericParam(value any) (int, bool) {
	number, ok := value.(float64)
	return int(number), ok && number > 0 && number <= 65535
}

func actionResult(item oprec.Item) any {
	value, ok := item.Params["result"]
	if !ok {
		return map[string]any{}
	}
	if object, ok := value.(map[string]any); ok {
		return object
	}
	descriptions, ok := value.([]any)
	if !ok || len(descriptions) == 0 {
		return map[string]any{"model": nil}
	}
	result := descriptions[0]
	if object, ok := result.(map[string]any); ok && object["model"] == "" {
		object["model"] = nil
	}
	return result
}
