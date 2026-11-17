package unitver

import (
	"fmt"
	"maps"
	"slices"

	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// Cleanup — изменения SharedKV после удаления объектов. Set и Remove должны попасть
// в тот же Commit, что итог шага операции.
type Cleanup struct {
	Records map[string]Record
	Set     []ngp.KVRecord
	Remove  []string
}

// PrepareCleanup готовит удаление записей корня и потомков и отсоединяет удалённые
// детекторы от recordDetectorIds остальных камер с ростом их версии.
func (s *Store) PrepareCleanup(recs map[string]Record, deleted []string, owner string) (Cleanup, error) {
	out := Cleanup{Records: make(map[string]Record)}
	gone := make(map[string]bool, len(deleted))
	for _, uid := range deleted {
		gone[uid] = true
	}
	for _, uid := range slices.Sorted(maps.Keys(gone)) {
		r, exists := recs[uid]
		if exists {
			if r.Unknown {
				return Cleanup{}, fmt.Errorf("%w: %s", ErrUnknownFormat, uid)
			}
			if r.Pending != nil && (owner == "" || r.Pending.Owner != owner) {
				return Cleanup{}, fmt.Errorf("%w: %s", ErrLost, uid)
			}
		}
		out.Remove = append(out.Remove, Key(uid))
	}

	for _, uid := range slices.Sorted(maps.Keys(recs)) {
		if gone[uid] {
			continue
		}
		r := recs[uid]
		if r.Unknown {
			continue
		}
		ids, ok := detectorIDs(r.Props["recordDetectorIds"])
		if !ok {
			continue
		}
		kept := make([]any, 0, len(ids))
		changed := false
		for _, rawID := range ids {
			id, _ := rawID.(string)
			if id != "" && gone[id] {
				changed = true
				continue
			}
			kept = append(kept, rawID)
		}
		if !changed {
			continue
		}
		if r.Pending != nil && (owner == "" || r.Pending.Owner != owner) {
			return Cleanup{}, fmt.Errorf("%w: %s", ErrLost, uid)
		}
		next := r
		next.Props = maps.Clone(r.Props)
		next.Props["recordDetectorIds"] = kept
		next.N++
		next.Writer = owner
		if r.Pending != nil {
			pending := *r.Pending
			pending.Expected = next.N
			next.Pending = &pending
		}
		value, err := encode(next)
		if err != nil {
			return Cleanup{}, err
		}
		out.Records[uid] = next
		out.Set = append(out.Set, ngp.KVRecord{Key: Key(uid), Revision: r.Revision, Value: value})
	}
	return out, nil
}

func detectorIDs(raw any) ([]any, bool) {
	switch ids := raw.(type) {
	case []any:
		return ids, true
	case []string:
		out := make([]any, len(ids))
		for i, id := range ids {
			out[i] = id
		}
		return out, true
	default:
		return nil, false
	}
}
