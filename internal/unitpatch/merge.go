package unitpatch

import (
	"reflect"
	"slices"

	"configurator-backend/internal/index"
)

// Merge возвращает глубокую копию entry с применённой правкой.
func Merge(entry index.Entry, p Patch) (index.Entry, bool) {
	before := cloneEntry(entry)
	result := cloneEntry(entry)
	if p.Name != nil {
		result.Name = *p.Name
	}
	if p.Folders != nil {
		result.Folders = uniqueFolders(*p.Folders)
	}
	for name, value := range p.Properties {
		if value == nil {
			delete(result.Properties, name)
			continue
		}
		if result.Properties == nil {
			result.Properties = make(map[string]any)
		}
		if name == "extraArchives" {
			delete(result.Properties, name)
			if rows, ok := value.([]any); ok {
				result.Properties[name] = normalizeExtraArchives(index.ExtraArchivesProperty(index.ExtraArchivesOf(before)), rows)
			}
			continue
		}
		if patchObject, ok := value.(map[string]any); ok {
			current, _ := result.Properties[name].(map[string]any)
			result.Properties[name] = mergeObject(current, patchObject)
			continue
		}
		result.Properties[name] = cloneValue(value)
	}
	if mode, ok := p.Properties["recordMode"].(string); ok && mode != "replica" {
		delete(result.Properties, "replicaFrom")
	}
	if p.PasswordSet {
		if p.Password == nil {
			delete(result.Secrets, "password")
		} else {
			if result.Secrets == nil {
				result.Secrets = make(map[string]bool)
			}
			result.Secrets["password"] = true
		}
	}
	changed := p.PasswordSet || result.Name != before.Name ||
		!reflect.DeepEqual(result.Folders, before.Folders) ||
		!reflect.DeepEqual(result.Properties, before.Properties)
	return result, changed
}

func uniqueFolders(folders []string) []string {
	if len(folders) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(folders))
	result := make([]string, 0, len(folders))
	for _, folder := range folders {
		if seen[folder] {
			continue
		}
		seen[folder] = true
		result = append(result, folder)
	}
	return result
}

func mergeObject(current, patch map[string]any) map[string]any {
	result := make(map[string]any, len(current)+len(patch))
	for name, value := range current {
		result[name] = cloneValue(value)
	}
	for name, value := range patch {
		if value == nil {
			delete(result, name)
			continue
		}
		if patchObject, ok := value.(map[string]any); ok {
			currentObject, _ := result[name].(map[string]any)
			result[name] = mergeObject(currentObject, patchObject)
			continue
		}
		result[name] = cloneValue(value)
	}
	return result
}

func cloneEntry(entry index.Entry) index.Entry {
	entry.Folders = slices.Clone(entry.Folders)
	entry.Archives = slices.Clone(entry.Archives)
	if entry.Properties != nil {
		entry.Properties = cloneValue(entry.Properties).(map[string]any)
	}
	if entry.Secrets != nil {
		secrets := make(map[string]bool, len(entry.Secrets))
		for name, value := range entry.Secrets {
			secrets[name] = value
		}
		entry.Secrets = secrets
	}
	return entry
}

func cloneValue(value any) any {
	switch value := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(value))
		for name, item := range value {
			result[name] = cloneValue(item)
		}
		return result
	case []any:
		result := make([]any, len(value))
		for i, item := range value {
			result[i] = cloneValue(item)
		}
		return result
	default:
		return value
	}
}
