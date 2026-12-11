package fakengp

import (
	"maps"
	"slices"
	"strings"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// timezonesState хранит конфигурацию и снимок, который получил планировщик этого узла. Под Server.mu.
type timezonesState struct {
	zones       map[string]*tzpb.TimeZone
	revision    uint64
	replicated  uint64
	scheduled   map[string]*tzpb.TimeZone
	active      map[string]string // id зоны → тег кэша BEGINNING
	location    *time.Location
	timer       *time.Timer
	dropNext    bool
	systemClock bool
}

// DropNextTimezoneUpdate пропускает одну доставку правки планировщику этого узла.
// UNVERIFIED: ручка подделки воспроизводит пропуск OnEvents, описанный в Н-170.
func (s *Server) DropNextTimezoneUpdate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.timezones.dropNext = true
}

func (s *Server) resetTimezonesLocked() {
	state := &s.timezones
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
	s.notifier.mu.Lock()
	for _, tag := range state.active {
		delete(s.notifier.cached, tag)
	}
	s.notifier.mu.Unlock()
	state.zones, state.scheduled, state.active = nil, nil, nil
	state.dropNext = false
	state.location = nil
	if s.store != nil && s.store.Timezone != "" {
		state.location, _ = time.LoadLocation(s.store.Timezone)
	}
	if state.revision > 0 {
		state.revision++
	}
}

// TickTimezones пересчитывает активность после шага подменяемых часов Options.Now.
func (s *Server) TickTimezones() {
	s.mu.Lock()
	events := s.tickTimezonesLocked()
	s.mu.Unlock()
	s.relayMacroEvents(events)
}

// NGP: ../ngp.axxon/BL/LogicServer/TimezonesScheduler.cpp:325-358 — после доставки правки
// планировщик перечитывает все зоны, сохраняя состояние границ.
func (s *Server) reloadTimezonesLocked() []*eventspb.Event {
	state := &s.timezones
	if state.dropNext {
		state.dropNext = false
		return nil
	}
	state.scheduled = state.zones
	return s.tickTimezonesLocked()
}

func (s *Server) tickTimezonesLocked() []*eventspb.Event {
	state := &s.timezones
	now := s.opts.Now()
	local := now
	if state.location != nil {
		local = now.In(state.location)
	}
	// NGP: ../ngp.axxon/BL/LogicServer/TimezonesScheduler.cpp:125-138 — сравнение в местном времени.
	// UTC здесь хранит местные поля даты и времени, чтобы календарь не зависел от смены смещения.
	wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), local.Nanosecond(), time.UTC)
	node := strings.TrimPrefix(s.currentNodeLocked(), "hosts/")
	active := make(map[string]string)
	var next time.Time
	hasLeaves := false
	for id, zone := range state.scheduled {
		for _, leaf := range zone.GetIntervals() {
			hasLeaves = true
			on, change := timezoneLeafAt(leaf, wall)
			if on {
				active[id] = "hosts/" + node + "_" + id
			}
			if !change.IsZero() && (next.IsZero() || change.Before(next)) {
				next = change
			}
		}
	}
	if hasLeaves && next.IsZero() {
		next = wall.Add(time.Second)
	}
	s.armTimezoneTimerLocked(next, wall)
	previous := state.active
	state.active = active
	var macroEvents []*eventspb.Event
	for _, id := range slices.Sorted(maps.Keys(previous)) {
		if active[id] == "" {
			macroEvents = append(macroEvents, s.publishTimezoneBoundaryLocked(id, previous[id], node, now, tzpb.TimeZoneEvent_ENDING)...)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(active)) {
		if previous[id] == "" {
			macroEvents = append(macroEvents, s.publishTimezoneBoundaryLocked(id, active[id], node, now, tzpb.TimeZoneEvent_BEGINNING)...)
		}
	}
	return macroEvents
}

func (s *Server) armTimezoneTimerLocked(next, wall time.Time) {
	state := &s.timezones
	if state.timer != nil {
		state.timer.Stop()
		state.timer = nil
	}
	if !state.systemClock || next.IsZero() {
		return
	}
	// Проверяем настенные часы и между границами на случай перевода часов ОС.
	var timer *time.Timer
	timer = time.AfterFunc(min(next.Sub(wall), time.Second), func() {
		s.mu.Lock()
		if s.timezones.timer != timer {
			s.mu.Unlock()
			return
		}
		events := s.tickTimezonesLocked()
		s.mu.Unlock()
		s.relayMacroEvents(events)
	})
	state.timer = timer
}

// NGP: ../ngp.axxon/BL/LogicServer/TimezonesScheduler.cpp:168-193 и
// ../ngp.axxon/BL/NativeBL/EventTypeTraits_tz.h:12-23 — BEGINNING кэшируется, subject — короткое имя узла.
func (s *Server) publishTimezoneBoundaryLocked(id, tag, node string, now time.Time, boundary tzpb.TimeZoneEvent_EBoundary) []*eventspb.Event {
	body := &tzpb.TimeZoneEvent{Id: id, Boundary: boundary, Time: timestamppb.New(now), NodeName: node}
	event := packEvent(eventspb.EEventType_ET_TimeZoneEvent, body, node)
	if boundary == tzpb.TimeZoneEvent_BEGINNING {
		s.PublishCachedEvent(tag, event)
	} else if !s.WithdrawCachedEvent(tag, event) {
		s.PublishEvent(event)
	}
	if s.replica.follower.Load() {
		return nil
	}
	return s.triggerMacrosLocked(body, now)
}

// NGP: ../ngp.axxon/CIS/InfraServer_IDL/Timezone.cpp:245-315 — абсолютный лист,
// период и непрерывный хвост. Для зоны берём объединение листьев, включая смежные.
func timezoneLeafAt(leaf *tzpb.TZInterval, now time.Time) (bool, time.Time) {
	p := leaf.GetStart()
	if p == nil || leaf.GetLengthSeconds() == 0 || (p.DayOfMonth > 0 && p.DayOfWeek > 0) {
		return false, time.Time{}
	}
	length := time.Duration(leaf.GetLengthSeconds()) * time.Second
	year, month, day := int(p.Year), time.Month(p.Month), int(p.DayOfMonth)
	hour, minute, second, millis := int(p.Hour), int(p.Minute), int(p.Second), int(p.Millisecond)
	if month > time.December || day > 31 || p.DayOfWeek > 7 || hour > 23 || minute > 59 || second > 59 || millis > 999 {
		return false, time.Time{}
	}
	makeStart := func(y int, m time.Month, d, h int) time.Time {
		return time.Date(y, m, d, h, max(minute, 0), max(second, 0), max(millis, 0)*int(time.Millisecond), time.UTC)
	}
	if year > 0 {
		begin := makeStart(year, max(month, 1), max(day, 1), max(hour, 0))
		if begin.Day() != max(day, 1) {
			return false, time.Time{}
		}
		if now.Before(begin) {
			return false, begin
		}
		period := time.Duration(leaf.GetPeriodSeconds()) * time.Second
		if period > 0 {
			if period <= length {
				return true, time.Time{}
			}
			elapsed := now.Sub(begin)
			begin = now.Add(-(elapsed % period))
			if !now.Before(begin.Add(length)) {
				return false, begin.Add(period)
			}
		}
		end := begin.Add(length)
		if now.Before(end) {
			return true, end
		}
		return false, time.Time{}
	}

	var previous, next time.Time
	switch {
	case month > 0:
		day = max(day, 1)
		if time.Date(2000, month, day, 0, 0, 0, 0, time.UTC).Month() != month {
			return false, time.Time{}
		}
		previous, next = timezoneCalendarStarts(now, now.Year(), month, day, 12, max(hour, 0), makeStart)
	case day > 0:
		previous, next = timezoneCalendarStarts(now, now.Year(), now.Month(), day, 1, max(hour, 0), makeStart)
	case p.DayOfWeek > 0:
		offset := (int(now.Weekday()) - int(p.DayOfWeek)%7 + 7) % 7
		begin := makeStart(now.Year(), now.Month(), now.Day()-offset, max(hour, 0))
		previous, next = timezoneFixedStarts(now, begin, 7*24*time.Hour)
	case hour >= 0:
		begin := makeStart(now.Year(), now.Month(), now.Day(), hour)
		previous, next = timezoneFixedStarts(now, begin, 24*time.Hour)
	case minute >= 0:
		begin := makeStart(now.Year(), now.Month(), now.Day(), now.Hour())
		previous, next = timezoneFixedStarts(now, begin, time.Hour)
	default:
		return false, time.Time{}
	}
	if end := previous.Add(length); now.Before(end) {
		return true, end
	}
	return false, next
}

// NGP: ../ngp.axxon/CIS/InfraServer_IDL/Timezone.cpp:356-510 — календарные повторы и пропуск месяца без нужного дня.
func timezoneCalendarStarts(now time.Time, y int, m time.Month, day, months, hour int, start func(int, time.Month, int, int) time.Time) (time.Time, time.Time) {
	var previous, next time.Time
	for back := 0; previous.IsZero(); back += months {
		candidate := start(y, m-time.Month(back), day, hour)
		if candidate.Day() == day && !candidate.After(now) {
			previous = candidate
		}
	}
	for ahead := 0; next.IsZero(); ahead += months {
		candidate := start(y, m+time.Month(ahead), day, hour)
		if candidate.Day() == day && candidate.After(now) {
			next = candidate
		}
	}
	return previous, next
}

func timezoneFixedStarts(now, begin time.Time, period time.Duration) (time.Time, time.Time) {
	if begin.After(now) {
		return begin.Add(-period), begin
	}
	return begin, begin.Add(period)
}
