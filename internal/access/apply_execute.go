package access

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type applyExecution struct {
	failures    []NotApplied
	newFailures []NotApplied
	retries     []SpreadRetry
	succeeded   []SpreadRetry
	passwordOK  []string
	err         error
	unknown     bool
}

func (s *Service) executeApplyPlan(ctx context.Context, prepared preparedApply) applyExecution {
	var out applyExecution
	call := func(fn func() error) bool {
		if err := fn(); err != nil {
			out.err, out.unknown = err, unknownApplyError(err)
			return false
		}
		return true
	}
	if !securityChangeEmpty(prepared.plan.first) && !call(func() error { return s.security.ChangeSecurityConfig(ctx, prepared.plan.first) }) {
		return out
	}
	if len(prepared.plan.passwords) > 0 {
		if !call(func() error { return s.security.SetPasswords(ctx, prepared.plan.passwords) }) {
			return out
		}
		for _, assignment := range prepared.plan.passwords {
			out.passwordOK = append(out.passwordOK, assignment.UserID)
		}
	}
	if len(prepared.plan.globalDown) > 0 && !call(func() error { return s.security.SetGlobalPermissions(ctx, prepared.plan.globalDown) }) {
		return out
	}
	if len(prepared.plan.groupsDown) > 0 {
		if !s.executeGroups(ctx, prepared.plan.groupsDown, &out) {
			return out
		}
	}
	for _, role := range sortedMapKeys(prepared.plan.macrosDown) {
		if !call(func() error { return s.security.SetMacrosPermissions(ctx, role, prepared.plan.macrosDown[role]) }) {
			return out
		}
	}
	for _, node := range sortedMapKeys(prepared.plan.objectsDown) {
		if !s.executeObjects(ctx, prepared, node, prepared.plan.objectsDown[node], prepared.plan.objectsUp[node], &out) {
			return out
		}
	}
	if len(prepared.plan.globalUp) > 0 && !call(func() error { return s.security.SetGlobalPermissions(ctx, prepared.plan.globalUp) }) {
		return out
	}
	if len(prepared.plan.groupsUp) > 0 {
		if !s.executeGroups(ctx, prepared.plan.groupsUp, &out) {
			return out
		}
	}
	for _, role := range sortedMapKeys(prepared.plan.macrosUp) {
		if !call(func() error { return s.security.SetMacrosPermissions(ctx, role, prepared.plan.macrosUp[role]) }) {
			return out
		}
	}
	for _, node := range sortedMapKeys(prepared.plan.objectsUp) {
		if !s.executeObjects(ctx, prepared, node, nil, prepared.plan.objectsUp[node], &out) {
			return out
		}
	}
	if !securityChangeEmpty(prepared.plan.assignments) && !call(func() error { return s.security.ChangeSecurityConfig(ctx, prepared.plan.assignments) }) {
		return out
	}
	return out
}

func (s *Service) executeGroups(ctx context.Context, groups map[string]map[string]ngp.GroupPermissions, out *applyExecution) bool {
	missing, err := s.security.SetGroupsPermissions(ctx, groups)
	if err != nil {
		out.err, out.unknown = err, unknownApplyError(err)
		return false
	}
	if len(missing) > 0 {
		out.err = problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "Папка исчезла во время записи прав")
		out.unknown = true
		return false
	}
	return true
}

func (s *Service) executeObjects(ctx context.Context, prepared preparedApply, node string, down, up map[string]ngp.ObjectsPermissions, out *applyExecution) bool {
	permissions := down
	if permissions == nil {
		permissions = up
	}
	failed, err := s.security.SetObjectPermissions(ctx, node, permissions)
	if err != nil {
		out.err, out.unknown = err, unknownApplyError(err)
		if out.unknown {
			for role := range permissions {
				s.addObjectFailure(prepared, out, node, role, down, up)
			}
		}
		return false
	}
	failedRoles := map[string]bool{}
	for _, id := range failed {
		for role, objects := range permissions {
			if objectPermissionHasID(objects, id) && !failedRoles[role] {
				failedRoles[role] = true
				s.addObjectFailure(prepared, out, node, role, down, up)
			}
		}
	}
	for role := range permissions {
		if failedRoles[role] {
			continue
		}
		out.succeeded = append(out.succeeded, SpreadRetry{RoleID: role, NativeRole: role, Node: node, ServerID: serverForNode(prepared.model.idx, node)})
	}
	return true
}

func (s *Service) addObjectFailure(prepared preparedApply, out *applyExecution, node, nativeRole string, down, up map[string]ngp.ObjectsPermissions) {
	roleID := prepared.model.roleID(nativeRole)
	failure := NotApplied{Cluster: applyCluster(prepared.model.idx), ServerID: serverForNode(prepared.model.idx, node), RoleID: roleID, Code: "SERVER_OFFLINE"}
	for _, existing := range out.failures {
		if existing == failure {
			return
		}
	}
	out.failures = append(out.failures, failure)
	out.newFailures = append(out.newFailures, failure)
	out.retries = append(out.retries, SpreadRetry{RoleID: roleID, NativeRole: nativeRole, Node: node, ServerID: failure.ServerID, Down: down[nativeRole], Up: up[nativeRole]})
}

func unknownApplyError(err error) bool {
	var p *problem.Problem
	if errors.As(err, &p) {
		return p.Status == http.StatusBadGateway || p.Status == http.StatusServiceUnavailable
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	switch status.Code(err) {
	case codes.Internal, codes.Unavailable, codes.DeadlineExceeded, codes.Canceled:
		return true
	}
	return false
}

func objectPermissionHasID(objects ngp.ObjectsPermissions, id string) bool {
	for _, values := range []map[string]ngp.CameraAccess{objects.CameraAccess} {
		if _, ok := values[id]; ok {
			return true
		}
	}
	if _, ok := objects.MicrophoneAccess[id]; ok {
		return true
	}
	if _, ok := objects.ArchiveAccess[id]; ok {
		return true
	}
	if _, ok := objects.AcfaAccess[id]; ok {
		return true
	}
	if _, ok := objects.VideowallAccess[id]; ok {
		return true
	}
	_, ok := objects.PluginAccess[id]
	return ok
}

func sortedMapKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func mergeApplyRetries(plan *applyPlan, spread storedSpread, clusters []string) {
	if !slices.Contains(clusters, spread.Cluster) {
		return
	}
	for _, retry := range spread.Retries {
		if len(retry.Down.CameraAccess)+len(retry.Down.MicrophoneAccess)+len(retry.Down.ArchiveAccess)+len(retry.Down.AcfaAccess)+len(retry.Down.VideowallAccess)+len(retry.Down.PluginAccess) > 0 {
			if plan.objectsDown[retry.Node] == nil {
				plan.objectsDown[retry.Node] = map[string]ngp.ObjectsPermissions{}
			}
			current := plan.objectsDown[retry.Node][retry.NativeRole]
			mergeObjectPermissions(&current, retry.Down)
			plan.objectsDown[retry.Node][retry.NativeRole] = current
		}
		if len(retry.Up.CameraAccess)+len(retry.Up.MicrophoneAccess)+len(retry.Up.ArchiveAccess)+len(retry.Up.AcfaAccess)+len(retry.Up.VideowallAccess)+len(retry.Up.PluginAccess) > 0 {
			if plan.objectsUp[retry.Node] == nil {
				plan.objectsUp[retry.Node] = map[string]ngp.ObjectsPermissions{}
			}
			current := plan.objectsUp[retry.Node][retry.NativeRole]
			mergeObjectPermissions(&current, retry.Up)
			plan.objectsUp[retry.Node][retry.NativeRole] = current
		}
	}
}

func mergeExecutionSpread(prepared preparedApply, execution applyExecution) storedSpread {
	out := prepared.spread
	out.Cluster = applyCluster(prepared.model.idx)
	out.Failures = slices.Clone(out.Failures)
	out.Retries = slices.Clone(out.Retries)
	removeSucceeded := func(roleID, node string) bool {
		for _, success := range execution.succeeded {
			if success.Node == node && prepared.model.roleID(success.NativeRole) == roleID {
				return true
			}
		}
		return false
	}
	out.Failures = slices.DeleteFunc(out.Failures, func(failure NotApplied) bool {
		return removeSucceeded(failure.RoleID, nodeForServer(prepared.model.idx, failure.ServerID)) || slices.Contains(execution.failures, failure)
	})
	out.Retries = slices.DeleteFunc(out.Retries, func(retry SpreadRetry) bool {
		return removeSucceeded(retry.RoleID, retry.Node) || slices.ContainsFunc(execution.retries, func(other SpreadRetry) bool {
			return other.RoleID == retry.RoleID && other.Node == retry.Node
		})
	})
	out.Failures = append(out.Failures, execution.failures...)
	out.Retries = append(out.Retries, execution.retries...)
	slices.SortFunc(out.Failures, func(a, b NotApplied) int {
		if a.Cluster != b.Cluster {
			return strings.Compare(a.Cluster, b.Cluster)
		}
		if a.RoleID != b.RoleID {
			return strings.Compare(a.RoleID, b.RoleID)
		}
		return strings.Compare(a.ServerID, b.ServerID)
	})
	out.At = ""
	if len(out.Failures) > 0 {
		out.At = preparedSpreadTime()
	}
	return out
}

func preparedSpreadTime() string { return time.Now().UTC().Format(time.RFC3339) }

func applyCluster(idx *index.Index) string {
	if idx != nil {
		page, err := idx.List(index.Filter{Kinds: []string{"domain"}}, "", 1)
		if err == nil && len(page.Items) > 0 {
			return page.Items[0].Entry.UID
		}
	}
	return "ngp"
}

func serverForNode(idx *index.Index, node string) string {
	if idx == nil {
		return ""
	}
	cursor := ""
	for {
		page, err := idx.List(index.Filter{Kinds: []string{"server"}}, cursor, 1000)
		if err != nil {
			return ""
		}
		for _, item := range page.Items {
			if index.NodeNameOf(item.Entry) == node {
				return item.Entry.UID
			}
		}
		if page.NextCursor == "" {
			return ""
		}
		cursor = page.NextCursor
	}
}

func nodeForServer(idx *index.Index, uid string) string {
	if entry, ok := entryByUID(idx, uid); ok {
		return index.NodeNameOf(entry)
	}
	return ""
}

func (s *Service) finishApply(ctx context.Context, session ngp.Session, req ApplyRequest, prepared preparedApply, after *securityModel, spread storedSpread, execution applyExecution) (ApplyResult, error) {
	originalPasswordValue, err := json.Marshal(prepared.passwords.Passwords)
	if err != nil {
		return ApplyResult{}, err
	}
	originalSpread := prepared.spread.SpreadRecord
	originalSpread.Cluster, originalSpread.At = spread.Cluster, spread.At
	originalSpreadValue, err := json.Marshal(originalSpread)
	if err != nil {
		return ApplyResult{}, err
	}
	passwords := prepared.passwords
	for id := range prepared.next.changedUsers {
		if _, exists := prepared.next.users[id]; !exists {
			delete(passwords.Users, id)
		}
	}
	for _, id := range execution.passwordOK {
		passwords.Users[id] = PasswordFlags{HasPassword: true, PasswordByAdmin: prepared.caller.Admin || id == session.UserID}
	}
	passwordValue, err := json.Marshal(passwords.Passwords)
	if err != nil {
		return ApplyResult{}, err
	}
	spreadValue, err := json.Marshal(spread.SpreadRecord)
	if err != nil {
		return ApplyResult{}, err
	}
	history := append([]ngp.KVRecord(nil), prepared.history...)
	for _, failure := range execution.newFailures {
		roleName := failure.RoleID
		if role, ok := prepared.next.roles[failure.RoleID]; ok {
			roleName = role.Name
		}
		raw := rawHistoryMessage(map[string]any{"text": fmt.Sprintf("права роли «%s» на кластере %s не применены", roleName, failure.Cluster), "roleId": failure.RoleID})
		record, err := historyRawRecord(raw, HistoryPrefix, s.Now().UTC().Format(time.RFC3339), "система", map[string]bool{"text": true, "roleId": true})
		if err != nil {
			return ApplyResult{}, err
		}
		history = append(history, record)
	}
	next := prepared.record
	next.N++
	next.Pending = nil
	next.Hashes = after.hashes()
	versionValue, err := json.Marshal(next)
	if err != nil {
		return ApplyResult{}, err
	}
	records := []ngp.KVRecord{{Key: VersionKey, Revision: next.Revision, Value: versionValue}}
	if !bytes.Equal(originalPasswordValue, passwordValue) {
		records = append(records, ngp.KVRecord{Key: PasswordsKey, Revision: passwords.Revision, Value: passwordValue})
	}
	if !bytes.Equal(originalSpreadValue, spreadValue) {
		records = append(records, ngp.KVRecord{Key: SpreadKey, Revision: spread.Revision, Value: spreadValue})
	}
	records = append(records, history...)
	commit, err := s.kv.KVCommit(ctx, records)
	if err != nil {
		return ApplyResult{}, err
	}
	if commit.Conflict {
		return ApplyResult{}, problem.New(http.StatusConflict, problem.CodeBusy, "Версия прав изменилась при итоговой записи: перечитайте снимок")
	}
	for _, updated := range commit.Updated {
		if updated.Key == VersionKey {
			next.Revision = updated.Revision
		}
	}
	snapshot := snapshotFromModel(next, after, spread)
	result := ApplyResult{Applied: true, Access: &snapshot, NotApplied: spread.Failures, Clusters: 1, Version: next.Version()}
	s.noteApplyVersion(next.Version())
	publishApplyVersion(s.Publisher, next.Version())
	return result, nil
}

func rawHistoryMessage(value map[string]any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}
