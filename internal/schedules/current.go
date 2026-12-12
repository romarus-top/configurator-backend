package schedules

import (
	"context"
	"time"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/sse"
)

const maxManualDuration = 8 * time.Hour

type ModePayload struct {
	ModeID *string    `json:"modeId"`
	Source string     `json:"source"`
	Until  *time.Time `json:"until"`
	By     string     `json:"by"`
}

type ManualCurrent struct {
	Until *time.Time `json:"until"`
}

type ModeCurrent struct {
	ModePayload
	Manual *ManualCurrent `json:"manual"`
}

func (s *Service) GetModeCurrent(ctx context.Context) (ModeCurrent, error) {
	input, err := s.Snapshot(ctx)
	if err != nil {
		return ModeCurrent{}, err
	}
	now, err := s.localNow(ctx)
	if err != nil {
		return ModeCurrent{}, err
	}
	return currentAt(input, now, input.ActiveMode(now)), nil
}

func (s *Service) SetModeCurrent(ctx context.Context, login string, modeID *string, until *time.Time) (ModeCurrent, error) {
	current, writtenAt, err := s.setModeCurrent(ctx, login, modeID, until)
	if err != nil {
		return ModeCurrent{}, err
	}
	if !writtenAt.IsZero() {
		s.wait(ctx, writtenAt)
	}
	return current, nil
}

func (s *Service) setModeCurrent(ctx context.Context, login string, modeID *string, until *time.Time) (ModeCurrent, time.Time, error) {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	for attempt := 0; attempt < commitAttempts; attempt++ {
		snap, err := s.readSnapshot(ctx)
		if err != nil {
			return ModeCurrent{}, time.Time{}, err
		}
		if modeID != nil && findMode(snap.inputs.Modes, *modeID) == nil {
			return ModeCurrent{}, time.Time{}, notFound("Режим не найден")
		}
		now, err := s.localNow(ctx)
		if err != nil {
			return ModeCurrent{}, time.Time{}, err
		}
		end := now.Add(maxManualDuration)
		if until != nil {
			if !until.After(now) || until.After(end) {
				return ModeCurrent{}, time.Time{}, invalid("until", "Срок должен быть в пределах следующих восьми часов")
			}
			end = *until
		}
		before := snap.inputs.ActiveMode(now)
		if modeID == nil && until == nil && snap.current.Revision == "" {
			return currentAt(snap.inputs, now, before), time.Time{}, nil
		}
		// Записи ручного режима и списка используют одну CAS-ревизию modes. Это
		// исключает ручное включение режима одновременно с его удалением.
		row, _, err := modesRowFor(snap.modes, snap.inputs.Modes, false)
		if err != nil {
			return ModeCurrent{}, time.Time{}, err
		}
		set := []ngp.KVRecord{row}
		var remove []string
		if modeID == nil && until == nil {
			snap.inputs.Current = nil
			remove = []string{CurrentKey}
		} else {
			snap.inputs.Current = &schedule.ManualMode{ModeID: modeID, Until: end.UTC(), By: login}
			manual, err := recordRow(CurrentKey, snap.current.Revision, currentRecord{V: recordVersion, ManualMode: *snap.inputs.Current})
			if err != nil {
				return ModeCurrent{}, time.Time{}, err
			}
			set = append(set, manual)
		}
		// ПП-1: writtenAt — до Commit: KVCommit может ждать ревизию до 2 с, а ведущий, разбуженный
		// событием, ставит appliedAt по началу своей сверки — уже после записи, но раньше конца ожидания.
		writtenAt := s.now()
		ok, err := s.commit(ctx, set, remove)
		if err != nil {
			return ModeCurrent{}, time.Time{}, err
		}
		if !ok {
			continue
		}
		now = s.now().In(now.Location())
		after := snap.inputs.ActiveMode(now)
		current := currentAt(snap.inputs, now, after)
		if s.lastMode.Source == "" || modeChanged(before, after) {
			s.lastMode = before
		}
		s.observeMode(after, func() ModeCurrent { return current })
		return current, writtenAt, nil
	}
	return ModeCurrent{}, time.Time{}, busy()
}

func currentAt(in schedule.Inputs, now time.Time, state schedule.ModeState) ModeCurrent {
	current := ModeCurrent{ModePayload: ModePayload{Source: state.Source, By: state.By}}
	if state.ModeID != "" {
		current.ModeID = &state.ModeID
	}
	if state.Source == schedule.SourceManual {
		until := state.Until.UTC()
		current.Until = &until
		current.Manual = &ManualCurrent{Until: current.Until}
		return current
	}
	current.Until = nextScheduledChange(in, now, state.ModeID)
	return current
}

func nextScheduledChange(in schedule.Inputs, now time.Time, id string) *time.Time {
	for _, mode := range in.Modes.Items {
		sc, ok := in.Schedules[idOf(mode.ScheduleID)]
		if !ok || sc.Kind == "never" || sc.Kind == "astro" {
			continue
		}
		in.Current = nil
		// Тот же горизонт, что у modeNext образца consolem.
		y, m, d := now.Date()
		end := time.Date(y, m, d+9, 0, 0, 0, 0, now.Location())
		for t := now; t.Before(end); {
			next := t.Add(time.Minute - time.Duration(t.Second())*time.Second - time.Duration(t.Nanosecond()))
			if _, zoneEnd := t.ZoneBounds(); zoneEnd.After(t) && zoneEnd.Before(next) {
				next = zoneEnd
			}
			if !next.Before(end) {
				break
			}
			if in.ActiveMode(next).ModeID != id {
				result := next.UTC()
				return &result
			}
			t = next
		}
		return nil
	}
	return nil
}

func modeChanged(before, after schedule.ModeState) bool {
	return before.ModeID != after.ModeID || before.Source != after.Source
}

func (s *Service) observeMode(state schedule.ModeState, current func() ModeCurrent) {
	previous := s.lastMode
	s.lastMode = state
	if previous.Source == "" || !modeChanged(previous, state) || s.Publisher == nil {
		return
	}
	s.Publisher.PublishAll(sse.Message{
		"type": "entity.changed", "kind": "objectMode", "entityId": state.ModeID,
		"payload": current().ModePayload,
	})
}

func (s *Service) WatchMode(ctx context.Context) {
	interval := s.WatchInterval
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := s.pollMode(ctx); err != nil && ctx.Err() == nil {
			s.Log.Warn("не удалось прочитать текущий режим объекта", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) pollMode(ctx context.Context) error {
	read := func(ctx context.Context) error {
		s.modeMu.Lock()
		defer s.modeMu.Unlock()
		in, err := s.Snapshot(ctx)
		if err != nil {
			return err
		}
		now, err := s.localNow(ctx)
		if err != nil {
			return err
		}
		state := in.ActiveMode(now)
		s.observeMode(state, func() ModeCurrent { return currentAt(in, now, state) })
		return nil
	}
	if s.watch != nil {
		return s.watch(ctx, read)
	}
	return read(ctx)
}
