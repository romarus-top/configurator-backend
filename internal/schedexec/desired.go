package schedexec

import (
	"fmt"
	"strings"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/schedule"
)

const (
	gateNamePrefix = "configurator gate "
	runNamePrefix  = "configurator run "
)

// computeHorizon вычисляет горизонт T (полночь N суток вперёд в поясе loc).
// Окно продлевается, только когда до T остаётся меньше N-1 суток (ADR-032, п. 4).
func computeHorizon(now time.Time, prev time.Time, days int) (from, horizon time.Time) {
	loc := now.Location()
	if days < 1 {
		days = DefaultHorizonDays
	}
	minRemain := time.Duration(days-1) * 24 * time.Hour
	if prev.IsZero() || prev.In(loc).Sub(now) < minRemain {
		horizon = time.Date(now.Year(), now.Month(), now.Day()+days, 0, 0, 0, 0, loc)
	} else {
		horizon = prev.In(loc)
	}
	from = horizon.AddDate(0, 0, -days)
	return from, horizon
}

func pulseZoneName(seq uint64) string {
	if seq == 0 {
		return schedule.PulseZoneName()
	}
	return fmt.Sprintf("%s #%d", schedule.PulseZoneName(), seq)
}

func buildDesiredZones(in loadedInputs, from, horizon time.Time, pulseSeq uint64) (map[string]*tzpb.TimeZone, error) {
	desired := make(map[string]*tzpb.TimeZone, len(in.rules)*2+1)
	for _, spec := range in.rules {
		gateID := schedule.GateZoneID(spec.id)
		intervals := in.inputs.Gate(spec.id, from, horizon)
		leaves, err := schedule.LeavesThrough(gateID, intervals, spec.tail, horizon)
		if err != nil {
			return nil, fmt.Errorf("листья затвора правила %s: %w", spec.id, err)
		}
		desired[gateID] = &tzpb.TimeZone{
			Id:        gateID,
			Name:      schedule.GateZoneName(spec.id),
			Intervals: leaves,
		}
		if spec.runAt != nil {
			runLeaves, err := schedule.RunLeaves(spec.id, *spec.runAt)
			if err != nil {
				return nil, fmt.Errorf("листья запуска правила %s: %w", spec.id, err)
			}
			runID := schedule.RunZoneID(spec.id)
			desired[runID] = &tzpb.TimeZone{
				Id:        runID,
				Name:      schedule.RunZoneName(spec.id),
				Intervals: runLeaves,
			}
		}
	}
	pulseID := schedule.PulseZoneID()
	desired[pulseID] = &tzpb.TimeZone{
		Id:   pulseID,
		Name: pulseZoneName(pulseSeq),
	}
	return desired, nil
}

// isManagedZone проверяет, принадлежит ли зона NGP конфигуратору (ADR-032, п. 7).
// Чужие зоны NGP никогда не читаются в расчёт и не изменяются.
func isManagedZone(z *tzpb.TimeZone, desired map[string]*tzpb.TimeZone) bool {
	if z == nil {
		return false
	}
	id := z.GetId()
	if _, ok := desired[id]; ok {
		return true
	}
	if id == schedule.PulseZoneID() {
		return true
	}
	name := z.GetName()
	if ruleID, ok := strings.CutPrefix(name, gateNamePrefix); ok && ruleID != "" {
		return id == schedule.GateZoneID(ruleID)
	}
	if ruleID, ok := strings.CutPrefix(name, runNamePrefix); ok && ruleID != "" {
		return id == schedule.RunZoneID(ruleID)
	}
	return false
}
