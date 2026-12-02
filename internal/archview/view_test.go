package archview_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/archview"
	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

type viewFake struct {
	mu           sync.Mutex
	contexts     []ngp.ArchiveContext
	histories    map[string]ngp.History
	historyErr   map[string]error
	replications []ngp.Replication
	bookmarks    []ngp.Bookmark
	userLogins   map[string]string
	visibleAfter int
	listCalls    int
	creationTime time.Time
	historyFrom  time.Time
	historyTo    time.Time
}

func (f *viewFake) ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error) {
	return f.contexts, nil
}

func (f *viewFake) History(_ context.Context, source string, from, to time.Time) (ngp.History, error) {
	f.historyFrom, f.historyTo = from, to
	if err := f.historyErr[source]; err != nil {
		return ngp.History{}, err
	}
	return f.histories[source], nil
}

func (f *viewFake) Replications(context.Context, string) ([]ngp.Replication, error) {
	return f.replications, nil
}

func (f *viewFake) UserLogins(context.Context) (map[string]string, error) {
	return f.userLogins, nil
}

func (f *viewFake) ListBookmarks(context.Context, time.Time, time.Time, string) ([]ngp.Bookmark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listCalls++
	if f.listCalls <= f.visibleAfter {
		return nil, nil
	}
	return append([]ngp.Bookmark(nil), f.bookmarks...), nil
}

func (f *viewFake) CreateBookmark(_ context.Context, input ngp.Bookmark) (ngp.Bookmark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	input.ID = "bookmark-1"
	input.UserID = "user-1"
	input.CreationTime = f.creationTime
	if input.CreationTime.IsZero() {
		input.CreationTime = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	}
	f.bookmarks = append(f.bookmarks, input)
	return input, nil
}

func testCamera() archview.Camera {
	return archview.Camera{UID: extid.FromNGP("camera-ap"), AccessPoint: "camera-ap", Location: time.UTC}
}

func testContext(storage, source string, primary bool) ngp.ArchiveContext {
	return ngp.ArchiveContext{StorageUID: storage, IsDefault: primary, Sources: []ngp.ArchiveSource{{AccessPoint: source}}}
}

func TestSpanIDStable(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	if got, want := archview.SpanID("archive-ap", "source-ap", start), "giTEK1sslI_23czgZpv6nA"; got != want {
		t.Fatalf("SpanID = %q, want %q", got, want)
	}
	if got := archview.RecordingID("source-ap"); got != "DtIYKcOrTUHqiLCx6anbXq" {
		t.Fatalf("RecordingID = %q", got)
	}
}

func TestTimelineClipsWindowButKeepsSpanID(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:  []ngp.ArchiveContext{testContext("storage-a", "source-a", true)},
		histories: map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: start, End: start.Add(time.Hour)}}}},
	}
	service := archview.New(fake)
	page, err := service.Timeline(t.Context(), testCamera(), start.Add(10*time.Minute), start.Add(20*time.Minute), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || !page.Items[0].Start.Equal(start.Add(10*time.Minute)) || !page.Items[0].End.Equal(start.Add(20*time.Minute)) {
		t.Fatalf("items = %+v", page.Items)
	}
	if got, want := page.Items[0].SpanID, archview.SpanID("storage-a", "source-a", start); got != want {
		t.Fatalf("SpanID = %q, want %q", got, want)
	}
	if page.Items[0].Fenced || page.Items[0].BackupOnly || page.Items[0].Source != "live" {
		t.Fatalf("span = %+v", page.Items[0])
	}
}

func TestTimelineBackfillSource(t *testing.T) {
	day := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:     []ngp.ArchiveContext{testContext("primary", "primary-source", true)},
		replications: []ngp.Replication{{StorageUID: "secondary", BackupSource: "secondary-backup"}},
		histories: map[string]ngp.History{
			"primary-source":   {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: day.Add(10 * time.Hour), End: day.Add(11 * time.Hour)}}},
			"secondary-backup": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: day.Add(12 * time.Hour), End: day.Add(13 * time.Hour)}}},
		},
	}
	page, err := archview.New(fake).Timeline(t.Context(), testCamera(), day, day.AddDate(0, 0, 1), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("items = %+v", page.Items)
	}
	backfill := page.Items[1]
	if backfill.Source != "backfill" || !backfill.BackupOnly || backfill.ArchiveID != extid.FromNGP("secondary") {
		t.Fatalf("backfill = %+v", backfill)
	}
}

func TestTimelineDeviceSource(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:  []ngp.ArchiveContext{testContext("device/MultimediaStorage.0", "embedded-source", true)},
		histories: map[string]ngp.History{"embedded-source": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: start, End: start.Add(time.Hour)}}}},
	}
	camera := testCamera()
	camera.DeviceArchives = map[string]bool{"device/MultimediaStorage.0": true}
	page, err := archview.New(fake).Timeline(t.Context(), camera, start, start.Add(time.Hour), "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Source != "device" {
		t.Fatalf("page = %+v err = %v", page, err)
	}
}

func TestTimelineUnavailableNamed(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:   []ngp.ArchiveContext{testContext("storage-a", "source-a", true), testContext("storage-b", "source-b", false)},
		histories:  map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: start, End: start.Add(time.Hour)}}}},
		historyErr: map[string]error{"source-b": status.Error(codes.Unavailable, "нет держателя")},
	}
	page, err := archview.New(fake).Timeline(t.Context(), testCamera(), start, start.Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(page.Unavailable) != 1 {
		t.Fatalf("page = %+v", page)
	}
	unavailable := page.Unavailable[0]
	if unavailable.What != "volume" || unavailable.ID != extid.FromNGP("storage-b") || unavailable.Reason == "" {
		t.Fatalf("unavailable = %+v", unavailable)
	}
}

func TestTimelineUnavailableServerNamed(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:   []ngp.ArchiveContext{testContext("storage-a", "source-a", true), testContext("storage-b", "source-b", false)},
		histories:  map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: start, End: start.Add(time.Hour)}}}},
		historyErr: map[string]error{"source-b": status.Error(codes.Unavailable, "node offline")},
	}
	camera := testCamera()
	camera.ArchiveServers = map[string]string{"storage-b": "server-b"}
	page, err := archview.New(fake).Timeline(t.Context(), camera, start, start.Add(time.Hour), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(page.Unavailable) != 1 {
		t.Fatalf("page = %+v", page)
	}
	if got := page.Unavailable[0]; got.What != "server" || got.ID != "server-b" || got.Reason == "" {
		t.Fatalf("unavailable = %+v", got)
	}
}

func TestDaysWindowValidation(t *testing.T) {
	service := archview.New(&viewFake{})
	from := time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	if _, err := service.Days(t.Context(), testCamera(), from, to); !errors.Is(err, archview.ErrTo) {
		t.Fatalf("reverse window error = %v", err)
	}
	if _, err := service.Days(t.Context(), testCamera(), to.AddDate(-2, 0, 0), from); !errors.Is(err, archview.ErrFrom) {
		t.Fatalf("long window error = %v", err)
	}
}

func TestDaysUsesSystemTimezone(t *testing.T) {
	location := time.FixedZone("UTC+5", 5*60*60)
	camera := testCamera()
	camera.Location = location
	// Запись 20:00–20:30 UTC 30 сентября — 01:00–01:30 1 октября в поясе системы.
	// GetCalendar NGP отнёс бы её к 30 сентября: он отдаёт полночь UTC (docs/dev-notes/стенд-2.1-пробы.md, раздел 5).
	begin := time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts:  []ngp.ArchiveContext{testContext("storage-a", "source-a", true)},
		histories: map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{{Begin: begin, End: begin.Add(30 * time.Minute)}}}},
	}
	service := archview.New(fake)
	service.Now = func() time.Time { return begin.Add(time.Hour) }
	days, err := service.Days(t.Context(), camera, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(days.Days) != 31 {
		t.Fatalf("days = %+v", days.Days)
	}
	if last, previous := days.Days[30], days.Days[29]; last.Date != "2026-10-01" || !last.Recorded || previous.Recorded {
		t.Fatalf("last = %+v previous = %+v", last, previous)
	}
}

func TestDaysExplicitWindowIsLocal(t *testing.T) {
	location := time.FixedZone("UTC+5", 5*60*60)
	camera := testCamera()
	camera.Location = location
	// Запись за 1 и 2 октября в поясе системы: конец в полночь 3 октября сутки 3 октября не открывает.
	fake := &viewFake{
		contexts: []ngp.ArchiveContext{testContext("storage-a", "source-a", true)},
		histories: map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{{
			Begin: time.Date(2026, 10, 1, 23, 0, 0, 0, location), End: time.Date(2026, 10, 3, 0, 0, 0, 0, location),
		}}}},
	}
	service := archview.New(fake)
	// HTTP разбирает даты запроса как полночи UTC.
	days, err := service.Days(t.Context(), camera, time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	want := []archview.Day{{Date: "2026-09-30"}, {Date: "2026-10-01", Recorded: true}, {Date: "2026-10-02", Recorded: true}, {Date: "2026-10-03"}}
	if !slices.Equal(days.Days, want) {
		t.Fatalf("days = %+v", days.Days)
	}
	if !fake.historyFrom.Equal(time.Date(2026, 9, 30, 0, 0, 0, 0, location)) || !fake.historyTo.Equal(time.Date(2026, 10, 4, 0, 0, 0, 0, location)) {
		t.Fatalf("окно истории %v … %v", fake.historyFrom, fake.historyTo)
	}
}

func TestDaysTryLaterIsUnavailable(t *testing.T) {
	fake := &viewFake{
		contexts:  []ngp.ArchiveContext{testContext("storage-a", "source-a", true)},
		histories: map[string]ngp.History{"source-a": {Result: "TRY_LATER"}},
	}
	days, err := archview.New(fake).Days(t.Context(), testCamera(), time.Time{}, time.Time{})
	if err != nil || len(days.Unavailable) != 1 {
		t.Fatalf("days = %+v err = %v", days, err)
	}
}

func TestTimelineCursorAfterDeletedData(t *testing.T) {
	start := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	fake := &viewFake{
		contexts: []ngp.ArchiveContext{testContext("storage-a", "source-a", true)},
		histories: map[string]ngp.History{"source-a": {Result: "FULL", Intervals: []ngp.HistoryInterval{
			{Begin: start, End: start.Add(time.Hour)},
			{Begin: start.Add(2 * time.Hour), End: start.Add(3 * time.Hour)},
		}}},
	}
	service := archview.New(fake)
	first, err := service.TimelinePage(t.Context(), testCamera(), start, start.Add(4*time.Hour), "", 1)
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first = %+v err = %v", first, err)
	}
	fake.histories["source-a"] = ngp.History{Result: "FULL"}
	second, err := service.TimelinePage(t.Context(), testCamera(), start, start.Add(4*time.Hour), first.NextCursor, 1)
	if err != nil || len(second.Items) != 0 || second.NextCursor != "" {
		t.Fatalf("second = %+v err = %v", second, err)
	}
}

func TestBookmarkForeignAuthor(t *testing.T) {
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	fake := &viewFake{
		userLogins: map[string]string{"user-2": "alice"},
		bookmarks: []ngp.Bookmark{
			{ID: "own", Begin: at, End: at.Add(time.Millisecond), CreationTime: at, UserID: "user-1"},
			{ID: "known", Begin: at, End: at.Add(time.Millisecond), CreationTime: at, UserID: "user-2"},
			{ID: "unknown", Begin: at, End: at.Add(time.Millisecond), CreationTime: at, UserID: "user-3"},
		},
	}
	page, err := archview.New(fake).Bookmarks(t.Context(), ngp.Session{UserID: "user-1", Login: "root"}, testCamera(), time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]string{}
	for _, item := range page.Items {
		by[item.ID] = item.By
	}
	if by["own"] != "root" || by["known"] != "alice" || by["unknown"] != "user-3" {
		t.Fatalf("authors = %+v", by)
	}
}

func TestBookmarkCurrentMomentRule(t *testing.T) {
	creation := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	fake := &viewFake{bookmarks: []ngp.Bookmark{
		{ID: "now", Begin: creation.Add(-time.Millisecond), End: creation, CreationTime: creation, UserID: "user-1"},
		{ID: "past", Begin: creation.Add(-time.Hour), End: creation.Add(-time.Hour + time.Millisecond), CreationTime: creation, UserID: "user-1"},
	}}
	page, err := archview.New(fake).Bookmarks(t.Context(), ngp.Session{UserID: "user-1", Login: "root"}, testCamera(), time.Time{}, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]archview.Bookmark{}
	for _, item := range page.Items {
		byID[item.ID] = item
	}
	if !byID["now"].At.Equal(byID["now"].Occurred) {
		t.Fatalf("current moment = %+v", byID["now"])
	}
	if byID["past"].At.Equal(byID["past"].Occurred) || !byID["past"].At.Equal(creation) {
		t.Fatalf("past moment = %+v", byID["past"])
	}
}

func TestBookmarkSpanToAfterOccurred(t *testing.T) {
	service := archview.New(&viewFake{})
	occurred := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	_, err := service.CreateBookmark(t.Context(), ngp.Session{UserID: "user-1"}, testCamera(), archview.BookmarkInput{
		Note: "отрезок", Type: "span", Occurred: occurred, To: &occurred,
	})
	if !errors.Is(err, archview.ErrTo) {
		t.Fatalf("error = %v", err)
	}
	if _, err := service.CreateBookmark(t.Context(), ngp.Session{}, testCamera(), archview.BookmarkInput{Note: "момент", Type: "moment", Occurred: occurred, To: &occurred}); !errors.Is(err, archview.ErrTo) {
		t.Fatalf("moment with to error = %v", err)
	}
}

func TestBookmarkPageLimit(t *testing.T) {
	at := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	fake := &viewFake{bookmarks: []ngp.Bookmark{
		{ID: "a", Message: "первая", Begin: at.Add(-time.Hour), End: at.Add(-time.Hour + time.Millisecond), CreationTime: at},
		{ID: "b", Message: "вторая", Begin: at.Add(-2 * time.Hour), End: at.Add(-2*time.Hour + time.Millisecond), CreationTime: at.Add(-time.Minute)},
	}}
	page, err := archview.New(fake).BookmarksPage(t.Context(), ngp.Session{}, testCamera(), time.Time{}, time.Time{}, "", 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "a" || page.NextCursor == "" {
		t.Fatalf("first page = %+v, err = %v", page, err)
	}
	page, err = archview.New(fake).BookmarksPage(t.Context(), ngp.Session{}, testCamera(), time.Time{}, time.Time{}, page.NextCursor, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "b" || page.NextCursor != "" {
		t.Fatalf("second page = %+v, err = %v", page, err)
	}
}

// ПС-4: NGP ставит creation_time в миллисекундах (../ngp.axxon/BL/NativeBL/BookmarkService.cpp:128-147).
func TestBookmarkNowHasMillisecondOccurred(t *testing.T) {
	now := time.Date(2026, 12, 2, 17, 34, 21, 174479261, time.UTC)
	fake := &viewFake{creationTime: now.Truncate(time.Millisecond)}
	service := archview.New(fake)
	service.Now = func() time.Time { return now }
	created, err := service.CreateBookmark(t.Context(), ngp.Session{Login: "root"}, testCamera(), archview.BookmarkInput{Note: "сейчас"})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Occurred.Equal(created.At) {
		t.Fatalf("occurred = %s, at = %s", created.Occurred, created.At)
	}
}

func TestBookmarkVisibleAfterCreate(t *testing.T) {
	fake := &viewFake{visibleAfter: 2}
	service := archview.New(fake)
	service.PollDelay = time.Millisecond
	occurred := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	created, err := service.CreateBookmark(t.Context(), ngp.Session{UserID: "user-1", Login: "root"}, testCamera(), archview.BookmarkInput{Note: "тут", Occurred: occurred})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID != "bookmark-1" || created.Type != "moment" || created.Occurred != occurred || created.By != "root" {
		t.Fatalf("created = %+v", created)
	}
	fake.mu.Lock()
	calls := fake.listCalls
	fake.mu.Unlock()
	if calls != 3 {
		t.Fatalf("ListBookmarks calls = %d, want 3", calls)
	}
	page, err := service.Bookmarks(t.Context(), ngp.Session{Login: "root"}, testCamera(), time.Time{}, time.Time{}, "")
	if err != nil || len(page.Items) != 1 || page.Items[0].Note != "тут" {
		t.Fatalf("page = %+v, err = %v", page, err)
	}
}
