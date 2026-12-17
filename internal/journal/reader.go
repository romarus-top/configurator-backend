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
	"sync"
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

type SourceUnavailable struct {
	What   string `json:"what"`
	ID     string `json:"id"`
	Reason string `json:"reason,omitempty"`
}

type Page struct {
	Items         []Entry             `json:"items"`
	NextCursor    string              `json:"nextCursor,omitempty"`
	Truncated     bool                `json:"truncated"`
	WithheldCount *int                `json:"withheldCount,omitempty"`
	Unavailable   []SourceUnavailable `json:"unavailable,omitempty"`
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

// Page читает узлы до limit + 1 записи отбора и сверяет связь узлов до выдачи
// (ADR-034, пп. 1 и 5).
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

	plan, err := r.plan(ctx, sess, filter, after)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: make([]Entry, 0, limit+1)}
	if !plan.empty {
		if len(plan.query.Subjects) == 0 {
			page.Items, err = r.newest(ctx, plan, limit+1)
		} else {
			page.Items, err = r.newestOfAll(ctx, plan, limit+1)
		}
		if err == nil {
			err = plan.finish(ctx, r.Index, sess)
		}
		if err != nil {
			return Page{}, err
		}
	}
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
	if seesAllCameras(plan.idx) {
		zero := 0
		page.WithheldCount = &zero
	}
	page.Unavailable = plan.unavailable()
	return page, nil
}

// newest набирает n самых новых записей по мере чтения и останавливает узлы.
func (r Reader) newest(ctx context.Context, plan readPlan, n int) ([]Entry, error) {
	items := make([]Entry, 0, n)
	seen := make(map[string]bool, n)
	err := r.merge(ctx, plan, func(entry Entry) error {
		if seen[entry.ID] {
			return nil
		}
		seen[entry.ID] = true
		if items = append(items, entry); len(items) == n {
			return errPageFull
		}
		return nil
	})
	if err != nil && !errors.Is(err, errPageFull) {
		return nil, err
	}
	// Запись, вставленная во время чтения, приходит позже соседей: курсор
	// требует порядка Less.
	sort.Slice(items, func(i, j int) bool { return Less(items[i], items[j]) })
	return items, nil
}

// newestOfAll читает отбор по AP до конца. К названному узлу NGP добавляет
// узлы этих AP, порции разных узлов не различить, и остановка раньше конца
// потеряла бы записи (NGP: ../ngp.axxon/BL/NativeBL/EventHistoryService.cpp:342-381).
func (r Reader) newestOfAll(ctx context.Context, plan readPlan, n int) ([]Entry, error) {
	items := make([]Entry, 0, n)
	var runs entryHeap
	err := plan.read(ctx, r.Events, plan.query, func(entries []Entry) error {
		runs = append(runs, entries)
		// Сжимаем порции, чтобы чтение страницы не удерживало всю историю.
		if len(runs) == 8 {
			items = mergePage(ctx, runs, items[:0], n)
			runs = entryHeap{slices.Clone(items)}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mergePage(ctx, runs, items[:0], n), nil
}

// Stream выдаёт записи в том же порядке, что Page, по мере чтения. NGP не
// называет узел в порции, поэтому Stream читает каждый онлайн-узел своим
// вызовом: порции одного узла идут по убыванию времени (ADR-034, п. 1), и
// запись узла можно выдать, как только все узлы подтвердили, что более
// свежих записей у них нет. Память — порция на узел, а не весь отбор.
// Ошибка полноты после первой выданной записи тоже возвращается: CSV
// тогда обрывается без завершающего фрагмента (В-162). Отбор по AP
// выдаёт streamSorted. Если передан onPlan, он получает список недоступных
// источников до чтения, в том числе при пустом отборе.
func (r Reader) Stream(ctx context.Context, sess ngp.Session, filter Filter,
	onPlan func([]SourceUnavailable), emit func(Entry) error) error {
	plan, err := r.plan(ctx, sess, filter, cursorMark{})
	if err != nil {
		return err
	}
	if onPlan != nil {
		onPlan(plan.unavailable())
	}
	if plan.empty {
		return nil
	}
	if len(plan.query.Subjects) != 0 {
		return r.streamSorted(ctx, sess, plan, emit)
	}
	if err := r.merge(ctx, plan, emit); err != nil {
		return err
	}
	return plan.finish(ctx, r.Index, sess)
}

// streamSorted читает отбор по AP целиком и выдаёт его после проверки полноты:
// порции разных узлов в нём не различить (см. newestOfAll). Весь отбор лежит в памяти.
func (r Reader) streamSorted(ctx context.Context, sess ngp.Session, plan readPlan, emit func(Entry) error) error {
	var runs entryHeap
	if err := plan.read(ctx, r.Events, plan.query, func(entries []Entry) error {
		runs = append(runs, entries)
		return nil
	}); err != nil {
		return err
	}
	if err := plan.finish(ctx, r.Index, sess); err != nil {
		return err
	}
	return mergeEntries(ctx, runs, emit)
}

// merge читает каждый узел своим вызовом и сливает ряды. Ошибка emit
// останавливает чтение всех узлов.
func (r Reader) merge(ctx context.Context, plan readPlan, emit func(Entry) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	var wg sync.WaitGroup
	defer func() {
		cancel(nil)
		wg.Wait()
	}()
	runs := make(streamHeap, 0, len(plan.query.Nodes))
	for _, node := range plan.query.Nodes {
		run := &streamRun{batches: make(chan []Entry, 2)}
		runs = append(runs, run)
		query := plan.query
		query.Nodes = []string{node}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(run.batches)
			send := func(batch []Entry) error {
				select {
				case run.batches <- batch:
					return nil
				case <-ctx.Done():
					return context.Cause(ctx)
				}
			}
			// held — записи с временем последней порции: следующая порция
			// узла может принести запись того же времени с большим ID.
			var held []Entry
			run.err = plan.read(ctx, r.Events, query, func(entries []Entry) error {
				held = mergeSorted(held, entries)
				bound := entries[len(entries)-1].At
				ready := 0
				for ready < len(held) && held[ready].At.After(bound) {
					ready++
				}
				if ready == 0 {
					return nil
				}
				batch := held[:ready:ready]
				held = slices.Clone(held[ready:])
				return send(batch)
			})
			if run.err == nil && len(held) != 0 {
				run.err = send(held)
			}
			if run.err != nil {
				cancel(run.err)
			}
		}()
	}

	for _, run := range runs {
		if err := run.next(ctx); err != nil {
			return err
		}
	}
	runs = slices.DeleteFunc(runs, func(run *streamRun) bool { return len(run.batch) == 0 })
	heap.Init(&runs)
	var last Entry
	for runs.Len() != 0 {
		run := runs[0]
		entry := run.batch[0]
		run.batch = run.batch[1:]
		// Повтор записи имеет то же (at, id) и в общем порядке стоит рядом.
		if entry.ID != last.ID || !entry.At.Equal(last.At) {
			if err := emit(entry); err != nil {
				return err
			}
			last = entry
		}
		if err := run.next(ctx); err != nil {
			return err
		}
		if len(run.batch) == 0 {
			heap.Pop(&runs)
		} else {
			heap.Fix(&runs, 0)
		}
	}
	return nil
}

// streamRun — ряд записей одного узла: текущая пачка и канал следующих.
type streamRun struct {
	batch   []Entry
	batches chan []Entry
	err     error
}

// next дочитывает пачку, если текущая кончилась. Пустая пачка после
// закрытия канала означает конец ряда.
func (run *streamRun) next(ctx context.Context) error {
	for len(run.batch) == 0 {
		batch, ok := <-run.batches
		if !ok {
			// Ошибка соседнего узла отменяет ctx и закрывает этот ряд раньше.
			if run.err != nil {
				return cmp.Or(context.Cause(ctx), run.err)
			}
			return context.Cause(ctx)
		}
		run.batch = batch
	}
	return nil
}

type streamHeap []*streamRun

func (h streamHeap) Len() int           { return len(h) }
func (h streamHeap) Less(i, j int) bool { return Less(h[i].batch[0], h[j].batch[0]) }
func (h streamHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *streamHeap) Push(x any)        { *h = append(*h, x.(*streamRun)) }
func (h *streamHeap) Pop() any {
	last := len(*h) - 1
	run := (*h)[last]
	(*h)[last] = nil
	*h = (*h)[:last]
	return run
}

// mergeSorted сливает два ряда, упорядоченных Less.
func mergeSorted(a, b []Entry) []Entry {
	if len(a) == 0 {
		return slices.Clone(b)
	}
	out := make([]Entry, 0, len(a)+len(b))
	for len(a) != 0 && len(b) != 0 {
		if Less(b[0], a[0]) {
			out, b = append(out, b[0]), b[1:]
		} else {
			out, a = append(out, a[0]), a[1:]
		}
	}
	return append(append(out, a...), b...)
}

// readPlan — всё, что нужно для чтения отбора: снимок индекса и связи
// узлов до чтения, отбор объекта и запрос к NGP.
type readPlan struct {
	idx       *index.Index
	before    map[string]journalNode
	selection deviceSelection
	query     ngp.EventQuery
	filter    Filter
	after     cursorMark
	empty     bool
}

func (r Reader) plan(ctx context.Context, sess ngp.Session, filter Filter, after cursorMark) (readPlan, error) {
	idx, err := r.Index.Index(ctx, sess)
	if err != nil {
		return readPlan{}, err
	}
	p := readPlan{idx: idx, before: nodeLinks(idx.Shared()), filter: filter, after: after}
	p.selection = selectDevice(idx, p.before, filter.DeviceID)
	p.query = eventQuery(filter, after, p.before, p.selection.subjects)
	p.empty = len(p.query.Nodes) == 0 || !p.query.From.Before(p.query.Until) || p.selection.skip
	return p, nil
}

func (p readPlan) unavailable() []SourceUnavailable {
	var result []SourceUnavailable
	for id, node := range p.before {
		if node.link == "online" || !visibleID(p.idx, id) {
			continue
		}
		source := SourceUnavailable{What: "server", ID: id}
		if node.link == "offline" {
			source.Reason = "Нет связи"
		}
		result = append(result, source)
	}
	slices.SortFunc(result, func(a, b SourceUnavailable) int { return cmp.Compare(a.ID, b.ID) })
	return result
}

// finish проверяет связь узлов после чтения (В-162, ADR-034, п. 5а).
func (p readPlan) finish(ctx context.Context, source IndexSource, sess ngp.Session) error {
	final, err := source.Index(ctx, sess)
	if err != nil {
		return err
	}
	if !maps.Equal(p.before, nodeLinks(final.Shared())) {
		return ErrIncomplete
	}
	return nil
}

// read выполняет один вызов ReadEvents и отдаёт отобранные записи каждой
// порции, упорядоченные Less. Ошибка полноты — ErrIncomplete.
func (p readPlan) read(ctx context.Context, source EventReader, query ngp.EventQuery, collect func([]Entry) error) error {
	idx, filter, after := p.idx, p.filter, p.after
	shared := idx.Shared()
	project := ProjectCtx{
		DeviceID: func(ap string) string { return journalObject(idx, ap).UID },
		Language: filter.Language,
	}
	key := Entry{At: after.At, ID: after.ID}
	received := false
	err := source.ReadEvents(ctx, query, func(portion ngp.EventPortion) error {
		received = true
		for _, ap := range portion.UnreachableSubjects {
			if linkOfAP(idx, p.before, ap) == "online" {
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
				!p.selection.matches(entry, ev.GetSubjects()) ||
				(idx != shared && !visibleEntry(idx, entry)) {
				continue
			}
			if object, err := idx.Get(entry.DeviceID); entry.DeviceID != "" && err == nil {
				entry.DeviceName = object.Name
			}
			entries = append(entries, entry)
		}
		if len(entries) != 0 {
			sort.Slice(entries, func(i, j int) bool { return Less(entries[i], entries[j]) })
			if err := collect(entries); err != nil {
				return err
			}
		}
		return ctx.Err()
	})
	if err != nil {
		switch {
		case errors.Is(err, ErrIncomplete):
			return err
		case context.Cause(ctx) != nil:
			return context.Cause(ctx)
		case received, status.Code(err) == codes.Unavailable:
			return ErrIncomplete
		default:
			return err
		}
	}
	return nil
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
	// План 4, T-Права (docs/plans/4-журнал.md:133): аудит виден и без доступа к объекту — NGP его тоже
	// не скрывает (ADR-034, «Права»). Имя скрытого объекта запись не получает: его ищет суженный индекс.
	if entry.Category == "audit" {
		return true
	}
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
	// Прямая связь потока с камерой хранится в ParentID. Детектор журнал камеры
	// не получает (В-179).
	if root.Kind != "det" {
		if parent, err := idx.Get(root.ParentID); err == nil && parent.Kind == "camera" {
			add(parent)
		}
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
