package ngp

import (
	"context"
	"errors"
	"io"
	"strings"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

const maxCameraPages = 10000

// CameraArchiveBinding — признаки привязки, которые есть только в доменной камере.
type CameraArchiveBinding struct {
	StorageUID string
	IsDefault  bool
	Replica    bool
	Origin     string
}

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
	// TelemetryAccessPoint — точка TelemetryControl для TelemetryService; Enabled — выключатель PTZ.
	TelemetryAccessPoint string
	TelemetryEnabled     bool
	PresetMax            int32
	// DefaultArchive — StorageUID привязки с is_default; NGP отдаёт признак только в доменной камере.
	DefaultArchive  string
	ArchiveBindings []CameraArchiveBinding
	// Access — Camera.camera_access текущей сессии (ECameraAccess); запись требует CameraAccessFull.
	// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:892-910, :2131-2143
	Access int32
}

// VideoStream — поток видеоканала из ListCameras.
// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:637-646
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
	return c.listCameras(ctx, pageSize, nil)
}

// ListCamerasByGroups читает FULL-камер, входящих хотя бы в одну из groups, со всеми страницами.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:912-927 — достаточно одной общей группы.
func (c *Conn) ListCamerasByGroups(ctx context.Context, groups []string, pageSize int32) ([]Camera, error) {
	return c.listCameras(ctx, pageSize, groups)
}

func (c *Conn) listCameras(ctx context.Context, pageSize int32, groups []string) ([]Camera, error) {
	client := domainpb.NewDomainServiceClient(c.cc)
	cameras := make([]Camera, 0)
	seen := make(map[string]bool)
	pageToken := ""
	for page := 0; page < maxCameraPages; page++ {
		pageCtx, cancel := context.WithTimeout(ctx, c.timeout)
		// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:2145-2151 — потоки, детекторы и Telemetry только в VIEW_MODE_FULL;
		// по умолчанию VIEW_MODE_NO_CHILD_OBJECTS (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:482).
		stream, err := client.ListCameras(pageCtx, &domainpb.ListCamerasRequest{
			PageToken: pageToken, PageSize: pageSize, View: domainpb.EViewMode_VIEW_MODE_FULL, GroupIds: groups,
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

// GetCamerasByComponents находит полные камеры по точкам доступа их компонентов.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:975-1008 — поиск идёт по обратным связям компонентов.
func (c *Conn) GetCamerasByComponents(ctx context.Context, accessPoints []string) (cameras []Camera, notFound, unreachable []string, err error) {
	if len(accessPoints) == 0 {
		return nil, nil, nil, nil
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	items := make([]*domainpb.ResourceLocator, 0, len(accessPoints))
	for _, ap := range accessPoints {
		items = append(items, &domainpb.ResourceLocator{AccessPoint: ap})
	}
	stream, err := domainpb.NewDomainServiceClient(c.cc).GetCamerasByComponents(callCtx, &domainpb.GetCamerasByComponentsRequest{Items: items})
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	for {
		resp, recvErr := stream.Recv()
		if errors.Is(recvErr, io.EOF) {
			return cameras, notFound, unreachable, nil
		}
		if recvErr != nil {
			return nil, nil, nil, ToProblem(recvErr)
		}
		for _, item := range resp.GetItems() {
			cameras = append(cameras, convertCamera(item))
		}
		notFound = append(notFound, resp.GetNotFoundObjects()...)
		unreachable = append(unreachable, resp.GetUnreachableObjects()...)
	}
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
		Access:      int32(item.GetCameraAccess()),
	}
	if len(item.GetPtzs()) > 0 {
		camera.TelemetryAccessPoint = item.GetPtzs()[0].GetAccessPoint()
		camera.TelemetryEnabled = item.GetPtzs()[0].GetEnabled()
		camera.PresetMax = item.GetPtzs()[0].GetCapabilities().GetMaximumPresetCount()
	}
	for _, binding := range item.GetArchiveBindings() {
		storageUID := strings.TrimSuffix(binding.GetStorage(), "/MultimediaStorage")
		camera.ArchiveBindings = append(camera.ArchiveBindings, CameraArchiveBinding{
			StorageUID: storageUID, IsDefault: binding.GetIsDefault(), Replica: binding.GetHasReplicaSources(),
			Origin: binding.GetOriginStorage().GetValue(),
		})
		if binding.GetIsDefault() {
			camera.DefaultArchive = storageUID
		}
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

// GroupIDs читает фактический состав папок одной камеры через BatchGetCameras.
// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:250-260 — GroupIds переносится в Camera.group_ids.
func (c *Conn) GroupIDs(ctx context.Context, uid string) ([]string, error) {
	cameras, notFound, unreachable, err := c.BatchGetCameras(ctx, []string{uid})
	if err != nil {
		return nil, err
	}
	if len(cameras) == 1 && len(notFound) == 0 && len(unreachable) == 0 {
		return append([]string(nil), cameras[0].GroupIDs...), nil
	}
	if len(unreachable) > 0 {
		return nil, ToProblem(status.Error(codes.Unavailable, "владелец камеры недоступен"))
	}
	return nil, ToProblem(status.Error(codes.NotFound, "камера не найдена"))
}

// CameraAccessFull — ECameraAccess.CAMERA_ACCESS_FULL: право на запись камеры.
// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/security/ObjectsPermissions.proto:37-42
const CameraAccessFull = int32(securitypb.ECameraAccess_CAMERA_ACCESS_FULL)

const (
	CameraAccessOnlyArchive = int32(securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE)
	CameraAccessMonitoring  = int32(securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
)

// BatchGetCameras читает камеры по точкам доступа в виде FULL — свежее чтение одной камеры для записи
// (ADR-008, шаги 2 и 8) без обхода всех страниц ListCameras. Скрытая или неизвестная камера —
// в notFound, камера выпавшего узла — в unreachable; это не ошибка RPC.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:1469-1516; вид по умолчанию FULL —
// ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:659-663.
func (c *Conn) BatchGetCameras(ctx context.Context, accessPoints []string) (cameras []Camera, notFound, unreachable []string, err error) {
	if len(accessPoints) == 0 {
		return nil, nil, nil, nil
	}
	client := domainpb.NewDomainServiceClient(c.cc)
	req := &domainpb.BatchGetCamerasRequest{Items: make([]*domainpb.ResourceLocator, 0, len(accessPoints))}
	for _, ap := range accessPoints {
		req.Items = append(req.Items, &domainpb.ResourceLocator{AccessPoint: ap})
	}
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	stream, err := client.BatchGetCameras(callCtx, req)
	if err != nil {
		return nil, nil, nil, ToProblem(err)
	}
	seen := make(map[string]bool, len(accessPoints))
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return cameras, notFound, unreachable, nil
		}
		if err != nil {
			return nil, nil, nil, ToProblem(err)
		}
		for _, item := range resp.GetItems() {
			if seen[item.GetAccessPoint()] {
				continue
			}
			seen[item.GetAccessPoint()] = true
			cameras = append(cameras, convertCamera(item))
		}
		notFound = append(notFound, resp.GetNotFoundObjects()...)
		unreachable = append(unreachable, resp.GetUnreachableObjects()...)
	}
}

// SetCameraName раскладывает имя камеры по свойствам VideoChannel и DeviceIpint. У камеры с одним
// каналом имя пишется в устройство, а имя канала очищается: NGP тогда называет камеру именем
// устройства (../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170), и клиент AxxonNext видит
// то же имя в настройках оборудования (../axxonnext.ui/Src/System/ITV.System.Configuration.Controllers/
// Devices/Descriptors/CameraTypeDescriptor.cs:55). Так же камеру создаёт шаг createUnit
// (internal/opstep/creation.go, cameraCreateProperties). У многоканального устройства имя — у канала.
// Решение владельца 2026-11-24, Р-ПП-2.
func SetCameraName(channel, device map[string]any, name string, singleChannel bool) {
	if singleChannel {
		device["display_name"] = name
		channel["display_name"] = ""
		return
	}
	channel["display_name"] = name
}

// SetCameraIdentifier раскладывает номер камеры по свойствам VideoChannel и DeviceIpint (Б1-2,
// решение владельца 2026-11-30). У камеры с одним каналом номер — display_id устройства, а номер
// канала очищается: декоратор NGP тогда показывает номер устройства (../ngp.axxon/BL/NativeBL/
// FriendlyNameDecorator.cpp:35-38). Так же камеру создают шаг createUnit и сброс стенда.
// Пустой номер NGP у устройства не хранит: читается номер объекта (../ngp.axxon/BL/NativeBL/
// IpintConfiguratorHelper.cpp:2192-2195, :2232-2237). У многоканального устройства номер — у канала.
func SetCameraIdentifier(channel, device map[string]any, identifier string, singleChannel bool) {
	if singleChannel {
		device["display_id"] = identifier
		channel["display_id"] = ""
		return
	}
	channel["display_id"] = identifier
}
