package fakengp

import (
	"context"
	"fmt"
	"math"
	"strings"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	primitivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

const rootUID = "root"

// ListUnits с пустым списком возвращает корень root.
func (s *Server) ListUnits(_ context.Context, req *configpb.ListUnitsRequest) (*configpb.ListUnitsResponse, error) {
	uids := req.GetUnitUids()
	if len(uids) == 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:557-558
		uids = []string{rootUID}
	}
	// ChangeConfig меняет карты хранилища на месте под s.mu: обход держит блокировку до конца.
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store
	resp := &configpb.ListUnitsResponse{}
	seen := map[string]bool{} // повтор uid в ответе не нужен: NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1756
	for _, uid := range uids {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		if uid == rootUID {
			resp.Units = append(resp.Units, s.rootUnit(st))
			continue
		}
		if s.unreachableUID(st, uid) {
			// Н-5: объект неизвестного или недоступного узла возвращается отдельно, статус gRPC остаётся OK.
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:536-544
			resp.UnreachableObjects = append(resp.UnreachableObjects, uid)
			continue
		}
		if u := s.lookup(st, uid, req.GetDisplayMode()); u != nil {
			resp.Units = append(resp.Units, u)
			continue
		}
		if unsupportedDirectUID(st, uid) {
			// UNVERIFIED: видеоканал VideoAP и ArchiveContext намеренно не отдаются по uid; проверить на стенде.
			resp.NotFoundObjects = append(resp.NotFoundObjects, uid)
			continue
		}
		// Н-5: несуществующий объект живого узла уходит в not_found_objects.
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:609-613
		resp.NotFoundObjects = append(resp.NotFoundObjects, uid)
	}
	return resp, nil
}

// ListUnitsStream отдаёт тот же снимок, что ListUnits, порциями верхних объектов.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1776-1805 — потоковая форма ListUnits.
func (s *Server) ListUnitsStream(req *configpb.ListUnitsStreamRequest, stream configpb.ConfigurationService_ListUnitsStreamServer) error {
	resp, err := s.ListUnits(stream.Context(), &configpb.ListUnitsRequest{
		UnitUids: req.GetUnitUids(), DisplayMode: req.GetDisplayMode(),
	})
	if err != nil {
		return err
	}
	portionSize := int(req.GetPortionSize())
	if portionSize <= 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/Chunker.h:18-72 — порция по умолчанию содержит 100 верхних объектов.
		portionSize = 100
	}
	for start := 0; start < len(resp.GetUnits()) || start == 0; start += portionSize {
		end := min(start+portionSize, len(resp.GetUnits()))
		part := &configpb.ListUnitsResponse{Units: resp.GetUnits()[start:end]}
		if start == 0 {
			part.NotFoundObjects = resp.GetNotFoundObjects()
			part.UnreachableObjects = resp.GetUnreachableObjects()
		}
		if err := stream.Send(part); err != nil {
			return err
		}
		if end == len(resp.GetUnits()) {
			break
		}
	}
	return nil
}

// ListUnitsByAccessPoints отдаёт видеоканалы по точкам доступа камер.
func (s *Server) ListUnitsByAccessPoints(_ context.Context, req *configpb.ListUnitsByAccessPointsRequest) (*configpb.ListUnitsResponse, error) {
	// ChangeConfig меняет карты хранилища на месте под s.mu: обход держит блокировку до конца.
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.store
	noDeviceSetup := s.opts.NoDeviceSetup
	resp := &configpb.ListUnitsResponse{}
	seen := map[string]bool{}
	for _, accessPoint := range req.GetAccessPoints() {
		if seen[accessPoint] {
			continue
		}
		seen[accessPoint] = true
		if noDeviceSetup {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:175-178,
			// ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1942-1945 — без права точка доступа в not_found_objects.
			resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			continue
		}
		var found *Camera
		if st != nil {
			for i := range st.Cameras {
				if st.Cameras[i].VideoAP == accessPoint && st.Cameras[i].NodeUID != "" && !st.Hidden[accessPoint] {
					found = &st.Cameras[i]
					break
				}
			}
		}
		if found == nil {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:180-192 — незнакомая точка доступа отклоняется.
			resp.NotFoundObjects = append(resp.NotFoundObjects, accessPoint)
			continue
		}
		if s.unreachableUID(st, found.DeviceUID) {
			resp.UnreachableObjects = append(resp.UnreachableObjects, accessPoint)
			continue
		}
		resp.Units = append(resp.Units, videoChannelUnit(*found, false, req.GetDisplayMode()))
	}
	return resp, nil
}

// ListUnitsByAccessPointsStream отдаёт видеоканалы порциями по точкам доступа.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:1776-1805 — потоковая форма и порции верхних объектов.
func (s *Server) ListUnitsByAccessPointsStream(req *configpb.ListUnitsByAccessPointsStreamRequest, stream configpb.ConfigurationService_ListUnitsByAccessPointsStreamServer) error {
	resp, err := s.ListUnitsByAccessPoints(stream.Context(), &configpb.ListUnitsByAccessPointsRequest{
		AccessPoints: req.GetAccessPoints(), DisplayMode: req.GetDisplayMode(),
	})
	if err != nil {
		return err
	}
	portionSize := int(req.GetPortionSize())
	if portionSize <= 0 {
		portionSize = 100
	}
	for start := 0; start < len(resp.GetUnits()) || start == 0; start += portionSize {
		end := min(start+portionSize, len(resp.GetUnits()))
		part := &configpb.ListUnitsResponse{Units: resp.GetUnits()[start:end]}
		if start == 0 {
			part.NotFoundObjects = resp.GetNotFoundObjects()
			part.UnreachableObjects = resp.GetUnreachableObjects()
		}
		if err := stream.Send(part); err != nil {
			return err
		}
		if end == len(resp.GetUnits()) {
			break
		}
	}
	return nil
}

func withProperties(mode int32) bool {
	// NGP: ../ngp.axxon/BL/NativeBL/UnitConfigurator.cpp:29-43
	return mode == 0 || mode&int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES) != 0 ||
		mode&int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTY_RANGES) != 0
}

func withSubunits(mode int32) bool {
	// NGP: ../ngp.axxon/BL/NativeBL/UnitConfigurator.cpp:45-51
	return mode == 0 || mode&int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS) != 0
}

func (s *Server) unreachableUID(st *Store, uid string) bool {
	if node, ok := objectNodeUID(st, uid); ok {
		return node != "" && s.nodeUnavailable(node)
	}

	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:519-544 — неизвестный узел маршрутизации даёт unreachable.
	rest, ok := strings.CutPrefix(uid, "hosts/")
	if !ok {
		return false
	}
	node, _, _ := strings.Cut(rest, "/")
	if node == "" {
		return false
	}
	if s.nodeUnavailable(node) {
		return true
	}
	if st == nil {
		for _, known := range s.opts.Nodes {
			if node == known {
				return false
			}
		}
		return true
	}
	for _, unit := range st.Units {
		if unit.Kind == "server" && unit.UID == node && unit.Props["allocated"] == true {
			return false
		}
	}
	return true
}

func (s *Server) nodeUnavailable(nodeUID string) bool {
	for _, unavailable := range s.opts.UnavailableNodes {
		if nodeUID == unavailable {
			return true
		}
	}
	s.control.mu.Lock()
	offline := s.control.offlineNodes[nodeUID]
	s.control.mu.Unlock()
	return offline
}

func objectNodeUID(st *Store, uid string) (string, bool) {
	if st == nil {
		return "", false
	}
	if unit, ok := st.byUID[uid]; ok && unit.Kind == "server" {
		return unit.UID, true
	}
	for _, camera := range st.Cameras {
		if camera.DeviceUID == uid || camera.VideoAP == uid || videoChannelUID(camera) == uid ||
			(camera.MicrophoneName != "" && microphoneUID(camera) == uid) {
			return camera.NodeUID, true
		}
	}
	for _, storage := range st.Storages {
		if storage.UID == uid {
			return storage.NodeUID, true
		}
	}
	for _, volume := range st.Volumes {
		if volume.UID == uid {
			return storageNodeUID(st, volume.StorageUID)
		}
	}
	for _, binding := range st.Bindings {
		if archiveContextUID(binding.StorageUID, binding.CameraRef) == uid {
			return storageNodeUID(st, binding.StorageUID)
		}
	}
	for _, detector := range st.Detectors {
		if detector.UID == uid {
			return detector.NodeUID, true
		}
	}
	return "", false
}

func storageNodeUID(st *Store, storageUID string) (string, bool) {
	for _, storage := range st.Storages {
		if storage.UID == storageUID {
			return storage.NodeUID, true
		}
	}
	return "", false
}

func unsupportedDirectUID(st *Store, uid string) bool {
	if st == nil {
		return false
	}
	for _, camera := range st.Cameras {
		if camera.VideoAP == uid {
			return true
		}
	}
	for _, binding := range st.Bindings {
		if archiveContextUID(binding.StorageUID, binding.CameraRef) == uid {
			return true
		}
	}
	return false
}

// rootUnit собирает root → домен → узлы. Маска display_mode на корень не действует (Н-1).
func (s *Server) rootUnit(st *Store) *configpb.UnitDescriptor {
	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:81-98 (поля корня)
	root := &configpb.UnitDescriptor{Uid: rootUID, DisplayId: rootUID, Type: rootUID}

	// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:208-239 (домен и узлы)
	name := s.opts.DomainName
	domainUID := ""
	if st != nil {
		if st.Domain != "" {
			name = st.Domain
		}
		for _, unit := range st.Units {
			if unit.Kind == "domain" {
				domainUID = unit.UID
				break
			}
		}
	}
	if domainUID == "" {
		domainUID = "domains/" + name
	}
	// UNVERIFIED: настоящий домен имеет uid domains/<имя>; для набора поддельный NGP использует uid домена из набора.
	dom := &configpb.UnitDescriptor{
		Type:        "Domain", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:26
		DisplayId:   name,
		Uid:         domainUID,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		// UNVERIFIED: тип свойства display_name — "string"; в C++ его даёт addStringPropLocalized, тело не читали.
		Properties: []*configpb.PropertyDescriptor{{
			Id:    "display_name",
			Type:  "string",
			Value: &configpb.PropertyDescriptor_ValueString{ValueString: name},
		}},
	}
	if st != nil {
		for _, unit := range st.Units {
			if unit.Kind == "server" && unit.Props["allocated"] == true {
				// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:233 — uid узла домена hosts/<имя>.
				node := nodeUnit("hosts/"+unit.UID, unit.Name, true)
				if s.nodeUnavailable(unit.UID) {
					// NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:227-239 — узел остаётся в домене со статусом INACTIVE.
					node.Status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
				}
				dom.Units = append(dom.Units, node)
			}
		}
	} else {
		for _, n := range s.opts.Nodes {
			node := nodeUnit("hosts/"+n, n, true)
			if s.nodeUnavailable(n) {
				node.Status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
			}
			dom.Units = append(dom.Units, node)
		}
	}
	root.Units = []*configpb.UnitDescriptor{dom}
	return root
}

func (s *Server) lookup(st *Store, uid string, mode int32) *configpb.UnitDescriptor {
	if st == nil {
		for _, n := range s.opts.Nodes {
			if uid == "hosts/"+n {
				node := nodeUnit(uid, n, false)
				if withProperties(mode) {
					node.Properties = []*configpb.PropertyDescriptor{stringProperty("display_name", n)}
				}
				return node
			}
		}
		return nil
	}
	if unit, ok := st.byUID[uid]; ok && unit.Kind == "server" {
		// UNVERIFIED: свободный узел (allocated=false) отдаём как Node без детей; ответ NativeBL на такой uid не проверен.
		return nodeFromStore(st, unit, mode)
	}
	if nodeName, ok := strings.CutPrefix(uid, "hosts/"); ok && !strings.Contains(nodeName, "/") {
		if unit, exists := st.byUID[nodeName]; exists && unit.Kind == "server" {
			return nodeFromStore(st, unit, mode)
		}
	}
	for _, camera := range st.Cameras {
		if camera.DeviceUID == uid && camera.NodeUID != "" {
			unit := cameraUnit(camera, false, withProperties(mode), st.Hidden[camera.VideoAP])
			if withSubunits(mode) && !st.Hidden[camera.VideoAP] {
				for _, channel := range st.Cameras {
					if channel.DeviceUID == uid && channel.NodeUID != "" && !st.Hidden[channel.VideoAP] {
						// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:620-621, :839-853 — канал устройства укорочен.
						unit.Units = append(unit.Units, videoChannelUnit(channel, true, mode))
					}
				}
			}
			return unit
		}
		if videoChannelUID(camera) == uid && camera.NodeUID != "" {
			unit := videoChannelUnit(camera, false, mode)
			addDetectorUnits(st, unit, camera, mode)
			return unit
		}
		if microphoneUID(camera) == uid && camera.MicrophoneName != "" && camera.NodeUID != "" {
			return microphoneUnit(camera)
		}
	}
	for _, storage := range st.Storages {
		if storage.UID == uid {
			return storageFromStore(st, storage, mode)
		}
	}
	for _, volume := range st.Volumes {
		if volume.UID == uid {
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:880-891, :2018-2042 — ArchiveConfigurator обслуживает uid тома.
			return volumeUnit(volume, withProperties(mode))
		}
	}
	for _, detector := range st.Detectors {
		if detector.UID == uid {
			// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:689-704, :736-810 — DetectorConfigurator обслуживает uid детектора.
			unit := detectorUnit(detector, withProperties(mode))
			unit.Stripped = false
			return unit
		}
	}
	return nil
}

// nodeUnit — узел. NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:228-239
func nodeUnit(uid, name string, stripped bool) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Type:        "Node", // NGP: ../ngp.axxon/BL/NativeBL/DomainConfigurator.cpp:27
		DisplayId:   name,
		Uid:         uid,
		DisplayName: name,
		Status:      configpb.EUnitStatus_UNIT_STATUS_ACTIVE,
		Stripped:    stripped,
	}
}

func nodeFromStore(st *Store, unit Unit, mode int32) *configpb.UnitDescriptor {
	// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:130-166
	node := nodeUnit("hosts/"+unit.UID, unit.Name, false)
	if withProperties(mode) {
		node.Properties = []*configpb.PropertyDescriptor{stringProperty("display_name", unit.Name)}
	}
	if mode&int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY) != 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/NodesConfigurator.cpp:263-273,
		// ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1558-1572 и
		// ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3811-3829 — factory создания читается у узла.
		node.Factory = append(node.Factory,
			&configpb.UnitDescriptor{Type: "DeviceIpint"},
			&configpb.UnitDescriptor{Type: "MultimediaStorage", Properties: []*configpb.PropertyDescriptor{
				stringProperty("color", ""), stringProperty("storage_type", "block"),
			}},
		)
	}
	if !withSubunits(mode) {
		return node
	}
	seenDevices := map[string]bool{}
	for _, camera := range st.Cameras {
		if camera.NodeUID == unit.UID && camera.NodeUID != "" && !seenDevices[camera.DeviceUID] {
			node.Units = append(node.Units, cameraUnit(camera, true, withProperties(mode), st.Hidden[camera.VideoAP]))
			seenDevices[camera.DeviceUID] = true
		}
	}
	for _, storage := range st.Storages {
		if storage.NodeUID == unit.UID && storage.NodeUID != "" {
			node.Units = append(node.Units, storageUnit(storage, true))
		}
	}
	for _, detector := range st.Detectors {
		if detector.NodeUID == unit.UID && detector.NodeUID != "" {
			node.Units = append(node.Units, detectorUnit(detector, withProperties(mode)))
		}
	}
	return node
}

// cameraUnit — устройство DeviceIpint, а не видеоканал камеры из набора.
// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:2450-2496, :303-329
func cameraUnit(camera Camera, stripped, properties, hidden bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:         camera.DeviceUID,
		AccessPoint: camera.DeviceUID,
		Type:        "DeviceIpint",
		Stripped:    stripped,
		ConfigEtag:  camera.ConfigETag,
	}
	// UNVERIFIED: укороченное (stripped) устройство скрытой камеры остаётся обычным; на стенде не проверено.
	if hidden && !stripped {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2091-2100
		return unit
	}
	id, _ := camera.Props["identifier"].(string)
	unit.DisplayId = id
	unit.DisplayName = camera.Name
	unit.Status = enabledStatus(camera.Props)
	if !properties {
		return unit
	}
	vendor, _ := camera.Props["vendor"].(string)
	model, _ := camera.Props["model"].(string)
	address, _ := camera.Props["ip"].(string)
	unit.Properties = []*configpb.PropertyDescriptor{
		stringProperty("vendor", vendor),
		stringProperty("model", model),
		// UNVERIFIED: в наборе нет отдельного отображаемого имени модели, используем model.
		stringProperty("model_display_name", model),
		stringProperty("address", address),
		intProperty("port", port(camera.Props)),
		stringProperty("display_id", id),
		stringProperty("display_name", camera.Name),
	}
	if !stripped {
		user, ok := camera.DeviceProps["user"].(string)
		if !ok {
			// UNVERIFIED: фиксированные учётные данные по умолчанию сохранены для прежних тестов набора.
			user = "fake-camera-login"
		}
		password, ok := camera.DeviceProps["password"].(string)
		if !ok {
			password = "fake-camera-secret"
		}
		unit.Properties = append(unit.Properties,
			boolProperty("enabled", enabled(camera.Props)),
			stringProperty("user", user),
			secretStringProperty("password", password),
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:40-46,110-118 — пустой пароль включает вход по умолчанию, свойство остаётся.
			boolProperty("useDefaultAuthentication", password == ""),
		)
	}
	return unit
}

func videoChannelUID(camera Camera) string {
	// UNVERIFIED: у обычной камеры набора канал 0; второй канал нужен только fixturePatch T-01б.
	return fmt.Sprintf("%s/VideoChannel.%d", camera.DeviceUID, camera.ChannelNumber)
}

func microphoneUID(camera Camera) string {
	// UNVERIFIED: тестовый микрофон имеет индекс 0 в пакете устройства.
	return camera.DeviceUID + "/Microphone.0"
}

func rawChannelDisplayID(camera Camera) string {
	value, _ := camera.ChannelProps["display_id"].(string)
	return value
}

func decoratedCameraDisplayID(camera Camera) string {
	if value := rawChannelDisplayID(camera); value != "" {
		return value
	}
	// NGP: ../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:30-41 — одноканальная камера наследует display_id устройства.
	value, _ := camera.Props["identifier"].(string)
	return value
}

func microphoneUnit(camera Camera) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Uid:         microphoneUID(camera),
		Type:        "Microphone",
		DisplayId:   "0",
		DisplayName: camera.MicrophoneName,
		ConfigEtag:  camera.ConfigETag,
		Properties:  []*configpb.PropertyDescriptor{stringProperty("display_name", camera.MicrophoneName)},
	}
}

func streamAccessPoint(camera Camera, stream Stream) string {
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:712-714 — канал и поток в точке доступа начинаются с 0.
	return fmt.Sprintf("%s/SourceEndpoint.video:%d:%d", camera.DeviceUID, camera.ChannelNumber, stream.Number-1)
}

func videoChannelUnit(camera Camera, stripped bool, mode int32) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid: videoChannelUID(camera),
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:604-605 — access_point канала равен точке доступа камеры.
		AccessPoint: camera.VideoAP,
		Type:        "VideoChannel",
		DisplayId:   decoratedCameraDisplayID(camera),
		DisplayName: camera.Name,
		Status:      enabledStatus(camera.Props),
		Stripped:    stripped,
		ConfigEtag:  camera.ConfigETag,
	}
	if stripped {
		return unit
	}
	if withProperties(mode) {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:682 — включённость видеоканала.
		unit.Properties = append(unit.Properties,
			boolProperty("enabled", enabled(camera.Props)),
			stringProperty("display_name", camera.Name),
		)
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:644-658 — пустой сохранённый display_id не добавляется.
		if value := rawChannelDisplayID(camera); value != "" {
			unit.Properties = append(unit.Properties, stringProperty("display_id", value))
		}
	}
	if !withSubunits(mode) {
		return unit
	}
	for _, stream := range camera.Streams {
		index := stream.Number - 1
		displayID, _ := stream.Props["streamId"].(string)
		status := configpb.EUnitStatus_UNIT_STATUS_ACTIVE
		if !stream.Enabled {
			status = configpb.EUnitStatus_UNIT_STATUS_INACTIVE
		}
		child := &configpb.UnitDescriptor{
			Uid:         fmt.Sprintf("%s/Streaming.%d", unit.Uid, index),
			AccessPoint: streamAccessPoint(camera, stream),
			Type:        "Streaming",
			DisplayId:   displayID,
			DisplayName: stream.Name,
			Status:      status,
		}
		if withProperties(mode) {
			// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:54-65, :87-105, :236-242 — fps, resolution, videoCodec.
			child.Properties = []*configpb.PropertyDescriptor{
				intProperty("fps", stream.FPS),
				stringProperty("resolution", stream.Res),
				stringProperty("videoCodec", stream.Codec),
			}
		}
		unit.Units = append(unit.Units, child)
	}
	for _, mask := range camera.PrivacyMasks {
		// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:533-560,759-760 — маски читаются как дети канала.
		polygon := &primitivepb.SimplePolygon{}
		for _, point := range mask.Points {
			polygon.Points = append(polygon.Points, &primitivepb.Point{X: point[0], Y: point[1]})
		}
		unit.Units = append(unit.Units, &configpb.UnitDescriptor{
			Uid: mask.UID, Type: "PrivacyMask", ConfigEtag: camera.ConfigETag,
			Properties: []*configpb.PropertyDescriptor{
				{Id: "privacy_mask", Type: "simple_polygon", Value: &configpb.PropertyDescriptor_ValueSimplePolygon{ValueSimplePolygon: polygon}},
				intProperty("privacy_mask_type", mask.Type),
			},
		})
	}
	return unit
}

// storageUnit — укороченное или полное хранилище MultimediaStorage.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3801-3808, :909-929
func storageUnit(storage Storage, stripped bool) *configpb.UnitDescriptor {
	return &configpb.UnitDescriptor{
		Uid: storage.UID,
		// UNVERIFIED: точка доступа строится из uid хранилища набора.
		AccessPoint: storage.UID + "/MultimediaStorage",
		Type:        "MultimediaStorage",
		DisplayId:   storage.UID,
		DisplayName: storage.Name,
		Status:      enabledStatus(storage.Props),
		Stripped:    stripped,
	}
}

func storageFromStore(st *Store, storage Storage, mode int32) *configpb.UnitDescriptor {
	unit := storageUnit(storage, false)
	if withProperties(mode) {
		storageType, _ := storage.Props["storage_type"].(string)
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("display_name", storage.Name),
			boolProperty("enabled", enabled(storage.Props)),
			stringProperty("storage_type", storageType),
			intProperty("day_depth", int32Value("day_depth", storage.Props["day_depth"])),
		}
		if color, ok := storage.Props["color"].(string); ok {
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3680-3701 — color становится id хранилища.
			unit.Properties = append(unit.Properties, stringProperty("color", color))
		}
	}
	if mode&int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY) != 0 {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:2060-2082 — factory тома читается у хранилища.
		unit.Factory = append(unit.Factory, &configpb.UnitDescriptor{Type: "ArchiveVolume"})
	}
	if !withSubunits(mode) {
		return unit
	}
	for _, volume := range st.Volumes {
		if volume.StorageUID == storage.UID {
			unit.Units = append(unit.Units, volumeUnit(volume, withProperties(mode)))
		}
	}
	camerasWithNodes := make(map[string]bool)
	for _, camera := range st.Cameras {
		if camera.NodeUID != "" {
			camerasWithNodes[camera.VideoAP] = true
		}
	}
	for _, binding := range st.Bindings {
		if binding.StorageUID != storage.UID {
			continue
		}
		if !camerasWithNodes[binding.CameraRef] {
			// UNVERIFIED: у NGP устройства без узла нет, поэтому его ArchiveContext не создаём.
			continue
		}
		unit.Units = append(unit.Units, archiveContextUnit(unit, binding, withProperties(mode)))
	}
	return unit
}

// volumeUnit — том внутри полного хранилища.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1913-1934
func volumeUnit(volume Volume, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid:       volume.UID,
		Type:      "ArchiveVolume",
		DisplayId: volume.Name,
		Status:    enabledStatus(volume.Props),
	}
	// UNVERIFIED: volume_id поддельного тома — uid тома из набора.
	unit.Properties = append(unit.Properties, stringProperty("volume_id", volume.UID))
	if !properties {
		return unit
	}
	unit.Properties = append(unit.Properties, boolProperty("readonly", boolValue("readonly", volume.Props["readonly"])))
	if path, ok := volume.Props["path"].(string); ok {
		unit.Properties = append(unit.Properties, stringProperty("path", path))
	}
	if volumeType, ok := volume.Props["volume_type"].(string); ok {
		unit.Properties = append(unit.Properties, stringProperty("volume_type", volumeType))
	}
	for _, name := range []string{"disk", "mode"} {
		if value, ok := volume.Props[name].(string); ok {
			// UNVERIFIED П13-20: соответствие полей консоли disk/mode свойствам NGP и пути тома.
			unit.Properties = append(unit.Properties, stringProperty(name, value))
		}
	}
	if user, ok := volume.Props["user"].(string); ok {
		unit.Properties = append(unit.Properties, stringProperty("user", user))
	}
	if password, ok := volume.Props["password"].(string); ok {
		unit.Properties = append(unit.Properties, secretStringProperty("password", password))
	}
	return unit
}

// archiveContextUnit — привязка видеоканала к хранилищу.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:694-723
func archiveContextUnit(storage *configpb.UnitDescriptor, binding Binding, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		// UNVERIFIED: uid привязки строится из uid хранилища и видеоканала набора.
		Uid:       archiveContextUID(storage.Uid, binding.CameraRef),
		Type:      "ArchiveContext",
		DisplayId: binding.CameraRef,
		Stripped:  true,
	}
	if properties {
		unit.Properties = []*configpb.PropertyDescriptor{
			stringProperty("archive_ref", storage.AccessPoint),
			stringProperty("archive_name", storage.DisplayName),
			stringProperty("camera_ref", binding.CameraRef),
			// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:582-586 — признак постоянной записи возвращается всегда.
			boolProperty("constant_recording", boolValue("constant_recording", binding.Props["constant_recording"])),
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:587, :593 — prerecord_sec и day_depth целые;
		// :621 — streaming_id строкой. Набор задаёт их не у всех камер: нет значения — нет свойства.
		for _, name := range []string{"day_depth", "prerecord_sec"} {
			if value, ok := binding.Props[name].(float64); ok {
				unit.Properties = append(unit.Properties, intProperty(name, int32(value)))
			}
		}
		if value, ok := binding.Props["streaming_id"].(string); ok {
			unit.Properties = append(unit.Properties, stringProperty("streaming_id", value))
		}
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:622 — stream_index отдаёт DisplayId потока.
		if value, ok := binding.Props["stream_index"].(string); ok {
			unit.Properties = append(unit.Properties, stringProperty("stream_index", value))
		}
	}
	return unit
}

func archiveContextUID(storageUID, cameraRef string) string {
	return storageUID + "/ArchiveContext." + cameraRef
}

func detectorAccessPoint(detector Detector) string {
	return detector.UID + "/EventSupplier"
}

// detectorUnit — укороченный серверный детектор.
// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3066-3091, :3138-3139
func addDetectorUnits(st *Store, channel *configpb.UnitDescriptor, camera Camera, mode int32) {
	if !withSubunits(mode) {
		return
	}
	// NGP: ../ngp.axxon/BL/NativeBL/IpintListUnit.cpp:801-805 — серверные детекторы входят в детей видеоканала.
	for _, detector := range st.Detectors {
		if _, createdByChange := detector.Props["detector"]; createdByChange && detector.CameraRef == camera.VideoAP {
			channel.Units = append(channel.Units, detectorUnit(detector, withProperties(mode)))
		}
	}
}

func detectorUnit(detector Detector, properties bool) *configpb.UnitDescriptor {
	unit := &configpb.UnitDescriptor{
		Uid: detector.UID,
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3073-3078 — access_point оканчивается на /EventSupplier.
		AccessPoint: detectorAccessPoint(detector),
		Type:        "AVDetector",
		DisplayId:   detector.UID,
		DisplayName: detector.Name,
		Status:      enabledStatus(detector.Props),
		Stripped:    true,
		ConfigEtag:  detector.ConfigETag,
	}
	if properties {
		kind, _ := detector.Props["detectorKind"].(string)
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:3114 — detector_type содержит идентификатор детектора.
		// UNVERIFIED: поддельный NGP использует коды detectorKind консоли как идентификаторы NGP.
		unit.Properties = []*configpb.PropertyDescriptor{stringProperty("detector_type", kind)}
		if factory, ok := detector.Props["detector"].(string); ok {
			// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2287-2291,2531-2537 — имя и свойства factory.
			unit.Properties = append(unit.Properties,
				stringProperty("detector", factory),
				stringProperty("display_name", detector.Name),
			)
			if value, ok := detector.Props[fakeSensitivityProperty]; ok {
				unit.Properties = append(unit.Properties, intProperty(fakeSensitivityProperty, int32Value(fakeSensitivityProperty, value)))
			}
		}
		unit.Traits = []*configpb.PropertyDescriptor{stringProperty("camera_ref", detector.CameraRef)}
	}
	return unit
}

func enabled(props map[string]any) bool {
	value, exists := props["enabled"]
	if !exists {
		// UNVERIFIED: отсутствующее enabled в тестовом наборе означает включённый объект.
		return true
	}
	result, ok := value.(bool)
	if !ok {
		panic(fmt.Sprintf("fakengp: свойство enabled должно быть bool, получено %T", value))
	}
	return result
}

func enabledStatus(props map[string]any) configpb.EUnitStatus {
	if enabled(props) {
		return configpb.EUnitStatus_UNIT_STATUS_ACTIVE
	}
	return configpb.EUnitStatus_UNIT_STATUS_INACTIVE
}

func boolValue(property string, value any) bool {
	if value == nil {
		// UNVERIFIED: отсутствующее readonly в наборе означает false.
		return false
	}
	result, ok := value.(bool)
	if !ok {
		panic(fmt.Sprintf("fakengp: свойство %s должно быть bool, получено %T", property, value))
	}
	return result
}

func port(props map[string]any) int32 {
	value, exists := props["port"]
	if !exists || value == nil {
		// UNVERIFIED: отсутствующий port в наборе означает 0.
		return 0
	}
	return int32Value("port", value)
}

func int32Value(property string, value any) int32 {
	invalid := func() {
		panic(fmt.Sprintf("fakengp: свойство %s должно быть целым int32, получено %T", property, value))
	}
	var number int64
	switch value := value.(type) {
	case int:
		number = int64(value)
	case int32:
		return value
	case int64:
		number = value
	case float32:
		if float32(math.Trunc(float64(value))) != value {
			invalid()
		}
		if value < math.MinInt32 || value > math.MaxInt32 {
			panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
		}
		return int32(value)
	case float64:
		if math.Trunc(value) != value {
			invalid()
		}
		if value < math.MinInt32 || value > math.MaxInt32 {
			panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
		}
		return int32(value)
	default:
		invalid()
	}
	if number < math.MinInt32 || number > math.MaxInt32 {
		panic(fmt.Sprintf("fakengp: свойство %s вне диапазона int32", property))
	}
	return int32(number)
}

func stringProperty(id, value string) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "string",
		Value: &configpb.PropertyDescriptor_ValueString{ValueString: value},
	}
}

func secretStringProperty(id, value string) *configpb.PropertyDescriptor {
	prop := stringProperty(id, value)
	// NGP: ../ngp.axxon/BL/NativeBL/PropertyHelper.h:189-205 — атрибут secret не скрывает значение.
	prop.Attributes = []*configpb.PropertyAttribute{{
		Attribute: &configpb.PropertyAttribute_Secret{Secret: &configpb.SecretPropertyAttribute{}},
	}}
	return prop
}

func intProperty(id string, value int32) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "int32",
		Value: &configpb.PropertyDescriptor_ValueInt32{ValueInt32: value},
	}
}

func boolProperty(id string, value bool) *configpb.PropertyDescriptor {
	return &configpb.PropertyDescriptor{
		Id:    id,
		Type:  "bool",
		Value: &configpb.PropertyDescriptor_ValueBool{ValueBool: value},
	}
}
