package main

// Проба перед этапом 3.4 (разбор открытого 3.3, решение владельца 2026-12-09): запись по событию,
// каноническая форма, проверки record/armed по группам, развёртка групповых действий.
// ЗАПИСЬ: создаёт и удаляет только макросы probe-p33-* и группу probe-p33b-*; ставит и снимает охрану
// камер набора (в конце каждого случая — снята); запись — только камера 2 (постоянная запись в AliceBlue:
// Write(false) действия — SCCD_Unspecified, постоянную запись не выключает, ArchiveBinding.cpp:74-78).
//
//	go run ./tests/stand/probe -p33b -p33b-phases rec,canon,chk,area
//
// Фазы:
//   rec   — WriteArchiveAction: post_event_timeout_ms без timeout_ms, с timeout_ms, по событию конца движения.
//   canon — П-С-121: форма чтения BatchGetMacros и ListMacros FULL на двух узлах, хэш писателя и наблюдателя,
//           повтор без изменений и MacroConfigEvent.
//   chk   — П-С-114 (часть): исполнение RecordCheck и ArmStateCheck для камеры, группы, пустой и чужой группы.
//   area  — П-С-117 (часть): развёртка GroupActionEx — папка, член папки после правки, объект узла и устройства,
//           корневая группа, «hosts/<узел>» в groups, пустые groups и objects.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/wrapperspb"

	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
)

const (
	p33bCam1    = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
	p33bCam2    = "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
	p33bCam3    = "hosts/Node2/DeviceIpint.3/SourceEndpoint.video:0:0"
	p33bCam4    = "hosts/Node2/DeviceIpint.4/SourceEndpoint.video:0:0" // выключена
	p33bCam5    = "hosts/Node1/DeviceIpint.5/SourceEndpoint.video:0:0"
	p33bCam6    = "hosts/Node1/DeviceIpint.6/SourceEndpoint.video:0:0"
	p33bDet     = "hosts/Node1/AVDetector.1/EventSupplier"
	p33bFolderA = "363e21d7-7413-41ab-b50f-d5ac7798187e" // 1, 2, 3
	p33bFolderC = "8a40c41e-7ac3-4928-a226-3639de5da532" // 2
	p33bRoot    = "e2f20843-7ce5-d04c-8a4f-826e8b16d39c"
)

var p33bAllPhases = []string{"rec", "recarm", "canon", "chk", "area", "clean"}

var p33bCams = []string{p33bCam1, p33bCam2, p33bCam3, p33bCam4, p33bCam5, p33bCam6}

type p33bEv struct {
	at     time.Time
	node   string
	kind   string // macro, arm, config, detector, other
	macro  string
	camera string
	phase  string
	action string
	state  string
	raw    string
}

type p33bProbe struct {
	*p33Probe
	n2     *r2Node
	logic2 logicpb.LogicServiceClient
	mu     sync.Mutex
	evs    []p33bEv
}

func probeP33b(nodes, creds map[string]string, phases, via, via2 string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	n2 := r2Dial(nodes, creds, via2)
	defer n2.close()
	base := &p33Probe{n: n, logic: logicpb.NewLogicServiceClient(n.cc), groups: groupspb.NewGroupManagerClient(n.cc),
		t0: time.Now(), tag: time.Now().Format("150405")}
	p := &p33bProbe{p33Probe: base, n2: n2, logic2: logicpb.NewLogicServiceClient(n2.cc)}
	want := map[string]bool{"clean": true}
	if strings.TrimSpace(phases) == "" {
		for _, ph := range p33bAllPhases {
			want[ph] = true
		}
	}
	for _, ph := range strings.Split(phases, ",") {
		want[strings.TrimSpace(ph)] = true
	}
	fmt.Printf("== -p33b %s; фазы %v; узлы %s, %s\n", time.Now().Format(time.RFC3339), phases, via, via2)
	stop1 := p.subscribe(n, "N1")
	defer stop1()
	stop2 := p.subscribe(n2, "N2")
	defer stop2()
	for _, ph := range p33bAllPhases {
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
			case "rec":
				p.rec()
			case "recarm":
				p.recArm()
			case "canon":
				p.canon()
			case "chk":
				p.chk()
			case "area":
				p.area()
			case "clean":
				p.say("под охраной перед уборкой: %v", p33bList(p.armedNow()))
				p.clean()
				p.cleanGroups()
				p.disarmAll()
			}
		}()
	}
}

// --- события ---

func (p *p33bProbe) subscribe(n *r2Node, label string) func() {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), n.admin))
	client := eventspb.NewDomainNotifierClient(n.cc)
	id := fmt.Sprintf("cfg-probe-p33b-%s-%s", label, p.tag)
	var inc []*eventspb.EventFilter
	for _, t := range []eventspb.EEventType{eventspb.EEventType_ET_MacroEvent, eventspb.EEventType_ET_CameraArmStateEvent,
		eventspb.EEventType_ET_MacroConfigEvent, eventspb.EEventType_ET_DetectorEvent} {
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
				p.add(now, label, it)
			}
		}
	}()
	time.Sleep(2 * time.Second)
	p.mu.Lock()
	p.evs = nil
	p.mu.Unlock()
	p.say("PullEvents %s открыт", label)
	return func() {
		cancel()
		disconnect(client, n.admin, id)
	}
}

func (p *p33bProbe) add(now time.Time, node string, it *eventspb.Event) {
	e := p33bEv{at: now, node: node, kind: "other"}
	if b := it.GetBody(); b != nil {
		msg, err := b.UnmarshalNew()
		if err == nil {
			switch m := msg.(type) {
			case *eventspb.MacroEvent:
				e.kind, e.macro, e.camera = "macro", m.GetMacro().GetGuid(), m.GetCamera().GetAccessPoint()
				e.phase, e.action = m.GetPhase().String(), m.GetActionType().String()
				e.state = m.GetInitiatorType().String()
			case *eventspb.CameraArmStateEvent:
				e.kind, e.camera, e.state = "arm", m.GetCamera().GetAccessPoint(), m.GetState().String()
			case *eventspb.DetectorEvent:
				e.kind = "detector"
				e.camera = fmt.Sprint(it.GetSubjects())
				e.state = m.GetState().String()
				e.action = m.GetEventType()
			default:
				if it.GetEventType() == eventspb.EEventType_ET_MacroConfigEvent {
					e.kind = "config"
				}
				raw, _ := protojson.Marshal(msg)
				e.raw = string(raw)
				if len(e.raw) > 300 {
					e.raw = e.raw[:300] + "…"
				}
			}
		} else {
			e.raw = "body: " + err.Error()
			if it.GetEventType() == eventspb.EEventType_ET_MacroConfigEvent {
				e.kind = "config"
			}
		}
	}
	p.mu.Lock()
	p.evs = append(p.evs, e)
	p.mu.Unlock()
}

func (p *p33bProbe) since(t time.Time, kind string) []p33bEv {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []p33bEv
	for _, e := range p.evs {
		if e.at.After(t) && (kind == "" || e.kind == kind) {
			out = append(out, e)
		}
	}
	return out
}

func (p *p33bProbe) macroPhases(t time.Time, id string) []string {
	var out []string
	for _, e := range p.since(t, "macro") {
		if e.node == "N1" && strings.EqualFold(e.macro, id) {
			out = append(out, fmt.Sprintf("+%.1fs %s %s init=%s cam=%s", e.at.Sub(t).Seconds(), e.action, e.phase, e.state, e.camera))
		}
	}
	return out
}

// --- rec ---

func p33bWrite(timeoutMs, postMs int32, cancel map[int32]*logicpb.MacroCondition) *logicpb.MacroRule {
	return &logicpb.MacroRule{Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{TimeoutMs: timeoutMs, CancelConditions: cancel,
		Action: &logicpb.Action{Type: &logicpb.Action_WriteArchive{WriteArchive: &logicpb.WriteArchiveAction{Camera: p33bCam2, PostEventTimeoutMs: postMs}}}}}}
}

func p33bMotion(state eventspb.DetectorEvent_AlertState) *logicpb.MacroCondition {
	return &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{
		EventType: "MotionDetected", SourceAp: p33bDet, State: state}}}
}

func (p *p33bProbe) rec() {
	type recCase struct {
		label string
		rule  *logicpb.MacroRule
		wait  time.Duration
	}
	cases := []recCase{
		{"R1 timeout_ms 0, post 4000 (как компилятор 3.3 для duration:min)", p33bWrite(0, 4000, nil), 15 * time.Second},
		{"R2 timeout_ms 3000, post 4000", p33bWrite(3000, 4000, nil), 12 * time.Second},
		{"R3 timeout_ms 3000, post 0", p33bWrite(3000, 0, nil), 8 * time.Second},
	}
	for i, tc := range cases {
		id := p32UUID()
		m := &logicpb.MacroConfig{Guid: id, Name: p.name(fmt.Sprintf("rec%d", i+1)), Mode: p33Common(true),
			Rules: map[int32]*logicpb.MacroRule{1: tc.rule}}
		p.say("--- %s", tc.label)
		if p.change("added", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			continue
		}
		got := p.get(id)
		p.say("  прочитано равно записанному: %v; правило: %s", proto.Equal(m, got), z1JSON(got.GetRules()[1]))
		time.Sleep(300 * time.Millisecond) // окно m_triggers (П-С-116)
		t0 := time.Now()
		d, err := p.launchOnce(id)
		p.say("  LaunchMacro: %s за %d мс", r1ErrOK(err), d.Milliseconds())
		time.Sleep(tc.wait)
		p.say("  фазы за %v: %v", tc.wait, p.macroPhases(t0, id))
		tr := time.Now()
		p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
		time.Sleep(3 * time.Second)
		p.say("  фазы после удаления: %v", p.macroPhases(tr, id))
	}

	// R4: запись по событию — старт по BEGAN, отмена по ENDED того же детектора, post 3000.
	id := p32UUID()
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("rec4"), Mode: p33Common(true),
		Conditions: map[int32]*logicpb.MacroCondition{1: p33bMotion(eventspb.DetectorEvent_BEGAN)},
		Rules: map[int32]*logicpb.MacroRule{1: p33bWrite(0, 3000, map[int32]*logicpb.MacroCondition{1: p33bMotion(eventspb.DetectorEvent_ENDED)})}}
	p.say("--- R4 детектор BEGAN → запись, cancel_conditions ENDED, post 3000 (duration:event, afterSec 3)")
	if p.change("added", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	got := p.get(id)
	p.say("  прочитано равно записанному: %v", proto.Equal(m, got))
	t0 := time.Now()
	time.Sleep(60 * time.Second)
	var line []string
	for _, e := range p.since(t0, "") {
		switch {
		case e.kind == "detector" && e.node == "N1" && strings.Contains(e.camera, "AVDetector.1"):
			line = append(line, fmt.Sprintf("+%.1fs DET %s %s", e.at.Sub(t0).Seconds(), e.action, e.state))
		case e.kind == "macro" && e.node == "N1" && strings.EqualFold(e.macro, id):
			line = append(line, fmt.Sprintf("+%.1fs MACRO %s %s init=%s", e.at.Sub(t0).Seconds(), e.action, e.phase, e.state))
		}
	}
	if len(line) > 80 {
		line = append(line[:80], fmt.Sprintf("… ещё %d", len(line)-80))
	}
	dets := map[string]int{}
	for _, e := range p.since(t0, "detector") {
		if e.node == "N1" {
			dets[e.action+" "+e.state+" "+e.camera]++
		}
	}
	p.say("  все события детекторов за 60 с: %v", dets)
	p.say("  события за 60 с (%d):", len(line))
	for _, l := range line {
		fmt.Println("    " + l)
	}
	tr := time.Now()
	p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
	time.Sleep(5 * time.Second)
	p.say("  фазы после удаления: %v", p.macroPhases(tr, id))
}

// recArm — R5 и R6: запись по событию на условиях охраны (детектор стенда событий не шлёт, 2026-12-09).
// R5: ручной запуск, отмена по постановке камеры 1 под охрану, post 3000.
// R6: старт по постановке камеры 1, отмена по снятию, post 3000 — модель duration:event + afterSec.
func p33bArmCond(state eventspb.CameraArmStateEvent_ECameraArmState) *logicpb.MacroCondition {
	return &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Arm{Arm: &logicpb.ArmStateCondition{Zone: p33bCam1, State: state}}}
}

func (p *p33bProbe) recArm() {
	p.disarmAll()
	cancelArm := map[int32]*logicpb.MacroCondition{1: p33bArmCond(eventspb.CameraArmStateEvent_CS_Arm)}
	id := p32UUID()
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("rec5"), Mode: p33Common(true), Rules: map[int32]*logicpb.MacroRule{1: p33bWrite(0, 3000, cancelArm)}}
	p.say("--- R5 ручной запуск, cancel_conditions: охрана камеры 1, post 3000")
	if p.change("added", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) == nil {
		time.Sleep(300 * time.Millisecond)
		t0 := time.Now()
		d, err := p.launchOnce(id)
		p.say("  LaunchMacro: %s за %d мс", r1ErrOK(err), d.Milliseconds())
		time.Sleep(4 * time.Second)
		ta := time.Now()
		p.arm(p33bCam1, true)
		p.say("  камера 1 под охрану на +%.1fs", ta.Sub(t0).Seconds())
		time.Sleep(8 * time.Second)
		p.say("  фазы: %v", p.macroPhases(t0, id))
		p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
		p.disarmAll()
	}
	id = p32UUID()
	m = &logicpb.MacroConfig{Guid: id, Name: p.name("rec6"), Mode: p33Common(true),
		Conditions: map[int32]*logicpb.MacroCondition{1: p33bArmCond(eventspb.CameraArmStateEvent_CS_Arm)},
		Rules: map[int32]*logicpb.MacroRule{1: p33bWrite(0, 3000, map[int32]*logicpb.MacroCondition{1: p33bArmCond(eventspb.CameraArmStateEvent_CS_Disarm)})}}
	p.say("--- R6 старт: охрана камеры 1; cancel_conditions: снятие охраны; post 3000")
	if p.change("added", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
		return
	}
	time.Sleep(2 * time.Second)
	t0 := time.Now()
	p.arm(p33bCam1, true)
	time.Sleep(5 * time.Second)
	td := time.Now()
	p.arm(p33bCam1, false)
	p.say("  охрана камеры 1: +0.0s поставлена, +%.1fs снята", td.Sub(t0).Seconds())
	time.Sleep(8 * time.Second)
	p.say("  фазы: %v", p.macroPhases(t0, id))
	p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
	p.disarmAll()
}

// --- canon ---

func p33bJSON(m proto.Message) map[string]any {
	b, _ := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

func p33bDiff(prefix string, a, b any, out *[]string) {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		keys := map[string]bool{}
		for k := range am {
			keys[k] = true
		}
		for k := range bm {
			keys[k] = true
		}
		var ks []string
		for k := range keys {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		for _, k := range ks {
			p33bDiff(prefix+"."+k, am[k], bm[k], out)
		}
		return
	}
	al, aok := a.([]any)
	bl, bok := b.([]any)
	if aok && bok && len(al) == len(bl) {
		for i := range al {
			p33bDiff(fmt.Sprintf("%s[%d]", prefix, i), al[i], bl[i], out)
		}
		return
	}
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		*out = append(*out, fmt.Sprintf("%s: записано %s → прочитано %s", prefix, ja, jb))
	}
}

func (p *p33bProbe) canonMacro(id string) *logicpb.MacroConfig {
	det := func(path string) *logicpb.MacroCondition {
		c := p33bMotion(eventspb.DetectorEvent_BEGAN)
		c.Path = path
		return c
	}
	c1 := det("/probe/c1")
	c1.GetDetector().Details = []*logicpb.SpecialFilter{
		{Key: "s", Value: &logicpb.SpecialFilter_StringValue{StringValue: "v"}},
		{Key: "range", Value: &logicpb.SpecialFilter_RangeValue{RangeValue: &logicpb.SpecialFilter_Range{Lower: 1, Upper: 2}}},
		{Key: "novalue"},
		{Key: "", Value: &logicpb.SpecialFilter_DoubleValue{DoubleValue: 1}},
	}
	group := &logicpb.MacroCondition{Path: "/probe/group", Condition: &logicpb.MacroCondition_Group{Group: &logicpb.GroupCondition{
		Groups: []string{strings.ToUpper(p33bFolderA)}, Objects: []string{},
		Condition: &logicpb.GroupCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "MotionDetected", State: eventspb.DetectorEvent_BEGAN}}}}}
	face := &logicpb.MacroCondition{Path: "/probe/face", Condition: &logicpb.MacroCondition_Recognition{Recognition: &logicpb.RecognitionMacroCondition{
		Camera: p33bCam2, Type: logicpb.RecognitionMacroCondition_DT_Face,
		Details: []*logicpb.SpecialFilter{{Key: "age", Value: &logicpb.SpecialFilter_StringValue{StringValue: "30"}}}}}}
	plate := &logicpb.MacroCondition{Condition: &logicpb.MacroCondition_Recognition{Recognition: &logicpb.RecognitionMacroCondition{
		Camera: p33bCam2, Type: logicpb.RecognitionMacroCondition_DT_Plate, List: strings.ToUpper(p32UUID()),
		Details: []*logicpb.SpecialFilter{{Key: "number", Value: &logicpb.SpecialFilter_StringValue{StringValue: "A1"}}}}}}
	act := func(path string, a *logicpb.Action) *logicpb.MacroRule {
		return &logicpb.MacroRule{Path: path, Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{Action: a}}}
	}
	return &logicpb.MacroConfig{
		Guid: strings.ToUpper(id), Name: p.name("canon"), Mode: p33Common(false), CameraBindings: []string{},
		Conditions: map[int32]*logicpb.MacroCondition{1: c1, 3: group, 7: face, 9: plate},
		Rules: map[int32]*logicpb.MacroRule{
			5: act("/probe/r5", &logicpb.Action{Type: &logicpb.Action_Replication{Replication: &logicpb.ReplicationAction{
				Mode: logicpb.ReplicationAction_RM_OFFLINE_FRAGMENT, Camera: p33bCam2}}}),
			6: act("", &logicpb.Action{Type: &logicpb.Action_Replication{Replication: &logicpb.ReplicationAction{
				Mode: logicpb.ReplicationAction_RM_OFFLINE_FRAGMENT, Camera: p33bCam2, PreventionMs: wrapperspb.Int32(20000)}}}),
			2: act("", &logicpb.Action{Type: &logicpb.Action_RaiseAlert{RaiseAlert: &logicpb.RaiseAlertAction{Zone: p33bCam2}}}),
			3: act("", &logicpb.Action{Type: &logicpb.Action_RaiseAlert{RaiseAlert: &logicpb.RaiseAlertAction{Zone: p33bCam2, RequiredComment: &logicpb.MandatoryComment{}}}}),
			4: act("/probe/r4", &logicpb.Action{Type: &logicpb.Action_GroupEx{GroupEx: &logicpb.GroupActionEx{
				Groups: []string{p33bFolderC}, Random: true,
				Action: &logicpb.GroupActionEx_WriteArchive{WriteArchive: &logicpb.WriteArchiveAction{Fps: 5, PostEventTimeoutMs: 1000}}}}}),
			10: act("", &logicpb.Action{Type: &logicpb.Action_Macro{Macro: &logicpb.InvokeMacroAction{Macro: strings.ToUpper(p32UUID())}}}),
			1:  {Type: &logicpb.MacroRule_Wait{Wait: &logicpb.MacroWaitRule{TimeoutMs: 1000}}},
		},
	}
}

func (p *p33bProbe) read(client logicpb.LogicServiceClient, tok, id string) (batch, list *logicpb.MacroConfig) {
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), tok), 60*time.Second)
	defer cancel()
	if r, err := client.BatchGetMacros(c, &logicpb.BatchGetMacrosRequest{MacrosIds: []string{id}}); err != nil {
		p.say("BatchGetMacros: %s", r1Err(err))
	} else {
		for _, m := range r.GetItems() {
			if strings.EqualFold(m.GetGuid(), id) {
				batch = m
			}
		}
		if nf := r.GetNotFoundMacros(); len(nf) > 0 {
			p.say("BatchGetMacros not_found=%v", nf)
		}
	}
	if r, err := client.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL}); err != nil {
		p.say("ListMacros FULL: %s", r1Err(err))
	} else {
		for _, m := range r.GetItems() {
			if strings.EqualFold(m.GetGuid(), id) {
				list = m
			}
		}
	}
	return batch, list
}

func (p *p33bProbe) canon() {
	id := p32UUID()
	sent := p.canonMacro(id)
	if p.change("added canon (UUID в верхнем регистре)", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{sent}}) != nil {
		return
	}
	b1, l1 := p.read(p.logic, p.n.admin, id)
	if b1 == nil {
		p.say("макрос не прочитан")
		return
	}
	var diffs []string
	p33bDiff("", p33bJSON(sent), p33bJSON(b1), &diffs)
	p.say("записано → BatchGetMacros Node1, расхождений %d:", len(diffs))
	for _, d := range diffs {
		fmt.Println("    " + d)
	}
	// Наблюдатель: Node2 сразу и через 2 с.
	b2, l2 := p.read(p.logic2, p.n2.admin, id)
	p.say("хэши: Node1 batch %s list %s; Node2 batch %s list %s", p33Hash(b1), p33Hash(l1), p33Hash(b2), p33Hash(l2))
	time.Sleep(2 * time.Second)
	b2b, _ := p.read(p.logic2, p.n2.admin, id)
	p.say("Node2 через 2 с: batch %s, равно Node1: %v", p33Hash(b2b), proto.Equal(b1, b2b))
	if !proto.Equal(b1, l1) {
		var d []string
		p33bDiff("", p33bJSON(b1), p33bJSON(l1), &d)
		p.say("BatchGetMacros против ListMacros FULL на Node1: %v", d)
	}
	// Повтор прочитанной формы и исходной: хэш, MacroConfigEvent.
	for _, step := range []struct {
		label string
		m     *logicpb.MacroConfig
	}{{"modified прочитанной формой", b1}, {"modified исходной формой", sent}} {
		t0 := time.Now()
		if p.change(step.label, &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step.m}}) != nil {
			continue
		}
		time.Sleep(3 * time.Second)
		after, _ := p.read(p.logic, p.n.admin, id)
		var cfg []string
		for _, e := range p.since(t0, "config") {
			cfg = append(cfg, fmt.Sprintf("%s +%.1fs %s", e.node, e.at.Sub(t0).Seconds(), e.raw))
		}
		p.say("  хэш после: %s (до %s); MacroConfigEvent: %d %v", p33Hash(after), p33Hash(b1), len(cfg), cfg)
	}
	// Настоящая правка для сравнения: имя.
	t0 := time.Now()
	ren := proto.Clone(b1).(*logicpb.MacroConfig)
	ren.Name = p.name("canon-renamed")
	if p.change("modified с новым именем", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{ren}}) == nil {
		time.Sleep(3 * time.Second)
		var cfg []string
		for _, e := range p.since(t0, "config") {
			cfg = append(cfg, fmt.Sprintf("%s +%.1fs %s", e.node, e.at.Sub(t0).Seconds(), e.raw))
		}
		p.say("  MacroConfigEvent после переименования: %d %v", len(cfg), cfg)
	}
}

// --- chk ---

func p33bInvoke(target string) *logicpb.MacroRule {
	return &logicpb.MacroRule{Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{
		Action: &logicpb.Action{Type: &logicpb.Action_Macro{Macro: &logicpb.InvokeMacroAction{Macro: target}}}}}}
}

func (p *p33bProbe) arm(cam string, on bool) {
	c, cancel := p.ctx()
	defer cancel()
	st := eventspb.CameraArmStateEvent_CS_Disarm
	if on {
		st = eventspb.CameraArmStateEvent_CS_Arm
	}
	if _, err := p.logic.ChangeArmState(c, &logicpb.ChangeArmStateRequest{CameraAp: cam, State: st}); err != nil {
		p.say("ChangeArmState %s %v: %s", cam, on, r1Err(err))
	}
}

// disarmAll снимает охрану только с камер под охраной: ChangeArmState без смены состояния
// отвечает Internal "Operation failed" (стенд 2026-12-09) — и проверяет итог.
func (p *p33bProbe) disarmAll() {
	now := p.armedNow()
	for _, cam := range p33bCams {
		if now[cam] {
			p.arm(cam, false)
		}
	}
	if len(p33bList(now)) > 0 {
		time.Sleep(time.Second)
		if left := p33bList(p.armedNow()); len(left) > 0 {
			p.say("после снятия охраны под охраной остались: %v", left)
		}
	}
}

// armedNow — поле armed камер набора по BatchGetCameras (Domain.proto:340).
func (p *p33bProbe) armedNow() map[string]bool {
	c, cancel := p.ctx()
	defer cancel()
	var items []*domainpb.ResourceLocator
	for _, cam := range p33bCams {
		items = append(items, &domainpb.ResourceLocator{AccessPoint: cam})
	}
	out := map[string]bool{}
	cs, err := domainpb.NewDomainServiceClient(p.n.cc).BatchGetCameras(c, &domainpb.BatchGetCamerasRequest{Items: items})
	if err != nil {
		p.say("BatchGetCameras: %s", r1Err(err))
		return out
	}
	for {
		r, err := cs.Recv()
		if err != nil {
			break
		}
		for _, it := range r.GetItems() {
			out[it.GetAccessPoint()] = it.GetArmed()
		}
	}
	return out
}

func p33bShort(ap string) string {
	return strings.TrimSuffix(strings.TrimPrefix(ap, "hosts/"), "/SourceEndpoint.video:0:0")
}

func p33bList(m map[string]bool) []string {
	var out []string
	for _, c := range p33bCams {
		if m[c] {
			out = append(out, p33bShort(c))
		}
	}
	return out
}

func (p *p33bProbe) emptyGroup() string {
	id := p32UUID()
	c, cancel := p.ctx()
	defer cancel()
	if err := p.n.conn.ChangeGroups(c, []ngp.Group{{UID: id, Name: "probe-p33b-" + p.tag + "-empty", ParentID: p33bRoot}}, nil); err != nil {
		p.say("ChangeGroups пустая группа: %s", r1Err(err))
		return ""
	}
	return id
}

func (p *p33bProbe) cleanGroups() {
	c, cancel := p.ctx()
	defer cancel()
	r, err := p.groups.ListGroups(c, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
	if err != nil {
		p.say("ListGroups: %s", r1Err(err))
		return
	}
	var rm []ngp.Group
	var walk func(gs []*groupspb.Group)
	walk = func(gs []*groupspb.Group) {
		for _, g := range gs {
			if strings.HasPrefix(g.GetName(), "probe-p33b-") {
				rm = append(rm, ngp.Group{UID: g.GetGroupId()})
			}
			walk(g.GetGroups())
		}
	}
	walk(r.GetGroups())
	if len(rm) == 0 {
		return
	}
	if err := p.n.conn.ChangeGroups(c, nil, rm); err != nil {
		p.say("удаление пробных групп: %s", r1Err(err))
	} else {
		p.say("удалено пробных групп: %d", len(rm))
	}
}

func (p *p33bProbe) chk() {
	// Ветви: success → InvokeMacro(S), failure → InvokeMacro(F); S и F — макросы с одним действием InvokeMacro
	// несуществующего guid: их MacroEvent и показывает ветвь.
	ghost := p32UUID()
	s, f := p32UUID(), p32UUID()
	for _, x := range []struct{ id, name string }{{s, "chk-S"}, {f, "chk-F"}} {
		m := &logicpb.MacroConfig{Guid: x.id, Name: p.name(x.name), Mode: p33Common(true), Rules: map[int32]*logicpb.MacroRule{1: p33bInvoke(ghost)}}
		if p.change("added "+x.name, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			return
		}
	}
	empty := p.emptyGroup()
	p.disarmAll()
	time.Sleep(time.Second)
	rec := func(cam string, depth int32) *logicpb.MacroCheckRule {
		return &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: cam, DepthMs: depth}}}
	}
	armc := func(cam string) *logicpb.MacroCheckRule {
		return &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Arming{Arming: &logicpb.ArmStateCheck{Camera: cam}}}
	}
	type chkCase struct {
		label string
		check *logicpb.MacroCheckRule
		armed []string
	}
	cases := []chkCase{
		{"record камера 2 (пишет), depth 0", rec(p33bCam2, 0), nil},
		{"record камера 2, depth 60000", rec(p33bCam2, 60000), nil},
		{"record камера 5 (без архива), depth 60000", rec(p33bCam5, 60000), nil},
		{"record папка C {2}, depth 60000", rec(p33bFolderC, 60000), nil},
		{"record папка A {1,2,3}, depth 60000", rec(p33bFolderA, 60000), nil},
		{"record пустая группа, depth 60000", rec(empty, 60000), nil},
		{"record несуществующая группа, depth 60000", rec(p32UUID(), 60000), nil},
		{"armed камера 2, снята", armc(p33bCam2), nil},
		{"armed камера 2, под охраной", armc(p33bCam2), []string{p33bCam2}},
		{"armed папка A, под охраной 1 и 2", armc(p33bFolderA), []string{p33bCam1, p33bCam2}},
		{"armed папка A, под охраной 1, 2, 3", armc(p33bFolderA), []string{p33bCam1, p33bCam2, p33bCam3}},
		{"armed пустая группа", armc(empty), nil},
		{"armed пустая камера", armc(""), nil},
	}
	for i, tc := range cases {
		for _, cam := range tc.armed {
			p.arm(cam, true)
		}
		if len(tc.armed) > 0 {
			time.Sleep(time.Second)
		}
		id := p32UUID()
		tc.check.SuccessRules = map[int32]*logicpb.MacroRule{1: p33bInvoke(s)}
		tc.check.FailureRules = map[int32]*logicpb.MacroRule{1: p33bInvoke(f)}
		m := &logicpb.MacroConfig{Guid: id, Name: p.name(fmt.Sprintf("chk%d", i)), Mode: p33Common(true),
			Rules: map[int32]*logicpb.MacroRule{1: {Type: &logicpb.MacroRule_Check{Check: tc.check}}}}
		if p.change("added "+tc.label, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			continue
		}
		time.Sleep(300 * time.Millisecond)
		t0 := time.Now()
		d, err := p.launchOnce(id)
		time.Sleep(3 * time.Second)
		branch := "нет ветви"
		var seen []string
		for _, e := range p.since(t0, "macro") {
			if e.node != "N1" || e.phase != "AEP_STARTED" {
				continue
			}
			switch {
			case strings.EqualFold(e.macro, s):
				seen = append(seen, "success")
			case strings.EqualFold(e.macro, f):
				seen = append(seen, "failure")
			}
		}
		if len(seen) > 0 {
			branch = strings.Join(seen, ",")
		}
		p.say("  %s: LaunchMacro %s за %d мс → ветвь %s", tc.label, r1ErrOK(err), d.Milliseconds(), branch)
		p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
		for _, cam := range tc.armed {
			p.arm(cam, false)
		}
	}
}

// --- area ---

func (p *p33bProbe) membership(label string, add, rem []*groupspb.Membership) {
	c, cancel := p.ctx()
	defer cancel()
	r, err := p.groups.SetObjectsMembership(c, &groupspb.SetObjectsMembershipRequest{AddedObjects: add, RemovedObjects: rem})
	p.say("SetObjectsMembership %s: %s failed_added=%v failed_removed=%v", label, r1ErrOK(err), r.GetFailedAddedObjects(), r.GetFailedRemovedObjects())
}

func (p *p33bProbe) area() {
	p.say("под охраной в начале: %v", p33bList(p.armedNow()))
	p.disarmAll()
	time.Sleep(2 * time.Second)
	empty := p.emptyGroup()
	type areaCase struct {
		label   string
		groups  []string
		objects []string
		before  func()
		after   func()
	}
	addCam5 := func() {
		p.membership("камера 5 → папка C", []*groupspb.Membership{{Object: p33bCam5, GroupId: p33bFolderC}}, nil)
		time.Sleep(3 * time.Second)
	}
	remCam5 := func() {
		p.membership("камера 5 из папки C", nil, []*groupspb.Membership{{Object: p33bCam5, GroupId: p33bFolderC}})
	}
	cases := []areaCase{
		{label: "groups [папка C]", groups: []string{p33bFolderC}},
		{label: "groups [папка C] после добавления камеры 5", groups: []string{p33bFolderC}, before: addCam5, after: remCam5},
		{label: "groups [папка C] после удаления камеры 5", groups: []string{p33bFolderC}, before: func() { time.Sleep(3 * time.Second) }},
		{label: "groups [папка A] — камера 3 на Node2", groups: []string{p33bFolderA}},
		{label: "groups [корневая группа]", groups: []string{p33bRoot}},
		{label: "groups [пустая группа]", groups: []string{empty}},
		{label: "objects [hosts/Node1]", objects: []string{"hosts/Node1"}},
		{label: "objects [hosts/Node2]", objects: []string{"hosts/Node2"}},
		{label: "objects [hosts/Node1/DeviceIpint.2]", objects: []string{"hosts/Node1/DeviceIpint.2"}},
		{label: "objects [камера 5]", objects: []string{p33bCam5}},
		{label: "groups [hosts/Node1]", groups: []string{"hosts/Node1"}},
		{label: "groups и objects пусты"},
	}
	for i, tc := range cases {
		if tc.before != nil {
			tc.before()
		}
		id := p32UUID()
		rule := &logicpb.MacroRule{Type: &logicpb.MacroRule_Action{Action: &logicpb.MacroActionRule{Action: &logicpb.Action{
			Type: &logicpb.Action_GroupEx{GroupEx: &logicpb.GroupActionEx{Groups: tc.groups, Objects: tc.objects,
				Action: &logicpb.GroupActionEx_ArmState{ArmState: &logicpb.ArmStateAction{NewState: true}}}}}}}}
		m := &logicpb.MacroConfig{Guid: id, Name: p.name(fmt.Sprintf("area%d", i)), Mode: p33Common(true), Rules: map[int32]*logicpb.MacroRule{1: rule}}
		if p.change("added "+tc.label, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			if tc.after != nil {
				tc.after()
			}
			continue
		}
		got := p.get(id)
		p.say("  прочитано: %s", z1JSON(got.GetRules()[1].GetAction().GetAction()))
		time.Sleep(300 * time.Millisecond)
		t0 := time.Now()
		before := p.armedNow()
		d, err := p.launchOnce(id)
		if err != nil {
			time.Sleep(500 * time.Millisecond)
			p.say("  LaunchMacro: %s — повтор", r1Err(err))
			d, err = p.launchOnce(id)
		}
		time.Sleep(4 * time.Second)
		after := p.armedNow()
		var cams, evs []string
		for _, c := range p33bCams {
			if after[c] {
				cams = append(cams, p33bShort(c))
			}
		}
		for _, e := range p.since(t0, "arm") {
			if e.node == "N1" {
				evs = append(evs, p33bShort(e.camera)+":"+e.state)
			}
		}
		p.say("  %s: до запуска под охраной %v; LaunchMacro %s за %d мс → под охраной: %v; события охраны: %v; фазы: %v",
			tc.label, p33bList(before), r1ErrOK(err), d.Milliseconds(), cams, evs, p.macroPhases(t0, id))
		p.change("removed", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{id}})
		p.disarmAll()
		if tc.after != nil {
			tc.after()
		}
		time.Sleep(time.Second)
	}
}
