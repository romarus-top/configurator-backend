package fakengp

import (
	"context"
	"fmt"
	"sort"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:918-947 — объектное FULL,
// затем default_macros_access; unrestricted_access даёт FULL. Активные роли объединяются.
func (s *Server) hasFullMacroAccess(roleIDs []string, id string) bool {
	if s.security.unrestricted(roleIDs) {
		return true
	}
	access := securitypb.EMacrosAccess_MACROS_ACCESS_FORBID
	for _, roleID := range roleIDs {
		role := s.security.Roles[roleID]
		if role == nil {
			continue
		}
		current := role.Macros[id]
		if current == securitypb.EMacrosAccess_MACROS_ACCESS_UNSPECIFIED {
			current = role.Global.GetDefaultMacrosAccess()
		}
		if current > access {
			access = current
		}
	}
	return access == securitypb.EMacrosAccess_MACROS_ACCESS_FULL
}

func cloneMacro(macro *logicpb.MacroConfig) *logicpb.MacroConfig {
	if macro == nil {
		return nil
	}
	return proto.Clone(macro).(*logicpb.MacroConfig)
}

func (s *Server) resetMacrosLocked() {
	s.macroRevision++
	s.macros = make(map[string]*logicpb.MacroConfig, len(s.macroSeed))
	s.macroTriggers = make(map[string]time.Time, len(s.macroSeed))
	now := time.Now()
	for id, macro := range s.macroSeed {
		s.macros[id] = cloneMacro(macro)
		s.macroTriggers[id] = now
	}
	s.macroLaunchWindow = 0
	s.macroLaunches = nil
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:408-419 — STRIPPED очищает conditions и rules.
func macroView(macro *logicpb.MacroConfig, stripped bool) *logicpb.MacroConfig {
	result := cloneMacro(macro)
	if stripped {
		result.Conditions = nil
		result.Rules = nil
	}
	return result
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:336-397 — локальный снимок общего пакета,
// порядок GUID, пропуск без FULL и страницы; fanout по узлам нет.
func (s *Server) listMacrosLocal(ctx context.Context, req *logicpb.ListMacrosRequest) (*logicpb.ListMacrosResponse, error) {
	forwardedResp := &logicpb.ListMacrosResponse{}
	if forwarded, err := s.forwardMacros(ctx, "list", req, forwardedResp); forwarded {
		return forwardedResp, err
	}
	roles := s.callerRoles(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.macros))
	for id := range s.macros {
		if s.hasFullMacroAccess(roles, id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	start := 0
	if token := req.GetPageToken(); token != "" {
		start = sort.SearchStrings(ids, token)
		if start == len(ids) || ids[start] != token {
			return nil, status.Errorf(codes.InvalidArgument, "%s: macro not found", token)
		}
		start++
	}
	size := int(req.GetPageSize())
	if size <= 0 {
		size = 100
	}
	end := min(start+size, len(ids))
	resp := &logicpb.ListMacrosResponse{}
	stripped := req.GetView() == logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED
	for _, id := range ids[start:end] {
		resp.Items = append(resp.Items, macroView(s.macros[id], stripped))
	}
	if end < len(ids) {
		resp.NextPageToken = ids[end-1]
	}
	return resp, nil
}

type logicServer struct {
	logicpb.UnimplementedLogicServiceServer
	s *Server
}

func (ls logicServer) ListMacros(ctx context.Context, req *logicpb.ListMacrosRequest) (*logicpb.ListMacrosResponse, error) {
	return ls.s.listMacrosLocal(ctx, req)
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:471-524 — ListMacrosV2 передаёт страницы потоком.
func (ls logicServer) ListMacrosV2(req *logicpb.ListMacrosRequest, stream logicpb.LogicService_ListMacrosV2Server) error {
	pageReq := proto.Clone(req).(*logicpb.ListMacrosRequest)
	for {
		resp, err := ls.s.listMacrosLocal(stream.Context(), pageReq)
		if err != nil {
			return err
		}
		if err := stream.Send(resp); err != nil {
			return err
		}
		if resp.GetNextPageToken() == "" {
			return nil
		}
		pageReq.PageToken = resp.GetNextPageToken()
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:568-595 — отсутствующий и без FULL
// попадают в not_found_macros, порядок items следует порядку идентификаторов запроса.
func (ls logicServer) BatchGetMacros(ctx context.Context, req *logicpb.BatchGetMacrosRequest) (*logicpb.BatchGetMacrosResponse, error) {
	s := ls.s
	forwardedResp := &logicpb.BatchGetMacrosResponse{}
	if forwarded, err := s.forwardMacros(ctx, "batch-get", req, forwardedResp); forwarded {
		return forwardedResp, err
	}
	roles := s.callerRoles(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	resp := &logicpb.BatchGetMacrosResponse{}
	for _, id := range req.GetMacrosIds() {
		macro := s.macros[id]
		if macro == nil || !s.hasFullMacroAccess(roles, id) {
			resp.NotFoundMacros = append(resp.NotFoundMacros, id)
			continue
		}
		resp.Items = append(resp.Items, cloneMacro(macro))
	}
	return resp, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:3244-3295 — отсутствие ветки mode отклоняется.
func validateMacro(macro *logicpb.MacroConfig) error {
	if macro.GetMode().GetType() == nil {
		return status.Error(codes.Internal, "Unknown macro mode type!")
	}
	for _, rule := range macro.GetRules() {
		if check := rule.GetCheck(); check != nil && check.GetType() == nil {
			// Стенд: docs/dev-notes/работа/stand_p33_main.out.txt:62 — у NGP здесь EOF из-за падения;
			// подделка возвращает INTERNAL вместо перезапуска узла (П-С-120).
			return status.Error(codes.Internal, "Operation failed")
		}
	}
	return nil
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:4165-4175,4264-4295 и
// docs/dev-notes/работа/stand_p33_tomb.out.txt:7-20 — modified заменяет scalar/mode/bindings,
// а conditions/rules сливает по верхним ключам; пустой oneof — надгробие ключа.
func mergeMacro(previous, update *logicpb.MacroConfig) *logicpb.MacroConfig {
	result := &logicpb.MacroConfig{}
	if previous != nil {
		result = cloneMacro(previous)
	}
	result.Guid = update.GetGuid()
	result.Name = update.GetName()
	result.Mode = proto.Clone(update.GetMode()).(*logicpb.MacroMode)
	result.CameraBindings = append([]string(nil), update.GetCameraBindings()...)
	if result.Conditions == nil {
		result.Conditions = map[int32]*logicpb.MacroCondition{}
	}
	for key, condition := range update.GetConditions() {
		if condition.GetCondition() == nil {
			delete(result.Conditions, key)
		} else {
			result.Conditions[key] = proto.Clone(condition).(*logicpb.MacroCondition)
		}
	}
	if result.Rules == nil {
		result.Rules = map[int32]*logicpb.MacroRule{}
	}
	for key, rule := range update.GetRules() {
		if rule.GetType() == nil {
			delete(result.Rules, key)
		} else {
			result.Rules[key] = proto.Clone(rule).(*logicpb.MacroRule)
		}
	}
	return result
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:1374-1427,1855-1885 — проверка FULL,
// затем удаление, изменение и добавление в одном редакторе. Отказ не фиксирует редактор.
func (ls logicServer) ChangeMacros(ctx context.Context, req *logicpb.ChangeMacrosRequest) (*logicpb.ChangeMacrosResponse, error) {
	s := ls.s
	forwardedResp := &logicpb.ChangeMacrosResponse{}
	if forwarded, err := s.forwardMacros(ctx, "change", req, forwardedResp); forwarded {
		return forwardedResp, err
	}
	roles := s.callerRoles(ctx)
	s.mu.Lock()
	changed := false
	defer func() {
		s.mu.Unlock()
		if changed && s.replica.enabled.Load() {
			s.scheduleLogicReplicaSync()
		}
	}()
	for _, id := range req.GetRemovedMacros() {
		if !s.hasFullMacroAccess(roles, id) {
			return nil, status.Error(codes.NotFound, "macro not found")
		}
	}
	for _, macro := range req.GetModifiedMacros() {
		if !s.hasFullMacroAccess(roles, macro.GetGuid()) {
			return nil, status.Error(codes.NotFound, "macro not found")
		}
	}
	for _, macro := range req.GetAddedMacros() {
		if !s.hasFullMacroAccess(roles, macro.GetGuid()) {
			return nil, status.Error(codes.PermissionDenied, "Permission denied")
		}
	}
	for _, id := range req.GetRemovedMacros() {
		if s.macros[id] == nil {
			return nil, status.Errorf(codes.InvalidArgument, "Can't find macro with id to remove: %s", id)
		}
	}
	for _, macro := range append(append([]*logicpb.MacroConfig{}, req.GetModifiedMacros()...), req.GetAddedMacros()...) {
		if err := validateMacro(macro); err != nil {
			return nil, err
		}
	}

	next := make(map[string]*logicpb.MacroConfig, len(s.macros))
	for id, macro := range s.macros {
		next[id] = macro
	}
	for _, id := range req.GetRemovedMacros() {
		delete(next, id)
	}
	for _, macro := range req.GetModifiedMacros() {
		next[macro.GetGuid()] = mergeMacro(next[macro.GetGuid()], macro)
	}
	for _, macro := range req.GetAddedMacros() {
		next[macro.GetGuid()] = cloneMacro(macro)
	}
	// NGP: ../ngp.axxon/BL/NativeBL/MacrosHolder.cpp:30-72,151-160 — событие создаётся
	// только при фактической разнице макроса; no-op на Hg не меняет пакет и не даёт события.
	changedIDs := map[string]bool{}
	for _, id := range req.GetRemovedMacros() {
		changedIDs[id] = true
	}
	for _, macro := range req.GetModifiedMacros() {
		changedIDs[macro.GetGuid()] = true
	}
	for _, macro := range req.GetAddedMacros() {
		changedIDs[macro.GetGuid()] = true
	}
	orderedIDs := make([]string, 0, len(changedIDs))
	for id := range changedIDs {
		orderedIDs = append(orderedIDs, id)
	}
	sort.Strings(orderedIDs)
	var events []*logicpb.MacroConfigEvent
	for _, id := range orderedIDs {
		before, existed := s.macros[id]
		after, exists := next[id]
		switch {
		case existed && exists && proto.Equal(before, after):
			continue
		case !existed && exists:
			events = append(events, &logicpb.MacroConfigEvent{Macro: id, Incident: logicpb.MacroConfigEvent_ADDED})
		case existed && !exists:
			events = append(events, &logicpb.MacroConfigEvent{Macro: id, Incident: logicpb.MacroConfigEvent_REMOVED})
		default:
			events = append(events, &logicpb.MacroConfigEvent{Macro: id, Incident: logicpb.MacroConfigEvent_CHANGED})
		}
	}
	s.macros = next
	if len(events) > 0 {
		changed = true
		s.macroRevision++
		etag := fmt.Sprintf("%040x", s.macroRevision)
		now := time.Now()
		for _, event := range events {
			if event.GetIncident() == logicpb.MacroConfigEvent_REMOVED {
				delete(s.macroTriggers, event.GetMacro())
			} else {
				// Стенд: docs/dev-notes/работа/stand_p33_main.out.txt:31-46 — m_triggers отстаёт;
				// окно задаёт ручка, ноль означает немедленную видимость.
				s.macroTriggers[event.GetMacro()] = now.Add(s.macroLaunchWindow)
			}
			s.PublishEvent(newMacroConfigEvent(event.GetMacro(), event.GetIncident(), etag))
		}
	}
	return &logicpb.ChangeMacrosResponse{}, nil
}

// NGP: ../ngp.axxon/BL/NativeBL/LogicService.cpp:1441-1456 — запуск требует FULL,
// несуществующий и ещё не попавший в m_triggers макрос наружу дают INTERNAL Operation failed.
// NGP: ../ngp.axxon/BL/LogicServer/MacrosManager.cpp:99-123 — ручной запуск не проверяет enabled.
func (ls logicServer) LaunchMacro(ctx context.Context, req *logicpb.LaunchMacroRequest) (*logicpb.LaunchMacroResponse, error) {
	s := ls.s
	forwardedResp := &logicpb.LaunchMacroResponse{}
	if forwarded, err := s.forwardMacros(ctx, "launch", req, forwardedResp); forwarded {
		return forwardedResp, err
	}
	caller, authenticated := s.callerToken(ctx)
	roles := []string{builtinAdminRole}
	if authenticated {
		roles = caller.roleIDs
	}
	s.mu.Lock()
	var events []*eventspb.Event
	defer func() {
		s.mu.Unlock()
		s.relayMacroEvents(events)
	}()
	if !s.hasFullMacroAccess(roles, req.GetMacroId()) {
		return nil, status.Error(codes.PermissionDenied, "Permission denied")
	}
	if s.macros[req.GetMacroId()] == nil || time.Now().Before(s.macroTriggers[req.GetMacroId()]) {
		return nil, status.Error(codes.Internal, "Operation failed")
	}
	login := ""
	if user := s.security.Users[caller.userID]; user != nil {
		login = user.GetLogin()
	}
	events = s.runMacroLocked(s.macros[req.GetMacroId()], time.Now(), eventspb.MacroEvent_MIT_MANUAL, login)
	return &logicpb.LaunchMacroResponse{}, nil
}
