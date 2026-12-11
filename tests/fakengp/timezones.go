package fakengp

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"strings"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	statuspb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// NGP: ../ngp.axxon/BL/NativeBL/TimeZonesManager.cpp:578-660 — чтение доступно без SETTINGS_SETUP.
func (ts tzServer) ListTimeZones(_ context.Context, req *tzpb.ListTimeZonesRequest) (*tzpb.ListTimeZonesResponse, error) {
	s := ts.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &tzpb.ListTimeZonesResponse{}
	for _, id := range slices.Sorted(maps.Keys(s.timezones.zones)) {
		zone := s.timezones.zones[id]
		if req.GetView() == tzpb.ListTimeZonesRequest_VIEW_MODE_STRIPPED {
			zone = &tzpb.TimeZone{Id: id, Name: zone.GetName()}
		}
		resp.Items = append(resp.Items, zone)
	}
	return resp, nil
}

func (ts tzServer) BatchGetZones(_ context.Context, req *tzpb.BatchGetTimeZonesRequest) (*tzpb.BatchGetTimeZonesResponse, error) {
	s := ts.s
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &tzpb.BatchGetTimeZonesResponse{}
	for _, id := range req.GetZoneIds() {
		if zone := s.timezones.zones[id]; zone != nil {
			resp.Items = append(resp.Items, zone)
		} else {
			resp.NotFoundZones = append(resp.NotFoundZones, id)
		}
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/TimeZonesManager.cpp:660-789 — проверка права,
// одна фиксация всей дельты без версии, аудита и полей ответа.
func (ts tzServer) ChangeTimeZones(ctx context.Context, req *tzpb.ChangeTimeZonesRequest) (*tzpb.ChangeTimeZonesResponse, error) {
	s := ts.s
	caller, ok := s.callerToken(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "требуется токен пользователя")
	}
	if len(caller.roleIDs) == 0 {
		return nil, status.Error(codes.PermissionDenied, "требуется право SETTINGS_SETUP")
	}
	if held, _ := s.holdFor(holdChangeTimeZones); held && !securityBypassed(ctx) {
		// UNVERIFIED: удержание — ручка стенда для T-13. Клиентская отмена запись не отменяет,
		// как у ChangeConfig (../ngp.axxon/Primitives/GrpcHelpers/include/GrpcHelpers/GrpcSpawnCommon.h:288-301).
		addr := ""
		if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
			addr = p.Addr.String()
		}
		_ = s.waitForChangeReleaseFrom(addr)
	}
	if !securityBypassed(ctx) {
		if peer, client, forward := s.replicaWriteTarget(); forward {
			md, _ := metadata.FromIncomingContext(ctx)
			out := metadata.AppendToOutgoingContext(ctx, authTokenName, md.Get(authTokenName)[0],
				"x-fakengp-role-ids", strings.Join(caller.roleIDs, ","))
			var result statuspb.Status
			if err := replicaRPC(out, client, peer+"/control/internal/change-timezones", req, &result); err != nil {
				return nil, err
			}
			if err := status.FromProto(&result).Err(); err != nil {
				return nil, err
			}
			return &tzpb.ChangeTimeZonesResponse{}, nil
		}
	}

	s.mu.Lock()
	if !s.hasFeatureRoles(caller.roleIDs, securitypb.EFeatureAccess_FEATURE_ACCESS_SETTINGS_SETUP) {
		s.mu.Unlock()
		return nil, status.Error(codes.PermissionDenied, "требуется право SETTINGS_SETUP")
	}
	if limit := s.opts.TimezoneOperationLimit; limit > 0 && timezoneOperationCount(req) > limit {
		s.mu.Unlock()
		return nil, status.Error(codes.ResourceExhausted, "превышен лимит операций правки зон")
	}
	zones, err := applyTimezoneDelta(s.timezones.zones, req)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.timezones.zones = zones
	s.timezones.revision++
	events := s.reloadTimezonesLocked()
	s.mu.Unlock()

	if s.replica.enabled.Load() {
		s.scheduleLogicReplicaSync()
	}
	s.relayMacroEvents(events)
	return &tzpb.ChangeTimeZonesResponse{}, nil
}

// UNVERIFIED: лимит подделки считает операции запроса, включая вложенные листья.
func timezoneOperationCount(req *tzpb.ChangeTimeZonesRequest) int {
	count := len(req.GetRemovedZones()) + len(req.GetRemovedIntervals()) + len(req.GetModifiedZones()) +
		len(req.GetModifiedIntervals()) + len(req.GetAddedZones()) + len(req.GetAddedIntervals())
	for _, zone := range req.GetAddedZones() {
		count += len(zone.GetIntervals())
	}
	return count
}

// NGP: ../ngp.axxon/BL/NativeBL/TimeZonesManager.cpp:696-789 — Apply получает операции в порядке полей.
// Снимки зон неизменяемы. Планировщик может продолжать пользоваться прежним снимком после сброса доставки.
func applyTimezoneDelta(zones map[string]*tzpb.TimeZone, req *tzpb.ChangeTimeZonesRequest) (map[string]*tzpb.TimeZone, error) {
	next := make(map[string]*tzpb.TimeZone, len(zones)+len(req.GetAddedZones()))
	parents := make(map[string]string)
	removedZones := make(map[string]bool)
	removedLeaves := make(map[string]bool)
	for id, zone := range zones {
		next[id] = proto.CloneOf(zone)
		for _, leaf := range zone.GetIntervals() {
			parents[leaf.GetId()] = id
		}
	}
	for _, id := range req.GetRemovedZones() {
		if removedZones[id] {
			continue
		}
		zone := next[id]
		if zone == nil {
			return nil, status.Errorf(codes.InvalidArgument, "зона %q не найдена", id)
		}
		for _, leaf := range zone.GetIntervals() {
			delete(parents, leaf.GetId())
			removedLeaves[leaf.GetId()] = true
		}
		delete(next, id)
		removedZones[id] = true
	}
	for _, id := range req.GetRemovedIntervals() {
		if removedLeaves[id] {
			continue
		}
		parent, ok := parents[id]
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "интервал %q не найден", id)
		}
		zone := next[parent]
		zone.Intervals = slices.DeleteFunc(zone.Intervals, func(leaf *tzpb.TZInterval) bool { return leaf.GetId() == id })
		delete(parents, id)
		removedLeaves[id] = true
	}
	for _, change := range req.GetModifiedZones() {
		zone := next[change.GetId()]
		if zone == nil {
			return nil, status.Errorf(codes.InvalidArgument, "зона %q не найдена", change.GetId())
		}
		zone.Name = change.GetName()
	}
	for _, change := range req.GetModifiedIntervals() {
		id := change.GetId()
		parent, ok := parents[id]
		if !ok {
			return nil, status.Errorf(codes.InvalidArgument, "интервал %q не найден", id)
		}
		zone := next[parent]
		i := slices.IndexFunc(zone.Intervals, func(leaf *tzpb.TZInterval) bool { return leaf.GetId() == id })
		zone.Intervals[i] = proto.CloneOf(change)
	}

	addLeaf := func(zone *tzpb.TimeZone, leaf *tzpb.TZInterval) error {
		id := leaf.GetId()
		if _, exists := parents[id]; id == "" || exists || next[id] != nil {
			return status.Errorf(codes.InvalidArgument, "пустой или повторный id интервала %q", id)
		}
		parents[id] = zone.GetId()
		zone.Intervals = append(zone.Intervals, proto.CloneOf(leaf))
		return nil
	}
	for _, added := range req.GetAddedZones() {
		id := added.GetId()
		if id == "" || next[id] != nil || parents[id] != "" {
			return nil, status.Errorf(codes.InvalidArgument, "пустой или повторный id зоны %q", id)
		}
		zone := &tzpb.TimeZone{Id: id, Name: added.GetName()}
		next[id] = zone
		for _, leaf := range added.GetIntervals() {
			if err := addLeaf(zone, leaf); err != nil {
				return nil, err
			}
		}
	}
	for _, added := range req.GetAddedIntervals() {
		zone := next[added.GetTimezoneId()]
		if zone == nil {
			return nil, status.Errorf(codes.InvalidArgument, "зона %q не найдена", added.GetTimezoneId())
		}
		if err := addLeaf(zone, added.GetValue()); err != nil {
			return nil, err
		}
	}
	return next, nil
}

// UNVERIFIED: HTTP служит только транспортом реплик подделки.
func (s *Server) controlInternalChangeTimezones(w http.ResponseWriter, r *http.Request) {
	req := &tzpb.ChangeTimeZonesRequest{}
	// JSON разрастается при экранировании строк. Лимит транспорта сохраняет предел gRPC в 4 МиБ.
	if !decodeReplicaRPCWithLimit(w, r, req, 64<<20) {
		return
	}
	ctx := metadata.NewIncomingContext(r.Context(), metadata.Pairs(authTokenName, r.Header.Get("x-fakengp-auth-token"),
		"x-fakengp-role-ids", r.Header.Get("x-fakengp-role-ids")))
	_, err := (tzServer{s: s}).ChangeTimeZones(withSecurityBypass(ctx), req)
	result := status.New(codes.OK, "")
	if err != nil {
		result = status.Convert(err)
	}
	writeReplicaRPC(w, result.Proto())
}

// publishCameraArm публикует смену охраны камеры, как ArmStateAction NGP; событие идёт и в макросы.
// UNVERIFIED: ручка стенда для T-14; на стенде охрану ставит проба (tests/stand/probe/p34.go, arm).
func (s *Server) publishCameraArm(accessPoint string, armed bool) {
	state := eventspb.CameraArmStateEvent_CS_Disarm
	if armed {
		state = eventspb.CameraArmStateEvent_CS_Arm
	}
	s.PublishEvent(packEvent(eventspb.EEventType_ET_CameraArmStateEvent,
		&eventspb.CameraArmStateEvent{Camera: &eventspb.ComponentRef{AccessPoint: accessPoint}, State: state}, accessPoint))
}
