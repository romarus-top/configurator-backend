package rules

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
)

// HistoryNote — historyNote контракта.
type HistoryNote struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params"`
}

type writeOptions struct {
	checkAuthor bool
	defaultNote map[string]any
}

func (s *Service) Create(ctx context.Context, session ngp.Session, input rulecomp.Content, idx *index.Index) (Rule, error) {
	content, err := normalizeContent(input)
	if err != nil {
		return nil, err
	}
	if err := checkContent(content, idx); err != nil {
		return nil, err
	}
	if err := s.authorizer().CheckAuthor(ctx, session, content, idx); err != nil {
		return nil, err
	}
	id, err := newRuleID()
	if err != nil {
		return nil, err
	}
	epoch, err := newEpoch()
	if err != nil {
		return nil, err
	}
	macro, err := compileContent(id, content, idx)
	if err != nil {
		return nil, err
	}
	order, err := s.nextOrder(ctx)
	if err != nil {
		return nil, err
	}
	_, found, err := s.readRecord(ctx, id)
	if err != nil {
		return nil, err
	}
	if found {
		return nil, busy()
	}
	foundMacros, _, err := s.macros.BatchGetMacros(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if len(foundMacros) != 0 {
		// UUID совпал с чужим макросом: П-33-1 запрещает принимать его за свой.
		return nil, busy()
	}
	now := s.now().UTC()
	owner, err := s.owner()
	if err != nil {
		return nil, err
	}
	record := Record{
		V: RecordVersion, Epoch: epoch, N: 1, Content: content, Enabled: content["enabled"].(bool),
		Order: order, CreatedAt: now, CreatedBy: session.Login, ChangedAt: now, ChangedBy: session.Login,
		Pending: &Pending{Owner: owner, Expected: 0, Deadline: now.Add(s.lease())},
	}
	row, err := setRecordFor(id, record)
	if err != nil {
		return nil, err
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{row})
	if err != nil {
		return nil, err
	}
	if result.Conflict {
		return nil, busy()
	}
	record.Revision = revisionOf(result, RecordKey(id), "")
	// Сначала зона, затем макрос (ADR-032, п. 14): ждём до W = 5 с, пока исполнитель создаст затвор/run.
	if hasGate, hasRun := needsScheduleZones(content); hasGate || hasRun {
		s.waitApplied(ctx, now) // ПП-1: момент до Commit
	}
	_, secondMissing, err := s.macros.BatchGetMacros(ctx, []string{id})
	if err != nil || len(secondMissing) != 1 {
		s.release(ctx, id, record)
		if err != nil {
			return nil, err
		}
		return nil, busy()
	}
	changeErr := s.macros.ChangeMacros(ctx, []ngp.Macro{{MacroConfig: macro}}, nil, nil)
	if knownChangeRefusal(changeErr) {
		s.release(ctx, id, record)
		_ = s.removeRecordAndHistory(ctx, id)
		return nil, changeErr
	}
	written, missing, readErr := s.batchOne(afterUnknownContext(ctx, changeErr), id)
	if readErr != nil {
		return nil, readErr
	}
	if written == nil || len(missing) != 0 {
		_ = s.removeRecordAndHistory(context.WithoutCancel(ctx), id)
		return nil, notFound()
	}
	record.Pending = nil
	record.MacroHash = rulecomp.Hash(written)
	record.History = 1
	entry := HistoryEntry{V: RecordVersion, Number: 1, At: now, By: session.Login,
		Note: map[string]any{"code": "created", "params": map[string]any{}}, Rule: ruleSnapshot(content)}
	if err := s.finishWrite(context.WithoutCancel(ctx), id, record, &entry, nil); err != nil {
		return nil, err
	}
	return s.publicRule(id, record, idx, s.activeMode(ctx)), nil
}

func (s *Service) nextOrder(ctx context.Context) (int, error) {
	maxOrder := 0
	err := s.do(ctx, func(system context.Context) error {
		rows, err := s.kv.KVGet(system, nil, false)
		if err != nil {
			return err
		}
		for _, row := range rows {
			_, number, ok := ParseKey(row.Key)
			if !ok || number != 0 {
				continue
			}
			var record Record
			if json.Unmarshal(row.Value, &record) == nil && record.Order > maxOrder {
				maxOrder = record.Order
			}
		}
		return nil
	})
	return maxOrder + 1, err
}

func (s *Service) Put(ctx context.Context, session ngp.Session, id, ifMatch string, input rulecomp.Content, note *HistoryNote, idx *index.Index) (Rule, error) {
	return s.put(ctx, session, id, ifMatch, input, note, idx, writeOptions{checkAuthor: true})
}

func (s *Service) put(ctx context.Context, session ngp.Session, id, ifMatch string, input rulecomp.Content, note *HistoryNote, idx *index.Index, options writeOptions) (Rule, error) {
	if ifMatch == "" {
		return nil, problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужна версия правила")
	}
	content, err := normalizeContent(input)
	if err != nil {
		return nil, err
	}
	// Права автора — до свежего чтения: без права на макрос NGP скрывает его от сеанса автора, и
	// чтение дало бы 404, а контракт ждёт 403 с объектом, на который права нет (C/tests/api-automation.js:403).
	// restore проверяется ещё раз ниже — по содержимому строки истории.
	if options.checkAuthor {
		if err := s.authorizer().CheckAuthor(ctx, session, content, idx); err != nil {
			return nil, err
		}
	}
	record, oldMacro, err := s.freshForWrite(ctx, id)
	if err != nil {
		return nil, err
	}
	if record.Version() != ifMatch {
		return nil, versionMismatch(s.publicRule(id, record, idx, s.activeMode(ctx)))
	}
	undo := false
	if note != nil {
		number, err := noteNumber(note)
		if err != nil {
			return nil, err
		}
		entry, err := s.historyOne(ctx, id, number)
		if err != nil {
			return nil, err
		}
		switch note.Code {
		case "restore":
			content, err = normalizeContent(entry.Rule)
			if err != nil {
				return nil, err
			}
		case "undo":
			if number != record.History {
				return nil, invalidHistory(number)
			}
			undo = true
		default:
			return nil, invalidContent("historyNote.code", "historyNote.code — restore или undo")
		}
	}
	if err := checkContent(content, idx); err != nil {
		return nil, err
	}
	if options.checkAuthor {
		if err := s.authorizer().CheckAuthor(ctx, session, content, idx); err != nil {
			return nil, err
		}
	}
	changed := !reflect.DeepEqual(record.Content, content)
	if !changed && !undo && note == nil && record.Refused == nil {
		return s.publicRule(id, record, idx, s.activeMode(ctx)), nil
	}
	newMacro, err := compileContent(id, content, idx)
	if err != nil {
		return nil, err
	}
	owner, err := s.owner()
	if err != nil {
		return nil, err
	}
	oldGate, oldRun := needsScheduleZones(record.Content)
	newGate, newRun := needsScheduleZones(content)
	needZoneBeforeMacro := (!oldGate && newGate) || (!oldRun && newRun)
	var pendingContent rulecomp.Content
	if needZoneBeforeMacro {
		pendingContent = content
	}
	captured, err := s.captureWithContent(ctx, id, record, owner, pendingContent)
	if err != nil {
		return nil, err
	}
	if needZoneBeforeMacro {
		// Сначала зона, затем макрос (ADR-032, п. 14): у правила появился затвор или старт по расписанию.
		s.waitApplied(ctx, s.now())
	}
	second, missing, err := s.batchOne(ctx, id)
	if err != nil {
		s.release(ctx, id, captured)
		return nil, err
	}
	if second == nil || len(missing) != 0 || rulecomp.Hash(second) != rulecomp.Hash(oldMacro) {
		s.release(ctx, id, captured)
		return nil, versionMismatch(s.publicRule(id, captured, idx, s.activeMode(ctx)))
	}
	changeErr := s.macros.ChangeMacros(ctx, nil, []ngp.Macro{{MacroConfig: rulecomp.Diff(oldMacro, newMacro)}}, nil)
	if knownChangeRefusal(changeErr) {
		s.release(ctx, id, captured)
		return nil, changeErr
	}
	written, notFoundMacros, readErr := s.batchOne(afterUnknownContext(ctx, changeErr), id)
	if readErr != nil {
		return nil, readErr
	}
	if written == nil || len(notFoundMacros) != 0 {
		_ = s.removeRecordAndHistory(context.WithoutCancel(ctx), id)
		return nil, notFound()
	}
	now := s.now().UTC()
	next := captured
	next.N = captured.N + 1
	next.Content = content
	next.Enabled, _ = content["enabled"].(bool)
	next.MacroHash = rulecomp.Hash(written)
	next.Refused = nil
	next.Pending = nil
	next.ChangedAt, next.ChangedBy = now, session.Login
	var entry *HistoryEntry
	var remove []string
	if undo {
		number, _ := noteNumber(note)
		oldEntry, err := s.historyOne(afterUnknownContext(ctx, changeErr), id, number)
		if err != nil {
			return nil, err
		}
		applyWas(&next, oldEntry.Was)
		remove = []string{HistoryKey(id, number)}
		next.History--
	} else if changed || note != nil || options.defaultNote != nil {
		var historyNote map[string]any
		if note != nil {
			historyNote = map[string]any{"code": note.Code, "params": cloneMap(note.Params)}
		} else {
			historyNote = cloneMap(options.defaultNote)
		}
		next.History++
		entry = &HistoryEntry{V: RecordVersion, Number: next.History, At: now, By: session.Login,
			Note: historyNote, Rule: ruleSnapshot(content), Was: historyWas(captured)}
	}
	if err := s.finishWrite(context.WithoutCancel(ctx), id, next, entry, remove); err != nil {
		return nil, err
	}
	if (newGate || newRun) && changed {
		s.waitApplied(ctx, now) // ПП-1: момент до Commit
	}
	return s.publicRule(id, next, idx, s.activeMode(ctx)), nil
}

func (s *Service) freshForWrite(ctx context.Context, id string) (Record, *logic.MacroConfig, error) {
	deadline := time.Now().Add(s.busyWait())
	for {
		record, found, err := s.readRecord(ctx, id)
		if err != nil {
			return Record{}, nil, err
		}
		if !found {
			return Record{}, nil, notFound()
		}
		macro, missing, err := s.batchOne(ctx, id)
		if err != nil {
			return Record{}, nil, err
		}
		if macro == nil || len(missing) != 0 {
			// BatchGetMacros скрывает макрос и без MACROS_ACCESS_FULL. Отличаем это от удаления
			// системным чтением: отказ пользователя не должен стереть запись правила.
			var systemMacro *logic.MacroConfig
			if err := s.do(ctx, func(system context.Context) error {
				var err error
				systemMacro, _, err = s.batchOne(system, id)
				return err
			}); err != nil {
				return Record{}, nil, err
			}
			if systemMacro != nil {
				return Record{}, nil, notFound()
			}
			// Следующий писатель убирает осиротевшую запись, наблюдатель чтения этого не делает.
			_ = s.removeRecordAndHistory(ctx, id)
			return Record{}, nil, notFound()
		}
		if activePending(record, s.now()) {
			if time.Now().After(deadline) {
				return Record{}, nil, busy()
			}
			select {
			case <-ctx.Done():
				return Record{}, nil, ngp.ToProblem(ctx.Err())
			case <-time.After(20 * time.Millisecond):
				continue
			}
		}
		if hash := rulecomp.Hash(macro); hash != record.MacroHash {
			record, err = s.observeExternal(ctx, id, record, hash)
			if err != nil {
				return Record{}, nil, err
			}
		}
		return record, macro, nil
	}
}

func (s *Service) capture(ctx context.Context, id string, record Record, owner string) (Record, error) {
	return s.captureWithContent(ctx, id, record, owner, nil)
}

func (s *Service) captureWithContent(ctx context.Context, id string, record Record, owner string, nextContent rulecomp.Content) (Record, error) {
	next := record
	next.Pending = &Pending{Owner: owner, Expected: record.N, Deadline: s.now().UTC().Add(s.lease()), NextContent: nextContent}
	row, err := setRecordFor(id, next)
	if err != nil {
		return Record{}, err
	}
	result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{row})
	if err != nil {
		return Record{}, err
	}
	if result.Conflict {
		return Record{}, busy()
	}
	next.Revision = revisionOf(result, RecordKey(id), record.Revision)
	return next, nil
}

func needsScheduleZones(content rulecomp.Content) (hasGate, hasRun bool) {
	start, _ := content["start"].(string)
	runMode, _ := content["runMode"].(string)
	hasGate = (start == "event" || start == "schedule") && runMode != "manual"
	hasRun = start == "schedule" && runMode != "manual" && content["runAt"] != nil
	return hasGate, hasRun
}

func (s *Service) release(ctx context.Context, id string, record Record) {
	next := record
	next.Pending = nil
	row, err := setRecordFor(id, next)
	if err == nil {
		_, _ = s.kv.KVCommit(context.WithoutCancel(ctx), []ngp.KVRecord{row})
	}
}

func (s *Service) finishWrite(ctx context.Context, id string, record Record, history *HistoryEntry, remove []string) error {
	row, err := setRecordFor(id, record)
	if err != nil {
		return err
	}
	set := []ngp.KVRecord{row}
	if history != nil {
		historyRow, err := setHistory(id, *history)
		if err != nil {
			return err
		}
		set = append(set, historyRow)
	}
	result, err := s.kv.KVCommitBatch(ctx, set, remove)
	if err != nil {
		return err
	}
	if result.Conflict {
		return busy()
	}
	record.Revision = revisionOf(result, RecordKey(id), record.Revision)
	return nil
}

func (s *Service) batchOne(ctx context.Context, id string) (*logic.MacroConfig, []string, error) {
	found, missing, err := s.macros.BatchGetMacros(ctx, []string{id})
	if err != nil {
		return nil, nil, err
	}
	if len(found) == 0 {
		return nil, missing, nil
	}
	return found[0].MacroConfig, missing, nil
}

func afterUnknownContext(ctx context.Context, err error) context.Context {
	if err == nil {
		return ctx
	}
	return context.WithoutCancel(ctx)
}

func knownChangeRefusal(err error) bool {
	if err == nil {
		return false
	}
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Status == http.StatusForbidden || p.Status == http.StatusNotFound || p.Status == http.StatusUnprocessableEntity
	}
	return false
}

func (s *Service) owner() (string, error) {
	id, err := newUUID()
	if err != nil {
		return "", err
	}
	return s.Instance + "/" + id, nil
}
