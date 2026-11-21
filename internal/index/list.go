package index

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/romarus-top/configurator-backend/internal/kinds"
)

// Filter — параметры listUnits в разобранном виде.
type Filter struct {
	Q          string
	Fields     []string
	Kinds      []string
	Implements []string
	Statuses   []string
	DomainID   string
	ParentID   string
	ArchiveID  string
	ServerID   string
	FolderID   string
	Ref        string
	IDs        []string
	NoFolder   bool
	NoRecord   bool
	NoDetector string
}

// ListItem — объект страницы и имя поля, в котором найден q.
type ListItem struct {
	Entry Entry
	Match string
}

// ListPage — страница объектов. Total заполнен только при отсутствии отборов.
type ListPage struct {
	Items      []ListItem
	NextCursor string
	Total      *int
}

type listCandidate struct {
	entry *Entry
	key   string
}

var folderCapableKinds = func() map[string]bool {
	var catalog struct {
		Items []struct {
			Kind         string   `json:"kind"`
			Capabilities []string `json:"capabilities"`
		} `json:"items"`
	}
	if err := json.Unmarshal(kinds.Default().List(), &catalog); err != nil {
		panic(fmt.Sprintf("разобрать возможности видов: %v", err))
	}
	result := make(map[string]bool, len(catalog.Items))
	for _, kind := range catalog.Items {
		result[kind.Kind] = contains(kind.Capabilities, "folders")
	}
	return result
}()

// List возвращает страницу в порядке, определённом режимом отбора.
func (i *Index) List(f Filter, cursor string, limit int) (ListPage, error) {
	if f.IDs != nil {
		items := make([]ListItem, 0, len(f.IDs))
		for _, uid := range f.IDs {
			entry, ok := i.entry(uid)
			if ok && i.sees(uid) {
				items = append(items, ListItem{Entry: cloneEntry(*entry)})
			}
		}
		return ListPage{Items: items}, nil
	}
	if limit <= 0 {
		limit = 200
	}

	scope := listScope(f)
	after := ""
	if cursor != "" {
		key, err := DecodeCursor(scope, cursor)
		if err != nil {
			return ListPage{}, err
		}
		after = key
	}

	page := ListPage{Items: make([]ListItem, 0, limit)}
	lastKey := ""
	for _, candidate := range i.listCandidates(f) {
		if after != "" && candidate.key <= after {
			continue
		}
		if !i.sees(candidate.entry.UID) {
			continue
		}
		match, ok := i.matchListEntry(*candidate.entry, f)
		if !ok {
			continue
		}
		if len(page.Items) == limit {
			page.NextCursor = EncodeCursor(scope, lastKey)
			break
		}
		page.Items = append(page.Items, ListItem{Entry: cloneEntry(*candidate.entry), Match: match})
		lastKey = candidate.key
	}
	if !hasListFilter(f) {
		total := i.byUID.len()
		if i.visible != nil {
			total = 0
			for uid := range i.byUID.all() {
				if i.visible(uid) {
					total++
				}
			}
		}
		page.Total = &total
	}
	return page, nil
}

func listScope(f Filter) string {
	data, _ := json.Marshal(f)
	sum := sha256.Sum256(data)
	return "units:" + hex.EncodeToString(sum[:])
}

func hasListFilter(f Filter) bool {
	return f.Q != "" || len(f.Kinds) > 0 || len(f.Implements) > 0 || len(f.Statuses) > 0 ||
		f.DomainID != "" || f.ParentID != "" || f.ArchiveID != "" || f.ServerID != "" ||
		f.FolderID != "" || f.Ref != "" || f.NoFolder || f.NoRecord || activeNoDetector(f.NoDetector)
}

func hasScanFilter(f Filter) bool {
	return f.Q != "" || len(f.Statuses) > 0 || f.NoFolder || f.NoRecord || activeNoDetector(f.NoDetector)
}

func activeNoDetector(value string) bool {
	return value != "" && value != "false"
}

func (i *Index) listCandidates(f Filter) []listCandidate {
	if f.ParentID != "" || f.FolderID != "" || f.Ref != "" || f.ServerID != "" || f.ArchiveID != "" {
		return i.memberCandidates(f)
	}
	if len(f.Implements) > 0 && len(f.Kinds) == 0 && !hasScanFilter(f) {
		return i.kindCandidates(i.kindsForProfiles(f.Implements))
	}
	if len(f.Kinds) > 0 && f.DomainID != "" && len(f.Implements) == 0 && !hasScanFilter(f) {
		return i.kindCandidates(f.Kinds)
	}
	candidates := make([]listCandidate, 0, i.ordered.Len())
	i.ordered.Ascend(func(entry *Entry) bool {
		candidates = append(candidates, listCandidate{entry: entry, key: traversalKey(*entry)})
		return true
	})
	return candidates
}

func (i *Index) memberCandidates(f Filter) []listCandidate {
	var entries []*Entry
	byName := true
	switch {
	case f.ParentID != "":
		entries, _ = i.children.get(f.ParentID)
		if parent, ok := i.entry(f.ParentID); ok && (parent.Kind == "folder" || parent.Kind == "domain") {
			byName = false
		}
	case f.FolderID != "":
		entries, _ = i.folderMembers.get(f.FolderID)
		byName = false
	case f.Ref != "":
		entries, _ = i.byRef.get(f.Ref)
	case f.ServerID != "":
		entries, _ = i.serverCameras.get(f.ServerID)
	case f.ArchiveID != "":
		entries, _ = i.archiveCameras.get(f.ArchiveID)
	}
	candidates := make([]listCandidate, len(entries))
	for n, entry := range entries {
		key := entry.UID
		if byName {
			key = nameKey(*entry)
		}
		candidates[n] = listCandidate{entry: entry, key: key}
	}
	return candidates
}

func (i *Index) kindsForProfiles(profiles []string) []string {
	// Порядок видов не важен: kindCandidates сортирует записи порядком обхода.
	present := make([]string, 0, len(i.byKind))
	for kind, tree := range i.byKind {
		if tree.Len() > 0 {
			present = append(present, kind)
		}
	}
	sort.Strings(present)
	var selected []string
	for _, kind := range present {
		implemented := kinds.Implements(kind)
		for _, profile := range profiles {
			if contains(implemented, profile) {
				selected = append(selected, kind)
				break
			}
		}
	}
	return selected
}

func (i *Index) kindCandidates(selected []string) []listCandidate {
	seen := make(map[string]bool)
	var entries []*Entry
	for _, kind := range selected {
		if seen[kind] {
			continue
		}
		seen[kind] = true
		entries = append(entries, i.kindEntries(kind)...)
	}
	sort.Slice(entries, func(a, b int) bool {
		return traversalLessPtr(entries[a], entries[b])
	})
	candidates := make([]listCandidate, len(entries))
	for n, entry := range entries {
		candidates[n] = listCandidate{entry: entry, key: traversalKey(*entry)}
	}
	return candidates
}

// traversalKey — ключ курсора прохода: ранг вида (домен, сервер, остальное), затем uid.
// Ключ обязан расти вместе с порядком traversalLess, иначе продолжение по курсору
// повторит или пропустит строки на границе рангов.
func traversalKey(entry Entry) string {
	return fmt.Sprintf("%d:%s", traversalRank(entry), entry.UID)
}

func traversalRank(entry Entry) int {
	return kindRank(entry.Kind)
}

func kindRank(kind string) int {
	switch kind {
	case "domain":
		return 0
	case "server":
		return 1
	default:
		return 2
	}
}

func traversalLessPtr(a, b *Entry) bool {
	rankA, rankB := kindRank(a.Kind), kindRank(b.Kind)
	if rankA != rankB {
		return rankA < rankB
	}
	return a.UID < b.UID
}

func traversalLess(a, b Entry) bool {
	rankA, rankB := traversalRank(a), traversalRank(b)
	if rankA != rankB {
		return rankA < rankB
	}
	return a.UID < b.UID
}

func (i *Index) matchListEntry(entry Entry, f Filter) (string, bool) {
	if len(f.Kinds) > 0 && !contains(f.Kinds, entry.Kind) {
		return "", false
	}
	if len(f.Implements) > 0 && !matchesProfiles(entry.Kind, f.Implements) {
		return "", false
	}
	if f.DomainID != "" && entry.DomainID != f.DomainID {
		return "", false
	}
	if f.ParentID != "" && entry.ParentID != f.ParentID {
		return "", false
	}
	if f.FolderID != "" && !contains(entry.Folders, f.FolderID) {
		return "", false
	}
	if f.ServerID != "" {
		serverID, _ := i.cameraServer.get(entry.UID)
		if serverID != f.ServerID {
			return "", false
		}
	}
	if f.ArchiveID != "" && !contains(entry.Archives, f.ArchiveID) {
		return "", false
	}
	if f.Ref != "" && !contains(entryReferences(entry), f.Ref) {
		return "", false
	}
	if len(f.Statuses) > 0 && !matchesStatus(entry, f.Statuses) {
		return "", false
	}
	if f.NoFolder && !(entry.ParentID == "" && len(entry.Folders) == 0 && folderCapableKinds[entry.Kind]) {
		return "", false
	}
	if f.NoRecord && !(entry.Kind == "camera" && !hasRecording(entry)) {
		return "", false
	}
	if activeNoDetector(f.NoDetector) && !(entry.Kind == "camera" && withoutDetector(i.detectorsOf(entry.UID), f.NoDetector)) {
		return "", false
	}
	return searchEntry(entry, f.Q, f.Fields)
}

func matchesProfiles(kind string, profiles []string) bool {
	implemented := kinds.Implements(kind)
	for _, profile := range profiles {
		if contains(implemented, profile) {
			return true
		}
	}
	return false
}

func matchesStatus(entry Entry, statuses []string) bool {
	link := entry.Status.Link
	if link == "" {
		link = "unknown"
	}
	on := true
	if enabled, ok := entry.Properties["enabled"].(bool); ok && !enabled {
		on = false
	}
	licenseExceeded := false
	for _, status := range statuses {
		if status == link ||
			(status == "off" && !on) ||
			(status == "license" && on && licenseExceeded) ||
			(status == "nosignal" && on && !licenseExceeded && link == "offline") ||
			(status == "run" && on && !licenseExceeded && link != "offline") {
			return true
		}
	}
	return false
}

func hasRecording(entry Entry) bool {
	archiveID, _ := entry.Properties["archiveId"].(string)
	mode, _ := entry.Properties["recordMode"].(string)
	if archiveID != "" && activeRecordMode(mode) {
		return true
	}
	extra, _ := entry.Properties["extraArchives"].([]any)
	for _, value := range extra {
		binding, _ := value.(map[string]any)
		mode, _ := binding["recordMode"].(string)
		if activeRecordMode(mode) {
			return true
		}
	}
	return false
}

func activeRecordMode(mode string) bool {
	return mode != "" && mode != "none"
}

func withoutDetector(detectors []*Entry, code string) bool {
	for _, detector := range detectors {
		if code == "true" || detector.Properties["detectorKind"] == code {
			return false
		}
	}
	return true
}
