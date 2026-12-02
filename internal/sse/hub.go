package sse

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"configurator-backend/internal/index"
	"configurator-backend/internal/problem"
)

const (
	historyDepth = 500
	streamBuffer = 512
	// treeInterval — не чаще одного tree.changed на пользователя за интервал: частота не зависит от
	// размера домена (../consolem/api/BACKEND.md:289). 250 мс, а не секунда эталона: тесты ждут
	// 400 мс (../consolem/tests/harness.js:518), а эталон при остановленных часах не склеивает вовсе
	// (../consolem/api/server.js:1192). План 1.1, отступление W1.
	treeInterval = 250 * time.Millisecond
)

// Message — сообщение StreamMessage до обязательных id и at, которые задаёт Hub.
type Message map[string]any

// Timer — таймер отложенной отправки tree.changed.
type Timer interface {
	Stop() bool
}

// HubOptions — настройки реестра потоков.
type HubOptions struct {
	Options
	// Epoch — часть id сообщений; по умолчанию случайная строка.
	Epoch string
	// UserOf определяет пользователя запроса. По умолчанию все потоки принадлежат одному пользователю.
	UserOf func(*http.Request) (string, error)
	// VisibleOf даёт фильтр видимости пользователя запроса: поток не получает сообщений об объектах,
	// которых пользователь не видит (план «Большой домен», 3.5). nil или фильтр nil — видно всё.
	VisibleOf func(*http.Request) (func(uid string) bool, error)
	// AfterFunc создаёт таймер склейки tree.changed; по умолчанию time.AfterFunc.
	AfterFunc func(time.Duration, func()) Timer
}

type storedMessage struct {
	user string
	seq  uint64
	msg  Message
}

type streamClient struct {
	id        string
	user      string
	visible   func(uid string) bool
	watch     map[string]struct{}
	ch        chan Message
	elsewhere bool
}

// Hub хранит потоки и историю сообщений одного экземпляра (ADR-019).
type Hub struct {
	options   HubOptions
	epoch     string
	afterFunc func(time.Duration, func()) Timer

	mu            sync.Mutex
	seq           uint64
	clients       map[string]*streamClient
	history       []storedMessage
	historyHead   int
	historyLen    int
	evicted       uint64 // наибольший номер, вытесненный из истории
	treePending   map[string]map[string]map[string]struct{}
	treeScheduled map[string]bool
	treeSentAt    map[string]time.Time // последняя отправка tree.changed пользователю
}

// NewHub создаёт реестр потоков с новой эпохой сообщений.
func NewHub(o HubOptions) *Hub {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.NewClientID == nil {
		o.NewClientID = RandomClientID
	}
	if o.UserOf == nil {
		o.UserOf = func(*http.Request) (string, error) { return "", nil }
	}
	if o.Epoch == "" {
		o.Epoch = RandomClientID()
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, fn func()) Timer { return time.AfterFunc(d, fn) }
	}
	return &Hub{
		options:       o,
		epoch:         o.Epoch,
		afterFunc:     o.AfterFunc,
		clients:       make(map[string]*streamClient),
		history:       make([]storedMessage, historyDepth),
		treePending:   make(map[string]map[string]map[string]struct{}),
		treeScheduled: make(map[string]bool),
		treeSentAt:    make(map[string]time.Time),
	}
}

// Publish превращает разницу индекса пользователя в сообщения его потоков.
func (h *Hub) Publish(user string, changes []index.Change) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tree := false
	defer func() {
		if tree {
			h.scheduleTreesLocked(user)
		}
	}()
	for _, change := range changes {
		if change.Type == index.ChangeTreeChanged {
			h.addTreeLocked(user, change)
			tree = true
			continue
		}
		msg := Message{
			"type": change.Type, "kind": change.Kind, "entityId": change.UID, "version": change.Version,
		}
		if change.StatusOnly {
			msg["payload"] = map[string]any{"status": true}
		}
		near := change.Near
		if near == nil {
			near = []string{}
		}
		h.sendUserLocked(user, msg, near, false)
	}
}

// PublishUser отправляет предметное сообщение только потокам одного пользователя и сохраняет его для их досылки.
func (h *Hub) PublishUser(user string, msg Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendUserLocked(user, msg, nil, false)
}

// PublishAll отправляет сообщение всем потокам и сохраняет его для досылки любому пользователю.
func (h *Hub) PublishAll(msg Message) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.sendUserLocked("", msg, nil, true)
}

// MarkElsewhere помечает уже открытые потоки ушедшими на другой экземпляр.
func (h *Hub) MarkElsewhere() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, client := range h.clients {
		client.elsewhere = true
	}
}

func (h *Hub) newMessageLocked(msg Message) Message {
	h.seq++
	return h.stampLocked(msg)
}

// stampLocked задаёт id с текущим номером, не занимая новый: так служебные
// stream.hello и stream.reset несут id последнего сообщения истории, как эталон
// (../consolem/api/server.js:1215-1218), и досылка после них не теряет опору.
func (h *Hub) stampLocked(msg Message) Message {
	out := make(Message, len(msg)+2)
	for key, value := range msg {
		out[key] = value
	}
	out["id"] = h.epoch + "." + strconv.FormatUint(h.seq, 10)
	out["at"] = h.options.Now().UTC().Format(time.RFC3339)
	return out
}

func (h *Hub) sendUserLocked(user string, msg Message, near []string, all bool) {
	msg = h.newMessageLocked(msg)
	h.addHistoryLocked(user, msg)
	for id, client := range h.clients {
		// Пустой user — разница общего индекса: её получают потоки всех пользователей.
		if !all && user != "" && client.user != user {
			continue
		}
		if !all && near != nil && !watches(client.watch, near) {
			continue
		}
		if out, ok := visibleMessage(client, msg); ok {
			h.queueLocked(id, client, out)
		}
	}
}

// visibleMessage сужает сообщение до видимого потоку: объект, которого пользователь не видит,
// не приходит вовсе, а из parentIds сообщения tree.changed убираются невидимые узлы.
func visibleMessage(client *streamClient, msg Message) (Message, bool) {
	// Операции и задания выгрузки — не объекты индекса: их поток адресует пользователю сам Publisher.
	if client.visible == nil || msg["kind"] == "operation" || msg["kind"] == "exportJob" {
		return msg, true
	}
	if uid, ok := msg["entityId"].(string); ok && uid != "" && !client.visible(uid) {
		return nil, false
	}
	parents, ok := msg["parentIds"].([]string)
	if !ok {
		return msg, true
	}
	kept := make([]string, 0, len(parents))
	for _, id := range parents {
		if client.visible(id) {
			kept = append(kept, id)
		}
	}
	if len(kept) == 0 {
		return nil, false
	}
	if len(kept) == len(parents) {
		return msg, true
	}
	out := make(Message, len(msg))
	for key, value := range msg {
		out[key] = value
	}
	out["parentIds"] = kept
	return out, true
}

func watches(watch map[string]struct{}, near []string) bool {
	for _, id := range near {
		if _, ok := watch[id]; ok {
			return true
		}
	}
	return false
}

func (h *Hub) addHistoryLocked(user string, msg Message) {
	entry := storedMessage{user: user, msg: msg}
	if id, ok := msg["id"].(string); ok {
		_, rawSeq, _ := strings.Cut(id, ".")
		entry.seq, _ = strconv.ParseUint(rawSeq, 10, 64)
	}
	if h.historyLen < historyDepth {
		h.history[(h.historyHead+h.historyLen)%historyDepth] = entry
		h.historyLen++
		return
	}
	h.evicted = h.history[h.historyHead].seq
	h.history[h.historyHead] = entry
	h.historyHead = (h.historyHead + 1) % historyDepth
}

func (h *Hub) queueLocked(id string, client *streamClient, msg Message) {
	select {
	case client.ch <- msg:
	default:
		// Медленный клиент не должен задерживать Publish остальных. Закрытие заставляет
		// его переподключиться: непрочитанное придёт из истории либо Last-Event-ID даст reset.
		delete(h.clients, id)
		close(client.ch)
	}
}

func (h *Hub) addTreeLocked(user string, change index.Change) {
	layouts := h.treePending[user]
	if layouts == nil {
		layouts = make(map[string]map[string]struct{})
		h.treePending[user] = layouts
	}
	parents := layouts[change.Layout]
	if parents == nil {
		parents = make(map[string]struct{})
		layouts[change.Layout] = parents
	}
	for _, id := range change.ParentIDs {
		parents[id] = struct{}{}
	}
}

// scheduleTreesLocked отправляет накопленные tree.changed сразу, если с прошлой отправки прошло
// treeInterval, иначе — по таймеру в конце интервала. Так первая правка видна без задержки,
// а частота не зависит от размера домена (как эталон, ../consolem/api/server.js:1190-1196).
func (h *Hub) scheduleTreesLocked(user string) {
	if h.treeScheduled[user] {
		return
	}
	wait := treeInterval
	if sent, ok := h.treeSentAt[user]; ok {
		wait -= h.options.Now().Sub(sent)
	} else {
		wait = 0
	}
	if wait <= 0 {
		h.flushTreesLocked(user)
		return
	}
	h.treeScheduled[user] = true
	h.afterFunc(wait, func() { h.flushTrees(user) })
}

func (h *Hub) flushTrees(user string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.flushTreesLocked(user)
}

func (h *Hub) flushTreesLocked(user string) {
	delete(h.treeScheduled, user)
	h.treeSentAt[user] = h.options.Now()
	layouts := h.treePending[user]
	delete(h.treePending, user)
	names := make([]string, 0, len(layouts))
	for layout := range layouts {
		names = append(names, layout)
	}
	sort.Strings(names)
	for _, layout := range names {
		set := layouts[layout]
		parents := make([]string, 0, len(set))
		for id := range set {
			parents = append(parents, id)
		}
		sort.Strings(parents)
		h.sendUserLocked(user, Message{
			"type": index.ChangeTreeChanged, "layout": layout, "parentIds": parents,
		}, nil, false)
	}
}

// Handler обслуживает GET /stream с досылкой по Last-Event-ID.
func (h *Hub) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			problem.Write(w, problem.New(http.StatusInternalServerError, problem.CodeNotSupported,
				"сервер не поддерживает поток: нет http.Flusher"))
			return
		}
		user, err := h.options.UserOf(r)
		if err != nil {
			writeUserError(w, err)
			return
		}
		var visible func(string) bool
		if h.options.VisibleOf != nil {
			if visible, err = h.options.VisibleOf(r); err != nil {
				writeUserError(w, err)
				return
			}
		}
		watch := watchSet(r.URL.Query().Get("watch"))
		if n := countWatch(r.URL.Query().Get("watch")); h.options.WatchMax > 0 && n > h.options.WatchMax {
			p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed,
				fmt.Sprintf("в параметре watch %d идентификаторов, больше, чем watchMax (%d)", n, h.options.WatchMax))
			p.Field = "watch"
			problem.Write(w, p)
			return
		}

		client := &streamClient{
			id: h.options.NewClientID(), user: user, visible: visible, watch: watch, ch: make(chan Message, streamBuffer),
		}
		h.mu.Lock()
		if old := h.clients[client.id]; old != nil {
			delete(h.clients, client.id)
			close(old.ch)
		}
		h.clients[client.id] = client
		h.queueLocked(client.id, client, h.stampLocked(Message{
			"type": "stream.hello", "clientId": client.id,
		}))
		h.replayLocked(client, r.Header.Get("Last-Event-ID"))
		h.mu.Unlock()
		defer h.remove(client)

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fl.Flush()

		var tick <-chan time.Time
		if h.options.Keepalive > 0 {
			ticker := time.NewTicker(h.options.Keepalive)
			defer ticker.Stop()
			tick = ticker.C
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case msg, open := <-client.ch:
				if !open || !writeMessage(w, fl, msg) {
					return
				}
			case <-tick:
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
				fl.Flush()
			}
		}
	})
}

func watchSet(raw string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, id := range strings.Split(raw, ",") {
		if id != "" {
			out[id] = struct{}{}
		}
	}
	return out
}

func writeMessage(w http.ResponseWriter, fl http.Flusher, msg Message) bool {
	data, err := json.Marshal(msg)
	if err != nil {
		return false
	}
	id, _ := msg["id"].(string)
	if _, err := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", id, data); err != nil {
		return false
	}
	fl.Flush()
	return true
}

func (h *Hub) remove(client *streamClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[client.id] == client {
		delete(h.clients, client.id)
		close(client.ch)
	}
}

func (h *Hub) replayLocked(client *streamClient, lastID string) {
	if lastID == "" {
		return
	}
	epoch, rawSeq, ok := strings.Cut(lastID, ".")
	seq, err := strconv.ParseUint(rawSeq, 10, 64)
	if !ok || epoch != h.epoch || err != nil {
		h.queueLocked(client.id, client, h.stampLocked(Message{"type": "stream.reset", "payload": map[string]any{}}))
		return
	}

	// Всё после seq лежит в истории, если seq не старше вытесненного и не из будущего.
	if seq > h.seq || seq < h.evicted {
		h.queueLocked(client.id, client, h.stampLocked(Message{"type": "stream.reset", "payload": map[string]any{}}))
		return
	}
	start := h.historyLen
	for i := 0; i < h.historyLen; i++ {
		if h.history[(h.historyHead+i)%historyDepth].seq > seq {
			start = i
			break
		}
	}
	for i := start; i < h.historyLen; i++ {
		entry := h.history[(h.historyHead+i)%historyDepth]
		if entry.user == client.user || entry.user == "" {
			if out, ok := visibleMessage(client, entry.msg); ok {
				h.queueLocked(client.id, client, out)
			}
		}
	}
}

// WatchHandler обслуживает PUT /stream/{clientId}/watch.
func (h *Hub) WatchHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := h.options.UserOf(r)
		if err != nil {
			writeUserError(w, err)
			return
		}
		clientID := r.PathValue("clientId")
		if !h.canWatch(clientID, user) {
			writeWatchNotFound(w)
			return
		}

		var req struct {
			IDs *[]string `json:"ids"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil {
			field := ""
			var typeErr *json.UnmarshalTypeError
			if errors.As(err, &typeErr) {
				field = typeErr.Field
			}
			writeWatchInvalid(w, field, "тело не подходит под StreamWatch: "+err.Error())
			return
		}
		if _, err := dec.Token(); err != io.EOF {
			writeWatchInvalid(w, "", "после JSON-объекта лишние данные")
			return
		}
		if req.IDs == nil {
			writeWatchInvalid(w, "ids", "поле ids обязано быть массивом строк")
			return
		}
		if h.options.WatchMax > 0 && len(*req.IDs) > h.options.WatchMax {
			writeWatchInvalid(w, "ids", fmt.Sprintf("в ids %d идентификаторов, больше, чем watchMax (%d)", len(*req.IDs), h.options.WatchMax))
			return
		}

		h.mu.Lock()
		defer h.mu.Unlock()
		client := h.clients[clientID]
		if client == nil || client.user != user || client.elsewhere {
			writeWatchNotFound(w)
			return
		}
		client.watch = make(map[string]struct{}, len(*req.IDs))
		for _, id := range *req.IDs {
			client.watch[id] = struct{}{}
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func (h *Hub) canWatch(clientID, user string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	client := h.clients[clientID]
	return client != nil && client.user == user && !client.elsewhere
}

func writeWatchNotFound(w http.ResponseWriter) {
	problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "поток не найден на этом экземпляре"))
}

func writeWatchInvalid(w http.ResponseWriter, field, message string) {
	p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed, message)
	p.Field = field
	problem.Write(w, p)
}

func writeUserError(w http.ResponseWriter, err error) {
	var p *problem.Problem
	if errors.As(err, &p) {
		problem.Write(w, p)
		return
	}
	problem.Write(w, problem.New(http.StatusUnauthorized, problem.CodeUnauthorized, "не удалось определить пользователя потока"))
}
