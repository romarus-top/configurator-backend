package schedule

import (
	"slices"
	"time"
)

// Gate разворачивает разрешённые интервалы правила в окне [from, to).
// Расписания используют пояс from. Ручной режим может закончиться между минутами.
func (in Inputs) Gate(ruleID string, from, to time.Time) []Interval {
	rule, ok := in.Rules[ruleID]
	if !ok || !from.Before(to) {
		return nil
	}
	to = to.In(from.Location())
	var intervals []Interval
	for t := from; t.Before(to); {
		next := nextMinute(t)
		if _, zoneEnd := t.ZoneBounds(); zoneEnd.After(t) && zoneEnd.Before(next) {
			next = zoneEnd
		}
		if in.Current != nil && in.Current.Until.After(t) && in.Current.Until.Before(next) {
			next = in.Current.Until.In(from.Location())
		}
		if to.Before(next) {
			next = to
		}
		if in.allowed(ruleID, rule, t) {
			last := len(intervals) - 1
			if last >= 0 && intervals[last].To.Equal(t) {
				intervals[last].To = next
			} else {
				intervals = append(intervals, Interval{From: t, To: next})
			}
		}
		t = next
	}
	return intervals
}

func nextMinute(t time.Time) time.Time {
	elapsed := time.Duration(t.Second())*time.Second + time.Duration(t.Nanosecond())
	return t.Add(time.Minute - elapsed)
}

func (in Inputs) allowed(ruleID string, rule Rule, t time.Time) bool {
	modeID := in.ActiveMode(t).ModeID
	if modeID != "" {
		for _, mode := range in.Modes.Items {
			if mode.ID == modeID {
				if mode.Off.All || slices.Contains(mode.Off.RuleIDs, ruleID) {
					return false
				}
				break
			}
		}
	}
	for _, condition := range rule.Conditions {
		switch condition.Kind {
		case "time":
			if !in.scheduleActive(condition.ScheduleID, t) {
				return false
			}
		case "mode":
			if modeID == "" || !slices.Contains(condition.ModeIDs, modeID) {
				return false
			}
		}
	}
	return true
}
