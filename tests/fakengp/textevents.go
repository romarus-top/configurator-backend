package fakengp

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// controlTextEvent кладёт одну текстовую строку в журнал и в живой поток типа 28.
// NGP: ../ngp.axxon/mmss/DeviceIpint_3/CTextEventSource.cpp:371-389, :662-690;
// предметы подписки — ../ngp.axxon/BL/NativeBL/EventTypeTraits.h:579-597.
// UNVERIFIED: HTTP-ручка принадлежит только подделке; на стенде источника POS не было
// (docs/dev-notes/работа/stand_p21_ptz_pos.out.txt:29-45).
func (s *Server) controlTextEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source        string   `json:"source"`
		Timestamp     string   `json:"timestamp"`
		Text          string   `json:"text"`
		JSON          string   `json:"json"`
		FullTuple     bool     `json:"fullTuple"`
		GroupID       string   `json:"groupId"`
		LinkedCameras []string `json:"linkedCameras"`
		Node          string   `json:"node"`
		Clear         bool     `json:"clear"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil || body.Source == "" {
		http.Error(w, "нужен непустой source и корректный JSON", http.StatusBadRequest)
		return
	}
	if body.Clear {
		s.mu.Lock()
		delete(s.textSamples, body.Source)
		kept := s.textEvents[:0]
		for _, event := range s.textEvents {
			if event.GetTextSource().GetAccessPoint() != body.Source {
				kept = append(kept, event)
			}
		}
		s.textEvents = kept
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{}\n"))
		return
	}
	s.mu.Lock()
	if body.Timestamp == "" {
		body.Timestamp = s.opts.Now().UTC().Format("20060102T150405.000")
	}
	if body.Node == "" {
		body.Node = s.currentNodeLocked()
	}
	s.mu.Unlock()
	if _, ok := parseTextEventTime(body.Timestamp); !ok {
		http.Error(w, "timestamp должен быть UTC вида 20060102T150405.000", http.StatusBadRequest)
		return
	}
	event := &eventspb.TextEvent{
		Guid: newPrivacyMaskUUID(), Timestamp: body.Timestamp,
		NodeInfo: &eventspb.NodeRef{Name: body.Node}, TextSource: &eventspb.ComponentRef{AccessPoint: body.Source},
		GroupId: body.GroupID,
	}
	if body.FullTuple {
		event.Entirety = eventspb.TextEvent_FullTuple
	}
	for _, camera := range body.LinkedCameras {
		ref := &eventspb.ComponentRef{AccessPoint: camera}
		event.LinkedCameras = append(event.LinkedCameras, ref)
		event.Links = append(event.Links, &eventspb.TextEvent_Link{AccessPoint: camera, Camera: ref})
	}
	event.Data = []*eventspb.TextEvent_TextTuple{{Timestamp: body.Timestamp, Text: body.Text, Json: body.JSON}}
	s.mu.Lock()
	s.dropPosSamplesLocked(body.Source)
	s.textEvents = append(s.textEvents, proto.Clone(event).(*eventspb.TextEvent))
	// UNVERIFIED: для сценария стенда журнал источника хранит последние 200 строк;
	// глубина журнала живого NGP зависит от его событийной базы (В-98).
	count := 0
	for _, item := range s.textEvents {
		if item.GetTextSource().GetAccessPoint() == body.Source {
			count++
		}
	}
	if count > 200 {
		kept := s.textEvents[:0]
		for _, item := range s.textEvents {
			if item.GetTextSource().GetAccessPoint() == body.Source && count > 200 {
				count--
				continue
			}
			kept = append(kept, item)
		}
		s.textEvents = kept
	}
	s.mu.Unlock()
	subjects := []string{event.GetEntirety().String(), body.Source}
	subjects = append(subjects, body.LinkedCameras...)
	s.PublishEvent(packEvent(eventspb.EEventType_ET_TextEvent, event, subjects...))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		GUID string `json:"guid"`
	}{GUID: event.GetGuid()})
}

// ReadTextEvents читает журнал по времени, источнику, узлу и тексту.
// NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:817-850 — доменный запрос объединяет узлы;
// limit/offset/next_offset и descending — proto/ngp/axxonsoft/bl/events/EventHistory.proto:238-253.
func (s *Server) ReadTextEvents(req *eventspb.ReadTextEventsRequest, stream grpc.ServerStreamingServer[eventspb.ReadTextEventsResponse]) error {
	begin, end, err := textEventRange(req)
	if err != nil {
		return err
	}
	s.mu.Lock()
	items := make([]*eventspb.TextEvent, 0, len(s.textEvents))
	for _, event := range s.textEvents {
		timestamp, ok := parseTextEventTime(event.GetTimestamp())
		if !ok || !begin.IsZero() && timestamp.Before(begin) || !end.IsZero() && timestamp.After(end) {
			continue
		}
		if !textEventMatchesNodes(event, req.GetNodeDescriptions()) || !textEventMatchesFilters(event, req.GetFilters()) {
			continue
		}
		items = append(items, proto.Clone(event).(*eventspb.TextEvent))
	}
	s.mu.Unlock()
	sort.SliceStable(items, func(i, j int) bool { return items[i].GetTimestamp() < items[j].GetTimestamp() })
	if req.GetDescending() {
		for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
			items[left], items[right] = items[right], items[left]
		}
	}
	start := min(uint64(len(items)), req.GetOffset())
	endIndex := uint64(len(items))
	if req.GetLimit() > 0 {
		endIndex = min(endIndex, start+req.GetLimit())
	}
	if start == endIndex {
		// NGP не пишет пакет, если запрос некуда разослать или узел вернул пустой результат
		// (../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:836-837; BroadcastSearch.h:80-81, :126-130).
		return nil
	}
	resp := &eventspb.ReadTextEventsResponse{Items: items[start:endIndex]}
	if endIndex < uint64(len(items)) {
		resp.NextOffset = wrapperspb.UInt64(endIndex)
	}
	return stream.Send(resp)
}

func textEventRange(req *eventspb.ReadTextEventsRequest) (time.Time, time.Time, error) {
	var begin, end time.Time
	var ok bool
	if value := req.GetRange().GetBeginTime(); value != "" {
		begin, ok = parseTextEventTime(value)
		if !ok {
			return begin, end, status.Error(codes.InvalidArgument, "invalid begin_time")
		}
	}
	if value := req.GetRange().GetEndTime(); value != "" {
		end, ok = parseTextEventTime(value)
		if !ok {
			return begin, end, status.Error(codes.InvalidArgument, "invalid end_time")
		}
	}
	return begin, end, nil
}

func parseTextEventTime(value string) (time.Time, bool) {
	for _, layout := range []string{"20060102T150405.999999999", "20060102T150405", time.RFC3339Nano} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func textEventMatchesNodes(event *eventspb.TextEvent, nodes []*eventspb.NodeDescription) bool {
	if len(nodes) == 0 {
		return true
	}
	for _, node := range nodes {
		if event.GetNodeInfo().GetName() == node.GetNodeName() {
			return true
		}
	}
	return false
}

func textEventMatchesFilters(event *eventspb.TextEvent, filters *eventspb.SearchTextFilterArray) bool {
	if len(filters.GetFilters()) == 0 {
		return true
	}
	for _, filter := range filters.GetFilters() {
		if textEventMatchesSubjects(event, filter.GetSubjects()) && textEventMatchesTexts(event, filter.GetTexts()) {
			return true
		}
	}
	return false
}

func textEventMatchesSubjects(event *eventspb.TextEvent, subjects []string) bool {
	if len(subjects) == 0 {
		return true
	}
	known := map[string]bool{event.GetTextSource().GetAccessPoint(): true}
	for _, camera := range event.GetLinkedCameras() {
		known[camera.GetAccessPoint()] = true
	}
	for _, link := range event.GetLinks() {
		known[link.GetAccessPoint()] = true
		known[link.GetCamera().GetAccessPoint()] = true
	}
	for _, subject := range subjects {
		if known[subject] {
			return true
		}
	}
	return false
}

func textEventMatchesTexts(event *eventspb.TextEvent, texts []string) bool {
	if len(texts) == 0 {
		return true
	}
	for _, tuple := range event.GetData() {
		for _, text := range texts {
			if strings.Contains(tuple.GetText(), text) {
				return true
			}
		}
	}
	return false
}
