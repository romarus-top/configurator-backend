package unitcreate

import (
	"encoding/json"
	"math"
	"reflect"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"
)

type schemaNode struct {
	Type                 typeList               `json:"type"`
	Enum                 []any                  `json:"enum"`
	Minimum              *float64               `json:"minimum"`
	Maximum              *float64               `json:"maximum"`
	MinLength            *int                   `json:"minLength"`
	MaxLength            *int                   `json:"maxLength"`
	MinItems             *int                   `json:"minItems"`
	Pattern              string                 `json:"pattern"`
	Format               string                 `json:"format"`
	Required             []string               `json:"required"`
	AdditionalProperties *bool                  `json:"additionalProperties"`
	Properties           map[string]*schemaNode `json:"properties"`
	Items                *schemaNode            `json:"items"`
	XRef                 *schemaRef             `json:"x-ref"`
}

type schemaRef struct {
	Kinds      []string `json:"kinds"`
	Implements []string `json:"implements"`
}

type typeList []string

func (t *typeList) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*t = typeList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*t = many
	return nil
}

func (c *checker) validateValue(value any, node *schemaNode, field string, merge bool) *Failure {
	if value == nil && merge {
		return nil
	}
	if len(node.Type) > 0 && !matchesType(value, node.Type) {
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "type"})
	}
	if node.Enum != nil && !enumContains(node.Enum, value) {
		return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "enum"})
	}
	if number, ok := numericValue(value); ok {
		if node.Minimum != nil && number < *node.Minimum {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "minimum"})
		}
		if node.Maximum != nil && number > *node.Maximum {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "maximum"})
		}
	}
	if text, ok := value.(string); ok {
		length := utf8.RuneCountInString(text)
		if node.MinLength != nil && length < *node.MinLength {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "minLength"})
		}
		if node.MaxLength != nil && length > *node.MaxLength {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "maxLength"})
		}
		if node.Pattern != "" {
			matched, err := regexp.MatchString(node.Pattern, text)
			if err != nil || !matched {
				return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "pattern"})
			}
		}
		if node.Format != "" && !matchesFormat(text, node.Format) {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "format"})
		}
		if node.XRef != nil && !c.refExists(text, *node.XRef) {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "x-ref"})
		}
	}
	if items, ok := value.([]any); ok {
		if node.MinItems != nil && len(items) < *node.MinItems {
			return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "minItems"})
		}
		if node.Items != nil {
			for i, item := range items {
				if failed := c.validateValue(item, node.Items, field+"/"+strconv.Itoa(i), false); failed != nil {
					return failed
				}
			}
		}
	}
	if object, ok := value.(map[string]any); ok {
		if !merge {
			for _, name := range node.Required {
				if _, exists := object[name]; !exists {
					return failure("VALIDATION_FAILED", field, map[string]any{"keyword": "required"})
				}
			}
		}
		for _, name := range sortedKeys(object) {
			child, exists := node.Properties[name]
			if !exists {
				if node.AdditionalProperties != nil && !*node.AdditionalProperties {
					return failure("VALIDATION_FAILED", field+"/"+escape(name), map[string]any{"keyword": "additionalProperties"})
				}
				continue
			}
			if failed := c.validateValue(object[name], child, field+"/"+escape(name), true); failed != nil {
				return failed
			}
		}
	}
	return nil
}

func (c *checker) refExists(uid string, ref schemaRef) bool {
	entry, err := c.idx.Get(uid)
	if err != nil {
		return false
	}
	if len(ref.Kinds) > 0 && !containsString(ref.Kinds, entry.Kind) {
		return false
	}
	if len(ref.Implements) > 0 {
		doc, ok := c.kind(entry.Kind)
		if !ok {
			return false
		}
		matched := false
		for _, profile := range ref.Implements {
			if containsString(doc.Implements, profile) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func matchesType(value any, allowed []string) bool {
	for _, kind := range allowed {
		switch kind {
		case "null":
			if value == nil {
				return true
			}
		case "object":
			if _, ok := value.(map[string]any); ok {
				return true
			}
		case "array":
			if _, ok := value.([]any); ok {
				return true
			}
		case "string":
			if _, ok := value.(string); ok {
				return true
			}
		case "boolean":
			if _, ok := value.(bool); ok {
				return true
			}
		case "number":
			if _, ok := numericValue(value); ok {
				return true
			}
		case "integer":
			if number, ok := numericValue(value); ok && !math.IsInf(number, 0) && !math.IsNaN(number) && math.Trunc(number) == number {
				return true
			}
		}
	}
	return false
}

func numericValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int8:
		return float64(number), true
	case int16:
		return float64(number), true
	case int32:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint:
		return float64(number), true
	case uint8:
		return float64(number), true
	case uint16:
		return float64(number), true
	case uint32:
		return float64(number), true
	case uint64:
		return float64(number), true
	default:
		return 0, false
	}
}

func enumContains(values []any, value any) bool {
	for _, candidate := range values {
		if reflect.DeepEqual(candidate, value) {
			return true
		}
		if a, ok := numericValue(candidate); ok {
			if b, ok := numericValue(value); ok && a == b {
				return true
			}
		}
	}
	return false
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)

func matchesFormat(value, format string) bool {
	switch format {
	case "uuid":
		return uuidPattern.MatchString(value)
	case "date-time":
		_, err := time.Parse(time.RFC3339Nano, value)
		return err == nil
	default:
		return true
	}
}

func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
