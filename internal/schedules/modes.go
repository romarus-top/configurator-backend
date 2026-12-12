package schedules

import (
	"context"
	"net/http"
	"reflect"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
)

type ModeInput struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	ScheduleID *string           `json:"scheduleId"`
	System     string            `json:"system"`
	Color      *string           `json:"color"`
	Off        *schedule.ModeOff `json:"off"`
	Builtin    *bool             `json:"builtin"`
}

type ModesInput struct {
	Items        []ModeInput `json:"items"`
	Otherwise    *string     `json:"otherwise"`
	HasOtherwise bool        `json:"-"`
}

func (s *Service) GetModes(ctx context.Context) (schedule.Modes, error) {
	row, err := s.readKey(ctx, ModesKey)
	if err != nil {
		return schedule.Modes{}, err
	}
	if row.Revision == "" {
		return emptyModes().value.Modes, nil
	}
	record, err := decodeModes(row)
	return record.value.Modes, err
}

func (s *Service) PutModes(ctx context.Context, match string, input ModesInput) (schedule.Modes, error) {
	if match == "" {
		return schedule.Modes{}, missingMatch()
	}
	for attempt := 0; attempt < commitAttempts; attempt++ {
		snap, err := s.readSnapshot(ctx)
		if err != nil {
			return schedule.Modes{}, err
		}
		previous := snap.inputs.Modes
		if previous.Version != match {
			return schedule.Modes{}, mismatch(previous)
		}
		next, removed, err := s.normalizeModeInput(ctx, input, snap.inputs)
		if err != nil {
			return schedule.Modes{}, err
		}
		if reflect.DeepEqual(next, previous) {
			return previous, nil
		}
		snap.inputs.Modes = next
		now, err := s.localNow(ctx)
		if err != nil {
			return schedule.Modes{}, err
		}
		if hit := snap.inputs.OverlapChanges(now, previous); hit != nil {
			p := problem.New(http.StatusConflict, "SCHEDULE_OVERLAP", "Расписания режимов пересекаются")
			p.Params = map[string]any{"modeId": hit.OtherModeID, "from": hit.From.UTC(), "to": hit.To.UTC()}
			return schedule.Modes{}, p
		}
		row, token, err := modesRowFor(snap.modes, next, true)
		if err != nil {
			return schedule.Modes{}, err
		}
		var remove []string
		if cur := snap.inputs.Current; cur != nil && cur.ModeID != nil && findMode(next, *cur.ModeID) == nil {
			remove = []string{CurrentKey}
		}
		// ПП-1: writtenAt — до Commit: KVCommit может ждать ревизию до 2 с, а ведущий, разбуженный
		// событием, ставит appliedAt по началу своей сверки — уже после записи, но раньше конца ожидания.
		writtenAt := s.now()
		ok, err := s.commit(ctx, []ngp.KVRecord{row}, remove)
		if err != nil {
			return schedule.Modes{}, err
		}
		if !ok {
			continue
		}
		if len(removed) != 0 && s.OnModesRemoved != nil {
			if err := s.OnModesRemoved(ctx, removed); err != nil {
				return schedule.Modes{}, err
			}
		}
		s.wait(ctx, writtenAt)
		next.Version = token
		return next, nil
	}
	return schedule.Modes{}, busy()
}

func findMode(modes schedule.Modes, id string) *schedule.ObjectMode {
	for i := range modes.Items {
		if modes.Items[i].ID == id {
			return &modes.Items[i]
		}
	}
	return nil
}

func idOf(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// ActiveMode вычисляет режим в момент now, в часовом поясе аргумента.
func (s *Service) ActiveMode(ctx context.Context, now time.Time) (schedule.ModeState, *schedule.ObjectMode, error) {
	in, err := s.Snapshot(ctx)
	if err != nil {
		return schedule.ModeState{}, nil, err
	}
	state := in.ActiveMode(now)
	return state, findMode(in.Modes, state.ModeID), nil
}
