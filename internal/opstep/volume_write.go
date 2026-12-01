package opstep

import (
	"context"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

func (s *Stepper) execVolumePatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry) oprun.StepResult {
	spec, err := parsePatch(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	_, keyPatch := spec.Properties["encryptionKey"]
	_, encryptedPatch := spec.Properties["encrypted"]
	if keyPatch || encryptedPatch {
		return s.execVolumeKey(ctx, conn, op, item, entry, spec.Properties)
	}
	if spec.Name != nil || spec.Folders != nil || len(spec.Properties) != 1 {
		return unsupported(item, "volumePatch")
	}
	desired, ok := spec.Properties["writeStopped"].(bool)
	if !ok {
		return unsupported(item, "volumePatch")
	}
	current, err := readVolumeReadonly(ctx, conn, entry.NGPUID)
	if err != nil {
		return unknownResult(item)
	}
	if op.RevertOf != nil {
		desired = boolField(item.Undo.Before, "writeStopped")
		if current != boolField(item.Undo.After, "writeStopped") {
			return failResult(item, "VERSION_MISMATCH", nil)
		}
	} else if op.RedoOf != nil {
		desired = boolField(item.Undo.After, "writeStopped")
		if current != boolField(item.Undo.Before, "writeStopped") {
			return failResult(item, "VERSION_MISMATCH", nil)
		}
	} else {
		item.Undo.Before = rawJSON(map[string]any{"writeStopped": current})
		item.Undo.After = rawJSON(map[string]any{"writeStopped": desired})
	}
	if current == desired {
		if op.RevertOf != nil {
			item.Undo.Reverted = true
		}
		return okResult(item)
	}
	accessPoint, volumeID, err := s.volumeStateTarget(entry)
	if err != nil {
		return failResult(item, "PARENT_MISMATCH", nil)
	}
	result, err := conn.SetVolumeReadonly(ctx, entry.NGPUID, desired)
	if err != nil {
		return unknownResult(item)
	}
	if len(result.Failed) > 0 {
		applied, readErr := readVolumeReadonly(ctx, conn, entry.NGPUID)
		if readErr == nil && applied == desired {
			return unknownResult(item)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": result.Failed[0].Reason})
	}
	waited := s.waitVolumeMounted(ctx, conn, item, accessPoint, volumeID)
	if waited.Item.State != "ok" {
		return waited
	}
	applied, err := readVolumeReadonly(ctx, conn, entry.NGPUID)
	if err != nil || applied != desired {
		return unknownResult(item)
	}
	if op.RevertOf != nil {
		waited.Item.Undo.Reverted = true
	}
	return waited
}

func readVolumeReadonly(ctx context.Context, conn *ngp.Conn, uid string) (bool, error) {
	units, _, _, err := conn.ListUnitsStream(ctx, []string{uid}, 5)
	if err != nil {
		return false, err
	}
	if len(units) != 1 {
		return false, index.ErrNotFound
	}
	readonly, _ := units[0].Properties["readonly"].(bool)
	return readonly, nil
}

func (s *Stepper) volumeStateTarget(entry index.Entry) (accessPoint, volumeID string, err error) {
	storage, err := s.idx.Get(entry.ParentID)
	if err != nil {
		return "", "", err
	}
	volumeID = entry.NGPUID
	if value, _ := entry.Properties["volume_id"].(string); value != "" {
		volumeID = value
	}
	return storage.NGPUID + "/MultimediaStorage", volumeID, nil
}

func (s *Stepper) resolveVolumePatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry, now, waitUntil time.Time) oprun.StepResult {
	if spec, err := parsePatch(item); err == nil {
		if _, keyPatch := spec.Properties["encryptionKey"]; keyPatch {
			return s.resolveVolumeKey(ctx, conn, item, entry, now, waitUntil)
		}
	}
	current, err := readVolumeReadonly(ctx, conn, entry.NGPUID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	after := boolField(item.Undo.After, "writeStopped")
	before := boolField(item.Undo.Before, "writeStopped")
	if op.RevertOf != nil {
		after, before = before, after
	}
	if current != after && current != before {
		return failResult(item, "VERSION_MISMATCH", nil)
	}
	if current == after {
		accessPoint, volumeID, targetErr := s.volumeStateTarget(entry)
		if targetErr != nil {
			return failResult(item, "PARENT_MISMATCH", nil)
		}
		states, stateErr := conn.VolumesState(ctx, accessPoint, []string{volumeID})
		if stateErr == nil && states[volumeID].State == "MOUNTED" {
			if op.RevertOf != nil {
				item.Undo.Reverted = true
			}
			return okResult(item)
		}
		if now.Before(waitUntil) {
			return waitResult(item, minTime(now.Add(time.Second), waitUntil))
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}
