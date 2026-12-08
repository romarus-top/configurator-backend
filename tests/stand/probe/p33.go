package main

// Проба этапа 3.3 (S4 плана docs/plans/3.3-правила.md:279-284): макросы NGP под ADR-031.
// ЗАПИСЬ: создаёт и удаляет только макросы с именем probe-p33-*. Пробные макросы либо выключены,
// либо состоят из таймаута и abort — действий над устройствами нет. Чужие макросы стенда не правит.
// Токены и пароли не печатаются.
//
//	go run ./tests/stand/probe -p33 -p33-phases list,noop,tomb,launch,check,clean
//
// Фазы:
//   list   — П-С-119: ListMacros FULL и STRIPPED, режимы, автоправила, число макросов.
//   noop   — П-С-113, Н-162: форма чтения против записи, хэш до и после неизменённого ChangeMacros.
//   tomb   — П-С-113: map-правка — modified без ключа rules/conditions, пустые camera_bindings.
//   launch — П-С-115, П-С-116: LaunchMacro сразу после создания (окно), выключенный, несуществующий, два параллельных.
//   check  — П-С-114 (часть): RecordCheck с depth 0, проверка по пустой и несуществующей группе, пустая камера.
//   rights — П-С-118: роль с FULL на макрос и FORBID на камеру (p33_rights.go).
//   sysmacro — П-С-124: макрос системной учётки, права ролей до и после, видимость и запуск (p33_sysmacro.go).
//   clean  — удаление всех probe-p33-* (всегда последняя).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	groupspb "configurator-backend/gen/ngp/axxonsoft/bl/groups"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	"configurator-backend/internal/ngp"
)

var p33AllPhases = []string{"list", "noop", "tomb", "launch", "check", "rights", "sysmacro", "clean"}

const p33Prefix = "probe-p33-"

type p33Probe struct {
	n      *r2Node
	logic  logicpb.LogicServiceClient
	groups groupspb.GroupManagerClient
	t0     time.Time
	tag    string
}

func probeP33(nodes, creds map[string]string, phases, via string) {
	n := r2Dial(nodes, creds, via)
	defer n.close()
	p := &p33Probe{n: n, logic: logicpb.NewLogicServiceClient(n.cc), groups: groupspb.NewGroupManagerClient(n.cc),
		t0: time.Now(), tag: time.Now().Format("150405")}
	want := map[string]bool{"clean": true}
	if strings.TrimSpace(phases) == "" {
		for _, ph := range p33AllPhases {
			want[ph] = true
		}
	}
	for _, ph := range strings.Split(phases, ",") {
		want[strings.TrimSpace(ph)] = true
	}
	var list []string
	for _, ph := range p33AllPhases {
		if want[ph] {
			list = append(list, ph)
		}
	}
	fmt.Printf("== -p33 %s; фазы %v; узел подключения %s\n", time.Now().Format(time.RFC3339), list, via)
	for _, ph := range list {
		p.run(ph)
	}
}

func (p *p33Probe) say(format string, a ...any) {
	fmt.Printf("[%7.2fs] %s\n", time.Since(p.t0).Seconds(), fmt.Sprintf(format, a...))
}

func (p *p33Probe) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(ngp.WithToken(context.Background(), p.n.admin), 60*time.Second)
}

func (p *p33Probe) run(ph string) {
	fmt.Printf("\n=== %s\n", ph)
	defer func() {
		if v := recover(); v != nil {
			p.say("фаза %s прервана паникой: %v", ph, v)
		}
	}()
	switch ph {
	case "list":
		p.list()
	case "noop":
		p.noop()
	case "tomb":
		p.tomb()
	case "launch":
		p.launch()
	case "check":
		p.check()
	case "rights":
		p.rights()
	case "sysmacro":
		p.sysmacro()
	case "clean":
		p.clean()
	}
}

// p33Hash — sha256 детерминированной двоичной формы: так бакенд будет считать macroHash (ADR-031).
func p33Hash(m proto.Message) string {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	if err != nil {
		return "ошибка: " + err.Error()
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:6])
}

func (p *p33Probe) name(s string) string { return p33Prefix + p.tag + "-" + s }

func (p *p33Probe) change(label string, req *logicpb.ChangeMacrosRequest) error {
	c, cancel := p.ctx()
	defer cancel()
	start := time.Now()
	_, err := p.logic.ChangeMacros(c, req)
	p.say("ChangeMacros %s: %s за %d мс", label, r1ErrOK(err), time.Since(start).Milliseconds())
	return err
}

func (p *p33Probe) get(id string) *logicpb.MacroConfig {
	c, cancel := p.ctx()
	defer cancel()
	r, err := p.logic.BatchGetMacros(c, &logicpb.BatchGetMacrosRequest{MacrosIds: []string{id}})
	if err != nil {
		p.say("BatchGetMacros %s: %s", id, r1Err(err))
		return nil
	}
	if len(r.GetNotFoundMacros()) > 0 {
		p.say("BatchGetMacros %s: not_found=%v", id, r.GetNotFoundMacros())
	}
	for _, m := range r.GetItems() {
		if m.GetGuid() == id {
			return m
		}
	}
	return nil
}

func (p *p33Probe) launchOnce(id string) (time.Duration, error) {
	c, cancel := p.ctx()
	defer cancel()
	start := time.Now()
	_, err := p.logic.LaunchMacro(c, &logicpb.LaunchMacroRequest{MacroId: id})
	return time.Since(start), err
}

func p33Timeout(ms int32) *logicpb.MacroRule {
	return &logicpb.MacroRule{Type: &logicpb.MacroRule_Timeout{Timeout: &logicpb.MacroTimeoutRule{TimeoutMs: ms}}}
}

func p33Abort() *logicpb.MacroRule {
	return &logicpb.MacroRule{Type: &logicpb.MacroRule_Abort{Abort: &logicpb.MacroAbortRule{}}}
}

func p33Common(enabled bool) *logicpb.MacroMode {
	return &logicpb.MacroMode{Enabled: enabled, Type: &logicpb.MacroMode_Common{Common: &logicpb.MacroModeCommon{}}}
}

func (p *p33Probe) camera() string {
	c, cancel := p.ctx()
	defer cancel()
	cams, err := p.n.conn.ListCameras(c, 100)
	if err != nil || len(cams) == 0 {
		p.say("ListCameras: %s, камер %d", r1ErrOK(err), len(cams))
		return ""
	}
	sort.Slice(cams, func(i, j int) bool { return cams[i].AccessPoint < cams[j].AccessPoint })
	return cams[0].AccessPoint
}

func (p *p33Probe) list() {
	for _, view := range []logicpb.ListMacrosRequest_EViewMode{logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED, logicpb.ListMacrosRequest_VIEW_MODE_FULL} {
		c, cancel := p.ctx()
		start := time.Now()
		r, err := p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: view})
		cancel()
		if err != nil {
			p.say("ListMacros %v: %s", view, r1Err(err))
			continue
		}
		p.say("ListMacros %v: %d макросов за %d мс, next_page_token=%q", view, len(r.GetItems()),
			time.Since(start).Milliseconds(), r.GetNextPageToken())
		if view != logicpb.ListMacrosRequest_VIEW_MODE_FULL {
			continue
		}
		for _, m := range r.GetItems() {
			mode := "нет"
			switch t := m.GetMode().GetType().(type) {
			case *logicpb.MacroMode_Common:
				mode = "common"
			case *logicpb.MacroMode_TimeZone:
				mode = "time_zone"
			case *logicpb.MacroMode_Autorule:
				mode = fmt.Sprintf("autorule(zone_ap=%s only_if_armed=%v tz=%q)", t.Autorule.GetZoneAp(), t.Autorule.GetOnlyIfArmed(), t.Autorule.GetTimezoneId())
			case *logicpb.MacroMode_Continuous:
				mode = fmt.Sprintf("continuous(server=%q hb=%d random=%v)", t.Continuous.GetServer(), t.Continuous.GetHeartbeatMs(), t.Continuous.GetRandom())
			}
			p.say("  %s %q enabled=%v menu=%v role=%q mode=%s условий=%d правил=%d bindings=%v хэш=%s",
				m.GetGuid(), m.GetName(), m.GetMode().GetEnabled(), m.GetMode().GetIsAddToMenu(), m.GetMode().GetUserRole(),
				mode, len(m.GetConditions()), len(m.GetRules()), m.GetCameraBindings(), p33Hash(m))
			if strings.HasPrefix(mode, "autorule") {
				fmt.Printf("    %s\n", z1JSON(m))
			}
		}
	}
}

// noop — П-С-113 и Н-162: равна ли форма чтения записанной и меняет ли хэш неизменённый ChangeMacros.
func (p *p33Probe) noop() {
	id := p32UUID()
	cam := p.camera()
	sent := &logicpb.MacroConfig{
		Guid: id, Name: p.name("noop"), Mode: p33Common(false),
		Conditions: map[int32]*logicpb.MacroCondition{
			1: {Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "MotionDetected", SourceAp: cam}}},
		},
		Rules: map[int32]*logicpb.MacroRule{1: p33Timeout(1000), 2: p33Abort()},
	}
	if p.change("added noop", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{sent}}) != nil {
		return
	}
	got := p.get(id)
	if got == nil {
		return
	}
	p.say("записано: %s", z1JSON(sent))
	p.say("прочитано: %s", z1JSON(got))
	p.say("равно записанному: %v; хэш записи %s, чтения %s", proto.Equal(sent, got), p33Hash(sent), p33Hash(got))
	h1 := p33Hash(got)
	if p.change("modified тем же (прочитанным)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{got}}) != nil {
		return
	}
	got2 := p.get(id)
	p.say("после no-op: хэш %s (до %s), равно: %v", p33Hash(got2), h1, proto.Equal(got, got2))
	if p.change("modified тем же (записанным)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{sent}}) != nil {
		return
	}
	got3 := p.get(id)
	p.say("после повторной записи исходного: хэш %s, равно прочитанному: %v", p33Hash(got3), proto.Equal(got, got3))
	// Второе чтение подряд — стабильна ли форма чтения.
	got4 := p.get(id)
	p.say("два чтения подряд: хэш %s и %s", p33Hash(got3), p33Hash(got4))
	// Через ListMacros FULL — та же форма, что BatchGetMacros?
	c, cancel := p.ctx()
	r, err := p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_FULL})
	cancel()
	if err != nil {
		p.say("ListMacros FULL: %s", r1Err(err))
		return
	}
	for _, m := range r.GetItems() {
		if m.GetGuid() == id {
			p.say("ListMacros FULL: хэш %s, равно BatchGetMacros: %v", p33Hash(m), proto.Equal(m, got4))
		}
	}
}

// tomb — map-правка: что делает modified без ключа и с пустыми map.
func (p *p33Probe) tomb() {
	id := p32UUID()
	cam := p.camera()
	base := &logicpb.MacroConfig{
		Guid: id, Name: p.name("tomb"), Mode: p33Common(false),
		Conditions: map[int32]*logicpb.MacroCondition{
			1: {Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "MotionDetected", SourceAp: cam}}},
			2: {Condition: &logicpb.MacroCondition_Detector{Detector: &logicpb.DetectorMacroCondition{EventType: "LineCrossed", SourceAp: cam}}},
		},
		Rules:          map[int32]*logicpb.MacroRule{1: p33Timeout(1000), 2: p33Timeout(2000), 3: p33Abort()},
		CameraBindings: []string{cam},
	}
	if p.change("added tomb", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{base}}) != nil {
		return
	}
	show := func(label string) {
		m := p.get(id)
		if m == nil {
			return
		}
		var rk, ck []int32
		for k := range m.GetRules() {
			rk = append(rk, k)
		}
		for k := range m.GetConditions() {
			ck = append(ck, k)
		}
		sort.Slice(rk, func(i, j int) bool { return rk[i] < rk[j] })
		sort.Slice(ck, func(i, j int) bool { return ck[i] < ck[j] })
		p.say("%s: rules=%v conditions=%v bindings=%v name=%q", label, rk, ck, m.GetCameraBindings(), m.GetName())
	}
	show("после added")
	step := proto.Clone(base).(*logicpb.MacroConfig)
	delete(step.Rules, 2)
	delete(step.Conditions, 2)
	if p.change("modified без rules[2], conditions[2]", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step}}) == nil {
		show("без ключа 2")
	}
	step = proto.Clone(base).(*logicpb.MacroConfig)
	step.Rules = nil
	step.Conditions = nil
	step.CameraBindings = nil
	if p.change("modified с пустыми rules, conditions, bindings", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step}}) == nil {
		show("пустые map")
	}
	// Надгробие: ключ с пустым значением (LogicService.cpp:4172, :4268).
	step = proto.Clone(base).(*logicpb.MacroConfig)
	step.Rules = map[int32]*logicpb.MacroRule{2: {}}
	step.Conditions = map[int32]*logicpb.MacroCondition{2: {}}
	step.CameraBindings = []string{cam}
	if p.change("modified с надгробиями rules[2]={}, conditions[2]={}", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step}}) == nil {
		show("после надгробий")
	}
	step = proto.Clone(base).(*logicpb.MacroConfig)
	if p.change("modified полным исходным", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step}}) == nil {
		show("после полного исходного")
	}
	step = &logicpb.MacroConfig{Guid: id, Name: p.name("tomb-renamed")}
	if p.change("modified только guid+name (без mode)", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{step}}) == nil {
		show("только имя")
		m := p.get(id)
		p.say("  режим после правки без mode: %s", z1JSON(m.GetMode()))
	}
	missing := p32UUID()
	p.change("modified несуществующего guid", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{{Guid: missing, Name: p.name("ghost"), Mode: p33Common(false)}}})
	if m := p.get(missing); m != nil {
		p.say("modified несуществующего создал макрос: %s", z1JSON(m))
	}
	p.change("removed несуществующего guid", &logicpb.ChangeMacrosRequest{RemovedMacros: []string{p32UUID()}})
	p.change("added существующего guid", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{base}})
	show("после повторного added")
}

// launch — П-С-115, П-С-116.
func (p *p33Probe) launch() {
	// Окно до m_triggers: включённый ручной макрос из одного таймаута, LaunchMacro сразу и каждые 20 мс.
	for round := 1; round <= 3; round++ {
		id := p32UUID()
		m := &logicpb.MacroConfig{Guid: id, Name: p.name(fmt.Sprintf("launch%d", round)), Mode: p33Common(true),
			Rules: map[int32]*logicpb.MacroRule{1: p33Timeout(100)}}
		if p.change("added launch", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			return
		}
		created := time.Now()
		var errs []string
		for i := 0; i < 250; i++ {
			d, err := p.launchOnce(id)
			if err == nil {
				p.say("раунд %d: первый успешный LaunchMacro через %d мс после ответа ChangeMacros (попыток %d, ответ %d мс); ошибки до: %v",
					round, time.Since(created).Milliseconds(), i+1, d.Milliseconds(), p33Uniq(errs))
				break
			}
			errs = append(errs, r1Err(err))
			time.Sleep(20 * time.Millisecond)
		}
		if round == 1 {
			// Два параллельных запуска.
			var wg sync.WaitGroup
			res := make([]string, 2)
			for k := 0; k < 2; k++ {
				wg.Add(1)
				go func(k int) {
					defer wg.Done()
					d, err := p.launchOnce(id)
					res[k] = fmt.Sprintf("%s за %d мс", r1ErrOK(err), d.Milliseconds())
				}(k)
			}
			wg.Wait()
			p.say("два параллельных LaunchMacro: %v", res)
			// Выключить и запустить.
			off := proto.Clone(m).(*logicpb.MacroConfig)
			off.Mode.Enabled = false
			if p.change("modified enabled=false", &logicpb.ChangeMacrosRequest{ModifiedMacros: []*logicpb.MacroConfig{off}}) == nil {
				for _, wait := range []time.Duration{0, 500 * time.Millisecond, 2 * time.Second} {
					time.Sleep(wait)
					d, err := p.launchOnce(id)
					p.say("LaunchMacro выключенного (+%v): %s за %d мс", wait, r1ErrOK(err), d.Milliseconds())
				}
			}
		}
	}
	d, err := p.launchOnce(p32UUID())
	p.say("LaunchMacro несуществующего guid: %s за %d мс", r1ErrOK(err), d.Milliseconds())
	// Выключенный с момента создания.
	id := p32UUID()
	m := &logicpb.MacroConfig{Guid: id, Name: p.name("launch-off"), Mode: p33Common(false),
		Rules: map[int32]*logicpb.MacroRule{1: p33Timeout(100)}}
	if p.change("added выключенного", &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) == nil {
		for _, wait := range []time.Duration{0, 500 * time.Millisecond, 2 * time.Second} {
			time.Sleep(wait)
			d, err := p.launchOnce(id)
			p.say("LaunchMacro созданного выключенным (+%v): %s за %d мс", wait, r1ErrOK(err), d.Milliseconds())
		}
	}
}

func p33Uniq(in []string) map[string]int {
	out := map[string]int{}
	for _, s := range in {
		out[s]++
	}
	return out
}

// check — П-С-114 (часть без кодов событий): что ChangeMacros принимает в MacroCheckRule.
func (p *p33Probe) check() {
	cam := p.camera()
	cases := []struct {
		label string
		check *logicpb.MacroCheckRule
	}{
		{"record depth 0, камера", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: cam}}}},
		{"record depth 60000, камера", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: cam, DepthMs: 60000}}}},
		{"record safety (deprecated)", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: cam, Type: logicpb.RecordCheck_CT_CHECK_RECORD_SAFETY}}}},
		{"record пустая камера", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{}}}},
		{"record несуществующая группа", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Record{Record: &logicpb.RecordCheck{Camera: p32UUID()}}}},
		{"arming камера", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Arming{Arming: &logicpb.ArmStateCheck{Camera: cam}}}},
		{"arming пустая", &logicpb.MacroCheckRule{Type: &logicpb.MacroCheckRule_Arming{Arming: &logicpb.ArmStateCheck{}}}},
		// «check без типа» роняет NativeBL (стенд 2026-12-08, LogicService.cpp:4110-4136) — не повторять.
	}
	for i, tc := range cases {
		id := p32UUID()
		tc.check.SuccessRules = map[int32]*logicpb.MacroRule{1: p33Abort()}
		tc.check.FailureRules = map[int32]*logicpb.MacroRule{1: p33Abort()}
		m := &logicpb.MacroConfig{Guid: id, Name: p.name(fmt.Sprintf("check%d", i)), Mode: p33Common(false),
			Rules: map[int32]*logicpb.MacroRule{1: {Type: &logicpb.MacroRule_Check{Check: tc.check}}}}
		if p.change("added "+tc.label, &logicpb.ChangeMacrosRequest{AddedMacros: []*logicpb.MacroConfig{m}}) != nil {
			continue
		}
		got := p.get(id)
		p.say("  прочитано: %s", z1JSON(got.GetRules()[1]))
	}
}

func (p *p33Probe) clean() {
	c, cancel := p.ctx()
	r, err := p.logic.ListMacros(c, &logicpb.ListMacrosRequest{View: logicpb.ListMacrosRequest_VIEW_MODE_STRIPPED})
	cancel()
	if err != nil {
		p.say("clean ListMacros: %s", r1Err(err))
		return
	}
	var ids []string
	for _, m := range r.GetItems() {
		if strings.HasPrefix(m.GetName(), p33Prefix) {
			ids = append(ids, m.GetGuid())
		}
	}
	if len(ids) == 0 {
		p.say("clean: пробных макросов нет; всего макросов %d", len(r.GetItems()))
		return
	}
	p.change(fmt.Sprintf("removed %d пробных", len(ids)), &logicpb.ChangeMacrosRequest{RemovedMacros: ids})
	if m := p.get(ids[0]); m != nil {
		p.say("clean: макрос %s остался", ids[0])
	}
}
