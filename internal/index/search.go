package index

import (
	"fmt"
	"strings"

	"github.com/romarus-top/configurator-backend/internal/kinds"
)

func searchEntry(entry Entry, query string, fields []string) (string, bool) {
	if query == "" {
		return "", true
	}
	needle := normalizeSearch(query)
	selected := make(map[string]bool, len(fields))
	for _, field := range fields {
		selected[field] = true
	}
	for _, field := range searchFields(entry) {
		if len(selected) > 0 && !selected[field] {
			continue
		}
		value, ok := searchValue(entry, field)
		if !ok {
			continue
		}
		if field == "uid" {
			if needle == normalizeSearch(entry.UID) {
				return field, true
			}
			continue
		}
		if strings.Contains(normalizeSearchValue(value), needle) {
			return field, true
		}
	}
	return "", false
}

func searchFields(entry Entry) []string {
	fields := []string{"name"}
	if _, ok := entry.Properties["short"]; ok {
		fields = append(fields, "short")
	}
	fields = append(fields, kinds.Searchable(entry.Kind)...)
	fields = append(fields, "uid")
	return fields
}

func searchValue(entry Entry, field string) (any, bool) {
	switch field {
	case "name":
		return entry.Name, true
	case "uid":
		return entry.UID, true
	default:
		value, ok := entry.Properties[field]
		return value, ok
	}
}

func normalizeSearch(value string) string {
	return normalizeSearchValue(strings.TrimSpace(value))
}

func normalizeSearchValue(value any) string {
	var text string
	switch value := value.(type) {
	case []string:
		text = strings.Join(value, " ")
	case []any:
		parts := make([]string, len(value))
		for n, item := range value {
			parts[n] = fmt.Sprint(item)
		}
		text = strings.Join(parts, " ")
	default:
		text = fmt.Sprint(value)
	}
	text = strings.ToLower(text)
	return strings.ReplaceAll(text, "ё", "е")
}
