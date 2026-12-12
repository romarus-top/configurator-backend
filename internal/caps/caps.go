// Пакет caps хранит таблицу операций контракта и сопоставляет с ней запросы.
package caps

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Declared — операции, которые бакенд объявляет в capabilities.operations:
// чтение дерева и видов, запись объектов, операции принятых прототипов, модель прав 3.2 и правила 3.3.
var Declared = []string{
	"getMe", "getReference", "stream", "putStreamWatch",
	"getTreeChildren", "getTreePaths", "listUnits", "getUnit",
	"listKinds", "getKind", "getUnitSchema",
	"patchUnit",
	"listOperations", "createOperation", "getOperation", "cancelOperation",
	"retryFailedOperation", "revertOperation", "redoOperation",
	"createUnits", "deleteUnit", "deleteObjects", "getCreatable", "validateUnits",
	"moveUnit", "runUnitAction", "runKindAction",
	"getUnitTimeline", "getUnitRecordingDays", "listUnitBookmarks", "createUnitBookmark", "fetchUnitArchive",
	"putUnitPtz", "deleteUnitPtz", "putUnitPreset", "deleteUnitPreset", "listUnitPosRaw",
	"listLicenses",
	"getExportGrant", "getExportReference", "checkExport", "listExports", "createExport",
	"getExport", "deleteExport", "cancelExport", "retryExport", "getExportFileLink",
	"getDiscovery", "startDiscovery", "stopDiscovery",
	"getAccess", "listAccessUsers", "listAccessHistory", "listAccessCellHistory", "listRoleObjects", "applyAccess",
	"getAccessPolicy", "patchAccessPolicy", "unlockAccessUser",
	"listRules", "getRule", "listRuleVersions", "createRule", "putRule", "updateRules", "reorderRules", "runRule",
	"listSchedules", "createSchedule", "getSchedule", "putSchedule", "deleteSchedule",
	"getModes", "putModes", "getModeCurrent", "setModeCurrent",
	"listJournal", "listJournalKinds", "exportJournal",
}

// Features — необязательные возможности выгрузки из среза 2.1 (В-95…В-96).
var Features = []string{"exportVideo", "exportFrame", "exportLiveFrame", "exportMultiCamera", "exportSingleFile", "exportPassword"}

// Operation — одна операция контракта.
type Operation struct {
	ID          string
	Method      string
	Template    string
	TestSupport bool
}

type entry struct {
	op     Operation
	segs   []string
	params int
}

// Table — таблица операций.
type Table struct {
	entries []entry
}

var methods = []string{"get", "post", "put", "patch", "delete", "head", "options"}

// Load разбирает paths из OpenAPI. Служебные операции — с тегом test-support.
func Load(spec []byte) (*Table, error) {
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(spec, &doc); err != nil {
		return nil, fmt.Errorf("разбор контракта: %w", err)
	}
	t := &Table{}
	for tmpl, item := range doc.Paths {
		for _, m := range methods {
			raw, ok := item[m]
			if !ok {
				continue
			}
			var o struct {
				OperationID string   `json:"operationId"`
				Tags        []string `json:"tags"`
			}
			if err := json.Unmarshal(raw, &o); err != nil {
				return nil, fmt.Errorf("%s %s: %w", m, tmpl, err)
			}
			if o.OperationID == "" {
				return nil, fmt.Errorf("%s %s: нет operationId", m, tmpl)
			}
			e := entry{op: Operation{ID: o.OperationID, Method: strings.ToUpper(m), Template: tmpl}}
			for _, tag := range o.Tags {
				if tag == "test-support" {
					e.op.TestSupport = true
				}
			}
			e.segs = strings.Split(strings.TrimPrefix(tmpl, "/"), "/")
			for _, s := range e.segs {
				if isParam(s) {
					e.params++
				}
			}
			t.entries = append(t.entries, e)
		}
	}
	sort.Slice(t.entries, func(i, j int) bool {
		a, b := t.entries[i], t.entries[j]
		if a.op.Template != b.op.Template {
			return a.op.Template < b.op.Template
		}
		return a.op.Method < b.op.Method
	})
	return t, nil
}

func isParam(s string) bool {
	return len(s) > 2 && s[0] == '{' && s[len(s)-1] == '}'
}

// All возвращает все операции в стабильном порядке.
func (t *Table) All() []Operation {
	out := make([]Operation, len(t.entries))
	for i, e := range t.entries {
		out[i] = e.op
	}
	return out
}

// Match ищет операцию по методу и пути (экранированному, без query).
// Параметр — один непустой сегмент; при нескольких совпадениях выигрывает
// шаблон с меньшим числом параметров (../consolem/api/server.js:6791).
func (t *Table) Match(method, path string) (Operation, map[string]string, bool) {
	if t == nil || !strings.HasPrefix(path, "/") {
		return Operation{}, nil, false
	}
	segs := strings.Split(path[1:], "/")
	var best *entry
	var bestParams map[string]string
	for i := range t.entries {
		e := &t.entries[i]
		if e.op.Method != method || len(e.segs) != len(segs) {
			continue
		}
		if best != nil && e.params >= best.params {
			continue
		}
		params, ok := matchSegs(e.segs, segs)
		if !ok {
			continue
		}
		best, bestParams = e, params
	}
	if best == nil {
		return Operation{}, nil, false
	}
	return best.op, bestParams, true
}

func matchSegs(tmpl, segs []string) (map[string]string, bool) {
	params := map[string]string{}
	for i, ts := range tmpl {
		if isParam(ts) {
			if segs[i] == "" {
				return nil, false
			}
			params[ts[1:len(ts)-1]] = segs[i]
		} else if ts != segs[i] {
			return nil, false
		}
	}
	return params, true
}
