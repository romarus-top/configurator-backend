package journal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

var journalTime = time.Date(2026, 12, 12, 7, 0, 0, 123456000, time.UTC)

const (
	nodeA      = "20000001-0000-4000-8000-000000000000"
	nodeB      = "20000002-0000-4000-8000-000000000000"
	cameraAP   = "journal-camera"
	detectorAP = "journal-detector"
)

type eventReadFunc func(context.Context, ngp.EventQuery, func(ngp.EventPortion) error) error

func (f eventReadFunc) ReadEvents(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
	return f(ctx, q, consume)
}

type indexReadFunc func(context.Context, ngp.Session) (*index.Index, error)

func (f indexReadFunc) Index(ctx context.Context, sess ngp.Session) (*index.Index, error) {
	return f(ctx, sess)
}

func journalIndex(t *testing.T, secondState string) *index.Index {
	t.Helper()
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "journal-domain"},
		Nodes: []index.Node{
			{UID: nodeA, ID: nodeA, Allocated: true, State: "STARTED"},
			{UID: nodeB, ID: nodeB, Allocated: true, State: secondState},
		},
		Devices:   []index.Device{{UID: "journal-device", NodeUID: nodeA}},
		Cameras:   []index.Camera{{AccessPoint: cameraAP, DeviceID: "journal-device"}},
		Detectors: []index.Detector{{UID: detectorAP, AccessPoint: detectorAP, CameraAP: cameraAP}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return idx
}

func auditRow(t *testing.T, id string, at time.Time, aps ...string) *events.Event {
	t.Helper()
	body := &events.AuditEvent{Guid: id, Timestamp: at.Format(time.RFC3339Nano)}
	for _, ap := range aps {
		body.Components = append(body.Components, &events.ComponentRef{AccessPoint: ap})
	}
	any, err := anypb.New(body)
	if err != nil {
		t.Fatal(err)
	}
	return &events.Event{EventType: events.EEventType_ET_Audit, Body: any, Subjects: aps}
}

func portionRead(portions ...[]*events.Event) eventReadFunc {
	return func(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		for _, items := range portions {
			var rows []*events.Event
			for _, item := range items {
				var body events.AuditEvent
				if err := item.Body.UnmarshalTo(&body); err != nil {
					return err
				}
				at, err := time.Parse(time.RFC3339Nano, body.Timestamp)
				if err != nil {
					return err
				}
				if !at.Before(q.From) && at.Before(q.Until) &&
					(len(q.Subjects) == 0 || slices.ContainsFunc(q.Subjects, func(ap string) bool {
						return slices.Contains(item.Subjects, ap)
					})) {
					rows = append(rows, item)
				}
			}
			if err := consume(ngp.EventPortion{Items: rows}); err != nil {
				return err
			}
		}
		return nil
	}
}

func testReader(idx *index.Index, read eventReadFunc) Reader {
	return Reader{Events: read, Index: indexReadFunc(func(context.Context, ngp.Session) (*index.Index, error) {
		return idx, nil
	})}
}

func pageOf(t *testing.T, r Reader, f Filter, cursor string, limit int) Page {
	t.Helper()
	page, err := r.Page(t.Context(), ngp.Session{}, f, cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func assertIDs(t *testing.T, entries []Entry, want ...string) {
	t.Helper()
	var got []string
	for _, entry := range entries {
		got = append(got, entry.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ID = %v, ожидаются %v", got, want)
	}
}

func TestMergeNodesEqualTimes(t *testing.T) {
	at := journalTime
	r := testReader(journalIndex(t, "STARTED"), portionRead(
		[]*events.Event{auditRow(t, "a", at), auditRow(t, "e", at)},
		[]*events.Event{auditRow(t, "new", at.Add(time.Microsecond)), auditRow(t, "c", at)},
		[]*events.Event{auditRow(t, "d", at), auditRow(t, "old", at.Add(-time.Microsecond))},
	))
	assertIDs(t, pageOf(t, r, Filter{}, "", 10).Items, "new", "e", "d", "c", "a", "old")
}

func TestCursorStableOnInsert(t *testing.T) {
	at := journalTime
	a, b, c := auditRow(t, "a", at), auditRow(t, "b", at), auditRow(t, "c", at)
	idx := journalIndex(t, "STARTED")
	first := pageOf(t, testReader(idx, portionRead([]*events.Event{b, a, c})), Filter{}, "", 2)
	assertIDs(t, first.Items, "c", "b")
	if first.NextCursor == "" {
		t.Fatal("нет курсора второй страницы")
	}
	second := pageOf(t, testReader(idx, portionRead(
		[]*events.Event{auditRow(t, "new", at.Add(time.Microsecond)), a, b, c},
	)), Filter{}, first.NextCursor, 1)
	assertIDs(t, second.Items, "a")
	if second.Truncated || second.NextCursor != "" {
		t.Fatalf("последняя страница обрезана: %+v", second)
	}
}

func TestCursorOtherFilterInvalid(t *testing.T) {
	idx := journalIndex(t, "STARTED")
	r := testReader(idx, portionRead([]*events.Event{auditRow(t, "a", journalTime), auditRow(t, "b", journalTime)}))
	first := pageOf(t, r, Filter{Category: "audit"}, "", 1)
	for _, token := range []string{first.NextCursor, "чужой"} {
		if _, err := r.Page(t.Context(), ngp.Session{}, Filter{Category: "info"}, token, 1); !errors.Is(err, ErrInvalidCursor) {
			t.Fatalf("ошибка курсора = %v", err)
		}
	}
}

func TestExpiredJournalCursor(t *testing.T) {
	r := testReader(journalIndex(t, "STARTED"), portionRead(
		[]*events.Event{auditRow(t, "a", journalTime), auditRow(t, "b", journalTime)},
	))
	first := pageOf(t, r, Filter{}, "", 1)
	raw, err := base64.RawURLEncoding.DecodeString(first.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var mark cursorMark
	if err := json.Unmarshal(raw, &mark); err != nil {
		t.Fatal(err)
	}
	mark.Exp = time.Now().Add(-time.Minute).Unix()
	raw, err = json.Marshal(mark)
	if err != nil {
		t.Fatal(err)
	}
	expired := base64.RawURLEncoding.EncodeToString(raw)
	if _, err := r.Page(t.Context(), ngp.Session{}, Filter{}, expired, 1); !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("ошибка просроченного курсора = %v", err)
	}
}

func TestNodeOfflineBeforeReadSkipped(t *testing.T) {
	idx := journalIndex(t, "STOPPED")
	row := auditRow(t, "online", journalTime)
	r := testReader(idx, func(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		rows := []*events.Event{row}
		if slices.Contains(q.Nodes, nodeB) || len(q.Nodes) == 0 {
			rows = append(rows, auditRow(t, "offline", journalTime))
		}
		return consume(ngp.EventPortion{Items: rows, UnreachableSubjects: []string{nodeB}})
	})
	assertIDs(t, pageOf(t, r, Filter{}, "", 10).Items, "online")
}

func TestDuplicateIDDropped(t *testing.T) {
	row := auditRow(t, "same", journalTime)
	r := testReader(journalIndex(t, "STARTED"), portionRead(
		[]*events.Event{row, row}, []*events.Event{row, auditRow(t, "older", journalTime.Add(-time.Second))},
	))
	page := pageOf(t, r, Filter{}, "", 2)
	assertIDs(t, page.Items, "same", "older")
	if page.Truncated {
		t.Fatal("дубли заняли место в лимите")
	}
}

func TestDeviceRelated(t *testing.T) {
	idx := journalIndex(t, "STARTED")
	cam, _ := idx.ByNGP(cameraAP)
	related := auditRow(t, "related", journalTime, detectorAP)
	direct := auditRow(t, "direct", journalTime, cameraAP)
	other := auditRow(t, "other", journalTime, "other-device")
	read := portionRead([]*events.Event{related, direct, other})
	r := testReader(idx, read)
	assertIDs(t, pageOf(t, r, Filter{DeviceID: cam.UID}, "", 10).Items, "related", "direct")
	detector, _ := idx.ByNGP(detectorAP)
	r = testReader(idx.For(func(uid string) bool { return uid != detector.UID && uid != cam.UID }), read)
	page := pageOf(t, r, Filter{}, "", 10)
	assertIDs(t, page.Items, "other")
	if page.WithheldCount != nil {
		t.Fatalf("withheldCount = %v при скрытой камере", *page.WithheldCount)
	}
}

func TestDeviceRelatedUsesHistoricalCameraAP(t *testing.T) {
	const removed = "removed-camera-ap"
	r := testReader(journalIndex(t, "STARTED"), portionRead([]*events.Event{
		auditRow(t, "historical", journalTime, removed), auditRow(t, "active", journalTime, cameraAP),
	}))
	assertIDs(t, pageOf(t, r, Filter{DeviceID: extid.FromNGP(removed)}, "", 10).Items, "historical")
}

func TestDeviceFilterSkipsFreeNode(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "journal-domain"},
		Nodes: []index.Node{
			{UID: nodeA, ID: nodeA, Allocated: true, State: "STARTED"},
			{UID: nodeB, ID: nodeB, State: "STOPPED"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := testReader(idx, func(context.Context, ngp.EventQuery, func(ngp.EventPortion) error) error {
		t.Fatal("AP свободного узла попала в ReadEvents")
		return nil
	})
	assertIDs(t, pageOf(t, r, Filter{DeviceID: nodeB}, "", 10).Items)
}

func TestWithheldCountChecksCamerasAttachedToFreeNode(t *testing.T) {
	idx, err := index.Build(index.Snapshot{
		Domain: index.Domain{UID: "journal-domain"},
		Nodes: []index.Node{
			{UID: nodeA, ID: nodeA, Allocated: true, State: "STARTED"},
			{UID: nodeB, ID: nodeB, State: "STOPPED"},
		},
		Devices: []index.Device{{UID: "journal-device", NodeUID: nodeB}},
		Cameras: []index.Camera{{AccessPoint: cameraAP, DeviceID: "journal-device"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	camera, ok := idx.ByNGP(cameraAP)
	if !ok {
		t.Fatal("камера должна остаться в индексе")
	}
	r := testReader(idx.For(func(uid string) bool { return uid != camera.UID }), portionRead())
	if got := pageOf(t, r, Filter{}, "", 10).WithheldCount; got != nil {
		t.Fatalf("withheldCount = %d при скрытой камере свободного узла", *got)
	}
}

func TestToInclusive(t *testing.T) {
	at := journalTime
	r := testReader(journalIndex(t, "STARTED"), portionRead([]*events.Event{
		auditRow(t, "newer", at.Add(time.Microsecond)), auditRow(t, "at", at),
		auditRow(t, "older", at.Add(-time.Microsecond)),
	}))
	assertIDs(t, pageOf(t, r, Filter{From: at, To: at}, "", 10).Items, "at")
}

func TestLimitTruncated(t *testing.T) {
	r := testReader(journalIndex(t, "STARTED"), portionRead(
		[]*events.Event{auditRow(t, "a", journalTime), auditRow(t, "b", journalTime)},
	))
	page := pageOf(t, r, Filter{}, "", 1)
	assertIDs(t, page.Items, "b")
	if !page.Truncated || page.NextCursor == "" || page.WithheldCount == nil || *page.WithheldCount != 0 {
		t.Fatalf("метаданные страницы = %+v", page)
	}
}

func TestPageKeepsNewestAcrossManyPortions(t *testing.T) {
	tie := auditRow(t, "tie", journalTime)
	var portions [][]*events.Event
	for range 9 {
		portions = append(portions, []*events.Event{tie})
	}
	portions = append(portions, []*events.Event{
		auditRow(t, "newest", journalTime.Add(time.Second)), auditRow(t, "old", journalTime.Add(-time.Second)),
	})
	r := testReader(journalIndex(t, "STARTED"), portionRead(portions...))
	page := pageOf(t, r, Filter{}, "", 2)
	assertIDs(t, page.Items, "newest", "tie")
	if !page.Truncated {
		t.Fatal("старая запись из последней порции должна обрезаться")
	}
}

func TestStream(t *testing.T) {
	first, second := auditRow(t, "b", journalTime), auditRow(t, "a", journalTime)
	r := testReader(journalIndex(t, "STARTED"), portionRead(
		[]*events.Event{second, first}, []*events.Event{second},
	))
	var rows []Entry
	err := r.Stream(t.Context(), ngp.Session{}, Filter{}, func(entry Entry) error {
		rows = append(rows, entry)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, rows, "b", "a")

	stopped := errors.New("запись прервана")
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, func(Entry) error { return stopped }); !errors.Is(err, stopped) {
		t.Fatalf("ошибка записи = %v", err)
	}

	r.Events = eventReadFunc(func(_ context.Context, _ ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		if err := consume(ngp.EventPortion{Items: []*events.Event{first}}); err != nil {
			return err
		}
		return status.Error(codes.Unavailable, "обрыв")
	})
	// Запись до обрыва Stream может уже выдать: CSV тогда обрывается без
	// завершающего фрагмента (В-162), а ошибка обязательна.
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, func(Entry) error { return nil }); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("ошибка обрыва = %v", err)
	}
}

// Stream читает узлы отдельно и отдаёт запись, как только все узлы
// подтвердили, что более свежих записей у них нет. Узел A не отдаёт
// последнюю порцию, пока Stream не выдал первую запись: буфер всего
// отбора здесь дал бы взаимную блокировку.
func TestStreamEmitsBeforeEOF(t *testing.T) {
	at := func(seconds int) time.Time { return journalTime.Add(time.Duration(seconds) * time.Second) }
	release := make(chan struct{})
	var calls []string
	var callsMu sync.Mutex
	r := testReader(journalIndex(t, "STARTED"), func(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		if len(q.Nodes) != 1 {
			t.Errorf("узлы вызова = %v, ожидали один узел", q.Nodes)
			return nil
		}
		callsMu.Lock()
		calls = append(calls, q.Nodes[0])
		callsMu.Unlock()
		if q.Nodes[0] == nodeB {
			return consume(ngp.EventPortion{Items: []*events.Event{auditRow(t, "b4", at(4)), auditRow(t, "b2", at(2))}})
		}
		if err := consume(ngp.EventPortion{Items: []*events.Event{auditRow(t, "a5", at(5)), auditRow(t, "a3", at(3))}}); err != nil {
			return err
		}
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return consume(ngp.EventPortion{Items: []*events.Event{auditRow(t, "a1", at(1))}})
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var rows []Entry
	err := r.Stream(ctx, ngp.Session{}, Filter{}, func(entry Entry) error {
		rows = append(rows, entry)
		if entry.ID == "a5" {
			close(release)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, rows, "a5", "b4", "a3", "b2", "a1")
	slices.Sort(calls)
	if !slices.Equal(calls, []string{nodeA, nodeB}) {
		t.Fatalf("вызовы по узлам = %v", calls)
	}
}

// Повтор записи соседствует с оригиналом в порядке (at, id), поэтому
// Stream отсеивает его без множества всех выданных ID.
func TestStreamDropsRepeatsAcrossNodesAndPortions(t *testing.T) {
	row := auditRow(t, "same", journalTime)
	r := testReader(journalIndex(t, "STARTED"), func(_ context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		if err := consume(ngp.EventPortion{Items: []*events.Event{row}}); err != nil {
			return err
		}
		return consume(ngp.EventPortion{Items: []*events.Event{row, auditRow(t, "old", journalTime.Add(-time.Second))}})
	})
	var rows []Entry
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, func(entry Entry) error {
		rows = append(rows, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertIDs(t, rows, "same", "old")
}

func TestStreamNodeFailureStopsOthers(t *testing.T) {
	r := testReader(journalIndex(t, "STARTED"), func(ctx context.Context, q ngp.EventQuery, _ func(ngp.EventPortion) error) error {
		if q.Nodes[0] == nodeB {
			return status.Error(codes.Unavailable, "узел недоступен")
		}
		<-ctx.Done()
		return status.FromContextError(ctx.Err()).Err()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := r.Stream(ctx, ngp.Session{}, Filter{}, func(Entry) error { return nil }); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("ошибка = %v, ожидали ErrIncomplete", err)
	}
}
