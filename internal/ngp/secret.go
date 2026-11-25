package ngp

import configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"

// publicNames — имена из secretNames, которые у этого типа объекта NGP не секрет.
// ADR-018, правка 1.1: user устройства — логин камеры, его читает и правит WebUI
// (../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:43, :117).
// ADR-018, правка Т1и: user тома — логин NAS; NGP отдаёт его строкой без атрибута secret —
// у block-тома на верхнем уровне (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1962-1966),
// у object-тома SMB в группе connection_params (там же, :1991-2016; стенд, том AntiqueWhite).
func publicNames(unitType string) map[string]bool {
	if unitType == "DeviceIpint" || unitType == "ArchiveVolume" {
		return map[string]bool{"user": true}
	}
	return nil
}

func publicProperties(properties []*configpb.PropertyDescriptor, public map[string]bool) map[string]any {
	result := make(map[string]any, len(properties))
	for _, property := range properties {
		if secretProperty(property, public) {
			continue
		}
		if value, ok := scalarPropertyValue(property); ok {
			result[property.GetId()] = value
			continue
		}
		// Т1-2: путь object-тома NGP отдаёт только в группе connection_params
		// (docs/dev-notes/работа/stand_t1_volumes.out.txt:77); секреты группы отсеиваются так же.
		if group := property.GetValueProperties(); group != nil && property.GetId() == ConnectionParams {
			result[property.GetId()] = publicProperties(group.GetProperties(), public)
		}
	}
	return result
}

// ConnectionParams — группа параметров подключения тома
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1358).
const ConnectionParams = "connection_params"

// secretNames — имена учётных данных, которые адаптер отсеивает (ADR-018, правило 1), кроме publicNames.
// aes_key_hex — ключ шифрования тома (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:83, :1474); это
// секрет, хоть NGP и не помечает его атрибутом secret (Т1и-2).
var secretNames = map[string]bool{"password": true, "passcode": true, "user": true, "login": true, "aes_key_hex": true}

// secretsSet отмечает секреты с непустым значением. Значение не читается дальше проверки на пустоту.
func secretsSet(properties []*configpb.PropertyDescriptor) map[string]bool {
	var result map[string]bool
	for _, property := range properties {
		if group := property.GetValueProperties(); group != nil && property.GetId() == ConnectionParams {
			// Т1и-2: учётная запись object-тома SMB — в connection_params (стенд, том AntiqueWhite;
			// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1991-2016).
			for name := range secretsSet(group.GetProperties()) {
				if result == nil {
					result = make(map[string]bool)
				}
				result[name] = true
			}
			continue
		}
		if property == nil || !secretNames[property.GetId()] {
			continue
		}
		if value, ok := property.GetValue().(*configpb.PropertyDescriptor_ValueString); ok && value.ValueString != "" {
			if result == nil {
				result = make(map[string]bool)
			}
			result[property.GetId()] = true
		}
	}
	return result
}

// secretProperty: имя из secretNames (если тип объекта его не открывает) или атрибут secret.
func secretProperty(property *configpb.PropertyDescriptor, public map[string]bool) bool {
	if property == nil {
		return true
	}
	// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:101-110 — атрибут есть не у всех учётных данных.
	if secretNames[property.GetId()] && !public[property.GetId()] {
		return true
	}
	return hasSecretAttribute(property)
}

func hasSecretAttribute(property *configpb.PropertyDescriptor) bool {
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
	case *configpb.PropertyDescriptor_ValueSimplePolygon:
		polygon := SimplePolygon{}
		for _, point := range value.ValueSimplePolygon.GetPoints() {
			polygon.Points = append(polygon.Points, Point{X: point.GetX(), Y: point.GetY()})
		}
		return polygon, true
	default:
		return nil, false
	}
}
