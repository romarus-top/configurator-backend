package index

import (
	"testing"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// В-В2: том с autoMount=false (UNIT_STATUS_INACTIVE) — state off, включённый — ready до чтения состояния.
func TestVolumePropertiesInactiveIsOff(t *testing.T) {
	if got := volumeProperties(ngp.Unit{Status: "UNIT_STATUS_INACTIVE"})["state"]; got != "off" {
		t.Errorf("выключенный том: %v", got)
	}
	if got := volumeProperties(ngp.Unit{Status: "UNIT_STATUS_ACTIVE"})["state"]; got != "ready" {
		t.Errorf("включённый том: %v", got)
	}
}
