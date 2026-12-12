package ngp

import (
	"context"
	"errors"
	"io"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

// EventQuery задаёт полуинтервал и точки доступа истории. Subjects объединяются по ИЛИ.
type EventQuery struct {
	From, Until time.Time
	Nodes       []string
	Subjects    []string
}

// EventPortion — один ответ доменного потока. Имени узла в ответе NGP нет.
type EventPortion struct {
	Items               []*events.Event
	UnreachableSubjects []string
}

var journalEventTypes = [...]events.EEventType{
	events.EEventType_ET_ACFAEvent,
	events.EEventType_ET_Alert,
	events.EEventType_ET_AlertState,
	events.EEventType_ET_ArchiveReplicationProgressEvent,
	events.EEventType_ET_Audit,
	events.EEventType_ET_CameraArmStateEvent,
	events.EEventType_ET_CounterEvent,
	events.EEventType_ET_CpuOverloadedEvent,
	events.EEventType_ET_DetectorEvent,
	events.EEventType_ET_ExportEvent,
	events.EEventType_ET_HidEvent,
	events.EEventType_ET_IntegrityEvent,
	events.EEventType_ET_IpDeviceStateChangedEvent,
	events.EEventType_ET_LDAPSynchronizationStateChangedEvent,
	events.EEventType_ET_LoosingVmdaData,
	events.EEventType_ET_MacroEvent,
	events.EEventType_ET_NotificationExternal,
	events.EEventType_ET_PTZEvent,
	events.EEventType_ET_ReplicationStateEvent,
	events.EEventType_ET_StateControlStateChangeEvent,
	events.EEventType_ET_StorageVolumeHealth,
	events.EEventType_ET_TextEvent,
	events.EEventType_ET_TimeSyncEvent,
	events.EEventType_ET_UserLockedEvent,
}

// ReadEvents читает поток до EOF с токеном из ctx. Продолжения узлов NGP
// запрашивает сам, поэтому запрос не несёт ни лимит, ни смещение.
func (c *Conn) ReadEvents(ctx context.Context, query EventQuery, consume func(EventPortion) error) error {
	const timestampLayout = "20060102T150405.000000"
	req := &events.ReadEventsRequest{
		Range: &primitive.TimeRange{
			BeginTime: query.From.UTC().Format(timestampLayout),
			EndTime:   query.Until.UTC().Format(timestampLayout),
		},
		Descending: true,
		Filters:    &events.SearchFilterArray{},
	}
	for _, node := range query.Nodes {
		req.NodeDescriptions = append(req.NodeDescriptions, &events.NodeDescription{NodeName: node})
	}
	for _, kind := range journalEventTypes {
		if len(query.Subjects) == 0 {
			req.Filters.Filters = append(req.Filters.Filters, &events.SearchFilter{Type: kind})
		}
		// NGP соединяет subjects внутри фильтра через И, а фильтры через ИЛИ.
		for _, ap := range query.Subjects {
			req.Filters.Filters = append(req.Filters.Filters, &events.SearchFilter{Type: kind, Subjects: []string{ap}})
		}
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := events.NewEventHistoryServiceClient(c.cc).ReadEvents(ctx, req)
	if err != nil {
		return err
	}
	for {
		packet, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := consume(EventPortion{
			Items: packet.GetItems(), UnreachableSubjects: packet.GetUnreachableSubjects(),
		}); err != nil {
			return err
		}
	}
}
