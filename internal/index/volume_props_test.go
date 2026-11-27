package index

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// В-В2: том с autoMount=false (UNIT_STATUS_INACTIVE) — state off. Т2-1: включённому тому индекс
// state и usedPercent не придумывает — их читает GetVolumesState при ответе (internal/httpapi/units.go).
func TestVolumePropertiesInactiveIsOff(t *testing.T) {
	if got := volumeProperties(ngp.Unit{Status: "UNIT_STATUS_INACTIVE"})["state"]; got != "off" {
		t.Errorf("выключенный том: %v", got)
	}
	active := volumeProperties(ngp.Unit{Status: "UNIT_STATUS_ACTIVE"})
	if got, ok := active["state"]; ok {
		t.Errorf("включённый том: state=%v, ожидали без state", got)
	}
	if got, ok := active["usedPercent"]; ok {
		t.Errorf("включённый том: usedPercent=%v, ожидали без usedPercent", got)
	}
}
