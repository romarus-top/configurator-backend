package httpapi

import (
	"strconv"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/kinds"
)

func renderUnit(entry index.Entry) map[string]any {
	properties := make(map[string]any)
	for name, value := range entry.Properties {
		if kinds.Allowed(entry.Kind, name) {
			properties[name] = value
		}
	}
	var additional []string
	switch entry.Kind {
	case "archive.local":
		additional = []string{"encrypted"}
	case "volume":
		additional = []string{"disk", "mode", "dir", "file", "state", "sizeBytes", "volume_id"}
	}
	for _, name := range additional {
		if value, ok := entry.Properties[name]; ok {
			properties[name] = value
		}
	}
	if len(index.ExtraArchivesOf(entry)) > 0 && kinds.Allowed(entry.Kind, "extraArchives") {
		properties["extraArchives"] = index.ExtraArchivesProperty(index.ExtraArchivesOf(entry))
	}
	out := map[string]any{
		"uid": entry.UID, "kind": entry.Kind, "name": entry.Name,
		"parentId": nullableID(entry.ParentID), "domainId": nullableID(entry.DomainID),
		"version": entry.Version, "properties": properties,
		"writable": kinds.Writable(entry.Kind),
	}
	if len(entry.Folders) > 0 {
		out["folders"] = append([]string(nil), entry.Folders...)
	}
	if len(entry.Secrets) > 0 {
		secrets := make(map[string]bool, len(entry.Secrets))
		for name, present := range entry.Secrets {
			secrets[name] = present
		}
		out["secrets"] = secrets
	}
	if entry.Kind == "server" {
		// WebUI при запуске читает r.disks.map у каждого сервера и без массива падает
		// (../consolem/index.html:5269; docs/dev-notes/контракт-0.1-дерево.md:189, Р-5).
		// Диски — корни узла NGP (находка Т1-2); корни не прочитаны — пустой массив.
		// Признака системного диска NGP не отдаёт; системным считается корень «/» — его NGP
		// показывает среди корней узла (stand_t1i_volumes.out.txt:17). Предложено; системный
		// диск Windows не распознаётся. Размер каталога NGP отдаёт нулём (там же, :60).
		disks := []any{}
		freeBytes, _ := entry.Properties[serverDiskFreeProperty].(map[string]uint64)
		sizeBytes, _ := entry.Properties[serverDiskSizeProperty].(map[string]uint64)
		for _, disk := range index.DisksOf(entry) {
			size := disk.SizeBytes
			if total, ok := sizeBytes[disk.Path]; ok {
				size = total
			}
			rendered := map[string]any{"disk": disk.Path, "sizeBytes": size, "system": disk.Path == "/"}
			if free, ok := freeBytes[disk.Path]; ok {
				rendered["freeBytes"] = free
			}
			disks = append(disks, rendered)
		}
		out["status"] = map[string]any{"observed": map[string]any{"disks": disks}}
	}
	if entry.Kind == "stream" {
		if res, _ := properties["res"].(string); res != "" {
			parts := strings.Split(res, "x")
			if len(parts) == 2 {
				if _, ok := properties["width"]; !ok {
					properties["width"], _ = strconv.Atoi(parts[0])
				}
				if _, ok := properties["height"]; !ok {
					properties["height"], _ = strconv.Atoi(parts[1])
				}
			}
		}
	}
	if entry.Kind == "volume" {
		usedPercent := any(float64(0))
		if value, ok := entry.Properties["usedPercent"]; ok {
			usedPercent = value
		}
		observed := map[string]any{"usedPercent": usedPercent}
		if entry.Properties[keyRequiredProperty] == true {
			observed["keyRequired"] = true
		}
		out["status"] = map[string]any{"observed": observed}
	}
	if entry.Kind == "camera" {
		observed := map[string]any{}
		for _, name := range []string{"recordState", "recordReason", depthDaysProperty} {
			if value, ok := entry.Properties[name]; ok {
				observed[name] = value
			}
		}
		if len(observed) > 0 {
			out["status"] = map[string]any{"observed": observed}
		}
	}
	if entry.Kind == "storage" {
		replication, _ := entry.Properties["replication"].(map[string]any)
		state := "off"
		if replication["mode"] == "all" {
			state = "ok"
		}
		// Историю пропусков бакенд не ведёт, поэтому gaps не отдаёт: пустой список по контракту 0.82.0
		// означал бы «пропусков за 7 дней нет».
		observed := map[string]any{"replicationStatus": map[string]any{"state": state}}
		out["status"] = map[string]any{"observed": observed}
	}
	addStatusLink(out, entry)
	return out
}

func renderUnitWithSummary(entry index.Entry, idx *index.Index, now time.Time, stand standRequest) map[string]any {
	out := renderUnit(entry)
	if idx.ReadOnly(entry.UID) {
		// Форма NGP «неизменяемый» (Н-77): объект виден, но правка запрещена — консоль
		// показывает поля только для чтения (план ФВ-1, раздел 3.2, решение 2; В-45а).
		out["writable"] = []string{}
	}
	out["hasChildren"] = unitHasChildren(idx, entry)
	if entry.Kind != "domain" || stand.summaryOff {
		return out
	}
	summary := idx.DomainSummary(entry.UID, now)
	body := map[string]any{
		"total": summary.Total, "offline": summary.Offline, "silent": summary.Silent,
		"at": summary.At.UTC().Format(time.RFC3339Nano),
	}
	if stand.unread > 0 {
		body["unread"] = stand.unread
	}
	out["status"] = map[string]any{"observed": map[string]any{"stateSummary": body}}
	return out
}

// unitHasChildren — Unit.hasChildren: видимый ребёнок хоть в одной объявленной раскладке
// (../consolem/api/BACKEND.md:395, :429-432 на 564ba43). Область (домен) — всегда true
// (../consolem/api/server.js:2972-2976, isArea). Правило распределённого сервера из
// treeEntryHasChildren относится к TreeNode и сюда не переносится (docs/dev-notes/контракт-1.3а.md, раздел 4).
// Хука камеры-кластера нет: строка api-pages.js:199 остаётся в known_fail (план 1.3а, Р-1).
func unitHasChildren(idx *index.Index, entry index.Entry) bool {
	if entry.Kind == "domain" {
		return true
	}
	if idx == nil {
		return false
	}
	for _, layout := range kinds.Default().Layouts() {
		if idx.HasVisibleChild(layout, entry.UID) {
			return true
		}
	}
	return false
}

func renderBrief(entry index.Entry) map[string]any {
	out := map[string]any{
		"uid": entry.UID, "kind": entry.Kind, "name": entry.Name,
		"parentId": nullableID(entry.ParentID), "domainId": nullableID(entry.DomainID),
		"version": entry.Version,
	}
	brief := make(map[string]any)
	// Как briefNames эталона (../consolem/api/server.js:2857): свойства поиска вида, если они есть у объекта.
	for _, name := range kinds.Searchable(entry.Kind) {
		if value, ok := entry.Properties[name]; ok && kinds.Allowed(entry.Kind, name) {
			brief[name] = value
		}
	}
	if kinds.Allowed(entry.Kind, "enabled") {
		enabled := true
		if value, ok := entry.Properties["enabled"].(bool); ok {
			enabled = value
		}
		brief["enabled"] = enabled
	}
	if kinds.Allowed(entry.Kind, "serverId") {
		if value, ok := entry.Properties["serverId"].(string); ok {
			brief["serverId"] = value
		}
	}
	if len(brief) > 0 {
		out["brief"] = brief
	}
	addStatusLink(out, entry)
	return out
}

func addStatusLink(out map[string]any, entry index.Entry) {
	if entry.Kind != "camera" && entry.Kind != "server" {
		return
	}
	status, _ := out["status"].(map[string]any)
	if status == nil {
		status = make(map[string]any)
	}
	status["link"] = entry.Status.Link
	if status["link"] == "" {
		status["link"] = "unknown"
	}
	out["status"] = status
}

// groupKinds — коды групп раскладок (TreeLayout.groups в internal/kinds/data/kinds.json): за узлом группы
// объекта нет, поэтому у него group: true и нет unit и implements (контракт 0.26.0, TreeNode.group).
var groupKinds = map[string]bool{"unalloc": true}

func renderNode(entry index.Entry, parentID string, hasChildren bool) map[string]any {
	if groupKinds[entry.Kind] {
		return map[string]any{
			"id": entry.UID, "kind": entry.Kind, "name": entry.Name,
			"parentId": nullableID(parentID), "hasChildren": hasChildren, "group": true,
		}
	}
	return map[string]any{
		"id": entry.UID, "kind": entry.Kind, "name": entry.Name,
		"parentId": nullableID(parentID), "hasChildren": hasChildren,
		"implements": kinds.Implements(entry.Kind), "unit": renderBrief(entry),
	}
}

func renderStep(entry index.Entry) map[string]any {
	return map[string]any{"id": entry.UID, "kind": entry.Kind, "name": entry.Name}
}

func nullableID(id string) any {
	if id == "" {
		return nil
	}
	return id
}
