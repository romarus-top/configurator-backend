package rules

import (
	"context"
	"sort"

	"configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
)

// Gone — каскад удаления объектов в правила (план 3.3, раздел 3.5; ADR-021): правило, где удалённый
// объект назван в include цели, получает его имя в gone, новую версию и правку всех строк истории;
// макрос перекомпилируется без объекта. names — uid удалённых объектов (с поддеревом) → имя.
// Каскад идёт системной учёткой: удаляющий мог не видеть правило, а правило не должно остаться
// со ссылкой на несуществующий объект. Ошибка одного правила не останавливает остальные.
func (s *Service) Gone(ctx context.Context, names map[string]string, idx *index.Index) error {
	if len(names) == 0 {
		return nil
	}
	return s.do(ctx, func(system context.Context) error {
		records, _, err := s.readRecords(system)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(records))
		for id, record := range records {
			if _, changed := replaceGone(record.Content, names); changed {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		var first error
		for _, id := range ids {
			if err := s.goneOne(system, id, names, idx); err != nil {
				s.Log.Warn("rules: каскад gone не записан", "rule", id, "error", err)
				if first == nil {
					first = err
				}
			}
		}
		return first
	})
}

func (s *Service) goneOne(ctx context.Context, id string, names map[string]string, idx *index.Index) error {
	record, oldMacro, err := s.freshForWrite(ctx, id)
	if err != nil {
		return err
	}
	replaced, changed := replaceGone(record.Content, names)
	if !changed {
		return nil
	}
	content := rulecomp.Content(replaced)
	newMacro, err := goneMacro(id, content, idx)
	if err != nil {
		return err
	}
	history, err := s.history(ctx, id)
	if err != nil {
		return err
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
	if err != nil || second == nil || len(missing) != 0 || rulecomp.Hash(second) != rulecomp.Hash(oldMacro) {
		s.release(ctx, id, captured)
		if err != nil {
			return err
		}
		return busy()
	}
	changeErr := s.macros.ChangeMacros(ctx, nil, []ngp.Macro{{MacroConfig: rulecomp.Diff(oldMacro, newMacro)}}, nil)
	if knownChangeRefusal(changeErr) {
		s.release(ctx, id, captured)
		return changeErr
	}
	written, notFoundMacros, readErr := s.batchOne(afterUnknownContext(ctx, changeErr), id)
	if readErr != nil {
		return readErr
	}
	if written == nil || len(notFoundMacros) != 0 {
		return notFound()
	}
	next := captured
	next.N = captured.N + 1
	next.Content = content
	next.MacroHash = rulecomp.Hash(written)
	next.Refused = nil
	next.Pending = nil
	next.ChangedAt = s.now().UTC()
	row, err := setRecordFor(id, next)
	if err != nil {
		return err
	}
	set := []ngp.KVRecord{row}
	for _, entry := range history {
		rule, changed := replaceGone(entry.Rule, names)
		if !changed {
			continue
		}
		entry.Rule = rule
		historyRow, err := setHistory(id, entry)
		if err != nil {
			return err
		}
		set = append(set, historyRow)
	}
	result, err := s.kv.KVCommitBatch(context.WithoutCancel(ctx), set, nil)
	if err != nil {
		return err
	}
	if result.Conflict {
		return busy()
	}
	return nil
}

// goneMacro компилирует правило без удалённых объектов. Включённое правило с gone негодно
// (rule.targetGone, статус unfit), поэтому его макрос пишется выключенным, а запись хранит enabled.
func goneMacro(id string, content rulecomp.Content, idx *index.Index) (*logic.MacroConfig, error) {
	compiled := cloneContent(content)
	walkAny(map[string]any(compiled), func(value map[string]any) bool {
		if _, ok := value["include"]; ok {
			if _, ok := value["gone"]; ok {
				value["gone"] = []any{}
			}
		}
		return true
	})
	if macro, err := compileContent(id, compiled, idx); err == nil {
		return macro, nil
	}
	compiled["enabled"] = false
	return compileContent(id, compiled, idx)
}

// replaceGone убирает из include всех целей строки объектов names (кроме областей домена) и
// дописывает их имена в gone цели. Возвращает копию и признак изменения.
func replaceGone(content map[string]any, names map[string]string) (map[string]any, bool) {
	out := map[string]any(cloneContent(content))
	changed := false
	walkAny(out, func(value map[string]any) bool {
		rows, ok := value["include"].([]any)
		if !ok {
			return true
		}
		kept := make([]any, 0, len(rows))
		gone, _ := value["gone"].([]any)
		for _, raw := range rows {
			row, _ := raw.(map[string]any)
			uid, _ := row["uid"].(string)
			area, _ := row["area"].(string)
			name, hit := names[uid]
			if !hit || area == "domain" {
				kept = append(kept, raw)
				continue
			}
			changed = true
			if name == "" {
				name = uid
			}
			if !containsAny(gone, name) {
				gone = append(gone, name)
			}
		}
		if len(kept) != len(rows) {
			value["include"] = kept
			if gone == nil {
				gone = []any{}
			}
			value["gone"] = gone
		}
		return true
	})
	return out, changed
}

func containsAny(values []any, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
