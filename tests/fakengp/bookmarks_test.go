package fakengp_test

import (
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

func testBookmarkRange(begin, end time.Time) *primitivepb.TimeRangeTS {
	return &primitivepb.TimeRangeTS{BeginTime: timestamppb.New(begin), EndTime: timestamppb.New(end)}
}

func testBookmark(fixture archiveBindingEnv, begin, end time.Time) *bookmarkspb.Bookmark {
	return &bookmarkspb.Bookmark{
		Message: "Отметка", Range: testBookmarkRange(begin, end), Protection: bookmarkspb.EProtection_PROTECTED,
		CameraDescriptions: &bookmarkspb.CameraDescriptions{Descriptions: []*bookmarkspb.CameraDescription{{
			CameraAccessPoint: fixture.camera.VideoAP,
		}}},
	}
}

func setBookmarkDelay(t *testing.T, fixture archiveBindingEnv, ms int) {
	t.Helper()
	recorder := postControlPath(t, fixture.server.ControlHandler(), "/control/bookmark-delay", `{"ms":`+strconv.Itoa(ms)+`}`)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("POST /control/bookmark-delay: %d %s", recorder.Code, recorder.Body)
	}
}

func createTestBookmark(t *testing.T, fixture archiveBindingEnv, bookmark *bookmarkspb.Bookmark) *bookmarkspb.Bookmark {
	t.Helper()
	resp, err := bookmarkspb.NewBookmarkServiceClient(fixture.env.conn).CreateBookmark(withToken(fixture.token), &bookmarkspb.CreateBookmarkRequest{Bookmark: bookmark})
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	return resp.GetBookmark()
}

func listTestBookmarks(t *testing.T, fixture archiveBindingEnv, begin, end time.Time) []*bookmarkspb.Bookmark {
	t.Helper()
	resp, err := bookmarkspb.NewBookmarkServiceClient(fixture.env.conn).ListBookmarks(withToken(fixture.token), &bookmarkspb.ListBookmarksRequest{
		Range: testBookmarkRange(begin, end),
	})
	if err != nil {
		t.Fatalf("ListBookmarks: %v", err)
	}
	return resp.GetBookmarks()
}

func TestBookmarkCreateList(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	setBookmarkDelay(t, fixture, 0)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	created := createTestBookmark(t, fixture, testBookmark(fixture, begin, begin.Add(time.Minute)))
	if created.GetId() == "" || created.GetUserId() != fixture.userID || created.GetProtection() != bookmarkspb.EProtection_NOT_PROTECTED ||
		created.GetStoragePeriod().GetSeconds() != 30*24*60*60 || created.GetCreationTime() == nil {
		t.Fatalf("созданная отметка: %v", created)
	}
	second := createTestBookmark(t, fixture, testBookmark(fixture, begin.Add(2*time.Minute), begin.Add(3*time.Minute)))
	items := listTestBookmarks(t, fixture, begin, begin.Add(4*time.Minute))
	if len(items) != 2 {
		t.Fatalf("ListBookmarks: %v", items)
	}
	ids := []string{created.GetId(), second.GetId()}
	if !slices.IsSorted(ids) {
		slices.Sort(ids)
	}
	if items[0].GetId() != ids[0] || items[1].GetId() != ids[1] {
		t.Fatalf("порядок не по uid: %v, %v", items[0].GetId(), items[1].GetId())
	}
	_, err := archivepb.NewArchiveServiceClient(fixture.env.conn).ChangeBookmarks(withToken(fixture.token), &archivepb.ChangeBookmarksRequest{})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("ChangeBookmarks: %v", err)
	}
}

func TestBookmarkVisibleAfterDelay(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	setBookmarkDelay(t, fixture, 100)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	created := createTestBookmark(t, fixture, testBookmark(fixture, begin, begin.Add(time.Minute)))
	if items := listTestBookmarks(t, fixture, begin, begin.Add(time.Minute)); len(items) != 0 {
		t.Fatalf("отметка видна сразу: %v", items)
	}
	deadline := time.Now().Add(time.Second)
	for {
		items := listTestBookmarks(t, fixture, begin, begin.Add(time.Minute))
		if len(items) == 1 && items[0].GetId() == created.GetId() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("отметка не стала видимой: %v", items)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestBookmarkRangeRejected(t *testing.T) {
	fixture := newArchiveBindingEnv(t)
	client := bookmarkspb.NewBookmarkServiceClient(fixture.env.conn)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, end := range []time.Time{begin, begin.Add(-time.Second)} {
		_, err := client.CreateBookmark(withToken(fixture.token), &bookmarkspb.CreateBookmarkRequest{Bookmark: testBookmark(fixture, begin, end)})
		if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "Incorrect time range provided." {
			t.Fatalf("CreateBookmark(begin=%v,end=%v): %v", begin, end, err)
		}
	}
	_, err := client.ListBookmarks(withToken(fixture.token), &bookmarkspb.ListBookmarksRequest{})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("ListBookmarks без range: %v", err)
	}
}

func TestBookmarkPublishesEvent(t *testing.T) {
	n := loadedNotifierEnv(t)
	filters := includeEventTypes(eventspb.EEventType_ET_BookmarkChangedEvent)
	stream, _ := n.pull(t, "bookmarks", filters)
	n.awaitActive(t, "bookmarks", filters)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	created, err := bookmarkspb.NewBookmarkServiceClient(n.env.conn).CreateBookmark(withToken(n.token), &bookmarkspb.CreateBookmarkRequest{
		Bookmark: &bookmarkspb.Bookmark{Range: testBookmarkRange(begin, begin.Add(time.Second))},
	})
	if err != nil {
		t.Fatalf("CreateBookmark: %v", err)
	}
	event := nextEvent(t, stream)
	if !slices.Equal(event.GetSubjects(), []string{created.GetBookmark().GetId()}) {
		t.Fatalf("subjects=%v, id=%q", event.GetSubjects(), created.GetBookmark().GetId())
	}
	var body eventspb.BookmarkChangedEvent
	if err := event.GetBody().UnmarshalTo(&body); err != nil {
		t.Fatal(err)
	}
	if body.GetId() != created.GetBookmark().GetId() || body.GetAction() != eventspb.BookmarkChangedEvent_ADDED {
		t.Fatalf("BookmarkChangedEvent: %v", &body)
	}
}
