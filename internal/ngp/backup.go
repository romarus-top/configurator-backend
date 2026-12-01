package ngp

import (
	"context"
	"errors"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	archivepb "configurator-backend/gen/ngp/axxonsoft/bl/archive"
)

// ErrUnknownOutcome — вызов записи мог быть применён, но ответ NGP не получен.
var ErrUnknownOutcome = errors.New("ngp: исход записи неизвестен")

type unknownOutcomeError struct{ err error }

func (e unknownOutcomeError) Error() string   { return e.err.Error() }
func (e unknownOutcomeError) Unwrap() []error { return []error{ErrUnknownOutcome, e.err} }

func unknownBackupOutcome(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
		return unknownOutcomeError{err}
	}
	return err
}

// BackupInterval — заказанный интервал дозаписи.
type BackupInterval struct {
	Begin time.Time
	End   time.Time
}

// BackupTask — идентификаторы задачи MakeBackup.
type BackupTask struct {
	TaskID   string
	WorkerID string
}

// BackupProgress — состояние и остаток задач одного BackupSource.
type BackupProgress struct {
	InProgress bool
	Remaining  time.Duration
	WorkerID   string
}

// MakeBackup ставит задачу существующему BackupSource. DEADLINE_EXCEEDED помечается как неизвестный исход:
// стенд применяет такую задачу (docs/dev-notes/стенд-2.1-пробы.md:87-89).
func (c *Conn) MakeBackup(ctx context.Context, source string, intervals []BackupInterval) (BackupTask, error) {
	if err := ctx.Err(); err != nil {
		return BackupTask{}, notSentError{err}
	}
	req := &archivepb.MakeBackupRequest{AccessPoint: source}
	for _, interval := range intervals {
		req.Intervals = append(req.Intervals, &archivepb.BackupTimeInterval{
			BeginTime: uint64(ngpMilliseconds(interval.Begin)), EndTime: uint64(ngpMilliseconds(interval.End)),
		})
	}
	resp, err := archivepb.NewBackupSourceServiceClient(c.cc).MakeBackup(ctx, req)
	if err != nil {
		return BackupTask{}, unknownBackupOutcome(err)
	}
	return BackupTask{TaskID: resp.GetTaskId(), WorkerID: resp.GetWorkerId()}, nil
}

// BackupProgress читает IsBackupInProgress и GetRestProgress.
func (c *Conn) BackupProgress(ctx context.Context, source string) (BackupProgress, error) {
	client := archivepb.NewBackupSourceServiceClient(c.cc)
	progress, err := client.IsBackupInProgress(ctx, &archivepb.IsBackupInProgressRequest{AccessPoint: source})
	if err != nil {
		return BackupProgress{}, err
	}
	rest, err := client.GetRestProgress(ctx, &archivepb.GetRestProgressRequest{AccessPoint: source})
	if err != nil {
		return BackupProgress{}, err
	}
	return BackupProgress{
		InProgress: progress.GetInProgress(), Remaining: time.Duration(rest.GetRemainingDuration()) * time.Millisecond,
		WorkerID: rest.GetWorkerId(),
	}, nil
}

// CancelBackup отменяет задачу; неизвестный task_id у NGP является успешным no-op.
func (c *Conn) CancelBackup(ctx context.Context, source, taskID string) error {
	if err := ctx.Err(); err != nil {
		return notSentError{err}
	}
	_, err := archivepb.NewBackupSourceServiceClient(c.cc).CancelBackup(ctx, &archivepb.CancelBackupRequest{AccessPoint: source, TaskId: taskID})
	return err
}
