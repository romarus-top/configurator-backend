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
//   start — макрос с условием TimeZoneMacroCondition BEGINNING: где и когда он запускается.
//   clean — удалить зоны probe-p34-* и макросы probe-p33-*, снять охрану.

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

var p34AllPhases = []string{"read", "zone", "gate", "start", "clean"}

type p34Ev struct {
	at   time.Time
	node string
	kind string // tz, macro, arm
	text string
	id   string
}

type p34Probe struct {
	*p33bProbe
	tz, tz2 tzpb.TimeZoneManagerClient
	dom2    domainpb.DomainServiceClient
	dom     domainpb.DomainServiceClient
	mu2     sync.Mutex
	ev      []p34Ev
}

func probeP34(nodes, creds map[string]string, phases, via, via2 string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	n2 := r2Dial(nodes, creds, via2)
	defer n2.close()
	base := &p33Probe{n: n, logic: logicpb.NewLogicServiceClient(n.cc), groups: groupspb.NewGroupManagerClient(n.cc),
		t0: time.Now(), tag: time.Now().Format("150405")}
	p := &p34Probe{p33bProbe: &p33bProbe{p33Probe: base, n2: n2, logic2: logicpb.NewLogicServiceClient(n2.cc)},
		tz: tzpb.NewTimeZoneManagerClient(n.cc), tz2: tzpb.NewTimeZoneManagerClient(n2.cc),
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
			case "clean":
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
	p.say("--- S зона %s +20…+30 с; ждём 40 с", now.Add(20*time.Second).Format("15:04:05"))
	time.Sleep(time.Until(now.Add(40 * time.Second)))
	p.show(now, "tz", zid)
	p.show(now, "macro", id)
	p.change("removed tzstart", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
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
