package index

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// TreePage — страница детей узла дерева. ParentCount заполнен только при заданном родителе.
type TreePage struct {
	Items       []Entry
	NextCursor  string
	ParentCount *int
}

// Path — цепочки от домена до объекта в выбранной раскладке.
type Path struct {
	ID     string
	Chains [][]Entry
}

type treeRow struct {
	key   string
	entry *Entry
}

// Children возвращает страницу детей в порядке, предвычисленном индексом.
func (i *Index) Children(layout, parentID, cursor string, limit int) (TreePage, error) {
	if !validTreeLayout(layout) {
		return TreePage{}, fmt.Errorf("%w: %s", ErrBadLayout, layout)
	}
	rows, ok := i.treeRows(layout, parentID)
	if !ok {
		return TreePage{}, fmt.Errorf("%w: %s", ErrNotFound, parentID)
	}
	scope := "tree:" + layout + ":" + parentID
	after := ""
	if cursor != "" {
		var err error
		after, err = DecodeCursor(scope, cursor)
		if err != nil {
			return TreePage{}, err
		}
	}
	start := sort.Search(len(rows), func(n int) bool { return rows[n].key > after })
	end := start + limit
	if limit <= 0 || end > len(rows) {
		end = len(rows)
	}
	page := TreePage{Items: make([]Entry, 0, end-start)}
	for _, row := range rows[start:end] {
		page.Items = append(page.Items, cloneEntry(*row.entry))
	}
	if parentID != "" {
		count := len(rows)
		page.ParentCount = &count
	}
	if end < len(rows) {
		page.NextCursor = EncodeCursor(scope, rows[end-1].key)
	}
	return page, nil
}

// Paths возвращает цепочки для существующих идентификаторов в порядке запроса.
func (i *Index) Paths(layout string, ids []string) []Path {
	if !validTreeLayout(layout) {
		return nil
	}
	var paths []Path
	for _, id := range ids {
		entry, ok := i.lookup(id)
		if !ok || !i.sees(id) {
			continue
		}
		chains := i.treeChains(layout, entry)
		if len(chains) == 0 {
			continue
		}
		paths = append(paths, Path{ID: id, Chains: chains})
	}
	return paths
}

func validTreeLayout(layout string) bool {
	switch layout {
	case "folders", "servers", "archives", "detectors":
		return true
	default:
		return false
	}
}

// treeHiddenKinds — виды, которых нет ни в одной раскладке вместе с поддеревом: hide {implements:
// vms.stream/1} у всех раскладок internal/kinds/data/kinds.json (контракт 0.26.0, layoutVisible —
// ../consolem/api/BACKEND.md:427-428). Поток — ребёнок камеры по parentId, поэтому без отбора он
// попал бы под камеру в folders, servers и archives.
var treeHiddenKinds = map[string]bool{"stream": true}

// HasVisibleChild — есть ли у объекта uid видимый ребёнок в раскладке layout. Ищет до первого
// видимого ребёнка, как эталон (../consolem/api/server.js:2970-2971 на 564ba43, layoutHasKids):
// Unit.hasChildren в GET /units не обходит поддерево (план 1.3а, Р-1).
func (i *Index) HasVisibleChild(layout, uid string) bool {
	if !validTreeLayout(layout) {
		return false
	}
	rows, _ := i.treeRowsAll(layout, uid)
	for _, row := range rows {
		if !treeHiddenKinds[row.entry.Kind] && i.sees(row.entry.UID) {
			return true
		}
	}
	return false
}

func (i *Index) treeRows(layout, parentID string) ([]treeRow, bool) {
	rows, ok := i.treeRowsAll(layout, parentID)
	visible := rows[:0:0]
	for _, row := range rows {
		if !treeHiddenKinds[row.entry.Kind] && i.sees(row.entry.UID) {
			visible = append(visible, row)
		}
	}
	return visible, ok
}

func (i *Index) treeRowsAll(layout, parentID string) ([]treeRow, bool) {
	if parentID == "" {
		return treeRowsByUID(1, i.kindEntries("domain")), true
	}
	if domainID, ok := strings.CutPrefix(parentID, "unalloc:"); ok {
		domain, exists := i.lookup(domainID)
		if !exists || domain.Kind != "domain" {
			return nil, false
		}
		var rows []treeRow
		for server := range i.kindAll("server") {
			if server.DomainID == domainID && !allocatedServer(*server) {
				rows = append(rows, treeRow{key: treeUIDKey(1, server.UID), entry: server})
			}
		}
		return rows, true
	}
	parent, ok := i.lookup(parentID)
	if !ok || !i.sees(parentID) {
		return nil, false
	}
	switch parent.Kind {
	case "domain":
		return i.domainRows(layout, parent), true
	case "server":
		if layout == "archives" {
			var rows []treeRow
			for _, archive := range i.childrenOf(parentID) {
				if archive.Kind == "archive.local" {
					rows = append(rows, treeRow{key: treeNameKey(*archive), entry: archive})
				}
			}
			return rows, true
		}
		var rows []treeRow
		cameras, _ := i.serverCameras.get(parentID)
		for _, camera := range cameras {
			if layout != "detectors" || len(i.detectorsOf(camera.UID)) > 0 {
				rows = append(rows, treeRow{key: treeNameKey(*camera), entry: camera})
			}
		}
		return rows, true
	case "folder":
		rows := treeRowsByUID(1, i.childrenOf(parentID))
		members, _ := i.folderMembers.get(parentID)
		for _, member := range members {
			if layout != "detectors" || member.Kind == "camera" {
				rows = append(rows, treeRow{key: treeUIDKey(2, member.UID), entry: member})
			}
		}
		return rows, true
	case "archive.local":
		var rows []treeRow
		for _, volume := range i.childrenOf(parentID) {
			if volume.Kind == "volume" {
				rows = append(rows, treeRow{key: treeNameKey(*volume), entry: volume})
			}
		}
		return rows, true
	case "volume":
		return nil, true
	default:
		children := i.childrenOf(parentID)
		if layout == "detectors" && parent.Kind == "camera" {
			children = i.detectorsOf(parentID)
		}
		rows := make([]treeRow, 0, len(children))
		for _, child := range children {
			if layout != "detectors" || child.Kind == "det" {
				rows = append(rows, treeRow{key: treeNameKey(*child), entry: child})
			}
		}
		return rows, true
	}
}

func (i *Index) domainRows(layout string, domain Entry) []treeRow {
	if layout == "folders" {
		var rows []treeRow
		for folder := range i.kindAll("folder") {
			if folder.DomainID == domain.UID && folder.ParentID == "" {
				rows = append(rows, treeRow{key: treeUIDKey(1, folder.UID), entry: folder})
			}
		}
		return rows
	}
	var rows []treeRow
	free := false
	for server := range i.kindAll("server") {
		if server.DomainID != domain.UID {
			continue
		}
		if allocatedServer(*server) {
			rows = append(rows, treeRow{key: treeUIDKey(1, server.UID), entry: server})
		} else {
			free = true
		}
	}
	if layout == "servers" && free {
		rows = append(rows, treeRow{key: "2", entry: &Entry{
			UID:        "unalloc:" + domain.UID,
			Kind:       "unalloc",
			Name:       "Нераспределённые серверы",
			ParentID:   domain.UID,
			DomainID:   domain.UID,
			Properties: map[string]any{},
		}})
	}
	if layout == "archives" {
		for archive := range i.kindAll("archive.local") {
			if archive.DomainID == domain.UID && archive.ParentID == "" {
				rows = append(rows, treeRow{key: treeUIDKey(3, archive.UID), entry: archive})
			}
		}
	}
	if layout == "servers" {
		for camera := range i.kindAll("camera") {
			_, hasServer := i.cameraServer.get(camera.UID)
			if camera.DomainID == domain.UID && !hasServer {
				rows = append(rows, treeRow{key: treeUIDKey(4, camera.UID), entry: camera})
			}
		}
	}
	return rows
}

func treeRowsByUID(group int, entries []*Entry) []treeRow {
	rows := make([]treeRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, treeRow{key: treeUIDKey(group, entry.UID), entry: entry})
	}
	return rows
}

func treeUIDKey(group int, uid string) string {
	return strconv.Itoa(group) + ":" + uid
}

func treeNameKey(entry Entry) string {
	return "1:" + nameKey(entry)
}

func allocatedServer(entry Entry) bool {
	allocated, _ := entry.Properties["allocated"].(bool)
	return allocated
}

func (i *Index) treeChains(layout string, entry Entry) [][]Entry {
	line, top, rooted := i.upChain(entry)
	if rooted || top.Kind == "folder" || top.Kind == "server" || top.Kind == "archive.local" {
		return [][]Entry{i.rootedChain(line, top, rooted)}
	}
	plain := i.rootedChain(line, top, false)
	switch layout {
	case "folders":
		if len(top.Folders) == 0 {
			return [][]Entry{plain}
		}
		chains := make([][]Entry, 0, len(top.Folders))
		for _, folderID := range top.Folders {
			folder, ok := i.lookup(folderID)
			if !ok {
				continue
			}
			chains = append(chains, i.chainFrom(folder)...)
		}
		if len(chains) == 0 {
			return [][]Entry{plain}
		}
		for n := range chains {
			chains[n] = append(chains[n], line...)
		}
		return chains
	case "archives":
		if len(top.Archives) == 0 {
			return [][]Entry{plain}
		}
		chains := make([][]Entry, 0, len(top.Archives))
		for _, archiveID := range top.Archives {
			archive, ok := i.lookup(archiveID)
			if !ok || archive.Kind != "archive.local" {
				continue
			}
			chains = append(chains, i.chainFrom(archive)...)
		}
		if len(chains) == 0 {
			return [][]Entry{plain}
		}
		for n := range chains {
			chains[n] = append(chains[n], line...)
		}
		return chains
	default:
		serverID, _ := i.cameraServer.get(top.UID)
		server, ok := i.lookup(serverID)
		if !ok {
			return [][]Entry{plain}
		}
		chains := i.chainFrom(server)
		for n := range chains {
			chains[n] = append(chains[n], line...)
		}
		return chains
	}
}

func (i *Index) chainFrom(entry Entry) [][]Entry {
	line, top, rooted := i.upChain(entry)
	return [][]Entry{i.rootedChain(line, top, rooted)}
}

func (i *Index) upChain(entry Entry) ([]Entry, Entry, bool) {
	var line []Entry
	seen := map[string]bool{}
	top := entry
	for {
		line = append([]Entry{cloneEntry(top)}, line...)
		seen[top.UID] = true
		parent, ok := i.lookup(top.ParentID)
		if top.ParentID == "" || !ok || seen[parent.UID] {
			break
		}
		top = parent
	}
	return line, top, top.Kind == "domain"
}

func (i *Index) rootedChain(line []Entry, top Entry, rooted bool) []Entry {
	if rooted {
		return line
	}
	domain, ok := i.lookup(top.DomainID)
	if !ok || domain.Kind != "domain" {
		return line
	}
	chain := make([]Entry, 0, len(line)+1)
	chain = append(chain, cloneEntry(domain))
	return append(chain, line...)
}
