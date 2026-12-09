package opstep

import (
	"testing"

	"configurator-backend/internal/oprec"
	"configurator-backend/internal/unitver"
)

// У записи камеры может не быть свойств (Props == nil): запись short и recordDetectorIds
// создаёт карту и не роняет процесс (приёмка пина c7fa9de, находка П0-1).
func TestFinishCameraWritesPropsToRecordWithoutProps(t *testing.T) {
	for _, name := range []string{"short", "recordDetectorIds"} {
		t.Run(name, func(t *testing.T) {
			item := oprec.Item{TargetID: "camera-1"}
			read := cameraRead{hasRecord: true, record: unitver.Record{}}
			spec := patchSpec{Properties: map[string]any{name: "значение"}}
			result := (&Stepper{}).finishCamera(item, read, spec, false, false)
			update, ok := result.Unit["camera-1"]
			if !ok {
				t.Fatalf("итог без обновления записи: %+v", result)
			}
			if !update.Update.SetProps || update.Update.Props[name] != "значение" {
				t.Fatalf("Props = %v, SetProps = %v", update.Update.Props, update.Update.SetProps)
			}
		})
	}
}
