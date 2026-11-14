package ngp

import (
	"context"
	"errors"
	"io"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
)

const maxCameraPages = 10000

// Camera — видеоканал NGP без типов protobuf.
type Camera struct {
	AccessPoint string
	DeviceID    string
	DisplayName string
	DisplayID   string
	IPAddress   string
	Port        int32
	Vendor      string
	Model       string
	GroupIDs    []string
	Enabled     bool
}

// ListCameras читает все страницы и убирает повторы камер по AccessPoint.
// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:124-153 — продолжение приходит отдельным пакетом с next_page_token.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:939-944 — токен возможен и на полной последней странице.
func (c *Conn) ListCameras(ctx context.Context, pageSize int32) ([]Camera, error) {
	client := domainpb.NewDomainServiceClient(c.cc)
	cameras := make([]Camera, 0)
	seen := make(map[string]bool)
	pageToken := ""
	for page := 0; page < maxCameraPages; page++ {
		pageCtx, cancel := context.WithTimeout(ctx, c.timeout)
		stream, err := client.ListCameras(pageCtx, &domainpb.ListCamerasRequest{PageToken: pageToken, PageSize: pageSize})
		if err != nil {
			cancel()
			return nil, ToProblem(err)
		}
		nextToken := ""
		for {
			resp, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				cancel()
				return nil, ToProblem(err)
			}
			for _, item := range resp.GetItems() {
				accessPoint := item.GetAccessPoint()
				if seen[accessPoint] {
					continue
				}
				seen[accessPoint] = true
				cameras = append(cameras, Camera{
					AccessPoint: accessPoint,
					DeviceID:    item.GetDeviceId(),
					DisplayName: item.GetDisplayName(),
					DisplayID:   item.GetDisplayId(),
					IPAddress:   item.GetIpAddress(),
					Port:        item.GetPort(),
					Vendor:      item.GetVendor(),
					Model:       item.GetModel(),
					GroupIDs:    append([]string(nil), item.GetGroupIds()...),
					Enabled:     item.GetEnabled(),
				})
			}
			if resp.GetNextPageToken() != "" {
				nextToken = resp.GetNextPageToken()
			}
		}
		cancel()
		if nextToken == "" {
			return cameras, nil
		}
		pageToken = nextToken
	}
	return nil, ToProblem(errors.New("ngp: ListCameras превысил предел страниц"))
}
