// Пакет archview читает шкалу, календарь и отметки камеры поверх архивных RPC NGP.
package archview

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
)

var (
	ErrFrom           = errors.New("некорректное начало окна")
	ErrTo             = errors.New("конец окна должен быть позже начала")
	ErrNote           = errors.New("заметка не должна быть пустой")
	ErrInvalidCursor  = errors.New("курсор просрочен или чужой")
	ErrBookmarkHidden = errors.New("отметка не стала видимой за 2 секунды")
)

// NGP — архивные вызовы, необходимые чтению шкалы и отметок.
type NGP interface {
	ArchiveContexts(context.Context, string) ([]ngp.ArchiveContext, error)
	Replications(context.Context, string) ([]ngp.Replication, error)
	History(context.Context, string, time.Time, time.Time) (ngp.History, error)
	ListBookmarks(context.Context, time.Time, time.Time, string) ([]ngp.Bookmark, error)
	CreateBookmark(context.Context, ngp.Bookmark) (ngp.Bookmark, error)
	UserLogins(context.Context) (map[string]string, error)
}

// Camera — камера консоли и сведения о её хранилищах, которые нельзя вывести из истории NGP.
type Camera struct {
	UID            string
	AccessPoint    string
	Location       *time.Location
	DeviceArchives map[string]bool
	ArchiveServers map[string]string
}

// Service не хранит состояние шкалы: идентификаторы вычисляются одинаково на всех экземплярах.
type Service struct {
	ngp               NGP
	Now               func() time.Time
	PollDelay         time.Duration
	VisibilityTimeout time.Duration
}

func New(client NGP) *Service {
	return &Service{ngp: client, Now: time.Now, PollDelay: 50 * time.Millisecond, VisibilityTimeout: 2 * time.Second}
}

// Unavailable — часть архива, не ответившая на чтение.
type Unavailable struct {
	What   string `json:"what"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Span — интервал записи одной дорожки.
type Span struct {
	SpanID      string    `json:"spanId"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	ArchiveID   string    `json:"archiveId"`
	RecordingID string    `json:"recordingId"`
	Source      string    `json:"source"`
	BackupOnly  bool      `json:"backupOnly"`
	Fenced      bool      `json:"fenced"`
}

// Page — страница шкалы.
type Page struct {
	Items       []Span        `json:"items"`
	NextCursor  string        `json:"nextCursor,omitempty"`
	Unavailable []Unavailable `json:"unavailable"`
}

// SpanID — стабильный идентификатор ADR-028 от необрезанного начала интервала.
func SpanID(archive, source string, start time.Time) string {
	return shortHash("span/1" + archive + source + fmt.Sprintf("%d", start.UnixMilli()))
}

// RecordingID — стабильный идентификатор записи дорожки.
func RecordingID(source string) string { return shortHash("rec/1" + source) }

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return base64.RawURLEncoding.EncodeToString(sum[:])[:22]
}

type track struct {
	archive string
	source  string
	primary bool
	kind    string
	server  string
}

func (s *Service) tracks(ctx context.Context, camera Camera) ([]track, error) {
	contexts, err := s.ngp.ArchiveContexts(ctx, camera.AccessPoint)
	if err != nil {
		return nil, err
	}
	var result []track
	live := map[string]bool{}
	for _, archive := range contexts {
		live[archive.StorageUID] = true
		kind := "live"
		if camera.DeviceArchives[archive.StorageUID] {
			kind = "device"
		}
		for _, source := range archive.Sources {
			if source.AccessPoint == "" {
				continue
			}
			result = append(result, track{
				archive: archive.StorageUID, source: source.AccessPoint, primary: archive.IsDefault,
				kind: kind, server: camera.ArchiveServers[archive.StorageUID],
			})
		}
	}
	replications, err := s.ngp.Replications(ctx, camera.AccessPoint)
	if err != nil {
		return nil, err
	}
	for _, replication := range replications {
		if !live[replication.StorageUID] && replication.BackupSource != "" {
			result = append(result, track{archive: replication.StorageUID, source: replication.BackupSource, kind: "backfill"})
		}
	}
	return result, nil
}

func (s *Service) location(camera Camera) *time.Location {
	if camera.Location != nil {
		return camera.Location
	}
	return time.Local
}

func (s *Service) window(camera Camera, from, to time.Time) (time.Time, time.Time, error) {
	if from.IsZero() {
		from = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if to.IsZero() {
		to = s.Now().In(s.location(camera)).AddDate(0, 0, 1)
	}
	if !from.Before(to) {
		return time.Time{}, time.Time{}, ErrTo
	}
	return from, to, nil
}

// Timeline читает страницу из 200 спанов.
func (s *Service) Timeline(ctx context.Context, camera Camera, from, to time.Time, cursor string) (Page, error) {
	return s.TimelinePage(ctx, camera, from, to, cursor, 200)
}

// TimelinePage читает страницу заданного размера; HTTP проверяет limit до вызова.
func (s *Service) TimelinePage(ctx context.Context, camera Camera, from, to time.Time, cursor string, limit int) (Page, error) {
	from, to, err := s.window(camera, from, to)
	if err != nil {
		return Page{}, err
	}
	tracks, err := s.tracks(ctx, camera)
	if err != nil {
		return Page{}, err
	}
	type rawSpan struct {
		track track
		begin time.Time
		end   time.Time
	}
	var raw []rawSpan
	unavailable := map[string]Unavailable{}
	for _, track := range tracks {
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		history, callErr := s.ngp.History(callCtx, track.source, from, to)
		cancel()
		if historyUnavailable(track, history, callErr) {
			unavailable[unavailableKey(track)] = unavailableForTrack(track, history, callErr)
			continue
		}
		if callErr != nil {
			return Page{}, callErr
		}
		for _, interval := range history.Intervals {
			if interval.End.After(from) && interval.Begin.Before(to) && interval.End.After(interval.Begin) {
				raw = append(raw, rawSpan{track: track, begin: interval.Begin, end: interval.End})
			}
		}
	}
	primary := make([]ngp.HistoryInterval, 0)
	for _, span := range raw {
		if span.track.primary {
			primary = append(primary, ngp.HistoryInterval{Begin: span.begin, End: span.end})
		}
	}
	byID := map[string]Span{}
	for _, span := range raw {
		start, end := maxTime(span.begin, from), minTime(span.end, to)
		id := SpanID(span.track.archive, span.track.source, span.begin)
		backupOnly := !span.track.primary && !overlapsAny(primary, span.begin, span.end)
		item := Span{
			SpanID: id, Start: start, End: end, ArchiveID: extid.FromNGP(span.track.archive),
			RecordingID: RecordingID(span.track.source), Source: span.track.kind, BackupOnly: backupOnly, Fenced: false,
		}
		if previous, ok := byID[id]; !ok || previous.End.Before(item.End) {
			byID[id] = item
		}
	}
	items := make([]Span, 0, len(byID))
	for _, item := range byID {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Start.Equal(items[j].Start) {
			return items[i].SpanID < items[j].SpanID
		}
		return items[i].Start.Before(items[j].Start)
	})
	start := 0
	if cursor != "" {
		mark, err := decodeCursor(cursor)
		if err != nil || mark.Camera != camera.UID {
			return Page{}, ErrInvalidCursor
		}
		start = sort.Search(len(items), func(i int) bool {
			return items[i].Start.After(mark.Start) || items[i].Start.Equal(mark.Start) && items[i].SpanID > mark.ID
		})
	}
	end := min(len(items), start+limit)
	page := Page{Items: items[start:end], Unavailable: unavailableValues(unavailable)}
	if end < len(items) {
		page.NextCursor = encodeCursor(cursorMark{Camera: camera.UID, Start: items[end-1].Start, ID: items[end-1].SpanID})
	}
	if page.Items == nil {
		page.Items = []Span{}
	}
	return page, nil
}

func historyUnavailable(track track, history ngp.History, err error) bool {
	if history.Result == "TRY_LATER" {
		return true
	}
	if err == nil {
		return false
	}
	code := status.Code(err)
	return code == codes.Unavailable || code == codes.DeadlineExceeded
}

func unavailableKey(track track) string {
	if track.server != "" {
		return "server:" + track.server
	}
	return track.archive
}

func unavailableForTrack(track track, history ngp.History, err error) Unavailable {
	if track.server != "" {
		return Unavailable{What: "server", ID: track.server, Reason: unavailableReason(history, err)}
	}
	return Unavailable{What: "volume", ID: extid.FromNGP(track.archive), Reason: unavailableReason(history, err)}
}

func unavailableReason(history ngp.History, err error) string {
	if history.Result == "TRY_LATER" {
		return "архив просит повторить чтение позже"
	}
	if err != nil {
		return err.Error()
	}
	return "архив недоступен"
}

func unavailableValues(values map[string]Unavailable) []Unavailable {
	result := make([]Unavailable, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func overlapsAny(intervals []ngp.HistoryInterval, from, to time.Time) bool {
	for _, interval := range intervals {
		if interval.End.After(from) && interval.Begin.Before(to) {
			return true
		}
	}
	return false
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// RecordingDays — сутки календаря и неответившие архивы.
type RecordingDays struct {
	Days        []Day         `json:"days"`
	Unavailable []Unavailable `json:"unavailable"`
}

type Day struct {
	Date     string `json:"date"`
	Recorded bool   `json:"recorded"`
}

// Days объединяет календари дорожек и заполняет каждые сутки окна, максимум год.
func (s *Service) Days(ctx context.Context, camera Camera, from, to time.Time) (RecordingDays, error) {
	location := s.location(camera)
	if to.IsZero() {
		to = s.Now().In(location)
	}
	to = localMidnight(to, location)
	if from.IsZero() {
		from = to.AddDate(0, 0, -30)
	}
	from = localMidnight(from, location)
	if from.After(to) {
		return RecordingDays{}, ErrTo
	}
	if from.AddDate(1, 0, 0).Before(to) {
		return RecordingDays{}, ErrFrom
	}
	tracks, err := s.tracks(ctx, camera)
	if err != nil {
		return RecordingDays{}, err
	}
	var recorded []ngp.HistoryInterval
	unavailable := map[string]Unavailable{}
	for _, track := range tracks {
		// GetCalendar NGP делит запись по суткам UTC, контракту нужны сутки пояса системы, поэтому сутки считаем по истории.
		callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		history, callErr := s.ngp.History(callCtx, track.source, from, to.AddDate(0, 0, 1))
		cancel()
		if historyUnavailable(track, history, callErr) {
			unavailable[unavailableKey(track)] = unavailableForTrack(track, history, callErr)
			continue
		}
		if callErr != nil {
			return RecordingDays{}, callErr
		}
		recorded = append(recorded, history.Intervals...)
	}
	result := RecordingDays{Unavailable: unavailableValues(unavailable)}
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		result.Days = append(result.Days, Day{
			Date: day.Format("2006-01-02"), Recorded: overlapsAny(recorded, day, day.AddDate(0, 0, 1)),
		})
	}
	return result, nil
}

// localMidnight — начало календарной даты значения в поясе location.
func localMidnight(value time.Time, location *time.Location) time.Time {
	year, month, day := value.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, location)
}

// Bookmark — отметка контракта.
type Bookmark struct {
	ID       string     `json:"id"`
	DeviceID string     `json:"deviceId"`
	Note     string     `json:"note"`
	Occurred time.Time  `json:"occurred"`
	At       time.Time  `json:"at"`
	By       string     `json:"by"`
	Type     string     `json:"type"`
	To       *time.Time `json:"to,omitempty"`
}

// BookmarkInput — создание момента или отрезка.
type BookmarkInput struct {
	Note     string
	Type     string
	Occurred time.Time
	To       *time.Time
}

// BookmarkPage — страница отметок, новые сверху.
type BookmarkPage struct {
	Items      []Bookmark `json:"items"`
	NextCursor string     `json:"nextCursor,omitempty"`
}

func convertBookmark(value ngp.Bookmark, cameraUID, login, userID string, logins map[string]string) Bookmark {
	by := value.UserID
	if value.UserID == userID {
		by = login
	} else if known := logins[value.UserID]; known != "" {
		by = known
	}
	result := Bookmark{
		ID: value.ID, DeviceID: cameraUID, Note: value.Message, Occurred: value.Begin,
		At: value.CreationTime, By: by, Type: "moment",
	}
	if value.End.Sub(value.Begin) <= time.Millisecond && !value.CreationTime.Before(value.Begin) && value.CreationTime.Sub(value.Begin) < time.Second {
		// NGP хранит только границы. Контракт требует occurred == at у момента «сейчас»,
		// поэтому момент, созданный меньше секунды назад, считается текущим и при повторном чтении.
		result.At = result.Occurred
	}
	if value.End.Sub(value.Begin) > time.Millisecond {
		result.Type = "span"
		end := value.End
		result.To = &end
	}
	return result
}

// Bookmarks читает страницу из 200 отметок.
func (s *Service) Bookmarks(ctx context.Context, user ngp.Session, camera Camera, from, to time.Time, cursor string) (BookmarkPage, error) {
	return s.BookmarksPage(ctx, user, camera, from, to, cursor, 200)
}

// BookmarksPage читает отметки в окне по пересечению и сортирует новые сверху.
func (s *Service) BookmarksPage(ctx context.Context, user ngp.Session, camera Camera, from, to time.Time, cursor string, limit int) (BookmarkPage, error) {
	from, to, err := s.window(camera, from, to)
	if err != nil {
		return BookmarkPage{}, err
	}
	values, err := s.ngp.ListBookmarks(ctx, from, to, camera.AccessPoint)
	if err != nil {
		return BookmarkPage{}, err
	}
	// Список пользователей нужен только чужим отметкам; без прав на него автор — UserID.
	var logins map[string]string
	for _, value := range values {
		if value.UserID != user.UserID {
			logins, _ = s.ngp.UserLogins(ctx)
			break
		}
	}
	items := make([]Bookmark, 0, len(values))
	for _, value := range values {
		if !value.End.After(from) || !value.Begin.Before(to) {
			continue
		}
		items = append(items, convertBookmark(value, camera.UID, user.Login, user.UserID, logins))
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].At.Equal(items[j].At) {
			return items[i].ID < items[j].ID
		}
		return items[i].At.After(items[j].At)
	})
	start := 0
	if cursor != "" {
		mark, err := decodeCursor(cursor)
		if err != nil || mark.Camera != camera.UID {
			return BookmarkPage{}, ErrInvalidCursor
		}
		start = sort.Search(len(items), func(i int) bool {
			return items[i].At.Before(mark.Start) || items[i].At.Equal(mark.Start) && items[i].ID > mark.ID
		})
		if start == len(items) {
			return BookmarkPage{}, ErrInvalidCursor
		}
	}
	end := min(len(items), start+limit)
	page := BookmarkPage{Items: items[start:end]}
	if end < len(items) {
		page.NextCursor = encodeCursor(cursorMark{Camera: camera.UID, Start: items[end-1].At, ID: items[end-1].ID})
	}
	if page.Items == nil {
		page.Items = []Bookmark{}
	}
	return page, nil
}

// CreateBookmark создаёт отметку и ждёт её появления в ListBookmarks не дольше двух секунд.
func (s *Service) CreateBookmark(ctx context.Context, user ngp.Session, camera Camera, input BookmarkInput) (Bookmark, error) {
	if strings.TrimSpace(input.Note) == "" {
		return Bookmark{}, ErrNote
	}
	if input.Type == "" {
		input.Type = "moment"
	}
	if input.Occurred.IsZero() {
		// NGP хранит creation_time в миллисекундах (../ngp.axxon/BL/NativeBL/BookmarkService.cpp:128-147):
		// с наносекундами момент «сейчас» оказался бы позже creation_time, и occurred != at (ПС-4).
		input.Occurred = s.Now().UTC().Truncate(time.Millisecond)
	}
	var end time.Time
	switch input.Type {
	case "moment":
		if input.To != nil {
			return Bookmark{}, ErrTo
		}
		end = input.Occurred.Add(time.Millisecond)
	case "span":
		if input.To == nil || !input.To.After(input.Occurred) {
			return Bookmark{}, ErrTo
		}
		end = *input.To
	default:
		return Bookmark{}, ErrTo
	}
	created, err := s.ngp.CreateBookmark(ctx, ngp.Bookmark{
		Message: input.Note, Begin: input.Occurred, End: end, CameraAccessPoints: []string{camera.AccessPoint},
	})
	if err != nil {
		return Bookmark{}, err
	}
	deadline := s.Now().Add(s.VisibilityTimeout)
	for {
		values, listErr := s.ngp.ListBookmarks(ctx, input.Occurred.Add(-time.Millisecond), end.Add(time.Millisecond), camera.AccessPoint)
		if listErr != nil {
			return Bookmark{}, listErr
		}
		for _, value := range values {
			if value.ID == created.ID {
				return convertBookmark(value, camera.UID, user.Login, user.UserID, nil), nil
			}
		}
		if !s.Now().Before(deadline) {
			return Bookmark{}, ErrBookmarkHidden
		}
		timer := time.NewTimer(s.PollDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return Bookmark{}, ctx.Err()
		case <-timer.C:
		}
	}
}

type cursorMark struct {
	Camera string    `json:"camera"`
	Start  time.Time `json:"start"`
	ID     string    `json:"id"`
}

func encodeCursor(mark cursorMark) string {
	value, _ := json.Marshal(mark)
	return base64.RawURLEncoding.EncodeToString(value)
}

func decodeCursor(value string) (cursorMark, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return cursorMark{}, err
	}
	var mark cursorMark
	if err := json.Unmarshal(raw, &mark); err != nil || mark.Camera == "" || mark.ID == "" || mark.Start.IsZero() {
		return cursorMark{}, ErrInvalidCursor
	}
	return mark, nil
}
