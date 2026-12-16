package ngp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// EventKind — вид события подписки для живого индекса (план 0.3, раздел 6.2).
type EventKind string

const (
	// KindConfig — изменился пакет конфигурации (типы 44, 80): перечитать объект.
	KindConfig EventKind = "config"
	// KindTopology — изменилась топология (типы 3, 49, 52, 19).
	KindTopology EventKind = "topology"
	// KindState — сменилось состояние связи (типы 18, 22); поле Link.
	KindState EventKind = "state"
	// KindArm — сменилось состояние охраны камеры (тип 21).
	KindArm EventKind = "arm"
	// KindHeartbeat — пустой пакет-пульс NGP: подписка жива.
	KindHeartbeat EventKind = "heartbeat"
	// KindResync — подписка (пере)открыта: события за разрыв потеряны, нужна полная сверка.
	// Идёт перед первым событием каждого открытого канала, в том числе первого.
	KindResync EventKind = "resync"
	// KindStopped — подписка остановлена без переоткрытия (Err); затем канал закрывается.
	KindStopped EventKind = "stopped"
)

// Источник события — тип NGP, из которого оно получено.
const (
	SourceConfig     = "config"     // ET_ConfigChangedEvent (44)
	SourceShared     = "shared"     // ET_SharedConfigChangedEvent (80)
	SourceCamera     = "camera"     // ET_CameraChangedEvent (3)
	SourceComponent  = "component"  // ET_ComponentChangedEvent (49)
	SourceArchive    = "archive"    // ET_ArchiveChangedEvent (52)
	SourceMembership = "membership" // ET_GroupMembershipChangedEvent (19)
	SourceHost       = "host"       // ET_HostStatusChangedEvent (18)
	SourceArm        = "arm"        // ET_CameraArmStateEvent (21)
	SourceActivated  = "activated"  // ET_ObjectActivatedEvent (22)
)

// Действие над объектом. У событий без действия (состав папки, состояние) — пусто.
const (
	ActionAdded   = "added"
	ActionChanged = "changed"
	ActionRemoved = "removed"
)

// Состояния охраны в поле Action у KindArm.
const (
	Disarm     = "Disarm"
	Arm        = "Arm"
	ArmPrivate = "ArmPrivate"
)

// Event — событие NGP в виде, удобном живому индексу. Событие — сигнал перечитать данные,
// а не реплика (docs/dev-notes/ngp-ответы-0.3.md, раздел 1).
type Event struct {
	Kind   EventKind
	Source string
	// Name — имя пакета (config, shared), точка доступа (camera, component, archive, activated, arm),
	// group_id (membership) или имя узла (host).
	Name   string
	Action string
	// Login — инициатор частной охраны у KindArm.
	Login string
	Etag  string
	// Type — тип пакета у ConfigChangedEvent (поле type, ../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Events.proto:2075-2076).
	Type string
	// Node — узел-источник, если NGP его называет.
	Node string
	// Link — online, offline или unknown у KindState.
	Link string
	// Domain — HostStatus.domain у SourceHost: имя домена без «domains/», «<домен>-TRANSIENT»
	// при приёме и исключении или пусто у узла вне домена (Д1-1, stand_d1_domain.out.txt:297-335).
	Domain string
	// External — событие пришло с другого узла домена.
	External bool
	// Err — причина остановки у KindStopped.
	Err error
}

// subscriptionTypes — белый список типов (план 0.3, раздел 3.2). Пустой include NGP не пропускает ничего.
// Тип 4 IpDeviceStateChangedEvent не берём (В-26 «б»). Поле domain_wide не ставим: новые серверы его
// игнорируют (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:31-35).
var subscriptionTypes = []eventspb.EEventType{
	eventspb.EEventType_ET_ConfigChangedEvent,
	eventspb.EEventType_ET_SharedConfigChangedEvent,
	eventspb.EEventType_ET_CameraChangedEvent,
	eventspb.EEventType_ET_ComponentChangedEvent,
	eventspb.EEventType_ET_ArchiveChangedEvent,
	eventspb.EEventType_ET_GroupMembershipChangedEvent,
	eventspb.EEventType_ET_HostStatusChangedEvent,
	eventspb.EEventType_ET_ObjectActivatedEvent,
	eventspb.EEventType_ET_CameraArmStateEvent,
}

// Значения по умолчанию SubscribeOptions (план 0.3, раздел 3.2).
const (
	DefaultMinBackoff       = 500 * time.Millisecond
	DefaultMaxBackoff       = 30 * time.Second
	DefaultHeartbeatTimeout = 15 * time.Second // NGP шлёт пульс каждые 5 с
	DefaultRenewBefore      = time.Minute
	eventBuffer             = 256
)

// SubscribeOptions — настройки подписки на DomainNotifier.
type SubscribeOptions struct {
	// ID — subscription_id; задаёт бакенд (SubscriptionID). Пустой — ошибка: NGP не вернёт
	// свой идентификатор, и UpdateSubscription станет невозможен
	// (../ngp.axxon/BL/bl.grpc.proto/protos/axxonsoft/bl/events/Notification.proto:124-132).
	ID string
	// Session — токен для PullEvents и продления.
	Session Session
	// OnSession вызывается после каждого продления токена (из горутины подписки).
	OnSession func(Session)
	// Now — часы для срока токена; по умолчанию time.Now.
	Now func() time.Time
	// MinBackoff, MaxBackoff — задержка переоткрытия, растёт вдвое; по умолчанию 0,5 и 30 с.
	MinBackoff, MaxBackoff time.Duration
	// HeartbeatTimeout — тишина дольше этого считается разрывом; по умолчанию 15 с.
	HeartbeatTimeout time.Duration
	// RenewBefore — за сколько до ExpiresAt продлевать токен; по умолчанию 1 мин.
	RenewBefore time.Duration
}

// SubscriptionID строит subscription_id вида cfg-<экземпляр>-<хеш ключа индекса> (план 0.3, раздел 3.2).
func SubscriptionID(instance, key string) string {
	sum := sha256.Sum256([]byte(key))
	return "cfg-" + instance + "-" + hex.EncodeToString(sum[:8])
}

// Subscribe открывает подписку на DomainNotifier и держит её до отмены ctx: переоткрывает после
// разрыва или тишины дольше HeartbeatTimeout, продлевает токен. После каждого открытия — KindResync.
// Канал закрывается при отмене ctx или после KindStopped (токен не продлить — ErrLoginRequired).
func (c *Conn) Subscribe(ctx context.Context, opts SubscribeOptions) (<-chan Event, error) {
	if opts.ID == "" {
		return nil, errors.New("ngp: пустой subscription_id")
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.MinBackoff <= 0 {
		opts.MinBackoff = DefaultMinBackoff
	}
	if opts.MaxBackoff < opts.MinBackoff {
		opts.MaxBackoff = max(DefaultMaxBackoff, opts.MinBackoff)
	}
	if opts.HeartbeatTimeout <= 0 {
		opts.HeartbeatTimeout = DefaultHeartbeatTimeout
	}
	if opts.RenewBefore <= 0 {
		opts.RenewBefore = DefaultRenewBefore
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &subscriber{
		conn:    c,
		client:  eventspb.NewDomainNotifierClient(c.cc),
		opts:    opts,
		session: opts.Session,
		out:     make(chan Event, eventBuffer),
		cancel:  cancel,
		renewed: make(chan struct{}, 1),
	}
	go s.renewLoop(ctx)
	go s.run(ctx)
	return s.out, nil
}

type subscriber struct {
	conn   *Conn
	client eventspb.DomainNotifierClient
	opts   SubscribeOptions
	out    chan Event
	cancel context.CancelFunc
	// renewed будит renewLoop после внепланового продления, чтобы он пересчитал срок.
	renewed chan struct{}

	mu      sync.Mutex
	session Session
	stopErr error
}

func (s *subscriber) currentSession() Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.session
}

// stop останавливает подписку с причиной: run выдаст KindStopped и закроет канал.
func (s *subscriber) stop(err error) {
	s.mu.Lock()
	if s.stopErr == nil {
		s.stopErr = err
	}
	s.mu.Unlock()
	s.cancel()
}

func (s *subscriber) stopped() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopErr
}

// renew продлевает токен. ErrLoginRequired останавливает подписку.
func (s *subscriber) renew(ctx context.Context) error {
	cur := s.currentSession()
	next, err := s.conn.Renew(ctx, cur, s.opts.Now())
	if err != nil {
		if errors.Is(err, ErrLoginRequired) {
			s.stop(err)
		}
		return err
	}
	s.mu.Lock()
	s.session = next
	s.mu.Unlock()
	if s.opts.OnSession != nil {
		s.opts.OnSession(next)
	}
	return nil
}

// renewLoop продлевает токен за RenewBefore до срока, как internal/ngp/renew.go.
// Открытый поток срок не перепроверяет (../ngp.axxon/BL/NativeBL/EventSender.cpp:159-219),
// но переоткрытие и пересборка индекса требуют живого токена.
func (s *subscriber) renewLoop(ctx context.Context) {
	backoff := s.opts.MinBackoff
	for {
		exp := s.currentSession().ExpiresAt
		if exp.IsZero() {
			// Срок неизвестен — продлевать нечего; ждём внепланового продления.
			select {
			case <-ctx.Done():
				return
			case <-s.renewed:
				continue
			}
		}
		t := time.NewTimer(renewWait(exp, s.opts.Now(), s.opts.RenewBefore))
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-s.renewed:
			t.Stop()
			continue
		case <-t.C:
		}
		if err := s.renew(ctx); err != nil {
			if ctx.Err() != nil || errors.Is(err, ErrLoginRequired) {
				return
			}
			slog.Warn("ngp: продление токена подписки не удалось", "subscription", s.opts.ID, "error", err)
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, s.opts.MaxBackoff)
			continue
		}
		backoff = s.opts.MinBackoff
	}
}

func (s *subscriber) run(ctx context.Context) {
	defer close(s.out)
	backoff := s.opts.MinBackoff
	for {
		confirmed, err := s.once(ctx)
		if stopErr := s.stopped(); stopErr != nil {
			// Канал буферизован; если подписчик не читает, событие остановки не ждём дольше отмены.
			select {
			case s.out <- Event{Kind: KindStopped, Err: stopErr}:
			default:
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		if confirmed {
			backoff = s.opts.MinBackoff
		}
		slog.Warn("ngp: подписка на события прервана, переоткрываем", "subscription", s.opts.ID,
			"error", err, "delay", backoff)
		// Половина задержки — случайная, чтобы экземпляры не переоткрывались хором.
		delay := backoff/2 + rand.N(backoff/2+1)
		if !sleepCtx(ctx, delay) {
			if s.stopped() != nil {
				continue
			}
			return
		}
		backoff = min(backoff*2, s.opts.MaxBackoff)
	}
}

// errSilence — разрыв по отсутствию пульса.
var errSilence = errors.New("ngp: нет пульса подписки")

// once открывает канал и читает его до разрыва. confirmed — канал прислал хотя бы один пакет.
func (s *subscriber) once(ctx context.Context) (confirmed bool, err error) {
	sctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	sess := s.currentSession()
	req := &eventspb.PullEventsRequest{SubscriptionId: s.opts.ID, Filters: whitelist()}
	stream, err := s.client.PullEvents(WithToken(sctx, sess.Token), req)
	if err != nil {
		return false, s.handleOpenError(ctx, err)
	}
	watchdog := time.AfterFunc(s.opts.HeartbeatTimeout, func() { cancel(errSilence) })
	defer watchdog.Stop()
	for {
		packet, err := stream.Recv()
		if err != nil {
			if cause := context.Cause(sctx); errors.Is(cause, errSilence) {
				return confirmed, errSilence
			}
			if ctx.Err() != nil {
				return confirmed, ctx.Err()
			}
			return confirmed, s.handleOpenError(ctx, err)
		}
		watchdog.Reset(s.opts.HeartbeatTimeout)
		if !confirmed {
			confirmed = true
			// Разрыв = полная сверка: события за разрыв NGP не повторяет
			// (../ngp.axxon/Notification/CommonNotificationCpp/include/CommonNotificationCpp/GenericEventSupplier.h:239-242).
			if !s.emit(sctx, Event{Kind: KindResync}) {
				continue
			}
		}
		if len(packet.GetItems()) == 0 {
			// Пустой пакет — пульс (../ngp.axxon/BL/NativeBL/EventSupplier.cpp:127-130).
			s.emit(sctx, Event{Kind: KindHeartbeat})
			continue
		}
		for _, item := range packet.GetItems() {
			ev, ok := convertEvent(item)
			if !ok {
				continue
			}
			if !s.emit(sctx, ev) {
				break
			}
		}
	}
}

// handleOpenError разбирает отказ канала. ALREADY_EXISTS — старый канал с нашим id ещё жив
// (../ngp.axxon/BL/NativeBL/NotifierImpl.h:211-218): убираем его сами, id принадлежит экземпляру.
// UNAUTHENTICATED — продлеваем токен; не вышло — подписка остановлена.
func (s *subscriber) handleOpenError(ctx context.Context, err error) error {
	switch status.Code(err) {
	case codes.AlreadyExists:
		dctx, cancel := context.WithTimeout(ctx, s.conn.timeout)
		defer cancel()
		_, derr := s.client.DisconnectEventChannel(WithToken(dctx, s.currentSession().Token),
			&eventspb.DisconnectEventChannelRequest{SubscriptionId: s.opts.ID})
		if derr != nil {
			slog.Warn("ngp: не удалось убрать старый канал подписки", "subscription", s.opts.ID, "error", derr)
		}
	case codes.Unauthenticated:
		if rerr := s.renew(ctx); rerr == nil {
			select {
			case s.renewed <- struct{}{}:
			default:
			}
		}
	}
	return err
}

// emit отдаёт событие подписчику; false — канал этого открытия закрыт.
func (s *subscriber) emit(ctx context.Context, ev Event) bool {
	select {
	case s.out <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

func whitelist() *eventspb.EventFilters {
	include := make([]*eventspb.EventFilter, 0, len(subscriptionTypes))
	for _, t := range subscriptionTypes {
		include = append(include, &eventspb.EventFilter{EventType: t})
	}
	return &eventspb.EventFilters{Include: include}
}

// convertEvent переводит событие NGP в Event. Типы вне белого списка и тела другого типа пропускаются.
// Поля — по таблице Н-29 (docs/dev-notes/ngp-ответы-0.3.md:69-95).
func convertEvent(item *eventspb.Event) (Event, bool) {
	if isCacheService(item) {
		return Event{}, false
	}
	ev := Event{External: item.GetExternal()}
	switch item.GetEventType() {
	case eventspb.EEventType_ET_ConfigChangedEvent:
		m := &eventspb.ConfigChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Node, ev.Etag = KindConfig, SourceConfig, m.GetName(), m.GetNodeName(), m.GetEtag()
		ev.Type = m.GetType()
		ev.Action = action(m.GetAction().String())
	case eventspb.EEventType_ET_SharedConfigChangedEvent:
		m := &eventspb.SharedConfigChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Etag = KindConfig, SourceShared, m.GetName(), m.GetEtag()
		ev.Action = action(m.GetAction().String())
	case eventspb.EEventType_ET_CameraChangedEvent:
		m := &eventspb.CameraChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Action = KindTopology, SourceCamera, m.GetId(), action(m.GetAction().String())
	case eventspb.EEventType_ET_ComponentChangedEvent:
		m := &eventspb.ComponentChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Action = KindTopology, SourceComponent, m.GetId(), action(m.GetAction().String())
	case eventspb.EEventType_ET_ArchiveChangedEvent:
		m := &eventspb.ArchiveChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Action = KindTopology, SourceArchive, m.GetId(), action(m.GetAction().String())
	case eventspb.EEventType_ET_GroupMembershipChangedEvent:
		m := &eventspb.GroupMembershipChangedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name = KindTopology, SourceMembership, m.GetGroupId()
	case eventspb.EEventType_ET_HostStatusChangedEvent:
		// Тело — HostStatus (../ngp.axxon/BL/NativeBL/NodeStatesWatchdog.cpp:501-531).
		m := &eventspb.HostStatus{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Node = KindState, SourceHost, m.GetNodeName(), m.GetNodeName()
		ev.Link, ev.Domain = hostLink(m.GetStatus()), m.GetDomain()
	case eventspb.EEventType_ET_ObjectActivatedEvent:
		// ../ngp.axxon/BL/NativeBL/StateEventsBroker.cpp:24-65: точка доступа — object_id_ext.access_point.
		m := &eventspb.ObjectActivatedEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Node = KindState, SourceActivated, m.GetObjectIdExt().GetAccessPoint(), m.GetNodeInfo().GetName()
		ev.Link = "offline"
		if m.GetIsActivated() {
			ev.Link = "online"
		}
	case eventspb.EEventType_ET_CameraArmStateEvent:
		m := &eventspb.CameraArmStateEvent{}
		if !unpack(item, m) {
			return Event{}, false
		}
		ev.Kind, ev.Source, ev.Name, ev.Node = KindArm, SourceArm, m.GetCamera().GetAccessPoint(), m.GetNodeInfo().GetName()
		switch m.GetState() {
		case eventspb.CameraArmStateEvent_CS_Disarm:
			ev.Action = Disarm
		case eventspb.CameraArmStateEvent_CS_Arm:
			ev.Action = Arm
		case eventspb.CameraArmStateEvent_CS_ArmPrivate:
			ev.Action, ev.Login = ArmPrivate, m.GetInitiator()
		default:
			return Event{}, false
		}
	default:
		return Event{}, false
	}
	return ev, true
}

// Служебные элементы кэша состояний (Е1-1, Е1-8). NGP шлёт их с event_type исходного события,
// а тело и event_name — своего типа (../ngp.axxon/BL/NativeBL.common/include/common/PackEvent.h:20-23):
// префиксы CacheableEvent и WithdrawCachedEvent идут перед телом состояния, RenewCachedEvent{original} —
// повтор кэша раз в ~100 с (../ngp.axxon/BL/NativeBL/gRpcEventsFactory.h:74-117). Тело после префикса
// разбирается как обычно; повтор не несёт нового состояния, а отказ узла даёт тип 18 (И2).
var cacheServiceTypes = map[protoreflect.FullName]bool{
	(&eventspb.CacheableEvent{}).ProtoReflect().Descriptor().FullName():      true,
	(&eventspb.RenewCachedEvent{}).ProtoReflect().Descriptor().FullName():    true,
	(&eventspb.WithdrawCachedEvent{}).ProtoReflect().Descriptor().FullName(): true,
}

// isCacheService — элемент кэша по типу тела; event_name NGP совпадает с ним (PackEvent.h:20).
func isCacheService(item *eventspb.Event) bool {
	return item.GetBody() != nil && cacheServiceTypes[item.GetBody().MessageName()]
}

// unpack разбирает тело события. UnmarshalTo сверяет полное имя типа после последнего «/»,
// поэтому префикс URL типа неважен.
func unpack(item *eventspb.Event, msg proto.Message) bool {
	body := item.GetBody()
	if body == nil {
		return false
	}
	if err := body.UnmarshalTo(msg); err != nil {
		slog.Warn("ngp: тело события не разобрано", "type", item.GetEventType().String(), "error", err)
		return false
	}
	return true
}

// action — ADDED/CHANGED/REMOVED в нижнем регистре. Числовые значения у типов разные
// (у ConfigChangedEvent CHANGED=2, у CameraChangedEvent CHANGED=3), поэтому сравниваем имена.
func action(name string) string {
	switch name {
	case "ADDED", "CHANGED", "REMOVED":
		return strings.ToLower(name)
	}
	return ""
}

// TransientDomainSuffix — суффикс промежуточного домена узла при AddNode и DropNode (Д1-1).
const TransientDomainSuffix = "-TRANSIENT"

// DomainName — имя домена в HostStatus.domain по uid домена из снимка (domains/<имя>).
func DomainName(uid string) string { return strings.TrimPrefix(uid, "domains/") }

// hostLink — связь узла, как у Node.state в индексе (план 0.3, раздел 3.6).
func hostLink(st eventspb.HostStatus_EHostState) string {
	switch st {
	case eventspb.HostStatus_HOST_STARTED:
		return "online"
	case eventspb.HostStatus_HOST_STOPPED, eventspb.HostStatus_HOST_CRASHED:
		return "offline"
	}
	return "unknown"
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// renewWait — через сколько продлевать токен со сроком exp: за before до срока, а у токена,
// которому осталось меньше 2·before, — на половине остатка. Иначе при сроке жизни короче before
// (стенд: TokenTTL=2 с при before=1 мин) ожидание всегда ≤ 0, и каждый новый токен продлевается
// сразу же — шторм RenewSession2 (около 26 тыс. вызовов за 4 с в сценарии «токен короче операции»).
func renewWait(exp, now time.Time, before time.Duration) time.Duration {
	left := exp.Sub(now)
	if left <= 0 {
		return 0
	}
	if left < 2*before {
		return left / 2
	}
	return left - before
}
