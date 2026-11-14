package ngp

import configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"

func publicProperties(properties []*configpb.PropertyDescriptor) map[string]any {
	result := make(map[string]any, len(properties))
	for _, property := range properties {
		if secretProperty(property) {
			continue
		}
		if value, ok := scalarPropertyValue(property); ok {
			result[property.GetId()] = value
		}
	}
	return result
}

func secretProperty(property *configpb.PropertyDescriptor) bool {
	if property == nil {
		return true
	}
	// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:101-110 — атрибут есть не у всех учётных данных.
	switch property.GetId() {
	case "password", "passcode", "user", "login":
		return true
	}
	for _, attribute := range property.GetAttributes() {
		if attribute.GetSecret() != nil {
			// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:189-205 — атрибут secret не скрывает значение.
			return true
		}
	}
	return false
}

func scalarPropertyValue(property *configpb.PropertyDescriptor) (any, bool) {
	switch value := property.GetValue().(type) {
	case *configpb.PropertyDescriptor_ValueString:
		return value.ValueString, true
	case *configpb.PropertyDescriptor_ValueInt32:
		return value.ValueInt32, true
	case *configpb.PropertyDescriptor_ValueDouble:
		return value.ValueDouble, true
	case *configpb.PropertyDescriptor_ValueBool:
		return value.ValueBool, true
	case *configpb.PropertyDescriptor_ValueInt64:
		return value.ValueInt64, true
	case *configpb.PropertyDescriptor_ValueUint64:
		return value.ValueUint64, true
	default:
		return nil, false
	}
}
