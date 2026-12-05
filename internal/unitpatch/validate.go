// Пакет unitpatch проверяет UnitPatch по схеме вида и применяет JSON Merge Patch к записи индекса.
package unitpatch

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"configurator-backend/internal/problem"
)

// Ref описывает допустимый объект ссылки из x-ref.
type Ref struct {
	Kinds      []string `json:"kinds"`
	Implements []string `json:"implements"`
}

// RefLookup проверяет существование объекта нужного вида.
type RefLookup interface {
	Exists(uid string, ref Ref) bool
}

// Patch — разобранная правка. PasswordSet отличает отсутствие пароля в правке от null.
type Patch struct {
	Name        *string
	Folders     *[]string
	Properties  map[string]any
	Password    *string
	PasswordSet bool
}

type schema struct {
	Type                 typeList           `json:"type"`
	Enum                 []any              `json:"enum"`
	Minimum              *float64           `json:"minimum"`
	Maximum              *float64           `json:"maximum"`
	MinLength            *int               `json:"minLength"`
	MaxLength            *int               `json:"maxLength"`
	MinItems             *int               `json:"minItems"`
	MaxItems             *int               `json:"maxItems"`
	Pattern              string             `json:"pattern"`
	Format               string             `json:"format"`
	Required             []string           `json:"required"`
	ReadOnly             bool               `json:"readOnly"`
	XImmutable           bool               `json:"x-immutable"`
	AdditionalProperties *bool              `json:"additionalProperties"`
	Properties           map[string]*schema `json:"properties"`
	Items                *schema            `json:"items"`
	XRef                 *Ref               `json:"x-ref"`
}

var propertyFeatures = map[string]string{
	"server.role":             "serverRoles",
	"server.netmask":          "serverNetwork",
	"server.gateway":          "serverNetwork",
	"server.dns":              "serverNetwork",
	"archive.local.encrypted": "archiveEncryption",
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

// Validate разбирает и проверяет тело UnitPatch. kind — JSON вида из kinds.Catalog.Kind.
func Validate(kind []byte, writable, features []string, current map[string]any, patch []byte, lookup RefLookup) (Patch, *problem.Problem) {
	var document struct {
		Kind       string  `json:"kind"`
		Schema     schema  `json:"schema"`
		NameSchema *schema `json:"nameSchema"`
	}
	if err := json.Unmarshal(kind, &document); err != nil {
		return Patch{}, validationProblem("", "type")
	}

	decoder := json.NewDecoder(bytes.NewReader(patch))
	var body any
	if err := decoder.Decode(&body); err != nil {
		return Patch{}, validationProblem("", "type")
	}
	if err := ensureJSONEnd(decoder); err != nil {
		return Patch{}, validationProblem("", "type")
	}
	object, ok := body.(map[string]any)
	if !ok {
		return Patch{}, validationProblem("", "type")
	}

	allowed := make(map[string]bool, len(writable))
	for _, name := range writable {
		allowed[name] = true
	}
	var result Patch
	if value, exists := object["name"]; exists {
		name, ok := value.(string)
		if !ok {
			return Patch{}, validationProblem("/name", "type")
		}
		if strings.TrimSpace(name) == "" {
			return Patch{}, newProblem(problem.CodeNameRequired, "/name", nil)
		}
		if !allowed["name"] {
			return Patch{}, newProblem(problem.CodeNotSupported, "/name", nil)
		}
		// Имя домена NGP не проверяет и хранит как есть (план 3.1, раздел 3.4): бакенд обрезает
		// пробелы по краям и проверяет nameSchema вида по обрезанному имени.
		if document.Kind == "domain" {
			name = strings.TrimSpace(name)
		}
		if document.NameSchema != nil {
			if pr := checkValue(strings.TrimSpace(name), document.NameSchema, "/name", lookup, false, nil); pr != nil {
				return Patch{}, pr
			}
		}
		result.Name = &name
	}
	if value, exists := object["folders"]; exists {
		foldersSchema := &schema{Type: typeList{"array"}, Items: &schema{Type: typeList{"string"}}}
		if problem := checkValue(value, foldersSchema, "/folders", lookup, false, nil); problem != nil {
			return Patch{}, problem
		}
		if !allowed["folders"] {
			return Patch{}, newProblem(problem.CodeNotSupported, "/folders", nil)
		}
		items := value.([]any)
		folders := make([]string, len(items))
		for i, item := range items {
			folders[i] = item.(string)
		}
		result.Folders = &folders
	}
	if value, exists := object["properties"]; exists {
		properties, ok := value.(map[string]any)
		if !ok {
			return Patch{}, validationProblem("/properties", "type")
		}
		result.Properties = make(map[string]any, len(properties))
		for _, name := range sortedKeys(properties) {
			value := properties[name]
			field := pointer("/properties", name)
			propertySchema, exists := document.Schema.Properties[name]
			if !exists && document.Schema.AdditionalProperties != nil && !*document.Schema.AdditionalProperties {
				return Patch{}, validationProblem(field, "additionalProperties")
			}
			if !exists {
				return Patch{}, validationProblem(field, "additionalProperties")
			}
			if feature, gated := propertyFeatures[document.Kind+"."+name]; gated && !slices.Contains(features, feature) {
				return Patch{}, newProblem(problem.CodeNotSupported, field, nil)
			}
			if propertySchema.ReadOnly {
				return Patch{}, validationProblem(field, "readOnly")
			}
			if propertySchema.XImmutable && !reflect.DeepEqual(value, current[name]) {
				return Patch{}, validationProblem(field, "x-immutable")
			}
			if problem := checkValue(value, propertySchema, field, lookup, true, current[name]); problem != nil {
				return Patch{}, problem
			}
			if !allowed[name] {
				return Patch{}, newProblem(problem.CodeNotSupported, field, nil)
			}
			if name == "password" {
				result.PasswordSet = true
				if value != nil {
					password := value.(string)
					result.Password = &password
				}
				continue
			}
			result.Properties[name] = value
		}
	}
	for _, name := range sortedKeys(object) {
		switch name {
		case "name", "folders", "properties":
			continue
		default:
			return Patch{}, validationProblem(pointer("", name), "additionalProperties")
		}
	}
	return result, nil
}

func ensureJSONEnd(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return io.ErrUnexpectedEOF
		}
		return err
	}
	return nil
}

func checkValue(value any, s *schema, field string, lookup RefLookup, mergeValue bool, current any) *problem.Problem {
	if value == nil && mergeValue {
		return nil
	}
	if len(s.Type) > 0 && !matchesType(value, s.Type) {
		return validationProblem(field, "type")
	}
	if s.Enum != nil {
		matched := false
		for _, candidate := range s.Enum {
			if reflect.DeepEqual(value, candidate) {
				matched = true
				break
			}
		}
		if !matched {
			return validationProblem(field, "enum")
		}
	}
	if number, ok := numericValue(value); ok {
		if s.Minimum != nil && number < *s.Minimum {
			return validationProblem(field, "minimum")
		}
		if s.Maximum != nil && number > *s.Maximum {
			return validationProblem(field, "maximum")
		}
	}
	if text, ok := value.(string); ok {
		length := utf8.RuneCountInString(text)
		if s.MinLength != nil && length < *s.MinLength {
			return validationProblem(field, "minLength")
		}
		if s.MaxLength != nil && length > *s.MaxLength {
			return validationProblem(field, "maxLength")
		}
		if s.Pattern != "" {
			matched, err := regexp.MatchString(s.Pattern, text)
			if err != nil || !matched {
				return validationProblem(field, "pattern")
			}
		}
		if s.Format != "" && !matchesFormat(text, s.Format) {
			return validationProblem(field, "format")
		}
		if s.XRef != nil && (lookup == nil || !lookup.Exists(text, *s.XRef)) {
			return validationProblem(field, "x-ref")
		}
	}
	if items, ok := value.([]any); ok {
		if s.MinItems != nil && len(items) < *s.MinItems {
			return validationProblem(field, "minItems")
		}
		if s.MaxItems != nil && len(items) > *s.MaxItems {
			return validationProblem(field, "maxItems")
		}
		if s.Items != nil {
			for i, item := range items {
				if problem := checkValue(item, s.Items, pointer(field, intString(i)), lookup, false, arrayItem(current, i)); problem != nil {
					return problem
				}
			}
		}
	}
	if object, ok := value.(map[string]any); ok {
		if !mergeValue {
			for _, name := range s.Required {
				if _, exists := object[name]; !exists {
					return validationProblem(field, "required")
				}
			}
		}
		for _, name := range sortedKeys(object) {
			propertySchema, exists := s.Properties[name]
			if !exists {
				if s.AdditionalProperties != nil && !*s.AdditionalProperties {
					return validationProblem(pointer(field, name), "additionalProperties")
				}
				continue
			}
			childField := pointer(field, name)
			currentChild := objectItem(current, name)
			if propertySchema.ReadOnly {
				return validationProblem(childField, "readOnly")
			}
			if propertySchema.XImmutable && !reflect.DeepEqual(object[name], currentChild) {
				return validationProblem(childField, "x-immutable")
			}
			if problem := checkValue(object[name], propertySchema, childField, lookup, true, currentChild); problem != nil {
				return problem
			}
		}
	}
	return nil
}

func objectItem(current any, name string) any {
	object, ok := current.(map[string]any)
	if !ok {
		return nil
	}
	return object[name]
}

func arrayItem(current any, index int) any {
	items, ok := current.([]any)
	if !ok || index >= len(items) {
		return nil
	}
	return items[index]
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
	number, ok := value.(float64)
	return number, ok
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

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func pointer(base, name string) string {
	name = strings.ReplaceAll(name, "~", "~0")
	name = strings.ReplaceAll(name, "/", "~1")
	return base + "/" + name
}

func intString(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	position := len(digits)
	for value > 0 {
		position--
		digits[position] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[position:])
}

func validationProblem(field, keyword string) *problem.Problem {
	return newProblem(problem.CodeValidationFailed, field, map[string]any{"keyword": keyword})
}

func newProblem(code, field string, params map[string]any) *problem.Problem {
	result := problem.New(http.StatusUnprocessableEntity, code, "поле запроса не прошло проверку")
	result.Field = field
	result.Params = params
	result.Errors = []problem.ProblemError{{Code: code, Field: field, Params: params}}
	return result
}
