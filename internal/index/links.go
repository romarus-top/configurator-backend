package index

import (
	"iter"
	"sort"
)

// Dangling — ссылка сохранённого объекта на отсутствующий в снимке uid NGP.
type Dangling struct {
	Kind   string
	NGPUID string
	Target string
}

// Dangling возвращает независимую копию списка оборванных ссылок.
func (i *Index) Dangling() []Dangling {
	return append([]Dangling(nil), i.dangling...)
}

func newIndex(byUID map[string]Entry, cameraServer map[string]string, dangling []Dangling) *Index {
	idx := &Index{
		byUID:           newPartMapSized[*Entry](len(byUID)),
		byKind:          make(map[string]*entryTree),
		children:        newPartMap[[]*Entry](),
		folderMembers:   newPartMap[[]*Entry](),
		serverCameras:   newPartMap[[]*Entry](),
		archiveCameras:  newPartMap[[]*Entry](),
		cameraDetectors: newPartMap[[]*Entry](),
		cameraServer:    newPartMapSized[string](len(cameraServer)),
		dangling:        dangling,
		byNGP:           newPartMapSized[string](len(byUID)),
		ordered:         newTraversalTree(),
		byRef:           newPartMap[[]*Entry](),
		summary:         newSummaryCache(),
	}
	// Записи лежат одним блоком: указатели корзин ссылаются в него.
	arena := make([]Entry, 0, len(byUID))
	for _, entry := range byUID {
		arena = append(arena, entry)
	}
	children := make(map[string][]*Entry)
	folderMembers := make(map[string][]*Entry)
	archiveCameras := make(map[string][]*Entry)
	cameraDetectors := make(map[string][]*Entry)
	byRef := make(map[string][]*Entry)
	byKind := make(map[string][]*Entry)
	for n := range arena {
		entry := &arena[n]
		idx.byUID.put(entry.UID, entry)
		idx.byNGP.put(ngpKey(entry), entry.UID)
		byKind[entry.Kind] = append(byKind[entry.Kind], entry)
		children[entry.ParentID] = append(children[entry.ParentID], entry)
		for _, folderID := range entry.Folders {
			folderMembers[folderID] = append(folderMembers[folderID], entry)
		}
		for _, archiveID := range entry.Archives {
			archiveCameras[archiveID] = append(archiveCameras[archiveID], entry)
		}
		if entry.Kind == "det" && entry.ParentID != "" {
			cameraDetectors[entry.ParentID] = append(cameraDetectors[entry.ParentID], entry)
		}
		// B5: ссылки свойств и общий порядок обхода для List.
		for _, target := range entryReferences(*entry) {
			byRef[target] = append(byRef[target], entry)
		}
	}
	serverCameras := make(map[string][]*Entry)
	for cameraID, serverID := range cameraServer {
		idx.cameraServer.put(cameraID, serverID)
		if entry, ok := idx.byUID.get(cameraID); ok {
			serverCameras[serverID] = append(serverCameras[serverID], entry)
		}
	}

	ordered := make([]*Entry, len(arena))
	for n := range arena {
		ordered[n] = &arena[n]
	}
	sort.Slice(ordered, func(a, b int) bool {
		return traversalLessPtr(ordered[a], ordered[b])
	})
	for _, entry := range ordered {
		idx.ordered.ReplaceOrInsert(entry)
	}

	for kind, entries := range byKind {
		sortEntriesByUID(entries)
		tree := newUIDTree()
		for _, entry := range entries {
			tree.ReplaceOrInsert(entry)
		}
		idx.byKind[kind] = tree
	}
	for parentID, entries := range children {
		// ADR-005: на верхнем уровне домена и в папках — по внешнему uid, внутри члена — по имени.
		if parent, ok := byUID[parentID]; ok && (parent.Kind == "folder" || parent.Kind == "domain") {
			sortEntriesByUID(entries)
		} else {
			sortEntriesByName(entries)
		}
		idx.children.put(parentID, entries)
	}
	for folderID, entries := range folderMembers {
		sortEntriesByUID(entries)
		idx.folderMembers.put(folderID, entries)
	}
	for serverID, entries := range serverCameras {
		sortEntriesByName(entries)
		idx.serverCameras.put(serverID, entries)
	}
	for archiveID, entries := range archiveCameras {
		sortEntriesByName(entries)
		idx.archiveCameras.put(archiveID, entries)
	}
	for cameraID, entries := range cameraDetectors {
		sortEntriesByName(entries)
		idx.cameraDetectors.put(cameraID, entries)
	}
	// B5: порядок члена по имени, затем по uid.
	for target, entries := range byRef {
		sortEntriesByName(entries)
		idx.byRef.put(target, entries)
	}
	return idx
}

// entry — запись по внешнему uid; указатель не менять: запись принадлежит индексу.
func (i *Index) entry(uid string) (*Entry, bool) {
	return i.byUID.get(uid)
}

// lookup — копия записи по внешнему uid без глубокого копирования свойств.
func (i *Index) lookup(uid string) (Entry, bool) {
	entry, ok := i.byUID.get(uid)
	if !ok {
		return Entry{}, false
	}
	return *entry, true
}

// DetectorAccessPoint возвращает точку доступа детектора из ListCameras для компилятора правил.
func (i *Index) DetectorAccessPoint(uid string) string {
	accessPoint, _ := i.detectorAP.get(uid)
	return accessPoint
}

// detectorsOf — детекторы камеры по имени.
func (i *Index) detectorsOf(cameraID string) []*Entry {
	entries, _ := i.cameraDetectors.get(cameraID)
	return entries
}

// childrenOf — дети записи в порядке ADR-005.
func (i *Index) childrenOf(parentID string) []*Entry {
	entries, _ := i.children.get(parentID)
	return entries
}

// kindEntries — записи вида по uid.
func (i *Index) kindEntries(kind string) []*Entry {
	return treeEntries(i.byKind[kind])
}

// kindLen — число записей вида.
func (i *Index) kindLen(kind string) int {
	if tree := i.byKind[kind]; tree != nil {
		return tree.Len()
	}
	return 0
}

// kindAll обходит записи вида по uid.
func (i *Index) kindAll(kind string) iter.Seq[*Entry] {
	return func(yield func(*Entry) bool) {
		if tree := i.byKind[kind]; tree != nil {
			tree.Ascend(yield)
		}
	}
}

// entryValues — независимая от индекса карта записей по значению: вход newIndex для путей,
// которые строят индекс заново.
func (i *Index) entryValues() map[string]Entry {
	values := make(map[string]Entry, i.byUID.len())
	for uid, entry := range i.byUID.all() {
		values[uid] = *entry
	}
	return values
}

func sortEntriesByUID(entries []*Entry) {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].UID < entries[j].UID
	})
}

// sortEntriesByName упорядочивает по строке «имя uid», как ключ name(group, u) эталона
// (../consolem/api/server.js:2792 на 590e3cc, сравнение строк ключа — :2558-2562). Сравнение «имя, затем uid»
// расходится с ним, когда одно имя — начало другого («A» и «A B»), и ломает курсор.
func sortEntriesByName(entries []*Entry) {
	if len(entries) < 2 {
		return
	}
	// Ключ считается один раз на запись: склейка строки в каждом сравнении — основная цена Build.
	keyed := make([]keyedEntry, len(entries))
	for n, entry := range entries {
		keyed[n] = keyedEntry{key: nameKey(*entry), entry: entry}
	}
	sort.Slice(keyed, func(i, j int) bool { return keyed[i].key < keyed[j].key })
	for n := range keyed {
		entries[n] = keyed[n].entry
	}
}

type keyedEntry struct {
	key   string
	entry *Entry
}

func nameKey(entry Entry) string {
	return entry.Name + " " + entry.UID
}

// B5: ссылки 0.1 — сервер размещения и хранилища камеры.
func entryReferences(entry Entry) []string {
	var refs []string
	add := func(uid string) {
		if uid != "" && !contains(refs, uid) {
			refs = append(refs, uid)
		}
	}
	serverID, _ := entry.Properties["serverId"].(string)
	add(serverID)
	archiveID, _ := entry.Properties["archiveId"].(string)
	add(archiveID)
	for _, extra := range ExtraArchivesOf(entry) {
		add(extra.ArchiveID)
	}
	return refs
}

// ServerEntries — uid камер сервера и их потомков (потоки, детекторы): записи, чья связь
// зависит от связи узла (Л-5).
func (i *Index) ServerEntries(serverID string) []string {
	cameras, _ := i.serverCameras.get(serverID)
	var out []string
	var walk func(entries []*Entry)
	walk = func(entries []*Entry) {
		for _, entry := range entries {
			out = append(out, entry.UID)
			walk(i.childrenOf(entry.UID))
		}
	}
	walk(cameras)
	return out
}
