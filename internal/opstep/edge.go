package opstep

import (
	"context"
	"maps"
	"slices"
	"sort"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitpatch"
	"configurator-backend/internal/unitver"
)

type edgeMemory struct {
	Mode      string `json:"mode"`
	ArchiveID string `json:"archiveId"`
	// Forget — отметка камеры edgeForgetProp на момент запоминания: другая отметка — память устарела.
	Forget string `json:"forget,omitempty"`
}

// edgeForgetProp — служебное поле записи камеры: сменилось — пользователь сам поменял режим или архив
// записи, и прежний режим, который помнит встроенное хранилище, больше не действует
// (../consolem/api/profiles.js:1559). В хэш и в ответ не входит.
const edgeForgetProp = "edgeForget"

func forgetsEdgeMemory(item oprec.Item) bool {
	if item.Action != "patch" {
		return false
	}
	spec, err := parsePatch(item)
	if err != nil {
		return false
	}
	_, mode := spec.Properties["recordMode"]
	_, archive := spec.Properties["archiveId"]
	return mode || archive
}

func (s *Stepper) execEdgePatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, entry index.Entry) oprun.StepResult {
	spec, err := parsePatch(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	recs, err := unitver.New(unitver.Options{}).ReadKeys(ctx, conn, []string{item.TargetID})
	if err != nil {
		return unknownResult(item)
	}
	rec := recs[item.TargetID]
	current := index.ApplyRecord(entry, rec)
	before := currentValues(current, spec)
	var after map[string]any
	switch {
	case op.RevertOf != nil:
		after = decodeFields(item.Undo.Before)
	case op.RedoOf != nil:
		after = decodeFields(item.Undo.After)
	default:
		after = desiredValues(before, spec)
		item.Undo.Before = rawJSON(before)
		item.Undo.After = rawJSON(after)
	}
	if valuesEqual(currentValues(current, spec), after, spec) {
		return finishEdge(item, rec, rec.Props, true, false)
	}
	desired, failure := s.edgeDesired(current, after["replication"])
	if failure != nil {
		return failResult(item, failure.code, map[string]any{"field": failure.field})
	}
	memory := edgeMemoryMap(rec.Props["edgeMemory"])
	props := maps.Clone(rec.Props)
	if props == nil {
		props = map[string]any{}
	}
	named := edgeModeNamed(spec.Properties["replication"])
	writeFailed := false
	for _, cameraUID := range edgeCameraUIDs(current) {
		read, err := s.readCameraFull(ctx, conn, cameraUID)
		if err != nil {
			return unknownResult(item)
		}
		desiredCamera, _ := unitpatch.Merge(read.entry, unitpatch.Patch{Properties: map[string]any{}})
		forget := stringOr(read.record.Props[edgeForgetProp], "")
		replica := desired.mode == "all" && !desired.excluded[cameraUID]
		if replica {
			if known, exists := memory[cameraUID]; !exists || known.Forget != forget || read.entry.Properties["recordMode"] != "replica" {
				memory[cameraUID] = edgeMemory{
					Forget: forget,
					Mode:   stringOr(read.entry.Properties["recordMode"], "always"), ArchiveID: stringOr(read.entry.Properties["archiveId"], ""),
				}
			}
			desiredCamera.Properties["archiveId"] = desired.archiveID
			desiredCamera.Properties["recordMode"] = "replica"
			desiredCamera.Properties["replicaFrom"] = nil
			if frameSkip := desired.frameSkip(); frameSkip != "" {
				desiredCamera.Properties["decimation"] = frameSkip
			}
		} else {
			if !edgeReplicated(read.entry) || (!named && !desired.excluded[cameraUID]) {
				continue
			}
			previous, ok := memory[cameraUID]
			if !ok || previous.Forget != forget {
				previous = edgeMemory{}
			}
			if previous.Mode == "" || previous.Mode == "replica" {
				previous.Mode = "always"
			}
			if _, err := s.idx.Get(previous.ArchiveID); err != nil {
				// Прежнее хранилище сняли или его не помнили: остаётся нынешнее.
				previous.ArchiveID = stringOr(read.entry.Properties["archiveId"], "")
			}
			desiredCamera.Properties["recordMode"] = previous.Mode
			desiredCamera.Properties["archiveId"] = previous.ArchiveID
			desiredCamera.Properties["replicaFrom"] = nil
		}
		failed, err := s.applyRecordPlan(ctx, conn, read, desiredCamera, false)
		if result, ok := recordPlanFailure(item, err); ok {
			return result
		}
		if err != nil {
			return unknownResult(item)
		}
		writeFailed = writeFailed || failed
	}
	props["replication"] = desired.values()
	props["edgeMemory"] = memory
	if writeFailed {
		return unknownResult(item)
	}
	return finishEdge(item, rec, props, true, true)
}

// edgeReplicated — камера забирает запись со встроенного хранилища, а не из другого архива.
func edgeReplicated(camera index.Entry) bool {
	return camera.Properties["recordMode"] == "replica" && stringOr(camera.Properties["replicaFrom"], "") == ""
}

// edgeModeNamed — правка назвала режим (replication: null — выключить). Без него смешанное состояние «off»
// ещё не просьба выключить (../consolem/api/profiles.js:2912).
func edgeModeNamed(value any) bool {
	if value == nil {
		return true
	}
	patch, _ := value.(map[string]any)
	_, named := patch["mode"]
	return named
}

type edgeDesiredState struct {
	mode      string
	archiveID string
	excluded  map[string]bool
	raw       map[string]any
}

func (s *Stepper) edgeDesired(current index.Entry, value any) (edgeDesiredState, *recordPlanError) {
	currentReplication, _ := current.Properties["replication"].(map[string]any)
	merged := mergeEdgeReplication(currentReplication, value)
	desired := edgeDesiredState{mode: stringOr(merged["mode"], "off"), archiveID: stringOr(merged["archiveId"], ""), excluded: map[string]bool{}, raw: merged}
	if desired.mode != "off" && desired.mode != "all" {
		return desired, &recordPlanError{code: "VALIDATION_FAILED", field: "/properties/replication/mode", reason: "enum"}
	}
	for _, cameraUID := range edgeIDs(merged["excludedCameras"]) {
		if !slices.Contains(edgeCameraUIDs(current), cameraUID) {
			return desired, &recordPlanError{code: "VALIDATION_FAILED", field: "/properties/replication", reason: "foreignCamera"}
		}
		desired.excluded[cameraUID] = true
	}
	if desired.mode == "all" {
		if desired.archiveID == "" {
			for _, cameraUID := range edgeCameraUIDs(current) {
				if !desired.excluded[cameraUID] {
					if camera, err := s.idx.Get(cameraUID); err == nil {
						desired.archiveID = stringOr(camera.Properties["archiveId"], "")
					}
					break
				}
			}
		}
		archive, err := s.idx.Get(desired.archiveID)
		if desired.archiveID == "" || err != nil || archive.Kind != "archive.local" {
			return desired, &recordPlanError{code: "VALIDATION_FAILED", field: "/properties/replication", reason: "archiveId"}
		}
	}
	return desired, nil
}

func (d edgeDesiredState) values() map[string]any {
	result := maps.Clone(d.raw)
	result["mode"] = d.mode
	result["excludedCameras"] = edgeIDsFromSet(d.excluded)
	if d.archiveID != "" {
		result["archiveId"] = d.archiveID
	} else {
		delete(result, "archiveId")
	}
	return result
}

func (d edgeDesiredState) frameSkip() string {
	switch value := d.raw["frameSkip"].(type) {
	case string:
		if value == "none" {
			return ""
		}
		if value == "keyframes" {
			return value
		}
		return value + "s"
	default:
		return ""
	}
}

func mergeEdgeReplication(current map[string]any, value any) map[string]any {
	result := maps.Clone(current)
	if result == nil {
		result = map[string]any{}
	}
	if value == nil {
		result["mode"] = "off"
		return result
	}
	patch, _ := value.(map[string]any)
	for name, item := range patch {
		switch {
		case name == "mode" && item == nil:
			result[name] = "off"
		case name == "excludedCameras" && item == nil:
			result[name] = []string{}
		case name == "frameSkip" && item == nil:
			result[name] = "none"
		default:
			result[name] = item
		}
	}
	return result
}

func edgeCameraUIDs(entry index.Entry) []string {
	ids, _ := entry.Properties["edgeCameraUIDs"].([]string)
	return ids
}

func edgeIDs(value any) []string {
	var result []string
	switch values := value.(type) {
	case []string:
		result = append(result, values...)
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok {
				result = append(result, text)
			}
		}
	}
	sort.Strings(result)
	return result
}

func edgeIDsFromSet(set map[string]bool) []string {
	ids := make([]string, 0, len(set))
	for uid, excluded := range set {
		if excluded {
			ids = append(ids, uid)
		}
	}
	sort.Strings(ids)
	return ids
}

func edgeMemoryMap(value any) map[string]edgeMemory {
	result := map[string]edgeMemory{}
	items, _ := value.(map[string]edgeMemory)
	for uid, item := range items {
		result[uid] = item
	}
	itemsJSON, _ := value.(map[string]any)
	for uid, raw := range itemsJSON {
		item, _ := raw.(map[string]any)
		result[uid] = edgeMemory{Mode: stringOr(item["mode"], ""), ArchiveID: stringOr(item["archiveId"], ""), Forget: stringOr(item["forget"], "")}
	}
	return result
}

func finishEdge(item oprec.Item, rec unitver.Record, props map[string]any, release, bump bool) oprun.StepResult {
	result := okResult(item)
	result.Item.Version = unitver.Version(rec)
	if bump {
		result.Item.Version = versionNext(rec)
	}
	result.Unit = map[string]oprec.UnitUpdate{item.TargetID: {
		Record: rec, Update: unitver.Update{Bump: bump, Props: props, SetProps: true}, Release: release,
	}}
	return result
}

func (s *Stepper) resolveEdgePatch(ctx context.Context, conn *ngp.Conn, item oprec.Item, entry index.Entry, now, waitUntil time.Time) oprun.StepResult {
	read, err := s.readStorageFull(ctx, conn, entry.UID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	after := decodeFields(item.Undo.After)
	before := decodeFields(item.Undo.Before)
	current := currentValues(read, patchSpec{Properties: map[string]any{"replication": nil}})
	if valuesEqual(current, after, patchSpec{}) {
		result := okResult(item)
		result.Item.Version = read.Version
		result.Unit = unitRelease(ctx, conn, item.TargetID, true)
		return result
	}
	if !valuesEqual(current, before, patchSpec{}) {
		return failResult(item, "VERSION_MISMATCH", nil)
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

func (s *Stepper) readStorageFull(ctx context.Context, conn *ngp.Conn, uid string) (index.Entry, error) {
	idx, err := index.BuildVersioned(ctx, conn, conn, unitver.New(unitver.Options{}), s.idx)
	if err != nil {
		return index.Entry{}, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return index.Entry{}, err
	}
	return entry, nil
}
