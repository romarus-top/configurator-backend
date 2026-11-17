package opstep

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
	"github.com/romarus-top/configurator-backend/internal/oprun"
	"github.com/romarus-top/configurator-backend/internal/unitid"
	"github.com/romarus-top/configurator-backend/internal/unitver"
)

type deleteIntent struct {
	UID     string   `json:"uid"`
	Type    string   `json:"type"`
	Deleted []string `json:"deleted"`
}

func (s *Stepper) prepareDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item) (oprun.Prepared, error) {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		result := okResult(item)
		return oprun.Prepared{Final: &result}, nil
	}
	if s.entryOffline(entry) {
		result := failResult(item, "SERVER_OFFLINE", nil)
		return oprun.Prepared{Final: &result}, nil
	}
	deleted := s.subtree(item.TargetID)
	rootUID := entry.NGPUID
	rootType := ngpTypeForDelete(entry.Kind)
	if entry.Kind == "camera" {
		read, err := s.readCamera(ctx, conn, item.TargetID)
		if errors.Is(err, index.ErrNotFound) {
			result := okResult(item)
			return oprun.Prepared{Final: &result}, nil
		}
		if err != nil {
			return oprun.Prepared{}, err
		}
		rootUID = read.fresh.DeviceUID
		_, channel, err := s.freshChannel(ctx, conn, item.TargetID)
		if err != nil {
			return oprun.Prepared{}, err
		}
		seen := map[string]bool{}
		for _, uid := range deleted {
			seen[uid] = true
		}
		for _, detector := range detectorChildren(channel) {
			uid := extid.FromNGP(detector.UID)
			if !seen[uid] {
				deleted = append(deleted, uid)
				seen[uid] = true
			}
		}
	}
	versions := unitver.New(unitver.Options{OpLookup: oprec.New()})
	records, err := versions.Read(ctx, conn)
	if err != nil {
		return oprun.Prepared{}, err
	}
	for _, uid := range deleted {
		record, ok := records[uid]
		if !ok || record.Pending == nil || record.Pending.Owner == "op/"+op.ID {
			continue
		}
		busy := versions.State(record, "") == unitver.PendingActive
		if !busy {
			busy, err = versions.OpBusy(ctx, conn, record, uid)
			if err != nil {
				return oprun.Prepared{}, err
			}
		}
		if busy {
			result := failResult(item, "BUSY", map[string]any{"targetId": uid})
			return oprun.Prepared{Final: &result}, nil
		}
	}
	intent := deleteIntent{UID: rootUID, Type: rootType, Deleted: deleted}
	exists, err := deleteRootExists(ctx, conn, entry.Kind, intent)
	if err != nil {
		return oprun.Prepared{}, err
	}
	if !exists {
		result := okResult(item)
		return oprun.Prepared{Final: &result}, nil
	}
	return oprun.Prepared{Before: []string{string(rawJSON(intent))}}, nil
}

func ngpTypeForDelete(kind string) string {
	switch kind {
	case "camera":
		return "DeviceIpint"
	case "det":
		return "AVDetector"
	case "stream":
		return "Streaming"
	case "archive.local", "archive.cloud", "archive.network":
		return "MultimediaStorage"
	case "volume":
		return "ArchiveVolume"
	default:
		return kind
	}
}

func (s *Stepper) subtree(root string) []string {
	children := map[string][]string{}
	page, err := s.idx.List(index.Filter{}, "", 10000)
	if err != nil {
		return []string{root}
	}
	for _, item := range page.Items {
		children[item.Entry.ParentID] = append(children[item.Entry.ParentID], item.Entry.UID)
	}
	result := []string{}
	var visit func(string)
	visit = func(uid string) {
		result = append(result, uid)
		for _, child := range children[uid] {
			visit(child)
		}
	}
	visit(root)
	return result
}

func (s *Stepper) entryOffline(entry index.Entry) bool {
	if entry.Status.Link == "offline" || s.idx.ServerOffline(entry.UID) {
		return true
	}
	current := entry
	for range 16 {
		if current.Kind == "server" {
			return current.Status.Link == "offline"
		}
		if current.ParentID == "" {
			return false
		}
		parent, err := s.idx.Get(current.ParentID)
		if err != nil {
			return false
		}
		current = parent
	}
	return false
}

func decodeDeleteIntent(values []string) deleteIntent {
	var intent deleteIntent
	if len(values) > 0 {
		_ = json.Unmarshal([]byte(values[0]), &intent)
	}
	return intent
}

func deleteRootExists(ctx context.Context, conn *ngp.Conn, kind string, intent deleteIntent) (bool, error) {
	if kind == "folder" {
		groups, err := conn.ListGroups(ctx)
		if err != nil {
			return false, err
		}
		for _, group := range groups {
			if group.UID == intent.UID {
				return true, nil
			}
		}
		return false, nil
	}
	units, notFound, unreachable, err := conn.ListUnitsStream(ctx, []string{intent.UID}, 0)
	if err != nil {
		return false, err
	}
	if len(units) == 1 {
		return true, nil
	}
	if len(notFound) > 0 && len(unreachable) == 0 {
		return false, nil
	}
	return false, errDeleteRead
}

func (s *Stepper) execDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, prepared oprun.Prepared) oprun.StepResult {
	intent := decodeDeleteIntent(prepared.Before)
	if intent.UID == "" {
		return failResult(item, "VALIDATION_FAILED", nil)
	}
	exists, err := deleteRootExists(ctx, conn, itemKind(s, item), intent)
	if err != nil {
		return unknownResult(item)
	}
	if !exists {
		return s.deleteResult(ctx, conn, op, item, intent)
	}
	if itemKind(s, item) == "folder" {
		err = conn.ChangeGroups(ctx, nil, []ngp.Group{{UID: intent.UID}})
	} else {
		var result ngp.ChangeResult
		result, err = conn.Remove(ctx, []ngp.UnitRemove{{UID: intent.UID, Type: intent.Type}})
		if err == nil && len(result.Failed) > 0 {
			err = errDeleteFailed
		}
	}
	exists, err = deleteRootExists(ctx, conn, itemKind(s, item), intent)
	if err != nil {
		return unknownResult(item)
	}
	if !exists {
		return s.deleteResult(ctx, conn, op, item, intent)
	}
	return unknownResult(item)
}

var (
	errDeleteFailed = &deleteFailedError{}
	errDeleteRead   = &deleteReadError{}
)

type deleteFailedError struct{}

func (*deleteFailedError) Error() string { return "NGP вернул failed при удалении" }

type deleteReadError struct{}

func (*deleteReadError) Error() string {
	return "NGP не подтвердил отсутствие объекта"
}

func itemKind(s *Stepper, item oprec.Item) string {
	entry, err := s.idx.Get(item.TargetID)
	if err != nil {
		return ""
	}
	return entry.Kind
}

func (s *Stepper) deleteResult(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent deleteIntent) oprun.StepResult {
	result := okResult(item)
	records, err := unitver.New(unitver.Options{}).Read(ctx, conn)
	if err != nil {
		return unknownResult(item)
	}
	cleanup, err := unitver.New(unitver.Options{}).PrepareCleanup(records, intent.Deleted, "op/"+op.ID)
	if err != nil {
		return unknownResult(item)
	}
	result.Set = cleanup.Set
	result.Remove = cleanup.Remove
	if itemKind(s, item) == "camera" {
		entry, err := s.idx.Get(item.TargetID)
		if err == nil {
			identifier, _ := entry.Properties["identifier"].(string)
			if n, parseErr := strconv.Atoi(identifier); parseErr == nil && n > 0 {
				result.Remove = append(result.Remove, unitid.Key(n))
			}
		}
	}
	return result
}

func (s *Stepper) resolveDelete(ctx context.Context, conn *ngp.Conn, op oprec.Op, item oprec.Item, intent oprec.Intent, now, waitUntil time.Time) oprun.StepResult {
	stored := decodeDeleteIntent(intent.Before)
	if stored.UID == "" {
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	exists, err := deleteRootExists(ctx, conn, itemKind(s, item), stored)
	if err != nil {
		if now.Before(waitUntil) {
			return waitResult(item, waitUntil)
		}
		return failResult(item, "UPSTREAM_UNAVAILABLE", map[string]any{"reason": "unknownOutcome"})
	}
	if !exists {
		return s.deleteResult(ctx, conn, op, item, stored)
	}
	if now.Before(waitUntil) {
		return waitResult(item, waitUntil)
	}
	return reexecResult()
}
