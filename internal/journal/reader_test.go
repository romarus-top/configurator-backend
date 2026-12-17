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

// detectorRow — событие детектора камеры: NGP скрывает такие события недоступной камеры, и фильтр
// видимости бакенда тоже (ADR-034, «Права»).
func detectorRow(t *testing.T, id string, at time.Time, detectorAP, cameraAP string) *events.Event {
	t.Helper()
	body := &events.DetectorEvent{Guid: id, Timestamp: at.Format(time.RFC3339Nano), EventType: "MotionDetected",
		State: events.DetectorEvent_BEGAN, DetectorExt: &events.ComponentRef{AccessPoint: detectorAP},
		OriginExt: &events.ComponentRef{AccessPoint: cameraAP}}
	any, err := anypb.New(body)
	if err != nil {
		t.Fatal(err)
	}
	return &events.Event{EventType: events.EEventType_ET_DetectorEvent, Body: any, Subjects: []string{detectorAP, cameraAP}}
}

func rowTimestamp(item *events.Event) (string, error) {
	var audit events.AuditEvent
	if item.Body.MessageIs(&audit) {
		err := item.Body.UnmarshalTo(&audit)
		return audit.Timestamp, err
	}
	var detector events.DetectorEvent
	err := item.Body.UnmarshalTo(&detector)
	return detector.Timestamp, err
}

func portionRead(portions ...[]*events.Event) eventReadFunc {
	return func(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		for _, items := range portions {
			var rows []*events.Event
			for _, item := range items {
				stamp, err := rowTimestamp(item)
				if err != nil {
					return err
				}
				at, err := time.Parse(time.RFC3339Nano, stamp)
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
	motion := detectorRow(t, "motion", journalTime, detectorAP, cameraAP)
	read := portionRead([]*events.Event{related, direct, other, motion})
	r := testReader(idx, read)
	assertIDs(t, pageOf(t, r, Filter{DeviceID: cam.UID}, "", 10).Items, "related", "motion", "direct")
	detector, _ := idx.ByNGP(detectorAP)
	// План 4, T-Права (docs/plans/4-журнал.md:133): без доступа к камере её детекторов нет, аудит есть —
	// NGP аудит тоже не скрывает (ADR-034, «Права»). Имя скрытого объекта аудит не получает.
	r = testReader(idx.For(func(uid string) bool { return uid != detector.UID && uid != cam.UID }), read)
	page := pageOf(t, r, Filter{}, "", 10)
	assertIDs(t, page.Items, "related", "other", "direct")
	for _, item := range page.Items {
		if item.DeviceName != "" && item.DeviceID == cam.UID {
			t.Errorf("аудит %s получил имя скрытой камеры %q", item.ID, item.DeviceName)
		}
	}
	if page.WithheldCount != nil {
		t.Fatalf("withheldCount = %v при скрытой камере", *page.WithheldCount)
	}
}

// В-179: отбор по детектору не включает записи родительской камеры; камера и поток — прежние.
func TestDeviceSelectionByKind(t *testing.T) {
	const streamAP = "journal-stream"
	idx, err := index.Build(index.Snapshot{
		Domain:  index.Domain{UID: "journal-domain"},
		Nodes:   []index.Node{{UID: nodeA, ID: nodeA, Allocated: true, State: "STARTED"}},
		Devices: []index.Device{{UID: "journal-device", NodeUID: nodeA}},
		Cameras: []index.Camera{{AccessPoint: cameraAP, DeviceID: "journal-device", Streams: []index.Stream{
			{UID: "journal-main", AccessPoint: cameraAP}, {UID: streamAP, AccessPoint: streamAP, Number: 1},
		}}},
		Detectors: []index.Detector{{UID: detectorAP, AccessPoint: detectorAP, CameraAP: cameraAP}},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := testReader(idx, portionRead([]*events.Event{
		auditRow(t, "detector", journalTime, detectorAP),
		auditRow(t, "camera", journalTime.Add(-time.Second), cameraAP),
		auditRow(t, "stream", journalTime.Add(-2*time.Second), streamAP),
	}))
	for _, tc := range []struct {
		kind, ap string
		want     []string
	}{
		{"det", detectorAP, []string{"detector"}},
		{"camera", cameraAP, []string{"detector", "camera", "stream"}},
		{"stream", streamAP, []string{"detector", "camera", "stream"}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			root := journalObject(idx, tc.ap)
			if root.Kind != tc.kind {
				t.Fatalf("объект %q имеет вид %q", tc.ap, root.Kind)
			}
			assertIDs(t, pageOf(t, r, Filter{DeviceID: root.UID}, "", 10).Items, tc.want...)
		})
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
	err := r.Stream(t.Context(), ngp.Session{}, Filter{}, nil, func(entry Entry) error {
		rows = append(rows, entry)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, rows, "b", "a")

	stopped := errors.New("запись прервана")
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, nil, func(Entry) error { return stopped }); !errors.Is(err, stopped) {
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
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, nil, func(Entry) error { return nil }); !errors.Is(err, ErrIncomplete) {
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
	err := r.Stream(ctx, ngp.Session{}, Filter{}, nil, func(entry Entry) error {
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
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{}, nil, func(entry Entry) error {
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
	if err := r.Stream(ctx, ngp.Session{}, Filter{}, nil, func(Entry) error { return nil }); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("ошибка = %v, ожидали ErrIncomplete", err)
	}
}

// endlessNodes — история, которую нельзя дочитать: узел отдаёт первую порцию
// и ждёт отмены. Страница обязана остановиться на limit + 1 записи (ADR-034, п. 1).
func endlessNodes(first map[string][]*events.Event) eventReadFunc {
	return func(ctx context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		for _, node := range q.Nodes {
			if err := consume(ngp.EventPortion{Items: first[node]}); err != nil {
				return err
			}
		}
		<-ctx.Done()
		return status.FromContextError(ctx.Err()).Err()
	}
}

func TestPageStopsAfterLimit(t *testing.T) {
	at := func(seconds int) time.Time { return journalTime.Add(time.Duration(seconds) * time.Second) }
	r := testReader(journalIndex(t, "STARTED"), endlessNodes(map[string][]*events.Event{
		nodeA: {auditRow(t, "a5", at(5)), auditRow(t, "a3", at(3)), auditRow(t, "a1", at(1))},
		nodeB: {auditRow(t, "b4", at(4)), auditRow(t, "b2", at(2)), auditRow(t, "b0", at(0))},
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	page, err := r.Page(ctx, ngp.Session{}, Filter{}, "", 2)
	if err != nil {
		t.Fatal(err)
	}
	assertIDs(t, page.Items, "a5", "b4")
	if !page.Truncated || page.NextCursor == "" || page.WithheldCount == nil {
		t.Fatalf("метаданные страницы = %+v", page)
	}
}

// Ранняя остановка не отменяет сверку связи узлов после чтения (ADR-034, п. 5а).
func TestPageStoppedEarlyChecksNodeLinks(t *testing.T) {
	idx := journalIndex(t, "STARTED")
	rows := []*events.Event{
		auditRow(t, "c", journalTime.Add(2*time.Second)), auditRow(t, "b", journalTime.Add(time.Second)), auditRow(t, "a", journalTime),
	}
	var reads int
	r := Reader{
		Events: endlessNodes(map[string][]*events.Event{nodeA: rows, nodeB: rows}),
		Index: indexReadFunc(func(context.Context, ngp.Session) (*index.Index, error) {
			if reads++; reads > 1 {
				return idx.WithStatus(nodeB, index.Status{Link: "offline"}), nil
			}
			return idx, nil
		}),
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := r.Page(ctx, ngp.Session{}, Filter{}, "", 1); !errors.Is(err, ErrIncomplete) {
		t.Fatalf("ошибка = %v, ожидали ErrIncomplete", err)
	}
}

// Вставка во время чтения сдвигает смещение узла, и следующая порция повторяет
// конец прошлой — уже выданные записи новее её границы.
func TestPageDropsRepeatsAfterOffsetShift(t *testing.T) {
	at := func(seconds int) time.Time { return journalTime.Add(time.Duration(seconds) * time.Second) }
	e, d, c := auditRow(t, "e", at(5)), auditRow(t, "d", at(4)), auditRow(t, "c", at(3))
	r := testReader(journalIndex(t, "STOPPED"), portionRead(
		[]*events.Event{e, d, c}, []*events.Event{e, d, c, auditRow(t, "b", at(2))},
	))
	page := pageOf(t, r, Filter{}, "", 10)
	assertIDs(t, page.Items, "e", "d", "c", "b")
}

// С отбором по AP NGP добавляет к названному узлу узлы этих AP, поэтому порции
// одного вызова идут не по порядку (NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:342-381).
// Здесь страница читает весь отбор: ранняя остановка потеряла бы запись другого узла.
func TestPageDeviceFilterKeepsOtherNodeRecords(t *testing.T) {
	at := func(seconds int) time.Time { return journalTime.Add(time.Duration(seconds) * time.Second) }
	idx := journalIndex(t, "STARTED")
	cam, _ := idx.ByNGP(cameraAP)
	rowsA := []*events.Event{
		auditRow(t, "a9", at(9), cameraAP), auditRow(t, "a7", at(7), cameraAP), auditRow(t, "a5", at(5), cameraAP), auditRow(t, "a3", at(3), cameraAP),
	}
	rowsB := []*events.Event{auditRow(t, "b8", at(8), cameraAP)}
	r := testReader(idx, func(_ context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		// Камера принадлежит узлу A: он отвечает в каждом вызове и первым.
		if err := consume(ngp.EventPortion{Items: rowsA}); err != nil {
			return err
		}
		if slices.Contains(q.Nodes, nodeB) {
			return consume(ngp.EventPortion{Items: rowsB})
		}
		return nil
	})
	page := pageOf(t, r, Filter{DeviceID: cam.UID}, "", 2)
	assertIDs(t, page.Items, "a9", "b8")
}

// Порции отбора по AP идут из разных узлов вперемешку: CSV сортирует отбор до
// выдачи, иначе строки повторяются и стоят не по порядку (П2-1).
func TestStreamDeviceFilterOrderedWithoutRepeats(t *testing.T) {
	idx := journalIndex(t, "STARTED")
	cam, _ := idx.ByNGP(cameraAP)
	row := func(id string, seconds int) *events.Event {
		return auditRow(t, id, journalTime.Add(time.Duration(seconds)*time.Second), cameraAP)
	}
	r := testReader(idx, func(_ context.Context, q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		portions := [][]*events.Event{{row("a9", 9), row("a7", 7), row("a6", 6)}}
		if slices.Contains(q.Nodes, nodeB) {
			portions = append(portions, []*events.Event{row("b8", 8), row("b1", 1)})
		}
		for _, items := range append(portions, []*events.Event{row("a5", 5), row("a3", 3)}) {
			if err := consume(ngp.EventPortion{Items: items}); err != nil {
				return err
			}
		}
		return nil
	})
	var rows []Entry
	if err := r.Stream(t.Context(), ngp.Session{}, Filter{DeviceID: cam.UID}, nil, func(entry Entry) error {
		rows = append(rows, entry)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	assertIDs(t, rows, "a9", "b8", "a7", "a6", "a5", "a3", "b1")
}

func TestPageUnavailable(t *testing.T) {
	full := journalIndex(t, "STARTED")
	partial := journalIndex(t, "STOPPED")
	camera, _ := partial.ByNGP(cameraAP)
	offline := `{"what":"server","id":"` + nodeB + `","reason":"Нет связи"}`
	unknown := `{"what":"server","id":"` + nodeA + `"}`
	for _, tc := range []struct {
		name   string
		idx    *index.Index
		filter Filter
		want   string
		rows   []string
	}{
		{name: "один узел без связи", idx: partial, want: "[" + offline + "]", rows: []string{"b", "a"}},
		{name: "несколько и все недоступны", idx: partial.WithStatus(nodeA, index.Status{Link: "unknown"}), want: "[" + unknown + "," + offline + "]"},
		{name: "пустой отбор", idx: partial, filter: Filter{From: journalTime, To: journalTime.Add(-time.Second)}, want: "[" + offline + "]"},
		{name: "отбор по камере", idx: partial, filter: Filter{DeviceID: camera.UID}, want: "[" + offline + "]", rows: []string{"b", "a"}},
		{name: "все на связи", idx: full, rows: []string{"b", "a"}},
		{name: "единственный узел без связи скрыт", idx: partial.For(func(uid string) bool { return uid != nodeB }), rows: []string{"b", "a"}},
		{name: "один из недоступных скрыт", idx: partial.WithStatus(nodeA, index.Status{Link: "unknown"}).For(func(uid string) bool { return uid != nodeB }), want: "[" + unknown + "]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := testReader(tc.idx, portionRead([]*events.Event{
				auditRow(t, "b", journalTime, cameraAP),
				auditRow(t, "a", journalTime.Add(-time.Second), cameraAP),
			}))
			page := pageOf(t, r, tc.filter, "", 10)
			assertIDs(t, page.Items, tc.rows...)
			assertPageUnavailable(t, page, tc.want)
		})
	}
	r := testReader(partial, portionRead([]*events.Event{
		auditRow(t, "b", journalTime), auditRow(t, "a", journalTime.Add(-time.Second)),
	}))
	page := pageOf(t, r, Filter{}, "", 1)
	if page.NextCursor == "" {
		t.Fatal("у первой страницы нет курсора")
	}
	assertPageUnavailable(t, page, "["+offline+"]")
	last := pageOf(t, r, Filter{}, page.NextCursor, 1)
	assertIDs(t, last.Items, "a")
	if last.NextCursor != "" || last.Truncated {
		t.Fatalf("страница не последняя: %+v", last)
	}
	assertPageUnavailable(t, last, "["+offline+"]")
}

func assertPageUnavailable(t *testing.T, page Page, want string) {
	t.Helper()
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["unavailable"]); got != want {
		t.Errorf("unavailable = %q, ожидали %q", got, want)
	}
}
