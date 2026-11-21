package index

import "sort"

// StatusUpdate — новое наблюдаемое состояние одной записи индекса.
type StatusUpdate struct {
	UID    string
	Status Status
}

// ApplyStatus применяет пачку состояний одной правкой индекса и сразу возвращает изменения для потока.
func (i *Index) ApplyStatus(updates []StatusUpdate) (*Index, []Change) {
	last := make(map[string]Status, len(updates))
	for _, update := range updates {
		last[update.UID] = update.Status
	}
	uids := make([]string, 0, len(last))
	for uid := range last {
		uids = append(uids, uid)
	}
	sort.Strings(uids)

	replacements := make([]replacement, 0, len(uids))
	for _, uid := range uids {
		old, ok := i.entry(uid)
		if !ok || old.Status == last[uid] {
			continue
		}
		entry := *old
		entry.Status = last[uid]
		replacements = append(replacements, replacement{old: old, new: &entry})
	}
	if len(replacements) == 0 {
		return i, nil
	}

	updated := i.withReplaced(replacements)
	changes := make([]Change, 0, len(replacements))
	for _, replacement := range replacements {
		entry := replacement.new
		changes = append(changes, Change{
			Type: ChangeChanged, Kind: entry.Kind, UID: entry.UID, Version: replacement.old.Version,
			StatusOnly: true, Near: nearEntry(updated, *entry),
		})
	}
	return updated, changes
}
