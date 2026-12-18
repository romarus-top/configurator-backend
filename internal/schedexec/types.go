// Пакет schedexec исполняет расписания и режимы в NGP через временные зоны (ADR-032).
package schedexec

import (
	"context"
	"time"

	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/schedule"
)

const (
	// LeaderKey — ключ записи ведущего исполнителя в SharedKV (под configurator/).
	LeaderKey     = "sched/leader"
	recordVersion = 1

	DefaultLease       = 15 * time.Second
	DefaultRenew       = 5 * time.Second
	DefaultSkew        = 5 * time.Second
	DefaultCall        = 8 * time.Second
	DefaultReconcile   = 60 * time.Second
	DefaultPoll        = 2 * time.Second
	DefaultHold        = 120 * time.Second
	DefaultPulse       = 5 * time.Minute
	DefaultWait        = 5 * time.Second
	DefaultWaitPoll    = 50 * time.Millisecond
	DefaultHorizonDays = 7
	// DefaultMaxBatchOps — запас ниже предела 64 операций транзакции Consul /v1/txn (Н-182, П-1).
	DefaultMaxBatchOps = 50
)

// KV — доступ к SharedKV NGP.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
}

// TZ — доступ к TimeZoneManager NGP.
type TZ interface {
	ListTimeZones(ctx context.Context, stripped bool) ([]*tzpb.TimeZone, error)
	BatchGetZones(ctx context.Context, ids []string) (found []*tzpb.TimeZone, notFound []string, err error)
	ChangeTimeZones(ctx context.Context, req *tzpb.ChangeTimeZonesRequest) error
}

// Do выполняет вызов с токеном системной учётки бакенда (ADR-032, п. 18).
type Do func(context.Context, func(context.Context) error) error

// Clock — часы исполнителя; в тестах подменяются ручными.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

// Intent — намерение ведущего записать дельту зон (ADR-032, п. 9.6 и 11).
type Intent struct {
	Gen  uint64    `json:"gen"`
	At   time.Time `json:"at"`
	Hash string    `json:"hash"`
}

// LeaderRecord — запись configurator/sched/leader в SharedKV (ADR-032, п. 8).
type LeaderRecord struct {
	V         int       `json:"v"`
	Owner     string    `json:"owner"`
	Gen       uint64    `json:"gen"`
	Deadline  time.Time `json:"deadline"`
	Intent    *Intent   `json:"intent,omitempty"`
	AppliedAt time.Time `json:"appliedAt,omitempty"`
	// Horizon — текущий горизонт расчёта T (полночь N суток вперёд), чтобы не сдвигать окно на каждой сверке.
	Horizon  time.Time `json:"horizon,omitempty"`
	PulseSeq uint64    `json:"pulseSeq,omitempty"`
	PulseAt  time.Time `json:"pulseAt,omitempty"`
	// Modes — входы режимов последней применённой сверки (вместе с AppliedAt): по ним
	// RuleStatus показывает «выключено режимом» только после записи зон (../consolem/api/BACKEND.md:567).
	Modes    *schedule.AppliedModes `json:"modes,omitempty"`
	Revision string                 `json:"-"`
}

// Options — сроки и параметры исполнителя (ADR-032). Нулевые поля получают значения по умолчанию.
type Options struct {
	Lease       time.Duration // L = 15 с
	Renew       time.Duration // период продления аренды = 5 с
	Skew        time.Duration // S = 5 с (запас часов для перехвата и срока вызова)
	Call        time.Duration // C = 8 с (срок одного вызова ChangeTimeZones)
	Reconcile   time.Duration // R = 60 с (период полной сверки)
	Poll        time.Duration // опрос изменений SharedKV = 2 с
	Hold        time.Duration // Q = 120 с (удержание при чужом неразобранном intent)
	Pulse       time.Duration // P = 5 мин (импульс переименования служебной зоны)
	Wait        time.Duration // W = 5 с (максимальное ожидание appliedAt в пути запроса)
	WaitPoll    time.Duration // период опроса appliedAt в WaitApplied
	WaitSkew    time.Duration // сдвиг часов для WaitApplied; по умолчанию 0 (при W == S сдвиг S всегда истекал бы)
	HorizonDays int           // N = 7 суток (горизонт T)
	MaxBatchOps int           // предел операций на один ChangeTimeZones (П-1, Н-182)
}

func (o Options) withDefaults() Options {
	if o.Lease <= 0 {
		o.Lease = DefaultLease
	}
	if o.Renew <= 0 {
		o.Renew = DefaultRenew
	}
	if o.Skew <= 0 {
		o.Skew = DefaultSkew
	}
	if window := o.Lease - o.Skew; window > 0 && o.Renew > window {
		o.Renew = window
	}
	if o.Call <= 0 {
		o.Call = DefaultCall
	}
	if o.Reconcile <= 0 {
		o.Reconcile = DefaultReconcile
	}
	if o.Poll <= 0 {
		o.Poll = DefaultPoll
	}
	if o.Hold <= 0 {
		o.Hold = DefaultHold
	}
	if o.Pulse <= 0 {
		o.Pulse = DefaultPulse
	}
	if o.Wait <= 0 {
		o.Wait = DefaultWait
	}
	if o.WaitPoll <= 0 {
		o.WaitPoll = DefaultWaitPoll
	}
	if o.HorizonDays <= 0 {
		o.HorizonDays = DefaultHorizonDays
	}
	if o.MaxBatchOps <= 0 {
		o.MaxBatchOps = DefaultMaxBatchOps
	}
	return o
}
