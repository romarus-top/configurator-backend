// Пакет drvparams строит схему объекта камеры с параметрами драйвера NGP и проверяет их правку.
//
// Источник — только ListUnits с маской ngp.MaskDriverSchema на устройство и видеоканал камеры
// (docs/dev-notes/ngp-параметры-драйвера-камеры.md, разделы 1–4): описания драйверов .rep бэкенд не читает.
// Поле параметра в Unit.properties и в схеме — drv.<объект>.<id NGP>; префикс не даёт ему совпасть со
// свойством вида и однозначно называет объект NGP, в который пишется значение.
package drvparams

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"configurator-backend/internal/ngp"
)

// Prefix — начало имени поля параметра драйвера.
const Prefix = "drv."

// IsField сообщает, что имя свойства — поле параметра драйвера.
func IsField(name string) bool { return strings.HasPrefix(name, Prefix) }

// Field — параметр драйвера одного объекта NGP камеры.
type Field struct {
	// Name — имя поля: drv.<объект>.<id NGP>.
	Name string
	// UnitUID и UnitType — объект NGP, в который ChangeConfig пишет значение.
	UnitUID  string
	UnitType string
	Param    ngp.DriverParam
	// Schema — поле JSON Schema; nil — тип NGP не переводится в JSON Schema, поле не отдаётся.
	Schema map[string]any
}

// object — объект NGP камеры: часть имени поля, вкладка карточки и подпись группы по умолчанию.
type object struct {
	key   string
	tab   string
	label string
}

// objectOf называет объект NGP по типу и номеру в конце uid (решение владельца, пп. 3–5 задания).
func objectOf(unit ngp.Unit) (object, bool) {
	n, numbered := uidNumber(unit.UID)
	suffix := func(base string) string {
		if !numbered || n == 0 {
			return base
		}
		return base + strconv.Itoa(n)
	}
	switch unit.Type {
	case "DeviceIpint":
		return object{"dev", "gen", "Устройство"}, true
	case "VideoChannel":
		return object{"ch", "gen", "Видеоканал"}, true
	case "Streaming":
		if !numbered {
			return object{}, false
		}
		return object{"s" + strconv.Itoa(n), "vid", "Поток " + strconv.Itoa(n+1)}, true
	case "Telemetry":
		return object{suffix("ptz"), "ptz", "PTZ"}, true
	case "IO":
		return object{suffix("io"), "io", "Входы и выходы"}, true
	case "Ray":
		if !numbered {
			return object{}, false
		}
		return object{"ray" + strconv.Itoa(n), "io", "Датчик " + strconv.Itoa(n+1)}, true
	case "Relay":
		if !numbered {
			return object{}, false
		}
		return object{"relay" + strconv.Itoa(n), "io", "Реле " + strconv.Itoa(n+1)}, true
	case "Microphone":
		return object{suffix("mic"), "gen", "Микрофон"}, true
	case "Speaker":
		return object{suffix("spk"), "gen", "Динамик"}, true
	case "EmbeddedStorage":
		return object{suffix("es"), "rec", "Встроенное хранилище"}, true
	}
	return object{}, false
}

// uidNumber — номер в конце последней части uid: «…/Streaming.1» → 1.
func uidNumber(uid string) (int, bool) {
	last := uid[strings.LastIndex(uid, "/")+1:]
	dot := strings.LastIndex(last, ".")
	if dot < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(last[dot+1:])
	return n, err == nil && n >= 0
}

// Collect собирает параметры драйвера из объектов NGP камеры и их детей. Укороченные объекты
// (stripped) пропускаются: их свойства пришли в другом чтении. Повтор имени — первое вхождение.
func Collect(units []ngp.Unit) []Field {
	var fields []Field
	seen := map[string]bool{}
	var walk func(ngp.Unit)
	walk = func(unit ngp.Unit) {
		if obj, ok := objectOf(unit); ok && !unit.Stripped {
			for _, param := range unit.Driver {
				name := Prefix + obj.key + "." + param.ID
				if seen[name] {
					continue
				}
				seen[name] = true
				fields = append(fields, Field{
					Name: name, UnitUID: unit.UID, UnitType: unit.Type, Param: param,
					Schema: fieldSchema(param, obj),
				})
			}
		}
		for _, child := range unit.Children {
			walk(child)
		}
	}
	for _, unit := range units {
		walk(unit)
	}
	slices.SortStableFunc(fields, func(a, b Field) int { return strings.Compare(a.Name, b.Name) })
	return fields
}

// categoryPrefix — порядковый префикс категории NGP «&N. » (docs/dev-notes/ngp-параметры-драйвера-камеры.md, раздел 8).
var categoryPrefix = regexp.MustCompile(`^&\d+\.\s*`)

// jsonType переводит тип NGP в тип JSON Schema; "" — тип не переводится.
func jsonType(ngpType string) string {
	switch ngpType {
	case "int32", "int64":
		return "integer"
	case "double":
		return "number"
	case "bool":
		return "boolean"
	case "string", "EditableString", "DirectoryPathType", "FilePathType":
		return "string"
	}
	return ""
}

func text(value string) map[string]any { return map[string]any{"text": value} }

// fieldSchema — поле JSON Schema параметра (решение владельца, п. 6 задания).
func fieldSchema(param ngp.DriverParam, obj object) map[string]any {
	kind := jsonType(param.Type)
	if kind == "" {
		return nil
	}
	label := param.Name
	if label == "" {
		label = param.ID
	}
	group := strings.TrimSpace(categoryPrefix.ReplaceAllString(param.Category, ""))
	if group == "" {
		group = obj.label
	}
	field := map[string]any{
		"x-label":    text(label),
		"x-dev":      true,
		"x-ui-tab":   map[string]any{"key": "tab.camera." + obj.tab},
		"x-ui-group": text(group),
	}
	if param.Description != "" {
		field["description"] = param.Description
	}
	if param.ReadOnly {
		field["readOnly"] = true
	}
	if param.Internal {
		field["x-hidden"] = true
	}
	values := field
	if param.Multiple {
		// Множественный выбор строк — массив; ограничения описывают его элемент.
		values = map[string]any{"type": "string"}
		field["type"] = "array"
		field["items"] = values
	} else {
		field["type"] = kind
	}
	if param.Min != nil {
		values["minimum"] = *param.Min
	}
	if param.Max != nil {
		values["maximum"] = *param.Max
	}
	if len(param.Enum) > 0 {
		enum := make([]any, 0, len(param.Enum))
		labels := make(map[string]any, len(param.Enum))
		for _, item := range param.Enum {
			enum = append(enum, item.Value)
			if item.Name != "" {
				labels[enumKey(item.Value)] = text(item.Name)
			}
		}
		values["enum"] = enum
		if len(labels) > 0 {
			values["x-enum-labels"] = labels
		}
	}
	if param.Default != nil && !param.Multiple {
		field["default"] = param.Default
	}
	return field
}

// enumKey — ключ x-enum-labels: значение перечисления строкой, как в kinds.json.
func enumKey(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	}
	return fmt.Sprint(value)
}

// Values — текущие значения полей для Unit.properties. Поле без перевода в JSON Schema не отдаётся.
func Values(fields []Field) map[string]any {
	values := make(map[string]any, len(fields))
	for _, field := range fields {
		if field.Schema == nil || field.Param.Value == nil {
			continue
		}
		if list, ok := field.Param.Value.(ngp.StringList); ok {
			values[field.Name] = []string(list)
			continue
		}
		values[field.Name] = field.Param.Value
	}
	return values
}

// Writable — поля, которые правит PATCH: с переводом в JSON Schema и без readOnly.
func Writable(fields []Field) []string {
	var names []string
	for _, field := range fields {
		if field.Schema != nil && !field.Param.ReadOnly {
			names = append(names, field.Name)
		}
	}
	return names
}
