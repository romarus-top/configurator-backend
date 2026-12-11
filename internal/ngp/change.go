package ngp

import (
	"context"
	"fmt"
	"sort"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

// UnitChange — частичная правка объекта NGP.
type UnitChange struct {
	UID   string
	Type  string
	Props map[string]any
}

// UnitAdd — новый дочерний объект. ParentUID называет существующего родителя,
// ParentType по умолчанию VideoChannel, а Type и Props — добавляемый объект.
type UnitAdd struct {
	ParentUID  string
	ParentType string
	UID        string
	Type       string
	Props      map[string]any
}

// Nested — значение свойства со вложенными свойствами (Property.properties).
// NGP так читает параметры тома: путь вложен в volume_type
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1342-1366).
type Nested struct {
	Value any
	Props map[string]any
}

// PropGroup — группа свойств (Property.value_properties), например connection_params тома.
type PropGroup map[string]any

// UnitRemove — удаляемый объект NGP. Props — свойства запроса удаления (Unit.properties в removed).
type UnitRemove struct {
	UID   string
	Type  string
	Props map[string]any
}

// RemoveErasingData — удаление со стиранием данных тома. Хранилищу и тому NGP стирает данные
// object-тома только при erase_volume_data и файл block-тома только при remove_file; без них
// каталог или файл тома остаются, и новый том на том же месте не форматируется — already_formatted
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:76-81, :1194-1210, :2890-2911;
// ../ngp.axxon/mmss/ObjectStorage/src/FileStorageVolumeOps.cpp:413-414; находка Р3-2).
// Другим типам свойства не добавляются.
func RemoveErasingData(uid, unitType string) UnitRemove {
	remove := UnitRemove{UID: uid, Type: unitType}
	if unitType == "MultimediaStorage" || unitType == "ArchiveVolume" {
		remove.Props = map[string]any{"remove_file": true, "erase_volume_data": true}
	}
	return remove
}

// AddResult — uid, выданный NGP новому объекту.
type AddResult struct {
	UID    string
	Failed []ChangeFailure
}

// ChangeFailure — объект, который NGP вернул в failed, и подробности из failed_reason.
type ChangeFailure struct {
	UID         string
	Type        string
	Reason      string
	Description string
	Properties  []string
}

// ChangeResult — результат ChangeConfig. Отказы по объектам не являются ошибкой Go.
type ChangeResult struct {
	Added  []AddResult
	Failed []ChangeFailure
}

// SetVolumeReadonly меняет свойство readonly тома без изменения enabled.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:2808-2825,2835-2876.
func (c *Conn) SetVolumeReadonly(ctx context.Context, volumeUID string, on bool) (ChangeResult, error) {
	return c.ChangeConfig(ctx, nil, []UnitChange{{
		UID: volumeUID, Type: "ArchiveVolume", Props: map[string]any{"readonly": on},
	}}, nil)
}

// ChangeConfig добавляет, частично изменяет и удаляет объекты одним вызовом ConfigurationService.ChangeConfig.
func (c *Conn) ChangeConfig(ctx context.Context, added []UnitAdd, changed []UnitChange, removed []UnitRemove) (ChangeResult, error) {
	return c.changeConfig(ctx, added, changed, removed, false)
}

func (c *Conn) changeConfig(ctx context.Context, added []UnitAdd, changed []UnitChange, removed []UnitRemove, rawError bool) (ChangeResult, error) {
	req := &configpb.ChangeConfigRequest{
		Added:         make([]*configpb.Unit, 0, len(added)),
		Changed:       make([]*configpb.Unit, 0, len(changed)),
		Removed:       make([]*configpb.Unit, 0, len(removed)),
		ForceAddUnits: len(added) > 0,
	}
	for _, add := range added {
		child, err := changeUnit(add.UID, add.Type, add.Props)
		if err != nil {
			return ChangeResult{}, err
		}
		parentType := add.ParentType
		if parentType == "" {
			parentType = "VideoChannel"
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2695-2729 — создаётся ребёнок внешнего родителя.
		req.Added = append(req.Added, &configpb.Unit{
			Uid: add.ParentUID, Type: parentType, Units: []*configpb.Unit{child},
		})
	}
	for _, change := range changed {
		unit, err := changeUnit(change.UID, change.Type, change.Props)
		if err != nil {
			return ChangeResult{}, err
		}
		req.Changed = append(req.Changed, unit)
	}
	for _, remove := range removed {
		unit, err := changeUnit(remove.UID, remove.Type, remove.Props)
		if err != nil {
			return ChangeResult{}, err
		}
		req.Removed = append(req.Removed, unit)
	}

	resp, err := c.config.ChangeConfig(ctx, req)
	if err != nil {
		if rawError {
			return ChangeResult{}, err
		}
		// Таймаут — неизвестный исход записи, а не ChangeResult.Failed (Н-60).
		return ChangeResult{}, ToProblem(err)
	}
	result := ChangeResult{
		Added:  make([]AddResult, 0, len(resp.GetAdded())),
		Failed: make([]ChangeFailure, 0, len(resp.GetFailed())),
	}
	for _, uid := range resp.GetAdded() {
		result.Added = append(result.Added, AddResult{UID: uid})
	}
	for i, unit := range resp.GetFailed() {
		failure := ChangeFailure{UID: unit.GetUid(), Type: unit.GetType()}
		if i < len(resp.GetFailedReason()) {
			reason := resp.GetFailedReason()[i]
			failure.Reason = reason.GetCode().String()
			failure.Description = reason.GetDescription()
			failure.Properties = append([]string(nil), reason.GetProperties()...)
		} else {
			failure.Reason = configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN.String()
		}
		result.Failed = append(result.Failed, failure)
	}
	return result, nil
}

func changeUnit(uid, unitType string, props map[string]any) (*configpb.Unit, error) {
	properties, err := changeProperties(props)
	if err != nil {
		return nil, err
	}
	return &configpb.Unit{Uid: uid, Type: unitType, Properties: properties}, nil
}

func changeProperties(props map[string]any) ([]*configpb.Property, error) {
	names := make([]string, 0, len(props))
	for name := range props {
		names = append(names, name)
	}
	sort.Strings(names)
	var result []*configpb.Property
	for _, name := range names {
		property, err := changeProperty(name, props[name])
		if err != nil {
			return nil, err
		}
		result = append(result, property)
	}
	return result, nil
}

func changeProperty(name string, value any) (*configpb.Property, error) {
	property := &configpb.Property{Id: name}
	switch value := value.(type) {
	case string:
		property.Value = &configpb.Property_ValueString{ValueString: value}
	case bool:
		property.Value = &configpb.Property_ValueBool{ValueBool: value}
	case int32:
		property.Value = &configpb.Property_ValueInt32{ValueInt32: value}
	case int64:
		property.Value = &configpb.Property_ValueInt64{ValueInt64: value}
	case uint64:
		property.Value = &configpb.Property_ValueUint64{ValueUint64: value}
	case float64:
		property.Value = &configpb.Property_ValueDouble{ValueDouble: value}
	case Nested:
		inner, err := changeProperty(name, value.Value)
		if err != nil {
			return nil, err
		}
		nested, err := changeProperties(value.Props)
		if err != nil {
			return nil, err
		}
		inner.Properties = nested
		return inner, nil
	case PropGroup:
		group, err := changeProperties(value)
		if err != nil {
			return nil, err
		}
		property.Value = &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{Properties: group}}
	case StringList:
		property.StringListValue = &configpb.StringListValue{Values: append([]string(nil), value...)}
	case SimplePolygon:
		polygon := &primitivepb.SimplePolygon{}
		for _, point := range value.Points {
			polygon.Points = append(polygon.Points, &primitivepb.Point{X: point.X, Y: point.Y})
		}
		// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/Property.proto:17-55.
		property.Value = &configpb.Property_ValueSimplePolygon{ValueSimplePolygon: polygon}
	default:
		return nil, fmt.Errorf("ngp: свойство %q имеет неподдержанный тип %T", name, value)
	}
	return property, nil
}
