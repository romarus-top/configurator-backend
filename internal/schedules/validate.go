package schedules

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
)

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func validUUID(id string) bool { return uuidPattern.MatchString(id) }

func invalid(field, message string) *problem.Problem {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, message)
	p.Field = field
	return p
}

func nameRequired(field, message string) *problem.Problem {
	p := invalid(field, message)
	p.Code = problem.CodeNameRequired
	return p
}

func (s *Service) validateSchedule(ctx context.Context, input schedule.Schedule) error {
	if p := schedule.ValidateSchedule(input); p != nil {
		return p
	}
	if strings.TrimSpace(input.Name) == "" {
		return nameRequired("name", "Укажите название расписания")
	}
	if len(input.Week) != 7 || !validDays(input.Week) {
		return invalid("week", "Нужны семь дней с интервалами в формате ЧЧ:ММ")
	}
	if input.Overrides == nil || input.Valid == nil || input.Dates == nil {
		return invalid("body", "Не заполнены поля расписания")
	}
	if c := input.Cycle; c == nil || c.Length < 1 || !validDate(c.Start) || !validDays(c.Days) {
		return invalid("cycle", "Укажите длину, дату начала и интервалы цикла")
	}
	for _, d := range input.Dates {
		if !validDate(d.Date) || !validDay(d.Intervals) {
			return invalid("dates", "Укажите даты и интервалы в формате ЧЧ:ММ")
		}
	}
	if a := input.Astro; a == nil || (a.Window != "day" && a.Window != "night") {
		return invalid("astro", "Укажите период суток для астрономического расписания")
	}
	if owner := input.Owner; owner != nil {
		if owner.Kind != "rule" || !validUUID(owner.ID) {
			return invalid("owner", "Владельцем может быть только существующее правило")
		}
		if s.RuleExists != nil {
			exists, err := s.RuleExists(ctx, owner.ID)
			if err != nil {
				return err
			}
			if !exists {
				return invalid("owner", "Владелец расписания не найден")
			}
		}
	}
	return nil
}

func validDate(value string) bool {
	_, err := time.Parse(time.DateOnly, value)
	return err == nil
}

func validDays(days []schedule.Day) bool {
	if days == nil {
		return false
	}
	for _, day := range days {
		if !validDay(day) {
			return false
		}
	}
	return true
}

func validDay(day schedule.Day) bool {
	if day == nil {
		return false
	}
	for _, pair := range day {
		if len(pair) != 2 || !validClock(pair[0]) || (pair[1] != "24:00" && !validClock(pair[1])) {
			return false
		}
	}
	return true
}

func validClock(clock string) bool {
	if len(clock) != 5 {
		return false
	}
	_, err := time.Parse("15:04", clock)
	return err == nil
}

func (s *Service) normalizeModeInput(ctx context.Context, input ModesInput, in schedule.Inputs) (schedule.Modes, []string, error) {
	if input.Items == nil {
		return schedule.Modes{}, nil, invalid("items", "Нужен список режимов")
	}
	next := schedule.Modes{Items: make([]schedule.ObjectMode, 0, len(input.Items)), Version: in.Modes.Version}
	ids := make(map[string]bool, len(input.Items))
	for _, item := range input.Items {
		if !validUUID(item.ID) || ids[item.ID] {
			return schedule.Modes{}, nil, invalid("items", "Неверный или повторный id режима")
		}
		ids[item.ID] = true
		mode, err := s.normalizeMode(ctx, item, in)
		if err != nil {
			return schedule.Modes{}, nil, err
		}
		next.Items = append(next.Items, mode)
	}
	var removed []string
	for _, m := range in.Modes.Items {
		if ids[m.ID] {
			continue
		}
		if m.Builtin {
			p := problem.New(http.StatusConflict, "BUILTIN", "Встроенный режим не удаляется")
			p.Params = map[string]any{"modeId": m.ID}
			return schedule.Modes{}, nil, p
		}
		removed = append(removed, m.ID)
	}
	if input.HasOtherwise || input.Otherwise != nil {
		next.Otherwise = input.Otherwise
		if next.Otherwise != nil && !ids[*next.Otherwise] {
			return schedule.Modes{}, nil, invalid("otherwise", "Режим «иначе» должен быть в списке")
		}
	} else if ids[idOf(in.Modes.Otherwise)] {
		next.Otherwise = in.Modes.Otherwise
	}
	return next, removed, nil
}

func (s *Service) normalizeMode(ctx context.Context, item ModeInput, in schedule.Inputs) (schedule.ObjectMode, error) {
	if strings.TrimSpace(item.Name) == "" {
		return schedule.ObjectMode{}, nameRequired("items", "Укажите название режима")
	}
	switch item.System {
	case "", "service", "night", "weekend", "work":
	default:
		return schedule.ObjectMode{}, invalid("items", "Неизвестное назначение режима")
	}
	if item.ScheduleID != nil {
		if _, found := in.Schedules[*item.ScheduleID]; !found {
			return schedule.ObjectMode{}, invalid("items", "Расписание режима не найдено")
		}
	}
	mode := schedule.ObjectMode{
		ID: item.ID, Name: item.Name, ScheduleID: item.ScheduleID, System: item.System, Color: item.Color,
		Off: schedule.ModeOff{RuleIDs: []string{}},
	}
	if previous := findMode(in.Modes, item.ID); previous != nil {
		mode.Off, mode.Builtin = previous.Off, previous.Builtin
	}
	if item.Off == nil {
		return mode, nil
	}
	for _, id := range item.Off.RuleIDs {
		if !validUUID(id) {
			return schedule.ObjectMode{}, invalid("items", "Неверный id правила в режиме")
		}
		if s.RuleExists != nil {
			exists, err := s.RuleExists(ctx, id)
			if err != nil {
				return schedule.ObjectMode{}, err
			}
			if !exists {
				return schedule.ObjectMode{}, invalid("items", "Правило, которое режим выключает, не найдено")
			}
		}
	}
	mode.Off = *item.Off
	if mode.Off.RuleIDs == nil {
		mode.Off.RuleIDs = []string{}
	}
	return mode, nil
}
