package fakengp

import (
	"encoding/base64"
	"sort"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// ListCameras возвращает страницу камер и, если есть продолжение, отдельный пакет с курсором.
// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:124-153
func (s *Server) ListCameras(req *domainpb.ListCamerasRequest, stream domainpb.DomainService_ListCamerasServer) error {
	roles := s.callerRoles(stream.Context())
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
	knownGroups := map[string]bool{}
	if s.store != nil {
		knownGroups = knownCameraGroups(s.store)
		// selected — камеры с членством в запрошенной группе. NGP хранит GroupIds() у камеры
		// (../ngp.axxon/BL/NativeBL/NodeService.cpp:912-927), поэтому подделка не строит на запрос
		// карты членств и детекторов всего домена: на 250 000 камер это ~0,5 с на страницу.
		// nil — фильтра нет или он включает Default, который есть у каждой камеры.
		selected := selectedGroupCameras(s.store, knownGroups, req.GetGroupIds())
		memberships = make(map[string][]string, len(s.store.Cameras))
		for _, membership := range s.store.Memberships {
			if selected != nil && !selected[membership.VideoAP] {
				continue
			}
			memberships[membership.VideoAP] = append(memberships[membership.VideoAP], membership.GroupID)
		}
		cameras = make([]cameraPageEntry, 0, len(s.store.Cameras))
		if req.GetView() == domainpb.EViewMode_VIEW_MODE_FULL {
			for _, detector := range s.store.Detectors {
				if selected != nil && !selected[detector.CameraRef] {
					continue
				}
				detectorsByCamera[detector.CameraRef] = append(detectorsByCamera[detector.CameraRef], detector)
			}
		}
		for i := range s.store.Cameras {
			camera := &s.store.Cameras[i]
			if selected != nil && !selected[camera.VideoAP] {
				continue
			}
			// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:905-910 — камеры без доступа пропускаются.
			if s.store.Hidden[camera.VideoAP] || s.cameraAccessRoles(roles, *camera) < securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
				continue
			}
			// NGP: ../ngp.axxon/BL/NativeBL/BroadcastSearch.h:124-130 — недоступный узел молча выпадает.
			if s.nodeUnavailable(camera.NodeUID) {
				continue
			}
			entry := cameraPageEntry{camera: camera}
			if len(req.GetGroupIds()) > 0 {
				entry.groupIDs = cameraGroupIDsFromKnown(knownGroups, memberships[camera.VideoAP])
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
			groupIDs = cameraGroupIDsFromKnown(knownGroups, memberships[entry.camera.VideoAP])
		}
		items = append(items, s.makeDomainCamera(
			*entry.camera, groupIDs, detectorsByCamera[entry.camera.VideoAP], req.GetView() == domainpb.EViewMode_VIEW_MODE_FULL,
			s.cameraAccessRoles(roles, *entry.camera),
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
	roles := s.callerRoles(stream.Context())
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
				if s.store.Hidden[accessPoint] || s.cameraAccessRoles(roles, camera) < securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
					resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
				} else if s.nodeUnavailable(camera.NodeUID) {
					resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
				} else {
					resp.Items = append(resp.Items, s.makeDomainCamera(
						camera, cameraGroupIDs(s.store, memberships[accessPoint]), detectorsByCamera[accessPoint], locator.GetView() != domainpb.ResourceLocator_BASIC,
						s.cameraAccessRoles(roles, camera),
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

// GetCamerasByComponents находит камеру по каналу, потоку или детектору.
// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:975-1008 — ответ содержит FULL-камеру и not_found_objects.
func (s *Server) GetCamerasByComponents(req *domainpb.GetCamerasByComponentsRequest, stream domainpb.DomainService_GetCamerasByComponentsServer) error {
	roles := s.callerRoles(stream.Context())
	s.mu.Lock()
	resp := &domainpb.GetCamerasByComponentsResponse{}
	if s.store != nil {
		memberships := map[string][]string{}
		for _, membership := range s.store.Memberships {
			memberships[membership.VideoAP] = append(memberships[membership.VideoAP], membership.GroupID)
		}
		detectorsByCamera := map[string][]Detector{}
		for _, detector := range s.store.Detectors {
			detectorsByCamera[detector.CameraRef] = append(detectorsByCamera[detector.CameraRef], detector)
		}
		for _, locator := range req.GetItems() {
			ap := locator.GetAccessPoint()
			var found *Camera
			for i := range s.store.Cameras {
				camera := &s.store.Cameras[i]
				if camera.VideoAP == ap {
					found = camera
					break
				}
				for _, videoStream := range camera.Streams {
					if streamAccessPoint(*camera, videoStream) == ap {
						found = camera
						break
					}
				}
				if found != nil {
					break
				}
			}
			if found == nil {
				for _, detector := range s.store.Detectors {
					if detectorAccessPoint(detector) == ap {
						for i := range s.store.Cameras {
							if s.store.Cameras[i].VideoAP == detector.CameraRef {
								found = &s.store.Cameras[i]
								break
							}
						}
						break
					}
				}
			}
			if found == nil || s.store.Hidden[found.VideoAP] || s.cameraAccessRoles(roles, *found) < securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING {
				resp.NotFoundObjects = append(resp.NotFoundObjects, ap)
			} else if s.nodeUnavailable(found.NodeUID) {
				resp.UnreachableObjects = append(resp.UnreachableObjects, ap)
			} else {
				resp.Items = append(resp.Items, s.makeDomainCamera(*found, cameraGroupIDs(s.store, memberships[found.VideoAP]),
					detectorsByCamera[found.VideoAP], true, s.cameraAccessRoles(roles, *found)))
			}
		}
	}
	s.mu.Unlock()
	if len(resp.GetItems())+len(resp.GetNotFoundObjects())+len(resp.GetUnreachableObjects()) == 0 {
		return nil
	}
	return stream.Send(resp)
}

// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:123-141, :252-258
func (s *Server) makeDomainCamera(camera Camera, groupIDs []string, detectors []Detector, full bool, cameraAccess securitypb.ECameraAccess) *domainpb.Camera {
	displayID := decoratedCameraDisplayID(camera)
	ipAddress, _ := camera.Props["ip"].(string)
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	// NGP: ../ngp.axxon/BL/NativeBL/NodeService.cpp:892-910,2131-2143 — доступ текущей сессии попадает в Camera.camera_access.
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
	// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:123-141 — FULL содержит архивные привязки и дорожки.
	result.ArchiveBindings = s.makeDomainArchiveBindings(camera)
	for _, stream := range camera.Streams {
		displayID, _ := stream.Props["streamId"].(string)
		// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:637-646 — поля VideoStreaming.
		result.VideoStreams = append(result.VideoStreams, &domainpb.VideoStreaming{
			StreamAcessPoint: streamAccessPoint(camera, stream),
			Enabled:          stream.Enabled,
			DisplayName:      stream.Name,
			DisplayId:        displayID,
			Fps:              stream.FPS,
		})
	}
	if camera.Telemetry {
		// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:520-530;
		// точка — IpintConfiguratorHelper.cpp:1811-1814.
		presetMax, _ := camera.Props["presetMax"].(float64)
		result.Ptzs = append(result.Ptzs, &domainpb.Telemetry{
			AccessPoint: camera.DeviceUID + "/TelemetryControl.0", Enabled: enabled(camera.Props),
			Capabilities: &domainpb.TelemetryCapabilities{MaximumPresetCount: int32(presetMax)},
		})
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
	return cameraGroupIDsFromKnown(knownCameraGroups(st), memberships)
}

// selectedGroupCameras отбирает камеры, у которых есть членство в одной из существующих групп requested.
func selectedGroupCameras(st *Store, known map[string]bool, requested []string) map[string]bool {
	if len(requested) == 0 {
		return nil
	}
	wanted := make(map[string]bool, len(requested))
	for _, groupID := range requested {
		if groupID == defaultGroupID {
			return nil
		}
		if known[groupID] {
			wanted[groupID] = true
		}
	}
	selected := map[string]bool{}
	for _, membership := range st.Memberships {
		if wanted[membership.GroupID] {
			selected[membership.VideoAP] = true
		}
	}
	return selected
}

func knownCameraGroups(st *Store) map[string]bool {
	existing := map[string]bool{defaultGroupID: true}
	for _, folder := range st.Folders {
		existing[folder.UID] = true
	}
	return existing
}

func cameraGroupIDsFromKnown(existing map[string]bool, memberships []string) []string {
	seen := make(map[string]bool, len(memberships)+1)
	groupIDs := make([]string, 0, len(memberships)+1)
	for _, groupID := range memberships {
		// NGP: ../ngp.axxon/BL/NativeBL/ComponentConverter.cpp:254-260 — удалённые группы скрываются, сырое членство остаётся.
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
