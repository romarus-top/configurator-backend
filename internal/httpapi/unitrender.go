package httpapi

import (
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/kinds"
)

func renderUnit(entry index.Entry) map[string]any {
	properties := make(map[string]any)
	for name, value := range entry.Properties {
		if kinds.Allowed(entry.Kind, name) {
			properties[name] = value
		}
	}
	out := map[string]any{
		"uid": entry.UID, "kind": entry.Kind, "name": entry.Name,
		"parentId": nullableID(entry.ParentID), "domainId": nullableID(entry.DomainID),
		"version": entry.Version, "properties": properties,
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
		// (../consolem/index.html:4321; docs/dev-notes/контракт-0.1-дерево.md:189, Р-5).
		// UNVERIFIED: источник дисков сервера в NGP не найден — вопрос 0.2; пока пустой массив.
		out["status"] = map[string]any{"observed": map[string]any{"disks": []any{}}}
	}
	return out
}

func renderBrief(entry index.Entry) map[string]any {
	out := map[string]any{
		"uid": entry.UID, "kind": entry.Kind, "name": entry.Name,
		"parentId": nullableID(entry.ParentID), "domainId": nullableID(entry.DomainID),
		"version": entry.Version,
	}
	brief := make(map[string]any)
	// Как briefNames эталона (../consolem/api/server.js:2625): свойства поиска вида, если они есть у объекта.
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
	return out
}

func renderNode(entry index.Entry, parentID string, hasChildren bool) map[string]any {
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
