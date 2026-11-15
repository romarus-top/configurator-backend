package fakengp

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

type changeGroup struct {
	cameraIndex int
	unitIndices []int
	failed      bool
}

// ChangeConfig частично правит пакеты DeviceIpint и возвращает отказы объектов в теле ответа.
// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:146-174,2497-2549 — fanout и группировка изменений по пакетам.
func (s *Server) ChangeConfig(ctx context.Context, req *configpb.ChangeConfigRequest) (resp *configpb.ChangeConfigResponse, err error) {
	after := s.holdChangeAfter()
	if !after {
		if err := s.waitForChangeRelease(ctx); err != nil {
			return nil, err
		}
	}
	defer func() {
		if after && err == nil {
			err = s.waitForChangeRelease(ctx)
			if err != nil {
				resp = nil
			}
		}
	}()
	return s.changeConfig(ctx, req)
}

func (s *Server) changeConfig(_ context.Context, req *configpb.ChangeConfigRequest) (*configpb.ChangeConfigResponse, error) {
	resp := &configpb.ChangeConfigResponse{}
	// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:252-269,2527-2528 — пустой changed ничего не меняет.
	if len(req.GetChanged()) == 0 {
		return resp, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.store == nil {
		return changeFailure(req.GetChanged()), nil
	}
	groups := map[string]*changeGroup{}
	var ordered []*changeGroup
	failedUnits := make([]bool, len(req.GetChanged()))
	for i, unit := range req.GetChanged() {
		cameraIndex, ok := changeCameraIndex(s.store, unit.GetUid())
		if !ok {
			failedUnits[i] = true
			continue
		}
		deviceUID := s.store.Cameras[cameraIndex].DeviceUID
		group := groups[deviceUID]
		if group == nil {
			group = &changeGroup{cameraIndex: cameraIndex}
			groups[deviceUID] = group
			ordered = append(ordered, group)
		}
		group.unitIndices = append(group.unitIndices, i)
	}
	for _, group := range ordered {
		camera := s.store.Cameras[group.cameraIndex]
		// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator.cpp:697-704,876-887 — перед записью нужны оба права.
		// NGP: ../ngp.axxon/BL/NativeBL/ConfigurationService.cpp:2062-2084 — недоступный узел даёт failed в теле.
		group.failed = s.opts.NoDeviceSetup || s.opts.NoCameraFullAccess || s.nodeUnavailable(camera.NodeUID)
		for _, i := range group.unitIndices {
			failedUnits[i] = group.failed
		}
	}

	for _, group := range ordered {
		if group.failed {
			continue
		}
		topologyChanged := false
		for _, i := range group.unitIndices {
			unit := req.GetChanged()[i]
			if applyUnitChange(s.store, group.cameraIndex, unit) {
				topologyChanged = true
			}
		}
		// NGP: ../ngp.axxon/CIS/InfraServer/ConfigRepo.cpp:818-855 — одна фиксация пакета даёт одну ревизию и событие.
		events := s.store.finishCameraChange(group.cameraIndex, topologyChanged)
		for _, event := range events {
			s.PublishEvent(event)
		}
	}

	for i, failed := range failedUnits {
		if !failed {
			continue
		}
		unit := req.GetChanged()[i]
		resp.Failed = append(resp.Failed, unit)
		resp.FailedReason = append(resp.FailedReason, &configpb.DetailedConfigurationError{
			Code:        configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN,
			Description: "fanout request has failed",
		})
	}
	return resp, nil
}

func changeFailure(units []*configpb.Unit) *configpb.ChangeConfigResponse {
	resp := &configpb.ChangeConfigResponse{}
	for _, unit := range units {
		resp.Failed = append(resp.Failed, unit)
		resp.FailedReason = append(resp.FailedReason, &configpb.DetailedConfigurationError{
			Code:        configpb.EConfigurationError_CONFIG_ERROR_UNKNOWN,
			Description: "fanout request has failed",
		})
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
	}
	return -1, false
}

// applyUnitChange сообщает, меняется ли топология видеоканала. Неизвестные свойства и типы игнорируются.
// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:322-352,1183-1215 — частичная правка канала.
func applyUnitChange(st *Store, cameraIndex int, unit *configpb.Unit) bool {
	camera := &st.Cameras[cameraIndex]
	topologyChanged := false
	for _, property := range unit.GetProperties() {
		stringValue, isString := property.GetValue().(*configpb.Property_ValueString)
		boolValue, isBool := property.GetValue().(*configpb.Property_ValueBool)
		switch unit.GetUid() {
		case camera.DeviceUID:
			// NGP: ../ngp.axxon/BL/NativeBL/IpintConfigurator_DeviceProperties.cpp:40-46 — user и password.
			if isString && (property.GetId() == "user" || property.GetId() == "password") {
				camera.DeviceProps[property.GetId()] = stringValue.ValueString
			}
		case videoChannelUID(*camera):
			if !isString && !isBool {
				continue
			}
			switch property.GetId() {
			case "display_name":
				if isString {
					st.setCameraName(cameraIndex, stringValue.ValueString)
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
			}
		case microphoneUID(*camera):
			// NGP: ../ngp.axxon/BL/NativeBL/IpintChangeUnit.cpp:425-435 — имя микрофона в общем пакете устройства.
			if isString && property.GetId() == "display_name" {
				camera.MicrophoneName = stringValue.ValueString
			}
		}
	}
	return topologyChanged
}

func (st *Store) finishCameraChange(cameraIndex int, topologyChanged bool) []*eventspb.Event {
	camera := &st.Cameras[cameraIndex]
	camera.ConfigETag = st.nextETag(camera.DeviceUID)
	for i := range st.Cameras {
		if st.Cameras[i].DeviceUID == camera.DeviceUID {
			st.Cameras[i].ConfigETag = camera.ConfigETag
		}
	}
	events := []*eventspb.Event{
		newConfigChangedEvent(camera.DeviceUID, camera.NodeUID, eventspb.ConfigChangedEvent_CHANGED, camera.ConfigETag),
	}
	if topologyChanged {
		events = append(events, newCameraChangedEvent(camera.VideoAP, eventspb.CameraChangedEvent_CHANGED))
	}
	return events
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

func (s *Server) setHoldChange(on bool) {
	s.setHoldChangeMode(on, false)
}

func (s *Server) setHoldChangeMode(on, after bool) {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	if on {
		state.holdAfter = after
		if !state.holdArmed {
			state.holdArmed = true
			state.holdRelease = make(chan struct{})
		}
		return
	}
	state.holdArmed = false
	state.holdAfter = false
	state.holdWaiting = false
	if state.holdRelease != nil {
		close(state.holdRelease)
		state.holdRelease = nil
	}
}

func (s *Server) holdChangeAfter() bool {
	state := &s.control
	state.mu.Lock()
	defer state.mu.Unlock()
	return state.holdArmed && state.holdAfter
}

func (s *Server) waitForChangeRelease(ctx context.Context) error {
	state := &s.control
	state.mu.Lock()
	if !state.holdArmed {
		state.mu.Unlock()
		return nil
	}
	if state.holdWaiting {
		state.mu.Unlock()
		// UNVERIFIED: удерживается только следующий вызов; конкурирующий вызов отклоняется, чтобы не усложнять стенд.
		return status.Error(codes.Aborted, "fakengp: уже есть удержанный ChangeConfig")
	}
	state.holdWaiting = true
	release := state.holdRelease
	state.mu.Unlock()

	select {
	case <-release:
		return nil
	case <-ctx.Done():
		state.mu.Lock()
		state.holdArmed = false
		state.holdWaiting = false
		state.holdRelease = nil
		state.mu.Unlock()
		return status.FromContextError(ctx.Err()).Err()
	}
}
