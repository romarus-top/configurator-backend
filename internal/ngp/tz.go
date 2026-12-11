package ngp

import (
	"context"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
)

// ListTimeZones возвращает список временных зон локального снимка NGP.
// При stripped == true отдаёт только id и name без интервалов.
func (c *Conn) ListTimeZones(ctx context.Context, stripped bool) ([]*tzpb.TimeZone, error) {
	view := tzpb.ListTimeZonesRequest_VIEW_MODE_FULL
	if stripped {
		view = tzpb.ListTimeZonesRequest_VIEW_MODE_STRIPPED
	}
	resp, err := c.tz.ListTimeZones(ctx, &tzpb.ListTimeZonesRequest{View: view})
	if err != nil {
		return nil, ToProblem(err)
	}
	return resp.GetItems(), nil
}

// BatchGetZones читает временные зоны по их идентификаторам.
func (c *Conn) BatchGetZones(ctx context.Context, ids []string) (found []*tzpb.TimeZone, notFound []string, err error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	resp, err := c.tz.BatchGetZones(ctx, &tzpb.BatchGetTimeZonesRequest{ZoneIds: ids})
	if err != nil {
		return nil, nil, ToProblem(err)
	}
	return resp.GetItems(), append([]string(nil), resp.GetNotFoundZones()...), nil
}

// ChangeTimeZones применяет дельту временных зон одним запросом (ADR-032, п. 9).
func (c *Conn) ChangeTimeZones(ctx context.Context, req *tzpb.ChangeTimeZonesRequest) error {
	if req == nil {
		return nil
	}
	if _, err := c.tz.ChangeTimeZones(ctx, req); err != nil {
		return ToProblem(err)
	}
	return nil
}
