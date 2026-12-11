package opstep

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sort"
	"time"

	"configurator-backend/internal/drvparams"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitver"
)

const defaultGroupID = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"

type patchSpec struct {
	Name       *string        `json:"name"`
	Folders    *[]string      `json:"folders"`
	Properties map[string]any `json:"properties"`
}

type cameraRead struct {
	fresh     index.FreshCamera
	entry     index.Entry
	record    unitver.Record
	hasRecord bool
}

func parsePatch(item oprec.Item) (patchSpec, error) {
	var spec patchSpec
	err := json.Unmarshal(item.Req, &spec)
	return spec, err
}

func (s *Stepper) readCamera(ctx context.Context, conn *ngp.Conn, uid string) (cameraRead, error) {
	return s.readCameraFrom(ctx, conn, s.idx, uid)
}

func currentValues(entry index.Entry, spec patchSpec) map[string]any {
	values := map[string]any{}
	if spec.Name != nil {
		values["name"] = entry.Name
	}
	if spec.Folders != nil {
		values["folders"] = withoutDefault(entry.Folders)
	}
	for name := range spec.Properties {
		if name == "password" {
			continue
		}
		values[name] = entry.Properties[name]
	}
	return values
}

func desiredValues(before map[string]any, spec patchSpec) map[string]any {
	after := maps.Clone(before)
	if after == nil {
		after = map[string]any{}
	}
	if spec.Name != nil {
		after["name"] = *spec.Name
	}
	if spec.Folders != nil {
		after["folders"] = withoutDefault(*spec.Folders)
	}
	for name, value := range spec.Properties {
		if name != "password" {
			after[name] = value
		}
	}
	return after
}

func decodeFields(raw json.RawMessage) map[string]any {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) == nil && fields != nil {
		return fields
	}
	var folders []string
	if json.Unmarshal(raw, &folders) == nil {
		return map[string]any{"folders": folders}
	}
	return map[string]any{}
}

func valuesMatch(entry index.Entry, spec patchSpec, wanted map[string]any) bool {
	current := comparisonValues(entry, spec)
	for name, expected := range wanted {
		actual := current[name]
		if name == "folders" {
			if !folderSetsEqual(asStrings(actual), asStrings(expected)) {
				return false
			}
			continue
		}
		if expected == nil && actual == nil {
			continue
		}
		if !samePropertyValue(actual, expected) {
			return false
		}
	}
	return true
}

func valuesEqual(current, wanted map[string]any, spec patchSpec) bool {
	for name, expected := range wanted {
		actual := current[name]
		if name == "folders" {
			if !folderSetsEqual(asStrings(actual), asStrings(expected)) {
				return false
			}
			continue
		}
		if expected == nil && actual == nil {
			continue
		}
		if !samePropertyValue(actual, expected) {
			return false
		}
	}
	return true
}

func samePropertyValue(actual, expected any) bool {
	canonical := func(value any) any {
		raw, err := json.Marshal(value)
		if err != nil {
			return value
		}
		var decoded any
		if json.Unmarshal(raw, &decoded) != nil {
			return value
		}
		return decoded
	}
	return reflect.DeepEqual(canonical(actual), canonical(expected))
}

func asStrings(value any) []string {
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			text, _ := value.(string)
			result = append(result, text)
		}
		return result
	default:
		return nil
	}
}

func withoutDefault(folders []string) []string {
	result := make([]string, 0, len(folders))
	seen := map[string]bool{}
	for _, folder := range folders {
		if folder != "" && folder != defaultGroupID && !seen[folder] {
			seen[folder] = true
			result = append(result, folder)
		}
	}
	sort.Strings(result)
	return result
}

func folderSetsEqual(a, b []string) bool {
	return slices.Equal(withoutDefault(a), withoutDefault(b))
}

func folderDiff(current, desired []string) (add, remove []string) {
	currentSet := map[string]bool{}
	desiredSet := map[string]bool{}
	for _, id := range withoutDefault(current) {
		currentSet[id] = true
	}
	for _, id := range withoutDefault(desired) {
		desiredSet[id] = true
		if !currentSet[id] {
			add = append(add, id)
		}
	}
	for id := range currentSet {
		if !desiredSet[id] {
			remove = append(remove, id)
		}
	}
	sort.Strings(add)
	sort.Strings(remove)
	return add, remove
}

func (s *Stepper) finishCamera(item oprec.Item, read cameraRead, spec patchSpec, release, bump bool) oprun.StepResult {
	result := okResult(item)
	if !read.hasRecord {
		return result
	}
	props := maps.Clone(read.record.Props)
	if props == nil {
		// maps.Clone от nil даёт nil: у записи без свойств запись в карту уронила бы процесс.
		props = map[string]any{}
	}
	setProps := false
	if spec.Properties != nil {
		for _, name := range []string{"short", "recordDetectorIds"} {
			if value, ok := spec.Properties[name]; ok {
				setProps = true
				if value == nil {
					delete(props, name)
				} else {
					props[name] = value
				}
			}
		}
	}
	if bump && forgetsEdgeMemory(item) {
		// Номер записи растёт с каждой правкой, поэтому отметка не повторяется.
		props[edgeForgetProp], setProps = versionNext(read.record), true
	}
	hashes, err := read.fresh.Hashes(props)
	if err != nil {
		return unknownResult(item)
	}
	result.Item.Version = unitver.Version(read.record)
	if bump {
		result.Item.Version = versionNext(read.record)
	}
	result.Unit = map[string]oprec.UnitUpdate{item.TargetID: {
		Record:  read.record,
		Update:  unitver.Update{Bump: bump, Hashes: hashes, Props: props, SetProps: setProps},
		Release: release,
	}}
	return result
}

func (s *Stepper) execPatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, resolved bool) oprun.StepResult {
	if entry, err := s.idx.Get(item.TargetID); err == nil {
		if entry.Kind == "volume" {
			return s.execVolumePatch(ctx, conn, op, item, entry)
		}
		if entry.Kind == "storage" {
			return s.execEdgePatch(ctx, conn, op, item, entry)
		}
		if entry.Kind == "domain" {
			return s.execDomainPatch(ctx, conn, op, item)
		}
	}
	spec, err := parsePatch(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	// Поля драйвера (drv.*) пишутся тем же ChangeConfig, но проверяются и сравниваются отдельно:
	// в индексе и index.Entry их нет.
	drvRequest := drvparams.Split(spec.Properties)
	record := hasRecordSpec(spec)
	var beforeRead cameraRead
	if record {
		beforeRead, err = s.readCameraFull(ctx, conn, item.TargetID)
	} else {
		beforeRead, err = s.readCamera(ctx, conn, item.TargetID)
	}
	if err != nil {
		return unknownResult(item)
	}
	before := currentValues(beforeRead.entry, spec)
	var after, drvWanted map[string]any
	switch {
	case op.RevertOf != nil:
		after = decodeFields(item.Undo.Before)
		drvWanted = drvparams.Split(after)
	case op.RedoOf != nil:
		after = decodeFields(item.Undo.After)
		drvWanted = drvparams.Split(after)
	default:
		drvWanted = drvRequest
		after = desiredValues(before, spec)
		if record {
			desired := mergeRecordValues(beforeRead.entry, after)
			before = completeRecordValues(beforeRead.entry, before)
			after = completeRecordValues(desired, after)
		}
	}
	drvChanges, failed, ok := s.checkDriver(ctx, conn, item, beforeRead.entry, drvWanted)
	if !ok {
		return failed
	}
	// drvAfter — значения drv.*, которые шаг пишет: в историю и сверку исхода идут только они.
	drvBefore, drvAfter := map[string]any{}, map[string]any{}
	for _, change := range drvChanges {
		drvBefore[change.Field], drvAfter[change.Field] = change.Before, change.After
	}
	if op.RevertOf == nil && op.RedoOf == nil {
		item.Undo.Before = rawJSON(withValues(before, drvBefore))
		item.Undo.After = rawJSON(withValues(after, drvAfter))
		if !hasPassword(spec) && len(drvChanges) == 0 && valuesMatch(beforeRead.entry, spec, after) {
			return s.finishCamera(item, beforeRead, spec, true, false)
		}
	}

	writeSpec := spec
	if op.RevertOf != nil || op.RedoOf != nil {
		if name, ok := after["name"].(string); ok {
			writeSpec.Name = &name
		}
		if folders := asStrings(after["folders"]); folders != nil {
			writeSpec.Folders = &folders
		}
		for name, value := range after {
			if name != "name" && name != "folders" {
				writeSpec.Properties[name] = value
			}
		}
	}
	var changes []ngp.UnitChange
	channelProps := map[string]any{}
	deviceProps := map[string]any{}
	if writeSpec.Name != nil {
		ngp.SetCameraName(channelProps, deviceProps, *writeSpec.Name, beforeRead.fresh.SingleChannel)
	}
	for name, value := range writeSpec.Properties {
		switch name {
		case "identifier":
			text := ""
			if value != nil {
				text, _ = value.(string)
			}
			channelProps["display_id"] = text
		case "login", "password":
			text := ""
			if value != nil {
				text, _ = value.(string)
			}
			if name == "login" {
				deviceProps["user"] = text
			} else {
				deviceProps["password"] = text
			}
		}
	}
	if len(channelProps) > 0 {
		changes = append(changes, ngp.UnitChange{UID: beforeRead.fresh.ChannelUID, Type: "VideoChannel", Props: channelProps})
	}
	if len(deviceProps) > 0 {
		changes = append(changes, ngp.UnitChange{UID: beforeRead.fresh.DeviceUID, Type: "DeviceIpint", Props: deviceProps})
	}
	// Один объект NGP — один элемент changed: имя канала и его параметр драйвера уходят вместе.
	changes = drvparams.MergeUnitChanges(append(changes, drvparams.UnitChanges(drvChanges)...))
	writeFailed := false
	if len(changes) > 0 {
		result, err := conn.ChangeConfig(ctx, nil, changes, nil)
		writeFailed = err != nil || len(result.Failed) > 0
	}
	if writeSpec.Folders != nil {
		failed, err := s.applyFolders(ctx, conn, beforeRead, *writeSpec.Folders)
		writeFailed = writeFailed || err != nil || failed
	}
	if record {
		desired := mergeRecordValues(beforeRead.entry, after)
		recordModeFromPlan(op, item, desired)
		failed, recordErr := s.applyRecordPlan(ctx, conn, beforeRead, desired, deferReplicaSource(op, item))
		if result, ok := recordPlanFailure(item, recordErr); ok {
			return result
		}
		if recordErr != nil && !failed && !writeFailed && len(changes) == 0 && writeSpec.Folders == nil {
			return addCallFailure(item, recordErr)
		}
		writeFailed = writeFailed || failed || recordErr != nil
	}
	var afterRead cameraRead
	var readErr error
	if record {
		afterRead, readErr = s.readCameraFull(ctx, conn, item.TargetID)
	} else {
		afterRead, readErr = s.readCamera(ctx, conn, item.TargetID)
	}
	if readErr != nil {
		return unknownResult(item)
	}
	if writeFailed && (!valuesMatch(afterRead.entry, spec, after) || !s.driverMatches(ctx, conn, afterRead.entry, drvAfter)) {
		return unknownResult(item)
	}
	result := s.finishCamera(item, afterRead, writeSpec, true, true)
	if record && result.Item.State == "ok" {
		// Откат и повтор пишут все поля из истории, правка — только изменённые drv.*.
		recorded := drvAfter
		if op.RevertOf != nil || op.RedoOf != nil {
			recorded = drvWanted
		}
		result.Item.Undo.After = rawJSON(withValues(completeRecordValues(afterRead.entry, after), recorded))
	}
	return result
}

// checkDriver проверяет поля drv.* шага по свежему чтению параметров драйвера под сессией операции, как
// одиночный PATCH (drvparams.Check): NGP пределы не проверяет. Отказ — fail VALIDATION_FAILED с field
// и params отказа PATCH; ok=false — вернуть failed. Значение, равное текущему, в правку не входит.
func (s *Stepper) checkDriver(ctx context.Context, conn *ngp.Conn, item oprec.Item, entry index.Entry, wanted map[string]any) ([]drvparams.Change, oprun.StepResult, bool) {
	if len(wanted) == 0 {
		return nil, oprun.StepResult{}, true
	}
	if entry.Kind != "camera" {
		return nil, failResult(item, "VALIDATION_FAILED", map[string]any{
			"field": drvparams.FirstPointer(wanted), "keyword": "additionalProperties", "reason": "unknown",
		}), false
	}
	fields, err := drvparams.ReadCamera(ctx, conn, s.idx, entry)
	if err != nil {
		return nil, unknownResult(item), false
	}
	changes, pr := drvparams.Check(fields, wanted)
	if pr != nil {
		params := maps.Clone(pr.Params)
		params["field"] = pr.Field
		return nil, failResult(item, "VALIDATION_FAILED", params), false
	}
	return changes, oprun.StepResult{}, true
}

// driverMatches — значения drv.* камеры в NGP равны wanted; сбой чтения — нет.
func (s *Stepper) driverMatches(ctx context.Context, conn *ngp.Conn, entry index.Entry, wanted map[string]any) bool {
	if len(wanted) == 0 {
		return true
	}
	fields, err := drvparams.ReadCamera(ctx, conn, s.idx, entry)
	return err == nil && drvparams.Matches(fields, wanted)
}

// matchesWithDriver — valuesMatch с полями drv.*: их значения — из свежего чтения параметров драйвера,
// в index.Entry их нет.
func (s *Stepper) matchesWithDriver(ctx context.Context, conn *ngp.Conn, entry index.Entry, spec patchSpec, wanted map[string]any) bool {
	spec.Properties = maps.Clone(spec.Properties)
	drvparams.Split(spec.Properties)
	wanted = maps.Clone(wanted)
	driver := drvparams.Split(wanted)
	return valuesMatch(entry, spec, wanted) && s.driverMatches(ctx, conn, entry, driver)
}

// withValues — копия values с добавленными extra.
func withValues(values, extra map[string]any) map[string]any {
	result := maps.Clone(values)
	if result == nil {
		result = map[string]any{}
	}
	maps.Copy(result, extra)
	return result
}

func (s *Stepper) applyFolders(ctx context.Context, conn *ngp.Conn, read cameraRead, desired []string) (bool, error) {
	current, err := conn.GroupIDs(ctx, read.entry.NGPUID)
	if err != nil {
		return false, err
	}
	add, remove := folderDiff(current, desired)
	return conn.SetMembership(ctx, read.entry.NGPUID, add, remove)
}

func parseFolders(item oprec.Item) []string {
	var folders []string
	if json.Unmarshal(item.Req, &folders) == nil {
		return folders
	}
	return asStrings(decodeFields(item.Req)["folders"])
}

func (s *Stepper) execFolders(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) oprun.StepResult {
	if item.ParentRef != nil {
		return s.execCreatedFolders(ctx, conn, op, item)
	}
	desired := withoutDefault(parseFolders(item))
	beforeRead, err := s.readCamera(ctx, conn, item.TargetID)
	if err != nil {
		return unknownResult(item)
	}
	before := withoutDefault(beforeRead.entry.Folders)
	item.Undo.Before = rawJSON(map[string]any{"folders": before})
	item.Undo.After = rawJSON(map[string]any{"folders": desired})
	failed, callErr := s.applyFolders(ctx, conn, beforeRead, desired)
	afterRead, readErr := s.readCamera(ctx, conn, item.TargetID)
	if readErr != nil {
		return unknownResult(item)
	}
	if (callErr != nil || failed) && !folderSetsEqual(afterRead.entry.Folders, desired) {
		return unknownResult(item)
	}
	return s.finishCamera(item, afterRead, patchSpec{}, true, true)
}

func (s *Stepper) resolvePatch(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	if _, before, after, ok := parsePresetItem(item); ok {
		if op.RevertOf != nil {
			before, after = after, before
		}
		return s.resolvePreset(ctx, conn, op, item, before, after, now, waitUntil)
	}
	if entry, err := s.idx.Get(item.TargetID); err == nil {
		if entry.Kind == "volume" {
			return s.resolveVolumePatch(ctx, conn, op, item, entry, now, waitUntil)
		}
		if entry.Kind == "storage" {
			return s.resolveEdgePatch(ctx, conn, item, entry, now, waitUntil)
		}
		if entry.Kind == "domain" {
			return s.resolveDomainPatch(ctx, conn, op, item, now, waitUntil)
		}
	}
	spec, err := parsePatch(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	drvparams.Split(spec.Properties)
	record := hasRecordSpec(spec)
	read, err := s.readCamera(ctx, conn, item.TargetID)
	if record {
		read, err = s.readCameraFull(ctx, conn, item.TargetID)
	}
	after := decodeFields(item.Undo.After)
	before := decodeFields(item.Undo.Before)
	var current map[string]any
	if err == nil {
		current = comparisonValues(read.entry, spec)
		// drv.* сверяются по свежему чтению параметров драйвера: в индексе их нет.
		if hasDriverField(after) || hasDriverField(before) {
			var fields []drvparams.Field
			if fields, err = drvparams.ReadCamera(ctx, conn, s.idx, read.entry); err == nil {
				maps.Copy(current, drvparams.Values(fields))
			}
		}
	}
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		if passwordOnly(spec) {
			return reexecResult()
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	if passwordOnly(spec) {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return reexecResult()
	}
	if len(after) == 0 || len(before) == 0 {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return reexecResult()
	}
	if valuesEqual(current, after, spec) {
		result := s.finishCamera(item, read, spec, true, true)
		if record {
			result.Item.Undo.After = rawJSON(completeRecordValues(read.entry, after))
		}
		return result
	}
	if !valuesEqual(current, before, spec) {
		result := s.finishCamera(item, read, spec, false, true)
		failed := failResult(item, "VERSION_MISMATCH", nil)
		failed.Unit = result.Unit
		failed.Item.Version = result.Item.Version
		return failed
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

func hasPassword(spec patchSpec) bool {
	_, ok := spec.Properties["password"]
	return ok
}

func passwordOnly(spec patchSpec) bool {
	if spec.Name != nil || spec.Folders != nil || len(spec.Properties) != 1 {
		return false
	}
	_, ok := spec.Properties["password"]
	return ok
}

func (s *Stepper) resolveFolders(ctx context.Context, conn *ngp.Conn, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	read, err := s.readCamera(ctx, conn, item.TargetID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	current, err := conn.GroupIDs(ctx, read.entry.NGPUID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	before := asStrings(decodeFields(item.Undo.Before)["folders"])
	after := asStrings(decodeFields(item.Undo.After)["folders"])
	if folderSetsEqual(current, after) {
		return s.finishCamera(item, read, patchSpec{}, true, true)
	}
	if !folderSetsEqual(current, before) {
		result := s.finishCamera(item, read, patchSpec{}, false, true)
		failed := failResult(item, "VERSION_MISMATCH", nil)
		failed.Unit = result.Unit
		failed.Item.Version = result.Item.Version
		return failed
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

func hasDriverField(values map[string]any) bool {
	for name := range values {
		if drvparams.IsField(name) {
			return true
		}
	}
	return false
}
