package index

import (
	"fmt"
	"slices"
	"sort"
)

// Delta — точечная правка индекса. Entries содержит готовые записи с версиями: новые и заменяемые.
// Delete удаляет uid. CameraServer меняет сервер камеры, пустая строка убирает связь. Dangling,
// если не nil, заменяет весь список оборванных ссылок. Служебные поля заполняют WithCameras и WithVersions.
type Delta struct {
	Entries         []Entry
	Delete          []string
	CameraServer    map[string]string
	Dangling        []Dangling
	cameraMeta      map[string]cameraMeta
	storageMeta     map[string]storageMeta
	archiveBindings map[string]map[string]map[string]any
	detectorAP      map[string]string
	kvRev           map[string]string
}

// Patch применяет точечную правку, копируя только затронутые части индекса, и сразу строит изменения.
func Patch(prev *Index, delta Delta) (*Index, []Change, error) {
	if prev == nil {
		return nil, nil, fmt.Errorf("точечная правка пустого индекса")
	}
	upserts := make(map[string]*Entry, len(delta.Entries))
	deleted := make(map[string]bool, len(delta.Delete))
	for _, uid := range delta.Delete {
		if uid == "" {
			return nil, nil, fmt.Errorf("удаление записи без uid")
		}
		deleted[uid] = true
	}
	for _, value := range delta.Entries {
		if value.UID == "" {
			return nil, nil, fmt.Errorf("запись без uid")
		}
		if deleted[value.UID] {
			return nil, nil, fmt.Errorf("запись %q одновременно заменяется и удаляется", value.UID)
		}
		if _, exists := upserts[value.UID]; exists {
			return nil, nil, fmt.Errorf("запись %q повторяется в Delta", value.UID)
		}
		entry := cloneEntry(value)
		upserts[value.UID] = &entry
		for _, target := range patchEntryTargets(entry) {
			if deleted[target] {
				return nil, nil, fmt.Errorf("запись %q ссылается на удалённый uid %q", value.UID, target)
			}
		}
	}
	for cameraID, serverID := range delta.CameraServer {
		if deleted[cameraID] && serverID != "" {
			return nil, nil, fmt.Errorf("cameraServer ссылается на удалённую камеру %q", cameraID)
		}
		if deleted[serverID] {
			return nil, nil, fmt.Errorf("cameraServer камеры %q ссылается на удалённый сервер %q", cameraID, serverID)
		}
		if serverID != "" {
			if _, ok := upserts[cameraID]; !ok {
				if _, ok := prev.entry(cameraID); !ok {
					return nil, nil, fmt.Errorf("cameraServer неизвестной камеры %q", cameraID)
				}
			}
		}
	}
	for uid := range delta.cameraMeta {
		if deleted[uid] {
			return nil, nil, fmt.Errorf("cameraMeta ссылается на удалённую запись %q", uid)
		}
		if _, ok := upserts[uid]; !ok {
			if _, ok := prev.entry(uid); !ok {
				return nil, nil, fmt.Errorf("cameraMeta неизвестной записи %q", uid)
			}
		}
	}
	for uid := range delta.storageMeta {
		if deleted[uid] {
			return nil, nil, fmt.Errorf("storageMeta ссылается на удалённую запись %q", uid)
		}
		if _, ok := upserts[uid]; !ok {
			if _, ok := prev.entry(uid); !ok {
				return nil, nil, fmt.Errorf("storageMeta неизвестной записи %q", uid)
			}
		}
	}

	affected := make(map[string]bool, len(upserts)+len(deleted)+len(delta.CameraServer))
	for uid := range upserts {
		affected[uid] = true
	}
	for uid := range deleted {
		affected[uid] = true
	}
	for uid := range delta.CameraServer {
		affected[uid] = true
	}

	p := newPatchBuilder(prev, upserts, deleted, affected)
	for uid, serverID := range delta.CameraServer {
		if serverID == "" {
			p.cameraServer.delete(uid)
		} else {
			p.cameraServer.put(uid, serverID)
		}
	}
	for uid, meta := range delta.cameraMeta {
		old, _ := p.cameraMeta.get(uid)
		p.moveDevice(uid, old.deviceUID, meta.deviceUID)
		p.cameraMeta.put(uid, meta)
	}
	for uid, meta := range delta.storageMeta {
		old, _ := p.storageMeta.get(uid)
		if old.accessPoint != "" && old.accessPoint != meta.accessPoint {
			p.storageByAP.delete(old.accessPoint)
		}
		p.storageMeta.put(uid, meta)
		if meta.accessPoint != "" {
			p.storageByAP.put(meta.accessPoint, uid)
		}
	}
	for uid, bindings := range delta.archiveBindings {
		if old, ok := prev.entry(uid); ok {
			for _, archiveUID := range old.Archives {
				if _, kept := bindings[archiveUID]; !kept {
					p.archiveBindings.delete(archiveBindingKey(uid, archiveUID))
				}
			}
		}
		for archiveUID, properties := range bindings {
			p.archiveBindings.put(archiveBindingKey(uid, archiveUID), properties)
		}
	}
	for uid, accessPoint := range delta.detectorAP {
		p.detectorAP.put(uid, accessPoint)
		p.detectorByAP.put(accessPoint, uid)
	}
	for uid, revision := range delta.kvRev {
		p.kvRev.put(uid, revision)
	}
	for uid := range deleted {
		p.cameraServer.delete(uid)
		if old, ok := p.cameraMeta.get(uid); ok {
			p.moveDevice(uid, old.deviceUID, "")
		}
		p.cameraMeta.delete(uid)
		if meta, ok := p.storageMeta.get(uid); ok {
			if meta.accessPoint != "" {
				p.storageByAP.delete(meta.accessPoint)
			}
		}
		p.storageMeta.delete(uid)
		if old, ok := prev.entry(uid); ok {
			for _, archiveUID := range old.Archives {
				p.archiveBindings.delete(archiveBindingKey(uid, archiveUID))
			}
		}
		if ap, ok := p.detectorAP.get(uid); ok {
			p.detectorByAP.delete(ap)
		}
		p.detectorAP.delete(uid)
		p.kvRev.delete(uid)
	}
	if delta.Dangling != nil {
		p.next.dangling = append([]Dangling(nil), delta.Dangling...)
	}

	invalidSummary := make(map[string]bool)
	for _, uid := range sortedPatchUIDs(affected) {
		old, oldOK := prev.entry(uid)
		newEntry, newOK := p.finalEntry(uid)
		if oldOK != newOK {
			if oldOK && old.Kind == "camera" {
				invalidSummary[old.DomainID] = true
			}
			if newOK && newEntry.Kind == "camera" {
				invalidSummary[newEntry.DomainID] = true
			}
		}
		if oldOK {
			p.remove(old)
		}
		if newOK {
			p.insert(newEntry)
		}
	}
	p.finish()
	for uid := range delta.cameraMeta {
		p.children.sort(uid, p.childLess(uid))
	}
	p.next.children = p.children.done()
	if len(invalidSummary) > 0 {
		p.next.summary = cloneSummaryWithout(prev.summary, invalidSummary)
	}

	changes := patchChanges(prev, p.next, affected)
	return p.next, changes, nil
}

func patchEntryTargets(entry Entry) []string {
	targets := make([]string, 0, 2+len(entry.Folders)+len(entry.Archives))
	if entry.ParentID != "" {
		targets = append(targets, entry.ParentID)
	}
	targets = append(targets, entry.Folders...)
	targets = append(targets, entry.Archives...)
	targets = append(targets, entryReferences(entry)...)
	return targets
}

func sortedPatchUIDs(set map[string]bool) []string {
	uids := make([]string, 0, len(set))
	for uid := range set {
		uids = append(uids, uid)
	}
	sort.Strings(uids)
	return uids
}

func patchChanges(prev, next *Index, affected map[string]bool) []Change {
	changes := make([]Change, 0, len(affected))
	tree := make(map[string]map[string]struct{}, len(diffLayouts))
	for _, uid := range sortedPatchUIDs(affected) {
		oldEntry, oldOK := indexEntry(prev, uid)
		newEntry, newOK := indexEntry(next, uid)
		if !oldOK && !newOK {
			continue
		}
		switch {
		case !oldOK:
			changes = append(changes, Change{
				Type: ChangeCreated, Kind: newEntry.Kind, UID: uid, Version: newEntry.Version,
				Near: nearEntry(next, newEntry),
			})
			touchAllLayouts(tree, next, newEntry)
		case !newOK:
			changes = append(changes, Change{
				Type: ChangeDeleted, Kind: oldEntry.Kind, UID: uid, Version: oldEntry.Version,
				Near: nearEntry(prev, oldEntry),
			})
			touchAllLayouts(tree, prev, oldEntry)
		default:
			if oldEntry.Version != newEntry.Version {
				changes = append(changes, Change{
					Type: ChangeChanged, Kind: newEntry.Kind, UID: uid, Version: newEntry.Version,
					Near: nearEntry(next, newEntry),
				})
			} else if oldEntry.Status != newEntry.Status {
				changes = append(changes, Change{
					Type: ChangeChanged, Kind: newEntry.Kind, UID: uid, Version: oldEntry.Version,
					StatusOnly: true, Near: nearEntry(next, newEntry),
				})
			}
			touchChangedLayouts(tree, prev, oldEntry, next, newEntry)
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

func cloneSummaryWithout(source *summaryCache, excluded map[string]bool) *summaryCache {
	cloned := newSummaryCache()
	if source == nil {
		return cloned
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	cloned.domains = make(map[string]cachedSummary, len(source.domains))
	for domainID, cached := range source.domains {
		if !excluded[domainID] {
			cloned.domains[domainID] = cached
		}
	}
	return cloned
}

type patchBuilder struct {
	prev         *Index
	next         *Index
	upserts      map[string]*Entry
	deleted      map[string]bool
	byUID        *partEdit[*Entry]
	byNGP        *partEdit[string]
	cameraServer *partEdit[string]
	cameraMeta   *partEdit[cameraMeta]
	// deviceCameras — списки камер устройства; список меняется копией, прежний индекс его не видит.
	deviceCameras   *partEdit[[]string]
	storageMeta     *partEdit[storageMeta]
	storageByAP     *partEdit[string]
	archiveBindings *partEdit[map[string]any]
	detectorAP      *partEdit[string]
	detectorByAP    *partEdit[string]
	kvRev           *partEdit[string]
	children        *sliceEdit
	folders         *sliceEdit
	servers         *sliceEdit
	archives        *sliceEdit
	detectors       *sliceEdit
	refs            *sliceEdit
}

func newPatchBuilder(prev *Index, upserts map[string]*Entry, deleted map[string]bool, affected map[string]bool) *patchBuilder {
	next := *prev
	p := &patchBuilder{
		prev: prev, next: &next, upserts: upserts, deleted: deleted,
		byUID: prev.byUID.edit(), byNGP: prev.byNGP.edit(),
		cameraServer: prev.cameraServer.edit(), cameraMeta: prev.cameraMeta.edit(), kvRev: prev.kvRev.edit(),
		deviceCameras: prev.deviceCameras.edit(),
		storageMeta:   prev.storageMeta.edit(), storageByAP: prev.storageByAP.edit(),
		archiveBindings: prev.archiveBindingProps.edit(), detectorAP: prev.detectorAP.edit(), detectorByAP: prev.detectorByAP.edit(),
		children: newSliceEdit(prev.children), folders: newSliceEdit(prev.folderMembers),
		servers: newSliceEdit(prev.serverCameras), archives: newSliceEdit(prev.archiveCameras),
		detectors: newSliceEdit(prev.cameraDetectors), refs: newSliceEdit(prev.byRef),
	}
	if len(affected) > 0 {
		p.next.ordered = prev.ordered.Clone()
		p.next.byKind = make(map[string]*entryTree, len(prev.byKind))
		for kind, tree := range prev.byKind {
			p.next.byKind[kind] = tree.Clone()
		}
	}
	return p
}

func (p *patchBuilder) finalEntry(uid string) (*Entry, bool) {
	if p.deleted[uid] {
		return nil, false
	}
	if entry, ok := p.upserts[uid]; ok {
		return entry, true
	}
	return p.prev.entry(uid)
}

func (p *patchBuilder) remove(entry *Entry) {
	p.byUID.delete(entry.UID)
	if uid, ok := p.byNGP.get(ngpKey(entry)); ok && uid == entry.UID {
		p.byNGP.delete(ngpKey(entry))
	}
	p.next.ordered.Delete(entry)
	if tree := p.next.byKind[entry.Kind]; tree != nil {
		tree.Delete(entry)
	}
	p.children.remove(entry.ParentID, entry)
	for _, folderID := range entry.Folders {
		p.folders.remove(folderID, entry)
	}
	if serverID, _ := p.prev.cameraServer.get(entry.UID); serverID != "" {
		p.servers.remove(serverID, entry)
	}
	for _, archiveID := range entry.Archives {
		p.archives.remove(archiveID, entry)
	}
	if entry.Kind == "det" && entry.ParentID != "" {
		p.detectors.remove(entry.ParentID, entry)
	}
	for _, ref := range entryReferences(*entry) {
		p.refs.remove(ref, entry)
	}
}

func (p *patchBuilder) insert(entry *Entry) {
	p.byUID.put(entry.UID, entry)
	p.byNGP.put(ngpKey(entry), entry.UID)
	p.next.ordered.ReplaceOrInsert(entry)
	tree := p.next.byKind[entry.Kind]
	if tree == nil {
		tree = newUIDTree()
		p.next.byKind[entry.Kind] = tree
	}
	tree.ReplaceOrInsert(entry)
	p.children.insert(entry.ParentID, entry, p.childLess(entry.ParentID))
	for _, folderID := range entry.Folders {
		p.folders.insert(folderID, entry, uidEntryLess)
	}
	if serverID, _ := p.cameraServer.get(entry.UID); serverID != "" {
		p.servers.insert(serverID, entry, nameEntryLess)
	}
	for _, archiveID := range entry.Archives {
		p.archives.insert(archiveID, entry, nameEntryLess)
	}
	if entry.Kind == "det" && entry.ParentID != "" {
		p.detectors.insert(entry.ParentID, entry, nameEntryLess)
	}
	for _, ref := range entryReferences(*entry) {
		p.refs.insert(ref, entry, nameEntryLess)
	}
}

// moveDevice переносит камеру uid из списка устройства from в список to (пустое — нет устройства).
func (p *patchBuilder) moveDevice(uid, from, to string) {
	if from == to {
		return
	}
	if from != "" {
		cameras, _ := p.deviceCameras.get(from)
		if n, found := slices.BinarySearch(cameras, uid); found {
			if len(cameras) == 1 {
				p.deviceCameras.delete(from)
			} else {
				p.deviceCameras.put(from, slices.Delete(slices.Clone(cameras), n, n+1))
			}
		}
	}
	if to != "" {
		cameras, _ := p.deviceCameras.get(to)
		if n, found := slices.BinarySearch(cameras, uid); !found {
			p.deviceCameras.put(to, slices.Insert(slices.Clone(cameras), n, uid))
		}
	}
}

func (p *patchBuilder) finish() {
	p.next.byUID = p.byUID.done()
	p.next.byNGP = p.byNGP.done()
	p.next.cameraServer = p.cameraServer.done()
	p.next.cameraMeta = p.cameraMeta.done()
	p.next.deviceCameras = p.deviceCameras.done()
	p.next.storageMeta = p.storageMeta.done()
	p.next.storageByAP = p.storageByAP.done()
	p.next.archiveBindingProps = p.archiveBindings.done()
	p.next.detectorAP = p.detectorAP.done()
	p.next.detectorByAP = p.detectorByAP.done()
	p.next.kvRev = p.kvRev.done()
	p.next.folderMembers = p.folders.done()
	p.next.serverCameras = p.servers.done()
	p.next.archiveCameras = p.archives.done()
	p.next.cameraDetectors = p.detectors.done()
	p.next.byRef = p.refs.done()
}

func (p *patchBuilder) childLess(parentID string) func(*Entry, *Entry) bool {
	if _, ok := p.cameraMeta.get(parentID); ok {
		return cameraChildLess
	}
	if parent, ok := p.finalEntry(parentID); ok && (parent.Kind == "folder" || parent.Kind == "domain") {
		return uidEntryLess
	}
	return nameEntryLess
}

func uidEntryLess(a, b *Entry) bool {
	return a.UID < b.UID
}

func nameEntryLess(a, b *Entry) bool {
	return nameKey(*a) < nameKey(*b)
}

func cameraChildLess(a, b *Entry) bool {
	if a.Kind == "stream" && b.Kind == "stream" {
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return nameEntryLess(a, b)
	}
	if a.Kind == "stream" {
		return true
	}
	if b.Kind == "stream" {
		return false
	}
	return nameEntryLess(a, b)
}

func (e *sliceEdit) remove(key string, wanted *Entry) {
	entries, ok := e.parts.get(key)
	if !ok {
		return
	}
	position := -1
	for n, entry := range entries {
		if entry == wanted {
			position = n
			break
		}
	}
	if position < 0 {
		return
	}
	if !e.owned[key] {
		entries = append([]*Entry(nil), entries...)
		e.owned[key] = true
	}
	copy(entries[position:], entries[position+1:])
	entries[len(entries)-1] = nil
	entries = entries[:len(entries)-1]
	if len(entries) == 0 {
		e.parts.delete(key)
		return
	}
	e.parts.put(key, entries)
}

func (e *sliceEdit) insert(key string, entry *Entry, less func(*Entry, *Entry) bool) {
	entries, _ := e.parts.get(key)
	position := sort.Search(len(entries), func(n int) bool { return less(entry, entries[n]) })
	if !e.owned[key] {
		owned := make([]*Entry, len(entries), len(entries)+1)
		copy(owned, entries)
		entries = owned
		e.owned[key] = true
	}
	entries = append(entries, nil)
	copy(entries[position+1:], entries[position:len(entries)-1])
	entries[position] = entry
	e.parts.put(key, entries)
}

func (e *sliceEdit) sort(key string, less func(*Entry, *Entry) bool) {
	entries, ok := e.parts.get(key)
	if !ok || len(entries) < 2 {
		return
	}
	if !e.owned[key] {
		entries = append([]*Entry(nil), entries...)
		e.owned[key] = true
	}
	sort.SliceStable(entries, func(a, b int) bool { return less(entries[a], entries[b]) })
	e.parts.put(key, entries)
}
