package schedules

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/sse"
)

type Do func(context.Context, func(context.Context) error) error

type Publisher interface {
	PublishAll(sse.Message)
}

type Service struct {
	kv    KV
	watch Do

	Now           func() time.Time
	Location      func(context.Context) (*time.Location, error)
	WatchInterval time.Duration
	Publisher     Publisher
	Log           *slog.Logger

	RuleExists        func(ctx context.Context, ruleID string) (bool, error)
	OnScheduleDeleted func(ctx context.Context, scheduleID, neverScheduleID string) error
	OnModesRemoved    func(ctx context.Context, removedModeIDs []string) error
	WaitApplied       func(ctx context.Context, writtenAt time.Time) error
	// ScheduleUsed проверяет ссылки вне режимов, например условия других правил.
	ScheduleUsed func(ctx context.Context, scheduleID string) (bool, error)

	modeMu   sync.Mutex
	lastMode schedule.ModeState
}

func New(kv KV, watch Do) *Service {
	return &Service{kv: kv, watch: watch, Now: time.Now, WatchInterval: time.Second, Log: slog.Default()}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) localNow(ctx context.Context) (time.Time, error) {
	if s.Location == nil {
		return s.now(), nil
	}
	loc, err := s.Location(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return s.now().In(loc), nil
}

func (s *Service) wait(ctx context.Context, writtenAt time.Time) {
	if s.WaitApplied == nil {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.WaitApplied(waitCtx, writtenAt); err != nil {
		s.Log.Warn("исполнитель расписаний ещё не применил запись", "error", err)
	}
}

func (s *Service) Snapshot(ctx context.Context) (schedule.Inputs, error) {
	snap, err := s.readSnapshot(ctx)
	return snap.inputs, err
}

func notFound(message string) *problem.Problem {
	return problem.New(http.StatusNotFound, problem.CodeNotFound, message)
}

func missingMatch() *problem.Problem {
	return problem.New(http.StatusPreconditionRequired, problem.CodePreconditionRequired, "Нужен заголовок If-Match")
}

func mismatch(current any) *problem.Problem {
	p := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Запись изменилась с момента чтения")
	p.Current = current
	return p
}

func busy() *problem.Problem {
	return problem.New(http.StatusConflict, problem.CodeBusy, "Данные расписаний меняются другим запросом")
}
