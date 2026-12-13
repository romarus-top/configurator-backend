package main

// Проба этапа 4 «Журнал» (задача S1 плана docs/plans/4-журнал.md, пробы С1, С2, С5, С7 —
// docs/dev-notes/ngp-ответы-4.md, раздел 11): EventHistoryService.ReadEvents домена.
//
//	go run ./tests/stand/probe -p4 -p4-phases read,late,rights,emit
//	go run ./tests/stand/probe -p4 -p4-phases down     # ЗАПИСЬ: остановка и запуск задачи Node2
//
// Фазы:
//   read   — только чтение: окно 30 суток через Node1 без фильтра, по возрастанию и убыванию, limit 0;
//            порции (число записей, узлы, порядок внутри порции, unreachable_subjects, next_offset),
//            равные времена на разных узлах, уникальность guid тела по типам; limit 1…2500; явные
//            node_descriptions; пустой интервал; отбор по точке доступа каждого узла.
//   late   — ЗАПИСЬ (аудит): InjectNgpJournalExportEvent через Node1 — когда запись видна в ReadEvents,
//            её поля и время; перечитывание окна последних 10 мин — не пропали ли и не сдвинулись ли записи.
//   rights — только чтение: то же окно под администратором и узкой учёткой u1; разница по типам и
//            точкам доступа; есть ли у u1 FEATURE_ACCESS_SYSTEM_JOURNAL.
//   emit   — ЗАПИСЬ: RaiseAlert на камере 1 и закрытие тревоги (SV_FALSE); какие записи появились;
//            события детекторов за сутки и за час.
//   down   — ЗАПИСЬ: остановка задачи Node2 через супервизор посреди чтения (медленное чтение по
//            возрастанию), затем чтения при остановленном узле (без AP, с AP Node2, node_descriptions
//            Node2), запуск Node2 и возврат его истории. После фазы — python3 scripts/stand-nodes.py.
//
//   origin, volume, gap — задача T2, через бакенд на стенде: p4t2.go.
//
// Токены и пароли не печатаются.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/emptypb"

	auditpb "configurator-backend/gen/ngp/axxonsoft/bl/audit"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "configurator-backend/gen/ngp/axxonsoft/bl/logic"
	primitive "configurator-backend/gen/ngp/axxonsoft/bl/primitive"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
	"configurator-backend/internal/ngp"
)

var p4AllPhases = []string{"read", "late", "rights", "emit", "down", "origin", "volume", "cancel", "gap"}

const p4Cam1 = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"

type p4Probe struct {
	n1    *r2Node
	h1    eventspb.EventHistoryServiceClient
	t0    time.Time
	creds map[string]string // учётки deploy/stand.env — вход фазы origin
	sub   map[string]string // узел → самая частая точка доступа окна (для отборов по AP)
}

type p4Row struct {
	typ, node, guid, ts, sub, body string
}

func (r p4Row) key() string { return r.typ + "|" + r.guid + "|" + r.ts + "|" + r.node }

type p4Pkt struct {
	n       int
	nodes   []string
	unreach []string
	next    string
	ordered bool
	at      time.Duration
}

type p4Read struct {
	pkts []p4Pkt
	rows []p4Row
	err  error
	dur  time.Duration
}

func (p *p4Probe) say(format string, a ...any) {
	fmt.Printf("t=%6.1fs %s\n", time.Since(p.t0).Seconds(), fmt.Sprintf(format, a...))
}

func p4TS(t time.Time) string { return t.UTC().Format("20060102T150405.000") }

func p4Range(from, to time.Time) *primitive.TimeRange {
	return &primitive.TimeRange{BeginTime: p4TS(from), EndTime: p4TS(to)}
}

// p4RowOf — тип, узел (по первой точке доступа hosts/<узел>/…), guid и timestamp тела.
func p4RowOf(it *eventspb.Event) p4Row {
	r := p4Row{typ: strings.TrimPrefix(it.GetEventType().String(), "ET_"), node: "-"}
	subs := it.GetSubjects()
	if len(subs) > 0 {
		r.sub = subs[0]
	}
	for _, s := range subs {
		if strings.HasPrefix(s, "hosts/") {
			r.node = strings.SplitN(strings.TrimPrefix(s, "hosts/"), "/", 2)[0]
			break
		}
	}
	if b := it.GetBody(); b != nil {
		raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(b)
		if err == nil {
			r.body = string(raw)
			var m map[string]any
			if json.Unmarshal(raw, &m) == nil {
				r.guid, _ = m["guid"].(string)
				r.ts, _ = m["timestamp"].(string)
				if r.node == "-" {
					if ni, ok := m["node_info"].(map[string]any); ok {
						if n, ok := ni["name"].(string); ok {
							r.node = n
						}
					}
				}
			}
		} else {
			r.body = "body_err " + err.Error() + " " + b.GetTypeUrl()
		}
	}
	return r
}

// read — один ReadEvents; pause вызывается после каждой порции (номер порции с 0).
func (p *p4Probe) read(ctx context.Context, h eventspb.EventHistoryServiceClient, req *eventspb.ReadEventsRequest, pause func(i int)) p4Read {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var out p4Read
	st, err := h.ReadEvents(ctx, req)
	if err != nil {
		out.err = err
		out.dur = time.Since(start)
		return out
	}
	for i := 0; ; i++ {
		resp, err := st.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			out.err = err
			break
		}
		pk := p4Pkt{n: len(resp.GetItems()), unreach: resp.GetUnreachableSubjects(), ordered: true, at: time.Since(start)}
		if no := resp.GetNextOffset(); no != nil {
			pk.next = fmt.Sprint(no.GetValue())
		}
		nodes := map[string]bool{}
		prev := ""
		for _, it := range resp.GetItems() {
			r := p4RowOf(it)
			nodes[r.node] = true
			if prev != "" && r.ts != "" {
				if (req.GetDescending() && r.ts > prev) || (!req.GetDescending() && r.ts < prev) {
					pk.ordered = false
				}
			}
			if r.ts != "" {
				prev = r.ts
			}
			out.rows = append(out.rows, r)
		}
		for n := range nodes {
			pk.nodes = append(pk.nodes, n)
		}
		sort.Strings(pk.nodes)
		out.pkts = append(out.pkts, pk)
		if pause != nil {
			pause(i)
		}
	}
	out.dur = time.Since(start)
	return out
}

func (r p4Read) byNode() map[string]int {
	m := map[string]int{}
	for _, row := range r.rows {
		m[row.node]++
	}
	return m
}

func p4Map(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, m[k]))
	}
	return strings.Join(parts, " ")
}

// report — сводка чтения: порции (до maxPk строк), итог по узлам.
func (p *p4Probe) report(label string, r p4Read, maxPk int) {
	p.say("%s: записей %d, порций %d, %v, ошибка %s; по узлам: %s", label, len(r.rows), len(r.pkts),
		r.dur.Round(time.Millisecond), r1Err(r.err), p4Map(r.byNode()))
	for i, pk := range r.pkts {
		if i >= maxPk && i < len(r.pkts)-2 {
			if i == maxPk {
				fmt.Printf("      … ещё %d порций\n", len(r.pkts)-maxPk-2)
			}
			continue
		}
		fmt.Printf("      #%d n=%d узлы=%v порядок=%v unreachable=%v next_offset=%q t=%v\n", i, pk.n, pk.nodes,
			pk.ordered, pk.unreach, pk.next, pk.at.Round(time.Millisecond))
	}
}

func (p *p4Probe) ctx(tok string) context.Context {
	return ngp.WithToken(context.Background(), tok)
}

func probeP4(nodes, creds map[string]string, phases string) {
	n1 := r2Dial(nodes, creds, "Node1")
	defer n1.close()
	p := &p4Probe{n1: n1, h1: eventspb.NewEventHistoryServiceClient(n1.cc), t0: time.Now(), creds: creds, sub: map[string]string{}}
	want := map[string]bool{}
	if strings.TrimSpace(phases) == "" {
		for _, ph := range p4AllPhases[:4] {
			want[ph] = true
		}
	}
	for _, ph := range strings.Split(phases, ",") {
		want[strings.TrimSpace(ph)] = true
	}
	fmt.Printf("== -p4 %s; фазы %q; через Node1; u1 вошла: %v\n", time.Now().Format(time.RFC3339), phases, n1.u1 != "")
	for _, ph := range p4AllPhases {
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
				p.phRead()
			case "late":
				p.phLate()
			case "rights":
				p.phRights()
			case "emit":
				p.phEmit()
			case "down":
				p.phDown()
			case "origin":
				p.phOrigin()
			case "volume":
				p.phVolume()
			case "cancel":
				from, _ := p.window()
				p.cancels(from, nil)
			case "gap":
				p.phGap()
			}
		}()
	}
}

func (p *p4Probe) window() (time.Time, time.Time) {
	now := time.Now()
	return now.Add(-30 * 24 * time.Hour), now.Add(time.Minute)
}

// --- read ---

func (p *p4Probe) phRead() {
	from, to := p.window()
	adm := p.ctx(p.n1.admin)
	asc := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to)}, nil)
	p.report("30 суток, по возрастанию, limit 0, без фильтра", asc, 12)
	desc := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}, nil)
	p.report("30 суток, по убыванию, limit 0, без фильтра", desc, 12)
	p.stats(desc)

	// Чередование узлов по порциям.
	var seq []string
	for _, pk := range desc.pkts {
		seq = append(seq, strings.Join(pk.nodes, "+")+fmt.Sprintf("(%d)", pk.n))
	}
	if len(seq) > 40 {
		seq = append(seq[:40], "…")
	}
	p.say("последовательность порций по убыванию: %s", strings.Join(seq, " "))

	for _, lim := range []uint64{1, 5, 999, 1000, 1001, 2500} {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true, Limit: lim}, nil)
		p.report(fmt.Sprintf("по убыванию, limit %d", lim), r, 6)
	}
	for _, off := range []uint64{1000} {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true, Limit: 1000, Offset: off}, nil)
		p.report(fmt.Sprintf("по убыванию, limit 1000, offset %d", off), r, 6)
	}
	for _, nd := range []string{"Node1", "Node2", "Node3"} {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
			NodeDescriptions: []*eventspb.NodeDescription{{NodeName: nd}}}, nil)
		p.report("node_descriptions "+nd, r, 4)
	}
	fut := time.Now().Add(24 * time.Hour)
	r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(fut, fut.Add(time.Hour))}, nil)
	p.report("пустой интервал (завтра)", r, 4)
	r = p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: &primitive.TimeRange{BeginTime: p4TS(from)}}, nil)
	p.report("без end_time", r, 2)

	for _, nd := range []string{"Node1", "Node2"} {
		ap := p.sub[nd]
		if ap == "" {
			p.say("у %s нет записей с точкой доступа — отбор по AP пропущен", nd)
			continue
		}
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
			Filters: &eventspb.SearchFilterArray{Filters: []*eventspb.SearchFilter{{Subjects: []string{ap}}}}}, nil)
		p.report("отбор subjects ["+ap+"]", r, 4)
	}
	if p.sub["Node1"] != "" && p.sub["Node2"] != "" {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
			Filters: &eventspb.SearchFilterArray{Filters: []*eventspb.SearchFilter{{Subjects: []string{p.sub["Node1"]}}, {Subjects: []string{p.sub["Node2"]}}}}}, nil)
		p.report("два фильтра — AP Node1 и AP Node2", r, 4)
	}
	// Включение границ: [begin, end) по времени самой свежей записи.
	if len(desc.rows) > 0 && desc.rows[0].ts != "" {
		ts := desc.rows[0].ts
		if t, err := time.Parse("20060102T150405.999999", ts); err == nil {
			us := func(t time.Time) string { return t.UTC().Format("20060102T150405.000000") }
			rng := func(a, b time.Time) *primitive.TimeRange {
				return &primitive.TimeRange{BeginTime: us(a), EndTime: us(b)}
			}
			r1 := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: rng(t, t.Add(time.Microsecond))}, nil)
			r2 := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: rng(t.Add(-time.Second), t)}, nil)
			r3 := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(t.Truncate(time.Millisecond), t.Truncate(time.Millisecond).Add(time.Millisecond))}, nil)
			p.say("граница (ts=%s): [ts, ts+1мкс) — %d; [ts-1с, ts) — %d; [ts до мс, +1мс) в формате .000 — %d", ts, len(r1.rows), len(r2.rows), len(r3.rows))
		} else {
			p.say("формат timestamp тела %q не разобран: %v", ts, err)
		}
	}
}

// stats — типы, равные времена, guid, точки доступа.
func (p *p4Probe) stats(r p4Read) {
	types := map[string]int{}
	tsNodes := map[string]map[string]int{}
	guids := map[string]map[string]int{}
	noGuid := map[string]int{}
	subs := map[string]map[string]int{}
	tsFmt := map[string]int{}
	for _, row := range r.rows {
		types[row.typ]++
		if tsNodes[row.ts] == nil {
			tsNodes[row.ts] = map[string]int{}
		}
		tsNodes[row.ts][row.node]++
		if len(row.ts) > 0 {
			tsFmt[fmt.Sprintf("len%d", len(row.ts))]++
		} else {
			tsFmt["пусто"]++
		}
		if row.guid == "" {
			noGuid[row.typ]++
		} else {
			if guids[row.typ] == nil {
				guids[row.typ] = map[string]int{}
			}
			guids[row.typ][row.guid]++
		}
		if row.sub != "" {
			if subs[row.node] == nil {
				subs[row.node] = map[string]int{}
			}
			subs[row.node][row.sub]++
		}
	}
	p.say("типы: %s", p4Map(types))
	p.say("формат timestamp: %s; пример %q", p4Map(tsFmt), func() string {
		if len(r.rows) > 0 {
			return r.rows[0].ts
		}
		return ""
	}())
	sameNode, crossNode := 0, 0
	var crossEx []string
	for ts, m := range tsNodes {
		total := 0
		for _, c := range m {
			total += c
		}
		if total > 1 {
			if len(m) > 1 {
				crossNode++
				if len(crossEx) < 3 {
					crossEx = append(crossEx, ts+" "+p4Map(m))
				}
			} else {
				sameNode++
			}
		}
	}
	p.say("равные timestamp: на одном узле — %d значений, на разных узлах — %d; примеры: %v", sameNode, crossNode, crossEx)
	for typ, m := range guids {
		dup, maxc := 0, 0
		for _, c := range m {
			if c > 1 {
				dup++
			}
			if c > maxc {
				maxc = c
			}
		}
		p.say("guid %s: записей %d, разных guid %d, повторяющихся guid %d (наибольший повтор %d)", typ, types[typ]-noGuid[typ], len(m), dup, maxc)
	}
	shown := map[string]int{}
	for _, row := range r.rows {
		if row.guid != "" && guids[row.typ][row.guid] > 1 && shown[row.typ] < 4 {
			shown[row.typ]++
			b := row.body
			if len(b) > 500 {
				b = b[:500] + "…"
			}
			fmt.Printf("      повтор guid %s %s ts=%s узел=%s\n        %s\n", row.typ, row.guid, row.ts, row.node, b)
		}
	}
	if n := len(r.rows); n > 0 {
		lo, hi := r.rows[0].ts, r.rows[0].ts
		for _, row := range r.rows {
			if row.ts != "" && row.ts < lo {
				lo = row.ts
			}
			if row.ts > hi {
				hi = row.ts
			}
		}
		p.say("время записей окна: от %s до %s", lo, hi)
	}
	if len(noGuid) > 0 {
		p.say("без guid: %s", p4Map(noGuid))
	}
	for node, m := range subs {
		best, bc := "", 0
		for s, c := range m {
			if !strings.HasPrefix(s, "hosts/") {
				continue
			}
			if c > bc || (c == bc && s < best) {
				best, bc = s, c
			}
		}
		p.sub[node] = best
		p.say("узел %s: разных первых AP %d, частая %s (%d)", node, len(m), best, bc)
	}
	// Пример тела каждого типа (первые 400 символов) — для таблицы проекции.
	seen := map[string]bool{}
	for _, row := range r.rows {
		if seen[row.typ] {
			continue
		}
		seen[row.typ] = true
		b := row.body
		if len(b) > 400 {
			b = b[:400] + "…"
		}
		fmt.Printf("      пример %s: subjects[0]=%s %s\n", row.typ, row.sub, b)
	}
}

// --- late ---

func (p *p4Probe) recent(tok string, minutes int) p4Read {
	now := time.Now()
	return p.read(p.ctx(tok), p.h1, &eventspb.ReadEventsRequest{
		Range: p4Range(now.Add(-time.Duration(minutes)*time.Minute), now.Add(time.Minute)), Descending: true}, nil)
}

func p4Keys(r p4Read) map[string]p4Row {
	m := map[string]p4Row{}
	for _, row := range r.rows {
		m[row.key()] = row
	}
	return m
}

// waitNew — опрос окна последних 10 мин раз в 500 мс до maxWait: новые записи относительно before.
func (p *p4Probe) waitNew(before map[string]p4Row, since time.Time, maxWait time.Duration, stopWhen func([]p4Row) bool) []p4Row {
	deadline := time.Now().Add(maxWait)
	var fresh []p4Row
	for time.Now().Before(deadline) {
		fresh = fresh[:0]
		for _, row := range p.recent(p.n1.admin, 10).rows {
			if _, ok := before[row.key()]; !ok {
				fresh = append(fresh, row)
			}
		}
		if stopWhen(fresh) {
			p.say("новые записи через %v после вызова: %d", time.Since(since).Round(100*time.Millisecond), len(fresh))
			return fresh
		}
		time.Sleep(500 * time.Millisecond)
	}
	p.say("за %v новых записей по условию нет; всего новых %d", maxWait, len(fresh))
	return fresh
}

func (p *p4Probe) show(rows []p4Row) {
	for _, row := range rows {
		b := row.body
		if len(b) > 900 {
			b = b[:900] + "…"
		}
		fmt.Printf("      %s узел=%s ts=%s guid=%s subjects[0]=%s\n        %s\n", row.typ, row.node, row.ts, row.guid, row.sub, b)
	}
}

func (p *p4Probe) phLate() {
	before := p.recent(p.n1.admin, 10)
	p.report("окно 10 мин до вызова", before, 3)
	keys := p4Keys(before)
	inj := auditpb.NewAuditEventInjectorClient(p.n1.cc)
	start, end := time.Now().Add(-time.Hour), time.Now()
	call := time.Now()
	c, cancel := context.WithTimeout(p.ctx(p.n1.admin), 30*time.Second)
	_, err := inj.InjectNgpJournalExportEvent(c, &auditpb.InjectNgpJournalExportEventRequest{
		Start: start.UTC().Format(time.RFC3339), End: end.UTC().Format(time.RFC3339)})
	cancel()
	p.say("InjectNgpJournalExportEvent start=%s end=%s (RFC3339 UTC), вызов в %s UTC: %s", start.UTC().Format(time.RFC3339),
		end.UTC().Format(time.RFC3339), p4TS(call), r1Err(err))
	fresh := p.waitNew(keys, call, 30*time.Second, func(rows []p4Row) bool {
		for _, r := range rows {
			if r.typ == "Audit" && strings.Contains(r.body, "EXPORT") {
				return true
			}
		}
		return false
	})
	p.show(fresh)

	// Второй вызов — формат времени NGP, без IP-метаданных; для сравнения полей.
	call2 := time.Now()
	keys = p4Keys(p.recent(p.n1.admin, 10))
	c, cancel = context.WithTimeout(p.ctx(p.n1.admin), 30*time.Second)
	_, err = inj.InjectNgpJournalExportEvent(c, &auditpb.InjectNgpJournalExportEventRequest{Start: p4TS(start), End: p4TS(end)})
	cancel()
	p.say("второй вызов start=%s end=%s (формат NGP): %s", p4TS(start), p4TS(end), r1Err(err))
	p.show(p.waitNew(keys, call2, 30*time.Second, func(rows []p4Row) bool {
		for _, r := range rows {
			if r.typ == "Audit" && strings.Contains(r.body, "EXPORT") {
				return true
			}
		}
		return false
	}))

	// Стабильность прочитанного окна: записи первого чтения на месте и с тем же временем.
	after := p4Keys(p.recent(p.n1.admin, 12))
	lost := 0
	for k := range p4Keys(before) {
		if _, ok := after[k]; !ok {
			lost++
		}
	}
	p.say("перечитывание окна: из %d записей первого чтения пропало или изменило ключ (тип, guid, время, узел) %d", len(before.rows), lost)
}

// --- rights ---

func (p *p4Probe) phRights() {
	if p.n1.u1 == "" {
		p.say("u1 не вошла — фаза пропущена")
		return
	}
	from, to := p.window()
	req := func() *eventspb.ReadEventsRequest {
		return &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}
	}
	a := p.read(p.ctx(p.n1.admin), p.h1, req(), nil)
	u := p.read(p.ctx(p.n1.u1), p.h1, req(), nil)
	p.report("администратор", a, 3)
	p.report("u1", u, 3)
	count := func(r p4Read) (map[string]int, map[string]int) {
		t, s := map[string]int{}, map[string]int{}
		for _, row := range r.rows {
			t[row.typ]++
			sub := row.sub
			if i := strings.Index(sub, "/SourceEndpoint"); i > 0 {
				sub = sub[:i]
			}
			s[sub]++
		}
		return t, s
	}
	at, as := count(a)
	ut, us := count(u)
	p.say("типы администратора: %s", p4Map(at))
	p.say("типы u1:             %s", p4Map(ut))
	var miss []string
	for s, c := range as {
		if us[s] < c {
			miss = append(miss, fmt.Sprintf("%s %d→%d", s, c, us[s]))
		}
	}
	sort.Strings(miss)
	p.say("точки доступа, где u1 видит меньше: %v", miss)

	sec := securitypb.NewSecurityServiceClient(p.n1.cc)
	for _, who := range []string{"admin", "u1"} {
		tok := p.n1.admin
		if who == "u1" {
			tok = p.n1.u1
		}
		c, cancel := context.WithTimeout(p.ctx(tok), 30*time.Second)
		resp, err := sec.ListUserGlobalPermissions(c, &emptypb.Empty{})
		cancel()
		if err != nil {
			p.say("ListUserGlobalPermissions %s: %s", who, r1Err(err))
			continue
		}
		raw, _ := protojson.Marshal(resp)
		s := string(raw)
		p.say("%s: FEATURE_ACCESS_SYSTEM_JOURNAL в ответе — %v", who, strings.Contains(s, "FEATURE_ACCESS_SYSTEM_JOURNAL"))
		if who == "u1" {
			if len(s) > 1500 {
				s = s[:1500] + "…"
			}
			fmt.Printf("      %s\n", s)
		}
	}
}

// --- emit ---

func (p *p4Probe) phEmit() {
	day := p.recent(p.n1.admin, 24*60)
	hour := p.recent(p.n1.admin, 60)
	det := func(r p4Read) map[string]int {
		m := map[string]int{}
		for _, row := range r.rows {
			if row.typ == "DetectorEvent" {
				var b map[string]any
				_ = json.Unmarshal([]byte(row.body), &b)
				m[fmt.Sprintf("%v/%v/%v", row.sub, b["event_type"], b["state"])]++
			}
		}
		return m
	}
	p.say("DetectorEvent за сутки (AP/event_type/state): %s", p4Map(det(day)))
	p.say("DetectorEvent за час: %s", p4Map(det(hour)))

	logic := logicpb.NewLogicServiceClient(p.n1.cc)
	keys := p4Keys(p.recent(p.n1.admin, 10))
	call := time.Now()
	c, cancel := context.WithTimeout(p.ctx(p.n1.admin), 30*time.Second)
	resp, err := logic.RaiseAlert(c, &logicpb.RaiseAlertRequest{CameraAp: p4Cam1})
	cancel()
	p.say("RaiseAlert %s: %s, result=%v alert_id=%s", p4Cam1, r1Err(err), resp.GetResult(), resp.GetAlertId())
	fresh := p.waitNew(keys, call, 20*time.Second, func(rows []p4Row) bool {
		has := map[string]bool{}
		for _, r := range rows {
			has[r.typ] = true
		}
		return has["Alert"] && has["Audit"]
	})
	p.show(fresh)
	if resp.GetAlertId() == "" {
		return
	}
	keys = p4Keys(p.recent(p.n1.admin, 10))
	call = time.Now()
	c, cancel = context.WithTimeout(p.ctx(p.n1.admin), 30*time.Second)
	_, err = logic.BeginAlertReview(c, &logicpb.BeginAlertReviewRequest{CameraAp: p4Cam1, AlertId: resp.GetAlertId()})
	p.say("BeginAlertReview: %s", r1Err(err))
	_, err = logic.CompleteAlertReview(c, &logicpb.CompleteAlertReviewRequest{CameraAp: p4Cam1, AlertId: resp.GetAlertId(),
		Severity: eventspb.AlertState_SV_FALSE})
	cancel()
	p.say("CompleteAlertReview SV_FALSE: %s", r1Err(err))
	p.show(p.waitNew(keys, call, 15*time.Second, func(rows []p4Row) bool { return len(rows) >= 3 }))
}

// --- down ---

func (p *p4Probe) downReads(label string, from, to time.Time) {
	adm := p.ctx(p.n1.admin)
	r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}, nil)
	p.report(label+": без AP", r, 4)
	if ap := p.sub["Node2"]; ap != "" {
		r = p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
			Filters: &eventspb.SearchFilterArray{Filters: []*eventspb.SearchFilter{{Subjects: []string{ap}}}}}, nil)
		p.report(label+": AP Node2 "+ap, r, 4)
	}
	r = p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
		NodeDescriptions: []*eventspb.NodeDescription{{NodeName: "Node1"}, {NodeName: "Node2"}}}, nil)
	p.report(label+": node_descriptions Node1, Node2", r, 4)
}

func (p *p4Probe) phDown() {
	from, to := p.window()
	adm := p.ctx(p.n1.admin)
	base := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}, nil)
	p.report("до остановки", base, 4)
	p.stats(base) // заполняет p.sub
	cut := time.Now()
	beforeByNode := base.byNode()

	// Остановка Node2 посреди медленного чтения по возрастанию.
	stopped := false
	mid := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to)}, func(i int) {
		if !stopped {
			stopped = true
			code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node2/jobs")
			p.say("после порции #%d: DELETE задачи Node2 → %d %q %v; пауза 40 с", i, code, body, err)
			time.Sleep(40 * time.Second)
			return
		}
		time.Sleep(2 * time.Second)
	})
	p.report("чтение, во время которого остановлен Node2", mid, 20)

	// Ждём, пока Node2 перестанет отвечать в доменном чтении.
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}, nil)
		if r.byNode()["Node2"] == 0 || r.err != nil {
			p.say("Node2 пропал из чтения: %s, ошибка %s", p4Map(r.byNode()), r1Err(r.err))
			break
		}
		time.Sleep(3 * time.Second)
	}
	p.downReads("Node2 остановлен", from, to)

	code, body, err := o1SVCall("PUT", "/tasks/ngp/Node2/jobs")
	p.say("PUT задачи Node2 → %d %q %v; жду возврата истории Node2 до 6 мин", code, body, err)
	back := time.Now()
	deadline = time.Now().Add(6 * time.Minute)
	last := ""
	for time.Now().Before(deadline) {
		r := p.read(adm, p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, cut), Descending: true}, nil)
		s := fmt.Sprintf("%s ошибка %s unreachable %v", p4Map(r.byNode()), r1Err(r.err), func() []string {
			var u []string
			for _, pk := range r.pkts {
				u = append(u, pk.unreach...)
			}
			return u
		}())
		if s != last {
			p.say("через %v: %s", time.Since(back).Round(time.Second), s)
			last = s
		}
		if r.err == nil && r.byNode()["Node2"] >= beforeByNode["Node2"] {
			p.say("история Node2 вернулась: до остановки %d, сейчас %d (окно до %s)", beforeByNode["Node2"], r.byNode()["Node2"], p4TS(cut))
			break
		}
		time.Sleep(10 * time.Second)
	}
	p.downReads("Node2 запущен", from, time.Now().Add(time.Minute))
}
