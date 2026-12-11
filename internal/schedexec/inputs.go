package schedexec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/rules"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
)

type ruleSpec struct {
	id    string
	tail  schedule.TailMode
	runAt *schedule.RunAt
}

type loadedInputs struct {
	inputs schedule.Inputs
	rules  []ruleSpec
	sig    string
}

type kvScheduleRecord struct {
	schedule.Schedule
	Deleted bool `json:"deleted,omitempty"`
}

type kvModesRecord struct {
	schedule.Modes
}

type kvCurrentRecord struct {
	schedule.ManualMode
}

func isInputKey(key string) bool {
	if key == schedules.ModesKey || key == schedules.CurrentKey || strings.HasPrefix(key, schedules.SchedulePrefix) {
		return true
	}
	_, number, ok := rules.ParseKey(key)
	return ok && number == 0
}

func computeInputSignature(rows []ngp.KVRecord) string {
	var parts []string
	for _, row := range rows {
		if row.Revision == "" || !isInputKey(row.Key) {
			continue
		}
		parts = append(parts, row.Key+"="+row.Revision)
	}
	slices.Sort(parts)
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func readInputs(ctx context.Context, kv KV) (loadedInputs, error) {
	rows, err := kv.KVGet(ctx, nil, false)
	if err != nil {
		return loadedInputs{}, err
	}
	out := loadedInputs{
		inputs: schedule.Inputs{
			Schedules: map[string]schedule.Schedule{},
			Rules:     map[string]schedule.Rule{},
		},
		sig: computeInputSignature(rows),
	}
	for _, row := range rows {
		if row.Revision == "" {
			continue
		}
		switch {
		case row.Key == schedules.ModesKey:
			var rec kvModesRecord
			if json.Unmarshal(row.Value, &rec) == nil {
				out.inputs.Modes = rec.Modes
			}
		case row.Key == schedules.CurrentKey:
			var rec kvCurrentRecord
			if json.Unmarshal(row.Value, &rec) == nil && !rec.Until.IsZero() {
				cur := rec.ManualMode
				out.inputs.Current = &cur
			}
		case strings.HasPrefix(row.Key, schedules.SchedulePrefix):
			var rec kvScheduleRecord
			if json.Unmarshal(row.Value, &rec) == nil && !rec.Deleted && rec.ID != "" {
				out.inputs.Schedules[rec.ID] = rec.Schedule
			}
		default:
			ruleID, number, ok := rules.ParseKey(row.Key)
			if !ok || number != 0 {
				continue
			}
			var rec rules.Record
			if json.Unmarshal(row.Value, &rec) != nil {
				continue
			}
			content := rec.Content
			if rec.Pending != nil && len(rec.Pending.NextContent) != 0 {
				// Сначала зона, затем макрос (ADR-032, п. 14): при обновлении правила
				// учитываем целевое содержимое до вызова ChangeMacros.
				content = rec.Pending.NextContent
			}
			spec, rule, auto := parseRuleContent(ruleID, content)
			if !auto {
				continue
			}
			out.inputs.Rules[ruleID] = rule
			out.rules = append(out.rules, spec)
		}
	}
	slices.SortFunc(out.rules, func(a, b ruleSpec) int { return strings.Compare(a.id, b.id) })
	return out, nil
}

func parseRuleContent(ruleID string, content rulecomp.Content) (ruleSpec, schedule.Rule, bool) {
	start, _ := content["start"].(string)
	runMode, _ := content["runMode"].(string)
	if (start != "event" && start != "schedule") || runMode == "manual" {
		return ruleSpec{}, schedule.Rule{}, false
	}
	rule := schedule.RuleFromContent(content)
	tail := schedule.TailOpen
	for _, cond := range rule.Conditions {
		if cond.Kind == "time" {
			tail = schedule.TailClosed
			break
		}
	}
	spec := ruleSpec{id: ruleID, tail: tail}
	if start == "schedule" {
		if at := parseRunAt(content["runAt"]); at != nil {
			spec.runAt = at
		}
	}
	return spec, rule, true
}

func parseRunAt(raw any) *schedule.RunAt {
	if raw == nil {
		return nil
	}
	buf, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var at schedule.RunAt
	if err := json.Unmarshal(buf, &at); err != nil {
		return nil
	}
	if len(at.Days) == 0 || at.Time == "" || at.EveryMin != nil || at.RandomShift {
		return nil
	}
	return &at
}
