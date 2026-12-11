package rules

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/rulecomp"
	"configurator-backend/internal/schedule"
	"configurator-backend/internal/sse"
)

// Macros — вызовы LogicService, необходимые протоколу ADR-031.
type Macros interface {
	ListMacros(context.Context) ([]ngp.Macro, error)
	BatchGetMacros(context.Context, []string) ([]ngp.Macro, []string, error)
	ChangeMacros(context.Context, []ngp.Macro, []ngp.Macro, []string) error
}

// KV — записи правил и идемпотентности в SharedKV.
type KV interface {
	KVGet(context.Context, []ngp.KVRecord, bool) ([]ngp.KVRecord, error)
	KVCommit(context.Context, []ngp.KVRecord) (ngp.KVCommitResult, error)
	KVCommitBatch(context.Context, []ngp.KVRecord, []string) (ngp.KVCommitResult, error)
}

// Do выполняет вызов с системным токеном бакенда.
type Do func(context.Context, func(context.Context) error) error

// Authorizer проверяет права автора на всё содержимое правила (NGPAuthor, author.go).
type Authorizer interface {
	CheckAuthor(context.Context, ngp.Session, rulecomp.Content, *index.Index) error
}

type allowAuthor struct{}

func (allowAuthor) CheckAuthor(context.Context, ngp.Session, rulecomp.Content, *index.Index) error {
	return nil
}

// Publisher — поток entity.*; *sse.Hub подходит.
type Publisher interface {
	PublishAll(sse.Message)
}

// Service не хранит правила в памяти: снимок всегда собирается из SharedKV и NGP.
type Service struct {
	macros     Macros
	kv         KV
	do         Do
	Log        *slog.Logger
	Now        func() time.Time
	Lease      time.Duration
	BusyWait   time.Duration
	Instance   string
	Authorizer Authorizer
	Publisher  Publisher
	// Launcher — LaunchMacro для runRule; New берёт его из macros, если тот умеет.
	Launcher Launcher
	// ActiveMode возвращает действующий режим объекта (nil — обычная работа) для Rule.status off.
	ActiveMode func(context.Context, time.Time) (*schedule.ObjectMode, error)
	// OnRuleDeleted вызывается после удаления правила для каскада в расписаниях и режимах (B1).
	OnRuleDeleted func(context.Context, string) error
	// WaitApplied ждёт до W = 5 с, пока исполнитель расписаний применит зоны (ADR-032, п. 14).
	WaitApplied func(ctx context.Context, writtenAt time.Time) error

	events *eventLog
}

func New(macros Macros, kv KV, do Do) *Service {
	if do == nil {
		do = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	}
	launcher, _ := macros.(Launcher)
	return &Service{
		Launcher: launcher,
		macros:   macros, kv: kv, do: do, Log: slog.Default(), Now: time.Now,
		Lease: 30 * time.Second, BusyWait: 3 * time.Second, Instance: "rules",
		Authorizer: allowAuthor{}, events: newEventLog(),
	}
}

func (s *Service) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

func (s *Service) lease() time.Duration {
	if s.Lease <= 0 {
		return 30 * time.Second
	}
	return s.Lease
}

func (s *Service) busyWait() time.Duration {
	if s.BusyWait <= 0 {
		return 3 * time.Second
	}
	return s.BusyWait
}

func (s *Service) authorizer() Authorizer {
	if s.Authorizer == nil {
		return allowAuthor{}
	}
	return s.Authorizer
}

func (s *Service) waitApplied(ctx context.Context, writtenAt time.Time) {
	if s.WaitApplied == nil {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.WaitApplied(waitCtx, writtenAt); err != nil {
		s.Log.Warn("исполнитель расписаний ещё не применил зоны правила", "error", err)
	}
}

func notFound() *problem.Problem {
	return problem.New(http.StatusNotFound, problem.CodeNotFound, "Правило не найдено")
}

func versionMismatch(current Rule) *problem.Problem {
	p := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Правило изменилось с момента чтения")
	p.Current = current
	return p
}

func busy() *problem.Problem {
	return problem.New(http.StatusConflict, problem.CodeBusy, "Правило изменяется другим запросом")
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("rules: UUID: %w", err)
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

func newRuleID() (string, error) {
	id, err := newUUID()
	if err != nil {
		return "", err
	}
	// Набор consolem выделяет правилам диапазон 7…; форма остаётся UUID.
	return "7" + id[1:], nil
}

func newEpoch() (string, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("rules: эпоха: %w", err)
	}
	return hex.EncodeToString(raw[:]), nil
}

func stableHistoryID(ruleID string, number int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", ruleID, number)))
	raw := sum[:16]
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}
