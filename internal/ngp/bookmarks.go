package ngp

import (
	"context"
	"errors"
	"time"

	bookmarkspb "configurator-backend/gen/ngp/axxonsoft/bl/bookmarks"
	primitivepb "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Bookmark — отметка архива без типов protobuf.
type Bookmark struct {
	ID                 string
	Message            string
	Begin              time.Time
	End                time.Time
	Protection         string
	StoragePeriod      time.Duration
	UserID             string
	CreationTime       time.Time
	CameraAccessPoints []string
}

func bookmarkRange(from, to time.Time) *primitivepb.TimeRangeTS {
	return &primitivepb.TimeRangeTS{BeginTime: timestamppb.New(from), EndTime: timestamppb.New(to)}
}

func convertBookmark(bookmark *bookmarkspb.Bookmark) Bookmark {
	result := Bookmark{
		ID: bookmark.GetId(), Message: bookmark.GetMessage(), Protection: bookmark.GetProtection().String(),
		UserID: bookmark.GetUserId(), StoragePeriod: bookmark.GetStoragePeriod().AsDuration(),
	}
	if bookmark.GetRange().GetBeginTime() != nil {
		result.Begin = bookmark.GetRange().GetBeginTime().AsTime()
	}
	if bookmark.GetRange().GetEndTime() != nil {
		result.End = bookmark.GetRange().GetEndTime().AsTime()
	}
	if bookmark.GetCreationTime() != nil {
		result.CreationTime = bookmark.GetCreationTime().AsTime()
	}
	for _, description := range bookmark.GetCameraDescriptions().GetDescriptions() {
		result.CameraAccessPoints = append(result.CameraAccessPoints, description.GetCameraAccessPoint())
	}
	return result
}

// ListBookmarks обходит страницы BookmarkService и применяет необязательный фильтр камеры.
func (c *Conn) ListBookmarks(ctx context.Context, from, to time.Time, cameraAccessPoint string) ([]Bookmark, error) {
	client := bookmarkspb.NewBookmarkServiceClient(c.cc)
	var result []Bookmark
	token := ""
	for range 10000 {
		req := &bookmarkspb.ListBookmarksRequest{Range: bookmarkRange(from, to), PageSize: 100, PageToken: token}
		if cameraAccessPoint != "" {
			req.Filter = &bookmarkspb.Filter{CameraAccessPoints: []string{cameraAccessPoint}}
		}
		resp, err := client.ListBookmarks(ctx, req)
		if err != nil {
			return nil, err
		}
		for _, bookmark := range resp.GetBookmarks() {
			result = append(result, convertBookmark(bookmark))
		}
		if resp.GetNextPageToken() == "" {
			return result, nil
		}
		if resp.GetNextPageToken() == token {
			return nil, errors.New("ngp: BookmarkService зациклил страницы")
		}
		token = resp.GetNextPageToken()
	}
	return nil, errors.New("ngp: BookmarkService превысил предел страниц")
}

// CreateBookmark создаёт PUBLIC-отметку с указанными камерами.
func (c *Conn) CreateBookmark(ctx context.Context, input Bookmark) (Bookmark, error) {
	if err := ctx.Err(); err != nil {
		return Bookmark{}, notSentError{err}
	}
	bookmark := &bookmarkspb.Bookmark{
		Message: input.Message, Range: bookmarkRange(input.Begin, input.End), Access: bookmarkspb.EAccess_PUBLIC,
	}
	if value, ok := bookmarkspb.EProtection_value[input.Protection]; ok {
		bookmark.Protection = bookmarkspb.EProtection(value)
	}
	if input.StoragePeriod > 0 {
		bookmark.StoragePeriod = durationpb.New(input.StoragePeriod)
	}
	if len(input.CameraAccessPoints) > 0 {
		bookmark.CameraDescriptions = &bookmarkspb.CameraDescriptions{}
		for _, accessPoint := range input.CameraAccessPoints {
			bookmark.CameraDescriptions.Descriptions = append(bookmark.CameraDescriptions.Descriptions,
				&bookmarkspb.CameraDescription{CameraAccessPoint: accessPoint})
		}
	}
	resp, err := bookmarkspb.NewBookmarkServiceClient(c.cc).CreateBookmark(ctx, &bookmarkspb.CreateBookmarkRequest{Bookmark: bookmark})
	if err != nil {
		return Bookmark{}, err
	}
	return convertBookmark(resp.GetBookmark()), nil
}

// DeleteBookmark удаляет отметку; уже удалённая — не ошибка.
// NGP: ../ngp.axxon/BL/NativeBL/BookmarkService.cpp:2323-2374.
func (c *Conn) DeleteBookmark(ctx context.Context, id string) error {
	_, err := bookmarkspb.NewBookmarkServiceClient(c.cc).DeleteBookmark(ctx, &bookmarkspb.DeleteBookmarkRequest{Id: id})
	if status.Code(err) == codes.NotFound {
		return nil
	}
	return err
}
