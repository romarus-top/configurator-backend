package unitpatch

import (
	"fmt"

	"configurator-backend/internal/index"
	"configurator-backend/internal/problem"
)

// RecordingSource проверяет архивы итоговой записи камеры по индексу.
type RecordingSource interface {
	Unit(uid string) (index.Entry, bool)
}

// RecordingFields — поля камеры, которые описывают привязки и режим записи.
var RecordingFields = []string{
	"archiveId", "recordMode", "stream", "replicaFrom", "extraArchives", "preRecordSec", "retentionDays", "decimation",
}

// HasRecording сообщает, затрагивает ли правка план записи камеры.
func HasRecording(p Patch) bool {
	for _, name := range RecordingFields {
		if _, ok := p.Properties[name]; ok {
			return true
		}
	}
	return false
}

type recordingRow struct {
	archiveID string
	mode      string
	stream    string
	from      any
	field     string
}

// ValidateRecording проверяет итоговую запись камеры целиком. Вызывается после слияния всех шагов
// плана: промежуточный recordMode=replica ещё без replicaFrom допустим (контракт api-archive.js:334-357).
func ValidateRecording(entry index.Entry, source RecordingSource) *problem.Problem {
	if entry.Kind != "camera" {
		return nil
	}
	rows := recordingRows(entry)
	if len(rows) == 0 {
		return nil
	}
	main := rows[0]
	if main.archiveID == "" {
		if main.mode != "" && main.mode != "none" {
			return newProblem(problem.CodeValidationFailed, "/properties/archiveId", nil)
		}
	} else if problem := validateRecordMode(main, false, source); problem != nil {
		return problem
	}
	seen := map[string]bool{}
	byArchive := map[string]recordingRow{}
	for _, row := range rows {
		if row.archiveID == "" {
			continue
		}
		if seen[row.archiveID] {
			return newProblem(problem.CodeValidationFailed, row.field+"/archiveId", nil)
		}
		seen[row.archiveID] = true
		byArchive[row.archiveID] = row
		if row.field != "/properties" {
			if problem := validateRecordMode(row, true, source); problem != nil {
				return problem
			}
		}
	}
	for _, row := range rows {
		if row.mode != "replica" {
			continue
		}
		if from, ok := row.from.(string); ok && from != "" {
			sourceRow, exists := byArchive[from]
			if !exists || from == row.archiveID {
				return newProblem(problem.CodeValidationFailed, row.field+"/replicaFrom", nil)
			}
			if sourceRow.mode == "backup" || recordingCycle(byArchive, row.archiveID) {
				return newProblem(problem.CodeValidationFailed, row.field+"/replicaFrom", nil)
			}
			if recordStream(row.stream) != recordStream(sourceRow.stream) {
				return newProblem(problem.CodeValidationFailed, row.field+"/stream", nil)
			}
			continue
		}
		if !mainStream(row.stream) {
			return newProblem(problem.CodeNotSupported, row.field+"/stream", nil)
		}
	}
	return nil
}

func recordingRows(entry index.Entry) []recordingRow {
	properties := entry.Properties
	rows := []recordingRow{{
		archiveID: stringProperty(properties["archiveId"]), mode: stringProperty(properties["recordMode"]),
		stream: stringProperty(properties["stream"]), from: properties["replicaFrom"], field: "/properties",
	}}
	for i, row := range index.ExtraArchivesOf(entry) {
		rows = append(rows, recordingRow{
			archiveID: row.ArchiveID, mode: row.RecordMode, stream: row.Stream, from: row.ReplicaFrom,
			field: fmt.Sprintf("/properties/extraArchives/%d", i),
		})
	}
	return rows
}

func validateRecordMode(row recordingRow, extra bool, source RecordingSource) *problem.Problem {
	switch row.mode {
	case "", "none", "always", "replica":
		return nil
	case "backup":
		if extra && archiveAdmitsBackup(row.archiveID, source) {
			return nil
		}
		return newProblem(problem.CodeNotSupported, row.field+"/recordMode", nil)
	default:
		return newProblem(problem.CodeNotSupported, row.field+"/recordMode", nil)
	}
}

func archiveAdmitsBackup(uid string, source RecordingSource) bool {
	if source == nil {
		return false
	}
	archive, ok := source.Unit(uid)
	if !ok {
		return false
	}
	if archive.Kind == "backup" {
		return true
	}
	for _, mode := range recordArray(archive.Properties["recordModes"]) {
		if mode == "backup" {
			return true
		}
	}
	return false
}

func recordingCycle(rows map[string]recordingRow, start string) bool {
	seen := map[string]bool{}
	for start != "" && !seen[start] {
		seen[start] = true
		row, ok := rows[start]
		if !ok || row.mode != "replica" {
			return false
		}
		start, _ = row.from.(string)
	}
	return start != ""
}

func recordStream(value string) string {
	if value == "" || value == "0" {
		return "main"
	}
	return value
}

func mainStream(value string) bool {
	return recordStream(value) == "main"
}

func stringProperty(value any) string {
	text, _ := value.(string)
	return text
}

func recordArray(value any) []any {
	items, _ := value.([]any)
	return items
}

func normalizeExtraArchives(current any, patch []any) []index.ExtraArchive {
	previous := map[string]map[string]any{}
	for _, raw := range recordArray(current) {
		row, _ := raw.(map[string]any)
		previous[stringProperty(row["archiveId"])] = row
	}
	result := make([]index.ExtraArchive, 0, len(patch))
	for _, raw := range patch {
		row, _ := raw.(map[string]any)
		cloned, _ := cloneValue(row).(map[string]any)
		old := previous[stringProperty(cloned["archiveId"])]
		server := map[string]any{}
		for _, name := range []string{"state", "reason", "replicaLagSec", "depthDays", "readOnly"} {
			if value, ok := old[name]; ok {
				server[name] = cloneValue(value)
			}
		}
		if mode, exists := cloned["recordMode"].(string); exists && mode != "replica" {
			delete(server, "replicaLagSec")
		}
		result = append(result, compactRecordArchive(cloned, server))
	}
	return result
}

func compactRecordArchive(values, server map[string]any) index.ExtraArchive {
	result := index.ExtraArchive{
		ArchiveID: stringProperty(values["archiveId"]), RecordMode: stringProperty(values["recordMode"]),
		Stream: stringProperty(values["stream"]), RetentionDays: values["retentionDays"],
		PreRecordSec: values["preRecordSec"], Decimation: stringProperty(values["decimation"]),
	}
	if source, ok := values["replicaFrom"]; ok {
		result.ReplicaFrom = source
	}
	if len(server) > 0 {
		result.Server = server
	}
	return result
}
