package access

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
)

// Security — чтение и запись модели безопасности NGP, необходимые снимку и applyAccess.
type Security interface {
	Roles(ctx context.Context) ([]ngp.Role, error)
	Users(ctx context.Context, page ngp.UserPage) (ngp.UsersPage, error)
	Policies(ctx context.Context) (ngp.Policies, error)
	GlobalPermissions(ctx context.Context, roleIDs []string) (map[string]ngp.GlobalPermissions, error)
	GroupsPermissions(ctx context.Context, roleID string) (map[string]ngp.GroupPermissions, error)
	MacrosPermissions(ctx context.Context, roleID string) ([]ngp.MacroPermission, error)
	ObjectPermissions(ctx context.Context, node, roleID string, ids ngp.ObjectIDs) (ngp.ObjectsPermissions, []string, error)
	UserGlobalPermissions(ctx context.Context) (map[string]ngp.GlobalPermissions, error)
	EnumerateNodes(ctx context.Context) ([]ngp.NodeInfo, error)
	ChangeSecurityConfig(ctx context.Context, change ngp.SecurityChange) error
	SetPasswords(ctx context.Context, users []ngp.PasswordAssignment) error
	SetGlobalPermissions(ctx context.Context, permissions map[string]ngp.GlobalPermissions) error
	SetGroupsPermissions(ctx context.Context, permissions map[string]map[string]ngp.GroupPermissions) ([]string, error)
	SetMacrosPermissions(ctx context.Context, roleID string, permissions map[string]ngp.MacrosAccess) error
	SetObjectPermissions(ctx context.Context, node string, permissions map[string]ngp.ObjectsPermissions) ([]string, error)
}

// KV — записи модели прав в SharedKV.
type KV interface {
	KVGet(ctx context.Context, items []ngp.KVRecord, stripped bool) ([]ngp.KVRecord, error)
	KVCommit(ctx context.Context, set []ngp.KVRecord) (ngp.KVCommitResult, error)
}

// Do вызывает fn с токеном учётной записи бакенда. Сеанс запроса остаётся в исходном ctx
// для ListUserGlobalPermissions.
type Do func(ctx context.Context, fn func(context.Context) error) error

// Service собирает модель прав контракта. Состояние хранится только в NGP и SharedKV.
type Service struct {
	security Security
	kv       KV
	do       Do
	versions *VersionStore
	Log      *slog.Logger
	Now      func() time.Time
	// Lease — срок захвата applyAccess (ADR-030, по умолчанию 30 с).
	Lease time.Duration
	// Instance — первая часть owner захвата; вторая — id запроса.
	Instance string
	// Publisher — поток entity.changed; *sse.Hub подходит.
	Publisher   ApplyPublisher
	lastVersion atomic.Value
}

// New создает службу модели прав.
func New(security Security, kv KV, do Do) *Service {
	now := time.Now
	if do == nil {
		do = func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	}
	s := &Service{security: security, kv: kv, do: do, Log: slog.Default(), Now: now, Lease: 30 * time.Second, Instance: "access"}
	s.versions = NewVersionStore(kv, func() time.Time { return s.Now() })
	return s
}

// VersionStore возвращает протокол версии для повторного использования записью X15.
func (s *Service) VersionStore() *VersionStore { return s.versions }

// Snapshot — снимок getAccess: версия, роли без objectAccess и пустой перечень каталогов.
type Snapshot struct {
	Version  string `json:"version"`
	Roles    []Role `json:"roles"`
	Catalogs []any  `json:"catalogs"`
}

// Snapshot читает модель системной учёткой и поднимает версию при внешней правке.
func (s *Service) Snapshot(ctx context.Context, _ ngp.Session, idx *index.Index) (Snapshot, error) {
	var prior VersionRecord
	var found bool
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		prior, found, err = s.versions.Read(system)
		return err
	}); err != nil {
		return Snapshot{}, fmt.Errorf("чтение версии прав: %w", err)
	}
	var model *securityModel
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		model, err = s.readModel(system, idx)
		return err
	}); err != nil {
		return Snapshot{}, fmt.Errorf("чтение модели прав: %w", err)
	}
	var record VersionRecord
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		record, err = s.versions.Observe(system, prior, found, model.hashes())
		return err
	}); err != nil {
		return Snapshot{}, fmt.Errorf("наблюдение версии прав: %w", err)
	}
	var spread storedSpread
	if err := s.do(ctx, func(system context.Context) error {
		var err error
		spread, err = s.readSpread(system)
		return err
	}); err != nil {
		return Snapshot{}, fmt.Errorf("чтение расхождения прав: %w", err)
	}
	return snapshotFromModel(record, model, spread), nil
}
