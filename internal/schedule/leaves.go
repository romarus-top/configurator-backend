package schedule

import (
	"fmt"
	"math"
	"slices"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

// Leaves преобразует интервалы в абсолютные листья. Для TailOpen без явного
// горизонта хвост начинается в конце последнего интервала.
func Leaves(zoneID string, intervals []Interval, tail TailMode) ([]*tzpb.TZInterval, error) {
	return leaves(zoneID, intervals, tail, time.Time{})
}

// LeavesThrough задаёт горизонт явно. Это нужно для Г2, когда перед горизонтом
// затвор закрыт, в том числе если список разрешённых интервалов пуст.
func LeavesThrough(zoneID string, intervals []Interval, tail TailMode, to time.Time) ([]*tzpb.TZInterval, error) {
	return leaves(zoneID, intervals, tail, to)
}

func leaves(zoneID string, intervals []Interval, tail TailMode, to time.Time) ([]*tzpb.TZInterval, error) {
	if tail != TailOpen && tail != TailClosed {
		return nil, fmt.Errorf("неизвестный вид хвоста: %d", tail)
	}
	if tail == TailOpen && to.IsZero() {
		for _, interval := range intervals {
			if interval.To.After(to) {
				to = interval.To
			}
		}
		if to.IsZero() {
			return nil, fmt.Errorf("для открытого хвоста нужен горизонт")
		}
	}
	merged, err := mergeIntervals(intervals, to)
	if err != nil {
		return nil, err
	}

	output := make([]*tzpb.TZInterval, 0, len(merged)+1)
	for _, interval := range merged {
		from := interval.From
		end := interval.To.In(from.Location())
		// NGP хранит начало и считает длину в местном календарном времени.
		length := wallSecond(end) - wallSecond(from)
		if length <= 0 || length > math.MaxUint32 {
			return nil, fmt.Errorf("длина листа вне диапазона: %d с", length)
		}
		leaf, err := absoluteLeaf(zoneID, from, uint32(length), 0)
		if err != nil {
			return nil, err
		}
		output = append(output, leaf)
	}

	if tail == TailOpen {
		leaf, err := absoluteLeaf(zoneID, ceilSecond(to), 1, 1)
		if err != nil {
			return nil, err
		}
		output = append(output, leaf)
	}
	return output, nil
}

func mergeIntervals(intervals []Interval, to time.Time) ([]Interval, error) {
	ordered := slices.Clone(intervals)
	slices.SortFunc(ordered, func(a, b Interval) int { return a.From.Compare(b.From) })
	merged := ordered[:0]
	for _, interval := range ordered {
		if !interval.From.Before(interval.To) || !to.IsZero() && interval.To.After(to) {
			return nil, fmt.Errorf("некорректные границы интервала: %v", interval)
		}
		interval.From = ceilSecond(interval.From)
		interval.To = ceilSecond(interval.To)
		if interval.From.Equal(interval.To) {
			continue
		}
		last := len(merged) - 1
		if last < 0 || merged[last].To.Before(interval.From) {
			merged = append(merged, interval)
		} else if merged[last].To.Before(interval.To) {
			merged[last].To = interval.To
		}
	}
	return merged, nil
}

func ceilSecond(t time.Time) time.Time {
	if t.Nanosecond() == 0 {
		return t
	}
	return t.Truncate(time.Second).Add(time.Second)
}

func wallSecond(t time.Time) int64 {
	_, offset := t.Zone()
	return t.Unix() + int64(offset)
}

func absoluteLeaf(zoneID string, start time.Time, length, period uint32) (*tzpb.TZInterval, error) {
	leaf := &tzpb.TZInterval{
		Id: LeafID(zoneID, start, length),
		Start: &tzpb.TZStartPoint{
			Year: int32(start.Year()), Month: int32(start.Month()), DayOfMonth: int32(start.Day()), DayOfWeek: -1,
			Hour: int32(start.Hour()), Minute: int32(start.Minute()), Second: int32(start.Second()), Millisecond: 0,
		},
		LengthSeconds: length,
		PeriodSeconds: period,
	}
	if err := ValidateLeaf(leaf); err != nil {
		return nil, err
	}
	return leaf, nil
}

// RunLeaves строит недельную зону run для запуска один раз в каждый выбранный день.
func RunLeaves(ruleID string, at RunAt) ([]*tzpb.TZInterval, error) {
	if at.EveryMin != nil || at.RandomShift {
		return nil, fmt.Errorf("повтор и случайный сдвиг запуска пока не поддерживаются")
	}
	minute, ok := clockMinute(at.Time)
	if !ok {
		return nil, fmt.Errorf("некорректное время запуска: %q", at.Time)
	}
	var days [7]bool
	for _, day := range at.Days {
		if day < 1 || day > 7 {
			return nil, fmt.Errorf("день запуска вне диапазона: %d", day)
		}
		index := (day - 1 + minute/minutesPerDay) % len(days)
		days[index] = true
	}
	minute %= minutesPerDay

	zoneID := RunZoneID(ruleID)
	var output []*tzpb.TZInterval
	for i, selected := range days {
		if !selected {
			continue
		}
		leaf := &tzpb.TZInterval{
			Id: weeklyLeafID(zoneID, i+1, minute),
			Start: &tzpb.TZStartPoint{
				Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: int32(i + 1),
				Hour: int32(minute / 60), Minute: int32(minute % 60), Second: 0, Millisecond: 0,
			},
			LengthSeconds: 60,
		}
		if err := ValidateLeaf(leaf); err != nil {
			return nil, err
		}
		output = append(output, leaf)
	}
	return output, nil
}
