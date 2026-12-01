package ngp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

// TextTuple — сырая строка драйвера POS и необязательный JSON.
type TextTuple struct {
	Timestamp time.Time
	Text      string
	JSON      string
}

// TextEvent — событие журнала без типов protobuf.
type TextEvent struct {
	GUID          string
	Timestamp     time.Time
	Node          string
	Source        string
	Entirety      string
	GroupID       string
	LinkedCameras []string
	Data          []TextTuple
}

// ReadTextEvents читает журнал по источнику и интервалу. При limit>0 запрашивает newest-first,
// обрезает до limit и разворачивает события обратно: результат идёт от старых к новым (Н-119).
func (c *Conn) ReadTextEvents(ctx context.Context, source string, from, to time.Time, limit int) ([]TextEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit < 0 {
		return nil, fmt.Errorf("ngp: отрицательный limit текстовых событий")
	}
	client := eventspb.NewEventHistoryServiceClient(c.cc)
	descending := limit > 0
	var offset uint64
	var out []TextEvent
	for {
		req := &eventspb.ReadTextEventsRequest{
			Range: &primitive.TimeRange{BeginTime: formatNGPTimestamp(from), EndTime: formatNGPTimestamp(to)},
			Limit: uint64(limit), Offset: offset, Descending: descending,
		}
		if source != "" {
			req.Filters = &eventspb.SearchTextFilterArray{Filters: []*eventspb.SearchTextFilter{{Subjects: []string{source}}}}
		}
		stream, err := client.ReadTextEvents(ctx, req)
		if err != nil {
			return nil, err
		}
		var nextOffset uint64
		hasNext := false
		for {
			page, err := stream.Recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, err
			}
			for _, event := range page.GetItems() {
				converted, err := textEventFromProto(event)
				if err != nil {
					return nil, err
				}
				out = append(out, converted)
			}
			if limit > 0 && len(out) >= limit {
				out = out[:limit]
				reverseTextEvents(out)
				return out, nil
			}
			if page.GetNextOffset() != nil {
				nextOffset = page.GetNextOffset().GetValue()
				hasNext = true
			}
		}
		// При пустом fanout NGP завершает поток без единого пакета
		// (../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:836-837).
		if !hasNext {
			if descending {
				reverseTextEvents(out)
			}
			return out, nil
		}
		offset = nextOffset
	}
}

func reverseTextEvents(events []TextEvent) {
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}
}

func textEventFromProto(event *eventspb.TextEvent) (TextEvent, error) {
	timestamp, err := parseNGPTimestamp(event.GetTimestamp())
	if err != nil {
		return TextEvent{}, err
	}
	out := TextEvent{
		GUID: event.GetGuid(), Timestamp: timestamp, Node: event.GetNodeInfo().GetName(),
		Source: event.GetTextSource().GetAccessPoint(), Entirety: event.GetEntirety().String(), GroupID: event.GetGroupId(),
	}
	seenCameras := map[string]bool{}
	for _, camera := range event.GetLinkedCameras() {
		if !seenCameras[camera.GetAccessPoint()] {
			out.LinkedCameras = append(out.LinkedCameras, camera.GetAccessPoint())
			seenCameras[camera.GetAccessPoint()] = true
		}
	}
	for _, link := range event.GetLinks() {
		camera := link.GetCamera().GetAccessPoint()
		if camera == "" {
			camera = link.GetAccessPoint()
		}
		if !seenCameras[camera] {
			out.LinkedCameras = append(out.LinkedCameras, camera)
			seenCameras[camera] = true
		}
	}
	for _, tuple := range event.GetData() {
		timestamp, err := parseNGPTimestamp(tuple.GetTimestamp())
		if err != nil {
			return TextEvent{}, err
		}
		out.Data = append(out.Data, TextTuple{Timestamp: timestamp, Text: tuple.GetText(), JSON: tuple.GetJson()})
	}
	return out, nil
}
