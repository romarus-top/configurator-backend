package rules

import (
	"context"
	"sort"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/sse"
)

// Exists сообщает, существует ли правило (есть и запись SharedKV, и макрос NGP).
// Используется при проверке owner.kind == "rule" у расписания (C/api/BACKEND.md:291).
func (s *Service) Exists(ctx context.Context, ruleID string) (bool, error) {
	if ruleID == "" {
		return false, nil
	}
	var exists bool
	err := s.do(ctx, func(system context.Context) error {
		_, found, err := s.readRecord(system, ruleID)
		if err != nil || !found {
			return err
		}
		macro, missing, err := s.batchOne(system, ruleID)
		if err != nil {
			return err
		}
		exists = macro != nil && len(missing) == 0
		return nil
	})
	return exists, err
}

// ReplaceSchedule переводит условия kind:"time" с deletedScheduleID на neverScheduleID
// во всех правилах (каскад удаления расписания, C/api/BACKEND.md:134).
// Условие «Время» несёт зона-затвор (ADR-032), поэтому макрос NGP не меняется.
func (s *Service) ReplaceSchedule(ctx context.Context, deletedScheduleID, neverScheduleID string) error {
	if deletedScheduleID == "" || neverScheduleID == "" || deletedScheduleID == neverScheduleID {
		return nil
	}
	return s.mutateConditions(ctx, func(content rulecomp.Content) (rulecomp.Content, bool) {
		return replaceConditionSchedule(content, deletedScheduleID, neverScheduleID)
	})
}

// RemoveModes убирает удалённые режимы из условий kind:"mode" во всех правилах
// (каскад PUT /modes, C/api/BACKEND.md:136).
// Условие «Режим» несёт зона-затвор (ADR-032), поэтому макрос NGP не меняется.
func (s *Service) RemoveModes(ctx context.Context, removedModeIDs []string) error {
	if len(removedModeIDs) == 0 {
		return nil
	}
	drop := make(map[string]bool, len(removedModeIDs))
	for _, id := range removedModeIDs {
		drop[id] = true
	}
	return s.mutateConditions(ctx, func(content rulecomp.Content) (rulecomp.Content, bool) {
		return removeConditionModes(content, drop)
	})
}

func (s *Service) mutateConditions(ctx context.Context, transform func(rulecomp.Content) (rulecomp.Content, bool)) error {
	return s.do(ctx, func(system context.Context) error {
		records, _, err := s.readRecords(system)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(records))
		for id, record := range records {
			if _, changed := transform(record.Content); changed {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		var first error
		for _, id := range ids {
			if err := s.mutateConditionOne(system, id, transform); err != nil {
				s.Log.Warn("rules: каскад условий расписания/режима не записан", "rule", id, "error", err)
				if first == nil {
					first = err
				}
			}
		}
		return first
	})
}

func (s *Service) mutateConditionOne(ctx context.Context, id string, transform func(rulecomp.Content) (rulecomp.Content, bool)) error {
	for attempt := 0; attempt < 3; attempt++ {
		record, found, err := s.readRecord(ctx, id)
		if err != nil || !found {
			return err
		}
		nextContent, changed := transform(record.Content)
		if !changed {
			return nil
		}
		next := record
		next.N++
		next.Content = nextContent
		next.ChangedAt = s.now().UTC()
		row, err := setRecordFor(id, next)
		if err != nil {
			return err
		}
		result, err := s.kv.KVCommit(ctx, []ngp.KVRecord{row})
		if err != nil {
			return err
		}
		if result.Conflict {
			continue
		}
		if s.Publisher != nil {
			s.Publisher.PublishAll(sse.Message{
				"type":     "entity.changed",
				"kind":     "rule",
				"entityId": id,
				"version":  next.Version(),
			})
		}
		return nil
	}
	return busy()
}

func replaceConditionSchedule(content rulecomp.Content, deletedID, neverID string) (rulecomp.Content, bool) {
	cloned := cloneContent(content)
	rows, ok := cloned["conditions"].([]any)
	if !ok {
		return content, false
	}
	changed := false
	for _, raw := range rows {
		cond, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if kind, _ := cond["kind"].(string); kind != "time" {
			continue
		}
		if schedID, _ := cond["scheduleId"].(string); schedID == deletedID {
			cond["scheduleId"] = neverID
			changed = true
		}
	}
	if !changed {
		return content, false
	}
	return cloned, true
}

func removeConditionModes(content rulecomp.Content, drop map[string]bool) (rulecomp.Content, bool) {
	cloned := cloneContent(content)
	rows, ok := cloned["conditions"].([]any)
	if !ok {
		return content, false
	}
	changed := false
	for _, raw := range rows {
		cond, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if kind, _ := cond["kind"].(string); kind != "mode" {
			continue
		}
		modeIDs, ok := cond["modeIds"].([]any)
		if !ok {
			continue
		}
		filtered := make([]any, 0, len(modeIDs))
		for _, item := range modeIDs {
			id, _ := item.(string)
			if drop[id] {
				changed = true
				continue
			}
			filtered = append(filtered, item)
		}
		cond["modeIds"] = filtered
	}
	if !changed {
		return content, false
	}
	return cloned, true
}
