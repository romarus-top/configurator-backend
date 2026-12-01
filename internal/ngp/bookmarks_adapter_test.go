package ngp_test

import (
	"testing"
	"time"

	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	"configurator-backend/internal/ngp"
	"configurator-backend/tests/fakengp"
)

func TestAdapterBookmarks(t *testing.T) {
	conn, server, ctx := startAdapterFake(t, nil, fakengp.Options{})
	postAdapterControl(t, server, "/control/bookmark-delay", `{"ms":0}`)
	begin := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	created, err := conn.CreateBookmark(ctx, ngp.Bookmark{
		Message: "Заметка", Begin: begin, End: begin.Add(time.Minute), Protection: bookmarkspb.EProtection_PROTECTED.String(),
		CameraAccessPoints: []string{adapterCameraUID},
	})
	if err != nil || created.ID == "" || created.UserID == "" || created.Protection != bookmarkspb.EProtection_NOT_PROTECTED.String() ||
		created.StoragePeriod != 30*24*time.Hour || created.CreationTime.IsZero() || !created.Begin.Equal(begin) {
		t.Fatalf("CreateBookmark = %+v err=%v", created, err)
	}
	items, err := conn.ListBookmarks(ctx, begin.Add(-time.Minute), begin.Add(2*time.Minute), adapterCameraUID)
	if err != nil || len(items) != 1 || items[0].ID != created.ID || items[0].Message != "Заметка" {
		t.Fatalf("ListBookmarks = %+v err=%v", items, err)
	}
	items, err = conn.ListBookmarks(ctx, begin.Add(-time.Minute), begin.Add(2*time.Minute), "other-camera")
	if err != nil || len(items) != 0 {
		t.Fatalf("фильтр камеры = %+v err=%v", items, err)
	}
}
