package drvparams

import (
	"math"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Change — значение параметра драйвера, приведённое к типу NGP, и объект, в который оно пишется.
type Change struct {
	Field    string
	UnitUID  string
	UnitType string
	ID       string
	Value    any
	// Before — значение до правки в виде Unit.properties (для истории правки).
	Before any
	// After — новое значение в виде Unit.properties.
	After any
}

// Check проверяет правку полей drv.* по схеме объекта камеры и приводит значения к типам NGP.
// NGP пределы и перечисления не проверяет и значение чужого типа молча пропускает
// (../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:1118-1196, :1212), поэтому проверка — здесь.
// Отказ — 422 VALIDATION_FAILED: field — /properties/<поле>, params.keyword (контракт, его читает консоль,
// ../consolem/webui/src/form/errorText.ts:12-14) и params.reason — слово проверки, params.limit — предел.
// Значение, равное текущему, в правку не входит.
func Check(fields []Field, props map[string]any) ([]Change, *problem.Problem) {
	byName := make(map[string]Field, len(fields))
	for _, field := range fields {
		if field.Schema != nil {
			byName[field.Name] = field
		}
	}
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	slices.Sort(names)
	var changes []Change
	for _, name := range names {
		pointer := "/properties/" + strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
		field, ok := byName[name]
		if !ok {
			return nil, invalid(pointer, "unknown", "additionalProperties", nil)
		}
		value := props[name]
		param := field.Param
		if param.ReadOnly {
			return nil, invalid(pointer, "readOnly", "readOnly", nil)
		}
		converted, pr := convert(pointer, param, value)
		if pr != nil {
			return nil, pr
		}
		if same(converted, param.Value) || (param.Multiple && reflect.DeepEqual(converted, param.Value)) {
			continue
		}
		changes = append(changes, Change{
			Field: name, UnitUID: field.UnitUID, UnitType: field.UnitType, ID: param.ID,
			Value: converted, Before: Values([]Field{field})[name], After: value,
		})
	}
	return changes, nil
}

// convert проверяет тип, перечисление и пределы и приводит значение JSON к типу NGP.
func convert(pointer string, param ngp.DriverParam, value any) (any, *problem.Problem) {
	if param.Multiple {
		items, ok := value.([]any)
		if !ok {
			return nil, invalid(pointer, "type", "type", nil)
		}
		list := make(ngp.StringList, 0, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok {
				return nil, invalid(pointer, "type", "type", nil)
			}
			if !inEnum(param, text) {
				return nil, invalid(pointer, "enum", "enum", nil)
			}
			list = append(list, text)
		}
		return list, nil
	}
	var converted any
	switch jsonType(param.Type) {
	case "integer":
		number, ok := value.(float64)
		if !ok || math.IsInf(number, 0) || math.IsNaN(number) || math.Trunc(number) != number {
			return nil, invalid(pointer, "type", "type", nil)
		}
		if param.Type == "int64" {
			converted = int64(number)
		} else {
			if number < math.MinInt32 || number > math.MaxInt32 {
				return nil, invalid(pointer, "type", "type", nil)
			}
			converted = int32(number)
		}
	case "number":
		number, ok := value.(float64)
		if !ok {
			return nil, invalid(pointer, "type", "type", nil)
		}
		converted = number
	case "boolean":
		flag, ok := value.(bool)
		if !ok {
			return nil, invalid(pointer, "type", "type", nil)
		}
		converted = flag
	case "string":
		text, ok := value.(string)
		if !ok {
			return nil, invalid(pointer, "type", "type", nil)
		}
		converted = text
	default:
		return nil, invalid(pointer, "type", "type", nil)
	}
	if !inEnum(param, value) {
		return nil, invalid(pointer, "enum", "enum", nil)
	}
	if number, ok := value.(float64); ok {
		if param.Min != nil && number < *param.Min {
			return nil, invalid(pointer, "minimum", "minimum", *param.Min)
		}
		if param.Max != nil && number > *param.Max {
			return nil, invalid(pointer, "maximum", "maximum", *param.Max)
		}
	}
	return converted, nil
}

func inEnum(param ngp.DriverParam, value any) bool {
	if len(param.Enum) == 0 {
		return true
	}
	return slices.ContainsFunc(param.Enum, func(item ngp.DriverEnumItem) bool { return same(item.Value, value) })
}

func invalid(field, reason, keyword string, limit any) *problem.Problem {
	params := map[string]any{"keyword": keyword, "reason": reason}
	if limit != nil {
		params["limit"] = limit
	}
	pr := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "поле запроса не прошло проверку")
	pr.Field = field
	pr.Params = params
	pr.Errors = []problem.ProblemError{{Code: problem.CodeValidationFailed, Field: field, Params: params}}
	return pr
}

// UnitChanges собирает правки по объектам NGP: один UnitChange на объект.
func UnitChanges(changes []Change) []ngp.UnitChange {
	var result []ngp.UnitChange
	index := map[string]int{}
	for _, change := range changes {
		i, ok := index[change.UnitUID]
		if !ok {
			i = len(result)
			index[change.UnitUID] = i
			result = append(result, ngp.UnitChange{UID: change.UnitUID, Type: change.UnitType, Props: map[string]any{}})
		}
		result[i].Props[change.ID] = change.Value
	}
	return result
}
