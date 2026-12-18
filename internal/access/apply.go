package access

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"configurator-backend/internal/sse"
)

// ApplyPublisher — сообщение всем потокам экземпляра; *sse.Hub подходит.
type ApplyPublisher interface {
	PublishAll(sse.Message)
}

var errApplyConflict = errors.New("access: конфликт захвата версии")

type storedPasswords struct {
	Passwords
	Revision string
}

type storedSpread struct {
	SpreadRecord
	Revision string
}

type preparedApply struct {
	record    VersionRecord
	model     *securityModel
	before    *applyDraft
	next      *applyDraft
	plan      applyPlan
	passwords storedPasswords
	spread    storedSpread
	history   []ngp.KVRecord
	caller    Caller
}

// Apply выполняет ADR-030: проверки до захвата, CAS pending, повторная сверка, последовательные
// записи NGP и один итоговый Commit SharedKV. Пароль живёт только в next.passwords до SetPasswords.
func (s *Service) Apply(ctx context.Context, session ngp.Session, req ApplyRequest, idx *index.Index) (ApplyResult, error) {
	if req.Version == "" {
		return ApplyResult{}, invalidField("version", "версия обязательна")
	}
	if req.History == nil || req.CellHistory == nil {
		return ApplyResult{}, invalidField("changes", "history и cellHistory обязательны")
	}
	caller, err := s.caller(ctx)
	if err != nil {
		return ApplyResult{}, err
	}
	var result ApplyResult
	busyUntil := time.Now().Add(3 * time.Second)
	err = s.do(ctx, func(system context.Context) error {
		for {
			prepared, err := s.prepareApply(system, session, req, idx, caller, busyUntil)
			if err != nil {
				return err
			}
			if req.DryRun {
				result = ApplyResult{Applied: false, Access: nil, Version: prepared.record.Version()}
				return nil
			}
			if len(req.Changes) == 0 && len(req.RetryClusters) == 0 && len(req.RetryObjects) != 0 {
				// Только retryObjects: пары незнакомые, повтор ничего не меняет — без захвата и новой версии (К-67).
				snapshot := snapshotFromModel(prepared.record, prepared.model, prepared.spread)
				result = ApplyResult{Applied: true, Access: &snapshot, Version: prepared.record.Version()}
				return nil
			}
			acquired, err := s.acquireApply(system, prepared)
			if errors.Is(err, errApplyConflict) {
				if time.Now().After(busyUntil) {
					return problem.New(http.StatusConflict, problem.CodeBusy, "Идёт другое применение прав")
				}
				continue
			}
			if err != nil {
				return err
			}
			prepared.record = acquired
			result, err = s.runAcquiredApply(system, session, req, prepared)
			return err
		}
	})
	return result, err
}

func (s *Service) prepareApply(ctx context.Context, session ngp.Session, req ApplyRequest, idx *index.Index, caller Caller, busyUntil time.Time) (preparedApply, error) {
	record, found, err := s.waitApplyVersion(ctx, busyUntil)
	if err != nil {
		return preparedApply{}, err
	}
	model, err := s.readModel(ctx, idx)
	if err != nil {
		return preparedApply{}, err
	}
	record, err = s.versions.Observe(ctx, record, found, model.hashes())
	if err != nil {
		return preparedApply{}, err
	}
	passwords, err := s.readPasswords(ctx)
	if err != nil {
		return preparedApply{}, err
	}
	spread, err := s.readSpread(ctx)
	if err != nil {
		return preparedApply{}, err
	}
	if req.Version != record.Version() {
		return preparedApply{}, versionApplyProblem(record, model, spread)
	}
	before := draftFromModel(model, passwords.Passwords)
	next := draftFromModel(model, passwords.Passwords)
	if err := applyChanges(before, next, req, caller, session); err != nil {
		return preparedApply{}, err
	}
	ref, err := s.accessReference(ctx)
	if err != nil {
		return preparedApply{}, err
	}
	if err := validateDraft(before, next, model, ref, passwords.Passwords, caller, session, req.DryRun); err != nil {
		return preparedApply{}, err
	}
	plan, err := buildApplyPlan(model, before, next)
	if err != nil {
		return preparedApply{}, err
	}
	mergeApplyRetries(&plan, spread, req.RetryClusters)
	history, err := s.prepareApplyHistory(req, session.Login)
	if err != nil {
		return preparedApply{}, err
	}
	return preparedApply{record: record, model: model, before: before, next: next, plan: plan, passwords: passwords, spread: spread, history: history, caller: caller}, nil
}

func (s *Service) waitApplyVersion(ctx context.Context, busyUntil time.Time) (VersionRecord, bool, error) {
	for {
		record, found, err := s.versions.Read(ctx)
		if err != nil {
			return VersionRecord{}, false, err
		}
		if !found || record.Pending == nil || !s.Now().Before(record.Pending.Deadline) {
			return record, found, nil
		}
		if time.Now().After(busyUntil) {
			return VersionRecord{}, false, problem.New(http.StatusConflict, problem.CodeBusy, "Идёт другое применение прав")
		}
		select {
		case <-ctx.Done():
			return VersionRecord{}, false, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (s *Service) acquireApply(ctx context.Context, prepared preparedApply) (VersionRecord, error) {
	requestID, err := newUUID()
	if err != nil {
		return VersionRecord{}, err
	}
	next := prepared.record
	lease := s.Lease
	if lease <= 0 {
		lease = 30 * time.Second
	}
	next.Pending = &Pending{Owner: s.Instance + "/" + requestID, Expected: next.N, Deadline: s.Now().Add(lease)}
	value, err := json.Marshal(next)
	if err != nil {
		return VersionRecord{}, err
	}
	commit, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: VersionKey, Revision: next.Revision, Value: value}})
	if err != nil {
		return VersionRecord{}, err
	}
	if commit.Conflict {
		return VersionRecord{}, errApplyConflict
	}
	for _, updated := range commit.Updated {
		if updated.Key == VersionKey {
			next.Revision = updated.Revision
		}
	}
	return next, nil
}

func (s *Service) runAcquiredApply(ctx context.Context, session ngp.Session, req ApplyRequest, prepared preparedApply) (ApplyResult, error) {
	fresh, err := s.readModel(ctx, prepared.model.idx)
	if err != nil {
		return ApplyResult{}, err
	}
	if fresh.hashes() != prepared.record.Hashes {
		return ApplyResult{}, s.releaseApplyMismatch(ctx, prepared.record, fresh)
	}
	execution := s.executeApplyPlan(ctx, prepared)
	after, err := s.readModel(ctx, prepared.model.idx)
	if err != nil {
		return ApplyResult{}, err
	}
	spread := mergeExecutionSpread(prepared, execution)
	result, err := s.finishApply(ctx, session, req, prepared, after, spread, execution)
	if err != nil {
		return ApplyResult{}, err
	}
	if execution.err != nil && !execution.unknown {
		return ApplyResult{}, execution.err
	}
	return result, nil
}

func (s *Service) releaseApplyMismatch(ctx context.Context, acquired VersionRecord, fresh *securityModel) error {
	released := acquired
	released.Pending = nil
	value, err := json.Marshal(released)
	if err != nil {
		return err
	}
	commit, err := s.kv.KVCommit(ctx, []ngp.KVRecord{{Key: VersionKey, Revision: released.Revision, Value: value}})
	if err != nil {
		return err
	}
	if commit.Conflict {
		return problem.New(http.StatusConflict, problem.CodeBusy, "Захват версии прав потерян")
	}
	for _, updated := range commit.Updated {
		if updated.Key == VersionKey {
			released.Revision = updated.Revision
		}
	}
	observed, err := s.versions.Observe(ctx, released, true, fresh.hashes())
	if err != nil {
		return err
	}
	spread, err := s.readSpread(ctx)
	if err != nil {
		return err
	}
	return versionApplyProblem(observed, fresh, spread)
}

func versionApplyProblem(record VersionRecord, model *securityModel, spread storedSpread) *problem.Problem {
	snapshot := snapshotFromModel(record, model, spread)
	p := problem.New(http.StatusPreconditionFailed, problem.CodeVersionMismatch, "Права изменились: перечитайте снимок")
	p.Current = snapshot
	return p
}

func snapshotFromModel(record VersionRecord, model *securityModel, spread storedSpread) Snapshot {
	roles := make([]Role, 0, len(model.roles))
	for _, native := range model.roles {
		role := model.contractRole(native, model.objects[native.ID])
		contractID := model.roleID(native.ID)
		for _, failure := range spread.Failures {
			if failure.RoleID == contractID {
				role.Spread = append(role.Spread, RoleSpread{Cluster: failure.Cluster, State: "pending", At: spread.At})
			}
		}
		roles = append(roles, role)
	}
	return Snapshot{Version: record.Version(), Roles: roles, Catalogs: []any{}}
}

func (s *Service) readPasswords(ctx context.Context) (storedPasswords, error) {
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: PasswordsKey}}, false)
	if err != nil {
		return storedPasswords{}, err
	}
	out := storedPasswords{Passwords: NewPasswords(map[string]PasswordFlags{})}
	if len(records) == 0 || records[0].Revision == "" {
		return out, nil
	}
	if err := json.Unmarshal(records[0].Value, &out.Passwords); err != nil || out.V != recordVersion {
		return storedPasswords{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись признаков паролей имеет незнакомый формат")
	}
	if out.Users == nil {
		out.Users = map[string]PasswordFlags{}
	}
	out.Revision = records[0].Revision
	return out, nil
}

func (s *Service) readSpread(ctx context.Context) (storedSpread, error) {
	records, err := s.kv.KVGet(ctx, []ngp.KVRecord{{Key: SpreadKey}}, false)
	if err != nil {
		return storedSpread{}, err
	}
	out := storedSpread{SpreadRecord: SpreadRecord{V: recordVersion, Failures: []NotApplied{}, Retries: []SpreadRetry{}}}
	if len(records) == 0 || records[0].Revision == "" {
		return out, nil
	}
	if err := json.Unmarshal(records[0].Value, &out.SpreadRecord); err != nil || out.V != recordVersion {
		return storedSpread{}, problem.New(http.StatusBadGateway, problem.CodeUpstreamUnavailable, "Запись расхождения прав имеет незнакомый формат")
	}
	out.Revision = records[0].Revision
	return out, nil
}

func (s *Service) prepareApplyHistory(req ApplyRequest, actor string) ([]ngp.KVRecord, error) {
	at := s.Now().UTC().Format(time.RFC3339)
	out := []ngp.KVRecord{}
	for _, raw := range req.History {
		record, err := historyRawRecord(raw, HistoryPrefix, at, actor, map[string]bool{"text": true, "roleId": true, "roleIds": true, "userId": true, "groupId": true})
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	for _, raw := range req.CellHistory {
		record, err := historyRawRecord(raw, CellHistoryPrefix, at, actor, map[string]bool{"roleId": true, "key": true, "field": true, "from": true, "to": true})
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}

func historyRawRecord(raw json.RawMessage, prefix, at, actor string, allowed map[string]bool) (ngp.KVRecord, error) {
	var source map[string]any
	if err := json.Unmarshal(raw, &source); err != nil {
		return ngp.KVRecord{}, invalidField("history", "запись истории не разобрана")
	}
	if prefix == HistoryPrefix {
		if text, _ := source["text"].(string); text == "" {
			return ngp.KVRecord{}, invalidField("history", "текст истории обязателен")
		}
	}
	id, err := newUUID()
	if err != nil {
		return ngp.KVRecord{}, err
	}
	value := map[string]any{"id": id, "at": at, "actor": actor}
	for key, item := range source {
		if allowed[key] {
			value[key] = item
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ngp.KVRecord{}, err
	}
	return ngp.KVRecord{Key: prefix + at + "-" + id, Value: encoded}, nil
}

func publishApplyVersion(publisher ApplyPublisher, version string) {
	if publisher != nil {
		publisher.PublishAll(sse.Message{"type": "entity.changed", "kind": "access", "version": version})
	}
}
