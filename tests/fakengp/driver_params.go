package fakengp

import (
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// Параметры драйвера моделей Virtual и TestDevice — как их отдаёт стенд в ListUnits: id, тип, подпись,
// атрибут device_property, пустая категория, ограничения только с флагом VM_WITH_PROPERTY_RANGES
// (docs/dev-notes/ngp-параметры-драйвера-камеры.md, раздел 8; вывод пробы .run/drvparams/out.txt).
// Значения перечислений и умолчания — из описания драйвера, пакет axxon-drivers-pack 3.94.571
// (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:4-98, :116-145, :312-327, :541).
// NGP заполняет параметр в ../ngp.axxon/BL/NativeBL/PropertyHelper.cpp:282-365.

// fakeDriverParam — параметр драйвера одного объекта камеры.
type fakeDriverParam struct {
	id   string
	name string
	// typ — тип NGP: bool, int32, string, EditableString, DirectoryPathType.
	typ string
	// rng — диапазон целых: min, max, default.
	rng *[3]int32
	// enum — перечисление; у int32 значения — целые строкой не бывают, поэтому храним any.
	enum []any
	def  any
	// directory — у DirectoryPathType стенд отдаёт ещё атрибут directory_path.
	directory bool
}

// Объекты камеры, у которых драйвер Virtual отдаёт параметры.
const (
	drvDevice     = "device"
	drvChannel    = "channel"
	drvStream     = "stream"
	drvMicrophone = "Microphone.0"
	drvSpeaker    = "Speaker.0"
	drvTelemetry  = "Telemetry.0"
	drvIO         = "IO.0"
)

var fakeVirtualParams = map[string][]fakeDriverParam{
	drvDevice:  {{id: "playFileOnce", name: "Play the file once", typ: "bool", def: false}},
	drvChannel: {{id: "timeOffset", name: "Time offset", typ: "EditableString", def: ""}},
	drvStream: {
		{id: "folder", name: "Folder", typ: "DirectoryPathType", def: "", directory: true},
		{id: "parseFolderTimeout", name: "Timeout of file processing in the folder", typ: "int32", rng: &[3]int32{60, 3600, 60}, def: int32(60)},
		{id: "compression", name: "Compression Rate", typ: "int32", rng: &[3]int32{0, 1, 1}, def: int32(1)},
	},
	drvMicrophone: {{id: "micGain", name: "Volume", typ: "string", enum: []any{"low", "high"}, def: "high"}},
}

// fakeTestDeviceParams — у TestDevice вдобавок динамик, PTZ и входы-выходы (Ipint.Virtual.rep:536-541).
var fakeTestDeviceParams = map[string][]fakeDriverParam{
	drvSpeaker: {
		{id: "encoding", name: "Compression algorithm", typ: "string", enum: []any{"a-law", "u-law"}, def: "a-law"},
		{id: "samplerate", name: "Sample rate", typ: "int32", enum: []any{int32(8000)}, def: int32(8000)},
		{id: "bitRate", name: "Bitrate", typ: "int32", enum: []any{int32(16000)}, def: int32(16000)},
		{id: "outputFilePath", name: "Output file path", typ: "EditableString", def: ""},
	},
	drvTelemetry: {
		{id: "autoIris", name: "autoIris", typ: "bool", def: true},
		{id: "autoFocus", name: "autoFocus", typ: "bool", def: true},
	},
	drvIO: {{id: "rayTimeout", name: "Timeout for ray timer in milliseconds", typ: "int32", rng: &[3]int32{0, 100000, 30000}, def: int32(30000)}},
}

// driverModel — модель камеры с параметрами драйвера: "Virtual", "TestDevice" или "".
func driverModel(camera Camera) string {
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	if vendor != "Virtual" || (model != "Virtual" && model != "TestDevice") {
		return ""
	}
	return model
}

// cameraDriverParams — параметры драйвера объекта камеры; nil — у модели их нет.
func cameraDriverParams(camera Camera, object string) []fakeDriverParam {
	switch driverModel(camera) {
	case "Virtual":
		return fakeVirtualParams[object]
	case "TestDevice":
		if params, ok := fakeVirtualParams[object]; ok {
			return params
		}
		return fakeTestDeviceParams[object]
	}
	return nil
}

// driverObjects — дочерние объекты видеоканала с параметрами драйвера, в порядке стенда.
func driverObjects(camera Camera) []string {
	switch driverModel(camera) {
	case "Virtual":
		return []string{drvMicrophone}
	case "TestDevice":
		return []string{drvMicrophone, drvSpeaker, drvTelemetry, drvIO}
	}
	return nil
}

var driverObjectTypes = map[string]string{
	drvMicrophone: "Microphone", drvSpeaker: "Speaker", drvTelemetry: "Telemetry", drvIO: "IO",
}

// driverObjectOf называет объект камеры по uid NGP: устройство, видеоканал или дочерний объект устройства.
func driverObjectOf(camera Camera, uid string) (string, bool) {
	switch uid {
	case camera.DeviceUID:
		return drvDevice, true
	case videoChannelUID(camera):
		return drvChannel, true
	}
	object, ok := strings.CutPrefix(uid, camera.DeviceUID+"/")
	if !ok || driverObjectTypes[object] == "" {
		return "", false
	}
	for _, known := range driverObjects(camera) {
		if known == object {
			return object, true
		}
	}
	return "", false
}

// driverValue — сохранённое значение параметра или умолчание модели: NGP сохраняет параметры модели уже
// при создании устройства (docs/dev-notes/ngp-параметры-драйвера-камеры.md, раздел 8, «Новая камера»).
func driverValue(values map[string]any, key string, param fakeDriverParam) any {
	if value, ok := values[key]; ok {
		return value
	}
	return param.def
}

// driverProperties — свойства-параметры драйвера объекта с атрибутом device_property; ограничения — только
// при ranges (NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.cpp:326-363, флаг setConstrains).
func driverProperties(params []fakeDriverParam, values map[string]any, prefix string, ranges bool) []*configpb.PropertyDescriptor {
	properties := make([]*configpb.PropertyDescriptor, 0, len(params))
	for _, param := range params {
		property := &configpb.PropertyDescriptor{
			Id: param.id, Name: param.name, Type: param.typ,
			Attributes: []*configpb.PropertyAttribute{{
				Attribute: &configpb.PropertyAttribute_DeviceProperty{DeviceProperty: &configpb.DevicePropertyAttribute{}},
			}},
		}
		if param.directory {
			property.Attributes = append(property.Attributes, &configpb.PropertyAttribute{
				Attribute: &configpb.PropertyAttribute_DirectoryPath{DirectoryPath: &configpb.DirectoryPathPropertyAttribute{}},
			})
		}
		switch value := driverValue(values, prefix+param.id, param).(type) {
		case bool:
			property.Value = &configpb.PropertyDescriptor_ValueBool{ValueBool: value}
		case int32:
			property.Value = &configpb.PropertyDescriptor_ValueInt32{ValueInt32: value}
		case string:
			property.Value = &configpb.PropertyDescriptor_ValueString{ValueString: value}
		}
		if ranges && param.rng != nil {
			property.Constraints = &configpb.PropertyDescriptor_RangeConstraint{RangeConstraint: &configpb.RangeConstraint{
				Min:     &configpb.RangeConstraint_MinInt{MinInt: param.rng[0]},
				Max:     &configpb.RangeConstraint_MaxInt{MaxInt: param.rng[1]},
				Default: &configpb.RangeConstraint_DefaultInt{DefaultInt: param.rng[2]},
			}}
		}
		if ranges && len(param.enum) > 0 {
			enum := &configpb.EnumerationConstraints{}
			for _, item := range param.enum {
				switch v := item.(type) {
				case string:
					enum.Items = append(enum.Items, &configpb.EnumerationConstraintsItem{Name: v, Value: &configpb.EnumerationConstraintsItem_ValueString{ValueString: v}})
				case int32:
					enum.Items = append(enum.Items, &configpb.EnumerationConstraintsItem{Name: "", Value: &configpb.EnumerationConstraintsItem_ValueInt32{ValueInt32: v}})
				}
			}
			switch v := param.def.(type) {
			case string:
				enum.Default = &configpb.EnumerationConstraints_DefaultString{DefaultString: v}
			case int32:
				enum.Default = &configpb.EnumerationConstraints_DefaultInt32{DefaultInt32: v}
			}
			property.Constraints = &configpb.PropertyDescriptor_EnumConstraint{EnumConstraint: enum}
		}
		properties = append(properties, property)
	}
	return properties
}

// driverChildUnits — дочерние объекты устройства с параметрами драйвера (микрофон, динамик, PTZ, входы и выходы),
// как их отдаёт чтение видеоканала на стенде (.run/drvparams/out.txt, камера 6).
func driverChildUnits(camera Camera, mode int32) []*configpb.UnitDescriptor {
	var units []*configpb.UnitDescriptor
	for _, object := range driverObjects(camera) {
		unit := &configpb.UnitDescriptor{
			Uid: camera.DeviceUID + "/" + object, Type: driverObjectTypes[object],
			Status: configpb.EUnitStatus_UNIT_STATUS_ACTIVE, ConfigEtag: camera.ConfigETag,
		}
		if withProperties(mode) {
			unit.Properties = append([]*configpb.PropertyDescriptor{boolProperty("enabled", true)},
				driverProperties(cameraDriverParams(camera, object), camera.DriverValues, object+"/", withRanges(mode))...)
		}
		units = append(units, unit)
	}
	return units
}

func withRanges(mode int32) bool {
	return mode&int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTY_RANGES) != 0
}

// applyDriverChange сохраняет параметр драйвера объекта. Как NGP: значение подходящего типа — без проверки
// диапазона и перечисления, чужой тип молча пропускается (../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:1118-1196, :1212).
// Сообщает, что свойство — параметр драйвера этого объекта.
func applyDriverChange(camera *Camera, object, prefix string, property *configpb.Property) bool {
	for _, param := range cameraDriverParams(*camera, object) {
		if param.id != property.GetId() {
			continue
		}
		var value any
		switch v := property.GetValue().(type) {
		case *configpb.Property_ValueBool:
			if param.typ == "bool" {
				value = v.ValueBool
			}
		case *configpb.Property_ValueInt32:
			if param.typ == "int32" {
				value = v.ValueInt32
			}
		case *configpb.Property_ValueString:
			if param.typ != "bool" && param.typ != "int32" {
				value = v.ValueString
			}
		}
		if value != nil {
			if camera.DriverValues == nil {
				camera.DriverValues = map[string]any{}
			}
			camera.DriverValues[prefix+param.id] = value
		}
		return true
	}
	return false
}
