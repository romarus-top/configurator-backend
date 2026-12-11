package fakengp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/protobuf/proto"
)

// detectorFactory — значение detector в factory AVDetector видеоканала и свойства, которые знает поддельный NGP.
type detectorFactory struct {
	kind        string // код detectorKind консоли
	sensitivity string // целое свойство чувствительности
	name        string // имя по умолчанию из каталога
}

var detectorFactories = map[string]detectorFactory{
	// Стенд П-С-137: трекер объектов SceneDescription в factory AVDetector видеоканала, свойства чувствительности
	// консоли у пары нет (docs/dev-notes/работа/stand_probe_p511lc.out.txt). Тестовой factory linecross на стенде нет (Ф-10).
	"SceneDescription": {kind: "other", name: "Трекер объектов"},
	// Стенд: factory AVDetector видеоканала (docs/dev-notes/работа/stand_probe_factory_avdetector.out.txt),
	// детектор MotionDetection с contrastSensitivity и sizeSensitivity (docs/dev-notes/работа/stand_p2_motion_props.out.txt).
	"MotionDetection": {kind: "motion", sensitivity: "contrastSensitivity", name: "Детектор движения"},
}

// subDetectorFactories — значения detector в factory AppDataDetector под трекером SceneDescription.
// Стенд П-С-137: CrossOneLine («Line crossing»), свойства factory — display_name, detector, streaming_id, input
// (docs/dev-notes/работа/stand_probe_p511lc.out.txt).
var subDetectorFactories = map[string]detectorFactory{
	"CrossOneLine": {kind: "linecross", name: "Пересечение линии"},
}

// trackerFactory — detector трекера, под которым NGP заводит AppDataDetector (NBL/DetectorConfigurator.cpp:3052-3060).
const trackerFactory = "SceneDescription"

// detectorFactory возвращает factory, если она известна и разрешена Options.DetectorFactories.
func (s *Server) detectorFactory(detector string) (detectorFactory, bool) {
	factory, ok := detectorFactories[detector]
	if !ok || !s.factoryAllowed(detector) {
		return detectorFactory{}, false
	}
	return factory, true
}

// factoryAllowed — разрешено ли значение detector Options.DetectorFactories; пустой список разрешает все.
func (s *Server) factoryAllowed(detector string) bool {
	if len(s.opts.DetectorFactories) == 0 {
		return true
	}
	for _, allowed := range s.opts.DetectorFactories {
		if allowed == detector {
			return true
		}
	}
	return false
}

type changeGroup struct {
	cameraIndex   int
	detectorIndex int
	streamIndex   int
	unitIndices   []int
	nodeUID       string
	failed        bool
}

// ChangeConfig применяет added/changed/removed и возвращает отказы объектов в теле ответа.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-206,2481-2549 — fanout и фиксация по узлам.
func (s *Server) ChangeConfig(ctx context.Context, req *configpb.ChangeConfigRequest) (*configpb.ChangeConfigResponse, error) {
	held, after := s.holdFor(holdChangeConfig)
	if held && !after {
		if err := s.waitForChangeRelease(); err != nil {
			return nil, err
		}
	}
	resp, err := s.changeConfig(ctx, req)
	if held && after && err == nil {
		err = s.waitForChangeRelease()
	}
	if err == nil && len(resp.GetFailed()) == 0 && s.consumeFailAfter("ChangeConfig") != nil {
		// fail-next с after: правка применена, а ответ — failed, как удаление хранилища, у
		// которого remove_file упал на томе-каталоге (находка Т1-4, stand_t1_volumes.out.txt:112-113).
		return changeFailure(req), nil
	}
	return resp, err
}

func (s *Server) changeConfig(ctx context.Context, req *configpb.ChangeConfigRequest) (*configpb.ChangeConfigResponse, error) {
	if forwarded, resp, err := s.forwardChangeConfig(ctx, req); forwarded {
		return resp, err
	}
	resp, err := s.changeConfigLocal(req, s.callerRoles(ctx))
	if err == nil {
		s.scheduleReplicaSync()
	}
	return resp, err
}

func (s *Server) changeConfigLocal(req *configpb.ChangeConfigRequest, callerRoles ...[]string) (*configpb.ChangeConfigResponse, error) {
	roleIDs := []string{builtinAdminRole}
	if len(callerRoles) > 0 {
		roleIDs = callerRoles[0]
	}
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:252-267 — пустой changed отбрасывается до планирования.
	req = dropEmptyChanged(req)
	resp := &configpb.ChangeConfigResponse{}
	if len(req.GetAdded()) == 0 && len(req.GetChanged()) == 0 && len(req.GetRemoved()) == 0 {
		return resp, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return changeFailure(req), nil
	}
	req, resp = s.refuseNodesLocked(req, !s.hasFeatureRoles(roleIDs, securitypb.EFeatureAccess_FEATURE_ACCESS_ARCHIVES_SETUP))

	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2695-2729 — создаются дети внешнего родителя added.
	for _, parent := range req.GetAdded() {
		if s.addCreationLocked(resp, parent, req.GetForceAddUnits()) {
			continue
		}
		if trackerIndex, ok := changeDetectorIndex(s.store, parent.GetUid()); ok {
			s.addSubDetectorsLocked(resp, parent, trackerIndex)
			continue
		}
		cameraIndex := -1
		for i := range s.store.Cameras {
			if videoChannelUID(s.store.Cameras[i]) == parent.GetUid() {
				cameraIndex = i
				break
			}
		}
		if cameraIndex < 0 {
			addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
			continue
		}
		camera := s.store.Cameras[cameraIndex]
		if s.nodeUnavailable(camera.NodeUID) {
			addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
			continue
		}
		for _, child := range parent.GetUnits() {
			if child.GetType() == "PrivacyMask" {
				s.addPrivacyMaskLocked(resp, parent, cameraIndex, child)
				continue
			}
			if child.GetType() != "AVDetector" {
				addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
				continue
			}
			factory := changeStringProperty(child, "detector")
			known, ok := s.detectorFactory(factory)
			// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2099-2104 — неизвестный detector: PrepareAddUnit
			// отвечает false, и ChangeConfig с force_add_units кладёт ребёнка в failed
			// (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2726-2733).
			if !ok {
				addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "No suitable configurator found")
				continue
			}
			name := changeStringProperty(child, "display_name")
			if name == "" {
				// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2287-2291 — пустое имя берётся из каталога.
				name = known.name
			}
			props := map[string]any{"detectorKind": known.kind}
			// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:1197-1222 — свойства factory применяются при добавлении.
			for _, property := range child.GetProperties() {
				if property.GetId() == known.sensitivity {
					if value, ok := property.GetValue().(*configpb.Property_ValueInt32); ok {
						props[known.sensitivity] = value.ValueInt32
					}
				}
			}
			resp.Added = append(resp.Added, s.addDetectorLocked(camera, factory, name, props))
		}
	}

	groups := map[string]*changeGroup{}
	var ordered []*changeGroup
	failedUnits := make([]bool, len(req.GetChanged()))
	invalidUnits := make([]bool, len(req.GetChanged()))
	for i, unit := range req.GetChanged() {
		if s.changeDomainDisplayNameLocked(unit) {
			continue
		}
		if handled, success := s.changeEmbeddedStorageLocked(unit); handled {
			// Стенд: docs/dev-notes/работа/stand_edge.out.txt:316-320,417-421,459-463 — право устройств и FULL, не archive setup.
			failedUnits[i] = !success
			continue
		}
		if s.changeStorageLocked(unit) || s.changeArchiveContextLocked(unit) || s.changeReplicationLocked(unit) || s.changeVolumeLocked(unit) {
			continue
		}
		var group *changeGroup
		if detectorIndex, ok := changeDetectorIndex(s.store, unit.GetUid()); ok {
			detector := s.store.Detectors[detectorIndex]
			group = groups[detector.UID]
			if group == nil {
				group = &changeGroup{cameraIndex: -1, detectorIndex: detectorIndex, streamIndex: -1, nodeUID: detector.NodeUID}
				groups[detector.UID] = group
				ordered = append(ordered, group)
			}
		} else if cameraIndex, ok := changeCameraIndex(s.store, unit.GetUid()); ok {
			camera := s.store.Cameras[cameraIndex]
			group = groups[camera.DeviceUID]
			if group == nil {
				group = &changeGroup{cameraIndex: cameraIndex, detectorIndex: -1, streamIndex: -1, nodeUID: camera.NodeUID}
				groups[camera.DeviceUID] = group
				ordered = append(ordered, group)
			}
		} else if streamIndex, ok := changeStreamIndex(s.store, unit.GetUid()); ok {
			stream := s.store.Cameras[streamIndex.camera]
			group = groups[stream.DeviceUID]
			if group == nil {
				group = &changeGroup{cameraIndex: streamIndex.camera, detectorIndex: -1, streamIndex: streamIndex.stream, nodeUID: stream.NodeUID}
				groups[stream.DeviceUID] = group
				ordered = append(ordered, group)
			}
			group.streamIndex = streamIndex.stream
		} else if maskCamera, _, ok := changePrivacyMaskIndex(s.store, unit.GetUid()); ok {
			// Стенд (З4-2): правка без privacy_mask — failed без кода (stand_z4_detmask.out.txt:118-121).
			if changePolygonProperty(unit) == nil {
				failedUnits[i] = true
				continue
			}
			// UNVERIFIED: правку с полигоном меньше 3 точек стенд не проверял; код — как у добавления.
			if len(changePolygonProperty(unit).GetPoints()) < 3 {
				failedUnits[i] = true
				invalidUnits[i] = true
				continue
			}
			camera := s.store.Cameras[maskCamera]
			group = groups[camera.DeviceUID]
			if group == nil {
				group = &changeGroup{cameraIndex: maskCamera, detectorIndex: -1, streamIndex: -1, nodeUID: camera.NodeUID}
				groups[camera.DeviceUID] = group
				ordered = append(ordered, group)
			}
		} else {
			failedUnits[i] = true
			continue
		}
		group.unitIndices = append(group.unitIndices, i)
	}
	for _, group := range ordered {
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-174 — отказ узла превращается в generic failed.
		cameraDenied := false
		if group.cameraIndex >= 0 {
			cameraDenied = s.cameraAccessRoles(roleIDs, s.store.Cameras[group.cameraIndex]) < securitypb.ECameraAccess_CAMERA_ACCESS_FULL
		}
		group.failed = !s.hasFeatureRoles(roleIDs, securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP) || cameraDenied || s.nodeUnavailable(group.nodeUID)
		for _, i := range group.unitIndices {
			failedUnits[i] = group.failed
		}
	}
	for _, group := range ordered {
		if group.failed {
			continue
		}
		if group.detectorIndex >= 0 {
			for _, i := range group.unitIndices {
				applyDetectorChange(&s.store.Detectors[group.detectorIndex], req.GetChanged()[i])
			}
			events := s.store.finishDetectorChange(group.detectorIndex)
			for _, event := range events {
				s.PublishEvent(event)
			}
			continue
		}
		topologyChanged := false
		for _, i := range group.unitIndices {
			unit := req.GetChanged()[i]
			if _, maskIndex, ok := changePrivacyMaskIndex(s.store, unit.GetUid()); ok {
				applyPrivacyMaskChange(&s.store.Cameras[group.cameraIndex].PrivacyMasks[maskIndex], unit)
				// Стенд: правка маски даёт CameraChangedEvent камеры (З4-1, stand_z4_detmask.out.txt:46-61).
				topologyChanged = true
				continue
			}
			// Поток — по uid элемента: в одном пакете с потоком бывают канал и устройство той же камеры.
			if ref, ok := changeStreamIndex(s.store, unit.GetUid()); ok && ref.camera == group.cameraIndex {
				applyStreamChange(s.store, group.cameraIndex, ref.stream, unit)
				continue
			}
			if applyUnitChange(s.store, group.cameraIndex, unit) {
				topologyChanged = true
			}
		}
		// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:818-855 — одна фиксация пакета даёт одну ревизию и событие.
		for _, event := range s.store.finishCameraChange(group.cameraIndex, topologyChanged) {
			s.PublishEvent(event)
		}
	}
	for i, failed := range failedUnits {
		if failed {
			code := configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN
			if invalidUnits[i] {
				code = configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT
			}
			addChangeFailure(resp, req.GetChanged()[i], code, "fanout request has failed")
		}
	}

	for _, unit := range req.GetRemoved() {
		s.recordRemovalLocked(unit)
		if s.removeCreationLocked(resp, unit) {
			continue
		}
		if cameraIndex, maskIndex, ok := changePrivacyMaskIndex(s.store, unit.GetUid()); ok {
			camera := &s.store.Cameras[cameraIndex]
			if s.nodeUnavailable(camera.NodeUID) {
				addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
				continue
			}
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:1173-1218 — удаляется параметр маски из канала.
			camera.PrivacyMasks = append(camera.PrivacyMasks[:maskIndex], camera.PrivacyMasks[maskIndex+1:]...)
			// Стенд: удаление маски даёт CameraChangedEvent камеры (З4-1, docs/dev-notes/работа/stand_z4_detmask.out.txt:144-163).
			for _, event := range s.store.finishCameraChange(cameraIndex, true) {
				s.PublishEvent(event)
			}
			continue
		}
		detectorIndex, ok := changeDetectorIndex(s.store, unit.GetUid())
		if !ok || s.nodeUnavailable(s.store.Detectors[detectorIndex].NodeUID) {
			// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-171,2012-2048 — повторное removed даёт generic failed.
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
			continue
		}
		for _, event := range s.store.removeDetector(detectorIndex) {
			s.PublishEvent(event)
		}
	}
	return resp, nil
}

// addDetectorLocked заводит детектор камеры и события и возвращает его uid.
func (s *Server) addDetectorLocked(camera Camera, factory, name string, props map[string]any) string {
	s.store.detectorSeq++
	// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2117-2124,2205-2218 — uid выдаёт сервер и возвращает в response.added.
	uid := fmt.Sprintf("hosts/%s/AVDetector.%d", camera.NodeUID, s.store.detectorSeq)
	props["detector"], props["display_name"] = factory, name
	detector := Detector{
		Unit:      Unit{UID: uid, Kind: "det", Name: name, ParentID: camera.VideoAP, Props: props},
		NodeUID:   camera.NodeUID,
		CameraRef: camera.VideoAP,
	}
	detector.ConfigETag = s.store.nextETag(uid)
	s.store.Detectors = append(s.store.Detectors, detector)
	s.store.Units = append(s.store.Units, detector.Unit)
	s.store.byUID[uid] = detector.Unit
	s.PublishEvent(newConfigChangedEvent(uid, detector.NodeUID, eventspb.ConfigChangedEvent_ADDED, detector.ConfigETag))
	s.PublishEvent(newComponentChangedEvent(detectorAccessPoint(detector), eventspb.ComponentChangedEvent_ADDED))
	return uid
}

// addSubDetectorsLocked заводит поддетекторы AppDataDetector под трекером. Стенд П-С-137: второй ChangeConfig
// с внешним uid трекера; поддетектор — ребёнок узла с camera_ref камеры, удаление трекера уносит его
// (docs/dev-notes/работа/stand_probe_p511lc.out.txt). NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2434-2461.
func (s *Server) addSubDetectorsLocked(resp *configpb.ChangeConfigResponse, parent *configpb.Unit, trackerIndex int) {
	tracker := s.store.Detectors[trackerIndex]
	if s.nodeUnavailable(tracker.NodeUID) {
		addChangeFailure(resp, parent, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		return
	}
	for _, child := range parent.GetUnits() {
		factory := changeStringProperty(child, "detector")
		known, ok := subDetectorFactories[factory]
		if child.GetType() != "AppDataDetector" || tracker.Props["detector"] != trackerFactory || !ok || !s.factoryAllowed(factory) {
			addChangeFailure(resp, child, configpb.EConfigurationError_CONFIG_ERROR_NOT_FOUND, "No suitable configurator found")
			continue
		}
		name := changeStringProperty(child, "display_name")
		if name == "" {
			name = known.name
		}
		s.store.detectorSeq++
		uid := fmt.Sprintf("hosts/%s/AppDataDetector.%d", tracker.NodeUID, s.store.detectorSeq)
		detector := Detector{
			Unit: Unit{UID: uid, Kind: "det", Name: name, ParentID: tracker.UID, Props: map[string]any{
				"detector": factory, "display_name": name, "detectorKind": known.kind,
			}},
			NodeUID:   tracker.NodeUID,
			CameraRef: tracker.CameraRef,
			UnitType:  "AppDataDetector",
		}
		detector.ConfigETag = s.store.nextETag(uid)
		s.store.Detectors = append(s.store.Detectors, detector)
		s.store.Units = append(s.store.Units, detector.Unit)
		s.store.byUID[uid] = detector.Unit
		s.PublishEvent(newConfigChangedEvent(uid, detector.NodeUID, eventspb.ConfigChangedEvent_ADDED, detector.ConfigETag))
		s.PublishEvent(newComponentChangedEvent(detectorAccessPoint(detector), eventspb.ComponentChangedEvent_ADDED))
		resp.Added = append(resp.Added, uid)
	}
}

func addChangeFailure(resp *configpb.ChangeConfigResponse, unit *configpb.Unit, code configpb.EConfigurationError, description string) {
	resp.Failed = append(resp.Failed, unit)
	resp.FailedReason = append(resp.FailedReason, &configpb.DetailedConfigurationError{Code: code, Description: description})
}

// addChangeFailureProps — отказ с именами свойств, как XConfigurationError NGP.
func addChangeFailureProps(resp *configpb.ChangeConfigResponse, unit *configpb.Unit, code configpb.EConfigurationError, description string, properties ...string) {
	resp.Failed = append(resp.Failed, unit)
	resp.FailedReason = append(resp.FailedReason, &configpb.DetailedConfigurationError{Code: code, Description: description, Properties: properties})
}

func (s *Server) addPrivacyMaskLocked(resp *configpb.ChangeConfigResponse, parent *configpb.Unit, cameraIndex int, unit *configpb.Unit) {
	camera := &s.store.Cameras[cameraIndex]
	polygon := changePolygonProperty(unit)
	// NGP: ../ngp.axxon/BL/NativeBL/VisualElementHelper.cpp:30-32,258-270,1422-1438 — минимум 3 точки и максимум 100 масок.
	// Стенд (З4-2): в failed — сам вложенный PrivacyMask, тексты NGP
	// (docs/dev-notes/работа/stand_z4_detmask.out.txt:165-166, :281-282, :293-294, :1431-1432).
	switch {
	case polygon == nil:
		addChangeFailureProps(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT,
			"can't add PrivacyMask, expects privacy_mask property", "privacy_mask")
		return
	case len(polygon.GetPoints()) < 3:
		addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "invalid PrivacyMask size")
		return
	case len(camera.PrivacyMasks) >= 100:
		addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_INVALID_ARGUMENT, "exceeded max number of PrivacyMask")
		return
	}
	mask := PrivacyMask{UID: videoChannelUID(*camera) + "/PrivacyMask." + newPrivacyMaskUUID(), Type: privacyMaskType(unit)}
	for _, point := range polygon.GetPoints() {
		// NGP: ../ngp.axxon/BL/NativeBL/VisualElementHelper.cpp:1440-1452 — координаты double сохраняются без пересчёта.
		mask.Points = append(mask.Points, [2]float64{point.GetX(), point.GetY()})
	}
	camera.PrivacyMasks = append(camera.PrivacyMasks, mask)
	resp.Added = append(resp.Added, mask.UID)
	// Стенд: запись маски даёт CameraChangedEvent камеры (З4-1, docs/dev-notes/работа/stand_z4_detmask.out.txt:28-44).
	for _, event := range s.store.finishCameraChange(cameraIndex, true) {
		s.PublishEvent(event)
	}
}

func changePolygonProperty(unit *configpb.Unit) *primitivepb.SimplePolygon {
	for _, property := range unit.GetProperties() {
		if property.GetId() == "privacy_mask" {
			return property.GetValueSimplePolygon()
		}
	}
	return nil
}

func privacyMaskType(unit *configpb.Unit) int32 {
	for _, property := range unit.GetProperties() {
		if property.GetId() == "privacy_mask_type" {
			// NGP: ../ngp.axxon/BL/NativeBL/VisualElementHelper.cpp:1447-1452 — любое ненулевое значение означает Mosaic.
			if property.GetValueInt32() != 0 {
				return 1
			}
		}
	}
	return 0
}

func changeStringProperty(unit *configpb.Unit, id string) string {
	for _, property := range unit.GetProperties() {
		if property.GetId() == id {
			return property.GetValueString()
		}
	}
	return ""
}

func changeFailure(req *configpb.ChangeConfigRequest) *configpb.ChangeConfigResponse {
	resp := &configpb.ChangeConfigResponse{}
	for _, units := range [][]*configpb.Unit{req.GetAdded(), req.GetChanged(), req.GetRemoved()} {
		for _, unit := range units {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
		}
	}
	return resp
}

func changeCameraIndex(st *Store, uid string) (int, bool) {
	for i := range st.Cameras {
		camera := &st.Cameras[i]
		if uid == camera.DeviceUID || uid == videoChannelUID(*camera) ||
			(camera.MicrophoneName != "" && uid == microphoneUID(*camera)) {
			return i, true
		}
		if _, ok := driverObjectOf(*camera, uid); ok {
			return i, true
		}
		for _, binding := range st.Bindings {
			if binding.CameraRef == camera.VideoAP && archiveContextUID(binding.StorageUID, binding.CameraRef) == uid {
				return i, true
			}
		}
	}
	return -1, false
}

type streamChangeRef struct {
	camera int
	stream int
}

func changeStreamIndex(st *Store, uid string) (streamChangeRef, bool) {
	// Точное совпадение uid или точки доступа — раньше совпадения по номеру: иначе «…/Streaming.0» чужой
	// камеры находил первый поток с номером 0 в наборе.
	for camera := range st.Cameras {
		for stream := range st.Cameras[camera].Streams {
			if st.Cameras[camera].Streams[stream].UID == uid || streamAccessPoint(st.Cameras[camera], st.Cameras[camera].Streams[stream]) == uid {
				return streamChangeRef{camera: camera, stream: stream}, true
			}
		}
	}
	for camera := range st.Cameras {
		channel := videoChannelUID(st.Cameras[camera]) + "/"
		for stream := range st.Cameras[camera].Streams {
			position := st.Cameras[camera].Streams[stream].Number
			if position > 0 {
				position--
			}
			if strings.HasPrefix(uid, channel) && strings.HasSuffix(uid, "/Streaming."+strconv.Itoa(position)) {
				return streamChangeRef{camera: camera, stream: stream}, true
			}
		}
	}
	for camera := range st.Cameras {
		for stream := range st.Cameras[camera].Streams {
			position := st.Cameras[camera].Streams[stream].Number
			if position > 0 {
				position--
			}
			if strings.HasSuffix(uid, "/Streaming."+strconv.Itoa(position)) {
				return streamChangeRef{camera: camera, stream: stream}, true
			}
		}
	}
	return streamChangeRef{}, false
}

func applyStreamChange(st *Store, cameraIndex, streamIndex int, unit *configpb.Unit) {
	stream := &st.Cameras[cameraIndex].Streams[streamIndex]
	position := stream.Number - 1
	for _, property := range unit.GetProperties() {
		if property.GetId() != "folder" && applyDriverChange(&st.Cameras[cameraIndex], drvStream, "Streaming."+strconv.Itoa(position)+"/", property) {
			continue
		}
		switch property.GetId() {
		// display_name потока NGP не применяет: ChangeVideoStream его не читает
		// (../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:865-941), имя — по номеру (А-24-1).
		case "resolution":
			stream.Res = property.GetValueString()
			stream.Props["resolution"] = property.GetValueString()
		case "fps":
			// NGP хранит fps потока как int32 и значение double молча пропускает (стенд, А-24-1).
			if value, ok := property.GetValue().(*configpb.Property_ValueInt32); ok {
				stream.FPS = value.ValueInt32
				stream.Props["fps"] = float64(value.ValueInt32)
			}
		case "folder":
			// Путь к видеоролику камеры Virtual — свойство потока vstream-virtual
			// (/opt/AxxonSoft/Ipint.DriverPack/3.0.0/Ipint.Virtual.rep:316-317). UNVERIFIED: форма
			// значения в ListUnits не сверена со стендом.
			stream.Props["folder"] = property.GetValueString()
		}
	}
	stream.Unit = Unit{UID: stream.UID, Kind: "stream", Name: stream.Name, ParentID: stream.ParentID, Folders: stream.Folders, Props: stream.Props, Link: stream.Link}
	st.byUID[stream.UID] = stream.Unit
	for i := range st.Units {
		if st.Units[i].UID == stream.UID {
			st.Units[i] = stream.Unit
			break
		}
	}
}

func changePrivacyMaskIndex(st *Store, uid string) (cameraIndex, maskIndex int, ok bool) {
	for cameraIndex := range st.Cameras {
		for maskIndex, mask := range st.Cameras[cameraIndex].PrivacyMasks {
			if mask.UID == uid {
				return cameraIndex, maskIndex, true
			}
		}
	}
	return -1, -1, false
}

func applyPrivacyMaskChange(mask *PrivacyMask, unit *configpb.Unit) {
	// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:942-968 — новое значение; пропущенный тип становится Default.
	mask.Points = nil
	for _, point := range changePolygonProperty(unit).GetPoints() {
		mask.Points = append(mask.Points, [2]float64{point.GetX(), point.GetY()})
	}
	mask.Type = privacyMaskType(unit)
}

func changeDetectorIndex(st *Store, uid string) (int, bool) {
	for i := range st.Detectors {
		if st.Detectors[i].UID == uid {
			return i, true
		}
	}
	return -1, false
}

// applyUnitChange сообщает, меняется ли топология видеоканала. Неизвестные свойства и типы игнорируются.
// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:322-352,1183-1215 — частичная правка канала.
func applyUnitChange(st *Store, cameraIndex int, unit *configpb.Unit) bool {
	camera := &st.Cameras[cameraIndex]
	topologyChanged := false
	object, driverObject := driverObjectOf(*camera, unit.GetUid())
	for _, property := range unit.GetProperties() {
		if driverObject && applyDriverChange(camera, object, object+"/", property) {
			continue
		}
		stringValue, isString := property.GetValue().(*configpb.Property_ValueString)
		boolValue, isBool := property.GetValue().(*configpb.Property_ValueBool)
		for i := range st.Bindings {
			if archiveContextUID(st.Bindings[i].StorageUID, st.Bindings[i].CameraRef) != unit.GetUid() {
				continue
			}
			if isString && (property.GetId() == "stream_index" || property.GetId() == "streaming_id") {
				st.Bindings[i].Props[property.GetId()] = stringValue.ValueString
			}
		}
		switch unit.GetUid() {
		case camera.DeviceUID:
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:40-46 — address, port, user и password.
			if isString && (property.GetId() == "user" || property.GetId() == "password") {
				camera.DeviceProps[property.GetId()] = stringValue.ValueString
			}
			if isString && property.GetId() == "address" {
				camera.Props["ip"] = stringValue.ValueString
			}
			if value, ok := property.GetValue().(*configpb.Property_ValueInt32); ok && property.GetId() == "port" {
				camera.Props["port"] = value.ValueInt32
			}
			if isString && property.GetId() == "display_id" {
				st.setDeviceDisplayID(camera.DeviceUID, stringValue.ValueString)
				topologyChanged = true
			}
			if isString && property.GetId() == "display_name" {
				// NGP: ../ngp.axxon/BL/NativeBL/FriendlyNameDecorator.cpp:160-170 — камера с одним каналом
				// и пустым именем канала берёт имя устройства.
				camera.DeviceProps["display_name"] = stringValue.ValueString
				st.refreshDeviceCameraNames(camera.DeviceUID)
				topologyChanged = true
			}
		case videoChannelUID(*camera):
			if !isString && !isBool {
				continue
			}
			switch property.GetId() {
			case "display_name":
				if isString {
					camera.ChannelProps["display_name"] = stringValue.ValueString
					st.refreshDeviceCameraNames(camera.DeviceUID)
					topologyChanged = true
				}
			case "display_id":
				if isString {
					camera.ChannelProps["display_id"] = stringValue.ValueString
					topologyChanged = true
				}
			case "enabled":
				if isBool {
					camera.Props["enabled"] = boolValue.ValueBool
					topologyChanged = true
				}
			case "default_archive":
				if isString {
					// Стенд: docs/dev-notes/стенд-2.1-пробы.md:71 — неверная точка тоже сохраняется и снимает is_default.
					camera.ChannelProps["default_archive"] = stringValue.ValueString
					topologyChanged = true
				}
			}
		case microphoneUID(*camera):
			// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:434-444 — имя микрофона в общем пакете устройства.
			if isString && property.GetId() == "display_name" {
				camera.MicrophoneName = stringValue.ValueString
			}
		}
	}
	return topologyChanged
}

func (st *Store) finishCameraChange(cameraIndex int, topologyChanged bool) []*eventspb.Event {
	camera := &st.Cameras[cameraIndex]
	before := camera.ConfigETag
	camera.ConfigETag = st.nextETag(camera.DeviceUID)
	for i := range st.Cameras {
		if st.Cameras[i].DeviceUID == camera.DeviceUID {
			st.Cameras[i].ConfigETag = camera.ConfigETag
		}
	}
	events := newConfigChangedPair(camera.DeviceUID, camera.NodeUID, before, camera.ConfigETag)
	if topologyChanged {
		events = append(events, newCameraChangedEvent(camera.VideoAP, eventspb.CameraChangedEvent_CHANGED))
	}
	return events
}

func applyDetectorChange(detector *Detector, unit *configpb.Unit) {
	for _, property := range unit.GetProperties() {
		if property.GetId() != "display_name" {
			continue
		}
		if value, ok := property.GetValue().(*configpb.Property_ValueString); ok {
			// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:1274-1306 — display_name хранится в пакете AVDetector.
			detector.Name = value.ValueString
			detector.Props["display_name"] = value.ValueString
		}
	}
}

func (st *Store) finishDetectorChange(detectorIndex int) []*eventspb.Event {
	detector := &st.Detectors[detectorIndex]
	before := detector.ConfigETag
	detector.ConfigETag = st.nextETag(detector.UID)
	detector.Unit.Name = detector.Name
	for i := range st.Units {
		if st.Units[i].UID == detector.UID {
			st.Units[i].Name = detector.Name
		}
	}
	unit := st.byUID[detector.UID]
	unit.Name = detector.Name
	st.byUID[detector.UID] = unit
	events := newConfigChangedPair(detector.UID, detector.NodeUID, before, detector.ConfigETag)
	events = append(events, newComponentChangedEvent(detectorAccessPoint(*detector), eventspb.ComponentChangedEvent_CHANGED))
	if detector.CameraRef != "" {
		// Стенд: переименование AVDetector и AppDataDetector даёт CameraChangedEvent камеры
		// (З4-1, docs/dev-notes/работа/stand_z4_detmask.out.txt:1522-1534, :1765-1790).
		events = append(events, newCameraChangedEvent(detector.CameraRef, eventspb.CameraChangedEvent_CHANGED))
	}
	return events
}

func (st *Store) removeDetector(detectorIndex int) []*eventspb.Event {
	detector := st.Detectors[detectorIndex]
	removed := map[string]bool{detector.UID: true}
	for _, child := range st.Detectors {
		// NGP: ../ngp.axxon/BL/NativeBL/DetectorConfigurator.cpp:2689-2739 — поддетекторы удаляются вместе с источником.
		if child.ParentID == detector.UID {
			removed[child.UID] = true
		}
	}
	remaining := st.Detectors[:0]
	for _, item := range st.Detectors {
		if !removed[item.UID] {
			remaining = append(remaining, item)
		}
	}
	st.Detectors = remaining
	st.Units = filterUnits(st.Units, removed)
	for uid := range removed {
		delete(st.byUID, uid)
	}
	for i := range st.Bindings {
		// NGP: ../ngp.axxon/BL/NativeBL/ArchiveInterceptors.cpp:111-171 — удаляются источники детектора, не привязка камеры.
		st.Bindings[i].Props["sources"] = withoutDetectorSources(st.Bindings[i].Props["sources"], removed)
	}
	events := []*eventspb.Event{
		newConfigChangedEvent(detector.UID, detector.NodeUID, eventspb.ConfigChangedEvent_REMOVED, detector.ConfigETag),
		newComponentChangedEvent(detectorAccessPoint(detector), eventspb.ComponentChangedEvent_REMOVED),
	}
	for uid := range removed {
		if uid != detector.UID {
			events = append(events, newConfigChangedEvent(uid, detector.NodeUID, eventspb.ConfigChangedEvent_REMOVED, ""))
		}
	}
	return events
}

func withoutDetectorSources(value any, removed map[string]bool) any {
	switch sources := value.(type) {
	case []string:
		result := sources[:0]
		for _, source := range sources {
			if !removed[source] && !removed[strings.TrimSuffix(source, "/EventSupplier")] {
				result = append(result, source)
			}
		}
		return result
	case []any:
		result := sources[:0]
		for _, item := range sources {
			source, _ := item.(string)
			if !removed[source] && !removed[strings.TrimSuffix(source, "/EventSupplier")] {
				result = append(result, item)
			}
		}
		return result
	default:
		return value
	}
}

// UNVERIFIED: setCameraField обслуживает прямой HTTP-клиент стенда в обход прав пользователя gRPC.
func (st *Store) setCameraField(cameraIndex int, field, value string) ([]*eventspb.Event, bool) {
	camera := &st.Cameras[cameraIndex]
	unit := &configpb.Unit{Type: "DeviceIpint"}
	switch field {
	case "display_name", "display_id":
		unit.Uid = videoChannelUID(*camera)
		unit.Type = "VideoChannel"
	case "user":
		unit.Uid = camera.DeviceUID
	case "Microphone.display_name":
		if camera.MicrophoneName == "" {
			return nil, false
		}
		unit.Uid = microphoneUID(*camera)
		unit.Type = "Microphone"
		field = "display_name"
	default:
		return nil, false
	}
	unit.Properties = []*configpb.Property{{
		Id: field, Value: &configpb.Property_ValueString{ValueString: value},
	}}
	topologyChanged := applyUnitChange(st, cameraIndex, unit)
	return st.finishCameraChange(cameraIndex, topologyChanged), true
}

// RPC, которые умеет держать hold-change.
const (
	holdChangeConfig = "ChangeConfig"
	holdChangeGroups = "ChangeGroups"
	// holdChangeTimeZones — поздняя запись старого ведущего исполнителя расписаний (T-13, К-50).
	holdChangeTimeZones = "ChangeTimeZones"
)

func (s *Server) setHoldChange(on bool) {
	s.setHoldMode(on, false, holdChangeConfig)
}

func (s *Server) setHoldMode(on, after bool, method string) {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	if on {
		state.holdAfter = after
		state.holdMethod = method
		if !state.holdArmed {
			state.holdArmed = true
			state.holdRelease = make(chan struct{})
		}
		return
	}
	state.holdArmed = false
	state.holdAfter = false
	state.holdMethod = ""
	state.holdWaiting = false
	state.holdPeer = ""
	if state.holdRelease != nil {
		close(state.holdRelease)
		state.holdRelease = nil
	}
}

// holdFor сообщает, держит ли hold-change этот RPC, и держит ли после применения.
func (s *Server) holdFor(method string) (held, after bool) {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	current := state.holdMethod
	if current == "" {
		current = holdChangeConfig
	}
	return state.holdArmed && current == method, state.holdAfter
}

func (s *Server) waitForChangeRelease() error {
	return s.waitForChangeReleaseFrom("")
}

// waitForChangeReleaseFrom — waitForChangeRelease с адресом вызывающего для GET /control/hold-change.
func (s *Server) waitForChangeReleaseFrom(peer string) error {
	state := &s.control
	state.mu.Lock()
	if !state.holdArmed {
		state.mu.Unlock()
		return nil
	}
	if state.holdWaiting {
		state.mu.Unlock()
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:361-380 — RPC обслуживаются независимо; ждёт только первый вызов стенда.
		return nil
	}
	state.holdWaiting = true
	state.holdPeer = peer
	release := state.holdRelease
	state.mu.Unlock()

	// NGP: ../ngp.axxon/Primitives/GrpcHelpers/include/GrpcHelpers/GrpcSpawnCommon.h:288-301 и
	// ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:208-235 — клиентская отмена не останавливает подготовку и фоновую фиксацию.
	<-release
	state.mu.Lock()
	state.holdWaiting = false
	state.mu.Unlock()
	return nil
}

// SetDetectorParent назначает родителя детектора для проверки каскадного удаления в тестах.
func (s *Server) SetDetectorParent(uid, parentUID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.store.Detectors {
		if s.store.Detectors[i].UID == uid {
			s.store.Detectors[i].ParentID = parentUID
			return true
		}
	}
	return false
}

// changeVolumeLocked меняет block- и object-том. NGP при каждой правке object-тома берёт auto_mount
// из запроса с умолчанием true, а readonly и label — прежние, если их нет в запросе
// (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1468-1472, вызов правки — :2876). Поэтому правка
// без auto_mount возвращает выключенному тому автомонтирование (Т2-2, stand_t2_volumes.out.txt:29-33).
// UNVERIFIED: стенд монтирует object-том через ~20 с после правки auto_mount (там же, :33); подделка — сразу.
func (s *Server) changeVolumeLocked(unit *configpb.Unit) bool {
	for i := range s.store.Volumes {
		volume := &s.store.Volumes[i]
		if volume.UID != unit.GetUid() {
			continue
		}
		if volume.Props[volumeTypeProp] != "block" {
			autoMount, present := changeBoolProperty(unit, volumeAutoMountProp)
			volume.Props[volumeAutoMountProp] = autoMount || !present
			if label := changeStringProperty(unit, "label"); label != "" {
				volume.Props["label"] = label
			}
			storage, storageOK := s.storageByUID(volume.StorageUID)
			if storageOK {
				key := volumeKey(storage.NodeUID, volume.Props[volumePathProp].(string))
				data, hasData := s.volumeData[key]
				if hasData {
					// Стенд: docs/dev-notes/стенд-2.1-пробы.md:150 — правка тома сбрасывает данные, после неё проверяется ключ.
					data.flushed = true
					if data.used == 0 && s.storageHasHistoryLocked(storage.UID) {
						data.used = 11_800_000
					}
				}
				if label := changeStringProperty(unit, "label"); label != "" && hasData {
					data.label = label
				}
				previousKey, _ := volume.Props["aes_key_hex"].(string)
				newKey := changeStringProperty(unit, "aes_key_hex")
				if newKey != "" && newKey != previousKey {
					// Пустая строка шифрование не снимает; смена не перешифровывает старые данные и ломает новую запись.
					volume.Props["aes_key_hex"] = newKey
					for _, binding := range s.store.Bindings {
						if binding.StorageUID == storage.UID {
							if s.historyTryLater == nil {
								s.historyTryLater = map[string]bool{}
							}
							s.historyTryLater[bindingSourceAccessPoint(binding)] = true
						}
					}
				}
				if hasData {
					s.volumeData[key] = data
				}
			}
		}
		if readonly, ok := changeBoolProperty(unit, "readonly"); ok {
			volume.Props["readonly"] = readonly
			if volume.Props[volumeTypeProp] == "block" {
				// Стенд: docs/dev-notes/работа/stand_p13b_space_volro.out.txt:243-246,301-304 —
				// block-том на ~1 с уходит в UNMOUNTED при обоих изменениях readonly.
				s.remountBlockVolume(volume.UID)
			}
		}
		s.store.byUID[volume.UID] = volume.Unit
		for j := range s.store.Units {
			if s.store.Units[j].UID == volume.UID {
				s.store.Units[j] = volume.Unit
				break
			}
		}
		if storage, ok := s.storageByUID(volume.StorageUID); ok {
			s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
		}
		return true
	}
	return false
}

// changeStorageLocked меняет свойства пакета хранилища.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:3680-3701 — display_name и day_depth хранятся в пакете.
func (s *Server) changeStorageLocked(unit *configpb.Unit) bool {
	storage, ok := s.storageByUID(unit.GetUid())
	if !ok {
		return false
	}
	properties := creationProps(unit)
	wasEnabled := enabled(storage.Props)
	for name, value := range properties {
		storage.Props[name] = value
	}
	if !wasEnabled && enabled(storage.Props) {
		// Т2-5: после включения стенд ещё ~1 с не разрешает ссылку на хранилище, как после создания
		// (stand_t2_volumes.out.txt:45-50).
		s.rememberStorageCreated(storage)
	}
	if name, ok := properties["display_name"].(string); ok {
		storage.Name = name
		storage.Unit.Name = name
	}
	if days, ok := properties["day_depth"].(int32); ok {
		storage.Props["retentionDays"] = days
	}
	for i := range s.store.Storages {
		if s.store.Storages[i].UID == storage.UID {
			s.store.Storages[i] = storage
			break
		}
	}
	for i := range s.store.Units {
		if s.store.Units[i].UID == storage.UID {
			s.store.Units[i] = storage.Unit
			break
		}
	}
	s.store.byUID[storage.UID] = storage.Unit
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
	return true
}

// archiveNodeLocked — узел объекта конфигуратора хранилищ: хранилища, его тома или привязки ArchiveContext.
func (s *Server) archiveNodeLocked(uid string) (string, bool) {
	if storage, ok := s.storageByUID(uid); ok {
		return storage.NodeUID, true
	}
	for _, volume := range s.store.Volumes {
		if volume.UID == uid {
			storage, ok := s.storageByUID(volume.StorageUID)
			return storage.NodeUID, ok
		}
	}
	for _, binding := range s.store.Bindings {
		if archiveContextUID(binding.StorageUID, binding.CameraRef) == uid {
			storage, ok := s.storageByUID(binding.StorageUID)
			return storage.NodeUID, ok
		}
	}
	if replication, ok := s.replicationByUID(uid); ok {
		storage, found := s.storageByUID(replication.StorageUID)
		return storage.NodeUID, found
	}
	return "", false
}

// unitNodeLocked — узел, которому разветвитель NGP отдаёт объект запроса; "" — узел не найден.
func (s *Server) unitNodeLocked(uid string) string {
	if node, ok := s.archiveNodeLocked(uid); ok {
		return node
	}
	if node := hostsNode(uid); node != "" {
		return node
	}
	if i, ok := changeCameraIndex(s.store, uid); ok {
		return s.store.Cameras[i].NodeUID
	}
	if ref, ok := changeStreamIndex(s.store, uid); ok {
		return s.store.Cameras[ref.camera].NodeUID
	}
	if i, ok := changeDetectorIndex(s.store, uid); ok {
		return s.store.Detectors[i].NodeUID
	}
	return ""
}

// refuseNodesLocked — Б2-2: объект в changed или removed, которого не берёт ни один конфигуратор, даёт отказ всему
// узлу. ChangeConfig узла бросает исключение при планировании, до фиксации (../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2810-2814,
// :2850-2855, :2486-2493), и разветвитель ставит generic failed всем added, changed и removed узла (:146-174).
// Так бывает в двух случаях. Без FEATURE_ACCESS_ARCHIVES_SETUP правку и удаление объекта хранилищ конфигуратор
// хранилищ не берёт (../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:1094-1095, :1170-1171). Объект, которого
// подделка не знает, она считает объектом без конфигуратора; узел — из префикса hosts/<узел>/, как у
// GetHandlerNodeByUID (../ngp.axxon/BL/NativeBL/ConfiguratorUtils.cpp:450-462). Стенд — docs/dev-notes/работа/stand_b2_mixed.out.txt:24-31.
// Добавление отказывает по объектам (addCreationLocked). Возвращает запрос без объектов отказавших узлов и ответ
// с их отказами.
func (s *Server) refuseNodesLocked(req *configpb.ChangeConfigRequest, archiveDenied bool) (*configpb.ChangeConfigRequest, *configpb.ChangeConfigResponse) {
	resp := &configpb.ChangeConfigResponse{}
	refused := map[string]bool{}
	for _, units := range [][]*configpb.Unit{req.GetChanged(), req.GetRemoved()} {
		for _, unit := range units {
			if node, ok := s.archiveNodeLocked(unit.GetUid()); ok {
				if archiveDenied {
					refused[node] = true
				}
				continue
			}
			if node := hostsNode(unit.GetUid()); node != "" && !s.knownUnitLocked(unit.GetUid()) {
				refused[node] = true
			}
		}
	}
	if len(refused) == 0 {
		return req, resp
	}
	rest := &configpb.ChangeConfigRequest{ForceAddUnits: req.GetForceAddUnits(), ResetUnits: req.GetResetUnits()}
	keep := func(unit *configpb.Unit) bool {
		if refused[s.unitNodeLocked(unit.GetUid())] {
			addChangeFailure(resp, unit, configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN, "fanout request has failed")
			return false
		}
		return true
	}
	for _, unit := range req.GetAdded() {
		if keep(unit) {
			rest.Added = append(rest.Added, unit)
		}
	}
	for _, unit := range req.GetChanged() {
		if keep(unit) {
			rest.Changed = append(rest.Changed, unit)
		}
	}
	for _, unit := range req.GetRemoved() {
		if keep(unit) {
			rest.Removed = append(rest.Removed, unit)
		}
	}
	return rest, resp
}

// hostsNode — узел из uid вида hosts/<узел>/…; "" — у uid нет префикса узла.
func hostsNode(uid string) string {
	rest, ok := strings.CutPrefix(uid, "hosts/")
	if !ok {
		return ""
	}
	node, _, _ := strings.Cut(rest, "/")
	return node
}

// knownUnitLocked — подделка знает объект и разбирает его правку или удаление сама (объекты хранилищ — archiveNodeLocked).
// UNVERIFIED: отказ узла целиком на объект известного типа, которого нет в конфигурации, стенд не проверял.
// По коду NGP это тоже исключение до фиксации (AcquireExistingState, ../ngp.axxon/BL/NativeBL/BatchLoader.h:183-193).
func (s *Server) knownUnitLocked(uid string) bool {
	if s.store.posDevice(uid) != nil {
		return true
	}
	if _, ok := s.store.embeddedStorageIndex(uid); ok {
		return true
	}
	if _, ok := changeCameraIndex(s.store, uid); ok {
		return true
	}
	if _, ok := changeStreamIndex(s.store, uid); ok {
		return true
	}
	if _, _, ok := changePrivacyMaskIndex(s.store, uid); ok {
		return true
	}
	_, ok := changeDetectorIndex(s.store, uid)
	return ok
}

// dropEmptyChanged убирает из changed объекты без свойств, детей, шаблонов и opaque_params, как filter NGP.
func dropEmptyChanged(req *configpb.ChangeConfigRequest) *configpb.ChangeConfigRequest {
	changed := make([]*configpb.Unit, 0, len(req.GetChanged()))
	for _, unit := range req.GetChanged() {
		if len(unit.GetProperties()) != 0 || len(unit.GetUnits()) != 0 || len(unit.GetAssignedTemplates()) != 0 || len(unit.GetOpaqueParams()) != 0 {
			changed = append(changed, unit)
		}
	}
	if len(changed) == len(req.GetChanged()) {
		return req
	}
	out := proto.Clone(req).(*configpb.ChangeConfigRequest)
	out.Changed = changed
	return out
}

// changeArchiveContextLocked меняет привязку внутри пакета хранилища.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveConfigurator.cpp:694-723 — camera_ref и параметры записи принадлежат ArchiveContext.
func (s *Server) changeArchiveContextLocked(unit *configpb.Unit) bool {
	bindingIndex := -1
	for i, binding := range s.store.Bindings {
		if archiveContextUID(binding.StorageUID, binding.CameraRef) == unit.GetUid() {
			bindingIndex = i
			break
		}
	}
	if bindingIndex < 0 {
		return false
	}
	binding := &s.store.Bindings[bindingIndex]
	for name, value := range creationProps(unit) {
		binding.Props[name] = value
		if name == "camera_ref" {
			if cameraRef, ok := value.(string); ok {
				binding.CameraRef = cameraRef
			}
		}
	}
	storage, _ := s.storageByUID(binding.StorageUID)
	s.publishStorageChanged(storage, eventspb.ConfigChangedEvent_CHANGED)
	return true
}

func (s *Server) publishStorageChanged(storage Storage, action eventspb.ConfigChangedEvent_ChangeAction) {
	before := storage.ConfigETag
	etag := s.store.nextETag(storage.UID)
	storage.ConfigETag = etag
	for i := range s.store.Storages {
		if s.store.Storages[i].UID == storage.UID {
			s.store.Storages[i].ConfigETag = etag
			break
		}
	}
	if action == eventspb.ConfigChangedEvent_CHANGED {
		for _, event := range newConfigChangedPair(storage.UID, storage.NodeUID, before, etag) {
			s.PublishEvent(event)
		}
	} else {
		s.PublishEvent(newConfigChangedEvent(storage.UID, storage.NodeUID, action, etag))
	}
	archiveAction := eventspb.ArchiveChangedEvent_CHANGED
	if action == eventspb.ConfigChangedEvent_ADDED {
		archiveAction = eventspb.ArchiveChangedEvent_ADDED
	} else if action == eventspb.ConfigChangedEvent_REMOVED {
		archiveAction = eventspb.ArchiveChangedEvent_REMOVED
	}
	// NGP: ../ngp.axxon/BL/NativeBL/TopologyProvider.cpp:267-287 и ComponentModel.cpp:1667-1677 — id является точкой доступа хранилища.
	s.PublishEvent(newArchiveChangedEvent(storage.UID+"/MultimediaStorage", archiveAction))
}

// recordRemovalLocked пишет удаляемый объект и его булевы свойства в журнал Removals.
// Данных томов на диске подделка не держит: свойства только записываются.
func (s *Server) recordRemovalLocked(unit *configpb.Unit) {
	props := map[string]bool{}
	for _, property := range unit.GetProperties() {
		if value, ok := property.GetValue().(*configpb.Property_ValueBool); ok {
			props[property.GetId()] = value.ValueBool
		}
	}
	s.removals = append(s.removals, Removal{UID: unit.GetUid(), Type: unit.GetType(), Props: props})
}

// setDeviceDisplayID меняет номер устройства у всех его камер. Пустой номер NGP не хранит:
// читается номер объекта DeviceIpint.<N> (../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:2193-2196,
// :2232-2237).
func (st *Store) setDeviceDisplayID(deviceUID, value string) {
	if value == "" {
		value = deviceUID[strings.LastIndex(deviceUID, ".")+1:]
	}
	for i := range st.Cameras {
		camera := &st.Cameras[i]
		if camera.DeviceUID != deviceUID {
			continue
		}
		if camera.DeviceDisplayID != "" {
			camera.DeviceDisplayID = value
		} else {
			camera.Props["identifier"] = value
		}
	}
}
