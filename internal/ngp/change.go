package ngp

import (
	"context"
	"fmt"
	"sort"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// UnitChange — частичная правка объекта NGP.
type UnitChange struct {
	UID   string
	Type  string
	Props map[string]any
}

// ChangeFailure — объект, который NGP вернул в failed, и подробности из failed_reason.
type ChangeFailure struct {
	UID         string
	Type        string
	Code        string
	Description string
	Properties  []string
}

// ChangeResult — результат ChangeConfig. Отказы по объектам не являются ошибкой Go.
type ChangeResult struct {
	Failed []ChangeFailure
}

// ChangeConfig частично изменяет объекты через ConfigurationService.ChangeConfig.
func (c *Conn) ChangeConfig(ctx context.Context, changed []UnitChange) (ChangeResult, error) {
	req := &configpb.ChangeConfigRequest{Changed: make([]*configpb.Unit, 0, len(changed))}
	for _, change := range changed {
		unit := &configpb.Unit{Uid: change.UID, Type: change.Type}
		names := make([]string, 0, len(change.Props))
		for name := range change.Props {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			property, err := changeProperty(name, change.Props[name])
			if err != nil {
				return ChangeResult{}, err
			}
			unit.Properties = append(unit.Properties, property)
		}
		req.Changed = append(req.Changed, unit)
	}

	resp, err := c.config.ChangeConfig(ctx, req)
	if err != nil {
		return ChangeResult{}, ToProblem(err)
	}
	result := ChangeResult{Failed: make([]ChangeFailure, 0, len(resp.GetFailed()))}
	for i, unit := range resp.GetFailed() {
		failure := ChangeFailure{UID: unit.GetUid(), Type: unit.GetType()}
		if i < len(resp.GetFailedReason()) {
			reason := resp.GetFailedReason()[i]
			failure.Code = reason.GetCode().String()
			failure.Description = reason.GetDescription()
			failure.Properties = append([]string(nil), reason.GetProperties()...)
		} else {
			failure.Code = configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN.String()
		}
		result.Failed = append(result.Failed, failure)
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
	case float64:
		property.Value = &configpb.Property_ValueDouble{ValueDouble: value}
	default:
		return nil, fmt.Errorf("ngp: свойство %q имеет неподдержанный тип %T", name, value)
	}
	return property, nil
}
