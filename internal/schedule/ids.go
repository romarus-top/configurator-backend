package schedule

import (
	"fmt"
	"time"

	"configurator-backend/internal/extid"
)

const (
	idPrefix    = "configurator/schedule/"
	localSecond = "2006-01-02T15:04:05"
)

func GateZoneID(ruleID string) string { return extid.Hash(idPrefix + "gate/" + ruleID) }
func RunZoneID(ruleID string) string  { return extid.Hash(idPrefix + "run/" + ruleID) }
func PulseZoneID() string             { return extid.Hash(idPrefix + "pulse") }

// LeafID вычисляет UUID из местного календарного начала с точностью до секунды.
func LeafID(zoneID string, start time.Time, lengthSec uint32) string {
	return extid.Hash(fmt.Sprintf("%sleaf/%s/%s/%d", idPrefix, zoneID, start.Format(localSecond), lengthSec))
}

func weeklyLeafID(zoneID string, day, minute int) string {
	return extid.Hash(fmt.Sprintf("%sweek/%s/%d/%d", idPrefix, zoneID, day, minute))
}

func GateZoneName(ruleID string) string { return "configurator gate " + ruleID }
func RunZoneName(ruleID string) string  { return "configurator run " + ruleID }
func PulseZoneName() string             { return "configurator pulse" }
