package fakengp

import (
	"testing"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

func TestTimezoneCalendarAndAbsoluteRecurrences(t *testing.T) {
	wall := func(year int, month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
	}
	for _, tc := range []struct {
		name   string
		start  *tzpb.TZStartPoint
		period uint32
		begin  time.Time
		next   time.Time
	}{
		{"абсолютный с периодом", &tzpb.TZStartPoint{Year: 2026, Month: 12, DayOfMonth: 14, DayOfWeek: -1, Hour: 8, Minute: 0},
			10, wall(2026, 12, 14, 8, 0, 10), wall(2026, 12, 14, 8, 0, 20)},
		{"сутки", &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: -1, Hour: 8, Minute: 0},
			0, wall(2026, 12, 14, 8, 0, 0), wall(2026, 12, 15, 8, 0, 0)},
		{"час", &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: -1, Hour: -1, Minute: 31},
			0, wall(2026, 12, 14, 8, 31, 0), wall(2026, 12, 14, 9, 31, 0)},
		{"месяц с пропуском", &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: 31, DayOfWeek: -1, Hour: 8, Minute: 0},
			0, wall(2026, 1, 31, 8, 0, 0), wall(2026, 3, 31, 8, 0, 0)},
		{"год", &tzpb.TZStartPoint{Year: -1, Month: 12, DayOfMonth: 14, DayOfWeek: -1, Hour: 8, Minute: 0},
			0, wall(2026, 12, 14, 8, 0, 0), wall(2027, 12, 14, 8, 0, 0)},
		{"воскресенье", &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: 7, Hour: 8, Minute: 0, Millisecond: 321},
			0, wall(2026, 12, 13, 8, 0, 0).Add(321 * time.Millisecond), wall(2026, 12, 20, 8, 0, 0).Add(321 * time.Millisecond)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leaf := &tzpb.TZInterval{Start: tc.start, LengthSeconds: 4, PeriodSeconds: tc.period}
			end := tc.begin.Add(4 * time.Second)
			for _, check := range []struct {
				at, next time.Time
				active   bool
			}{
				{tc.begin.Add(-time.Nanosecond), tc.begin, false},
				{tc.begin, end, true},
				{end.Add(-time.Nanosecond), end, true},
				{end, tc.next, false},
			} {
				if active, next := timezoneLeafAt(leaf, check.at); active != check.active || !next.Equal(check.next) {
					t.Errorf("в %v: активность %v, граница %v. Ожидалось %v, %v", check.at, active, next, check.active, check.next)
				}
			}
		})
	}
}
