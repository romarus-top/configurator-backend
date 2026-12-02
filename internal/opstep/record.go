package opstep

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/oprec"
	"configurator-backend/internal/oprun"
	"configurator-backend/internal/unitpatch"
	"configurator-backend/internal/unitver"
)

type recordPlanError struct {
	code   string
	field  string
	reason string
}

func (e *recordPlanError) Error() string { return e.code + " " + e.field + " " + e.reason }

func hasRecordSpec(spec patchSpec) bool {
	for _, name := range unitpatch.RecordingFields {
		if _, ok := spec.Properties[name]; ok {
			return true
		}
	}
	return false
}

func recordValues(entry index.Entry) map[string]any {
	values := map[string]any{}
	for _, name := range unitpatch.RecordingFields {
		values[name] = entry.Properties[name]
	}
	if len(index.ExtraArchivesOf(entry)) > 0 {
		values["extraArchives"] = index.ExtraArchivesProperty(index.ExtraArchivesOf(entry))
	}
	return values
}

func completeRecordValues(entry index.Entry, base map[string]any) map[string]any {
	values := map[string]any{}
	for name, value := range base {
		values[name] = value
	}
	for name, value := range recordValues(entry) {
		values[name] = value
	}
	return values
}

func mergeRecordValues(entry index.Entry, values map[string]any) index.Entry {
	properties := map[string]any{}
	for name, value := range values {
		properties[name] = value
	}
	merged, _ := unitpatch.Merge(entry, unitpatch.Patch{Properties: properties})
	return withoutZeroRetention(merged)
}

// withoutZeroRetention — нулевой срок записи в NGP означает «своего срока нет», индекс его не показывает
// (index.ownRetention): план записи сравнивается с прочитанным в том же виде.
func withoutZeroRetention(entry index.Entry) index.Entry {
	if value := entry.Properties["retentionDays"]; value != nil && int32Or(value, 1) == 0 {
		delete(entry.Properties, "retentionDays")
	}
	rows := index.ExtraArchivesOf(entry)
	for i, row := range rows {
		if row.RetentionDays != nil && int32Or(row.RetentionDays, 1) == 0 {
			rows[i].RetentionDays = nil
		}
	}
	return entry
}

func comparisonValues(entry index.Entry, spec patchSpec) map[string]any {
	current := currentValues(entry, spec)
	if hasRecordSpec(spec) {
		return completeRecordValues(entry, current)
	}
	return current
}

func (s *Stepper) readCameraFrom(ctx context.Context, conn *ngp.Conn, idx *index.Index, uid string) (cameraRead, error) {
	records, err := unitver.New(unitver.Options{}).ReadKeys(ctx, conn, []string{uid})
	if err != nil {
		return cameraRead{}, err
	}
	fresh, err := index.LoadCameras(ctx, conn, idx, []string{uid})
	if err != nil {
		return cameraRead{}, err
	}
	current := fresh[uid]
	record, ok := records[uid]
	entry := current.Entry
	if ok {
		entry = index.ApplyRecord(entry, record)
	}
	return cameraRead{fresh: current, entry: entry, record: record, hasRecord: ok}, nil
}

func (s *Stepper) readCameraFull(ctx context.Context, conn *ngp.Conn, uid string) (cameraRead, error) {
	idx, err := index.BuildVersioned(ctx, conn, nil, nil, s.idx)
	if err != nil {
		return cameraRead{}, err
	}
	return s.readCameraFrom(ctx, conn, idx, uid)
}

func (s *Stepper) applyRecordPlan(ctx context.Context, conn *ngp.Conn, read cameraRead, desired index.Entry, deferSource bool) (bool, error) {
	contexts, err := conn.ArchiveContexts(ctx, read.entry.NGPUID)
	if err != nil {
		return true, err
	}
	replications, err := conn.Replications(ctx, read.entry.NGPUID)
	if err != nil {
		return true, err
	}
	archivePlan, replicationPlan, clearDefault, planErr := s.recordPlans(ctx, conn, read, desired, contexts, replications, deferSource)
	if planErr != nil {
		return false, planErr
	}
	writeFailed := false
	if len(archivePlan.Added)+len(archivePlan.Changed)+len(archivePlan.Removed) > 0 || archivePlan.DefaultArchive != nil {
		result, err := conn.ChangeArchiveContexts(ctx, archivePlan)
		writeFailed = err != nil || len(result.Failed) > 0
		if err != nil {
			// Не отправленная первая запись ничего не изменила: исход известен (ADR-010).
			return !errors.Is(err, ngp.ErrNotSent), err
		}
	}
	if clearDefault != "" {
		result, err := conn.ChangeArchiveContexts(ctx, ngp.ArchiveContextPlan{DefaultArchive: &ngp.DefaultArchive{
			ChannelUID: read.fresh.ChannelUID, CameraAccessPoint: read.entry.NGPUID, ArchiveAccessPoint: clearDefault,
		}})
		writeFailed = writeFailed || err != nil || len(result.Failed) > 0
		if err != nil {
			return true, err
		}
	}
	if len(replicationPlan.Added)+len(replicationPlan.Changed)+len(replicationPlan.Removed) > 0 {
		result, err := conn.ChangeReplications(ctx, replicationPlan)
		writeFailed = writeFailed || err != nil || len(result.Failed) > 0
	}
	return writeFailed, nil
}

type desiredRecord struct {
	archiveID string
	mode      string
	values    map[string]any
	field     string
}

func extraRecordValues(row index.ExtraArchive) map[string]any {
	values := map[string]any{
		"archiveId": row.ArchiveID, "recordMode": row.RecordMode, "stream": row.Stream,
		"retentionDays": row.RetentionDays, "preRecordSec": row.PreRecordSec,
	}
	if row.Decimation != "" {
		values["decimation"] = row.Decimation
	}
	if row.ReplicaFrom != nil || row.RecordMode == "replica" {
		values["replicaFrom"] = row.ReplicaFrom
	}
	return values
}

func desiredRecords(entry index.Entry) []desiredRecord {
	result := []desiredRecord{}
	if uid, _ := entry.Properties["archiveId"].(string); uid != "" {
		result = append(result, desiredRecord{archiveID: uid, mode: stringOr(entry.Properties["recordMode"], "none"), values: entry.Properties, field: "/properties"})
	}
	for i, row := range index.ExtraArchivesOf(entry) {
		if row.ArchiveID != "" {
			result = append(result, desiredRecord{
				archiveID: row.ArchiveID, mode: stringOr(row.RecordMode, "none"),
				values: extraRecordValues(row), field: fmt.Sprintf("/properties/extraArchives/%d", i),
			})
		}
	}
	return result
}

func (s *Stepper) recordPlans(ctx context.Context, conn *ngp.Conn, read cameraRead, desired index.Entry,
	contexts []ngp.ArchiveContext, replications []ngp.Replication, deferSource bool) (ngp.ArchiveContextPlan, ngp.ReplicationPlan, string, error) {
	archivePlan := ngp.ArchiveContextPlan{}
	replicationPlan := ngp.ReplicationPlan{}
	currentContexts := map[string]ngp.ArchiveContext{}
	currentDefault := ""
	for _, item := range contexts {
		currentContexts[item.StorageUID] = item
		if item.IsDefault {
			currentDefault = item.StorageUID + "/MultimediaStorage"
		}
	}
	currentReplications := map[string]ngp.Replication{}
	for _, item := range replications {
		currentReplications[item.StorageUID] = item
	}
	wanted := map[string]bool{}
	wantedReplication := map[string]bool{}
	mainPreRecord := desired.Properties["preRecordSec"]
	for _, row := range desiredRecords(desired) {
		archive, err := s.idx.Get(row.archiveID)
		if err != nil {
			return archivePlan, replicationPlan, "", &recordPlanError{code: "VALIDATION_FAILED", field: row.field + "/archiveId"}
		}
		wanted[archive.NGPUID] = true
		props := recordContextProps(row, mainPreRecord)
		props["camera_ref"] = read.entry.NGPUID
		if row.values["stream"] != nil {
			props["stream_index"] = s.recordStream(read, row.values["stream"])
		}
		current, exists := currentContexts[archive.NGPUID]
		if exists && row.field == "/properties" && row.values["preRecordSec"] == nil {
			// Откат отсутствующего свойства возвращает нулевую предзапись, а не сохраняет позднее значение.
			props["prerecord_sec"] = int32(0)
		}
		if !exists {
			archivePlan.Added = append(archivePlan.Added, ngp.UnitAdd{
				ParentUID: archive.NGPUID, ParentType: "MultimediaStorage", Type: "ArchiveContext", UID: ngp.ArchiveContextUID(archive.NGPUID, read.entry.NGPUID), Props: props,
			})
		} else {
			changed := changedRecordProps(props, current)
			if len(changed) > 0 {
				archivePlan.Changed = append(archivePlan.Changed, ngp.UnitChange{UID: current.UID, Type: "ArchiveContext", Props: changed})
			}
		}
		if deferSource && row.field == "/properties" && row.mode == "replica" {
			if _, ok := currentReplications[archive.NGPUID]; ok {
				wantedReplication[archive.NGPUID] = true
			}
			continue
		}
		if row.mode == "replica" {
			wantedReplication[archive.NGPUID] = true
			origin, err := s.replicationOrigin(ctx, conn, read, row)
			if err != nil {
				return archivePlan, replicationPlan, "", err
			}
			props := map[string]any{
				"camera_ref": read.entry.NGPUID, "replication_archive": origin,
				"constant_replication": false, "specific_fps": recordFPS(row.values["decimation"]),
			}
			if current, ok := currentReplications[archive.NGPUID]; ok {
				changed := map[string]any{}
				if current.Origin != origin {
					changed["replication_archive"] = origin
				}
				if current.SpecificFPS != props["specific_fps"] {
					changed["specific_fps"] = props["specific_fps"]
				}
				if len(changed) > 0 {
					replicationPlan.Changed = append(replicationPlan.Changed, ngp.UnitChange{UID: current.UID, Type: "Replication", Props: changed})
				}
			} else {
				replicationPlan.Added = append(replicationPlan.Added, ngp.UnitAdd{ParentUID: archive.NGPUID, ParentType: "MultimediaStorage", Type: "Replication", Props: props})
			}
		}
	}
	for _, current := range contexts {
		if !wanted[current.StorageUID] {
			archivePlan.Removed = append(archivePlan.Removed, ngp.UnitRemove{UID: current.UID, Type: "ArchiveContext"})
		}
	}
	for _, current := range replications {
		if !wantedReplication[current.StorageUID] {
			replicationPlan.Removed = append(replicationPlan.Removed, ngp.UnitRemove{UID: current.UID, Type: "Replication"})
		}
	}
	if primary, _ := desired.Properties["archiveId"].(string); primary != "" {
		archive, err := s.idx.Get(primary)
		if err != nil {
			return archivePlan, replicationPlan, "", err
		}
		accessPoint := archive.NGPUID + "/MultimediaStorage"
		if currentDefault != accessPoint {
			archivePlan.DefaultArchive = &ngp.DefaultArchive{ChannelUID: read.fresh.ChannelUID, CameraAccessPoint: read.entry.NGPUID, ArchiveAccessPoint: accessPoint}
		}
	}
	return archivePlan, replicationPlan, clearDefaultAfterRemoval(desired, currentDefault), nil
}

func clearDefaultAfterRemoval(desired index.Entry, currentDefault string) string {
	if primary, _ := desired.Properties["archiveId"].(string); primary != "" {
		return ""
	}
	return currentDefault
}

func recordContextProps(row desiredRecord, mainPreRecord any) map[string]any {
	props := map[string]any{
		"constant_recording": row.mode == "always",
		"specific_fps":       recordFPS(row.values["decimation"]),
	}
	if value := row.values["preRecordSec"]; value != nil {
		props["prerecord_sec"] = int32Or(value, 0)
	} else if row.field != "/properties" && mainPreRecord != nil {
		props["prerecord_sec"] = int32Or(mainPreRecord, 0)
	}
	// Нет своего срока — 0: срок хранилища действует и без подстановки (../ngp.axxon/mmss/VideoFileSystem/VFS.cpp:73-77).
	props["day_depth"] = int32Or(row.values["retentionDays"], 0)
	return props
}

func changedRecordProps(props map[string]any, current ngp.ArchiveContext) map[string]any {
	values := map[string]any{
		"constant_recording": current.ConstantRecording, "prerecord_sec": current.PrerecordSec,
		"day_depth": current.DayDepth, "specific_fps": current.SpecificFPS, "stream_index": currentStream(current),
	}
	changed := map[string]any{}
	for name, wanted := range props {
		if name == "camera_ref" {
			continue
		}
		if actual, ok := values[name]; !ok || !reflect.DeepEqual(actual, wanted) {
			changed[name] = wanted
		}
	}
	return changed
}

func currentStream(current ngp.ArchiveContext) any {
	return current.StreamIndex
}

func (s *Stepper) recordStream(read cameraRead, value any) string {
	if stream, _ := value.(string); stream != "" {
		return stream
	}
	if len(read.fresh.Streams) > 0 {
		return stringOr(read.fresh.Streams[0].Properties["streamId"], "0")
	}
	return "0"
}

func recordFPS(value any) float64 {
	switch value {
	case "keyframes":
		return -1
	case "20s":
		return 0.050
	case "30s":
		return 0.032
	case "60s":
		return 0.016
	case "120s":
		return 0.008
	case "240s":
		return 0.004
	default:
		return 0
	}
}

func (s *Stepper) replicationOrigin(ctx context.Context, conn *ngp.Conn, read cameraRead, row desiredRecord) (string, error) {
	if from, _ := row.values["replicaFrom"].(string); from != "" {
		archive, err := s.idx.Get(from)
		if err != nil {
			return "", &recordPlanError{code: "VALIDATION_FAILED", field: row.field + "/replicaFrom", reason: "sourceArchive"}
		}
		// replication_archive — точка доступа архива: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1875-1905.
		return archive.NGPUID + "/MultimediaStorage", nil
	}
	if read.fresh.DeviceUID == "" {
		return "", &recordPlanError{code: "VALIDATION_FAILED", field: row.field + "/replicaFrom", reason: "deviceUID"}
	}
	units, _, _, err := conn.ListUnitsStream(ctx, []string{read.fresh.DeviceUID}, 5)
	if err != nil {
		return "", err
	}
	embedded := ""
	for _, unit := range units {
		for _, child := range unit.Children {
			if child.Type == "EmbeddedStorage" {
				embedded = child.AccessPoint
			}
		}
	}
	if embedded == "" {
		return "", &recordPlanError{code: "VALIDATION_FAILED", field: row.field + "/replicaFrom", reason: "embeddedStorage"}
	}
	// Стенд: docs/dev-notes/стенд-2.1-пробы.md:83 — точка встроенного архива <устройство>/MultimediaStorage.0.
	return embedded, nil
}

func recordModeFromPlan(op oprec.Op, item oprec.Item, desired index.Entry) {
	spec := mustPatch(item)
	source, changingSource := spec.Properties["replicaFrom"]
	if !changingSource || desired.Properties["recordMode"] == "replica" {
		return
	}
	for _, previous := range op.Items {
		if previous.Index >= item.Index {
			break
		}
		if previous.TargetID != item.TargetID || previous.Action != "patch" {
			continue
		}
		spec, err := parsePatch(previous)
		if err == nil {
			if mode, ok := spec.Properties["recordMode"].(string); ok {
				desired.Properties["recordMode"] = mode
			}
		}
	}
	if desired.Properties["recordMode"] == "replica" {
		desired.Properties["replicaFrom"] = source
	}
}

func mustPatch(item oprec.Item) patchSpec {
	spec, _ := parsePatch(item)
	return spec
}

func deferReplicaSource(op oprec.Op, item oprec.Item) bool {
	spec, err := parsePatch(item)
	if err != nil || spec.Properties["recordMode"] != "replica" {
		return false
	}
	if _, exists := spec.Properties["replicaFrom"]; exists {
		return false
	}
	for _, next := range op.Items {
		if next.Index <= item.Index || next.TargetID != item.TargetID || next.Action != "patch" {
			continue
		}
		spec, err := parsePatch(next)
		if err == nil {
			if _, exists := spec.Properties["replicaFrom"]; exists {
				return true
			}
		}
	}
	return false
}

func recordPlanFailure(item oprec.Item, err error) (oprun.StepResult, bool) {
	var planErr *recordPlanError
	if !errors.As(err, &planErr) {
		return oprun.StepResult{}, false
	}
	params := map[string]any{}
	if planErr.field != "" {
		params["field"] = planErr.field
	}
	if planErr.reason != "" {
		params["reason"] = planErr.reason
	}
	return failResult(item, planErr.code, params), true
}
