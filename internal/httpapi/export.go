package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"configurator-backend/internal/exports"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

func exportHandlers(service *exports.Service, sessions Sessions, source IndexSource) map[string]http.Handler {
	return map[string]http.Handler{
		"getExportGrant":     getExportGrant(service, sessions, source),
		"getExportReference": getExportReference(),
		"checkExport":        checkExport(service, sessions, source),
		"listExports":        listExports(service, sessions),
		"createExport":       createExport(service, sessions, source),
		"getExport":          getExport(service, sessions),
		"deleteExport":       deleteExport(service, sessions),
		"cancelExport":       cancelExport(service, sessions),
		"retryExport":        retryExport(service, sessions),
		"getExportFileLink":  getExportFileLink(service, sessions),
		"exportDownload":     downloadExport(service, sessions),
	}
}

// ExportSessionDo возвращает сеанс автора для фонового опроса выгрузок.
func ExportSessionDo(sessions Sessions) func(context.Context, string, func(context.Context, ngp.Session) error) error {
	return func(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
		if login == "" {
			return sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error { return fn(ctx, session) })
		}
		if actor, ok := sessions.(interface {
			DoAs(context.Context, string, func(context.Context, ngp.Session) error) error
		}); ok {
			return actor.DoAs(ctx, login, fn)
		}
		return sessions.Do(ctx, func(ctx context.Context, session ngp.Session) error {
			if login != "" && session.Login != login {
				return fmt.Errorf("httpapi: сеанс пользователя %s недоступен", login)
			}
			return fn(ctx, session)
		})
	}
}

func exportUnavailable(service *exports.Service) *problem.Problem {
	if service == nil {
		return problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "выгрузки не настроены")
	}
	return nil
}

func getExportReference() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeExportJSON(w, http.StatusOK, exports.Reference())
	})
}

func getExportGrant(service *exports.Service, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		raw := strings.TrimSpace(r.URL.Query().Get("ids"))
		var ids []string
		if raw != "" {
			ids = strings.Split(raw, ",")
		}
		if len(ids) > 200 {
			problem.Write(w, invalid("ids", "не больше 200 идентификаторов"))
			return
		}
		var grant exports.Grant
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			requested := make([]exports.ExportCamera, len(ids))
			for i, uid := range ids {
				requested[i].UID = uid
			}
			cameras, err := exportResolveCameras(ctx, source, session, requested)
			if err != nil {
				return err
			}
			grant, err = service.Grant(ctx, session, cameras, exportPolicyOverride(ctx))
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		writeExportJSON(w, http.StatusOK, grant)
	})
}

func exportPolicyOverride(ctx context.Context) exports.PolicyOverride {
	state := standState(ctx)
	override := exports.PolicyOverride{Denied: state.exportDenied, OtherCluster: state.otherCluster}
	if state.exportGrant != nil {
		override.Allowed = state.exportGrant.Allowed
		override.PasswordRequired = state.exportGrant.PasswordRequired
		override.PrivacyForced = state.exportGrant.PrivacyForced
		override.Refusal = state.exportGrant.Refusal
	}
	return override
}

func exportResolveCameras(ctx context.Context, source IndexSource, session ngp.Session, requested []exports.ExportCamera) ([]exports.Camera, error) {
	idx, err := source.Index(ctx, session)
	if err != nil {
		return nil, err
	}
	result := make([]exports.Camera, len(requested))
	for i, request := range requested {
		camera := exports.Camera{UID: request.UID}
		entry, err := idx.Get(request.UID)
		if err != nil {
			result[i] = camera
			continue
		}
		camera.Kind = entry.Kind
		camera.Name = entry.Name
		camera.AccessPoint = entry.NGPUID
		camera.Online = entry.Status.Link == "online"
		if serverID, _ := entry.Properties["serverId"].(string); serverID != "" {
			if server, err := idx.Get(serverID); err == nil {
				camera.ServerName = server.Name
			}
		}
		if request.ArchiveID != "" {
			if archive, err := idx.Get(request.ArchiveID); err == nil {
				camera.ArchiveAccessPoint = archive.ArchiveAccessPoint
				if camera.ArchiveAccessPoint == "" && archive.Kind == "archive.local" {
					camera.ArchiveAccessPoint = archive.NGPUID + "/MultimediaStorage"
				}
			}
		}
		result[i] = camera
	}
	return result, nil
}

// exportSupervisorBody — подтверждение второго человека. Надзор не объявлен (В-96), поэтому пароль
// разбирается, чтобы принять тело контракта, и дальше обработчика не уходит.
type exportSupervisorBody struct {
	Login    *string `json:"login"`
	Password *string `json:"password"`
}

func (b *exportSupervisorBody) supervisor() (*exports.Supervisor, error) {
	if b == nil {
		return nil, nil
	}
	if b.Login == nil {
		return nil, invalid("/supervisor/login", "login супервизора обязателен")
	}
	if b.Password == nil {
		return nil, invalid("/supervisor/password", "password супервизора обязателен")
	}
	return &exports.Supervisor{Login: *b.Login}, nil
}

type exportCreateBody struct {
	exports.CreateRequest
	IdempotencyKey string                `json:"idempotencyKey"`
	Password       string                `json:"password"`
	Supervisor     *exportSupervisorBody `json:"supervisor"`
}

func decodeExportCreate(r *http.Request) (exports.CreateRequest, error) {
	var body exportCreateBody
	if err := decodeWriteBody(r, &body); err != nil {
		return exports.CreateRequest{}, err
	}
	supervisor, err := body.Supervisor.supervisor()
	if err != nil {
		return exports.CreateRequest{}, err
	}
	req := body.CreateRequest
	req.IdempotencyKey = body.IdempotencyKey
	req.Password = body.Password
	req.Supervisor = supervisor
	return req, nil
}

func checkExport(service *exports.Service, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		req, err := decodeExportCreate(r)
		if err != nil {
			writeExportError(w, err)
			return
		}
		var result exports.CheckResult
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			cameras, err := exportResolveCameras(ctx, source, session, req.Cameras)
			if err != nil {
				return err
			}
			result, err = service.Check(ctx, session, cameras, req, exportPolicyOverride(ctx))
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		writeExportJSON(w, http.StatusOK, result)
	})
}

func createExport(service *exports.Service, sessions Sessions, source IndexSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		req, err := decodeExportCreate(r)
		if err != nil {
			writeExportError(w, err)
			return
		}
		var job exports.Job
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			cameras, err := exportResolveCameras(ctx, source, session, req.Cameras)
			if err != nil {
				return err
			}
			job, err = service.Create(ctx, session, cameras, req, exportPolicyOverride(ctx))
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		w.Header().Set("Location", "/exports/"+job.ID)
		writeExportJSON(w, http.StatusAccepted, job)
	})
}

func getExport(service *exports.Service, sessions Sessions) http.Handler {
	return exportByID(service, sessions, func(ctx context.Context, session ngp.Session, id string) (exports.Job, error) {
		return service.Get(ctx, session, id)
	})
}

func cancelExport(service *exports.Service, sessions Sessions) http.Handler {
	return exportByID(service, sessions, func(ctx context.Context, session ngp.Session, id string) (exports.Job, error) {
		return service.Cancel(ctx, session, id)
	})
}

func exportByID(service *exports.Service, sessions Sessions, call func(context.Context, ngp.Session, string) (exports.Job, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		var job exports.Job
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			job, err = call(ctx, session, r.PathValue("exportId"))
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		writeExportJSON(w, http.StatusOK, job)
	})
}

func listExports(service *exports.Service, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		query := r.URL.Query()
		options := exports.ListOptions{Mine: query.Get("mine") == "true", Cursor: query.Get("cursor")}
		if query.Get("state") != "" {
			options.States = strings.Split(query.Get("state"), ",")
		}
		if raw := query.Get("limit"); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				problem.Write(w, invalid("limit", "limit должен быть целым числом"))
				return
			}
			options.Limit = value
		}
		var page exports.Page
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			page, err = service.List(ctx, session, options)
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		writeExportJSON(w, http.StatusOK, page)
	})
}

func deleteExport(service *exports.Service, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			return service.Delete(ctx, session, r.PathValue("exportId"))
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func retryExport(service *exports.Service, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		var body struct {
			Password   string                `json:"password"`
			Supervisor *exportSupervisorBody `json:"supervisor"`
		}
		if err := decodeOptionalWriteBody(r, &body); err != nil {
			writeExportError(w, err)
			return
		}
		supervisor, err := body.Supervisor.supervisor()
		if err != nil {
			writeExportError(w, err)
			return
		}
		var job exports.Job
		err = sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			job, err = service.Retry(ctx, session, r.PathValue("exportId"), exports.RetryRequest{Password: body.Password, Supervisor: supervisor}, exportPolicyOverride(ctx))
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		w.Header().Set("Location", "/exports/"+job.ID)
		writeExportJSON(w, http.StatusAccepted, job)
	})
}

func getExportFileLink(service *exports.Service, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		var link exports.Link
		err := sessions.Do(r.Context(), func(ctx context.Context, session ngp.Session) error {
			var err error
			link, err = service.Link(ctx, session, r.PathValue("exportId"), r.PathValue("fileId"), exports.LinkOptions{BaseURL: exportRequestBaseURL(r), Stub: standState(ctx).generation > 0})
			return err
		})
		if err != nil {
			writeExportError(w, err)
			return
		}
		writeExportJSON(w, http.StatusOK, link)
	})
}

func exportRequestBaseURL(r *http.Request) string {
	scheme := r.Header.Get("X-Forwarded-Proto")
	if scheme == "" {
		scheme = "http"
		if r.TLS != nil {
			scheme = "https"
		}
	}
	host := r.Header.Get("X-Forwarded-Host")
	if host == "" {
		host = r.Host
	}
	prefix := strings.TrimRight(r.Header.Get("X-Forwarded-Prefix"), "/")
	return scheme + "://" + host + prefix
}

func exportContentPath(path string) (string, string, bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 5 || parts[0] != "exports" || parts[2] != "files" || parts[4] != "content" || parts[1] == "" || parts[3] == "" {
		return "", "", false
	}
	return parts[1], parts[3], true
}

func downloadExport(service *exports.Service, sessions Sessions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := exportUnavailable(service); err != nil {
			problem.Write(w, err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			problem.Write(w, noRoute(r.Method, r.URL.EscapedPath()))
			return
		}
		id, fileID, ok := exportContentPath(r.URL.EscapedPath())
		if !ok {
			problem.Write(w, noRoute(r.Method, r.URL.EscapedPath()))
			return
		}
		expires, err := strconv.ParseInt(r.URL.Query().Get("expires"), 10, 64)
		if err != nil {
			problem.Write(w, invalid("expires", "срок ссылки должен быть числом"))
			return
		}
		offset, _, partial, end, err := exportRange(r.Header.Get("Range"))
		if err != nil {
			problem.Write(w, exportProblemRange())
			return
		}
		if r.Method == http.MethodHead {
			serveExportHead(w, r, service, id, fileID, expires, offset, partial, end)
			return
		}
		var download exports.Download
		var size, length int64
		open := func(offset int64) error {
			var err error
			download, err = service.Open(r.Context(), ngp.Session{}, id, fileID, expires, r.URL.Query().Get("token"), offset)
			return err
		}
		initial := offset
		if end == -2 {
			initial = 0
		}
		err = open(initial)
		if err == nil {
			size = download.File.SizeBytes
			if end == -2 {
				download.Reader.Close()
				length = min(offset, size)
				offset = size - length
				err = open(offset)
			}
		}
		if err == nil {
			if length == 0 {
				length = size - offset
				if end >= 0 {
					last := min(end, size-1)
					length = last - offset + 1
				}
			}
			if length < 0 || offset+length > size {
				err = exportProblemRange()
			}
		}
		if err != nil {
			writeExportError(w, err)
			return
		}
		defer download.Reader.Close()
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", download.File.MediaType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": download.File.Name}))
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		if partial {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+length-1, size))
			w.WriteHeader(http.StatusPartialContent)
		} else {
			w.WriteHeader(http.StatusOK)
		}
		if r.Method == http.MethodHead || length == 0 {
			return
		}
		_, _ = io.CopyN(w, download.Reader, length)
	})
}

func serveExportHead(w http.ResponseWriter, r *http.Request, service *exports.Service, id, fileID string, expires int64, offset int64, partial bool, end int64) {
	file, err := service.Stat(r.Context(), ngp.Session{}, id, fileID, expires, r.URL.Query().Get("token"))
	if err != nil {
		writeExportError(w, err)
		return
	}
	size := file.SizeBytes
	if offset < 0 || offset > size || partial && offset == size && size > 0 {
		problem.Write(w, exportProblemRange())
		return
	}
	length := size - offset
	if end == -2 {
		length = min(offset, size)
		offset = size - length
	} else if end >= 0 {
		length = min(end, size-1) - offset + 1
	}
	if length < 0 {
		problem.Write(w, exportProblemRange())
		return
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Type", file.MediaType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	if partial {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+length-1, size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
}

func exportProblemRange() *problem.Problem {
	return problem.New(http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", "Диапазон за пределами файла")
}

func exportRange(raw string) (offset, length int64, partial bool, end int64, err error) {
	length, end = -1, -1
	if raw == "" {
		return 0, length, false, end, nil
	}
	if !strings.HasPrefix(raw, "bytes=") || strings.Contains(raw, ",") {
		return 0, 0, false, 0, errors.New("range")
	}
	before, after, ok := strings.Cut(strings.TrimPrefix(raw, "bytes="), "-")
	if !ok {
		return 0, 0, false, 0, errors.New("range")
	}
	if before == "" {
		suffix, parseErr := strconv.ParseInt(after, 10, 64)
		if parseErr != nil || suffix <= 0 {
			return 0, 0, false, 0, errors.New("range")
		}
		return suffix, -1, true, -2, nil
	}
	offset, err = strconv.ParseInt(before, 10, 64)
	if err != nil || offset < 0 {
		return 0, 0, false, 0, errors.New("range")
	}
	if after != "" {
		end, err = strconv.ParseInt(after, 10, 64)
		if err != nil || end < offset {
			return 0, 0, false, 0, errors.New("range")
		}
	}
	return offset, -1, true, end, nil
}

func writeExportJSON(w http.ResponseWriter, status int, body any) {
	writeArchiveJSON(w, status, body)
}

func writeExportError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		if p.Code == "RANGE_NOT_SATISFIABLE" {
			if size, ok := p.Params["size"].(int64); ok {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
			}
		}
		problem.Write(w, p)
		return
	}
	problem.Write(w, ngp.ToProblem(err))
}
