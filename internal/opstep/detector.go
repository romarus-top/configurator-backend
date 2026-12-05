package opstep

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/opplan"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
)

func parseCreate(item oprec.Item) (opplan.CreateUnit, error) {
	var body struct {
		Kind       string         `json:"kind"`
		Name       string         `json:"name"`
		Properties map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(item.Req, &body); err != nil {
		return opplan.CreateUnit{}, err
	}
	detectorKind, _ := body.Properties["detectorKind"].(string)
	factory, ok := opplan.FactoryFor(detectorKind)
	if body.Kind != "det" || !ok {
		return opplan.CreateUnit{}, fmt.Errorf("opstep: неизвестная factory %q", detectorKind)
	}
	name := body.Name
	if name == "" {
		name = factory.DefaultName
	}
	return opplan.CreateUnit{
		Kind: body.Kind, DisplayName: name, Detector: factory.Detector,
		SensitivityProperty: factory.SensitivityProperty, Properties: body.Properties,
	}, nil
}

func (s *Stepper) freshChannel(ctx context.Context, conn *ngp.Conn, uid string) (cameraRead, ngp.Unit, error) {
	read, err := s.readCamera(ctx, conn, uid)
	if err != nil {
		return cameraRead{}, ngp.Unit{}, err
	}
	if read.fresh.ChannelUID == "" {
		return cameraRead{}, ngp.Unit{}, missingParent(oprec.Item{TargetID: uid})
	}
	units, _, _, err := conn.ListUnitsStream(ctx, []string{read.fresh.ChannelUID}, 0x5)
	if err != nil {
		return cameraRead{}, ngp.Unit{}, fmt.Errorf("opstep: чтение видеоканала: %w", err)
	}
	if len(units) != 1 {
		return cameraRead{}, ngp.Unit{}, fmt.Errorf("opstep: ожидали один видеоканал, получено %d", len(units))
	}
	return read, units[0], nil
}

func detectorChildren(channel ngp.Unit) []ngp.Unit {
	var result []ngp.Unit
	for _, child := range channel.Children {
		if child.Type == "AVDetector" {
			result = append(result, child)
		}
	}
	return result
}

func childUIDs(children []ngp.Unit) []string {
	result := make([]string, 0, len(children))
	for _, child := range children {
		result = append(result, child.UID)
	}
	return result
}

func matchingChildren(children []ngp.Unit, before []string, spec opplan.CreateUnit) []ngp.Unit {
	old := make(map[string]bool, len(before))
	for _, uid := range before {
		old[uid] = true
	}
	var matches []ngp.Unit
	for _, child := range children {
		if old[child.UID] {
			continue
		}
		detector, _ := child.Properties["detector"].(string)
		if detector == spec.Detector && child.DisplayName == spec.DisplayName {
			matches = append(matches, child)
		}
	}
	return matches
}

func createdResult(ctx context.Context, conn *ngp.Conn, item oprec.Item, child ngp.Unit, bump bool) oprun.StepResult {
	createdID := extid.FromNGP(child.UID)
	if child.Type == "DeviceIpint" {
		// Внешний uid камеры — от точки доступа видеоканала (index/build.go:232), а не от устройства.
		if accessPoint := deviceChannelAccessPoint(ctx, conn, child); accessPoint != "" {
			createdID = extid.FromNGP(accessPoint)
		}
	}
	version := child.ConfigETag
	item.CreatedID = &createdID
	item.Undo.CreatedVersion = &version
	result := okResult(item)
	result.Unit = unitRelease(ctx, conn, item.TargetID, bump)
	return result
}

func createdResultByUID(ctx context.Context, conn *ngp.Conn, item oprec.Item, uid string) oprun.StepResult {
	units, _, _, err := conn.ListUnitsStream(ctx, []string{uid}, 0)
	if err == nil && len(units) == 1 {
		return createdResult(ctx, conn, item, units[0], false)
	}
	createdID := extid.FromNGP(uid)
	version := ""
	item.CreatedID = &createdID
	item.Undo.CreatedVersion = &version
	result := okResult(item)
	result.Unit = unitRelease(ctx, conn, item.TargetID, false)
	return result
}

func createProperties(spec opplan.CreateUnit) map[string]any {
	props := map[string]any{"detector": spec.Detector, "display_name": spec.DisplayName}
	if value, ok := spec.Properties["sensitivity"]; ok {
		var number float64
		switch value := value.(type) {
		case float64:
			number = value
		case int:
			number = float64(value)
		case int32:
			number = float64(value)
		case int64:
			number = float64(value)
		default:
			return props
		}
		if number >= math.MinInt32 && number <= math.MaxInt32 {
			props[spec.SensitivityProperty] = int32(number)
		}
	}
	return props
}

func (s *Stepper) execCreate(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	spec, err := parseCreate(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	item.Undo.Before = rawJSON(prepared.Before)
	channelUID := ""
	if item.ParentRef != nil {
		parent, err := s.createdParent(ctx, conn, op, item)
		if err != nil {
			return unknownResult(item)
		}
		if made, ok := ngpMotionDetector(op, item, spec, parent.channel); ok {
			return s.adoptDetector(ctx, conn, op, item, spec, made)
		}
		channelUID = parent.channel.UID
	} else {
		read, err := s.readCamera(ctx, conn, item.TargetID)
		if err != nil {
			return unknownResult(item)
		}
		channelUID = read.fresh.ChannelUID
	}
	call, callErr := conn.ChangeConfig(ctx, []ngp.UnitAdd{{
		ParentUID: channelUID, Type: "AVDetector", Props: createProperties(spec),
	}}, nil, nil)
	var channel ngp.Unit
	var readErr error
	if item.ParentRef != nil {
		var parent createdParent
		parent, readErr = s.createdParent(ctx, conn, op, item)
		channel = parent.channel
	} else {
		_, channel, readErr = s.freshChannel(ctx, conn, item.TargetID)
	}
	if readErr == nil {
		matches := matchingChildren(detectorChildren(channel), prepared.Before, spec)
		if len(matches) == 1 {
			return createdResult(ctx, conn, item, matches[0], false)
		}
		if len(matches) > 1 {
			return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
		}
	}
	if callErr != nil {
		return addCallFailure(item, callErr)
	}
	// Определённый отказ NGP (код, кроме CONFIG_ERROR_UNKNOWN) — fail сразу; CONFIG_ERROR_UNKNOWN
	// «fanout request has failed» — неизвестный исход (Н-92, docs/dev-notes/ngp-ответы-стенд-п1.md, раздел 3).
	uid := ""
	if len(call.Added) == 1 {
		uid = call.Added[0].UID
	}
	return s.creationCallResult(ctx, conn, op, item, uid, call.Failed)
}

// adoptDetector отдаёт строке детектор, заведённый NGP, с её именем и чувствительностью. Неизвестный исход
// правки ищет resolveCreatedDetector по имени строки.
func (s *Stepper) adoptDetector(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, spec opplan.CreateUnit, made ngp.Unit) oprun.StepResult {
	props := createProperties(spec)
	delete(props, "detector")
	call, err := conn.ChangeConfig(ctx, nil, []ngp.UnitChange{{UID: made.UID, Type: "AVDetector", Props: props}}, nil)
	if err != nil {
		return addCallFailure(item, err)
	}
	if len(call.Failed) > 0 {
		return s.creationCallResult(ctx, conn, op, item, "", call.Failed)
	}
	return createdResultByUID(ctx, conn, item, made.UID)
}

func (s *Stepper) resolveCreate(ctx context.Context, conn *ngp.Conn, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	spec, err := parseCreate(item)
	if err != nil {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	matches := matchingChildren(detectorChildren(channel), intent.Before, spec)
	if len(matches) == 1 {
		return createdResult(ctx, conn, item, matches[0], true)
	}
	if len(matches) > 1 {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
}

func findCreated(children []ngp.Unit, createdID string) (ngp.Unit, bool) {
	for _, child := range children {
		if extid.FromNGP(child.UID) == createdID {
			return child, true
		}
	}
	return ngp.Unit{}, false
}

func (s *Stepper) execRevertCreated(ctx context.Context, conn *ngp.Conn, item oprec.Item) oprun.StepResult {
	if item.CreatedID == nil {
		return unsupported(item, "createUnit")
	}
	_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
	if err != nil {
		return unknownResult(item)
	}
	child, found := findCreated(detectorChildren(channel), *item.CreatedID)
	if !found {
		result := okResult(item)
		result.Item.Undo.Reverted = true
		return result
	}
	if item.Undo.CreatedVersion == nil || *item.Undo.CreatedVersion != child.ConfigETag {
		return unsupported(item, "createdModified")
	}
	call, err := conn.ChangeConfig(ctx, nil, nil, []ngp.UnitRemove{{UID: child.UID, Type: "AVDetector"}})
	if err != nil || len(call.Failed) > 0 {
		return unknownResult(item)
	}
	result := okResult(item)
	result.Item.Undo.Reverted = true
	return result
}

func (s *Stepper) resolveRemoved(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	if item.CreatedID == nil {
		return unsupported(item, "createUnit")
	}
	_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	_, found := findCreated(detectorChildren(channel), *item.CreatedID)
	if !found {
		return okResult(item)
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}

// refused — отказ шага отката или повтора до вызова NGP: объект не менялся, поэтому захват своей
// операции снимается тем же Commit итога без роста n. Без этого запись остаётся с pending op/<id>
// до пересборки индекса, и второй экземпляр не подставляет в чтение версию чужой правки
// (catchUp пропускает захваченную запись): DELETE с версией из GET получал 412.
func refused(ctx context.Context, conn *ngp.Conn, op oprec.Op, result oprun.StepResult) oprun.StepResult {
	if result.Unit == nil {
		result.Unit = ownRelease(ctx, conn, result.Item.TargetID, "op/"+op.ID)
	}
	return result
}

// refusedIfFailed — refused для шагов, у которых fail бывает только до вызова NGP
// (execRevertCreated: сбой ChangeConfig — неизвестный исход, а не fail).
func refusedIfFailed(ctx context.Context, conn *ngp.Conn, op oprec.Op, result oprun.StepResult) oprun.StepResult {
	if !result.Unknown && result.Item.State == "fail" {
		return refused(ctx, conn, op, result)
	}
	return result
}

func (s *Stepper) execRevert(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	if item.Action == "delete" || item.Action == "action" {
		return refused(ctx, conn, op, unsupported(item, item.Action))
	}
	if item.Action == "move" {
		return s.execMove(ctx, conn, op, item)
	}
	if item.Action == "createUnit" {
		body, err := parseCreateHeader(item)
		if err != nil {
			return refused(ctx, conn, op, failResult(item, "VALIDATION_FAILED", nil))
		}
		if body.Kind == "det" {
			return refusedIfFailed(ctx, conn, op, s.execRevertCreated(ctx, conn, item))
		}
		if body.Kind != "folder" {
			unit, found, err := s.findCreatedRoot(ctx, conn, op, item, body)
			if err != nil {
				return unknownResult(item)
			}
			if !found {
				item.Undo.Reverted = true
				return okResult(item)
			}
			if item.Undo.CreatedVersion != nil && *item.Undo.CreatedVersion != unit.ConfigETag {
				return refused(ctx, conn, op, unsupported(item, "createdModified"))
			}
		}
		result := s.execRemoveRoot(ctx, conn, op, item)
		if !result.Unknown && result.Item.State == "ok" {
			result.Item.Undo.Reverted = true
		}
		return result
	}
	if item.Action == "removed" {
		return refusedIfFailed(ctx, conn, op, s.execRevertCreated(ctx, conn, item))
	}
	if item.Action == "folders" {
		return refused(ctx, conn, op, unsupported(item, "folders"))
	}
	if item.Action != "patch" {
		return refused(ctx, conn, op, unsupported(item, item.Action))
	}
	if change, before, after, ok := parsePresetItem(item); ok {
		return s.execPreset(ctx, conn, op, item, change, after, before)
	}
	spec, err := parsePatch(item)
	if err != nil {
		return refused(ctx, conn, op, failResult(item, "VALIDATION_FAILED", nil))
	}
	if spec.Folders != nil {
		return refused(ctx, conn, op, unsupported(item, "folders"))
	}
	if _, ok := spec.Properties["password"]; ok {
		return refused(ctx, conn, op, unsupported(item, "password"))
	}
	if entry, err := s.idx.Get(item.TargetID); err == nil && entry.Kind == "volume" {
		result := s.execVolumePatch(ctx, conn, op, item, entry)
		if result.Item.State == "ok" {
			result.Item.Undo.Reverted = true
		}
		return result
	}
	if entry, err := s.idx.Get(item.TargetID); err == nil && (entry.Kind == "storage" || entry.Kind == "domain") {
		result := s.execPatch(ctx, conn, op, item, false)
		if result.Item.State == "ok" {
			result.Item.Undo.Reverted = true
		}
		return result
	}
	read, err := s.readCamera(ctx, conn, item.TargetID)
	if hasRecordSpec(spec) {
		read, err = s.readCameraFull(ctx, conn, item.TargetID)
	}
	if err != nil {
		return unknownResult(item)
	}
	if !valuesMatch(read.entry, spec, decodeFields(item.Undo.After)) {
		return refused(ctx, conn, op, failResult(item, "VERSION_MISMATCH", nil))
	}
	result := s.execPatch(ctx, conn, op, item, false)
	if result.Item.State == "ok" {
		result.Item.Undo.Reverted = true
	}
	return result
}

func (s *Stepper) execRedo(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	if item.Action == "delete" || item.Action == "action" {
		return refused(ctx, conn, op, unsupported(item, item.Action))
	}
	if item.Action == "move" {
		return s.execMove(ctx, conn, op, item)
	}
	if item.Action == "createUnit" || item.Action == "removed" {
		return refused(ctx, conn, op, unsupported(item, "createUnit"))
	}
	if item.Action == "folders" {
		return refused(ctx, conn, op, unsupported(item, "folders"))
	}
	if item.Action != "patch" {
		return refused(ctx, conn, op, unsupported(item, item.Action))
	}
	if change, before, after, ok := parsePresetItem(item); ok {
		return s.execPreset(ctx, conn, op, item, change, before, after)
	}
	spec, err := parsePatch(item)
	if err != nil {
		return refused(ctx, conn, op, failResult(item, "VALIDATION_FAILED", nil))
	}
	if spec.Folders != nil {
		return refused(ctx, conn, op, unsupported(item, "folders"))
	}
	if _, ok := spec.Properties["password"]; ok {
		return refused(ctx, conn, op, unsupported(item, "password"))
	}
	if entry, err := s.idx.Get(item.TargetID); err == nil && entry.Kind == "volume" {
		result := s.execVolumePatch(ctx, conn, op, item, entry)
		if result.Item.State == "ok" {
			result.Item.Undo.Reverted = false
		}
		return result
	}
	if entry, err := s.idx.Get(item.TargetID); err == nil && (entry.Kind == "storage" || entry.Kind == "domain") {
		result := s.execPatch(ctx, conn, op, item, false)
		if result.Item.State == "ok" {
			result.Item.Undo.Reverted = false
		}
		return result
	}
	read, err := s.readCamera(ctx, conn, item.TargetID)
	if hasRecordSpec(spec) {
		read, err = s.readCameraFull(ctx, conn, item.TargetID)
	}
	if err != nil {
		return unknownResult(item)
	}
	if !valuesMatch(read.entry, spec, decodeFields(item.Undo.Before)) {
		return refused(ctx, conn, op, failResult(item, "VERSION_MISMATCH", nil))
	}
	result := s.execPatch(ctx, conn, op, item, false)
	if result.Item.State == "ok" {
		result.Item.Undo.Reverted = false
	}
	return result
}

// deviceChannelAccessPoint — точка доступа первого видеоканала устройства; пусто, если канал не прочитан.
func deviceChannelAccessPoint(ctx context.Context, conn *ngp.Conn, device ngp.Unit) string {
	channels := device.Children
	if !hasVideoChannel(channels) {
		full, _, _, err := conn.ListUnitsStream(ctx, []string{device.UID}, 5)
		if err != nil || len(full) != 1 {
			return ""
		}
		channels = full[0].Children
	}
	for _, channel := range channels {
		if channel.Type == "VideoChannel" && channel.AccessPoint != "" {
			return channel.AccessPoint
		}
	}
	return ""
}

func hasVideoChannel(units []ngp.Unit) bool {
	for _, unit := range units {
		if unit.Type == "VideoChannel" && unit.AccessPoint != "" {
			return true
		}
	}
	return false
}
