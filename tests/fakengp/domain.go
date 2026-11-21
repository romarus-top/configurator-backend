package fakengp

import (
	"encoding/base64"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// ListCameras возвращает страницу камер и, если есть продолжение, отдельный пакет с курсором.
// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:124-153
func (s *Server) ListCameras(req *domainpb.ListCamerasRequest, stream domainpb.DomainService_ListCamerasServer) error {
	position := ""
	if req.GetPageToken() != "" {
		var ok bool
		position, ok = decodeCameraPageToken(req.GetPageToken())
		if !ok {
			// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:69-74
			return status.Error(codes.InvalidArgument, "Wrong page_token.")
		}
	}

	type cameraPageEntry struct {
		camera   *Camera
		groupIDs []string
	}

	s.mu.Lock()
	cameras := make([]cameraPageEntry, 0)
	var memberships map[string][]string
	detectorsByCamera := map[string][]Detector{}
	if s.store != nil {
		memberships = make(map[string][]string, len(s.store.Cameras))
		for _, membership := range s.store.Memberships {
			memberships[membership.VideoAP] = append(memberships[membership.VideoAP], membership.GroupID)
		}
		cameras = make([]cameraPageEntry, 0, len(s.store.Cameras))
		if req.GetView() == domainpb.EViewMode_VIEW_MODE_FULL {
			for _, detector := range s.store.Detectors {
				detectorsByCamera[detector.CameraRef] = append(detectorsByCamera[detector.CameraRef], detector)
			}
		}
		for i := range s.store.Cameras {
			camera := &s.store.Cameras[i]
			// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:905-910 — камеры без доступа пропускаются.
			if s.store.Hidden[camera.VideoAP] {
				continue
			}
			// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:124-130 — недоступный узел молча выпадает.
			if s.nodeUnavailable(camera.NodeUID) {
				continue
			}
			entry := cameraPageEntry{camera: camera}
			if len(req.GetGroupIds()) > 0 {
				entry.groupIDs = cameraGroupIDs(s.store, memberships[camera.VideoAP])
				// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:912-927 — достаточно одной общей группы.
				if !matchesCameraGroups(entry.groupIDs, req.GetGroupIds()) {
					continue
				}
			}
			cameras = append(cameras, entry)
		}
	}

	// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:892-895 — обход CamerasSorted.
	less := func(i, j int) bool { return cameras[i].camera.VideoAP < cameras[j].camera.VideoAP }
	if !sort.SliceIsSorted(cameras, less) {
		sort.Slice(cameras, less)
	}
	start := 0
	if position != "" {
		start = sort.Search(len(cameras), func(i int) bool { return cameras[i].camera.VideoAP >= position })
		if start == len(cameras) || cameras[start].camera.VideoAP != position {
			// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:753-772 — исчезнувшая позиция даёт пустую страницу.
			s.mu.Unlock()
			return nil
		}
		start++
	}

	pageSize := int(req.GetPageSize())
	if pageSize <= 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:194-196
		pageSize = 1000
	}
	end := start + pageSize
	if end > len(cameras) {
		end = len(cameras)
	}
	items := make([]*domainpb.Camera, 0, end-start)
	for _, entry := range cameras[start:end] {
		groupIDs := entry.groupIDs
		if groupIDs == nil {
			groupIDs = cameraGroupIDs(s.store, memberships[entry.camera.VideoAP])
		}
		items = append(items, makeDomainCamera(
			*entry.camera, groupIDs, detectorsByCamera[entry.camera.VideoAP], req.GetView() == domainpb.EViewMode_VIEW_MODE_FULL,
			s.opts.NoCameraFullAccess,
		))
	}
	lastAccessPoint := ""
	if end > start {
		lastAccessPoint = cameras[end-1].camera.VideoAP
	}
	s.mu.Unlock()
	if start < end {
		if err := stream.Send(&domainpb.ListCamerasResponse{Items: items}); err != nil {
			return err
		}
	}
	if end > start && end-start == pageSize {
		// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:939-944 — токен ставится на полной странице, даже последней.
		token, err := encodeCameraPageToken(lastAccessPoint)
		if err != nil {
			return status.Error(codes.Internal, "fakengp: не удалось закодировать page_token")
		}
		if err := stream.Send(&domainpb.ListCamerasResponse{NextPageToken: token}); err != nil {
			return err
		}
	}
	return nil
}

// BatchGetCameras возвращает запрошенные точки доступа; по умолчанию вид FULL.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:1469-1516 и
// ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/domain/Domain.proto:659-684.
func (s *Server) BatchGetCameras(req *domainpb.BatchGetCamerasRequest, stream domainpb.DomainService_BatchGetCamerasServer) error {
	if len(req.GetItems()) == 0 {
		return nil
	}
	s.mu.Lock()
	resp := &domainpb.BatchGetCamerasResponse{}
	if s.store != nil {
		memberships := make(map[string][]string, len(s.store.Cameras))
		for _, membership := range s.store.Memberships {
			memberships[membership.VideoAP] = append(memberships[membership.VideoAP], membership.GroupID)
		}
		detectorsByCamera := map[string][]Detector{}
		for _, detector := range s.store.Detectors {
			detectorsByCamera[detector.CameraRef] = append(detectorsByCamera[detector.CameraRef], detector)
		}
		for _, locator := range req.GetItems() {
			accessPoint := locator.GetAccessPoint()
			found := false
			for _, camera := range s.store.Cameras {
				if camera.VideoAP != accessPoint {
					continue
				}
				found = true
				if s.store.Hidden[accessPoint] {
					resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
				} else if s.nodeUnavailable(camera.NodeUID) {
					resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
				} else {
					resp.Items = append(resp.Items, makeDomainCamera(
						camera, cameraGroupIDs(s.store, memberships[accessPoint]), detectorsByCamera[accessPoint], locator.GetView() != domainpb.ResourceLocator_BASIC,
						s.opts.NoCameraFullAccess,
					))
				}
				break
			}
			if !found {
				// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:1490-1502 — скрытая или неизвестная камера идёт в not_found_objects.
				resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			}
		}
	}
	s.mu.Unlock()
	if len(resp.GetItems())+len(resp.GetNotFoundObjects())+len(resp.GetUnreachableObjects()) == 0 {
		return nil
	}
	return stream.Send(resp)
}

// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:121-139, :252-258
func makeDomainCamera(camera Camera, groupIDs []string, detectors []Detector, full, noFullAccess bool) *domainpb.Camera {
	displayID := decoratedCameraDisplayID(camera)
	ipAddress, _ := camera.Props["ip"].(string)
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	cameraAccess := securitypb.ECameraAccess_CAMERA_ACCESS_FULL
	if noFullAccess {
		// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:892-910,2131-2143 — доступ текущей сессии попадает в Camera.camera_access.
		cameraAccess = securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING
	}
	result := &domainpb.Camera{
		AccessPoint:  camera.VideoAP,
		DeviceId:     camera.DeviceUID,
		DisplayName:  camera.Name,
		DisplayId:    displayID,
		CameraAccess: cameraAccess,
		IpAddress:    ipAddress,
		Port:         port(camera.Props),
		Vendor:       vendor,
		Model:        model,
		Enabled:      enabled(camera.Props),
		GroupIds:     groupIDs,
		// UNVERIFIED: связь берётся из status.link набора; соответствие начального is_activated проверяется в П3-4.
		IsActivated: camera.Link == "online",
	}
	if !full {
		// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:2145-2151 — дети добавляются только в VIEW_MODE_FULL.
		return result
	}
	for _, stream := range camera.Streams {
		displayID, _ := stream.Props["streamId"].(string)
		// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:635-644 — поля VideoStreaming.
		result.VideoStreams = append(result.VideoStreams, &domainpb.VideoStreaming{
			StreamAcessPoint: streamAccessPoint(camera, stream),
			Enabled:          stream.Enabled,
			DisplayName:      stream.Name,
			DisplayId:        displayID,
			Fps:              stream.FPS,
		})
	}
	if camera.Telemetry {
		result.Ptzs = append(result.Ptzs, &domainpb.Telemetry{Enabled: enabled(camera.Props)})
	}
	for _, detector := range detectors {
		kind, _ := detector.Props["detectorKind"].(string)
		item := &domainpb.Detector{
			AccessPoint: detectorAccessPoint(detector),
			DisplayName: detector.Name,
			DisplayId:   detector.UID,
			Type:        kind,
			Enabled:     enabled(detector.Props),
		}
		// NGP: ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:153-178 — группы детекторов.
		for _, group := range detector.Groups {
			if value, ok := eventspb.EDetectorsGroup_value[group]; ok {
				item.Groups = append(item.Groups, eventspb.EDetectorsGroup(value))
			}
		}
		result.Detectors = append(result.Detectors, item)
	}
	return result
}

func cameraGroupIDs(st *Store, memberships []string) []string {
	existing := map[string]bool{defaultGroupID: true}
	for _, folder := range st.Folders {
		existing[folder.UID] = true
	}
	seen := make(map[string]bool, len(memberships)+1)
	groupIDs := make([]string, 0, len(memberships)+1)
	for _, groupID := range memberships {
		// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:252-258 — удалённые группы скрываются, сырое членство остаётся.
		if existing[groupID] && !seen[groupID] {
			seen[groupID] = true
			groupIDs = append(groupIDs, groupID)
		}
	}
	// NGP: ../ngp.axxon/BL/NativeBL/GroupManager.cpp:88-89 — Default есть у каждой камеры.
	if !seen[defaultGroupID] {
		groupIDs = append(groupIDs, defaultGroupID)
	}
	sort.Strings(groupIDs)
	return groupIDs
}

func matchesCameraGroups(cameraGroups, requested []string) bool {
	if len(requested) == 0 {
		return true
	}
	membership := make(map[string]bool, len(cameraGroups))
	for _, groupID := range cameraGroups {
		membership[groupID] = true
	}
	for _, groupID := range requested {
		if membership[groupID] {
			return true
		}
	}
	return false
}

// NGP: ../ngp.axxon/BL/NativeBL/ListPagination.cpp:10-30
func encodeCameraPageToken(accessPoint string) (string, error) {
	payload, err := proto.Marshal(wrapperspb.String(accessPoint))
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func decodeCameraPageToken(token string) (string, bool) {
	payload, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil {
		return "", false
	}
	value := &wrapperspb.StringValue{}
	if err := proto.Unmarshal(payload, value); err != nil {
		return "", false
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ListPagination.cpp:22-31 — пустое значение после разбора допустимо.
	return value.GetValue(), true
}
