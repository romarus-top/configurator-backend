package ngp

import (
	"context"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// Unit — объект NGP без типов protobuf и секретных свойств.
type Unit struct {
	UID         string
	Type        string
	DisplayName string
	DisplayID   string
	AccessPoint string
	Status      string
	Stripped    bool
	Properties  map[string]any
	Traits      map[string]any
	Children    []Unit
}

// ListUnits возвращает объекты, ненайденные и недоступные uid из ответа NGP.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:584-613 — не найденный и недоступный объект не являются ошибкой RPC.
func (c *Conn) ListUnits(ctx context.Context, uids []string, mask int32) ([]Unit, []string, []string, error) {
	client := configpb.NewConfigurationServiceClient(c.cc)
	resp, err := client.ListUnits(ctx, &configpb.ListUnitsRequest{UnitUids: uids, DisplayMode: mask})
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	units := make([]Unit, 0, len(resp.GetUnits()))
	for _, descriptor := range resp.GetUnits() {
		units = append(units, convertUnit(descriptor))
	}
	return units,
		append([]string(nil), resp.GetNotFoundObjects()...),
		append([]string(nil), resp.GetUnreachableObjects()...),
		nil
}

func convertUnit(descriptor *configpb.UnitDescriptor) Unit {
	unit := Unit{
		UID:         descriptor.GetUid(),
		Type:        descriptor.GetType(),
		DisplayName: descriptor.GetDisplayName(),
		DisplayID:   descriptor.GetDisplayId(),
		AccessPoint: descriptor.GetAccessPoint(),
		Status:      descriptor.GetStatus().String(),
		Stripped:    descriptor.GetStripped(),
		Properties:  publicProperties(descriptor.GetProperties()),
		Traits:      publicProperties(descriptor.GetTraits()),
	}
	for _, child := range descriptor.GetUnits() {
		unit.Children = append(unit.Children, convertUnit(child))
	}
	return unit
}
