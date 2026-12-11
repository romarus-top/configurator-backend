package schedule

import "time"

const minutesPerDay = 24 * 60

// Active проверяет расписание в местном времени t. Особые дни пропускаются,
// astro считается неактивным по В-156. Срок старой записи ограничивает дни начала.
func (s Schedule) Active(t time.Time) bool {
	minute := t.Hour()*60 + t.Minute()
	// Календарные даты храним в UTC для счёта дней без переходов часового пояса.
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return s.activeOn(day, minute) || s.activeOn(day.AddDate(0, 0, -1), minute+minutesPerDay)
}

func (s Schedule) activeOn(day time.Time, minute int) bool {
	date := day.Format(time.DateOnly)
	if v := s.Valid; v != nil && (v.From != "" && date < v.From || v.To != "" && date > v.To) {
		return false
	}

	switch s.Kind {
	case "always":
		return minute < minutesPerDay
	case "week":
		index := (int(day.Weekday()) + 6) % 7
		return index < len(s.Week) && s.Week[index].contains(minute)
	case "cycle":
		c := s.Cycle
		if c == nil || c.Length <= 0 {
			return false
		}
		start, err := time.Parse(time.DateOnly, c.Start)
		if err != nil {
			return false
		}
		days := (day.Unix() - start.Unix()) / (24 * 60 * 60)
		index := int(days % int64(c.Length))
		if index < 0 {
			index += c.Length
		}
		return index < len(c.Days) && c.Days[index].contains(minute)
	case "dates":
		for _, entry := range s.Dates {
			if entry.Date == date && entry.Intervals.contains(minute) {
				return true
			}
		}
	}
	return false
}

func (d Day) contains(minute int) bool {
	for _, interval := range d {
		if len(interval) != 2 {
			continue
		}
		from, okFrom := clockMinute(interval[0])
		to, okTo := clockMinute(interval[1])
		if !okFrom || !okTo || from == minutesPerDay {
			continue
		}
		if to < from {
			to += minutesPerDay
		}
		if from <= minute && minute < to {
			return true
		}
	}
	return false
}

func clockMinute(s string) (int, bool) {
	if s == "24:00" {
		return minutesPerDay, true
	}
	if len(s) != 5 || s[2] != ':' {
		return 0, false
	}
	for _, i := range [...]int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	hour := int(s[0]-'0')*10 + int(s[1]-'0')
	minute := int(s[3]-'0')*10 + int(s[4]-'0')
	return hour*60 + minute, hour < 24 && minute < 60
}

func (in Inputs) scheduleActive(id string, t time.Time) bool {
	s, ok := in.Schedules[id]
	return id != "" && ok && s.Active(t)
}

// ActiveMode возвращает режим и источник его включения в момент t.
func (in Inputs) ActiveMode(t time.Time) ModeState {
	if current := in.Current; current != nil && t.Before(current.Until) {
		return ModeState{ModeID: stringValue(current.ModeID), Source: SourceManual, Until: current.Until, By: current.By}
	}
	for _, m := range in.Modes.Items {
		if in.scheduleActive(stringValue(m.ScheduleID), t) {
			return ModeState{ModeID: m.ID, Source: SourceSchedule}
		}
	}
	return ModeState{ModeID: stringValue(in.Modes.Otherwise), Source: SourceSchedule}
}

func stringValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Overlap ищет первое пересечение по времени среди всех пар режимов.
func (in Inputs) Overlap(now time.Time) *Conflict {
	return in.overlap(now, nil)
}

// OverlapChanges сравнивает новые или переназначенные расписания с остальными.
// В результате ModeID указывает на изменённый режим.
func (in Inputs) OverlapChanges(now time.Time, previous Modes) *Conflict {
	old := make(map[string]string, len(previous.Items))
	for _, m := range previous.Items {
		old[m.ID] = stringValue(m.ScheduleID)
	}
	return in.overlap(now, old)
}

func (in Inputs) overlap(now time.Time, previous map[string]string) *Conflict {
	start := now.Truncate(time.Minute)
	end := start.Add(14 * 24 * time.Hour)

	type candidate struct {
		modeID     string
		scheduleID string
		changed    bool
	}
	var modes []candidate
	anyChanged := false
	for _, mode := range in.Modes.Items {
		if id := stringValue(mode.ScheduleID); id != "" {
			changed := previous[mode.ID] != id
			modes = append(modes, candidate{mode.ID, id, changed})
			anyChanged = anyChanged || changed
		}
	}
	if len(modes) < 2 || !anyChanged {
		return nil
	}

	active := make([]bool, len(modes))
	for t := start; t.Before(end); t = t.Add(time.Minute) {
		for i, m := range modes {
			active[i] = in.scheduleActive(m.scheduleID, t)
		}
		for i, m := range modes {
			if !m.changed || !active[i] {
				continue
			}
			for j, other := range modes {
				if j == i || !active[j] {
					continue
				}
				to := t.Add(time.Minute)
				for to.Before(end) && in.scheduleActive(m.scheduleID, to) && in.scheduleActive(other.scheduleID, to) {
					to = to.Add(time.Minute)
				}
				return &Conflict{ModeID: m.modeID, OtherModeID: other.modeID, From: t, To: to}
			}
		}
	}
	return nil
}
