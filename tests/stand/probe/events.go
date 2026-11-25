package main

// Волна Е1 плана docs/plans/С-проверки-на-стенде.md: журнал событий PullEvents одного узла.
// Шаг 1 — без записи в стенд: простой поток (пакеты, пульс, offers драйвера, Д11-3),
// keepalive клиента 60 с на простаивающем соединении (С-11), что приходит сразу после
// открытия (П3-13, П-С-12), разрыв и переоткрытие с тем же subscription_id и двойное
// открытие (П3-1). Журнал — JSONL в каталоге -events-out: строка на пакет со всеми
// событиями в protojson. Токены не печатаются и в журнал не попадают.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

// evTypesAdapter — белый список адаптера (internal/ngp/events.go, subscriptionTypes) плюс
// тип 4 IpDeviceStateChangedEvent, которого адаптер не берёт (В-26 «б»), — для П3-4 и П3-10.
var evTypesAdapter = []eventspb.EEventType{
	eventspb.EEventType_ET_ConfigChangedEvent,
	eventspb.EEventType_ET_SharedConfigChangedEvent,
	eventspb.EEventType_ET_CameraChangedEvent,
	eventspb.EEventType_ET_ComponentChangedEvent,
	eventspb.EEventType_ET_ArchiveChangedEvent,
	eventspb.EEventType_ET_GroupMembershipChangedEvent,
	eventspb.EEventType_ET_HostStatusChangedEvent,
	eventspb.EEventType_ET_ObjectActivatedEvent,
	eventspb.EEventType_ET_IpDeviceStateChangedEvent,
}

// evFilters — фильтр подписки: adapter — список выше, all — все типы перечисления, кроме 0.
func evFilters(mode string) *eventspb.EventFilters {
	var types []eventspb.EEventType
	if mode == "all" {
		for n := range eventspb.EEventType_name {
			if n != 0 {
				types = append(types, eventspb.EEventType(n))
			}
		}
		sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	} else {
		types = evTypesAdapter
	}
	inc := make([]*eventspb.EventFilter, 0, len(types))
	for _, t := range types {
		inc = append(inc, &eventspb.EventFilter{EventType: t})
	}
	return &eventspb.EventFilters{Include: inc}
}

// evJournal пишет строки JSONL; все потоки пробы — в один файл, порядок строк — порядок прихода.
type evJournal struct {
	mu    sync.Mutex
	f     *os.File
	start time.Time
}

func (j *evJournal) at() string { return fmt.Sprintf("t=%6.1fs", time.Since(j.start).Seconds()) }

func (j *evJournal) write(rec map[string]any) {
	now := time.Now()
	rec["t"] = now.Format(time.RFC3339Nano)
	rec["s"] = float64(now.Sub(j.start).Milliseconds()) / 1000
	b, err := json.Marshal(rec)
	if err != nil {
		b, _ = json.Marshal(map[string]any{"t": rec["t"], "kind": "error", "err": err.Error()})
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.f.Write(append(b, '\n'))
}

// note — строка журнала и та же строка на экран.
func (j *evJournal) note(stream, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Printf("%s %-6s %s\n", j.at(), stream, msg)
	j.write(map[string]any{"kind": "note", "stream": stream, "msg": msg})
}

// evItem — событие пакета для журнала: заголовок отдельно, тело — protojson.
func evItem(it *eventspb.Event) map[string]any {
	m := map[string]any{
		"type":     it.GetEventType().String(),
		"name":     it.GetEventName(),
		"subjects": it.GetSubjects(),
		"external": it.GetExternal(),
	}
	if it.GetMask() != 0 {
		m["mask"] = it.GetMask()
	}
	if b := it.GetBody(); b != nil {
		raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(b)
		if err != nil {
			m["body_err"] = err.Error()
			m["body_type"] = b.GetTypeUrl()
		} else {
			m["body"] = json.RawMessage(raw)
		}
	}
	return m
}

// evStream — один открытый PullEvents и его счётчики.
type evStream struct {
	name, id string
	mu       sync.Mutex
	opened   time.Time
	packets  int
	empty    int
	items    int
	first    time.Time
	last     time.Time
	gaps     []time.Duration
	kinds    map[string]int
	ended    string
	endedAt  time.Time
	done     chan struct{}
	cancel   context.CancelFunc
}

type evProbe struct {
	j      *evJournal
	ev     eventspb.DomainNotifierClient
	filter *eventspb.EventFilters
}

// open открывает PullEvents; ошибка открытия возвращается, поток не создаётся.
// Ошибку NGP отдаёт на первом Recv, поэтому open ждёт первый пакет или конец до wait.
func (p *evProbe) open(ctx context.Context, name, id, tok string, wait time.Duration) (*evStream, error) {
	sctx, cancel := context.WithCancel(ctx)
	s := &evStream{name: name, id: id, kinds: map[string]int{}, done: make(chan struct{}), cancel: cancel, opened: time.Now()}
	cs, err := p.ev.PullEvents(withTok(sctx, tok), &eventspb.PullEventsRequest{SubscriptionId: id, Filters: p.filter})
	if err != nil {
		cancel()
		return nil, err
	}
	p.j.write(map[string]any{"kind": "open", "stream": name, "id": id})
	firstOrEnd := make(chan struct{})
	go p.read(s, cs, firstOrEnd)
	select {
	case <-firstOrEnd:
	case <-time.After(wait):
	}
	s.mu.Lock()
	ended := s.ended
	s.mu.Unlock()
	if ended != "" && s.packets == 0 {
		return nil, fmt.Errorf("%s", ended)
	}
	return s, nil
}

func (p *evProbe) read(s *evStream, cs grpc.ServerStreamingClient[eventspb.Events], firstOrEnd chan struct{}) {
	defer close(s.done)
	signalled := false
	signal := func() {
		if !signalled {
			signalled = true
			close(firstOrEnd)
		}
	}
	for {
		pk, err := cs.Recv()
		now := time.Now()
		s.mu.Lock()
		if err != nil {
			st := status.Convert(err)
			s.ended, s.endedAt = fmt.Sprintf("%v %q", st.Code(), st.Message()), now
			s.mu.Unlock()
			p.j.write(map[string]any{"kind": "closed", "stream": s.name, "code": st.Code().String(), "msg": st.Message()})
			signal()
			return
		}
		if s.packets == 0 {
			s.first = now
		} else {
			s.gaps = append(s.gaps, now.Sub(s.last))
		}
		s.packets++
		s.last = now
		items := pk.GetItems()
		if len(items) == 0 {
			s.empty++
		}
		s.items += len(items)
		rec := map[string]any{"kind": "packet", "stream": s.name, "n": s.packets, "since_open_ms": now.Sub(s.opened).Milliseconds()}
		if len(items) > 0 {
			out := make([]map[string]any, 0, len(items))
			for _, it := range items {
				out = append(out, evItem(it))
				k := it.GetEventType().String()
				if n := it.GetEventName(); n != "" {
					k += " " + strings.TrimPrefix(n, "axxonsoft.bl.events.")
				}
				if it.GetExternal() {
					k += " external"
				}
				s.kinds[k]++
			}
			rec["items"] = out
		}
		first := s.packets == 1
		s.mu.Unlock()
		p.j.write(rec)
		if first {
			fmt.Printf("%s %-6s первый пакет через %d мс, событий %d\n", p.j.at(), s.name, now.Sub(s.opened).Milliseconds(), len(items))
		} else if len(items) > 0 {
			fmt.Printf("%s %-6s пакет %d: событий %d\n", p.j.at(), s.name, s.packets, len(items))
		}
		signal()
	}
}

func (p *evProbe) report(s *evStream) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Printf("== поток %s (%s)\n", s.name, s.id)
	fmt.Printf("  пакетов %d, пустых %d, событий %d\n", s.packets, s.empty, s.items)
	if s.packets > 0 {
		fmt.Printf("  первый пакет через %d мс после открытия, последний t=%.1fs\n",
			s.first.Sub(s.opened).Milliseconds(), s.last.Sub(p.j.start).Seconds())
	}
	if len(s.gaps) > 0 {
		g := append([]time.Duration(nil), s.gaps...)
		sort.Slice(g, func(a, b int) bool { return g[a] < g[b] })
		q := func(f float64) time.Duration { return g[int(f*float64(len(g)-1))].Round(time.Millisecond) }
		fmt.Printf("  промежутки между пакетами: min %v, медиана %v, p95 %v, max %v\n", q(0), q(0.5), q(0.95), q(1))
	}
	keys := make([]string, 0, len(s.kinds))
	for k := range s.kinds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("  %5d  %s\n", s.kinds[k], k)
	}
	if s.ended != "" {
		fmt.Printf("  закрыт t=%.1fs: %s\n", s.endedAt.Sub(p.j.start).Seconds(), s.ended)
	} else {
		fmt.Println("  открыт")
	}
}

// reopen пытается открыть id, пока не выйдет или не пройдёт limit; печатает каждый отказ.
func (p *evProbe) reopen(ctx context.Context, name, id, tok string, step, limit time.Duration) (*evStream, time.Duration) {
	t0 := time.Now()
	for try := 1; ; try++ {
		s, err := p.open(ctx, name, id, tok, 3*time.Second)
		if err == nil {
			p.j.note(name, "открыт с попытки %d через %d мс после начала переоткрытия", try, time.Since(t0).Milliseconds())
			return s, time.Since(t0)
		}
		p.j.note(name, "попытка %d через %d мс: %v", try, time.Since(t0).Milliseconds(), err)
		if time.Since(t0) > limit {
			return nil, time.Since(t0)
		}
		time.Sleep(step)
	}
}

func (p *evProbe) sleepUntil(sec float64) {
	if d := time.Until(p.j.start.Add(time.Duration(sec * float64(time.Second)))); d > 0 {
		time.Sleep(d)
	}
}

// idleConn следит за состоянием соединения без потоков с keepalive клиента (С-11).
func idleConn(j *evJournal, addr, name, ca string, ka time.Duration) *grpc.ClientConn {
	cc := dialOpts(addr, name, ca, grpc.WithKeepaliveParams(keepalive.ClientParameters{
		Time: ka, Timeout: 20 * time.Second, PermitWithoutStream: true}))
	go func() {
		st := cc.GetState()
		for {
			j.write(map[string]any{"kind": "conn_state", "stream": "IDLE", "state": st.String()})
			fmt.Printf("%s %-6s соединение: %s\n", j.at(), "IDLE", st)
			if !cc.WaitForStateChange(context.Background(), st) {
				return
			}
			st = cc.GetState()
			if st == connectivity.Shutdown {
				return
			}
		}
	}()
	return cc
}

// probeEvents — шаг 1 волны Е1, без записи в стенд.
func probeEvents(addr, name, ca string, creds map[string]string, out, mode string, dur, ka time.Duration) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("events-%s-%s.jsonl", name, start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== Е1 шаг 1: старт %s, журнал %s, фильтр %s, длительность %v, keepalive клиента %v\n",
		start.Format(time.RFC3339), path, mode, dur, ka)
	j.write(map[string]any{"kind": "start", "node": name, "addr": addr, "filter": mode, "dur_s": dur.Seconds(), "keepalive_s": ka.Seconds()})

	cc := dialOpts(addr, name, ca, grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: ka, Timeout: 20 * time.Second}))
	defer cc.Close()
	auth := authpb.NewAuthenticationServiceClient(cc)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lctx, lc := context.WithTimeout(ctx, 30*time.Second)
	// Системная учётка — как у подписки бакенда (К-32).
	r, err := auth.AuthenticateEx2(lctx, &authpb.AuthenticateRequest{
		UserName: creds["CONFIGURATOR_SYSTEM_NGP_USER"], Password: creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"]})
	lc()
	if err != nil || r.GetTokenValue() == "" {
		fail("вход системной учётки: %v %v", err, r.GetErrorCode())
	}
	tok := r.GetTokenValue()
	j.note("-", "вход системной учётки: expires_in=%d", r.GetExpiresIn())
	// Продление раз в 4 мин: потоки, открытые позже, и унарные вызовы идут с живым токеном.
	var tokMu sync.Mutex
	curTok := func() string { tokMu.Lock(); defer tokMu.Unlock(); return tok }
	go func() {
		t := time.NewTicker(4 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				rc, c := context.WithTimeout(ctx, 30*time.Second)
				nr, err := auth.RenewSession2(withTok(rc, curTok()), &authpb.RenewSessionRequest{})
				c()
				if err != nil {
					j.note("-", "RenewSession2: %v", err)
					continue
				}
				tokMu.Lock()
				tok = nr.GetTokenValue()
				tokMu.Unlock()
				j.note("-", "токен продлён")
			}
		}
	}()

	idle := idleConn(j, addr, name, ca, ka)
	defer idle.Close()
	unary := func(label string) {
		c, cl := context.WithTimeout(ctx, 30*time.Second)
		defer cl()
		_, err := securitypb.NewSecurityServiceClient(idle).GetRestrictedConfig(withTok(c, curTok()), &securitypb.GetRestrictedConfigRequest{})
		st := status.Convert(err)
		j.note("IDLE", "%s: GetRestrictedConfig %v %q, состояние %s", label, st.Code(), st.Message(), idle.GetState())
	}
	unary("в начале")

	p := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(cc), filter: evFilters(mode)}
	stamp := start.UnixNano()

	// A — основной поток на всё время пробы (С-11 под потоком, Д11-3, П3-13, П-С-12).
	a, err := p.open(ctx, "A", fmt.Sprintf("cfg-probe-e1-A-%d", stamp), curTok(), 10*time.Second)
	if err != nil {
		fail("поток A: %v", err)
	}

	// B — разрыв со стороны клиента и переоткрытие с тем же id (П3-1).
	idB := fmt.Sprintf("cfg-probe-e1-B-%d", stamp)
	p.sleepUntil(20)
	b1, err := p.open(ctx, "B1", idB, curTok(), 10*time.Second)
	if err != nil {
		j.note("B1", "открыть не удалось: %v", err)
	}
	var b2, b3, b4, c1 *evStream
	if b1 != nil {
		p.sleepUntil(40)
		// Двойное открытие при живом B1.
		if s, err := p.open(ctx, "B2dup", idB, curTok(), 5*time.Second); err != nil {
			j.note("B2dup", "второе открытие при живом B1: %v", err)
		} else {
			b2 = s
			j.note("B2dup", "второе открытие при живом B1 принято")
		}
		p.sleepUntil(60)
		j.note("B1", "клиент отменяет поток (RST_STREAM)")
		b1.cancel()
		<-b1.done
		b3, _ = p.reopen(ctx, "B3", idB, curTok(), 50*time.Millisecond, 120*time.Second)
	}
	// C — то же, но разрыв закрытием всего соединения (TCP), как при падении процесса бакенда.
	p.sleepUntil(200)
	idC := fmt.Sprintf("cfg-probe-e1-C-%d", stamp)
	ccC := dialOpts(addr, name, ca)
	pc := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(ccC), filter: p.filter}
	if c1, err = pc.open(ctx, "C1", idC, curTok(), 10*time.Second); err != nil {
		j.note("C1", "открыть не удалось: %v", err)
	} else {
		p.sleepUntil(215)
		j.note("C1", "клиент закрывает соединение целиком")
		ccC.Close()
		<-c1.done
		b4, _ = p.reopen(ctx, "C2", idC, curTok(), 50*time.Millisecond, 120*time.Second)
	}

	p.sleepUntil(dur.Seconds())
	unary("в конце")
	fmt.Println("== итог")
	for _, s := range []*evStream{a, b1, b2, b3, c1, b4} {
		if s != nil {
			p.report(s)
		}
	}
	j.note("-", "конец, журнал %s", path)
}
