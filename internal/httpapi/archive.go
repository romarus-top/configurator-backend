package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/archfetch"
	"configurator-backend/internal/archview"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func archiveHandlers(view *archview.Service, fetch *archfetch.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) map[string]http.Handler {
	return map[string]http.Handler{
		"getUnitTimeline":      getUnitTimeline(view, conn, sessions, source),
		"getUnitRecordingDays": getUnitRecordingDays(view, conn, sessions, source),
		"listUnitBookmarks":    listUnitBookmarks(view, conn, sessions, source),
		"createUnitBookmark":   createUnitBookmark(view, conn, sessions, source),
		"fetchUnitArchive":     fetchUnitArchive(fetch, conn, sessions, source),
	}
}

func archiveEntry(ctx context.Context, source IndexSource, session ngp.Session, uid string) (index.Entry, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return index.Entry{}, err
	}
	entry, err := idx.Get(uid)
	if err != nil {
		return index.Entry{}, problem.New(http.StatusNotFound, problem.CodeNotFound, "объект не найден")
	}
	if entry.Kind != "camera" {
		return index.Entry{}, notSupported("/kind", "объект не является камерой")
	}
	return entry, nil
}

func archiveLocation(ctx context.Context, conn *ngp.Conn) (*time.Location, error) {
	name := standState(ctx).timezone
	if name == "" && conn != nil {
		var err error
		name, err = conn.TimeZone(ctx)
		if err != nil {
			return nil, err
		}
	}
	if name == "" {
		name = "UTC"
	}
	return time.LoadLocation(name)
}

func archiveViewCamera(ctx context.Context, source IndexSource, conn *ngp.Conn, session ngp.Session, uid string) (archview.Camera, error) {
	entry, err := archiveEntry(ctx, source, session, uid)
	if err != nil {
		return archview.Camera{}, err
	}
	location, err := archiveLocation(ctx, conn)
	if err != nil {
		return archview.Camera{}, err
	}
	camera := archview.Camera{
		UID: entry.UID, AccessPoint: entry.NGPUID, Location: location,
		DeviceArchives: map[string]bool{}, ArchiveServers: map[string]string{},
	}
	idx, err := source.Index(ctx, session)
	if err != nil {
		return archview.Camera{}, err
	}
	children, err := idx.Children("archives", entry.UID, "", 1000)
	if err == nil {
		for _, child := range children.Items {
			if child.Kind == "storage" {
				camera.DeviceArchives[child.ArchiveAccessPoint] = true
			}
		}
	}
	cursor := ""
	for {
		page, listErr := idx.List(index.Filter{Kinds: []string{"archive.local"}}, cursor, 1000)
		if listErr != nil {
			return archview.Camera{}, listErr
		}
		for _, item := range page.Items {
			archive := item.Entry
			server, getErr := idx.Get(archive.ParentID)
			if getErr == nil && server.Status.Link == "offline" {
				camera.ArchiveServers[archive.NGPUID] = server.UID
			}
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return camera, nil
}

func queryArchiveTime(r *http.Request, name string) (time.Time, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return time.Time{}, nil
	}
	value, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, invalid("/"+name, name+" должен быть датой и временем RFC3339")
	}
	return value, nil
}

func queryArchiveLimit(r *http.Request) (int, error) {
	limit := 200
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return 0, invalid("/limit", "limit должен быть целым числом от 1 до 1000")
		}
		limit = value
	}
	if limit < 1 || limit > 1000 {
		return 0, invalid("/limit", "limit должен быть от 1 до 1000")
	}
	return limit, nil
}

func getUnitTimeline(service *archview.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "шкала не настроена"))
			return
		}
		from, err := queryArchiveTime(r, "from")
		if err == nil {
			var to time.Time
			to, err = queryArchiveTime(r, "to")
			if err == nil {
				var limit int
				limit, err = queryArchiveLimit(r)
				if err == nil {
					var page archview.Page
					err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
						camera, cameraErr := archiveViewCamera(ctx, source, conn, session, r.PathValue("uid"))
						if cameraErr != nil {
							return cameraErr
						}
						page, cameraErr = service.TimelinePage(ctx, camera, from, to, r.URL.Query().Get("cursor"), limit)
						return cameraErr
					})
					if err == nil {
						writeArchiveJSON(w, http.StatusOK, page)
						return
					}
				}
			}
		}
		writeArchiveError(w, err)
	})
}

func queryRecordingDate(r *http.Request, name string) (time.Time, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return time.Time{}, nil
	}
	value, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, invalid("/"+name, name+" должен быть датой ГГГГ-ММ-ДД")
	}
	return value, nil
}

func getUnitRecordingDays(service *archview.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "календарь не настроен"))
			return
		}
		from, err := queryRecordingDate(r, "from")
		if err == nil {
			var to time.Time
			to, err = queryRecordingDate(r, "to")
			if err == nil {
				var days archview.RecordingDays
				err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
					camera, cameraErr := archiveViewCamera(ctx, source, conn, session, r.PathValue("uid"))
					if cameraErr != nil {
						return cameraErr
					}
					days, cameraErr = service.Days(ctx, camera, from, to)
					return cameraErr
				})
				if err == nil {
					writeArchiveJSON(w, http.StatusOK, days)
					return
				}
			}
		}
		writeArchiveError(w, err)
	})
}

func listUnitBookmarks(service *archview.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "отметки не настроены"))
			return
		}
		from, err := queryArchiveTime(r, "from")
		if err == nil {
			var to time.Time
			to, err = queryArchiveTime(r, "to")
			if err == nil {
				var limit int
				limit, err = queryArchiveLimit(r)
				if err == nil {
					var page archview.BookmarkPage
					err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
						camera, cameraErr := archiveViewCamera(ctx, source, conn, session, r.PathValue("uid"))
						if cameraErr != nil {
							return cameraErr
						}
						page, cameraErr = service.BookmarksPage(ctx, session, camera, from, to, r.URL.Query().Get("cursor"), limit)
						return cameraErr
					})
					if err == nil {
						writeArchiveJSON(w, http.StatusOK, page)
						return
					}
				}
			}
		}
		writeArchiveError(w, err)
	})
}

type bookmarkCreateRequest struct {
	Note     string `json:"note"`
	Occurred string `json:"occurred"`
	Type     string `json:"type"`
	To       string `json:"to"`
}

func createUnitBookmark(service *archview.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "отметки не настроены"))
			return
		}
		var req bookmarkCreateRequest
		if err := decodeWriteBody(r, &req); err != nil {
			writeArchiveError(w, err)
			return
		}
		input := archview.BookmarkInput{Note: req.Note, Type: req.Type}
		var err error
		if req.Occurred != "" {
			input.Occurred, err = time.Parse(time.RFC3339, req.Occurred)
			if err != nil {
				writeArchiveError(w, invalid("/occurred", "occurred должен быть датой и временем RFC3339"))
				return
			}
		}
		if req.To != "" {
			value, parseErr := time.Parse(time.RFC3339, req.To)
			if parseErr != nil {
				writeArchiveError(w, invalid("/to", "to должен быть датой и временем RFC3339"))
				return
			}
			input.To = &value
		}
		var created archview.Bookmark
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			camera, cameraErr := archiveViewCamera(ctx, source, conn, session, r.PathValue("uid"))
			if cameraErr != nil {
				return cameraErr
			}
			created, cameraErr = service.CreateBookmark(ctx, session, camera, input)
			return cameraErr
		})
		if err != nil {
			writeArchiveError(w, err)
			return
		}
		writeArchiveJSON(w, http.StatusCreated, created)
	})
}

type archiveFetchRequest struct {
	ArchiveID string `json:"archiveId"`
	From      string `json:"from"`
	To        string `json:"to"`
	EdgeOnly  bool   `json:"edgeOnly"`
}

func fetchUnitArchive(service *archfetch.Service, conn *ngp.Conn, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if service == nil {
			problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "дозапись не настроена"))
			return
		}
		var req archiveFetchRequest
		if err := decodeWriteBody(r, &req); err != nil {
			writeArchiveError(w, err)
			return
		}
		from, err := time.Parse(time.RFC3339, req.From)
		if err != nil {
			writeArchiveError(w, invalid("/from", "from должен быть датой и временем RFC3339"))
			return
		}
		to, err := time.Parse(time.RFC3339, req.To)
		if err != nil {
			writeArchiveError(w, invalid("/to", "to должен быть датой и временем RFC3339"))
			return
		}
		var result archfetch.Result
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			entry, entryErr := archiveEntry(ctx, source, session, r.PathValue("uid"))
			if entryErr != nil {
				return entryErr
			}
			location, locationErr := archiveLocation(ctx, conn)
			if locationErr != nil {
				return locationErr
			}
			result, entryErr = service.Fetch(ctx, session, archfetch.Camera{
				UID: entry.UID, AccessPoint: entry.NGPUID, ArchiveID: req.ArchiveID, Location: location,
			}, from, to, req.EdgeOnly)
			return entryErr
		})
		if err != nil {
			writeArchiveError(w, err)
			return
		}
		writeArchiveJSON(w, http.StatusOK, result)
	})
}

func writeArchiveJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeArchiveError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	switch {
	case errors.As(err, &p):
		problem.Write(w, p)
	case errors.Is(err, archview.ErrFrom):
		problem.Write(w, invalid("/from", "начало окна вне допустимого диапазона"))
	case errors.Is(err, archview.ErrTo) || errors.Is(err, archfetch.ErrTo):
		problem.Write(w, invalid("/to", "конец должен быть позже начала"))
	case errors.Is(err, archview.ErrNote):
		problem.Write(w, invalid("/note", "заметка не должна быть пустой"))
	case errors.Is(err, archview.ErrInvalidCursor):
		problem.Write(w, invalidCursor())
	case errors.Is(err, archfetch.ErrNoPrimary):
		problem.Write(w, problem.New(http.StatusConflict, "NO_PRIMARY", "у камеры нет указанного основного архива"))
	case errors.Is(err, archfetch.ErrOtherCluster):
		problem.Write(w, problem.New(http.StatusConflict, "OTHER_CLUSTER", "архив принадлежит другому кластеру"))
	case status.Code(err) == codes.PermissionDenied:
		problem.Write(w, problem.New(http.StatusForbidden, problem.CodePermissionDenied, "нет права чтения или создания отметок"))
	default:
		problem.Write(w, ngp.ToProblem(err))
	}
}
