package fakengp

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

type bookmarkRecord struct {
	bookmark  *bookmarkspb.Bookmark
	visibleAt time.Time
}

func (s *Server) bookmarkUserIDLocked(ctx context.Context) string {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get(authTokenName)
	if len(values) != 1 {
		return ""
	}
	current, ok := s.tokenLocked(values[0])
	if !ok {
		return ""
	}
	return current.userID
}

// CreateBookmark сохраняет отметку, но не защищает интервал архива.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:62-67; NGP: ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:2150-2206.
func (s *Server) CreateBookmark(ctx context.Context, req *bookmarkspb.CreateBookmarkRequest) (*bookmarkspb.CreateBookmarkResponse, error) {
	if s.store.Stand.KeepDenied {
		// UNVERIFIED: fixturePatch stand.keepDenied моделирует отсутствие глобального права bm.
		return nil, status.Error(codes.PermissionDenied, "Insufficient privileges to access bookmarks")
	}
	input := req.GetBookmark()
	if input.GetRange().GetBeginTime() == nil || input.GetRange().GetEndTime() == nil ||
		!input.GetRange().GetBeginTime().AsTime().Before(input.GetRange().GetEndTime().AsTime()) {
		return nil, status.Error(codes.InvalidArgument, "Incorrect time range provided.")
	}
	bookmark := proto.Clone(input).(*bookmarkspb.Bookmark)
	bookmark.Id = newPrivacyMaskUUID()
	bookmark.Protection = bookmarkspb.EProtection_NOT_PROTECTED
	bookmark.StoragePeriod = durationpb.New(30 * 24 * time.Hour)

	s.mu.Lock()
	bookmark.UserId = s.bookmarkUserIDLocked(ctx)
	// ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:128-147 — миллисекунды.
	now := s.opts.Now().UTC().Truncate(time.Millisecond)
	bookmark.Timestamp = timestamppb.New(now)
	bookmark.CreationTime = timestamppb.New(now)
	s.control.mu.Lock()
	delay := s.control.bookmarkDelay
	s.control.mu.Unlock()
	if s.bookmarks == nil {
		s.bookmarks = map[string]bookmarkRecord{}
	}
	s.bookmarks[bookmark.GetId()] = bookmarkRecord{bookmark: bookmark, visibleAt: time.Now().Add(delay)}
	s.mu.Unlock()

	s.PublishEvent(newBookmarkChangedEvent(bookmark.GetId(), eventspb.BookmarkChangedEvent_ADDED))
	return &bookmarkspb.CreateBookmarkResponse{Bookmark: proto.Clone(bookmark).(*bookmarkspb.Bookmark)}, nil
}

// DeleteBookmark удаляет отметку; неизвестная — NOT_FOUND.
// NGP: ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:2323-2374.
func (s *Server) DeleteBookmark(_ context.Context, req *bookmarkspb.DeleteBookmarkRequest) (*bookmarkspb.DeleteBookmarkResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.bookmarks[req.GetId()]; !ok {
		return nil, status.Error(codes.NotFound, "Bookmark was not found.")
	}
	delete(s.bookmarks, req.GetId())
	return &bookmarkspb.DeleteBookmarkResponse{}, nil
}

// ListBookmarks отдаёт пересекающиеся отметки в порядке UUID и страницами до 100 записей.
// NGP: ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:741-769,1993-2088.
func (s *Server) ListBookmarks(_ context.Context, req *bookmarkspb.ListBookmarksRequest) (*bookmarkspb.ListBookmarksResponse, error) {
	if s.store.Stand.KeepDenied {
		// UNVERIFIED: fixturePatch stand.keepDenied моделирует отсутствие глобального права bm.
		return nil, status.Error(codes.PermissionDenied, "Insufficient privileges to access bookmarks")
	}
	if req.GetRange().GetBeginTime() == nil || req.GetRange().GetEndTime() == nil {
		return nil, status.Error(codes.InvalidArgument, "Incorrect time range provided.")
	}
	begin, end := req.GetRange().GetBeginTime().AsTime(), req.GetRange().GetEndTime().AsTime()
	if !begin.Before(end) {
		return nil, status.Error(codes.InvalidArgument, "Incorrect time range provided.")
	}
	s.mu.Lock()
	var visible []*bookmarkspb.Bookmark
	now := time.Now()
	for _, record := range s.bookmarks {
		if now.Before(record.visibleAt) {
			continue
		}
		bookmark := record.bookmark
		if bookmark.GetRange().GetEndTime().AsTime().Before(begin) || bookmark.GetRange().GetBeginTime().AsTime().After(end) {
			continue
		}
		if filter := req.GetFilter(); filter != nil {
			if len(filter.GetCameraAccessPoints()) > 0 {
				matched := false
				for _, description := range bookmark.GetCameraDescriptions().GetDescriptions() {
					for _, accessPoint := range filter.GetCameraAccessPoints() {
						matched = matched || description.GetCameraAccessPoint() == accessPoint
					}
				}
				if !matched {
					continue
				}
			}
			if filter.GetMessage() != "" && !strings.Contains(bookmark.GetMessage(), filter.GetMessage()) {
				continue
			}
		}
		visible = append(visible, bookmark)
	}
	s.mu.Unlock()
	sort.Slice(visible, func(i, j int) bool { return visible[i].GetId() < visible[j].GetId() })
	start := 0
	if req.GetPageToken() != "" {
		start, _ = strconv.Atoi(req.GetPageToken())
		start = min(max(start, 0), len(visible))
	}
	pageSize := int(req.GetPageSize())
	if pageSize <= 0 {
		pageSize = 50
	}
	pageSize = min(pageSize, 100)
	endIndex := min(start+pageSize, len(visible))
	resp := &bookmarkspb.ListBookmarksResponse{}
	for _, bookmark := range visible[start:endIndex] {
		resp.Bookmarks = append(resp.Bookmarks, proto.Clone(bookmark).(*bookmarkspb.Bookmark))
	}
	if endIndex < len(visible) {
		resp.NextPageToken = strconv.Itoa(endIndex)
	}
	return resp, nil
}

// ChangeBookmarks — устаревший ArchiveService RPC, который NativeBL не реализует.
// NGP: ../ngp.axxon/BL/NativeBL/ArchiveSupport.cpp:302-308.
func (s *Server) ChangeBookmarks(context.Context, *archivepb.ChangeBookmarksRequest) (*archivepb.ChangeBookmarksResponse, error) {
	return nil, status.Error(codes.Unimplemented, "method ChangeBookmarks not implemented")
}
