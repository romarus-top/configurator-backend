package access

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
)

// Политика доступа и снятие блокировки (план 3.2, раздел 3.6; X16). Версия — та же запись
// access/version, что у снимка (ADR-030): группа policy для политики, snapshot для пользователя.

// PolicyView — AccessPolicy контракта: политика и версия записи.
type PolicyView struct {
	Version string `json:"version"`
	Policy
}

// PasswordPolicyRef — reference.access.passwordPolicy по текущей политике NGP: длина и сложность
// (В-142: none — без требований, password — буква и цифра, userAndPassword — ещё и не логин).
type PasswordPolicyRef struct {
	MinLength int64 `json:"minLength"`
	Letter    bool  `json:"letter"`
	Digit     bool  `json:"digit"`
	NotLogin  bool  `json:"notLogin"`
}

// caller — права вызывающего по ListUserGlobalPermissions его сеанса.
func (s *Service) caller(ctx context.Context) (Caller, error) {
	permissions, err := s.security.UserGlobalPermissions(ctx)
	if err != nil {
		return Caller{}, err
	}
	var c Caller
	for roleID, p := range permissions {
		if roleID == BuiltinAdminRoleID {
			c.Admin = true
		}
		if p.UserRightsSetupAccess == ngp.UserRightsAll {
			c.Manager = true
		}
		for _, feature := range p.FeatureAccess {
			if feature == ngp.FeatureUsersRightsSetup {
				c.Manager = true
			}
		}
	}
	return c, nil
}

// policyVersion читает политику и версию системной учёткой. При записи версии меняется только группа
// policy; без записи версии хэши всех групп считаются по полной модели (idx), как у снимка.
func (s *Service) policyVersion(system context.Context, idx *index.Index) (ngp.Policies, VersionRecord, error) {
	prior, found, err := s.versions.Read(system)
	if err != nil {
		return ngp.Policies{}, VersionRecord{}, err
	}
	if !found {
		model, err := s.readModel(system, idx)
		if err != nil {
			return ngp.Policies{}, VersionRecord{}, err
		}
		record, err := s.versions.Observe(system, prior, false, model.hashes())
		return model.policies, record, err
	}
	policies, err := s.security.Policies(system)
	if err != nil {
		return ngp.Policies{}, VersionRecord{}, err
	}
	hashes := prior.Hashes
	hashes.Policy = hashGroup(policies)
	record, err := s.versions.Observe(system, prior, true, hashes)
	return policies, record, err
}

// Policy — getAccessPolicy.
func (s *Service) Policy(ctx context.Context, idx *index.Index) (PolicyView, error) {
	var view PolicyView
	err := s.do(ctx, func(system context.Context) error {
		policies, record, err := s.policyVersion(system, idx)
		if err != nil {
			return err
		}
		view = PolicyView{Version: record.Version(), Policy: PolicyFromNGP(policies)}
		return nil
	})
	return view, err
}

// PasswordPolicy — reference.access.passwordPolicy по текущей политике NGP.
func (s *Service) PasswordPolicy(ctx context.Context) (PasswordPolicyRef, error) {
	var ref PasswordPolicyRef
	err := s.do(ctx, func(system context.Context) error {
		policies, err := s.security.Policies(system)
		if err != nil {
			return err
		}
		p := PolicyFromNGP(policies)
		ref.MinLength = p.PwdMinLength
		switch p.PwdComplexity {
		case "password":
			ref.Letter, ref.Digit = true, true
		case "userAndPassword":
			ref.Letter, ref.Digit, ref.NotLogin = true, true, true
		}
		return nil
	})
	return ref, err
}

// PatchPolicy — patchAccessPolicy: 403 без права настройки пользователей, 422 по телу, 412 по версии,
// затем ChangeConfig с политикой целиком, запись истории и новая версия. Правка без изменений ничего
// не пишет и версию не меняет.
func (s *Service) PatchPolicy(ctx context.Context, session ngp.Session, ifMatch string, body []byte, idx *index.Index) (PolicyView, error) {
	c, err := s.caller(ctx)
	if err != nil {
		return PolicyView{}, err
	}
	if !c.Admin && !c.Manager {
		return PolicyView{}, problem.New(http.StatusForbidden, problem.CodePermissionDenied, "менять политику может администратор или управляющий")
	}
	var view PolicyView
	err = s.do(ctx, func(system context.Context) error {
		cur, record, err := s.policyVersion(system, idx)
		if err != nil {
			return err
		}
		next, changed, err := PatchPolicy(cur, body)
		if err != nil {
			return err
		}
		if record.Version() != ifMatch {
			return problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Политика изменилась: перечитайте её")
		}
		if record.Pending != nil && s.Now().Before(record.Pending.Deadline) {
			return problem.New(http.StatusConflict, problem.CodeBusy, "Идёт применение прав: повторите позже")
		}
		if !changed {
			view = PolicyView{Version: record.Version(), Policy: PolicyFromNGP(cur)}
			return nil
		}
		if err := s.security.ChangeSecurityConfig(system, ngp.SecurityChange{
			PasswordPolicy: next.Password, IPFilters: nonNilFilters(next.IPFilters), TrustedIPFilters: nonNilFilters(next.TrustedIPFilters),
		}); err != nil {
			return err
		}
		if err := s.writeHistory(system, historyEntry{Actor: session.Login, Text: "Изменена политика доступа"}); err != nil {
			return err
		}
		written, err := s.security.Policies(system)
		if err != nil {
			return err
		}
		hashes := record.Hashes
		hashes.Policy = hashGroup(written)
		bumped, err := s.versions.Observe(system, record, true, hashes)
		if err != nil {
			return err
		}
		view = PolicyView{Version: bumped.Version(), Policy: PolicyFromNGP(written)}
		return nil
	})
	return view, err
}

func nonNilFilters(filters []ngp.IPFilter) []ngp.IPFilter {
	if filters == nil {
		return []ngp.IPFilter{}
	}
	return filters
}

// UnlockResult — ответ unlockAccessUser: пользователь и версия снимка для ETag.
type UnlockResult struct {
	User    User
	Version string
}

// Unlock — unlockAccessUser: 404 для неизвестного пользователя, решение — Unlock, запись — пользователь
// целиком в ChangeConfig.modified_users, история и новая версия снимка. Без блокировки — 200 без записи.
func (s *Service) Unlock(ctx context.Context, session ngp.Session, userID string, idx *index.Index) (UnlockResult, error) {
	c, err := s.caller(ctx)
	if err != nil {
		return UnlockResult{}, err
	}
	var result UnlockResult
	err = s.do(ctx, func(system context.Context) error {
		prior, found, err := s.versions.Read(system)
		if err != nil {
			return err
		}
		model, err := s.readModel(system, idx)
		if err != nil {
			return err
		}
		record, err := s.versions.Observe(system, prior, found, model.hashes())
		if err != nil {
			return err
		}
		target, ok := model.user(userID)
		if !ok {
			return problem.New(http.StatusNotFound, problem.CodeNotFound, "Пользователь не найден")
		}
		next, changed, err := Unlock(UnlockRequest{User: target, TargetAdmin: model.hasRole(userID, BuiltinAdminRoleID), Caller: c, Now: s.Now()})
		if err != nil {
			return err
		}
		flags, err := s.passwordFlags(system, userID)
		if err != nil {
			return err
		}
		if !changed {
			result = UnlockResult{User: model.contractUser(target, flags, true, s.Now()), Version: record.Version()}
			return nil
		}
		if record.Pending != nil && s.Now().Before(record.Pending.Deadline) {
			return problem.New(http.StatusConflict, problem.CodeBusy, "Идёт применение прав: повторите позже")
		}
		if err := s.security.ChangeSecurityConfig(system, ngp.SecurityChange{ModifiedUsers: []ngp.User{next}}); err != nil {
			return err
		}
		if err := s.writeHistory(system, historyEntry{Actor: session.Login, Text: "Снята блокировка пользователя " + target.Login, UserID: userID}); err != nil {
			return err
		}
		after, err := s.readModel(system, idx)
		if err != nil {
			return err
		}
		bumped, err := s.versions.Observe(system, record, true, after.hashes())
		if err != nil {
			return err
		}
		written, ok := after.user(userID)
		if !ok {
			written = next
		}
		result = UnlockResult{User: after.contractUser(written, flags, true, s.Now()), Version: bumped.Version()}
		return nil
	})
	return result, err
}

func (m *securityModel) user(id string) (ngp.User, bool) {
	for _, u := range m.users {
		if u.ID == id {
			return u, true
		}
	}
	return ngp.User{}, false
}

func (m *securityModel) hasRole(userID, roleID string) bool {
	for _, a := range m.assignments {
		if a.UserID == userID && a.RoleID == roleID {
			return true
		}
	}
	return false
}

func (m *securityModel) contractUser(native ngp.User, flags PasswordFlags, showEmail bool, now time.Time) User {
	var roles []string
	for _, a := range m.assignments {
		if a.UserID == native.ID {
			roles = append(roles, m.roleID(a.RoleID))
		}
	}
	return contractUser(native, roles, flags, showEmail, now)
}

func (s *Service) passwordFlags(system context.Context, userID string) (PasswordFlags, error) {
	records, err := s.kv.KVGet(system, []ngp.KVRecord{{Key: PasswordsKey}}, false)
	if err != nil || len(records) == 0 || records[0].Revision == "" {
		return PasswordFlags{}, err
	}
	var passwords Passwords
	if err := json.Unmarshal(records[0].Value, &passwords); err != nil || passwords.V != recordVersion {
		return PasswordFlags{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись признаков паролей имеет незнакомый формат")
	}
	return passwords.Users[userID], nil
}

// historyEntry — строка AccessHistoryEntry; id и at заполняет writeHistory.
type historyEntry struct {
	ID     string `json:"id"`
	At     string `json:"at"`
	Actor  string `json:"actor"`
	Text   string `json:"text"`
	RoleID string `json:"roleId,omitempty"`
	UserID string `json:"userId,omitempty"`
}

// writeHistory кладёт запись под access/history/<at>-<id>; ключ новый, поэтому ревизия пустая.
func (s *Service) writeHistory(system context.Context, entry historyEntry) error {
	id, err := newUUID()
	if err != nil {
		return err
	}
	entry.ID, entry.At = id, s.Now().UTC().Format(time.RFC3339)
	if entry.Actor == "" {
		entry.Actor = "система"
	}
	value, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	result, err := s.kv.KVCommit(system, []ngp.KVRecord{{Key: HistoryKey(entry.At, entry.ID), Value: value}})
	if err != nil {
		return err
	}
	if result.Conflict {
		return fmt.Errorf("access: запись истории %s уже есть", entry.ID)
	}
	return nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("access: id записи истории: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
