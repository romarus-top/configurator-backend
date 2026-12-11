package ngp

import configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"

// MaskDriverSchema — ListUnits со свойствами, их ограничениями и детьми (VM_WITH_PROPERTIES |
// VM_WITH_PROPERTY_RANGES | VM_WITH_SUB_UNITS): без флага ограничений NGP не кладёт пределы и
// перечисления параметров драйвера (../ngp.axxon/BL/NativeBL/PropertyHelper.cpp:326-363, флаг setConstrains;
// docs/dev-notes/ngp-параметры-драйвера-камеры.md, раздел 8).
const MaskDriverSchema int32 = int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES |
	configpb.EUnitDisplayMode_VM_WITH_PROPERTY_RANGES | configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS)

// StringList — значение свойства со множественным выбором строк (атрибут allow_multiple_values).
// NGP читает его из string_list_value (../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:1125-1132).
type StringList []string

// DriverParam — параметр драйвера объекта NGP: свойство с атрибутом device_property без атрибута secret.
// Числа диапазона и перечисления приведены к float64, значение — как в Unit.Properties.
type DriverParam struct {
	ID          string
	Name        string
	Description string
	Category    string
	// Type — тип NGP: int32, int64, double, bool, string, EditableString, DirectoryPathType, FilePathType и другие.
	Type     string
	ReadOnly bool
	Internal bool
	// Multiple — множественный выбор строк: значение — StringList (../ngp.axxon/BL/NativeBL/PropertyHelper.cpp:307-323).
	Multiple bool
	Value    any
	HasRange bool
	Min      *float64
	Max      *float64
	// Default — умолчание диапазона или перечисления; nil — NGP его не отдал.
	Default any
	Enum    []DriverEnumItem
}

// DriverEnumItem — элемент перечисления параметра: значение и подпись драйвера.
type DriverEnumItem struct {
	Value any
	Name  string
}

// driverParams выбирает параметры драйвера. Метка device_property — признак параметра драйвера
// (../ngp.axxon/BL/NativeBL/PropertyHelper.cpp:239-243; на стенде она есть у всех параметров драйвера и ни
// у одного свойства NGP — docs/dev-notes/ngp-параметры-драйвера-камеры.md, разделы 4 и 8). Секреты не берутся (ADR-018).
func driverParams(properties []*configpb.PropertyDescriptor, public map[string]bool) []DriverParam {
	var result []DriverParam
	for _, property := range properties {
		if property == nil || !hasDeviceProperty(property) || secretProperty(property, public) {
			continue
		}
		param := DriverParam{
			ID:          property.GetId(),
			Name:        property.GetName(),
			Description: property.GetDescription(),
			Category:    property.GetCategory(),
			Type:        property.GetType(),
			ReadOnly:    property.GetReadonly(),
			Internal:    property.GetInternal(),
			Multiple:    hasMultipleValues(property),
		}
		if value, ok := scalarPropertyValue(property); ok {
			param.Value = value
		}
		if list := property.GetStringListValue(); list != nil {
			param.Value = StringList(append([]string(nil), list.GetValues()...))
		}
		if r := property.GetRangeConstraint(); r != nil {
			param.HasRange = true
			param.Min, param.Max, param.Default = rangeMin(r), rangeMax(r), rangeDefault(r)
		}
		if e := property.GetEnumConstraint(); e != nil {
			for _, item := range e.GetItems() {
				if value, ok := enumItemValue(item); ok {
					param.Enum = append(param.Enum, DriverEnumItem{Value: value, Name: item.GetName()})
				}
			}
			param.Default = enumDefault(e)
		}
		result = append(result, param)
	}
	return result
}

func hasDeviceProperty(property *configpb.PropertyDescriptor) bool {
	for _, attribute := range property.GetAttributes() {
		if attribute.GetDeviceProperty() != nil {
			return true
		}
	}
	return false
}

func hasMultipleValues(property *configpb.PropertyDescriptor) bool {
	for _, attribute := range property.GetAttributes() {
		if attribute.GetAllowMultipleValues() != nil {
			return true
		}
	}
	return false
}

func number(v float64) *float64 { return &v }

func rangeMin(r *configpb.RangeConstraint) *float64 {
	switch v := r.GetMin().(type) {
	case *configpb.RangeConstraint_MinInt:
		return number(float64(v.MinInt))
	case *configpb.RangeConstraint_MinDouble:
		return number(v.MinDouble)
	case *configpb.RangeConstraint_MinInt64:
		return number(float64(v.MinInt64))
	case *configpb.RangeConstraint_MinUint64:
		return number(float64(v.MinUint64))
	}
	return nil
}

func rangeMax(r *configpb.RangeConstraint) *float64 {
	switch v := r.GetMax().(type) {
	case *configpb.RangeConstraint_MaxInt:
		return number(float64(v.MaxInt))
	case *configpb.RangeConstraint_MaxDouble:
		return number(v.MaxDouble)
	case *configpb.RangeConstraint_MaxInt64:
		return number(float64(v.MaxInt64))
	case *configpb.RangeConstraint_MaxUint64:
		return number(float64(v.MaxUint64))
	}
	return nil
}

func rangeDefault(r *configpb.RangeConstraint) any {
	switch v := r.GetDefault().(type) {
	case *configpb.RangeConstraint_DefaultInt:
		return float64(v.DefaultInt)
	case *configpb.RangeConstraint_DefaultDouble:
		return v.DefaultDouble
	case *configpb.RangeConstraint_DefaultInt64:
		return float64(v.DefaultInt64)
	case *configpb.RangeConstraint_DefaultUint64:
		return float64(v.DefaultUint64)
	}
	return nil
}

func enumItemValue(item *configpb.EnumerationConstraintsItem) (any, bool) {
	switch v := item.GetValue().(type) {
	case *configpb.EnumerationConstraintsItem_ValueString:
		return v.ValueString, true
	case *configpb.EnumerationConstraintsItem_ValueInt32:
		return float64(v.ValueInt32), true
	case *configpb.EnumerationConstraintsItem_ValueDouble:
		return v.ValueDouble, true
	case *configpb.EnumerationConstraintsItem_ValueBool:
		return v.ValueBool, true
	case *configpb.EnumerationConstraintsItem_ValueInt64:
		return float64(v.ValueInt64), true
	case *configpb.EnumerationConstraintsItem_ValueUint64:
		return float64(v.ValueUint64), true
	}
	return nil, false
}

func enumDefault(e *configpb.EnumerationConstraints) any {
	switch v := e.GetDefault().(type) {
	case *configpb.EnumerationConstraints_DefaultString:
		return v.DefaultString
	case *configpb.EnumerationConstraints_DefaultInt32:
		return float64(v.DefaultInt32)
	case *configpb.EnumerationConstraints_DefaultDouble:
		return v.DefaultDouble
	case *configpb.EnumerationConstraints_DefaultBool:
		return v.DefaultBool
	case *configpb.EnumerationConstraints_DefaultInt64:
		return float64(v.DefaultInt64)
	case *configpb.EnumerationConstraints_DefaultUint64:
		return float64(v.DefaultUint64)
	}
	return nil
}
