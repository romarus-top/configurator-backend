package exports

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

type exportProblem = problem.Problem

func exportError(status int, code, message, field string, params map[string]any) *exportProblem {
	return &exportProblem{Status: status, Code: code, Message: message, Field: field, Params: params}
}

type cameraAnalysis struct {
	sources []ngp.ExportSource
	partial bool
}

func (s *Service) rights(ctx context.Context, override PolicyOverride) (Grant, error) {
	rights, err := s.ngp.ExportRights(ctx)
	if err != nil {
		return Grant{}, err
	}
	grant := Grant{Allowed: rights.Allowed, PasswordRequired: rights.PasswordRequired,
		PrivacyForced: rights.PrivacyForced, Watermark: rights.Watermark, DepthHours: rights.DepthHours}
	if override.Allowed != nil {
		grant.Allowed = *override.Allowed
	}
	if override.PasswordRequired != nil {
		grant.PasswordRequired = *override.PasswordRequired
	}
	if override.PrivacyForced != nil {
		grant.PrivacyForced = *override.PrivacyForced
	}
	if grant.PrivacyForced {
		grant.Refusal = "Маскирование обязательно политикой, но эта система его не поддерживает"
	}
	if override.Refusal != nil {
		grant.Refusal = *override.Refusal
	}
	return grant, nil
}

func (s *Service) cameraRights(ctx context.Context, cameras []Camera) ([]Camera, error) {
	result := append([]Camera(nil), cameras...)
	points := make([]string, 0, len(result))
	indexes := make([]int, 0, len(result))
	for i, camera := range result {
		if camera.Kind == "camera" && camera.AccessPoint != "" {
			points = append(points, camera.AccessPoint)
			indexes = append(indexes, i)
		}
	}
	if len(points) == 0 {
		return result, nil
	}
	fresh, _, _, err := s.ngp.BatchGetCameras(ctx, points)
	if err != nil {
		return nil, err
	}
	byPoint := make(map[string]ngp.Camera, len(fresh))
	for _, camera := range fresh {
		byPoint[camera.AccessPoint] = camera
	}
	for _, i := range indexes {
		if camera, ok := byPoint[result[i].AccessPoint]; ok {
			result[i].Access = camera.Access
		}
	}
	return result, nil
}

func (s *Service) Grant(ctx context.Context, _ ngp.Session, cameras []Camera, override PolicyOverride) (Grant, error) {
	grant, err := s.rights(ctx, override)
	if err != nil {
		return Grant{}, err
	}
	cameras, err = s.cameraRights(ctx, cameras)
	if err != nil {
		return Grant{}, err
	}
	grant.Devices = make([]GrantDevice, len(cameras))
	for i, camera := range cameras {
		allowed := grant.Allowed && camera.Kind == "camera" && !override.Denied[camera.UID]
		archive := allowed && camera.Access >= ngp.CameraAccessOnlyArchive
		live := archive && camera.Online && camera.Access >= ngp.CameraAccessMonitoring
		grant.Devices[i] = GrantDevice{UID: camera.UID, Archive: archive, Live: live}
	}
	return grant, nil
}

func (s *Service) Check(ctx context.Context, _ ngp.Session, cameras []Camera, req CreateRequest, override PolicyOverride) (CheckResult, error) {
	result, _, err := s.check(ctx, cameras, req, override)
	return result, err
}

func (s *Service) check(ctx context.Context, cameras []Camera, req CreateRequest, override PolicyOverride) (CheckResult, []cameraAnalysis, error) {
	grant, err := s.rights(ctx, override)
	if err != nil {
		return CheckResult{}, nil, err
	}
	cameras, err = s.cameraRights(ctx, cameras)
	if err != nil {
		return CheckResult{}, nil, err
	}
	byUID := make(map[string]Camera, len(cameras))
	for _, camera := range cameras {
		byUID[camera.UID] = camera
	}
	result := CheckResult{Errors: []*exportProblem{}, Files: []CheckFile{}, NoRecording: []NoRecording{}}
	add := func(status int, code, message, field string, params map[string]any) {
		result.Errors = append(result.Errors, exportError(status, code, message, field, params))
	}
	if !grant.Allowed {
		add(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на выгрузку", "", nil)
	}
	if grant.Refusal != "" {
		var params map[string]any
		if grant.PrivacyForced {
			params = map[string]any{"reason": "privacy"}
		}
		add(http.StatusForbidden, problem.CodePermissionDenied, grant.Refusal, "", params)
	}
	format, formatFound := exportFormat(req.Format)
	if !formatFound {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Такого формата нет", "/format", nil)
	}
	source := req.Source
	if source == "" {
		source = "archive"
	}
	live := source == "live"
	if formatFound && (format.Kind != req.Mode || live && !containsString(format.Entries, "live") || !live && !containsString(format.Entries, "archive")) {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Формат не подходит к выгрузке", "/format", nil)
	}
	if req.Mode != "video" && req.Mode != "frame" {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Неизвестный режим выгрузки", "/mode", nil)
	}
	if live && req.Mode != "frame" {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Живым бывает только кадр", "/source", nil)
	}
	if len(req.Cameras) == 0 {
		add(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Укажите камеру", "/cameras", nil)
	}
	if len(req.Cameras) > s.Limits.MaxCameras {
		add(http.StatusUnprocessableEntity, "LIMIT_EXCEEDED", "Слишком много камер", "/cameras", map[string]any{"limit": "maxCameras", "max": s.Limits.MaxCameras})
	}
	if len(req.Cameras) > 1 && req.Mode == "frame" {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Кадр — одной камеры", "/cameras", nil)
	}
	orderedCameras := make([]Camera, len(req.Cameras))
	for i, requested := range req.Cameras {
		field := fmt.Sprintf("/cameras/%d", i)
		camera, found := byUID[requested.UID]
		orderedCameras[i] = camera
		if !found {
			add(http.StatusNotFound, problem.CodeNotFound, "Камеры нет", field, nil)
			continue
		}
		if camera.Kind != "camera" {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Выгрузка доступна только камере", field, map[string]any{"kind": camera.Kind, "profile": "vms.camera/1"})
			continue
		}
		otherCluster := camera.OtherCluster
		if override.OtherCluster != nil && override.OtherCluster[camera.UID] != "" {
			otherCluster = override.OtherCluster[camera.UID]
		}
		if otherCluster != "" {
			add(http.StatusConflict, "OTHER_CLUSTER", "Камера другого кластера: выгрузка через него", field, map[string]any{"url": otherCluster})
		}
		access := camera.Access
		if live {
			if access < ngp.CameraAccessMonitoring || override.Denied[camera.UID] {
				add(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на живой кадр камеры", field, nil)
			}
			if !camera.Online {
				add(http.StatusConflict, problem.CodeDeviceOffline, "Камера без связи", field, nil)
			}
		} else if access < ngp.CameraAccessOnlyArchive || override.Denied[camera.UID] {
			add(http.StatusForbidden, problem.CodePermissionDenied, "Нет права на эту камеру", field, nil)
		}
		if requested.Area != nil {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Область кадра система не обрезает", field+"/area", nil)
		}
	}
	analyses := make([]cameraAnalysis, len(req.Cameras))
	totalSec := 0.0
	if req.Mode == "video" {
		if len(req.Periods) == 0 {
			add(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Укажите отрезок", "/periods", nil)
		}
		if len(req.Periods) > s.Limits.MaxPeriods {
			add(http.StatusUnprocessableEntity, "LIMIT_EXCEEDED", "Слишком много отрезков", "/periods", map[string]any{"limit": "maxPeriods", "max": s.Limits.MaxPeriods})
		}
		if len(req.Periods) > 1 {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Несколько отрезков не объявлены", "/periods", nil)
		}
		periodHasRecording := make([]bool, len(req.Periods))
		for i, period := range req.Periods {
			if !period.To.After(period.From) {
				add(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Конец позже начала", fmt.Sprintf("/periods/%d/to", i), nil)
				continue
			}
			if period.From.After(s.Now()) {
				add(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Отрезок в будущем", fmt.Sprintf("/periods/%d/from", i), nil)
			}
			totalSec += period.To.Sub(period.From).Seconds()
		}
		if totalSec*float64(len(req.Cameras)) > float64(s.Limits.MaxTotalSec) {
			add(http.StatusUnprocessableEntity, "LIMIT_EXCEEDED", "Видео в задании слишком много", "/periods", map[string]any{"limit": "maxTotalSec", "max": s.Limits.MaxTotalSec})
		}
		for ci, requested := range req.Cameras {
			camera := orderedCameras[ci]
			if camera.Kind != "camera" {
				continue
			}
			sources, sourceErr := s.exportSources(ctx, camera, requested.ArchiveID, false, fmt.Sprintf("/cameras/%d/archiveId", ci))
			if sourceErr != nil {
				var p *problem.Problem
				if errors.As(sourceErr, &p) && p.Code == problem.CodeNotFound {
					add(p.Status, p.Code, p.Message, p.Field, p.Params)
					continue
				}
				return CheckResult{}, nil, sourceErr
			}
			analyses[ci].sources = sources
			for pi, period := range req.Periods {
				if !period.To.After(period.From) {
					continue
				}
				intervals, historyErr := s.recordedIntervals(ctx, sources, requested.ArchiveID, period.From, period.To)
				if historyErr != nil {
					return CheckResult{}, nil, historyErr
				}
				has := intervalsOverlap(intervals, period.From, period.To)
				if !has {
					result.NoRecording = append(result.NoRecording, NoRecording{Camera: ci, Period: pi})
				} else {
					periodHasRecording[pi] = true
					if !intervalsCover(intervals, period.From, period.To) {
						analyses[ci].partial = true
					}
				}
			}
		}
		for i, period := range req.Periods {
			if period.To.After(period.From) && len(req.Cameras) > 0 && !periodHasRecording[i] {
				add(http.StatusUnprocessableEntity, "NO_RECORDING", "В отрезке нет записи", fmt.Sprintf("/periods/%d", i), nil)
			}
		}
	}
	if req.Mode == "frame" && !live {
		if req.At == nil {
			add(http.StatusUnprocessableEntity, problem.CodeValidationFailed, "Укажите момент кадра", "/at", nil)
		} else if len(orderedCameras) == 1 && orderedCameras[0].Kind == "camera" {
			sources, sourceErr := s.exportSources(ctx, orderedCameras[0], req.Cameras[0].ArchiveID, false, "/cameras/0/archiveId")
			if sourceErr != nil {
				var p *problem.Problem
				if errors.As(sourceErr, &p) && p.Code == problem.CodeNotFound {
					add(p.Status, p.Code, p.Message, p.Field, p.Params)
				} else {
					return CheckResult{}, nil, sourceErr
				}
			}
			analyses[0].sources = sources
			from, to := req.At.Add(-10*time.Second), req.At.Add(time.Millisecond)
			intervals, historyErr := s.recordedIntervals(ctx, sources, req.Cameras[0].ArchiveID, from, to)
			if historyErr != nil {
				return CheckResult{}, nil, historyErr
			}
			if !intervalsOverlap(intervals, from, to) {
				result.NoRecording = append(result.NoRecording, NoRecording{Camera: 0, Period: 0})
				add(http.StatusUnprocessableEntity, "NO_RECORDING", "В этот момент записи нет", "/at", nil)
			}
		}
	}
	if req.SingleFile && len(req.Cameras) > 1 && (!formatFound || format.SingleFile != "tracks") {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "«В один файл» — только MKV", "/singleFile", nil)
	}
	if grant.PasswordRequired && req.Password == "" && grant.Refusal == "" {
		add(http.StatusUnprocessableEntity, "PASSWORD_REQUIRED", "Политика требует пароль", "/password", nil)
	}
	if req.Quality != nil {
		quality := req.Quality
		if quality.Codec != "" && formatFound && !containsString(format.Codecs, quality.Codec) {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Кодек не подходит к формату", "/quality/codec", nil)
		}
		if exportTranscode(req) {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Перекодирование система не делает", "/quality", nil)
		}
	}
	if req.Special != nil {
		if req.Special.Audio || req.Special.Player {
			add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Эти особые настройки не поддержаны", "/special", nil)
		}
		if req.Special.MaxFileMb > s.Limits.MaxFileMbMax {
			add(http.StatusUnprocessableEntity, "LIMIT_EXCEEDED", "Часть файла больше предела", "/special/maxFileMb", map[string]any{"limit": "maxFileMbMax", "max": s.Limits.MaxFileMbMax})
		}
	}
	if req.Highlight != nil {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Треков система не рисует", "/highlight", nil)
	}
	if req.Privacy != nil {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Маскирования нет", "/privacy", nil)
	}
	if req.Titles != nil {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Титры система не накладывает", "/titles", nil)
	}
	if req.Destination == "cloud" {
		add(http.StatusUnprocessableEntity, problem.CodeNotSupported, "Выгрузки в облако нет", "/destination", nil)
	}
	result.Transcode = exportTranscode(req)
	result.Files = s.fileNames(req, orderedCameras, format)
	sec := int64(math.Round(totalSec * float64(len(req.Cameras)) * 500000))
	estimateSec := 2
	result.Estimate.Bytes = 220000
	if req.Mode == "video" {
		estimateSec = max(3, int(math.Round(totalSec/120)))
		result.Estimate.Bytes = sec
	}
	result.Estimate.Sec = estimateSec
	result.Ok = len(result.Errors) == 0
	return result, analyses, nil
}

func exportFormat(id string) (ExportFormat, bool) {
	for _, format := range Reference().Formats {
		if format.ID == id {
			return format, true
		}
	}
	return ExportFormat{}, false
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func exportTranscode(req CreateRequest) bool {
	if req.Mode != "video" || req.Quality == nil {
		return false
	}
	quality := req.Quality
	return quality.Codec != "" && quality.Codec != "source" || quality.Resolution != "" && quality.Resolution != "source" ||
		quality.Compression != "" && quality.Compression != "default" || quality.FPSDivisor > 1 || quality.MaxFps > 0 || quality.Speed > 1
}

func (s *Service) exportSources(ctx context.Context, camera Camera, archiveID string, live bool, field string) ([]ngp.ExportSource, error) {
	source := ngp.ExportSource{AccessPoint: camera.AccessPoint}
	if live {
		return []ngp.ExportSource{source}, nil
	}
	contexts, err := s.ngp.ArchiveContexts(ctx, camera.AccessPoint)
	if err != nil {
		return nil, err
	}
	for _, archive := range contexts {
		if archiveID == "" && !archive.IsDefault || archiveID != "" && extid.FromNGP(archive.StorageUID) != archiveID {
			continue
		}
		if archiveID != "" && camera.ArchiveAccessPoint != "" {
			source.Storages = []string{camera.ArchiveAccessPoint}
		}
		return []ngp.ExportSource{source}, nil
	}
	if archiveID != "" {
		return nil, exportError(http.StatusNotFound, problem.CodeNotFound, "Архив не найден", field, nil)
	}
	return []ngp.ExportSource{source}, nil
}

func (s *Service) recordedIntervals(ctx context.Context, sources []ngp.ExportSource, archiveID string, from, to time.Time) ([]ngp.HistoryInterval, error) {
	var result []ngp.HistoryInterval
	for _, source := range sources {
		archives, err := s.ngp.ArchiveContexts(ctx, source.AccessPoint)
		if err != nil {
			return nil, err
		}
		for _, archive := range archives {
			if archiveID == "" && !archive.IsDefault || archiveID != "" && extid.FromNGP(archive.StorageUID) != archiveID {
				continue
			}
			for _, track := range archive.Sources {
				if track.AccessPoint == "" {
					continue
				}
				history, err := s.ngp.History(ctx, track.AccessPoint, from, to)
				if err != nil {
					return nil, err
				}
				result = append(result, history.Intervals...)
			}
		}
	}
	return result, nil
}

func intervalsOverlap(intervals []ngp.HistoryInterval, from, to time.Time) bool {
	for _, interval := range intervals {
		if interval.End.After(from) && interval.Begin.Before(to) {
			return true
		}
	}
	return false
}

func intervalsCover(intervals []ngp.HistoryInterval, from, to time.Time) bool {
	if !intervalsOverlap(intervals, from, to) {
		return false
	}
	sort.Slice(intervals, func(i, j int) bool { return intervals[i].Begin.Before(intervals[j].Begin) })
	cursor := from
	for _, interval := range intervals {
		if interval.End.Before(cursor) || interval.Begin.After(cursor) {
			continue
		}
		if interval.End.After(cursor) {
			cursor = interval.End
		}
		if !cursor.Before(to) {
			return true
		}
	}
	return false
}

var exportNameCleaner = regexp.MustCompile(`[\\/:*?"<>|\s]+`)

func cleanExportName(value string) string {
	return strings.Trim(exportNameCleaner.ReplaceAllString(value, "_"), "_")
}

func (s *Service) fileNames(req CreateRequest, cameras []Camera, format ExportFormat) []CheckFile {
	ext := req.Format
	if req.Password != "" && format.Password == "zip" {
		ext = "zip"
	}
	at := s.Now()
	if req.Mode == "frame" && req.Source != "live" && req.At != nil {
		at = *req.At
	}
	if req.Mode == "video" && len(req.Periods) > 0 {
		at = req.Periods[0].From
		for _, period := range req.Periods[1:] {
			if period.From.Before(at) {
				at = period.From
			}
		}
	}
	stamp := at.In(s.Location).Format("20060102-150405")
	if req.SingleFile && len(req.Cameras) > 1 {
		name := req.Name
		if name == "" {
			name = fmt.Sprintf("%d_камер", len(req.Cameras))
		}
		return []CheckFile{{Name: fmt.Sprintf("%s[%s].%s", cleanExportName(name), stamp, ext)}}
	}
	files := make([]CheckFile, len(req.Cameras))
	for i, requested := range req.Cameras {
		camera := cameras[i]
		name := req.Name
		if name == "" {
			server := camera.ServerName
			if server == "" {
				server = "VMS"
			}
			cameraName := camera.Name
			if cameraName == "" {
				cameraName = requested.UID
			}
			name = server + "_" + cameraName
		} else if len(req.Cameras) > 1 {
			name += fmt.Sprintf("_%d", i+1)
		}
		files[i] = CheckFile{UID: requested.UID, Name: fmt.Sprintf("%s[%s].%s", cleanExportName(name), stamp, ext)}
	}
	return files
}
