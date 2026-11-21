package ngp

import (
	"context"
	"errors"
	"io"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
)

// Point — вершина многоугольника NGP в долях кадра.
type Point struct {
	X float64
	Y float64
}

// SimplePolygon — многоугольник NGP без типа protobuf.
type SimplePolygon struct {
	Points []Point
}

// Unit — объект NGP без типов protobuf и секретных свойств.
type Unit struct {
	UID         string
	Type        string
	DisplayName string
	DisplayID   string
	AccessPoint string
	Status      string
	Stripped    bool
	ConfigETag  string
	Properties  map[string]any
	Traits      map[string]any
	// SecretsSet — имена свойств-секретов ADR-018 с непустым значением; само значение не копируется (ADR-006).
	SecretsSet map[string]bool
	Children   []Unit
}

// ListUnits возвращает объекты, ненайденные и недоступные uid из ответа NGP.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:584-613 — не найденный и недоступный объект не являются ошибкой RPC.
func (c *Conn) ListUnits(ctx context.Context, uids []string, mask int32) ([]Unit, []string, []string, error) {
	return c.ListUnitsStream(ctx, uids, mask)
}

// ListUnitsStream читает объекты потоковым RPC и собирает все порции ответа.
func (c *Conn) ListUnitsStream(ctx context.Context, uids []string, mask int32) ([]Unit, []string, []string, error) {
	client := configpb.NewConfigurationServiceClient(c.cc)
	stream, err := client.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{UnitUids: uids, DisplayMode: mask})
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	return collectListUnits(stream)
}

type listUnitsReceiver interface {
	Recv() (*configpb.ListUnitsResponse, error)
}

func collectListUnits(stream listUnitsReceiver) ([]Unit, []string, []string, error) {
	combined := &configpb.ListUnitsResponse{}
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return convertListUnits(combined, nil)
		}
		if err != nil {
			return nil, nil, nil, ToProblem(err)
		}
		combined.Units = append(combined.Units, resp.GetUnits()...)
		combined.NotFoundObjects = append(combined.NotFoundObjects, resp.GetNotFoundObjects()...)
		combined.UnreachableObjects = append(combined.UnreachableObjects, resp.GetUnreachableObjects()...)
	}
}

// ListUnitsByAccessPoints — ListUnits по точкам доступа DomainService (Camera.access_point); ответ той же формы.
// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/config/ConfigurationService.proto:422-424
// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:175-206 — без права FEATURE_ACCESS_DEVICES_SETUP точки в not_found_objects.
func (c *Conn) ListUnitsByAccessPoints(ctx context.Context, accessPoints []string, mask int32) ([]Unit, []string, []string, error) {
	return c.ListUnitsByAccessPointsStream(ctx, accessPoints, mask)
}

// ListUnitsByAccessPointsStream читает видеоканалы потоковым RPC по точкам доступа.
func (c *Conn) ListUnitsByAccessPointsStream(ctx context.Context, accessPoints []string, mask int32) ([]Unit, []string, []string, error) {
	client := configpb.NewConfigurationServiceClient(c.cc)
	stream, err := client.ListUnitsByAccessPointsStream(ctx, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: accessPoints, DisplayMode: mask})
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	return collectListUnits(stream)
}

func convertListUnits(resp *configpb.ListUnitsResponse, err error) ([]Unit, []string, []string, error) {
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
		ConfigETag:  descriptor.GetConfigEtag(),
		Properties:  publicProperties(descriptor.GetProperties(), publicNames(descriptor.GetType())),
		Traits:      publicProperties(descriptor.GetTraits(), nil),
		SecretsSet:  secretsSet(descriptor.GetProperties()),
	}
	for _, child := range descriptor.GetUnits() {
		unit.Children = append(unit.Children, convertUnit(child))
	}
	return unit
}
