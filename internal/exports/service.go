package exports

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/sse"
)

func (s *Service) Create(ctx context.Context, session ngp.Session, cameras []Camera, req CreateRequest, override PolicyOverride) (Job, error) {
	return s.create(ctx, session, cameras, req, override, "")
}

func (s *Service) create(ctx context.Context, session ngp.Session, cameras []Camera, req CreateRequest, override PolicyOverride, retryOf string) (Job, error) {
	bodyHash := requestHash(req, idemKey(session.UserID, req.IdempotencyKey))
	if req.IdempotencyKey != "" {
		value, _, found, err := s.readIdem(ctx, session.UserID, req.IdempotencyKey)
		if err != nil {
			return Job{}, err
		}
		if found {
			if value.BodyHash != bodyHash {
				return Job{}, exportError(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Ключ идемпотентности уже использован с другим телом", "/idempotencyKey", nil)
			}
			job, found, err := s.readJob(ctx, value.ExportID)
			if err != nil {
				return Job{}, err
			}
			if found {
				return publicJob(job), nil
			}
		}
	}
	checked, analyses, err := s.check(ctx, cameras, req, override)
	if err != nil {
		return Job{}, err
	}
	if len(checked.Errors) > 0 {
		return Job{}, checked.Errors[0]
	}
	grant, err := s.rights(ctx, override)
	if err != nil {
		return Job{}, err
	}
	jobs, err := s.listJobs(ctx)
	if err != nil {
		return Job{}, err
	}
	active := 0
	for _, job := range jobs {
		if owns(session, job) && activeJob(job) {
			active++
		}
	}
	if active >= s.Limits.MaxActivePerUser {
		return Job{}, exportError(http.StatusConflict, problem.CodeBusy, "Активных выгрузок слишком много: дождитесь или отмените", "", map[string]any{"limit": "maxActivePerUser", "max": s.Limits.MaxActivePerUser})
	}
	now := s.Now()
	record := jobRecord{
		V: 1, ID: newUUID(), ByID: session.UserID, By: session.Login, CreatedAt: now, RetryOf: retryOf,
		Request: req, State: "queued", Progress: Progress{Total: len(req.Cameras)}, Names: checked.Files,
		Enforced:  Enforced{Privacy: grant.PrivacyForced, Watermark: grant.Watermark, Password: grant.PasswordRequired},
		Transcode: checked.Transcode, TouchedAt: now,
		Lease: &leaseRecord{Instance: s.Instance, Gen: 1, Until: now.Add(s.Lease)},
	}
	byUID := make(map[string]Camera, len(cameras))
	for _, camera := range cameras {
		byUID[camera.UID] = camera
	}
	record.Cameras = make([]Camera, len(req.Cameras))
	record.Parts = make([]partRecord, len(req.Cameras))
	var from, to time.Time
	if req.Mode == "video" && len(req.Periods) > 0 {
		from, to = req.Periods[0].From, req.Periods[0].To
		for _, period := range req.Periods[1:] {
			if period.From.Before(from) {
				from = period.From
			}
			if period.To.After(to) {
				to = period.To
			}
		}
	}
	for i, requested := range req.Cameras {
		camera := byUID[requested.UID]
		camera.Sources = analyses[i].sources
		record.Cameras[i] = camera
		part := partRecord{UID: requested.UID, State: "wait", Partial: analyses[i].partial}
		if req.Mode == "frame" {
			at := now
			if req.Source != "live" && req.At != nil {
				at = *req.At
			}
			part.At = &at
		} else {
			part.From, part.To = &from, &to
		}
		record.Parts[i] = part
	}
	if req.Password != "" {
		format, _ := exportFormat(req.Format)
		if format.Password == "zip" {
			keys, err := newZIPKeys(req.Password, 2*len(req.Cameras))
			if err != nil {
				return Job{}, err
			}
			record.ZIP = &zipRecord{Entries: keys}
			record.PasswordProtected = true
		}
	}
	record.Request.Password = ""
	record.Request.IdempotencyKey = ""
	if record.Request.Supervisor != nil {
		record.Request.Supervisor.Password = ""
	}
	key := ""
	idem := idemRecord{}
	if req.IdempotencyKey != "" {
		key = idemKey(session.UserID, req.IdempotencyKey)
		idem = idemRecord{ExportID: record.ID, BodyHash: bodyHash, At: now}
	}
	conflict, err := s.createRecords(ctx, record, idem, key)
	if err != nil {
		return Job{}, err
	}
	if conflict {
		if req.IdempotencyKey != "" {
			value, _, found, readErr := s.readIdem(ctx, session.UserID, req.IdempotencyKey)
			if readErr == nil && found && value.BodyHash == bodyHash {
				job, found, readErr := s.readJob(ctx, value.ExportID)
				if readErr == nil && found {
					return publicJob(job), nil
				}
			}
		}
		return Job{}, exportError(http.StatusConflict, problem.CodeBusy, "Создание выгрузки изменилось параллельно, повторите запрос", "", nil)
	}
	s.setActiveJob(record.ID, true)
	s.publish(session.UserID, sse.Message{"type": "entity.created", "kind": "exportJob", "entityId": record.ID, "payload": publicJob(record)})
	return publicJob(record), nil
}

func (s *Service) Get(ctx context.Context, session ngp.Session, id string) (Job, error) {
	record, found, err := s.readJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if !found {
		return Job{}, exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
	}
	if record.State == "done" && record.ExpiresAt != nil && !s.Now().Before(*record.ExpiresAt) {
		err = s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
			return s.expireJob(ctx, record)
		})
		if err != nil {
			return Job{}, err
		}
		record, found, err = s.readJob(ctx, id)
		if err != nil {
			return Job{}, err
		}
		if !found {
			return Job{}, exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
		}
	}
	return publicJob(record), nil
}

func (s *Service) List(ctx context.Context, session ngp.Session, options ListOptions) (Page, error) {
	records, err := s.listJobs(ctx)
	if err != nil {
		return Page{}, err
	}
	states := map[string]bool{}
	for _, state := range options.States {
		states[state] = true
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].ID > records[j].ID
		}
		return records[i].CreatedAt.After(records[j].CreatedAt)
	})
	if options.Cursor != "" {
		mark, err := decodeExportCursor(options.Cursor)
		if err != nil {
			return Page{}, err
		}
		start := sort.Search(len(records), func(i int) bool {
			return records[i].CreatedAt.Before(mark.at) || records[i].CreatedAt.Equal(mark.at) && records[i].ID < mark.id
		})
		records = records[start:]
	}
	limit := options.Limit
	if limit == 0 {
		limit = 200
	}
	if limit < 1 || limit > 1000 {
		return Page{}, exportError(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "limit должен быть от 1 до 1000", "limit", nil)
	}
	page := Page{Items: []Job{}}
	for _, record := range records {
		if !owns(session, record) || len(states) > 0 && !states[record.State] {
			continue
		}
		if len(page.Items) == limit {
			page.NextCursor = encodeExportCursor(record.CreatedAt, record.ID)
			break
		}
		page.Items = append(page.Items, publicJob(record))
	}
	return page, nil
}

type exportCursor struct {
	at time.Time
	id string
}

func encodeExportCursor(at time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixNano(), 10) + "|" + id))
}

func decodeExportCursor(raw string) (exportCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return exportCursor{}, exportError(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой", "cursor", nil)
	}
	before, after, ok := strings.Cut(string(decoded), "|")
	nanos, parseErr := strconv.ParseInt(before, 10, 64)
	if !ok || parseErr != nil || after == "" {
		return exportCursor{}, exportError(http.StatusUnprocessableEntity, "INVALID_CURSOR", "Курсор просрочен или чужой", "cursor", nil)
	}
	return exportCursor{at: time.Unix(0, nanos), id: after}, nil
}

func (s *Service) Cancel(ctx context.Context, session ngp.Session, id string) (Job, error) {
	for attempt := 0; attempt < 3; attempt++ {
		record, found, err := s.readJob(ctx, id)
		if err != nil {
			return Job{}, err
		}
		if !found {
			return Job{}, exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
		}
		if !owns(session, record) {
			return Job{}, exportError(http.StatusForbidden, problem.CodePermissionDenied, "Отменяет автор", "", nil)
		}
		if !activeJob(record) {
			return Job{}, exportError(http.StatusConflict, "NOT_RUNNABLE", "Выгрузка уже закончилась", "", nil)
		}
		now := s.Now()
		record.State = "cancelled"
		record.ZIP = nil
		record.FinishedAt = &now
		record.ExpiresAt = nil
		record.Files = []fileRecord{}
		record.Lease = nil
		for i := range record.Parts {
			if record.Parts[i].State == "wait" || record.Parts[i].State == "run" || record.Parts[i].State == "ok" {
				record.Parts[i].State = "cancel"
				record.Parts[i].Percent = 100
			}
		}
		record.Progress = Progress{Percent: 100, Done: len(record.Parts), Total: len(record.Parts)}
		_, conflict, err := s.writeJob(ctx, record)
		if err != nil {
			return Job{}, err
		}
		if conflict {
			continue
		}
		s.setActiveJob(record.ID, false)
		for _, sessionID := range uniqueSessions(record) {
			if _, err := s.ngp.ExportStop(ctx, sessionID); err != nil && status.Code(err) != codes.NotFound {
				s.logWarn("остановка сессии выгрузки не удалась", err)
			}
			if err := s.ngp.ExportDestroy(ctx, sessionID); err != nil && status.Code(err) != codes.NotFound {
				s.logWarn("удаление сессии выгрузки не удалось", err)
			}
		}
		s.publishRecord(record)
		return publicJob(record), nil
	}
	return Job{}, exportError(http.StatusConflict, problem.CodeBusy, "Состояние выгрузки изменилось, перечитайте", "", nil)
}

func (s *Service) Retry(ctx context.Context, session ngp.Session, id string, retry RetryRequest, override PolicyOverride) (Job, error) {
	record, found, err := s.readJob(ctx, id)
	if err != nil {
		return Job{}, err
	}
	if !found {
		return Job{}, exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
	}
	if !owns(session, record) {
		return Job{}, exportError(http.StatusForbidden, problem.CodePermissionDenied, "Повторяет автор", "", nil)
	}
	failed := map[string]bool{}
	for _, part := range record.Parts {
		if part.State == "fail" || part.State == "cancel" {
			failed[part.UID] = true
		}
	}
	if record.PasswordProtected && retry.Password == "" {
		return Job{}, exportError(http.StatusUnprocessableEntity, "PASSWORD_REQUIRED", "Повтор с паролем требует пароль заново", "/password", nil)
	}
	if len(failed) == 0 || activeJob(record) {
		return Job{}, exportError(http.StatusConflict, "NOT_RUNNABLE", "Неудачных частей нет", "", nil)
	}
	req := record.Request
	req.Password = retry.Password
	req.Supervisor = retry.Supervisor
	req.IdempotencyKey = ""
	req.Cameras = nil
	cameras := make([]Camera, 0, len(failed))
	for i, requested := range record.Request.Cameras {
		if failed[requested.UID] {
			req.Cameras = append(req.Cameras, requested)
			cameras = append(cameras, record.Cameras[i])
		}
	}
	return s.create(ctx, session, cameras, req, override, record.ID)
}

func (s *Service) Delete(ctx context.Context, session ngp.Session, id string) error {
	record, found, err := s.readJob(ctx, id)
	if err != nil {
		return err
	}
	if !found {
		return exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
	}
	if !owns(session, record) {
		return exportError(http.StatusForbidden, problem.CodePermissionDenied, "Чужую выгрузку удаляет администратор выгрузки камеры", "", nil)
	}
	for _, sessionID := range uniqueSessions(record) {
		if activeJob(record) {
			if _, err := s.ngp.ExportStop(ctx, sessionID); err != nil && status.Code(err) != codes.NotFound {
				return err
			}
		}
		if err := s.ngp.ExportDestroy(ctx, sessionID); err != nil && status.Code(err) != codes.NotFound {
			return err
		}
	}
	if _, err := s.kv.KVRemove(ctx, []string{jobKey(id)}); err != nil {
		return err
	}
	s.setActiveJob(id, false)
	s.publish(session.UserID, sse.Message{"type": "entity.deleted", "kind": "exportJob", "entityId": id, "payload": map[string]any{}})
	return nil
}

func uniqueSessions(record jobRecord) []string {
	seen := map[string]bool{}
	var result []string
	for _, part := range record.Parts {
		if part.Session != "" && !seen[part.Session] {
			seen[part.Session] = true
			result = append(result, part.Session)
		}
	}
	return result
}

func (s *Service) withAuthor(ctx context.Context, login string, fn func(context.Context, ngp.Session) error) error {
	if s.Do == nil {
		return errors.New("exports: сеанс автора не настроен")
	}
	return s.Do(ctx, login, fn)
}

func (s *Service) publish(user string, message sse.Message) {
	if s.Publisher != nil {
		s.Publisher.PublishUser(user, message)
	}
}

func (s *Service) publishRecord(record jobRecord) {
	s.eventsMu.Lock()
	defer s.eventsMu.Unlock()
	fingerprint := progressFingerprint(record)
	if (record.State == "running" || record.Progress.Done > 0) && s.seenProgress[record.ID] != fingerprint {
		s.seenProgress[record.ID] = fingerprint
		s.publish(record.ByID, sse.Message{"type": "export.progress", "kind": "exportJob", "entityId": record.ID, "payload": publicJob(record)})
	}
	if finishedJob(record) && !s.seenFinished[record.ID] {
		s.seenFinished[record.ID] = true
		s.publish(record.ByID, sse.Message{"type": "export.finished", "kind": "exportJob", "entityId": record.ID, "payload": publicJob(record)})
	}
}

func progressFingerprint(record jobRecord) string {
	return fmt.Sprintf("%s/%d/%d/%d", record.State, record.Progress.Percent, record.Progress.Done, len(record.Files))
}

func (s *Service) reconcileJobs(jobs []jobRecord) {
	current := map[string]bool{}
	owned := map[string]bool{}
	for _, job := range jobs {
		current[job.ID] = activeJob(job)
		owned[job.ID] = activeJob(job) && job.Lease != nil && job.Lease.Instance == s.Instance && s.Now().Before(job.Lease.Until)
	}
	s.jobsMu.Lock()
	s.ownedJobs = owned
	s.eventsMu.Lock()
	if !s.primed {
		// Законченное до первого прохода этого экземпляра уже объявлено: повторно событие не шлём.
		s.primed = true
		for _, job := range jobs {
			if finishedJob(job) {
				s.seenFinished[job.ID] = true
				s.seenProgress[job.ID] = progressFingerprint(job)
			}
		}
	}
	for id := range s.seenProgress {
		if _, ok := current[id]; !ok {
			delete(s.seenProgress, id)
		}
	}
	for id := range s.seenFinished {
		if _, ok := current[id]; !ok {
			delete(s.seenFinished, id)
		}
	}
	for id := range s.lastProgressWrite {
		if _, ok := current[id]; !ok {
			delete(s.lastProgressWrite, id)
		}
	}
	s.jobsMu.Unlock()
	s.eventsMu.Unlock()
}

func (s *Service) logJobError(id string, err error) {
	if s.Log != nil && err != nil {
		s.Log.Warn("опрос задания выгрузки не удался", "export", id, "error", err)
	}
}

func (s *Service) logWarn(message string, err error) {
	if s.Log != nil && err != nil {
		s.Log.Warn(message, "error", err)
	}
}

func notFoundExport() *problem.Problem {
	return exportError(http.StatusNotFound, problem.CodeNotFound, "Выгрузка не найдена", "", nil)
}
