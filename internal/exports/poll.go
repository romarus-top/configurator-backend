package exports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"configurator-backend/internal/ngp"
	"configurator-backend/internal/sse"
)

// Poll делает один проход по записям. Основной вызов — раз в секунду у владельца и раз в две секунды у наблюдателей.
func (s *Service) Poll(ctx context.Context) error {
	var jobs []jobRecord
	err := s.withAuthor(ctx, "", func(ctx context.Context, _ ngp.Session) error {
		var err error
		jobs, err = s.listJobs(ctx)
		return err
	})
	if err != nil {
		return err
	}
	s.reconcileJobs(jobs)
	for _, record := range jobs {
		s.publishRecord(record)
		if record.State == "done" && record.ExpiresAt != nil && !s.Now().Before(*record.ExpiresAt) {
			if err := s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
				return s.expireJob(ctx, record)
			}); err != nil {
				s.logJobError(record.ID, err)
			}
			continue
		}
		if record.State == "done" {
			if !record.TouchedAt.IsZero() && s.Now().Sub(record.TouchedAt) < 10*time.Minute {
				continue
			}
			if err := s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
				return s.touchJob(ctx, record)
			}); err != nil {
				s.logJobError(record.ID, err)
			}
			continue
		}
		if !activeJob(record) {
			continue
		}
		if record.Lease != nil && record.Lease.Instance == s.Instance && s.Now().Before(record.Lease.Until) {
			if err := s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
				return s.processOwned(ctx, record)
			}); err != nil {
				s.logJobError(record.ID, err)
			}
			continue
		}
		if record.Lease != nil && !s.Now().After(record.Lease.Until) {
			continue
		}
		gen := int64(1)
		if record.Lease != nil {
			gen = record.Lease.Gen + 1
		}
		record.Lease = &leaseRecord{Instance: s.Instance, Gen: gen, Until: s.Now().Add(s.Lease)}
		if err := s.withAuthor(ctx, record.By, func(ctx context.Context, _ ngp.Session) error {
			revision, conflict, err := s.writeJob(ctx, record)
			if err != nil {
				return err
			}
			if conflict {
				return nil
			}
			record.Revision = revision
			return s.processOwned(ctx, record)
		}); err != nil {
			s.logJobError(record.ID, err)
		}
	}
	return nil
}

var errExportLeaseLost = errors.New("exports: аренда потеряна")

func (s *Service) processOwned(ctx context.Context, record jobRecord) error {
	err := s.processOwnedCall(ctx, record)
	if errors.Is(err, errExportLeaseLost) {
		return nil
	}
	return err
}

func (s *Service) processOwnedCall(ctx context.Context, record jobRecord) error {
	if record.Lease == nil || record.Lease.Instance != s.Instance {
		return nil
	}
	if s.Now().Sub(record.Lease.Until) > -s.Lease/3 {
		record.Lease.Until = s.Now().Add(s.Lease)
		revision, conflict, err := s.writeJob(ctx, record)
		if err != nil {
			return fmt.Errorf("exports: продление аренды: %w", err)
		}
		if conflict {
			return errExportLeaseLost
		}
		record.Revision = revision
	}
	if err := s.startParts(ctx, &record); err != nil {
		return fmt.Errorf("exports: запуск частей: %w", err)
	}
	if err := s.pollParts(ctx, &record); err != nil {
		return fmt.Errorf("exports: чтение частей: %w", err)
	}
	if allPartsFinished(record) {
		if err := s.finishJob(ctx, &record); err != nil {
			return fmt.Errorf("exports: завершение: %w", err)
		}
	}
	return nil
}

func (s *Service) startParts(ctx context.Context, record *jobRecord) error {
	if record.State == "queued" {
		record.State = "running"
	}
	if record.Request.SingleFile && len(record.Parts) > 1 {
		need := false
		for _, part := range record.Parts {
			need = need || part.State == "wait" && part.Session == ""
		}
		if need {
			opts := s.startOptions(*record, -1)
			callCtx, cancel := s.ngpCallContext(ctx)
			session, err := s.ngp.ExportStart(callCtx, opts)
			cancel()
			if err != nil {
				for i := range record.Parts {
					if record.Parts[i].State == "wait" {
						record.Parts[i].State = "fail"
						record.Parts[i].Code = exportFailureCode(err)
					}
				}
			} else {
				for i := range record.Parts {
					if record.Parts[i].State == "wait" {
						record.Parts[i].State = "run"
						record.Parts[i].Session = session
					}
				}
			}
			if err := s.saveOwned(ctx, record); err != nil {
				if session != "" {
					callCtx, cancel := s.ngpCallContext(ctx)
					_ = s.ngp.ExportDestroy(callCtx, session)
					cancel()
				}
				return err
			}
			return nil
		}
	}
	for i := range record.Parts {
		if record.Parts[i].State != "wait" || record.Parts[i].Session != "" {
			continue
		}
		callCtx, cancel := s.ngpCallContext(ctx)
		session, err := s.ngp.ExportStart(callCtx, s.startOptions(*record, i))
		cancel()
		if err != nil {
			record.Parts[i].State = "fail"
			record.Parts[i].Code = exportFailureCode(err)
		} else {
			record.Parts[i].State = "run"
			record.Parts[i].Session = session
		}
		if err := s.saveOwned(ctx, record); err != nil {
			if session != "" {
				callCtx, cancel := s.ngpCallContext(ctx)
				_ = s.ngp.ExportDestroy(callCtx, session)
				cancel()
			}
			return err
		}
	}
	return nil
}

func (s *Service) startOptions(record jobRecord, part int) ngp.ExportStartOptions {
	opts := ngp.ExportStartOptions{Live: record.Request.Source == "live", Format: strings.ToUpper(record.Request.Format)}
	if opts.Format == "JPG" {
		opts.Format = "JPEG"
	}
	addPart := func(i int) {
		if i >= 0 && i < len(record.Cameras) {
			opts.Sources = append(opts.Sources, record.Cameras[i].Sources...)
		}
	}
	if part >= 0 {
		addPart(part)
	} else {
		for i := range record.Parts {
			addPart(i)
		}
	}
	if record.Request.Mode == "video" {
		for _, period := range record.Request.Periods {
			opts.Intervals = append(opts.Intervals, ngp.ExportInterval{From: period.From, To: period.To})
		}
	} else if !opts.Live && part >= 0 && record.Parts[part].At != nil {
		at := *record.Parts[part].At
		opts.Intervals = []ngp.ExportInterval{{From: at, To: at.Add(time.Millisecond)}}
	}
	return opts
}

func exportFailureCode(err error) string {
	switch status.Code(err) {
	case codes.ResourceExhausted:
		return "limit"
	case codes.NotFound:
		return "expired"
	default:
		return "unreachable"
	}
}

func (s *Service) saveOwned(ctx context.Context, record *jobRecord) error {
	revision, conflict, err := s.writeJob(ctx, *record)
	if err != nil {
		return fmt.Errorf("exports: запись задания: %w", err)
	}
	if conflict {
		return errExportLeaseLost
	}
	record.Revision = revision
	s.markProgressWrite(record.ID)
	s.publishRecord(*record)
	return nil
}

func (s *Service) pollParts(ctx context.Context, record *jobRecord) error {
	states := map[string]ngp.ExportState{}
	for _, session := range uniqueSessions(*record) {
		callCtx, cancel := s.ngpCallContext(ctx)
		state, err := s.ngp.ExportState(callCtx, session)
		cancel()
		if err != nil {
			if status.Code(err) == codes.NotFound {
				states[session] = ngp.ExportState{State: "S_REMOVED"}
				continue
			}
			s.logWarn("состояние сессии выгрузки не прочитано", err)
			continue
		}
		states[session] = state
	}
	changed := false
	for i := range record.Parts {
		part := &record.Parts[i]
		if part.State != "run" || part.Session == "" {
			continue
		}
		state, ok := states[part.Session]
		if !ok {
			continue
		}
		switch state.State {
		case "S_RUNNING":
			percent := exportPercent(*part, state.LastFrameTimestamp)
			if percent-part.Percent >= 5 && s.progressWriteDue(record.ID) {
				part.Percent = percent
				changed = true
			}
		case "S_COMPLETED":
			changed = true
			if len(state.Files) == 0 {
				part.State = "fail"
				part.Code = "no_recording"
				continue
			}
			part.State = "ok"
			part.Percent = 100
			part.Partial = part.Partial || !state.Succeeded
			part.Files = nil
			for _, file := range state.Files {
				part.Files = append(part.Files, rawFileRecord{Path: file.Path, Size: file.Size, MIME: file.MIMEType})
			}
		case "S_REMOVED":
			part.State = "fail"
			part.Code = "unreachable"
			changed = true
		}
	}
	if changed {
		record.Progress = progressOf(*record)
		return s.saveOwned(ctx, record)
	}
	return nil
}

func exportPercent(part partRecord, last time.Time) int {
	if part.From == nil || part.To == nil || last.IsZero() || !last.After(*part.From) {
		return 0
	}
	if !last.Before(*part.To) {
		return 99
	}
	total := part.To.Sub(*part.From)
	if total <= 0 {
		return 0
	}
	return min(99, int(last.Sub(*part.From)*100/total))
}

func progressOf(record jobRecord) Progress {
	progress := Progress{Total: len(record.Parts)}
	for _, part := range record.Parts {
		progress.Percent += part.Percent
		if part.State == "ok" || part.State == "fail" || part.State == "cancel" {
			progress.Done++
		}
	}
	if progress.Total > 0 {
		progress.Percent /= progress.Total
	}
	return progress
}

func allPartsFinished(record jobRecord) bool {
	for _, part := range record.Parts {
		if part.State == "wait" || part.State == "run" {
			return false
		}
	}
	return len(record.Parts) > 0
}

func (s *Service) finishJob(ctx context.Context, record *jobRecord) error {
	now := s.Now()
	record.FinishedAt = &now
	record.Files = []fileRecord{}
	done := false
	for _, part := range record.Parts {
		done = done || part.State == "ok"
	}
	if done {
		record.State = "done"
		expires := now.Add(s.Keep)
		record.ExpiresAt = &expires
		record.Files = buildFiles(record)
	}
	done = false
	for _, part := range record.Parts {
		done = done || part.State == "ok"
	}
	if !done {
		record.State = "failed"
		record.ExpiresAt = nil
		record.Files = []fileRecord{}
		record.ZIP = nil
	}
	record.Progress = Progress{Percent: 100, Done: len(record.Parts), Total: len(record.Parts)}
	s.setActiveJob(record.ID, false)
	record.Lease = nil
	record.TouchedAt = now
	return s.saveOwned(ctx, record)
}

type exportFileGroup struct {
	part    int
	session string
	uid     string
	name    string
	raw     []rawFileRecord
}

func buildFiles(record *jobRecord) []fileRecord {
	var groups []exportFileGroup
	if record.Request.SingleFile && len(record.Parts) > 1 {
		for _, part := range record.Parts {
			if part.State == "ok" {
				name := ""
				if len(record.Names) > 0 {
					name = record.Names[0].Name
				}
				groups = append(groups, exportFileGroup{part: -1, session: part.Session, name: name, raw: part.Files})
				break
			}
		}
	} else {
		for i, part := range record.Parts {
			if part.State != "ok" {
				continue
			}
			name := ""
			if i < len(record.Names) {
				name = record.Names[i].Name
			}
			groups = append(groups, exportFileGroup{part: i, session: part.Session, uid: part.UID, name: name, raw: part.Files})
		}
	}
	var result []fileRecord
	for _, group := range groups {
		if record.ZIP != nil {
			indices := make([]int, 0, len(group.raw))
			files := make([]zipFile, 0, len(group.raw))
			usedNames := map[string]int{}
			short := false
			for _, raw := range group.raw {
				index := nextZIPEntry(record.ZIP)
				if index < 0 {
					short = true
					if group.part >= 0 {
						record.Parts[group.part].State = "fail"
						record.Parts[group.part].Code = "limit"
					} else {
						for i := range record.Parts {
							record.Parts[i].State = "fail"
							record.Parts[i].Code = "limit"
						}
					}
					break
				}
				name := uniqueZIPName(raw.Path, usedNames)
				record.ZIP.Entries[index].File = raw.Path
				record.ZIP.Entries[index].Session = group.session
				record.ZIP.Entries[index].Size = raw.Size
				record.ZIP.Entries[index].Name = name
				indices = append(indices, index)
				files = append(files, zipFile{name: name, size: raw.Size, key: record.ZIP.Entries[index]})
			}
			if short {
				// Неполный архив не отдаём: часть уже помечена fail/limit.
				continue
			}
			result = append(result, fileRecord{
				ID: exportFileID(record.ID, group.part, 0), UID: group.uid, Name: group.name,
				SizeBytes: zipSize(files), MediaType: "application/zip", ExpiresAt: *record.ExpiresAt,
				Part: group.part, ZIP: true, ZIPEntries: indices,
			})
			continue
		}
		usedNames := map[string]int{}
		for i, raw := range group.raw {
			name := uniqueZIPName(strings.TrimSuffix(group.name, path.Ext(group.name))+path.Ext(raw.Path), usedNames)
			result = append(result, fileRecord{
				ID: exportFileID(record.ID, group.part, i), UID: group.uid, Name: name,
				SizeBytes: int64(raw.Size), MediaType: raw.MIME, ExpiresAt: *record.ExpiresAt,
				Session: group.session, Path: raw.Path, Part: group.part,
			})
		}
	}
	return result
}

func nextZIPEntry(record *zipRecord) int {
	for i := range record.Entries {
		if record.Entries[i].File == "" {
			return i
		}
	}
	return -1
}

func uniqueZIPName(rawPath string, used map[string]int) string {
	base := path.Base(rawPath)
	used[base]++
	if used[base] == 1 {
		return base
	}
	ext := path.Ext(base)
	return strings.TrimSuffix(base, ext) + fmt.Sprintf("-%d", used[base]) + ext
}

func exportFileID(job string, part, index int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d/%d", job, part, index)))
	return "f" + hex.EncodeToString(sum[:8])
}

func (s *Service) expireJob(ctx context.Context, record jobRecord) error {
	for _, session := range uniqueSessions(record) {
		callCtx, cancel := s.ngpCallContext(ctx)
		err := s.ngp.ExportDestroy(callCtx, session)
		cancel()
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
	}
	record.State = "expired"
	s.setActiveJob(record.ID, false)
	record.ZIP = nil
	record.Files = []fileRecord{}
	record.Lease = nil
	revision, conflict, err := s.writeJob(ctx, record)
	if err != nil || conflict {
		return err
	}
	record.Revision = revision
	s.publish(record.ByID, sse.Message{"type": "entity.changed", "kind": "exportJob", "entityId": record.ID, "payload": publicJob(record)})
	return nil
}

func (s *Service) touchJob(ctx context.Context, record jobRecord) error {
	// Срок продлевается только сессиям с файлами: сессии неудачных частей NGP может убрать раньше.
	touched := map[string]bool{}
	for _, part := range record.Parts {
		session := part.Session
		if part.State != "ok" || session == "" || touched[session] {
			continue
		}
		touched[session] = true
		callCtx, cancel := s.ngpCallContext(ctx)
		_, err := s.ngp.ExportState(callCtx, session)
		cancel()
		if status.Code(err) == codes.NotFound {
			return s.expireJob(ctx, record)
		}
		if err != nil {
			return err
		}
	}
	record.TouchedAt = s.Now()
	_, _, err := s.writeJob(ctx, record)
	return err
}
