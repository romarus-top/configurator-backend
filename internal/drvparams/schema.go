package drvparams

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
)

// Schema — схема объекта камеры (GET /units/{uid}/schema): схема вида с решёнными условиями по
// свойствам объекта и поля параметров драйвера. Условия if/then/else и части allOf сливаются со
// схемой, в ответе их нет (../consolem/api/openapi.json:8168-8190; ../consolem/api/BACKEND.md:214).
// kind — описание вида из kinds.Catalog.Kind.
func Schema(kind []byte, values map[string]any, fields []Field) ([]byte, error) {
	var document struct {
		Schema map[string]any `json:"schema"`
	}
	if err := json.Unmarshal(kind, &document); err != nil {
		return nil, fmt.Errorf("разобрать описание вида: %w", err)
	}
	schema := Solve(document.Schema, values)
	properties, _ := schema["properties"].(map[string]any)
	properties = maps.Clone(properties)
	if properties == nil {
		properties = map[string]any{}
	}
	for _, field := range fields {
		if field.Schema != nil {
			properties[field.Name] = field.Schema
		}
	}
	schema["properties"] = properties
	return json.Marshal(schema)
}

// Solve сливает части allOf и ветку if/then/else, которую выбирают значения объекта, со схемой —
// так же, как это делает консоль (../consolem/webui/src/form/schema.ts:167-188): поле ветки
// дополняет поле схемы, required объединяются.
func Solve(schema map[string]any, values map[string]any) map[string]any {
	own := maps.Clone(schema)
	allOf, _ := own["allOf"].([]any)
	when, _ := own["if"].(map[string]any)
	then, _ := own["then"].(map[string]any)
	otherwise, _ := own["else"].(map[string]any)
	for _, key := range []string{"allOf", "if", "then", "else"} {
		delete(own, key)
	}
	parts := make([]map[string]any, 0, len(allOf)+1)
	for _, part := range allOf {
		if part, ok := part.(map[string]any); ok {
			parts = append(parts, part)
		}
	}
	if when != nil {
		if holds(when, values) {
			if then != nil {
				parts = append(parts, then)
			}
		} else if otherwise != nil {
			parts = append(parts, otherwise)
		}
	}
	for _, part := range parts {
		own = merge(own, Solve(part, values))
	}
	return own
}

func merge(a, b map[string]any) map[string]any {
	properties := map[string]any{}
	if p, ok := a["properties"].(map[string]any); ok {
		maps.Copy(properties, p)
	}
	if p, ok := b["properties"].(map[string]any); ok {
		for name, field := range p {
			before, _ := properties[name].(map[string]any)
			after, _ := field.(map[string]any)
			joined := maps.Clone(before)
			if joined == nil {
				joined = map[string]any{}
			}
			maps.Copy(joined, after)
			properties[name] = joined
		}
	}
	var required []any
	for _, side := range []map[string]any{a, b} {
		list, _ := side["required"].([]any)
		for _, name := range list {
			if !slices.Contains(required, name) {
				required = append(required, name)
			}
		}
	}
	out := maps.Clone(a)
	maps.Copy(out, b)
	out["properties"] = properties
	if len(required) > 0 {
		out["required"] = required
	} else {
		delete(out, "required")
	}
	return out
}

func holds(when map[string]any, values map[string]any) bool {
	set := func(name string) bool { v, ok := values[name]; return ok && v != nil }
	required, _ := when["required"].([]any)
	for _, name := range required {
		if name, ok := name.(string); !ok || !set(name) {
			return false
		}
	}
	properties, _ := when["properties"].(map[string]any)
	for name, field := range properties {
		if !set(name) {
			continue
		}
		p, _ := field.(map[string]any)
		value := values[name]
		if constant, ok := p["const"]; ok && !same(constant, value) {
			return false
		}
		if enum, ok := p["enum"].([]any); ok && !slices.ContainsFunc(enum, func(x any) bool { return same(x, value) }) {
			return false
		}
	}
	return true
}

// same сравнивает значение схемы со значением объекта; числа — по величине (индекс хранит int32 и float64).
func same(a, b any) bool {
	if x, ok := toFloat(a); ok {
		y, ok := toFloat(b)
		return ok && x == y
	}
	return reflect.DeepEqual(a, b)
}

func toFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int32:
		return float64(v), true
	case int64:
		return float64(v), true
	case uint64:
		return float64(v), true
	}
	return 0, false
}
