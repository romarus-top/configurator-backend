package schedules

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
)

func (s *Service) ListSchedules(ctx context.Context) ([]schedule.Schedule, error) {
	snap, err := s.readSnapshot(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]schedule.Schedule, 0, len(snap.inputs.Schedules))
	for _, item := range snap.inputs.Schedules {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *Service) GetSchedule(ctx context.Context, id string) (schedule.Schedule, error) {
	record, err := s.readSchedule(ctx, id)
	return record.value.Schedule, err
}

func (s *Service) CreateSchedule(ctx context.Context, input schedule.Schedule) (schedule.Schedule, error) {
	if err := s.validateSchedule(ctx, input); err != nil {
		return schedule.Schedule{}, err
	}
	var raw [16]byte
	rand.Read(raw[:])
	raw[0] |= 0xf0
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	input.ID = fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:])
	input.Builtin, input.Version = false, ""
	return s.writeSchedule(ctx, input, "", newVersion(""))
}

func (s *Service) PutSchedule(ctx context.Context, id, match string, input schedule.Schedule) (schedule.Schedule, error) {
	if match == "" {
		return schedule.Schedule{}, missingMatch()
	}
	if err := s.validateSchedule(ctx, input); err != nil {
		return schedule.Schedule{}, err
	}
	current, err := s.readSchedule(ctx, id)
	if err != nil {
		return schedule.Schedule{}, err
	}
	if current.value.Version != match {
		return schedule.Schedule{}, mismatch(current.value.Schedule)
	}
	if current.value.Builtin {
		return schedule.Schedule{}, problem.New(http.StatusConflict, "BUILTIN", "Встроенное расписание не правится")
	}
	input.ID, input.Builtin, input.Version = id, false, match
	if reflect.DeepEqual(input, current.value.Schedule) {
		return current.value.Schedule, nil
	}
	input.Version = ""
	out, err := s.writeSchedule(ctx, input, current.row.Revision, current.value.version.bump())
	if p, ok := err.(*problem.Problem); ok && p.Code == problem.CodeBusy {
		latest, readErr := s.GetSchedule(ctx, id)
		if readErr != nil {
			return schedule.Schedule{}, readErr
		}
		if latest.Version != match {
			return schedule.Schedule{}, mismatch(latest)
		}
	}
	return out, err
}

func (s *Service) writeSchedule(ctx context.Context, input schedule.Schedule, revision string, v version) (schedule.Schedule, error) {
	row, err := recordRow(SchedulePrefix+input.ID, revision, scheduleRecord{version: v, Schedule: input})
	if err != nil {
		return schedule.Schedule{}, err
	}
	// ПП-1: writtenAt — до Commit: KVCommit может ждать ревизию до 2 с, а ведущий, разбуженный
	// событием, ставит appliedAt по началу своей сверки — уже после записи, но раньше конца ожидания.
	writtenAt := s.now()
	ok, err := s.commit(ctx, []ngp.KVRecord{row}, nil)
	if err != nil {
		return schedule.Schedule{}, err
	}
	if !ok {
		return schedule.Schedule{}, busy()
	}
	s.wait(ctx, writtenAt)
	input.Version = v.token()
	return input, nil
}

func (s *Service) DeleteSchedule(ctx context.Context, id, match string) error {
	if match == "" {
		return missingMatch()
	}
	for attempt := 0; attempt < commitAttempts; attempt++ {
		snap, err := s.readSnapshot(ctx)
		if err != nil {
			return err
		}
		record, ok := snap.schedules[id]
		if !ok {
			return notFound("Расписание не найдено")
		}
		if record.value.Version != match {
			return mismatch(record.value.Schedule)
		}
		if record.value.Builtin {
			return problem.New(http.StatusConflict, "BUILTIN", "Встроенное расписание не удаляется")
		}
		modes := snap.inputs.Modes
		changed := false
		for i := range modes.Items {
			if idOf(modes.Items[i].ScheduleID) == id {
				modes.Items[i].ScheduleID = nil
				changed = true
			}
		}
		modeRow, _, err := modesRowFor(snap.modes, modes, changed)
		if err != nil {
			return err
		}
		deleted, err := tombstone(record)
		if err != nil {
			return err
		}
		// CAS modes также исключает новое назначение удаляемого расписания.
		// ПП-1: writtenAt — до Commit: KVCommit может ждать ревизию до 2 с, а ведущий, разбуженный
		// событием, ставит appliedAt по началу своей сверки — уже после записи, но раньше конца ожидания.
		writtenAt := s.now()
		ok, err = s.commit(ctx, []ngp.KVRecord{deleted, modeRow}, nil)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if s.OnScheduleDeleted != nil {
			if err := s.OnScheduleDeleted(ctx, id, neverScheduleID(snap.inputs.Schedules)); err != nil {
				return err
			}
		}
		s.wait(ctx, writtenAt)
		return nil
	}
	return busy()
}

func neverScheduleID(items map[string]schedule.Schedule) string {
	var id string
	for _, item := range items {
		if item.Builtin && item.Kind == "never" && (id == "" || item.ID < id) {
			id = item.ID
		}
	}
	return id
}

func tombstone(record stored[scheduleRecord]) (ngp.KVRecord, error) {
	value := scheduleRecord{version: record.value.version.bump(), Schedule: schedule.Schedule{ID: record.value.ID}, Deleted: true}
	return recordRow(record.row.Key, record.row.Revision, value)
}

// OnRuleDeleted чистит режимы и расписания, оставшиеся без владельца и ссылок.
func (s *Service) OnRuleDeleted(ctx context.Context, ruleID string) error {
	for attempt := 0; attempt < commitAttempts; attempt++ {
		snap, err := s.readSnapshot(ctx)
		if err != nil {
			return err
		}
		modes := snap.inputs.Modes
		changed := false
		referenced := map[string]bool{}
		for i := range modes.Items {
			mode := &modes.Items[i]
			referenced[idOf(mode.ScheduleID)] = true
			ids := slices.DeleteFunc(slices.Clone(mode.Off.RuleIDs), func(id string) bool { return id == ruleID })
			changed = changed || len(ids) != len(mode.Off.RuleIDs)
			mode.Off.RuleIDs = ids
		}
		var set []ngp.KVRecord
		for id, record := range snap.schedules {
			owner := record.value.Owner
			if owner == nil || owner.Kind != "rule" || owner.ID != ruleID || record.value.Builtin || referenced[id] {
				continue
			}
			if s.ScheduleUsed != nil {
				used, err := s.ScheduleUsed(ctx, id)
				if err != nil {
					return err
				}
				if used {
					continue
				}
			}
			row, err := tombstone(record)
			if err != nil {
				return err
			}
			set = append(set, row)
		}
		if !changed && len(set) == 0 {
			return nil
		}
		modeRow, _, err := modesRowFor(snap.modes, modes, changed)
		if err != nil {
			return err
		}
		// ПП-1: writtenAt — до Commit: KVCommit может ждать ревизию до 2 с, а ведущий, разбуженный
		// событием, ставит appliedAt по началу своей сверки — уже после записи, но раньше конца ожидания.
		writtenAt := s.now()
		ok, err := s.commit(ctx, append(set, modeRow), nil)
		if err != nil {
			return err
		}
		if ok {
			s.wait(ctx, writtenAt)
			return nil
		}
	}
	return busy()
}
