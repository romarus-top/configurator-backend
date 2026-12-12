package journal

import (
	"cmp"
	"container/heap"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"configurator-backend/internal/extid"
	"configurator-backend/internal/index"
	"configurator-backend/internal/ngp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

var (
	ErrIncomplete    = errors.New("журнал NGP прочитан не полностью")
	ErrInvalidCursor = errors.New("некорректный курсор журнала")
)

const cursorLifetime = 20 * time.Minute

// Filter задаёт базовые отборы журнала. From и To включены в интервал.
type Filter struct {
	Category string
	DeviceID string
	Source   string
	From     time.Time
	To       time.Time
	Language string `json:"-"`
}

type Page struct {
	Items         []Entry `json:"items"`
	NextCursor    string  `json:"nextCursor,omitempty"`
	Truncated     bool    `json:"truncated"`
	WithheldCount *int    `json:"withheldCount,omitempty"`
}

type EventReader interface {
	ReadEvents(context.Context, ngp.EventQuery, func(ngp.EventPortion) error) error
}

type IndexSource interface {
	Index(context.Context, ngp.Session) (*index.Index, error)
}

// Reader читает журнал с токеном пользователя в контексте Sessions.Do.
type Reader struct {
	Events EventReader
	Index  IndexSource
}

type cursorMark struct {
	List string    `json:"list"`
	F    string    `json:"f"`
	At   time.Time `json:"at"`
	ID   string    `json:"id"`
	Exp  int64     `json:"exp"`
}

// Page проверяет весь поток перед выдачей, сохраняя только нужные для страницы записи.
func (r Reader) Page(ctx context.Context, sess ngp.Session, filter Filter, cursor string, limit int) (Page, error) {
	if limit < 1 || limit > 1000 {
		return Page{}, fmt.Errorf("limit — целое от 1 до 1000")
	}
	now := time.Now()
	filter.From, filter.To = filter.From.UTC(), filter.To.UTC()
	raw, _ := json.Marshal(filter)
	scope := fmt.Sprintf("%x", sha256.Sum256(raw))
	var after cursorMark
	if cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || json.Unmarshal(data, &after) != nil || after.List != "journal" ||
			after.F != scope || after.At.IsZero() || after.ID == "" || after.Exp <= now.Unix() {
			return Page{}, ErrInvalidCursor
		}
	}

	page := Page{Items: make([]Entry, 0, limit+1)}
	var runs entryHeap
	collect := func(entries []Entry) {
		runs = append(runs, entries)
		// Сжимаем порции, чтобы чтение страницы не удерживало всю историю.
		if len(runs) == 8 {
			page.Items = mergePage(ctx, runs, page.Items[:0], limit+1)
			runs = entryHeap{slices.Clone(page.Items)}
		}
	}
	idx, err := r.read(ctx, sess, filter, after, collect)
	if err != nil {
		return Page{}, err
	}
	page.Items = mergePage(ctx, runs, page.Items[:0], limit+1)
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	if len(page.Items) > limit {
		page.Truncated = true
		page.Items = page.Items[:limit]
		last := page.Items[limit-1]
		mark := cursorMark{List: "journal", F: scope, At: last.At, ID: last.ID, Exp: now.Add(cursorLifetime).Unix()}
		data, _ := json.Marshal(mark)
		page.NextCursor = base64.RawURLEncoding.EncodeToString(data)
	}
	if seesAllCameras(idx) {
		zero := 0
		page.WithheldCount = &zero
	}
	return page, nil
}

// Stream выдаёт записи в том же порядке, что Page. До выдачи проверяет полноту
// потока. NGP не называет узел в порции и не задаёт общий порядок их прихода.
func (r Reader) Stream(ctx context.Context, sess ngp.Session, filter Filter, emit func(Entry) error) error {
	var runs entryHeap
	_, err := r.read(ctx, sess, filter, cursorMark{}, func(entries []Entry) {
		runs = append(runs, entries)
	})
	if err != nil {
		return err
	}
	return mergeEntries(ctx, runs, emit)
}

func (r Reader) read(ctx context.Context, sess ngp.Session, filter Filter, after cursorMark, collect func([]Entry)) (*index.Index, error) {
	idx, err := r.Index.Index(ctx, sess)
	if err != nil {
		return nil, err
	}
	shared := idx.Shared()
	before := nodeLinks(shared)
	selection := selectDevice(idx, before, filter.DeviceID)
	query := eventQuery(filter, after, before, selection.subjects)
	if len(query.Nodes) == 0 || !query.From.Before(query.Until) || selection.skip {
		return idx, nil
	}

	project := ProjectCtx{
		DeviceID: func(ap string) string { return journalObject(idx, ap).UID },
		Language: filter.Language,
	}
	key := Entry{At: after.At, ID: after.ID}
	received := false
	err = r.Events.ReadEvents(ctx, query, func(portion ngp.EventPortion) error {
		received = true
		for _, ap := range portion.UnreachableSubjects {
			if linkOfAP(idx, before, ap) == "online" {
				return ErrIncomplete
			}
		}
		var entries []Entry
		for _, ev := range portion.Items {
			entry, ok := Project(ev, project)
			if !ok || (!after.At.IsZero() && !Less(key, entry)) ||
				(!filter.From.IsZero() && entry.OccurredAt.Before(filter.From)) ||
				(!filter.To.IsZero() && entry.OccurredAt.After(filter.To)) ||
				(filter.Category != "" && entry.Category != filter.Category) ||
				(filter.Source != "" && entry.Source != filter.Source) ||
				!selection.matches(entry, ev.GetSubjects()) ||
				(idx != shared && !visibleEntry(idx, entry)) {
				continue
			}
			entries = append(entries, entry)
		}
		if len(entries) != 0 {
			sort.Slice(entries, func(i, j int) bool { return Less(entries[i], entries[j]) })
			collect(entries)
		}
		return ctx.Err()
	})
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case received, status.Code(err) == codes.Unavailable:
			return nil, ErrIncomplete
		default:
			return nil, err
		}
	}
	final, err := r.Index.Index(ctx, sess)
	if err != nil {
		return nil, err
	}
	if !maps.Equal(before, nodeLinks(final.Shared())) {
		return nil, ErrIncomplete
	}
	return idx, nil
}

func eventQuery(filter Filter, after cursorMark, nodes map[string]journalNode, subjects []string) ngp.EventQuery {
	q := ngp.EventQuery{From: filter.From, Until: filter.To, Subjects: subjects}
	// ReadEvents требует обе границы. По умолчанию берём всю хранимую историю.
	if q.From.IsZero() {
		q.From = time.Date(1400, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if q.Until.IsZero() {
		q.Until = time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)
	} else {
		q.Until = q.Until.Add(time.Microsecond)
	}
	if !after.At.IsZero() {
		cursorEnd := after.At.Add(time.Microsecond)
		if cursorEnd.Before(q.Until) {
			q.Until = cursorEnd
		}
	}
	for _, node := range nodes {
		if node.link == "online" {
			q.Nodes = append(q.Nodes, node.name)
		}
	}
	slices.Sort(q.Nodes)
	return q
}

type journalNode struct {
	name, ap, link string
}

func nodeLinks(idx *index.Index) map[string]journalNode {
	result := map[string]journalNode{}
	roots, _ := idx.Children("archives", "", "", 0)
	for _, domain := range roots.Items {
		children, _ := idx.Children("archives", domain.UID, "", 0)
		for _, node := range children.Items {
			if node.Kind == "server" {
				result[node.UID] = journalNode{index.NodeNameOf(node), node.NGPUID, node.Status.Link}
			}
		}
	}
	return result
}

func journalObject(idx *index.Index, ap string) index.Entry {
	// У камеры и основного потока одинаковая AP, приоритет у камеры.
	if entry, ok := idx.ByNGP(ap); ok {
		return entry
	}
	if entry, ok := idx.ByComponent(ap); ok {
		return entry
	}
	if storage, ok := idx.StorageByAccessPoint(ap); ok {
		entry, _ := idx.Shared().Get(storage.UID)
		return entry
	}
	return index.Entry{}
}

func linkOfEntry(idx *index.Index, nodes map[string]journalNode, entry index.Entry) string {
	for entry.UID != "" {
		if entry.Kind == "server" {
			return cmp.Or(nodes[entry.UID].link, "unknown")
		}
		if server, _ := entry.Properties["serverId"].(string); server != "" {
			return cmp.Or(nodes[server].link, "unknown")
		}
		entry, _ = idx.Shared().Get(entry.ParentID)
	}
	return ""
}

func linkOfAP(idx *index.Index, nodes map[string]journalNode, ap string) string {
	for _, node := range nodes {
		if ap == node.ap || ap == node.name {
			return node.link
		}
	}
	return linkOfEntry(idx, nodes, journalObject(idx, ap))
}

func visibleEntry(idx *index.Index, entry Entry) bool {
	if !visibleID(idx, entry.DeviceID) || !visibleID(idx, entry.CameraID) {
		return false
	}
	// У событий камеры, выпущенных детектором, видимость исходного
	// объекта проверяем по AP даже после проекции DeviceID на камеру.
	if entry.DeviceID == entry.CameraID && entry.CameraID != "" && entry.AccessPoint != entry.CameraAccessPoint {
		return visibleID(idx, journalObject(idx, entry.AccessPoint).UID)
	}
	return true
}

func visibleID(idx *index.Index, id string) bool {
	if id == "" {
		return true
	}
	_, err := idx.Get(id)
	return err == nil
}

func seesAllCameras(idx *index.Index) bool {
	shared := idx.Shared()
	if shared == idx {
		return true
	}
	var visibleCameras func(string) bool
	visibleCameras = func(parentID string) bool {
		children, _ := shared.Children("servers", parentID, "", 0)
		for _, child := range children.Items {
			switch child.Kind {
			case "domain", "server", "unalloc":
				if !visibleCameras(child.UID) {
					return false
				}
			case "camera":
				if !visibleID(idx, child.UID) {
					return false
				}
			}
		}
		return true
	}
	return visibleCameras("")
}

type deviceSelection struct {
	id       string
	ids      map[string]bool
	subjects []string
	skip     bool
}

func selectDevice(idx *index.Index, nodes map[string]journalNode, id string) deviceSelection {
	s := deviceSelection{id: id}
	if id == "" {
		return s
	}
	root, err := idx.Get(id)
	if err != nil {
		// Снятый объект можно найти по исторической AP записи. Скрытый
		// объект остаётся в индексе и не должен участвовать в отборе.
		s.skip = idx.Has(id)
		return s
	}

	s.ids = map[string]bool{}
	subjects := map[string]bool{}
	var add func(index.Entry)
	add = func(entry index.Entry) {
		if entry.UID == "" || s.ids[entry.UID] {
			return
		}
		s.ids[entry.UID] = true
		if link := linkOfEntry(idx, nodes, entry); link != "" && link != "online" {
			return
		}
		for _, ap := range [...]string{
			entry.NGPUID, entry.ArchiveAccessPoint, entry.TelemetryAccessPoint, idx.DetectorAccessPoint(entry.UID),
		} {
			if ap != "" {
				subjects[ap] = true
			}
		}
		// List включает потоки, которые раскладка дерева скрывает.
		children, _ := idx.List(index.Filter{ParentID: entry.UID}, "", 1000)
		for {
			for _, child := range children.Items {
				add(child.Entry)
			}
			if children.NextCursor == "" {
				break
			}
			children, _ = idx.List(index.Filter{ParentID: entry.UID}, children.NextCursor, 1000)
		}
		if entry.Kind == "server" {
			cameras, _ := idx.Children("servers", entry.UID, "", 0)
			for _, cam := range cameras.Items {
				add(cam)
			}
		}
	}
	add(root)
	if cameraID, _ := root.Properties["cameraId"].(string); cameraID != "" {
		if camera, err := idx.Get(cameraID); err == nil {
			add(camera)
		}
	}
	// Прямая связь детектора или потока с камерой хранится в ParentID.
	if parent, err := idx.Get(root.ParentID); err == nil && parent.Kind == "camera" {
		add(parent)
	}
	s.subjects = slices.Sorted(maps.Keys(subjects))
	s.skip = len(s.subjects) == 0
	return s
}

func (s deviceSelection) matches(entry Entry, subjects []string) bool {
	if s.id == "" {
		return true
	}
	if s.ids == nil {
		for _, ap := range [...]string{entry.AccessPoint, entry.CameraAccessPoint} {
			if ap != "" && s.id == extid.FromNGP(ap) {
				return true
			}
		}
		return false
	}
	return s.ids[entry.DeviceID] || s.ids[entry.CameraID] || slices.ContainsFunc(subjects, func(ap string) bool {
		_, found := slices.BinarySearch(s.subjects, ap)
		return found
	})
}

// Порции — отсортированные ряды. Куча держит их головы, а одинаковые ID
// пропускаются после самой свежей записи с этим ID.
type entryHeap [][]Entry

func (h entryHeap) Len() int           { return len(h) }
func (h entryHeap) Less(i, j int) bool { return Less(h[i][0], h[j][0]) }
func (h entryHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *entryHeap) Push(x any)        { *h = append(*h, x.([]Entry)) }
func (h *entryHeap) Pop() any {
	last := len(*h) - 1
	run := (*h)[last]
	(*h)[last] = nil
	*h = (*h)[:last]
	return run
}

func mergeEntries(ctx context.Context, runs entryHeap, emit func(Entry) error) error {
	heap.Init(&runs)
	seen := make(map[string]bool)
	for runs.Len() != 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := runs[0][0]
		runs[0] = runs[0][1:]
		if len(runs[0]) == 0 {
			// Удаляем голову до восстановления порядка кучи.
			runs.Swap(0, runs.Len()-1)
			runs.Pop()
		}
		if runs.Len() > 0 {
			heap.Fix(&runs, 0)
		}
		if !seen[entry.ID] {
			seen[entry.ID] = true
			if err := emit(entry); err != nil {
				return err
			}
		}
	}
	return nil
}

func mergePage(ctx context.Context, runs entryHeap, dst []Entry, limit int) []Entry {
	if len(runs) == 0 {
		return dst
	}
	_ = mergeEntries(ctx, runs, func(entry Entry) error {
		dst = append(dst, entry)
		if len(dst) == limit {
			return errPageFull
		}
		return nil
	})
	return dst
}

var errPageFull = errors.New("страница заполнена")
