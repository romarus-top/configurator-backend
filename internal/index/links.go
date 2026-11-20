package index

import "sort"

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
		byUID:           byUID,
		byKind:          make(map[string][]Entry),
		children:        make(map[string][]Entry),
		folderMembers:   make(map[string][]Entry),
		serverCameras:   make(map[string][]Entry),
		archiveCameras:  make(map[string][]Entry),
		cameraDetectors: make(map[string][]Entry),
		cameraServer:    cameraServer,
		dangling:        dangling,
		byNGP:           make(map[string]string, len(byUID)),
		summary:         newSummaryCache(),
	}
	for _, entry := range byUID {
		idx.byNGP[entry.NGPUID] = entry.UID
		idx.byKind[entry.Kind] = append(idx.byKind[entry.Kind], entry)
		idx.children[entry.ParentID] = append(idx.children[entry.ParentID], entry)
		for _, folderID := range entry.Folders {
			idx.folderMembers[folderID] = append(idx.folderMembers[folderID], entry)
		}
		for _, archiveID := range entry.Archives {
			idx.archiveCameras[archiveID] = append(idx.archiveCameras[archiveID], entry)
		}
		if entry.Kind == "det" && entry.ParentID != "" {
			idx.cameraDetectors[entry.ParentID] = append(idx.cameraDetectors[entry.ParentID], entry)
		}
	}
	for cameraID, serverID := range cameraServer {
		idx.serverCameras[serverID] = append(idx.serverCameras[serverID], byUID[cameraID])
	}

	// B5: ссылки свойств и общий порядок обхода для List.
	idx.byRef = make(map[string][]Entry)
	for _, entry := range byUID {
		idx.ordered = append(idx.ordered, entry)
		for _, target := range entryReferences(entry) {
			idx.byRef[target] = append(idx.byRef[target], entry)
		}
	}
	sort.Slice(idx.ordered, func(a, b int) bool {
		return traversalLess(idx.ordered[a], idx.ordered[b])
	})

	for kind := range idx.byKind {
		sortEntriesByUID(idx.byKind[kind])
	}
	for parentID := range idx.children {
		// ADR-005: на верхнем уровне домена и в папках — по внешнему uid, внутри члена — по имени.
		if parent, ok := byUID[parentID]; ok && (parent.Kind == "folder" || parent.Kind == "domain") {
			sortEntriesByUID(idx.children[parentID])
		} else {
			sortEntriesByName(idx.children[parentID])
		}
	}
	for folderID := range idx.folderMembers {
		sortEntriesByUID(idx.folderMembers[folderID])
	}
	for serverID := range idx.serverCameras {
		sortEntriesByName(idx.serverCameras[serverID])
	}
	for archiveID := range idx.archiveCameras {
		sortEntriesByName(idx.archiveCameras[archiveID])
	}
	for cameraID := range idx.cameraDetectors {
		sortEntriesByName(idx.cameraDetectors[cameraID])
	}

	// B5: порядок члена по имени, затем по uid.
	for target := range idx.byRef {
		sortEntriesByName(idx.byRef[target])
	}
	return idx
}

func sortEntriesByUID(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].UID < entries[j].UID
	})
}

// sortEntriesByName упорядочивает по строке «имя uid», как ключ name(group, u) эталона
// (../consolem/api/server.js:2660 на 590e3cc, сравнение строк ключа — :2558-2562). Сравнение «имя, затем uid»
// расходится с ним, когда одно имя — начало другого («A» и «A B»), и ломает курсор.
func sortEntriesByName(entries []Entry) {
	sort.Slice(entries, func(i, j int) bool {
		return nameKey(entries[i]) < nameKey(entries[j])
	})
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
	extra, _ := entry.Properties["extraArchives"].([]any)
	for _, value := range extra {
		binding, _ := value.(map[string]any)
		archiveID, _ := binding["archiveId"].(string)
		add(archiveID)
	}
	return refs
}
