package fakengp

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

const (
	defaultEventHeartbeat = 5 * time.Second
	defaultEventQueueSize = 1024
	// defaultSubscriptionLinger — замер стенда, Е1-2.
	defaultSubscriptionLinger = time.Second
	// defaultCachedEventTTL — NGP_EVENTS_SUPPLIER_CACHEABLE_TTL_MINUTES по умолчанию
	// (../ngp.axxon/Notification/CommonNotificationCpp/src/EventSupplierServer.cpp:37-40).
	defaultCachedEventTTL = 6 * time.Minute
)

type notifier struct {
	eventspb.UnimplementedDomainNotifierServer

	server    *Server
	heartbeat time.Duration
	queueSize int
	linger    time.Duration
	renewTTL  time.Duration // ≤0 — без таймера продления
	nextID    atomic.Uint64
	// delay — задержка пакетов событий (Options.EventDelay, POST /control/events/delay).
	delay atomic.Int64

	mu        sync.Mutex
	subs      map[string]*eventSubscription
	cached    map[string]cachedEvent
	dropTypes map[eventspb.EEventType]bool
	// lingering — id, занятые после конца потока со стороны клиента, и срок их освобождения (Е1-2).
	lingering map[string]time.Time
	// pausedUntil — конец разрыва событий (POST /control/events/break).
	pausedUntil time.Time
	// renewing — работает таймер продления; он идёт, пока есть подписчики.
	renewing bool
}

// queuedPacket — пакет в очереди подписчика и момент, раньше которого его не отправлять (В1).
type queuedPacket struct {
	packet *eventspb.Events
	due    time.Time
}

type eventSubscription struct {
	filters *eventspb.EventFilters
	queue   chan queuedPacket
	done    chan struct{}
	once    sync.Once
}

func newNotifier(heartbeat time.Duration, queueSize int, linger, cachedTTL, delay time.Duration) *notifier {
	if heartbeat <= 0 {
		heartbeat = defaultEventHeartbeat
	}
	if queueSize <= 0 {
		queueSize = defaultEventQueueSize
	}
	if linger == 0 {
		linger = defaultSubscriptionLinger
	}
	if cachedTTL == 0 {
		cachedTTL = defaultCachedEventTTL
	}
	n := &notifier{
		heartbeat: heartbeat,
		queueSize: queueSize,
		linger:    linger,
		renewTTL:  cachedTTL,
		subs:      map[string]*eventSubscription{},
		cached:    map[string]cachedEvent{},
		dropTypes: map[eventspb.EEventType]bool{},
		lingering: map[string]time.Time{},
	}
	n.delay.Store(int64(max(delay, 0)))
	return n
}

// PublishEvent передаёт обычное событие текущим подписчикам.
func (s *Server) PublishEvent(ev *eventspb.Event) {
	s.notifier.Publish(ev)
	s.publishMacroInput(ev)
}

// RenewCachedEvents шлёт подписчикам повтор кэша RenewCachedEvent, как NGP раз в ~100 с (Е1-1).
func (s *Server) RenewCachedEvents() {
	s.notifier.RenewCached()
}

// PublishCachedEvent заменяет состояние с тем же тегом и передаёт событие подписчикам.
func (s *Server) PublishCachedEvent(tag string, ev *eventspb.Event) {
	s.notifier.PublishCached(tag, ev)
}

// WithdrawCachedEvent снимает состояние с тегом: подписчики получают пару
// «WithdrawCachedEvent{tag,id} + ev», новые подписчики тег уже не видят. false — тега в кэше нет.
// NGP шлёт снятие явным вызовом производителя (Н-Р8); для ObjectActivatedEvent это делает
// StateEventsBroker при неактивном состоянии службы — см. withdrawActivated.
func (s *Server) WithdrawCachedEvent(tag string, ev *eventspb.Event) bool {
	return s.notifier.WithdrawCached(tag, ev)
}

// withdrawActivated снимает кэшируемые ObjectActivatedEvent точки ap, а с under — и всех точек под ней:
// подписчики получают пары «WithdrawCachedEvent + ObjectActivatedEvent без is_activated», новые подписчики
// этих тегов не видят. Так NGP отвечает на неактивное состояние службы: StateEventsBroker.setState
// вызывает removeFromHolder, а тот снимает все записи кэша с точкой из этой службы
// (../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:366-373, :402-427). Стенд: выключение и удаление
// встроенного хранилища, удаление устройства (docs/dev-notes/работа/stand_edge.out.txt:143-145, :195-205,
// :530-533; stand_e2_events.out.txt:189-208). Тега нет в кэше — события нет, как у NGP. Возвращает число снятых тегов.
func (s *Server) withdrawActivated(ap, node string, under bool) int {
	suffix := objectActivatedCacheTag("")
	n := 0
	for _, tag := range s.notifier.cachedTags() {
		point, ok := strings.CutSuffix(tag, suffix)
		if !ok || (point != ap && !(under && strings.HasPrefix(point, ap+"/"))) {
			continue
		}
		if s.notifier.WithdrawCached(tag, newObjectActivatedEvent(point, node, false)) {
			n++
		}
	}
	return n
}

// cachedTags — отсортированные теги кэша.
func (n *notifier) cachedTags() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, 0, len(n.cached))
	for tag := range n.cached {
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

// SetEventDelay задаёт задержку пакетов событий подписки: пакет уходит не раньше, чем через d после
// публикации. Это средство сценариев гонки между экземплярами бакенда (В1, ADR-024), а не поведение NGP.
// Пульс не задерживается, порядок пакетов сохраняется. Срок пакета считается при постановке в очередь:
// смена задержки не трогает пакеты, уже стоящие в очереди. Ноль и меньше — без задержки.
func (s *Server) SetEventDelay(d time.Duration) {
	s.notifier.delay.Store(int64(max(d, 0)))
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

func (n *notifier) dropNext(kind eventspb.EEventType) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.dropTypes[kind] = true
}

func (n *notifier) clearDroppedTypes() {
	n.mu.Lock()
	defer n.mu.Unlock()
	clear(n.dropTypes)
}

func (n *notifier) consumeDropLocked(kind eventspb.EEventType) bool {
	drop := n.dropTypes[kind]
	delete(n.dropTypes, kind)
	return drop
}

func (n *notifier) Publish(ev *eventspb.Event) {
	if ev == nil {
		return
	}
	packet := &eventspb.Events{Items: []*eventspb.Event{cloneEvent(ev)}}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.consumeDropLocked(ev.GetEventType()) {
		return
	}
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
	if n.consumeDropLocked(ev.GetEventType()) {
		return
	}
	for _, sub := range n.subs {
		n.enqueueLocked(sub, c.packet())
	}
}

// RenewCached — ../ngp.axxon/BL/NativeBL/EventSupplier.cpp:31-43, gRpcEventsFactory.h:89-101:
// один элемент RenewCachedEvent{original} с типом и subjects исходного события.
func (n *notifier) RenewCached() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.renewLocked()
}

// WithdrawCached — ../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:104-116: префикс WithdrawCachedEvent
// с тегом и id записи, тип и subjects — полезного события; затем само событие. Получатель стирает тег
// (../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventsCache.h:269-289).
func (n *notifier) WithdrawCached(tag string, ev *eventspb.Event) bool {
	if ev == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	c, ok := n.cached[tag]
	if !ok {
		return false
	}
	delete(n.cached, tag)
	prefix := packEvent(ev.GetEventType(), &eventspb.WithdrawCachedEvent{Tag: c.tag, Id: c.id}, ev.GetSubjects()...)
	prefix.External = ev.GetExternal()
	for _, sub := range n.subs {
		n.enqueueLocked(sub, &eventspb.Events{Items: []*eventspb.Event{cloneEvent(prefix), cloneEvent(ev)}})
	}
	return true
}

// renewLoop — таймер продления кэша: TTL/4 + случайные 0…TTL/8 и перезапуск после каждого срабатывания
// (../ngp.axxon/Notification/CommonNotificationCpp/src/GenericEventSupplier.cpp:47-82). У NGP случайная
// добавка — целые секунды; здесь — непрерывная, чтобы короткий TTL тестов тоже работал. Таймер
// останавливается, когда подписчиков не осталось, и снова стартует с первой подпиской.
func (n *notifier) renewLoop() {
	base := n.renewTTL / 4
	for {
		time.Sleep(base + rand.N(base/2+1))
		n.mu.Lock()
		if len(n.subs) == 0 {
			n.renewing = false
			n.mu.Unlock()
			return
		}
		n.renewLocked()
		n.mu.Unlock()
	}
}

func (n *notifier) renewLocked() {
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
		queue:   make(chan queuedPacket, n.queueSize),
		done:    make(chan struct{}),
	}

	// Снимок охраны и подключение подписчика согласованы со сменой охраны (Server.publishCameraArm).
	n.server.mu.Lock()
	n.mu.Lock()
	if time.Now().Before(n.pausedUntil) {
		n.mu.Unlock()
		n.server.mu.Unlock()
		return status.Error(codes.Unavailable, "поддельный NGP: разрыв событий")
	}
	if until, ok := n.lingering[id]; ok && !time.Now().Before(until) {
		delete(n.lingering, id)
	}
	_, lingering := n.lingering[id]
	if _, exists := n.subs[id]; exists || lingering {
		n.mu.Unlock()
		n.server.mu.Unlock()
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:211-218 — активный id нельзя открыть дважды.
		return status.Errorf(codes.AlreadyExists, "подписка %q уже существует", id)
	}
	n.subs[id] = sub
	n.replayCachedLocked(sub)
	if n.renewTTL > 0 && !n.renewing {
		n.renewing = true
		go n.renewLoop()
	}
	n.mu.Unlock()
	snapshot := n.server.armSnapshotLocked(req.GetFilters())
	n.server.mu.Unlock()

	defer func() {
		// NGP: ../ngp.axxon/BL/NativeBL/NotifierImpl.h:223-233 — после завершения
		// потока канал и фильтры всегда удаляются.
		n.remove(id, sub)
	}()
	for batch := range slices.Chunk(snapshot, 100) {
		if err := stream.Send(&eventspb.Events{Items: batch}); err != nil {
			return err
		}
	}
	ticker := time.NewTicker(n.heartbeat)
	defer ticker.Stop()
	// held — голова очереди, которая ждёт своего срока (В1). Пока она ждёт, очередь не читается:
	// так порядок событий сохраняется, а пульс идёт своим чередом.
	var held *queuedPacket
	wait := time.NewTimer(0)
	<-wait.C
	defer wait.Stop()

	for {
		select {
		case <-sub.done:
			return nil
		default:
		}
		queue := sub.queue
		if held != nil {
			queue = nil
		}
		select {
		case q := <-queue:
			if d := time.Until(q.due); d > 0 {
				held = &q
				wait.Reset(d)
				continue
			}
			if err := stream.Send(q.packet); err != nil {
				return err
			}
		case <-wait.C:
			packet := held.packet
			held = nil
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
	q := queuedPacket{packet: packet}
	if d := time.Duration(n.delay.Load()); d > 0 {
		q.due = time.Now().Add(d)
	}
	select {
	case sub.queue <- q:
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

// packet — пара «префикс CacheableEvent + тело», как ../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:74-88:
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
