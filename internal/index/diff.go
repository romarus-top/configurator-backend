package index

import "sort"

var diffLayouts = []string{"folders", "servers", "archives", "detectors"}

// Diff возвращает изменения объектов и состава дерева между двумя снимками.
// Первая сборка (old == nil) не порождает событий.
func Diff(old, new *Index) []Change {
	if old == nil {
		return nil
	}
	uids := diffUIDs(old, new)
	changes := make([]Change, 0)
	tree := make(map[string]map[string]struct{}, len(diffLayouts))
	for _, uid := range uids {
		oldEntry, oldOK := indexEntry(old, uid)
		newEntry, newOK := indexEntry(new, uid)
		switch {
		case !oldOK:
			changes = append(changes, Change{
				Type: ChangeCreated, Kind: newEntry.Kind, UID: uid, Version: newEntry.Version,
				Near: nearEntry(new, newEntry),
			})
			touchAllLayouts(tree, new, newEntry)
		case !newOK:
			changes = append(changes, Change{
				Type: ChangeDeleted, Kind: oldEntry.Kind, UID: uid, Version: oldEntry.Version,
				Near: nearEntry(old, oldEntry),
			})
			touchAllLayouts(tree, old, oldEntry)
		default:
			if oldEntry.Version != newEntry.Version {
				changes = append(changes, Change{
					Type: ChangeChanged, Kind: newEntry.Kind, UID: uid, Version: newEntry.Version,
					Near: nearEntry(new, newEntry),
				})
			} else if oldEntry.Status != newEntry.Status {
				changes = append(changes, Change{
					Type: ChangeChanged, Kind: newEntry.Kind, UID: uid, Version: oldEntry.Version,
					StatusOnly: true, Near: nearEntry(new, newEntry),
				})
			}
			touchChangedLayouts(tree, old, oldEntry, new, newEntry)
		}
	}
	for _, layout := range diffLayouts {
		parents := sortedSet(tree[layout])
		if len(parents) > 0 {
			changes = append(changes, Change{Type: ChangeTreeChanged, Layout: layout, ParentIDs: parents})
		}
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}

func diffUIDs(old, new *Index) []string {
	seen := make(map[string]struct{})
	if old != nil {
		for uid := range old.byUID.all() {
			seen[uid] = struct{}{}
		}
	}
	if new != nil {
		for uid := range new.byUID.all() {
			seen[uid] = struct{}{}
		}
	}
	uids := make([]string, 0, len(seen))
	for uid := range seen {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	return uids
}

func indexEntry(idx *Index, uid string) (Entry, bool) {
	if idx == nil {
		return Entry{}, false
	}
	entry, ok := idx.entry(uid)
	if !ok {
		return Entry{}, false
	}
	return *entry, true
}

func nearEntry(idx *Index, entry Entry) []string {
	near := make([]string, 0, 4+len(entry.Folders))
	seen := make(map[string]struct{})
	add := func(uid string) {
		if uid == "" {
			return
		}
		if _, ok := seen[uid]; ok {
			return
		}
		seen[uid] = struct{}{}
		near = append(near, uid)
	}
	add(entry.UID)
	add(entry.ParentID)
	serverID := entryServer(idx, entry)
	add(serverID)
	if entry.ParentID == "" && serverID == "" {
		add(entry.DomainID)
	}
	for _, folderID := range entry.Folders {
		add(folderID)
	}
	return near
}

func touchChangedLayouts(tree map[string]map[string]struct{}, old *Index, oldEntry Entry, new *Index, newEntry Entry) {
	// Имя — подпись узла и ключ порядка в дереве: ветки объекта меняются, как у мока
	// (unitTreeTouch, ../consolem/api/server.js:3274-3278 на 590e3cc; с 0.26.0 — :1146; тест — ../consolem/tests/api-pages.js:477-483).
	if oldEntry.Name != newEntry.Name {
		touchAllLayouts(tree, new, newEntry)
	}
	if oldEntry.ParentID != newEntry.ParentID {
		touchAllLayouts(tree, old, oldEntry)
		touchAllLayouts(tree, new, newEntry)
	}
	if !sameStrings(oldEntry.Folders, newEntry.Folders) {
		touchFolders(tree, oldEntry)
		touchFolders(tree, newEntry)
	}
	if !sameStrings(oldEntry.Archives, newEntry.Archives) {
		touchArchives(tree, old, oldEntry)
		touchArchives(tree, new, newEntry)
	}
	if entryServer(old, oldEntry) != entryServer(new, newEntry) {
		touchTreeParent(tree, "servers", treeParent(old, oldEntry))
		touchTreeParent(tree, "servers", treeParent(new, newEntry))
		touchTreeParent(tree, "detectors", treeParent(old, oldEntry))
		touchTreeParent(tree, "detectors", treeParent(new, newEntry))
	}
}

func touchAllLayouts(tree map[string]map[string]struct{}, idx *Index, entry Entry) {
	parent := treeParent(idx, entry)
	touchTreeParent(tree, "servers", parent)
	touchTreeParent(tree, "detectors", parent)
	touchFolders(tree, entry)
	touchArchives(tree, idx, entry)
}

func touchFolders(tree map[string]map[string]struct{}, entry Entry) {
	for _, folderID := range entry.Folders {
		touchTreeParent(tree, "folders", folderID)
	}
	if entry.ParentID != "" {
		touchTreeParent(tree, "folders", entry.ParentID)
	} else if len(entry.Folders) == 0 {
		touchTreeParent(tree, "folders", entry.DomainID)
	}
}

func touchArchives(tree map[string]map[string]struct{}, idx *Index, entry Entry) {
	touchTreeParent(tree, "archives", treeParent(idx, entry))
	for _, archiveID := range entry.Archives {
		touchTreeParent(tree, "archives", archiveID)
	}
}

func treeParent(idx *Index, entry Entry) string {
	if entry.ParentID != "" {
		return entry.ParentID
	}
	if serverID := entryServer(idx, entry); serverID != "" {
		return serverID
	}
	return entry.DomainID
}

func entryServer(idx *Index, entry Entry) string {
	if idx != nil {
		if serverID, _ := idx.cameraServer.get(entry.UID); serverID != "" {
			return serverID
		}
	}
	serverID, _ := entry.Properties["serverId"].(string)
	return serverID
}

func touchTreeParent(tree map[string]map[string]struct{}, layout, uid string) {
	if uid == "" {
		return
	}
	parents := tree[layout]
	if parents == nil {
		parents = make(map[string]struct{})
		tree[layout] = parents
	}
	parents[uid] = struct{}{}
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, value := range a {
		counts[value]++
	}
	for _, value := range b {
		counts[value]--
		if counts[value] < 0 {
			return false
		}
	}
	return true
}
