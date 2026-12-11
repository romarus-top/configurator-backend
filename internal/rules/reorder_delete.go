package rules

import (
	"context"
	"net/http"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
)

type ReorderItem struct {
	RuleID  string `json:"ruleId"`
	Version string `json:"version"`
	Order   int    `json:"order"`
}

func (s *Service) Reorder(ctx context.Context, session ngp.Session, items []ReorderItem, idx *index.Index) ([]Rule, error) {
	if len(items) == 0 {
		return nil, invalidContent("items", "items пуст")
	}
	records, macros, err := s.snapshot(ctx, idx)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, item := range items {
		if seen[item.RuleID] {
			return nil, invalidContent("items", "одно правило встречается дважды")
		}
		seen[item.RuleID] = true
		record, found := records[item.RuleID]
		if !found || macros[item.RuleID] == nil {
			return nil, notFound()
		}
		if record.Version() != item.Version {
			p := versionMismatch(s.publicRule(item.RuleID, record, idx, s.activeMode(ctx)))
			p.Params = map[string]any{"ruleId": item.RuleID}
			return nil, p
		}
		if activePending(record, s.now()) {
			return nil, busy()
		}
	}
	mode := s.activeMode(ctx)
	set := []ngp.KVRecord{}
	out := make([]Rule, 0, len(items))
	for _, item := range items {
		record := records[item.RuleID]
		if record.Order != item.Order {
			record.Order = item.Order
			record.N++
			row, err := setRecordFor(item.RuleID, record)
			if err != nil {
				return nil, err
			}
			set = append(set, row)
			records[item.RuleID] = record
		}
		out = append(out, s.publicRule(item.RuleID, records[item.RuleID], idx, mode))
	}
	if len(set) != 0 {
		result, err := s.kv.KVCommit(ctx, set)
		if err != nil {
			return nil, err
		}
		if result.Conflict {
			return nil, problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Порядок правил изменился: перечитайте записи")
		}
	}
	_ = session
	return out, nil
}

func (s *Service) Delete(ctx context.Context, session ngp.Session, id, version string) error {
	record, oldMacro, err := s.freshForWrite(ctx, id)
	if err != nil {
		return err
	}
	if record.Version() != version {
		return versionMismatch(s.publicRule(id, record, nil, nil))
	}
	owner, err := s.owner()
	if err != nil {
		return err
	}
	captured, err := s.capture(ctx, id, record, owner)
	if err != nil {
		return err
	}
	second, missing, err := s.batchOne(ctx, id)
	if err != nil {
		s.release(ctx, id, captured)
		return err
	}
	if second == nil || len(missing) != 0 || rulecomp.Hash(second) != rulecomp.Hash(oldMacro) {
		s.release(ctx, id, captured)
		return versionMismatch(s.publicRule(id, captured, nil, nil))
	}
	changeErr := s.macros.ChangeMacros(ctx, nil, nil, []string{id})
	if knownChangeRefusal(changeErr) {
		s.release(ctx, id, captured)
		return changeErr
	}
	written, notFoundMacros, readErr := s.batchOne(afterUnknownContext(ctx, changeErr), id)
	if readErr != nil {
		return readErr
	}
	if written != nil && len(notFoundMacros) == 0 {
		// Неизвестный исход удаления: макрос остался, запись и содержимое сохраняются.
		if changeErr != nil {
			_, observeErr := s.observeExternal(context.WithoutCancel(ctx), id, captured, rulecomp.Hash(written))
			if observeErr != nil {
				return observeErr
			}
			return changeErr
		}
		return problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "NGP не удалил макрос правила")
	}
	if err := s.removeRecordAndHistory(context.WithoutCancel(ctx), id); err != nil {
		return err
	}
	if s.OnRuleDeleted != nil {
		if err := s.OnRuleDeleted(context.WithoutCancel(ctx), id); err != nil {
			s.Log.Warn("rules: каскад удаления правила в расписаниях и режимах", "rule", id, "error", err)
		}
	}
	return nil
}
