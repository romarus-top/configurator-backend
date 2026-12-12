package fakengp

import (
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

const (
	journalPortionSize = 1000
	journalTimeLayout  = "20060102T150405.000000"
)

type journalRecord struct {
	node, guid    string
	at, visibleAt time.Time
	event         *eventspb.Event
	cameraAP      string
	needsCamera   bool
	bookmark      *eventspb.Bookmark
}

func makeJournalRecord(node string, at time.Time, event *eventspb.Event, body proto.Message) journalRecord {
	record := journalRecord{node: node, at: at, event: event}
	message := body.ProtoReflect()
	if field := message.Descriptor().Fields().ByName("guid"); field != nil {
		record.guid = message.Get(field).String()
	}
	// NGP: ../ngp.axxon/BL/NativeBL/EventPermissions.h:20-27, :53-97,
	// EventPermissions.cpp:57-112 — права строятся заново из тела события.
	switch body := body.(type) {
	case *eventspb.DetectorEvent:
		record.cameraAP = body.GetOriginExt().GetAccessPoint()
		record.needsCamera = true
	case *eventspb.Alert:
		record.cameraAP = body.GetCamera().GetAccessPoint()
		record.needsCamera = true
	case *eventspb.Bookmark:
		record.cameraAP = body.GetCamera().GetAccessPoint()
		record.needsCamera = true
		record.bookmark = body
	case *eventspb.MacroEvent:
		record.cameraAP = body.GetCamera().GetAccessPoint()
		record.needsCamera = body.GetCamera() != nil
	}
	return record
}

type journalState struct {
	records       []journalRecord
	nodeFailures  map[string]int // число порций отказавшего узла до пакета ошибки
	streamFailure *int           // число порций домена до UNAVAILABLE
	auditDelay    time.Duration
}

type journalNodeRead struct {
	node              string
	filters           []*eventspb.SearchFilter
	rows              []journalReadRow
	offset, remaining uint64
	packets           int
}

type journalReadRow struct {
	journalRecord
	allowed bool
}

// ReadEvents пересылает порции узлов раундами. Порядок узлов в подделке фиксирован для тестов.
// NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:206-273, :283-329, :752-786.
func (s *Server) ReadEvents(req *eventspb.ReadEventsRequest, stream grpc.ServerStreamingServer[eventspb.ReadEventsResponse]) error {
	caller, ok := s.callerToken(stream.Context())
	if !ok {
		return status.Error(codes.Unauthenticated, "сессия журнала не найдена")
	}
	reads, known, faults := s.planJournalRead(req, caller)
	portion := uint64(journalPortionSize)
	if req.GetLimit() != 0 {
		portion = min(portion, req.GetLimit())
	}
	sent := 0
	if faults.streamFailure != nil && *faults.streamFailure == sent {
		return status.Error(codes.Unavailable, "прерван поток журнала")
	}
	for len(reads) != 0 {
		next := reads[:0]
		for _, read := range reads {
			if err := stream.Context().Err(); err != nil {
				return status.FromContextError(err).Err()
			}
			failAfter, simulateFailure := faults.nodeFailures[read.node]
			var resp *eventspb.ReadEventsResponse
			if !known[read.node] || s.nodeUnavailable(read.node) || simulateFailure && read.packets == failAfter {
				resp = unreachableJournalPacket(read.filters)
			} else {
				var more bool
				resp, more = read.readPortion(portion, req.GetLimit() != 0)
				if more || simulateFailure && read.packets == failAfter {
					next = append(next, read)
				}
			}
			if err := stream.Send(resp); err != nil {
				return err
			}
			sent++
			if faults.streamFailure != nil && sent == *faults.streamFailure {
				return status.Error(codes.Unavailable, "прерван поток журнала")
			}
		}
		reads = next
	}
	return nil
}

func (read *journalNodeRead) readPortion(portion uint64, limited bool) (*eventspb.ReadEventsResponse, bool) {
	read.packets++
	size := portion
	if limited {
		size = min(size, read.remaining)
	}
	start := read.offset
	resp := &eventspb.ReadEventsResponse{}
	// NGP: ../ngp.axxon/BL/NativeBL/NodeEventHistoryService.cpp:162-190, :845-850 —
	// смещение учитывает и скрытые строки, а лимит применяется к видимым.
	for read.offset < uint64(len(read.rows)) && uint64(len(resp.Items)) < size {
		row := read.rows[read.offset]
		read.offset++
		if row.allowed {
			resp.Items = append(resp.Items, row.event)
		}
	}
	count := uint64(len(resp.Items))
	if read.offset > start {
		resp.NextOffset = wrapperspb.UInt64(read.offset)
	}
	if limited {
		read.remaining -= count
	}
	// Полная порция запускает следующий раунд. При исчерпанном лимите он отвечает пустым
	// пакетом (П-С-154). Короткая порция завершает узел, даже если смещение продвинулось.
	return resp, count == portion
}

// NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:19-28, :265-273.
func unreachableJournalPacket(filters []*eventspb.SearchFilter) *eventspb.ReadEventsResponse {
	resp := &eventspb.ReadEventsResponse{}
	for _, filter := range filters {
		resp.UnreachableSubjects = append(resp.UnreachableSubjects, filter.GetSubjects()...)
	}
	return resp
}

func (s *Server) planJournalRead(req *eventspb.ReadEventsRequest, caller token) ([]*journalNodeRead, map[string]bool, journalState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	known := s.journalNodesLocked()
	targets := s.journalTargetsLocked(req, known)
	from, beginOK := parseTextEventTime(req.GetRange().GetBeginTime())
	to, endOK := parseTextEventTime(req.GetRange().GetEndTime())
	if beginOK && endOK && from.Before(to) && !req.GetInternal() {
		now := s.opts.Now()
		access := make(map[string]bool)
		for _, row := range s.journal.records {
			target := targets[row.node]
			// NGP: ../ngp.axxon/Notification/EventDatabase/CEventReader.cpp:286-325 — полуинтервал [begin, end).
			if target == nil || row.at.Before(from) || !row.at.Before(to) || now.Before(row.visibleAt) || !journalMatches(row.event, target.filters) {
				continue
			}
			target.rows = append(target.rows, journalReadRow{row, s.journalAllowedLocked(row, caller.roleIDs, access)})
		}
	}
	reads := make([]*journalNodeRead, 0, len(targets))
	for _, target := range targets {
		target.offset, target.remaining = req.GetOffset(), req.GetLimit()
		slices.SortStableFunc(target.rows, func(a, b journalReadRow) int {
			if req.GetDescending() {
				return b.at.Compare(a.at)
			}
			return a.at.Compare(b.at)
		})
		reads = append(reads, target)
	}
	slices.SortFunc(reads, func(a, b *journalNodeRead) int { return strings.Compare(a.node, b.node) })
	return reads, known, journalState{nodeFailures: s.journal.nodeFailures, streamFailure: s.journal.streamFailure}
}

func (s *Server) journalNodesLocked() map[string]bool {
	known := map[string]bool{}
	if s.store == nil {
		for _, node := range s.opts.Nodes {
			known[node] = true
		}
		return known
	}
	for _, unit := range s.store.Units {
		if unit.Kind == "server" && unit.Props["allocated"] == true {
			known[unit.UID] = true
		}
	}
	return known
}

// NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:342-381 — явные узлы получают
// исходные фильтры. Остальные получают только фильтры с AP, если из них возникли цели.
func (s *Server) journalTargetsLocked(req *eventspb.ReadEventsRequest, known map[string]bool) map[string]*journalNodeRead {
	targets := map[string]*journalNodeRead{}
	filters := req.GetFilters().GetFilters()
	for _, description := range req.GetNodeDescriptions() {
		if node := description.GetNodeName(); node != "" {
			targets[node] = &journalNodeRead{node: node, filters: slices.Clone(filters)}
		}
	}
	for _, filter := range filters {
		if len(filter.GetSubjects()) == 0 {
			continue
		}
		node := s.journalSubjectNodeLocked(filter.GetSubjects(), known)
		if targets[node] == nil {
			targets[node] = &journalNodeRead{node: node}
		}
		targets[node].filters = append(targets[node].filters, filter)
	}
	if len(targets) == 0 {
		// Стенд: docs/dev-notes/работа/stand_p4_down.out.txt:88-106 — исчезнувший из
		// карты узел при чтении без AP не даёт ни записей, ни пакета ошибки.
		for node := range known {
			if !s.nodeUnavailable(node) {
				targets[node] = &journalNodeRead{node: node, filters: filters}
			}
		}
	}
	return targets
}

func (s *Server) journalSubjectNodeLocked(subjects []string, known map[string]bool) string {
	for _, ap := range subjects {
		if rest, ok := strings.CutPrefix(ap, "hosts/"); ok {
			if node, _, _ := strings.Cut(rest, "/"); node != "" {
				return node
			}
		}
		// В наборе подделки часть точек доступа задана UUID без имени узла.
		if known[ap] {
			return ap
		}
		if s.store == nil {
			continue
		}
		for _, camera := range s.store.Cameras {
			if camera.VideoAP == ap {
				return camera.NodeUID
			}
		}
		for _, detector := range s.store.Detectors {
			if detectorAccessPoint(detector) == ap {
				return detector.NodeUID
			}
		}
		for _, storage := range s.store.Storages {
			if storage.UID == ap {
				return storage.NodeUID
			}
		}
	}
	return s.currentNodeLocked()
}

// NGP: ../ngp.axxon/Notification/EventDatabase/CFormalizer.cpp:407-438 — фильтры объединяются по ИЛИ,
// тип и все AP одного фильтра должны совпасть.
func journalMatches(event *eventspb.Event, filters []*eventspb.SearchFilter) bool {
	if len(filters) == 0 {
		return true
	}
	for _, filter := range filters {
		if filter.GetType() != 0 && filter.GetType() != event.GetEventType() {
			continue
		}
		if !slices.ContainsFunc(filter.GetSubjects(), func(ap string) bool { return !slices.Contains(event.GetSubjects(), ap) }) {
			return true
		}
	}
	return false
}

func (s *Server) journalAllowedLocked(record journalRecord, roles []string, access map[string]bool) bool {
	// NGP: ../ngp.axxon/BL/NativeBL/NodeEventHistoryService.cpp:194-205,
	// :725-742 — проверка отдельной записи без FEATURE_ACCESS_SYSTEM_JOURNAL.
	if record.needsCamera {
		allowed, cached := access[record.cameraAP]
		if !cached {
			allowed = s.journalCameraAccessLocked(record.cameraAP, roles)
			access[record.cameraAP] = allowed
		}
		if !allowed {
			return false
		}
	}
	if bookmark := record.bookmark; bookmark != nil {
		return s.journalArchiveAccessLocked(bookmark.GetArchive().GetAccessPoint(), roles) &&
			(bookmark.GetAccessLevel() != eventspb.Bookmark_CONFIDENTIAL ||
				s.hasFeatureRoles(roles, securitypb.EFeatureAccess_FEATURE_ACCESS_CONFIDENTIAL_BOOKMARKS))
	}
	return true
}

func (s *Server) journalCameraAccessLocked(ap string, roles []string) bool {
	if s.store != nil {
		for _, camera := range s.store.Cameras {
			if camera.VideoAP == ap || videoChannelUID(camera) == videoChannelUIDFromAP(ap) {
				level := s.cameraAccessRoles(roles, camera)
				// NGP: ../ngp.axxon/BL/NativeBL/PermissionsChecker.cpp:38-46 —
				// право архива есть у ONLY_ARCHIVE или начиная с ARCHIVE.
				return !s.store.Hidden[camera.VideoAP] &&
					(level == securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE || level >= securitypb.ECameraAccess_CAMERA_ACCESS_ARCHIVE)
			}
		}
	}
	return s.security.unrestricted(roles) && !s.opts.NoCameraFullAccess
}

func (s *Server) journalArchiveAccessLocked(ap string, roles []string) bool {
	if s.security.unrestricted(roles) {
		return true
	}
	for _, id := range roles {
		if role := s.security.Roles[id]; role != nil {
			access := role.Objects[ap].GetArchiveAccess()[ap]
			if access == securitypb.EArchiveAccess_ARCHIVE_ACCESS_UNSPECIFIED {
				access = role.Global.GetDefaultArchiveAccess()
			}
			if access == securitypb.EArchiveAccess_ARCHIVE_ACCESS_FULL {
				return true
			}
		}
	}
	return false
}
