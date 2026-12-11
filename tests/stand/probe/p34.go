package main

// Проба исследования 3.4 «Расписания»: временные зоны NGP (TimeZoneManager) и их исполнение макросами.
// ЗАПИСЬ: создаёт и удаляет только временные зоны с именем probe-p34-* и макросы probe-p33-*;
// ставит и снимает охрану камеры 1 набора (в конце — снята); запись — только камера 2
// (постоянная запись, см. p33b.go). Только чтение — фаза read.
//
//	go run ./tests/stand/probe -p34 -p34-phases read,zone,gate,start
//
// Фазы:
//   read  — GetTimeZone и GetHostTimeZone на двух узлах, ListTimeZones FULL: что уже есть на стенде.
//   zone  — зона из одного абсолютного интервала (+15 с, длина 15 с): TimeZoneEvent BEGINNING/ENDING
//           на каждом узле, форма чтения ListTimeZones; затем зона недели (день недели сегодня, ЧЧ:ММ).
//   gate  — макрос режима time_zone с условием «охрана камеры 1»: охрана до, во время и после зоны —
//           запускается ли макрос только внутри зоны; ручной LaunchMacro вне зоны.
//   start   — макрос с условием TimeZoneMacroCondition BEGINNING: где и когда он запускается (Node1 и Node2, П-С-135).
//   rewrite — П-С-136: перепись листьев действующей зоны (чисто и одновременно с ChangeMacros ×20), зона-импульс,
//             макрос time_zone со ссылкой на несуществующую зону.
//   gatestart — П-3 (В-157): макрос режима time_zone{затвор} с условием TimeZoneMacroCondition BEGINNING
//             зоны старта; граница старта при закрытом затворе (+15 с) и при открытом (+40 с).
//   t14     — сценарий T-14 через бакенд (p34t14.go): только с бакендами scripts/accept-stand.sh (STAND_CMD).
//   clean   — удалить зоны probe-p34-* и макросы probe-p33-*, снять охрану.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	tzpb "configurator-backend/gen/ngp/axxonsoft/bl/tz"
	"configurator-backend/internal/ngp"
)

const p34Prefix = "probe-p34-"

// p34Raw — печатать событие MacroEvent целиком (guid события, subjects, node): различить один запуск
// и запуск на каждом узле. Включает флаг -p34-raw.
var p34Raw bool

var p34AllPhases = []string{"read", "zone", "gate", "start", "rewrite", "gatestart", "t14", "clean"}

type p34Ev struct {
	at   time.Time
	node string
	kind string // tz, macro, arm
	text string
	id   string
	// started, evGUID, execNode — у MacroEvent AEP_STARTED: guid события и узел-исполнитель
	// (одно событие видят подписки обоих узлов, на втором — external).
	started  bool
	evGUID   string
	execNode string
}

type p34Probe struct {
	*p33bProbe
	creds   map[string]string
	tz, tz2 tzpb.TimeZoneManagerClient
	dom2    domainpb.DomainServiceClient
	dom     domainpb.DomainServiceClient
	mu2     sync.Mutex
	ev      []p34Ev
}

func (p *p34Probe) reauth() {
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := p.n.conn.Authenticate(c, p.creds["CONFIGURATOR_DEV_NGP_USER"], p.creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if err != nil {
		p.say("reauth %s: %s", p.n.name, r1Err(err))
		return
	}
	p.n.admin = s.Token
}

func probeP34(nodes, creds map[string]string, phases, via, via2 string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	n2 := r2Dial(nodes, creds, via2)
	defer n2.close()
	base := &p33Probe{n: n, logic: logicpb.NewLogicServiceClient(n.cc), groups: groupspb.NewGroupManagerClient(n.cc),
		t0: time.Now(), tag: time.Now().Format("150405")}
	p := &p34Probe{p33bProbe: &p33bProbe{p33Probe: base, n2: n2, logic2: logicpb.NewLogicServiceClient(n2.cc)},
		creds: creds,
		tz:    tzpb.NewTimeZoneManagerClient(n.cc), tz2: tzpb.NewTimeZoneManagerClient(n2.cc),
		dom: domainpb.NewDomainServiceClient(n.cc), dom2: domainpb.NewDomainServiceClient(n2.cc)}
	want := map[string]bool{"clean": true}
	if strings.TrimSpace(phases) == "" {
		for _, ph := range p34AllPhases {
			want[ph] = true
		}
	}
	for _, ph := range strings.Split(phases, ",") {
		want[strings.TrimSpace(ph)] = true
	}
	fmt.Printf("== -p34 %s; фазы %v; узлы %s, %s; пояс машины пробы %s\n", time.Now().Format(time.RFC3339), phases, via, via2, time.Now().Format("-0700 MST"))
	stop1 := p.sub(n, "N1")
	defer stop1()
	stop2 := p.sub(n2, "N2")
	defer stop2()
	for _, ph := range p34AllPhases {
		if !want[ph] {
			continue
		}
		fmt.Printf("\n=== %s\n", ph)
		func() {
			defer func() {
				if v := recover(); v != nil {
					p.say("фаза %s прервана паникой: %v", ph, v)
				}
			}()
			switch ph {
			case "read":
				p.read()
			case "zone":
				p.zone()
			case "gate":
				p.gate()
			case "start":
				p.start()
			case "rewrite":
				p.rewrite()
			case "gatestart":
				p.gateStart()
			case "t14":
				p.t14()
			case "clean":
				p.reauth()
				p.cleanZones()
				p.clean()
				p.disarmAll()
			}
		}()
	}
}

func (p *p34Probe) sub(n *r2Node, label string) func() {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), n.admin))
	client := eventspb.NewDomainNotifierClient(n.cc)
	id := fmt.Sprintf("cfg-probe-p34-%s-%s", label, p.tag)
	var inc []*eventspb.EventFilter
	for _, t := range []eventspb.EEventType{eventspb.EEventType_ET_TimeZoneEvent, eventspb.EEventType_ET_MacroEvent,
		eventspb.EEventType_ET_CameraArmStateEvent} {
		inc = append(inc, &eventspb.EventFilter{EventType: t})
	}
	st, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: &eventspb.EventFilters{Include: inc}})
	if err != nil {
		p.say("PullEvents %s: %s — без событий", label, r1Err(err))
		return cancel
	}
	go func() {
		for {
			pk, err := st.Recv()
			if err != nil {
				if ctx.Err() == nil {
					p.say("PullEvents %s закрыт: %s", label, r1Err(err))
				}
				return
			}
			now := time.Now()
			for _, it := range pk.GetItems() {
				p.add34(now, label, it)
			}
		}
	}()
	time.Sleep(2 * time.Second)
	p.mu2.Lock()
	p.ev = nil
	p.mu2.Unlock()
	p.say("PullEvents %s открыт", label)
	return func() {
		cancel()
		disconnect(client, n.admin, id)
	}
}

func (p *p34Probe) add34(now time.Time, node string, it *eventspb.Event) {
	e := p34Ev{at: now, node: node}
	msg, err := it.GetBody().UnmarshalNew()
	if err != nil {
		return
	}
	switch m := msg.(type) {
	case *tzpb.TimeZoneEvent:
		e.kind, e.id = "tz", m.GetId()
		e.text = fmt.Sprintf("%s node=%s time=%s", m.GetBoundary(), m.GetNodeName(), m.GetTime().AsTime().Format("15:04:05.000Z"))
	case *eventspb.MacroEvent:
		e.kind, e.id = "macro", m.GetMacro().GetGuid()
		e.started, e.evGUID, e.execNode = m.GetPhase() == eventspb.MacroEvent_AEP_STARTED, m.GetGuid(), m.GetNodeInfo().GetName()
		e.text = fmt.Sprintf("%s %s init=%s", m.GetActionType(), m.GetPhase(), m.GetInitiatorType())
		if p34Raw {
			raw, _ := protojson.Marshal(it)
			e.text += " raw=" + string(raw)
		}
	case *eventspb.CameraArmStateEvent:
		e.kind = "arm"
		e.text = m.GetCamera().GetAccessPoint() + " " + m.GetState().String()
	default:
		raw, _ := protojson.Marshal(msg)
		e.kind, e.text = "other", string(raw)
	}
	p.mu2.Lock()
	p.ev = append(p.ev, e)
	p.mu2.Unlock()
}

func (p *p34Probe) show(t time.Time, kind, id string) {
	p.mu2.Lock()
	defer p.mu2.Unlock()
	n := 0
	for _, e := range p.ev {
		if e.at.After(t) && e.kind == kind && (id == "" || strings.EqualFold(e.id, id)) {
			p.say("  %s +%.1fs %s %s", e.node, e.at.Sub(t).Seconds(), e.kind, e.text)
			n++
		}
	}
	if n == 0 {
		p.say("  событий %s нет", kind)
	}
}

func (p *p34Probe) tzCtx(n *r2Node) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ngp.WithToken(context.Background(), n.admin), 30*time.Second)
}

// --- read ---

func (p *p34Probe) read() {
	for i, c := range []tzpb.TimeZoneManagerClient{p.tz, p.tz2} {
		n := []*r2Node{p.n, p.n2}[i]
		ctx, cancel := p.tzCtx(n)
		r, err := c.GetTimeZone(ctx, &tzpb.GetTimeZoneRequest{})
		if err != nil {
			p.say("%s GetTimeZone: %s", n.name, r1Err(err))
		} else {
			p.say("%s GetTimeZone: current=%v dst_off=%v доступных=%d", n.name, r.GetCurrentTimezone(), r.GetDaylightSavingModeOff(), len(r.GetAvailableTimezones()))
		}
		d := []domainpb.DomainServiceClient{p.dom, p.dom2}[i]
		for _, node := range []string{"", "Node1", "Node2"} {
			h, err := d.GetHostTimeZone(ctx, &domainpb.GetHostTimeZoneRequest{NodeName: node})
			p.say("%s GetHostTimeZone(%q): %v %s", n.name, node, h.GetTimeZone(), r1ErrOK(err))
		}
		cancel()
	}
	ctx, cancel := p.tzCtx(p.n)
	defer cancel()
	r, err := p.tz.ListTimeZones(ctx, &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_FULL})
	if err != nil {
		p.say("ListTimeZones: %s", r1Err(err))
		return
	}
	p.say("ListTimeZones FULL: %d зон", len(r.GetItems()))
	for _, z := range r.GetItems() {
		b, _ := protojson.Marshal(z)
		s := string(b)
		if len(s) > 600 {
			s = s[:600] + "…"
		}
		p.say("  %s", s)
	}
}

// --- zone ---

func p34Abs(t time.Time) *tzpb.TZStartPoint {
	return &tzpb.TZStartPoint{Year: int32(t.Year()), Month: int32(t.Month()), DayOfMonth: int32(t.Day()), DayOfWeek: -1,
		Hour: int32(t.Hour()), Minute: int32(t.Minute()), Second: int32(t.Second()), Millisecond: 0}
}

func (p *p34Probe) addZone(name string, iv ...*tzpb.TZInterval) string {
	id := p32UUID()
	for _, i := range iv {
		i.Id = p32UUID()
	}
	ctx, cancel := p.tzCtx(p.n)
	defer cancel()
	start := time.Now()
	_, err := p.tz.ChangeTimeZones(ctx, &tzpb.ChangeTimeZonesRequest{AddedZones: []*tzpb.TimeZone{{Id: id, Name: p34Prefix + p.tag + "-" + name, Intervals: iv}}})
	p.say("ChangeTimeZones added %s: %s за %d мс", name, r1ErrOK(err), time.Since(start).Milliseconds())
	if err != nil {
		return ""
	}
	return id
}

func (p *p34Probe) readZone(id string) {
	for i, c := range []tzpb.TimeZoneManagerClient{p.tz, p.tz2} {
		n := []*r2Node{p.n, p.n2}[i]
		ctx, cancel := p.tzCtx(n)
		r, err := c.BatchGetZones(ctx, &tzpb.BatchGetTimeZonesRequest{ZoneIds: []string{id}})
		cancel()
		if err != nil {
			p.say("%s BatchGetZones: %s", n.name, r1Err(err))
			continue
		}
		b, _ := protojson.Marshal(r)
		p.say("%s BatchGetZones: %s", n.name, string(b))
	}
}

func (p *p34Probe) zone() {
	now := time.Now().Truncate(time.Second)
	t0 := now
	begin := now.Add(15 * time.Second)
	id := p.addZone("abs", &tzpb.TZInterval{Start: p34Abs(begin), LengthSeconds: 15})
	if id == "" {
		return
	}
	p.readZone(id)
	p.say("--- Z1 абсолютный интервал %s + 15 с; ждём 40 с", begin.Format("15:04:05"))
	time.Sleep(40 * time.Second)
	p.show(t0, "tz", id)

	// Зона недели: сегодня, начало через 20 с, длина 10 с. day_of_week 1 — понедельник, 7 — воскресенье.
	now = time.Now().Truncate(time.Second)
	t1 := now
	begin = now.Add(20 * time.Second)
	dow := int32(begin.Weekday())
	if dow == 0 {
		dow = 7
	}
	wk := &tzpb.TZInterval{Start: &tzpb.TZStartPoint{Year: -1, Month: -1, DayOfMonth: -1, DayOfWeek: dow,
		Hour: int32(begin.Hour()), Minute: int32(begin.Minute()), Second: int32(begin.Second()), Millisecond: -1}, LengthSeconds: 10}
	id2 := p.addZone("week", wk)
	if id2 == "" {
		return
	}
	p.readZone(id2)
	p.say("--- Z2 неделя: day_of_week=%d %s + 10 с; ждём 35 с", dow, begin.Format("15:04:05"))
	time.Sleep(35 * time.Second)
	p.show(t1, "tz", id2)

	// Правка интервала посреди зоны: удалить зону во время действия — приходит ли ENDING.
	now = time.Now().Truncate(time.Second)
	t2 := now
	id3 := p.addZone("rm", &tzpb.TZInterval{Start: p34Abs(now.Add(5 * time.Second)), LengthSeconds: 60})
	if id3 == "" {
		return
	}
	time.Sleep(12 * time.Second)
	p.say("--- Z3 зона действует; удаляем её")
	ctx, cancel := p.tzCtx(p.n)
	_, err := p.tz.ChangeTimeZones(ctx, &tzpb.ChangeTimeZonesRequest{RemovedZones: []string{id3}})
	cancel()
	p.say("ChangeTimeZones removed: %s", r1ErrOK(err))
	time.Sleep(8 * time.Second)
	p.show(t2, "tz", id3)
}

// --- gate ---

func (p *p34Probe) gate() {
	p.disarmAll()
	now := time.Now().Truncate(time.Second)
	zid := p.addZone("gate", &tzpb.TZInterval{Start: p34Abs(now.Add(25 * time.Second)), LengthSeconds: 20})
	if zid == "" {
		return
	}
	id := p32UUID()
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("gate"),
		Mode:       &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: zid}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: p33bArmCond(eventspb.CameraArmStateEvent_CS_Arm)},
		Rules:      map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	if p.change("added gate", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	p.say("--- G зона %s +25…+45 с; охрана камеры 1 на +8, +33, +53; ручной запуск на +15", now.Add(25*time.Second).Format("15:04:05"))
	for _, at := range []int{8, 15, 33, 53} {
		time.Sleep(time.Until(now.Add(time.Duration(at) * time.Second)))
		if at == 15 {
			d, err := p.launchOnce(id)
			p.say("  +%d LaunchMacro вне зоны: %s за %d мс", at, r1ErrOK(err), d.Milliseconds())
			continue
		}
		p.arm(p33bCam1, true)
		p.say("  +%d охрана поставлена", at)
		time.Sleep(2 * time.Second)
		p.arm(p33bCam1, false)
	}
	time.Sleep(4 * time.Second)
	p.show(now, "tz", zid)
	p.show(now, "macro", id)
	p.change("removed gate", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
	p.disarmAll()
}

// --- start ---

func (p *p34Probe) start() {
	now := time.Now().Truncate(time.Second)
	zid := p.addZone("start", &tzpb.TZInterval{Start: p34Abs(now.Add(20 * time.Second)), LengthSeconds: 10})
	if zid == "" {
		return
	}
	id := p32UUID()
	tzc := func(b logicpb.TimeZoneMacroCondition_ETimezonesBoundary) *logicpb.MacroCondition {
		return &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Timezone{Timezone: &logicpb.TimeZoneMacroCondition{TimezoneId: zid, BoundaryCase: b}}}
	}
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("tzstart"), Mode: p33Common(true),
		Conditions: map[int32]*logicpb.MacroCondition{1: tzc(logicpb.TimeZoneMacroCondition_TB_BEGINING)},
		Rules:      map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	if p.change("added tzstart", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	if got := p.get(id); got != nil {
		b, _ := protojson.Marshal(got.GetConditions()[1])
		p.say("  чтение условия: %s", string(b))
	}
	p.say("--- S1 (действие на камере Node1) зона %s +20…+30 с; ждём 40 с", now.Add(20*time.Second).Format("15:04:05"))
	time.Sleep(time.Until(now.Add(40 * time.Second)))
	p.show(now, "tz", zid)
	p.show(now, "macro", id)
	p.change("removed tzstart", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})

	// S2 (П-С-135): то же условие BEGINNING, но действие на камере Node2 (охрана p33bCam3).
	p.disarmAll()
	now2 := time.Now().Truncate(time.Second)
	zid2 := p.addZone("start-n2", &tzpb.TZInterval{Start: p34Abs(now2.Add(20 * time.Second)), LengthSeconds: 10})
	if zid2 == "" {
		return
	}
	id2 := p32UUID()
	tzc2 := &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Timezone{Timezone: &logicpb.TimeZoneMacroCondition{
		TimezoneId: zid2, BoundaryCase: logicpb.TimeZoneMacroCondition_TB_BEGINING}}}
	m2 := &logicpb.MacroConfig{Guid: id2, Name: p.name("tzstart-n2"), Mode: p33Common(true),
		Conditions: map[int32]*logicpb.MacroCondition{1: tzc2},
		Rules:      map[int32]*logicpb.MacroRule{1: p34ArmAction(p33bCam3, true)}}
	if p.change("added tzstart-n2", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m2}}) != nil {
		return
	}
	p.say("--- S2 (П-С-135, действие на камере Node2 %s) зона %s +20…+30 с; ждём 40 с", p33bCam3, now2.Add(20*time.Second).Format("15:04:05"))
	time.Sleep(time.Until(now2.Add(40 * time.Second)))
	p.show(now2, "tz", zid2)
	p.show(now2, "macro", id2)
	p.show(now2, "arm", "")
	p.change("removed tzstart-n2", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id2}})
	p.disarmAll()
}

// --- gatestart (П-3 для В-157) ---

// gateStart проверяет связку затвора и старта по расписанию (ADR-032, Г2; Н-184): затвор открыт
// на +30…+55 с, границы старта — +15 с (затвор закрыт) и +40 с (затвор открыт). Ждём один запуск
// на домен на +40 с и ни одного на +15 с.
func (p *p34Probe) gateStart() {
	p.disarmAll()
	now := time.Now().Truncate(time.Second)
	gid := p.addZone("gs-gate", &tzpb.TZInterval{Start: p34Abs(now.Add(30 * time.Second)), LengthSeconds: 25})
	rid := p.addZone("gs-run",
		&tzpb.TZInterval{Start: p34Abs(now.Add(15 * time.Second)), LengthSeconds: 5},
		&tzpb.TZInterval{Start: p34Abs(now.Add(40 * time.Second)), LengthSeconds: 5})
	if gid == "" || rid == "" {
		return
	}
	id := p32UUID()
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("gatestart"),
		Mode: &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: gid}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: {Condition: &logicpb.MacroCondition_Timezone{Timezone: &logicpb.TimeZoneMacroCondition{
			TimezoneId: rid, BoundaryCase: logicpb.TimeZoneMacroCondition_TB_BEGINING}}}},
		Rules: map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	if p.change("added gatestart", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	p.say("--- GS затвор %s +30…+55 с; старт +15 с (затвор закрыт) и +40 с (затвор открыт); ждём 60 с", now.Add(30*time.Second).Format("15:04:05"))
	time.Sleep(time.Until(now.Add(60 * time.Second)))
	p.show(now, "tz", gid)
	p.show(now, "tz", rid)
	p.show(now, "macro", id)
	closed1, closed2 := p.countMacroIn(now.Add(10*time.Second), now.Add(28*time.Second), id)
	open1, open2 := p.countMacroIn(now.Add(35*time.Second), now.Add(55*time.Second), id)
	verdict := "НЕТ"
	if closed1+closed2 == 0 && open1+open2 == 1 {
		verdict = "ДА"
	}
	p.say("ИТОГ П-3: запусков при закрытом затворе Node1 %d, другой узел %d; при открытом Node1 %d, другой узел %d; затвор фильтрует старт и один запуск на домен — %s",
		closed1, closed2, open1, open2, verdict)
	p.change("removed gatestart", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
}

// countMacroIn считает различные запуски (AEP_STARTED) макроса id в окне [from, to) по узлу-исполнителю.
func (p *p34Probe) countMacroIn(from, to time.Time, id string) (n1, n2 int) {
	p.mu2.Lock()
	defer p.mu2.Unlock()
	seen := map[string]bool{}
	for _, e := range p.ev {
		if e.at.Before(from) || !e.at.Before(to) || e.kind != "macro" || !e.started || !strings.EqualFold(e.id, id) || seen[e.evGUID] {
			continue
		}
		seen[e.evGUID] = true
		if e.execNode == "Node1" {
			n1++
		} else {
			n2++
		}
	}
	return n1, n2
}

// --- rewrite (П-С-136) ---

func p34ArmCond(cam string, state eventspb.CameraArmStateEvent_ECameraArmState) *logicpb.MacroCondition {
	return &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Arm{Arm: &logicpb.ArmStateCondition{Zone: cam, State: state}}}
}

func p34ArmAction(cam string, on bool) *logicpb.MacroRule {
	return &logicpb.MacroRule{Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{
		Action: &logicpb.Action{Type: &logicpb.Action_ArmState{ArmState: &logicpb.ArmStateAction{Zone: cam, NewState: on}}}}}}
}

func (p *p34Probe) countMacro(since time.Time, id string) (n1, n2 int) {
	p.mu2.Lock()
	defer p.mu2.Unlock()
	for _, e := range p.ev {
		if e.at.After(since) && e.kind == "macro" && strings.EqualFold(e.id, id) {
			if e.node == "N1" {
				n1++
			} else {
				n2++
			}
		}
	}
	return n1, n2
}

func (p *p34Probe) testGateBoth(m1, m2 string) (f1, f2 int) {
	t0 := time.Now()
	p.arm(p33bCam1, true)
	p.arm(p33bCam3, true)
	time.Sleep(1500 * time.Millisecond)
	p.arm(p33bCam1, false)
	p.arm(p33bCam3, false)
	time.Sleep(1500 * time.Millisecond)
	a1, b1 := p.countMacro(t0, m1)
	a2, b2 := p.countMacro(t0, m2)
	return a1 + b1, a2 + b2
}

func (p *p34Probe) rewriteZoneLeaf(zid, oldLeafID string, start time.Time, lengthSec uint32) (string, error) {
	newLeafID := p32UUID()
	ctx, cancel := p.tzCtx(p.n)
	defer cancel()
	req := &tzpb.ChangeTimeZonesRequest{
		RemovedIntervals: []string{oldLeafID},
		AddedIntervals: []*tzpb.ChangeTimeZonesRequest_NewIntervalEntry{{
			TimezoneId: zid,
			Value:      &tzpb.TZInterval{Id: newLeafID, Start: p34Abs(start), LengthSeconds: lengthSec},
		}},
	}
	_, err := p.tz.ChangeTimeZones(ctx, req)
	return newLeafID, err
}

func (p *p34Probe) pulseRename(pulseZid, label string) error {
	ctx, cancel := p.tzCtx(p.n)
	defer cancel()
	_, err := p.tz.ChangeTimeZones(ctx, &tzpb.ChangeTimeZonesRequest{
		ModifiedZones: []*tzpb.TimeZone{{Id: pulseZid, Name: p34Prefix + p.tag + "-pulse-" + label}},
	})
	return err
}

func (p *p34Probe) rewrite() {
	p.reauth()
	p.disarmAll()

	// Создаём зону-импульс (пустую, для проверки лечения переименованием).
	pulseZid := p.addZone("pulse-init")
	if pulseZid == "" {
		return
	}

	// --- R1: чистая перепись действующей зоны (без параллельного ChangeMacros) ---
	now := time.Now().Truncate(time.Second)
	leaf1 := &tzpb.TZInterval{Start: p34Abs(now.Add(20 * time.Second)), LengthSeconds: 120}
	zid := p.addZone("rewrite", leaf1)
	if zid == "" {
		return
	}
	curLeafID := leaf1.GetId()

	m1ID := p32UUID()
	m2ID := p32UUID()
	m1 := &logicpb.MacroConfig{Guid: m1ID, Name: p.name("rw-n1"),
		Mode:       &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: zid}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: p34ArmCond(p33bCam1, eventspb.CameraArmStateEvent_CS_Arm)},
		Rules:      map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	m2 := &logicpb.MacroConfig{Guid: m2ID, Name: p.name("rw-n2"),
		Mode:       &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: zid}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: p34ArmCond(p33bCam3, eventspb.CameraArmStateEvent_CS_Arm)},
		Rules:      map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	if p.change("added rw-n1,rw-n2", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m1, m2}}) != nil {
		return
	}
	defer p.change("removed rw-n1,rw-n2", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{m1ID, m2ID}})

	p.say("--- R1 чистая перепись действующей зоны: BEGINNING в %s (+20 с, длина 120 с)", now.Add(20*time.Second).Format("15:04:05"))
	time.Sleep(time.Until(now.Add(28 * time.Second)))
	open1, open2 := p.testGateBoth(m1ID, m2ID)
	p.say("  R1 до переписи (+8 с после BEGINNING): срабатывания N1(cam1)=%d N2(cam3)=%d (ждём >0, >0)", open1, open2)

	time.Sleep(time.Until(now.Add(50 * time.Second)))
	tRw := time.Now()
	newLeaf, err := p.rewriteZoneLeaf(zid, curLeafID, time.Now().Truncate(time.Second).Add(600*time.Second), 60)
	p.say("  R1 перепись (+30 с после BEGINNING): %s (old=%s new=%s)", r1ErrOK(err), curLeafID, newLeaf)
	if err == nil {
		curLeafID = newLeaf
	}
	time.Sleep(3 * time.Second)
	after1, after2 := p.testGateBoth(m1ID, m2ID)
	p.say("  R1 после переписи: срабатывания N1(cam1)=%d N2(cam3)=%d (ждём 0, 0)", after1, after2)
	p.show(tRw, "tz", zid)
	if after1 > 0 || after2 > 0 {
		perr := p.pulseRename(pulseZid, "r1")
		p.say("  R1 импульс после залипания: %s", r1ErrOK(perr))
		time.Sleep(2 * time.Second)
		h1, h2 := p.testGateBoth(m1ID, m2ID)
		p.say("  R1 после импульса: N1=%d N2=%d", h1, h2)
	}

	// --- R2: перепись действующей зоны одновременно с ChangeMacros чужого пробного макроса (20 повторов) ---
	dummyID := p32UUID()
	dummy := &logicpb.MacroConfig{Guid: dummyID, Name: p.name("rw-dummy-0"), Mode: p33Common(false)}
	if p.change("added rw-dummy", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{dummy}}) != nil {
		return
	}
	defer p.change("removed rw-dummy", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{dummyID}})

	const reps = 20
	var stuckN1, stuckN2, healTryN1, healOkN1, healTryN2, healOkN2, openMissN1, openMissN2 int
	p.say("--- R2 перепись одновременно с ChangeMacros чужого макроса (%d повторов)", reps)
	for rep := 1; rep <= reps; rep++ {
		if rep == 11 {
			p.reauth()
		}
		// 1. Включаем зону (начало через 4 с, длина 120 с).
		rNow := time.Now().Truncate(time.Second)
		actLeaf, err := p.rewriteZoneLeaf(zid, curLeafID, rNow.Add(4*time.Second), 120)
		if err != nil {
			p.say("  R2[%02d] ошибка открытия зоны: %s", rep, r1Err(err))
			continue
		}
		curLeafID = actLeaf
		time.Sleep(6 * time.Second)

		o1, o2 := p.testGateBoth(m1ID, m2ID)
		if o1 == 0 || o2 == 0 {
			if o1 == 0 {
				openMissN1++
			}
			if o2 == 0 {
				openMissN2++
			}
			p.say("  R2[%02d] ВНИМАНИЕ: до переписи зона не открылась (N1=%d N2=%d), пробуем импульс", rep, o1, o2)
			_ = p.pulseRename(pulseZid, fmt.Sprintf("open-%d", rep))
			time.Sleep(2 * time.Second)
			o1, o2 = p.testGateBoth(m1ID, m2ID)
			p.say("  R2[%02d] после импульса на открытие: N1=%d N2=%d", rep, o1, o2)
		}

		// 2. Одновременно: ChangeMacros чужого макроса (на повторах 11..20 — пачка из 3 правок) и перепись зоны на +600 с.
		startCh := make(chan struct{})
		var wg sync.WaitGroup
		var rwLeaf string
		var rwErr error
		wg.Add(2)
		go func(r int) {
			defer wg.Done()
			<-startCh
			burst := 1
			if r > 10 {
				burst = 3
			}
			for b := 0; b < burst; b++ {
				dm := &logicpb.MacroConfig{Guid: dummyID, Name: p.name(fmt.Sprintf("rw-dummy-%d-%d", r, b)), Mode: p33Common(false)}
				ctx, cancel := p.ctx()
				_, _ = p.logic.ChangeMacros(ctx, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{dm}})
				cancel()
			}
		}(rep)
		go func() {
			defer wg.Done()
			<-startCh
			rwLeaf, rwErr = p.rewriteZoneLeaf(zid, curLeafID, time.Now().Truncate(time.Second).Add(600*time.Second), 60)
		}()
		close(startCh)
		wg.Wait()
		if rwErr != nil {
			p.say("  R2[%02d] ошибка переписи зоны: %s", rep, r1Err(rwErr))
			continue
		}
		curLeafID = rwLeaf

		time.Sleep(2 * time.Second)
		s1, s2 := p.testGateBoth(m1ID, m2ID)
		if s1 > 0 || s2 > 0 {
			if s1 > 0 {
				stuckN1++
			}
			if s2 > 0 {
				stuckN2++
			}
			perr := p.pulseRename(pulseZid, fmt.Sprintf("heal-%d", rep))
			time.Sleep(2 * time.Second)
			h1, h2 := p.testGateBoth(m1ID, m2ID)
			if s1 > 0 {
				healTryN1++
				if h1 == 0 {
					healOkN1++
				}
			}
			if s2 > 0 {
				healTryN2++
				if h2 == 0 {
					healOkN2++
				}
			}
			p.say("  R2[%02d] ЗАЛИП: после переписи N1=%d N2=%d -> импульс (%s) -> N1=%d N2=%d", rep, s1, s2, r1ErrOK(perr), h1, h2)
		} else {
			p.say("  R2[%02d] ok (до: %d/%d, после: 0/0)", rep, o1, o2)
		}
	}
	if stuckN1 == 0 && stuckN2 == 0 {
		perr := p.pulseRename(pulseZid, "final")
		p.say("  R2 контрольный импульс (переименование зоны-импульса): %s", r1ErrOK(perr))
	}
	p.say("  R2 ИТОГ (%d повторов): openMiss N1=%d N2=%d; stuck N1=%d N2=%d; pulse healed N1=%d/%d N2=%d/%d",
		reps, openMissN1, openMissN2, stuckN1, stuckN2, healOkN1, healTryN1, healOkN2, healTryN2)

	// --- R3: макрос time_zone со ссылкой на несуществующую зону ---
	p.reauth()
	missingZoneID := p32UUID()
	mMissID := p32UUID()
	mMiss := &logicpb.MacroConfig{Guid: mMissID, Name: p.name("rw-missing-tz"),
		Mode:       &logicpb.MacroMode{Enabled: true, Type: &logicpb.MacroMode_TimeZone{TimeZone: &logicpb.MacroModeTimeZone{TimezoneId: missingZoneID}}},
		Conditions: map[int32]*logicpb.MacroCondition{1: p34ArmCond(p33bCam1, eventspb.CameraArmStateEvent_CS_Arm)},
		Rules:      map[int32]*logicpb.MacroRule{1: p33bWrite(1000, 0, nil)}}
	p.say("--- R3 макрос time_zone с несуществующей зоной %s", missingZoneID)
	if err := p.change("added rw-missing-tz", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{mMiss}}); err == nil {
		defer p.change("removed rw-missing-tz", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{mMissID}})
		time.Sleep(2 * time.Second)
		tArm := time.Now()
		p.arm(p33bCam1, true)
		time.Sleep(1500 * time.Millisecond)
		p.arm(p33bCam1, false)
		time.Sleep(1500 * time.Millisecond)
		ma1, ma2 := p.countMacro(tArm, mMissID)
		p.say("  R3 охрана камеры 1 (несуществующая зона): срабатывания N1=%d N2=%d (ждём 0, 0)", ma1, ma2)
		tMan := time.Now()
		d, lerr := p.launchOnce(mMissID)
		time.Sleep(2 * time.Second)
		ml1, ml2 := p.countMacro(tMan, mMissID)
		p.say("  R3 ручной LaunchMacro: %s за %d мс; события N1=%d N2=%d", r1ErrOK(lerr), d.Milliseconds(), ml1, ml2)
	}
	p.disarmAll()
}

// --- clean ---

func (p *p34Probe) cleanZones() {
	ctx, cancel := p.tzCtx(p.n)
	defer cancel()
	r, err := p.tz.ListTimeZones(ctx, &tzpb.ListTimeZonesRequest{View: tzpb.ListTimeZonesRequest_VIEW_MODE_STRIPPED})
	if err != nil {
		p.say("clean ListTimeZones: %s", r1Err(err))
		return
	}
	var ids []string
	for _, z := range r.GetItems() {
		if strings.HasPrefix(z.GetName(), p34Prefix) {
			ids = append(ids, z.GetId())
		}
	}
	if len(ids) == 0 {
		p.say("clean: пробных зон нет; всего зон %d", len(r.GetItems()))
		return
	}
	_, err = p.tz.ChangeTimeZones(ctx, &tzpb.ChangeTimeZonesRequest{RemovedZones: ids})
	p.say("clean: удалить %d пробных зон: %s", len(ids), r1ErrOK(err))
}
