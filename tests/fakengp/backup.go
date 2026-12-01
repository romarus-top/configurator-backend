package fakengp

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// UNVERIFIED: задачи подделки завершаются через 100 мс вместо измеренных на стенде секунд,
// чтобы сценарии не ждали реальное копирование.
const fakeBackupDuration = 100 * time.Millisecond

type backupTask struct {
	id        string
	workerID  string
	source    string
	intervals []archiveHistoryInterval
	created   time.Time
	done      bool
}

func (s *Server) backupSourceKnownLocked(accessPoint string) bool {
	for _, replication := range s.store.Replications {
		if replication.BackupSource == accessPoint {
			return true
		}
	}
	return false
}

func backupIntervals(input []*archivepb.BackupTimeInterval) []archiveHistoryInterval {
	result := make([]archiveHistoryInterval, 0, len(input))
	for _, interval := range input {
		begin, end := int64(interval.GetBeginTime()), int64(interval.GetEndTime())
		if begin > end {
			begin, end = end, begin
		}
		result = append(result, archiveHistoryInterval{begin: begin, end: end})
	}
	return result
}

// refreshBackupsLocked завершает задачи и переносит их интервалы в историю источника реплики.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:91-93; NGP: ../ngp.axxon/mmss/MMServer/StorageBackupSource.cpp:637-705.
func (s *Server) refreshBackupsLocked() {
	now := time.Now()
	for _, task := range s.backups {
		if task.done || now.Before(task.created.Add(fakeBackupDuration)) {
			continue
		}
		task.done = true
		if s.historyIntervals == nil {
			s.historyIntervals = map[string][]archiveHistoryInterval{}
		}
		s.historyIntervals[task.source] = append(s.historyIntervals[task.source], task.intervals...)
	}
}

func (s *Server) makeBackupLocked(accessPoint string, intervals []*archivepb.BackupTimeInterval) *archivepb.MakeBackupResponse {
	id := newPrivacyMaskUUID()
	task := &backupTask{
		id: id, workerID: "worker-1", source: accessPoint, intervals: backupIntervals(intervals), created: time.Now(),
	}
	if s.backups == nil {
		s.backups = map[string]*backupTask{}
	}
	s.backups[id] = task
	return &archivepb.MakeBackupResponse{TaskId: id, WorkerId: task.workerID}
}

// MakeBackup ставит задачу только существующему BackupSource и не проверяет состав интервалов.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:86-89; NGP: ../ngp.axxon/BL/NativeBL/BackupSourceService.cpp:201-256.
func (s *Server) MakeBackup(_ context.Context, req *archivepb.MakeBackupRequest) (*archivepb.MakeBackupResponse, error) {
	s.mu.Lock()
	if !s.backupSourceKnownLocked(req.GetAccessPoint()) {
		s.mu.Unlock()
		return nil, status.Error(codes.Internal, "Can't resolve BackupSource")
	}
	s.refreshBackupsLocked()
	resp := s.makeBackupLocked(req.GetAccessPoint(), req.GetIntervals())
	s.control.mu.Lock()
	lost := s.control.backupLostReply
	s.control.backupLostReply = false
	s.control.mu.Unlock()
	s.mu.Unlock()
	if lost {
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:88 — задача применяется, несмотря на DEADLINE_EXCEEDED клиента.
		return nil, status.Error(codes.DeadlineExceeded, "backup reply lost")
	}
	return resp, nil
}

// CancelBackup идемпотентен для неизвестного task_id.
// Стенд: docs/dev-notes/стенд-2.1-пробы.md:89.
func (s *Server) CancelBackup(_ context.Context, req *archivepb.CancelBackupRequest) (*archivepb.CancelBackupResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.backupSourceKnownLocked(req.GetAccessPoint()) {
		return nil, status.Error(codes.Internal, "Can't resolve BackupSource")
	}
	if task := s.backups[req.GetTaskId()]; task != nil && task.source == req.GetAccessPoint() {
		task.done = true
		task.intervals = nil
	}
	return &archivepb.CancelBackupResponse{}, nil
}

// IsBackupInProgress сообщает наличие незавершённой задачи источника.
// NGP: ../ngp.axxon/BL/NativeBL/BackupSourceService.cpp:290-343.
func (s *Server) IsBackupInProgress(_ context.Context, req *archivepb.IsBackupInProgressRequest) (*archivepb.IsBackupInProgressResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.backupSourceKnownLocked(req.GetAccessPoint()) {
		return nil, status.Error(codes.Internal, "Can't resolve BackupSource")
	}
	s.refreshBackupsLocked()
	for _, task := range s.backups {
		if task.source == req.GetAccessPoint() && !task.done {
			return &archivepb.IsBackupInProgressResponse{InProgress: true}, nil
		}
	}
	return &archivepb.IsBackupInProgressResponse{}, nil
}

// GetRestProgress возвращает суммарный остаток и работника последней активной задачи.
// NGP: ../ngp.axxon/BL/NativeBL/BackupSourceService.cpp:346-389.
func (s *Server) GetRestProgress(_ context.Context, req *archivepb.GetRestProgressRequest) (*archivepb.GetRestProgressResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.backupSourceKnownLocked(req.GetAccessPoint()) {
		return nil, status.Error(codes.Internal, "Can't resolve BackupSource")
	}
	s.refreshBackupsLocked()
	resp := &archivepb.GetRestProgressResponse{}
	for id, task := range s.backups {
		if task.source != req.GetAccessPoint() || task.done {
			continue
		}
		for _, interval := range task.intervals {
			resp.RemainingDuration += uint64(max(int64(0), interval.end-interval.begin))
		}
		resp.WorkerId = task.workerID
		if resp.WorkerId == "" {
			resp.WorkerId = fmt.Sprintf("worker-%s", id)
		}
	}
	return resp, nil
}

// BundleBackup запускает независимые задачи и завершается их общим DONE.
// NGP: ../ngp.axxon/BL/NativeBL/BackupSourceService.cpp:112-198.
// UNVERIFIED: период отчётов сокращён до 10 мс; стендовые 2 с в тестах не воспроизводятся.
func (s *Server) BundleBackup(req *archivepb.BundleBackupRequest, stream archivepb.BackupSourceService_BundleBackupServer) error {
	if len(req.GetAccessPoints()) == 0 {
		// Стенд: docs/dev-notes/стенд-2.1-пробы.md:90 — пустой набор завершается без отказа.
		return stream.Send(&archivepb.BundleBackupResponse{Status: archivepb.BundleBackupResponse_DONE})
	}
	for _, accessPoint := range req.GetAccessPoints() {
		s.mu.Lock()
		if !s.backupSourceKnownLocked(accessPoint) {
			s.mu.Unlock()
			return status.Error(codes.Internal, "Can't resolve BackupSource")
		}
		s.makeBackupLocked(accessPoint, req.GetIntervals())
		s.mu.Unlock()
	}
	if err := stream.Send(&archivepb.BundleBackupResponse{Status: archivepb.BundleBackupResponse_BUSY}); err != nil {
		return err
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		s.refreshBackupsLocked()
		active := false
		for _, task := range s.backups {
			active = active || !task.done
		}
		s.mu.Unlock()
		if !active {
			return stream.Send(&archivepb.BundleBackupResponse{Status: archivepb.BundleBackupResponse_DONE})
		}
		select {
		case <-stream.Context().Done():
			return stream.Context().Err()
		case <-ticker.C:
		}
	}
}
