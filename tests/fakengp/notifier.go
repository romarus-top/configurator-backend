package fakengp

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
)

const (
	defaultEventHeartbeat = 5 * time.Second
	defaultEventQueueSize = 1024
	// defaultSubscriptionLinger — замер стенда, Е1-2.
	defaultSubscriptionLinger = time.Second
)

type notifier struct {
	eventspb.UnimplementedDomainNotifierServer

	heartbeat time.Duration
	queueSize int
	linger    time.Duration
	nextID    atomic.Uint64

	mu     sync.Mutex
	subs   map[string]*eventSubscription
	cached map[string]cachedEvent
	// lingering — id, занятые после конца потока со стороны клиента, и срок их освобождения (Е1-2).
	lingering map[string]time.Time
	// pausedUntil — конец разрыва событий (POST /control/events/break).
	pausedUntil time.Time
}

type eventSubscription struct {
	filters *eventspb.EventFilters
	queue   chan *eventspb.Events
	done    chan struct{}
	once    sync.Once
}

func newNotifier(heartbeat time.Duration, queueSize int, linger time.Duration) *notifier {
	if heartbeat <= 0 {
		heartbeat = defaultEventHeartbeat
	}
	if queueSize <= 0 {
		queueSize = defaultEventQueueSize
	}
	if linger == 0 {
		linger = defaultSubscriptionLinger
	}
	return &notifier{
		heartbeat: heartbeat,
		queueSize: queueSize,
		linger:    linger,
		subs:      map[string]*eventSubscription{},
		cached:    map[string]cachedEvent{},
		lingering: map[string]time.Time{},
	}
}

// PublishEvent передаёт обычное событие текущим подписчикам.
func (s *Server) PublishEvent(ev *eventspb.Event) {
	s.notifier.Publish(ev)
}

// RenewCachedEvents шлёт подписчикам повтор кэша RenewCachedEvent, как NGP раз в ~100 с (Е1-1).
func (s *Server) RenewCachedEvents() {
	s.notifier.RenewCached()
}

// PublishCachedEvent заменяет состояние с тем же тегом и передаёт событие подписчикам.
func (s *Server) PublishCachedEvent(tag string, ev *eventspb.Event) {
	s.notifier.PublishCached(tag, ev)
}

// DisconnectEventChannels разрывает все подписки для сброса стенда.
func (s *Server) DisconnectEventChannels() {
	s.notifier.DisconnectAll()
}

// BreakEventChannels рвёт все подписки и до конца паузы отвечает на PullEvents UNAVAILABLE.
// Это средство сценария A2 (разрыв сети), а не поведение NGP: обычные события в паузе
// теряются, как у NGP без активных подписчиков.
func (s *Server) BreakEventChannels(pause time.Duration) {
	s.notifier.mu.Lock()
	s.notifier.pausedUntil = time.Now().Add(pause)
	s.notifier.mu.Unlock()
	s.notifier.DisconnectAll()
}

// ids — отсортированные идентификаторы активных подписок (GET /control/state).
func (n *notifier) ids() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, 0, len(n.subs))
	for id := range n.subs {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (n *notifier) Publish(ev *eventspb.Event) {
	if ev == nil {
		return
	}
	packet := &eventspb.Events{Items: []*eventspb.Event{cloneEvent(ev)}}
	n.mu.Lock()
	defer n.mu.Unlock()
	// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:259-272, :315-358 —
	// обычные события получают только активные подписчики.
	for _, sub := range n.subs {
		n.enqueueLocked(sub, packet)
	}
}

func (n *notifier) PublishCached(tag string, ev *eventspb.Event) {
	if ev == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	// NGP: ../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:52-65 — кэшируемое состояние
	// заменяет прежнее по тегу и одновременно уходит как обычное событие.
	c := cachedEvent{tag: tag, id: fmt.Sprintf("cached-%d", n.nextID.Add(1)), ev: cloneEvent(ev)}
	n.cached[tag] = c
	for _, sub := range n.subs {
		n.enqueueLocked(sub, c.packet())
	}
}

// RenewCached — ../ngp.axxon/BL/NativeBL/EventSupplier.cpp:31-43, gRpcEventsFactory.h:89-101:
// один элемент RenewCachedEvent{original} с типом и subjects исходного события.
func (n *notifier) RenewCached() {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.cached {
		renew := &eventspb.RenewCachedEvent{Tag: c.tag, Id: c.id, Original: cloneEvent(c.ev)}
		item := packEvent(c.ev.GetEventType(), renew, c.ev.GetSubjects()...)
		item.External = c.ev.GetExternal()
		for _, sub := range n.subs {
			n.enqueueLocked(sub, &eventspb.Events{Items: []*eventspb.Event{cloneEvent(item)}})
		}
	}
}

func (n *notifier) DisconnectAll() {
	n.mu.Lock()
	defer n.mu.Unlock()
	// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:123-142 — при отключении
	// отправитель закрывается, а его фильтры удаляются; сброс применяет это ко всем каналам.
	for id, sub := range n.subs {
		delete(n.subs, id)
		sub.once.Do(func() { close(sub.done) })
	}
	clear(n.lingering)
}

func (n *notifier) PullEvents(req *eventspb.PullEventsRequest, stream eventspb.DomainNotifier_PullEventsServer) error {
	id := req.GetSubscriptionId()
	if id == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:198-205 — пустой клиентский id
		// заменяется уникальным серверным идентификатором, который поток не возвращает.
		id = fmt.Sprintf("subscription-%d", n.nextID.Add(1))
	}
	sub := &eventSubscription{
		filters: cloneFilters(req.GetFilters()),
		queue:   make(chan *eventspb.Events, n.queueSize),
		done:    make(chan struct{}),
	}

	n.mu.Lock()
	if time.Now().Before(n.pausedUntil) {
		n.mu.Unlock()
		return status.Error(codes.Unavailable, "поддельный NGP: разрыв событий")
	}
	if until, ok := n.lingering[id]; ok && !time.Now().Before(until) {
		delete(n.lingering, id)
	}
	_, lingering := n.lingering[id]
	if _, exists := n.subs[id]; exists || lingering {
		n.mu.Unlock()
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:211-218 — активный id нельзя открыть дважды.
		return status.Errorf(codes.AlreadyExists, "подписка %q уже существует", id)
	}
	n.subs[id] = sub
	n.replayCachedLocked(sub)
	n.mu.Unlock()

	defer func() {
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:223-233 — после завершения
		// потока канал и фильтры всегда удаляются.
		n.remove(id, sub)
	}()
	ticker := time.NewTicker(n.heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-sub.done:
			return nil
		default:
		}
		select {
		case packet := <-sub.queue:
			if err := stream.Send(packet); err != nil {
				return err
			}
		case <-ticker.C:
			// NGP: ../ngp.axxon/BL/NativeBL/EventSupplier.cpp:127-130 — пустой пакет Events
			// отправляется каждые половины десятисекундного интервала.
			if err := stream.Send(&eventspb.Events{}); err != nil {
				return err
			}
		case <-sub.done:
			return nil
		case <-stream.Context().Done():
			return status.FromContextError(stream.Context().Err()).Err()
		}
	}
}

func (n *notifier) UpdateSubscription(_ context.Context, req *eventspb.UpdateSubscriptionRequest) (*eventspb.UpdateSubscriptionResponse, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	sub, ok := n.subs[req.GetSubscriptionId()]
	if !ok {
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:144-161 — фильтры меняются
		// только у активной подписки, неизвестный id даёт NOT_FOUND.
		return nil, status.Errorf(codes.NotFound, "подписка %q не найдена", req.GetSubscriptionId())
	}
	sub.filters = cloneFilters(req.GetFilters())
	// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:274-287 —
	// после смены фильтра подписчик снова получает подходящий кэш.
	n.replayCachedLocked(sub)
	return &eventspb.UpdateSubscriptionResponse{}, nil
}

func (n *notifier) DisconnectEventChannel(_ context.Context, req *eventspb.DisconnectEventChannelRequest) (*eventspb.DisconnectEventChannelResponse, error) {
	if req.GetSubscriptionId() == "" {
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:129-133 — пустой id отклоняется.
		return nil, status.Error(codes.InvalidArgument, "идентификатор подписки не должен быть пустым")
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if sub, ok := n.subs[req.GetSubscriptionId()]; ok {
		delete(n.subs, req.GetSubscriptionId())
		sub.once.Do(func() { close(sub.done) })
	}
	// Disconnect удаляет запись до ответа RPC — id свободен сразу, без окна занятости (Е1-2).
	delete(n.lingering, req.GetSubscriptionId())
	// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:245-257 —
	// отсутствующий id молча игнорируется.
	return &eventspb.DisconnectEventChannelResponse{}, nil
}

func (n *notifier) remove(id string, sub *eventSubscription) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if current, ok := n.subs[id]; ok && current == sub {
		delete(n.subs, id)
		sub.once.Do(func() { close(sub.done) })
		// Поток кончился со стороны клиента (отмена, ошибка Send): стенд ещё ~1 с держит id занятым,
		// пока старый отправитель не завершится (Е1-2). Отключение сервером запись удаляет раньше —
		// сюда оно не доходит.
		if n.linger > 0 {
			n.lingering[id] = time.Now().Add(n.linger)
		}
	}
}

func (n *notifier) replayCachedLocked(sub *eventSubscription) {
	// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:220-242 —
	// новому подписчику отправляется снимок кэшированных состояний, а не журнал событий.
	for _, c := range n.cached {
		n.enqueueLocked(sub, c.packet())
	}
}

func (n *notifier) enqueueLocked(sub *eventSubscription, packet *eventspb.Events) {
	if !matchesEventFilters(packet.GetItems()[0], sub.filters) {
		return
	}
	select {
	case sub.queue <- packet:
	default:
		// NGP: ../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSenderJob.h:222-239, :359-362 —
		// при переполнении очереди новый пакет отбрасывается без блокировки издателя.
	}
}

// NGP: ../ngp.axxon/BL/NativeBL/EventSupplier.cpp:165-234 — include и exclude
// сравнивают точный тип и subject, проверяют источник и битовые маски.
func matchesEventFilters(ev *eventspb.Event, filters *eventspb.EventFilters) bool {
	if filters == nil || !containsEventFilter(ev, filters.GetInclude()) || containsEventFilter(ev, filters.GetExclude()) {
		return false
	}
	if required := filters.GetRequiredMask(); required != 0 && ev.GetMask()&required != required {
		return false
	}
	if excluded := filters.GetExcludedMask(); excluded != 0 && ev.GetMask()&excluded != 0 {
		return false
	}
	return true
}

func containsEventFilter(ev *eventspb.Event, filters []*eventspb.EventFilter) bool {
	for _, filter := range filters {
		if filter.GetEventType() != ev.GetEventType() {
			continue
		}
		if filter.GetCurrentNodeEventsOnly() && ev.GetExternal() {
			continue
		}
		if filter.GetSubject() == "" {
			return true
		}
		for _, subject := range ev.GetSubjects() {
			if subject == filter.GetSubject() {
				return true
			}
		}
	}
	return false
}

func cloneFilters(filters *eventspb.EventFilters) *eventspb.EventFilters {
	if filters == nil {
		return &eventspb.EventFilters{}
	}
	return proto.Clone(filters).(*eventspb.EventFilters)
}

// cachedEvent — состояние в кэше по тегу. id — uuid записи кэша, как у NGP (Е1-1).
type cachedEvent struct {
	tag, id string
	ev      *eventspb.Event
}

// packet — пара «префикс CacheableEvent + тело», как ../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:73-87:
// префикс несёт тип, subjects и external тела. Повтор кэша копирует сохранённый is_retransmit
// (EventSupplier.cpp:17-28); подделка не ставит retransmit, поэтому он всегда false.
func (c cachedEvent) packet() *eventspb.Events {
	prefix := packEvent(c.ev.GetEventType(), &eventspb.CacheableEvent{Tag: c.tag, Id: c.id}, c.ev.GetSubjects()...)
	prefix.External = c.ev.GetExternal()
	return &eventspb.Events{Items: []*eventspb.Event{prefix, cloneEvent(c.ev)}}
}

func cloneEvent(ev *eventspb.Event) *eventspb.Event {
	return proto.Clone(ev).(*eventspb.Event)
}
