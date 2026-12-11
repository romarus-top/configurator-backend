package standreset

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/schedules"
)

// Schedules записывает расписания и режимы после сброса поддельного NGP.
type Schedules struct {
	Store   KVStore
	Fixture []byte
	Do      func(context.Context, func(context.Context) error) error
}

func (r *Schedules) ResetPatch(ctx context.Context, patch json.RawMessage) error {
	seed, err := seedSchedules(r.Fixture, patch)
	if err != nil {
		return err
	}
	apply := func(ctx context.Context) error {
		for attempt := 0; attempt < 4; attempt++ {
			rows, err := r.Store.KVGet(ctx, nil, false)
			if err != nil {
				return err
			}
			set, remove := scheduleResetChanges(seed, rows)
			result, err := r.Store.KVCommitBatch(ctx, set, remove)
			if err != nil {
				return err
			}
			if !result.Conflict {
				return nil
			}
		}
		return fmt.Errorf("сброс расписаний: конфликт ревизий SharedKV")
	}
	if r.Do != nil {
		return r.Do(ctx, apply)
	}
	return apply(ctx)
}

func scheduleResetChanges(seed, rows []ngp.KVRecord) ([]ngp.KVRecord, []string) {
	keys := make(map[string]int, len(seed))
	set := append([]ngp.KVRecord(nil), seed...)
	for i, row := range set {
		keys[row.Key] = i
	}
	var remove []string
	for _, row := range rows {
		if i, found := keys[row.Key]; found {
			set[i].Revision = row.Revision
		} else if row.Key == schedules.ModesKey || row.Key == schedules.CurrentKey || strings.HasPrefix(row.Key, schedules.SchedulePrefix) {
			remove = append(remove, row.Key)
		}
	}
	return set, remove
}

type scheduleFixture struct {
	Schedules json.RawMessage `json:"schedules"`
	Modes     json.RawMessage `json:"modes"`
}

func seedSchedules(fixture []byte, patch json.RawMessage) ([]ngp.KVRecord, error) {
	var doc scheduleFixture
	if err := json.Unmarshal(fixture, &doc); err != nil {
		return nil, fmt.Errorf("набор расписаний: %w", err)
	}
	var overlay scheduleFixture
	if len(patch) != 0 {
		if err := json.Unmarshal(patch, &overlay); err != nil {
			return nil, fmt.Errorf("%w: расписания и режимы: %v", ErrBadPatch, err)
		}
	}
	if overlay.Schedules != nil {
		doc.Schedules = overlay.Schedules
	}
	var items []schedule.Schedule
	if doc.Schedules != nil {
		if err := json.Unmarshal(doc.Schedules, &items); err != nil {
			return nil, fmt.Errorf("%w: расписания: %v", ErrBadPatch, err)
		}
	}
	modes, err := mergeFixtureModes(doc.Modes, overlay.Modes)
	if err != nil {
		return nil, fmt.Errorf("%w: режимы: %v", ErrBadPatch, err)
	}
	rows, err := schedules.SeedRecords(items, modes)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadPatch, err)
	}
	return rows, nil
}

// Массив items из fixturePatch заменяет прежний массив, остальные поля
// режимов сохраняются, пока их явно не изменит patch.
func mergeFixtureModes(base, patch json.RawMessage) (schedule.Modes, error) {
	var fields map[string]json.RawMessage
	if base != nil {
		if err := json.Unmarshal(base, &fields); err != nil {
			return schedule.Modes{}, err
		}
	}
	if patch != nil {
		var overlay map[string]json.RawMessage
		if err := json.Unmarshal(patch, &overlay); err != nil {
			return schedule.Modes{}, err
		}
		if fields == nil || overlay == nil {
			fields = overlay
		} else {
			for name, raw := range overlay {
				fields[name] = raw
			}
		}
	}
	var modes schedule.Modes
	raw, err := json.Marshal(fields)
	if err != nil {
		return modes, err
	}
	if err := json.Unmarshal(raw, &modes); err != nil {
		return modes, err
	}
	var flags []struct {
		Builtin *bool `json:"builtin"`
	}
	if raw := fields["items"]; raw != nil {
		if err := json.Unmarshal(raw, &flags); err != nil {
			return modes, err
		}
	}
	for i := range modes.Items {
		if flags[i].Builtin == nil {
			modes.Items[i].Builtin = modes.Items[i].System == "service"
		}
	}
	return modes, nil
}
