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
	Activated   bool
	Streams     []VideoStream
	Detectors   []Detector
	Telemetry   bool
}

// VideoStream — поток видеоканала из ListCameras.
// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:635-644
type VideoStream struct {
	AccessPoint string
	DisplayName string
	DisplayID   string
	Enabled     bool
	FPS         int32
}

// Detector — детектор камеры из ListCameras; Groups — имена EDetectorsGroup.
// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:255-268
type Detector struct {
	AccessPoint string
	DisplayName string
	DisplayID   string
	Type        string
	Enabled     bool
	Groups      []string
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
		// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:2145-2151 — потоки, детекторы и Telemetry только в VIEW_MODE_FULL;
		// по умолчанию VIEW_MODE_NO_CHILD_OBJECTS (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:482).
		stream, err := client.ListCameras(pageCtx, &domainpb.ListCamerasRequest{
			PageToken: pageToken, PageSize: pageSize, View: domainpb.EViewMode_VIEW_MODE_FULL,
		})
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
				cameras = append(cameras, convertCamera(item))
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

func convertCamera(item *domainpb.Camera) Camera {
	camera := Camera{
		AccessPoint: item.GetAccessPoint(),
		DeviceID:    item.GetDeviceId(),
		DisplayName: item.GetDisplayName(),
		DisplayID:   item.GetDisplayId(),
		IPAddress:   item.GetIpAddress(),
		Port:        item.GetPort(),
		Vendor:      item.GetVendor(),
		Model:       item.GetModel(),
		GroupIDs:    append([]string(nil), item.GetGroupIds()...),
		Enabled:     item.GetEnabled(),
		Activated:   item.GetIsActivated(),
		Telemetry:   len(item.GetPtzs()) > 0,
	}
	for _, stream := range item.GetVideoStreams() {
		camera.Streams = append(camera.Streams, VideoStream{
			AccessPoint: stream.GetStreamAcessPoint(),
			DisplayName: stream.GetDisplayName(),
			DisplayID:   stream.GetDisplayId(),
			Enabled:     stream.GetEnabled(),
			FPS:         stream.GetFps(),
		})
	}
	for _, detector := range item.GetDetectors() {
		converted := Detector{
			AccessPoint: detector.GetAccessPoint(),
			DisplayName: detector.GetDisplayName(),
			DisplayID:   detector.GetDisplayId(),
			Type:        detector.GetType(),
			Enabled:     detector.GetEnabled(),
		}
		for _, group := range detector.GetGroups() {
			converted.Groups = append(converted.Groups, group.String())
		}
		camera.Detectors = append(camera.Detectors, converted)
	}
	return camera
}
