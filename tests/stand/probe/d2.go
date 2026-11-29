package main

// Волна Д2 плана docs/plans/С-пробы-П-С-29-36.md (ЗАПИСЬ в стенд): домен.
// Фаза auth (П-С-30, Н-Р2): пять циклов. До AddNode Node3, сразу после ответа, при появлении
// Node3 в other_nodes и в nodes и далее раз в 2 с до 180 с проба входит на Node3 (AuthenticateEx2)
// под root и системной учёткой; после первого успеха — RenewSession2 и ListUsers. Затем DropNode
// и тот же опрос до возврата к своей базе Node3 (оба входа отклонены три опроса подряд).
// Фаза cycles (П-С-29, Н-Р1): 20 циклов AddNode Node3 → 45 с → DropNode → 45 с. Подписки
// PullEvents на Node1 и Node2 открыты всю пробу (типы адаптера плюс 50 InternalHostStatus);
// закрытие потока сервером проба пишет со временем и текстом и переоткрывает поток.
// Токены администратора и системной учётки проба получает заново раз в 3 мин: токен NGP живёт 300 с.
// Фаза restart (только явно, -d2-phases restart): Node3 входит в домен, супервизор перезапускает
// задачу Node3, проба опрашивает вход до 6 мин от запуска задачи и исключает Node3.
// Журнал — JSONL в .run/d2/, разбор — docs/dev-notes/работа/stand_d2_analyze.py.
// Node1 и Node2 из домена проба не выводит. После пробы Node3 должен быть свободен:
// иначе .run/nodeflip drop Node3.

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

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

type d2Probe struct {
	*d1Probe
	n2    *m1Node
	creds map[string]string
	nodes map[string]string
	n3    *grpc.ClientConn
}

// relogin — новые токены администратора и системной учётки на узле (как relogin в e2.go).
func d2Relogin(j *evJournal, n *m1Node, creds map[string]string, userKey, passKey string) {
	pass := creds[passKey]
	if pass == "" {
		pass = creds["CONFIGURATOR_DEV_NGP_PASSWORD"]
	}
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	adm, err := n.conn.Authenticate(c, creds[userKey], pass)
	if err != nil {
		j.note(n.name, "повторный вход администратора: %v", errText(err))
		return
	}
	sys, err := n.conn.Authenticate(c, creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
	if err != nil {
		j.note(n.name, "повторный вход системной учётки: %v", errText(err))
		return
	}
	n.mu.Lock()
	n.adm, n.sys = adm, sys
	n.mu.Unlock()
	j.write(map[string]any{"kind": "relogin", "stream": n.name})
}

func (n *m1Node) sysTok() string { n.mu.Lock(); defer n.mu.Unlock(); return n.sys.Token }

// where — где Node3 по EnumerateNodes через Node1: nodes, free_nodes, other_nodes, нет или ошибка.
func (p *d2Probe) where() string {
	c, cancel := p.n1.ctx()
	defer cancel()
	_, _, _, resp, err := d1Enum(c, p.n1.cc)
	if err != nil {
		return "ошибка " + errText(err)
	}
	for _, x := range resp.GetNodes() {
		if x.GetName() == d1Node {
			return "nodes"
		}
	}
	for _, x := range resp.GetFreeNodes() {
		if x.GetName() == d1Node {
			return "free_nodes"
		}
	}
	for _, x := range resp.GetOtherNodes() {
		if x.GetName() == d1Node {
			return "other_nodes"
		}
	}
	return "нет"
}

// login — вход одной учётки на Node3 без перевода адаптером; при успехе — RenewSession2 и ListUsers.
func (p *d2Probe) login(who string, full bool) (string, bool) {
	userKey, passKey := "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD"
	if who == "sys" {
		userKey, passKey = "CONFIGURATOR_SYSTEM_NGP_USER", "CONFIGURATOR_SYSTEM_NGP_PASSWORD"
	}
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tok, err := authRaw(c, p.n3, p.creds[userKey], p.creds[passKey])
	if err != nil {
		return errText(err), false
	}
	if !full {
		return "ok", true
	}
	r, err := authpb.NewAuthenticationServiceClient(p.n3).RenewSession2(withTok(c, tok), &authpb.RenewSessionRequest{})
	renew := errText(err)
	if err == nil {
		renew = fmt.Sprintf("error_code=%v token=%v", r.GetErrorCode(), r.GetTokenValue() != "")
	}
	lu, err := securitypb.NewSecurityServiceClient(p.n3).ListUsers(withTok(c, tok), &securitypb.ListUsersRequest{})
	users := errText(err)
	if err == nil {
		var names []string
		for _, u := range lu.GetUsers() {
			names = append(names, u.GetLogin())
		}
		sort.Strings(names)
		users = fmt.Sprintf("пользователей %d %v", len(names), names)
	}
	return fmt.Sprintf("ok; RenewSession2 %s; ListUsers %s", renew, users), true
}

// d2Poll — один опрос Node3: членство по Node1 и оба входа.
type d2Poll struct {
	where, root, sys string
	rootOK, sysOK    bool
}

func (x d2Poll) key() string { return x.where + " | root " + x.root + " | sys " + x.sys }

// poll опрашивает Node3; full — при первом успехе учётки ещё RenewSession2 и ListUsers.
func (p *d2Probe) poll(cycle int, label, reason string, t0 time.Time, seen map[string]bool) d2Poll {
	var x d2Poll
	x.where = p.where()
	x.root, x.rootOK = p.login("root", false)
	x.sys, x.sysOK = p.login("sys", false)
	for _, who := range []string{"root", "sys"} {
		ok := (who == "root" && x.rootOK) || (who == "sys" && x.sysOK)
		if ok && !seen[who] {
			seen[who] = true
			full, _ := p.login(who, true)
			p.j.write(map[string]any{"kind": "auth_first_ok", "stream": "N3", "cycle": cycle, "label": label, "who": who,
				"since_ms": time.Since(t0).Milliseconds(), "detail": full})
			p.log("N3", "[ц%d %s] +%v первый успех %s: %s", cycle, label, time.Since(t0).Round(time.Millisecond), who, full)
		}
	}
	p.j.write(map[string]any{"kind": "auth_poll", "stream": "N3", "cycle": cycle, "label": label, "reason": reason,
		"since_ms": time.Since(t0).Milliseconds(), "where": x.where, "root": x.root, "sys": x.sys})
	return x
}

// authSeries — опрос после AddNode или DropNode: при смене членства и раз в 2 с, до limit
// или до stop. Печатает только смены состояния.
func (p *d2Probe) authSeries(cycle int, label string, t0 time.Time, limit time.Duration, stop func(d2Poll, int) bool) {
	seen := map[string]bool{}
	last, lastWhere := "", ""
	streak := 0
	next := time.Now()
	for time.Since(t0) < limit {
		w := p.where()
		reason := ""
		if w != lastWhere {
			reason = "членство " + w
		} else if !time.Now().Before(next) {
			reason = "2 с"
		}
		if reason == "" {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		lastWhere = w
		next = time.Now().Add(2 * time.Second)
		x := p.poll(cycle, label, reason, t0, seen)
		if k := x.key(); k != last {
			p.log("N3", "[ц%d %s] +%v (%s) Node3 в %s; root %s; sys %s", cycle, label, time.Since(t0).Round(time.Millisecond),
				reason, x.where, x.root, x.sys)
			last, streak = k, 0
		}
		streak++
		if stop != nil && stop(x, streak) {
			p.log("N3", "[ц%d %s] +%v опрос окончен", cycle, label, time.Since(t0).Round(time.Millisecond))
			return
		}
	}
	p.log("N3", "[ц%d %s] предел %v", cycle, label, limit)
}

// phaseAuth — П-С-30: пять циклов приёма и исключения с опросом входа на Node3.
func (p *d2Probe) phaseAuth(cycles int) {
	fmt.Println("\n=== auth: П-С-30, вход root и системной учётки на Node3 после AddNode и DropNode (Н-Р2)")
	for i := 1; i <= cycles; i++ {
		p.j.write(map[string]any{"kind": "cycle", "phase": "auth", "cycle": i})
		pre := p.poll(i, "до", "до AddNode", time.Now(), map[string]bool{})
		p.log("N3", "[ц%d до] Node3 в %s; root %s; sys %s", i, pre.where, pre.root, pre.sys)
		if pre.where != "free_nodes" {
			p.log("E", "[ц%d] Node3 не свободен (%s) — фаза прервана", i, pre.where)
			return
		}
		tAdd := time.Now()
		c, cancel := p.n1.ctx()
		st := p.add(fmt.Sprintf("auth ц%d", i), c, p.n1.cc, nil)
		cancel()
		if st != "OK" {
			p.log("E", "[ц%d] AddNode %s — фаза прервана", i, st)
			return
		}
		p.authSeries(i, "после AddNode", tAdd, 180*time.Second, nil)

		tDrop := time.Now()
		p.drop(fmt.Sprintf("auth ц%d", i), d1Node)
		p.authSeries(i, "после DropNode", tDrop, 180*time.Second, func(x d2Poll, streak int) bool {
			return x.where == "free_nodes" && !x.rootOK && !x.sysOK && !strings.Contains(x.root, "Unavailable") && streak >= 3
		})
		time.Sleep(10 * time.Second)
	}
}

// watchMembership пишет каждое изменение места Node3 (опрос 200 мс) до конца окна.
func (p *d2Probe) watchMembership(cycle int, label string, t0 time.Time, window time.Duration) map[string]int64 {
	firsts := map[string]int64{}
	last := ""
	for time.Since(t0) < window {
		w := p.where()
		if w != last {
			ms := time.Since(t0).Milliseconds()
			if _, ok := firsts[w]; !ok {
				firsts[w] = ms
			}
			p.j.write(map[string]any{"kind": "member", "stream": "E", "cycle": cycle, "label": label, "since_ms": ms, "where": w})
			p.log("E", "[ц%d %s] +%v Node3 в %s", cycle, label, time.Since(t0).Round(time.Millisecond), w)
			last = w
		}
		time.Sleep(200 * time.Millisecond)
	}
	return firsts
}

// phaseCycles — П-С-29: n циклов AddNode → hold → DropNode → hold при открытых подписках.
func (p *d2Probe) phaseCycles(n int, hold time.Duration, closes func() int) {
	fmt.Printf("\n=== cycles: П-С-29, %d циклов AddNode → %v → DropNode → %v при PullEvents на Node1 и Node2 (Н-Р1)\n", n, hold, hold)
	type row struct {
		add, drop          string
		inOther, inNodes   int64
		outOther, outFree  int64
		closesAdd, closesD int
	}
	var rows []row
	for i := 1; i <= n; i++ {
		p.j.write(map[string]any{"kind": "cycle", "phase": "cycles", "cycle": i})
		if w := p.where(); w != "free_nodes" {
			p.log("E", "[ц%d] Node3 не свободен (%s) — фаза прервана", i, w)
			break
		}
		var r row
		c0 := closes()
		tAdd := time.Now()
		c, cancel := p.n1.ctx()
		r.add = p.add(fmt.Sprintf("cycles ц%d", i), c, p.n1.cc, nil)
		cancel()
		f := p.watchMembership(i, "после AddNode", tAdd, hold)
		r.inOther, r.inNodes = msOr(f, "other_nodes"), msOr(f, "nodes")
		c1 := closes()
		tDrop := time.Now()
		r.drop = p.drop(fmt.Sprintf("cycles ц%d", i), d1Node)
		f = p.watchMembership(i, "после DropNode", tDrop, hold)
		r.outOther, r.outFree = msOr(f, "other_nodes"), msOr(f, "free_nodes")
		r.closesAdd, r.closesD = c1-c0, closes()-c1
		rows = append(rows, r)
	}
	fmt.Println("\n== итог cycles: цикл | AddNode | other_nodes мс | nodes мс | DropNode | other_nodes мс | free_nodes мс | закрытий потоков в окне AddNode / DropNode")
	for i, r := range rows {
		fmt.Printf("  %2d | %s | %d | %d | %s | %d | %d | %d / %d\n", i+1, r.add, r.inOther, r.inNodes, r.drop, r.outOther, r.outFree, r.closesAdd, r.closesD)
	}
}

// phaseRestart — дополнение П-С-30 по слову владельца 2026-11-29: Node3 входит в домен, затем
// супервизор перезапускает всю задачу Node3 (DELETE и PUT /tasks/ngp/Node3/jobs). Проба ищет новый
// адрес NativeBL Node3 и опрашивает вход root и системной учётки до 6 мин от PUT; затем DropNode.
func (p *d2Probe) phaseRestart() {
	fmt.Println("\n=== restart: П-С-30, перезапуск задачи Node3 в домене и вход учёток домена")
	const n = 0 // номер цикла в журнале: 0 — фаза restart
	p.j.write(map[string]any{"kind": "cycle", "phase": "restart", "cycle": n})
	if w := p.where(); w != "free_nodes" {
		p.log("E", "[restart] Node3 не свободен (%s) — фаза прервана", w)
		return
	}
	tAdd := time.Now()
	c, cancel := p.n1.ctx()
	st := p.add("restart", c, p.n1.cc, nil)
	cancel()
	if st != "OK" {
		p.log("E", "[restart] AddNode %s — фаза прервана", st)
		return
	}
	p.authSeries(n, "после AddNode", tAdd, 40*time.Second, nil)
	if w := p.where(); w != "nodes" {
		p.log("E", "[restart] Node3 не в nodes (%s) через 40 с", w)
	}
	oldAddr, _ := o1Health(d1Node)
	tStop := time.Now()
	code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node3/jobs")
	p.j.write(map[string]any{"kind": "sv", "stream": "H", "call": "DELETE jobs", "code": code, "err": errText(err)})
	p.log("H", "DELETE /tasks/ngp/Node3/jobs: %d %.200s %v", code, body, errText(err))
	for time.Since(tStop) < 90*time.Second {
		_, body, _ := o1SVCall("GET", "/tasks/ngp/Node3/jobs")
		var js map[string]struct{ Desired, Status string }
		_ = json.Unmarshal([]byte(body), &js)
		if js["Node3"].Status != "running" {
			p.log("H", "+%v задача Node3: %+v", time.Since(tStop).Round(time.Millisecond), js["Node3"])
			break
		}
		time.Sleep(2 * time.Second)
	}
	p.log("E", "после остановки: Node3 в %s", p.where())
	tStart := time.Now()
	code, body, err = o1SVCall("PUT", "/tasks/ngp/Node3/jobs")
	p.j.write(map[string]any{"kind": "sv", "stream": "H", "call": "PUT jobs", "code": code, "err": errText(err)})
	p.log("H", "PUT /tasks/ngp/Node3/jobs: %d %.200s %v", code, body, errText(err))
	addr := ""
	for time.Since(tStart) < 6*time.Minute {
		a, checks := o1Health(d1Node)
		ok := a != "" && len(checks) > 0
		for _, ch := range checks {
			ok = ok && ch == "passing"
		}
		if ok {
			addr = a
			p.log("H", "+%v Node3 по супервизору %s %v (был %s)", time.Since(tStart).Round(time.Millisecond), a, checks, oldAddr)
			break
		}
		time.Sleep(2 * time.Second)
	}
	if addr == "" {
		p.log("E", "[restart] Node3 не поднялся за 6 мин — исключаю")
		p.drop("restart", d1Node)
		return
	}
	p.n3.Close()
	p.n3 = dialOpts(addr, d1Node, p.nodes["CONFIGURATOR_NGP_CA_FILE"])
	p.j.write(map[string]any{"kind": "sv", "stream": "H", "call": "ready", "since_ms": time.Since(tStart).Milliseconds()})
	p.authSeries(n, "после перезапуска", tStart, 6*time.Minute, func(x d2Poll, streak int) bool {
		return x.rootOK && x.sysOK && streak >= 3
	})
	tDrop := time.Now()
	p.drop("restart", d1Node)
	p.authSeries(n, "после DropNode", tDrop, 180*time.Second, func(x d2Poll, streak int) bool {
		return x.where == "free_nodes" && !x.rootOK && !x.sysOK && !strings.Contains(x.root, "Unavailable") && streak >= 3
	})
}

func msOr(m map[string]int64, k string) int64 {
	if v, ok := m[k]; ok {
		return v
	}
	return -1
}

func probeD2(nodes, creds map[string]string, out, phases string, authCycles, cycles int, hold time.Duration) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	want := map[string]bool{}
	for _, ph := range strings.Split(phases, ",") {
		if ph = strings.TrimSpace(ph); ph != "" {
			want[ph] = true
		}
	}
	all := len(want) == 0
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("d2-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== Д2 (ЗАПИСЬ): старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -d2", "phases": phases})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	defer n2.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		t := time.NewTicker(3 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				d2Relogin(j, n1, creds, "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
				d2Relogin(j, n2, creds, "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
			}
		}
	}()

	addr3, checks3 := o1Health(d1Node)
	if addr3 == "" {
		addr3 = nodes["STAND_NODE_NODE3_ADDR"]
	}
	n3 := dialOpts(addr3, d1Node, nodes["CONFIGURATOR_NGP_CA_FILE"])
	p := &d2Probe{d1Probe: &d1Probe{j: j, n1: n1}, n2: n2, creds: creds, nodes: nodes, n3: n3}
	p.log("H", "до: Node3 по супервизору %s %v", addr3, checks3)
	if w := p.where(); w != "free_nodes" {
		fail("Node3 не свободен (%s): сначала .run/nodeflip drop Node3", w)
	}

	// Подписки на всю пробу; закрытие сервером — запись и переоткрытие с тем же subscription_id.
	types := append(append([]eventspb.EEventType(nil), m1Types...), eventspb.EEventType_ET_InternalHostStatus)
	var smu sync.Mutex
	streams := map[string]*evStream{}
	var order []string
	closed := 0
	stamp := start.UnixNano()
	open := func(name string, n *m1Node) {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(n.cc), filter: m1Filter(types, false)}
		id := fmt.Sprintf("cfg-probe-d2-%s-%d", name, stamp)
		go func() {
			for k := 1; ctx.Err() == nil; k++ {
				sname := name
				if k > 1 {
					sname = fmt.Sprintf("%s#%d", name, k)
				}
				s, err := ev.open(ctx, sname, id, n.sysTok(), 10*time.Second)
				if err != nil {
					p.log(sname, "открыть не удалось: %v", err)
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Second):
					}
					continue
				}
				smu.Lock()
				streams[sname] = s
				order = append(order, sname)
				smu.Unlock()
				<-s.done
				s.mu.Lock()
				ended := s.ended
				s.mu.Unlock()
				if ctx.Err() != nil {
					return
				}
				smu.Lock()
				closed++
				smu.Unlock()
				p.log(sname, "поток закрыт сервером: %s; переоткрываю", ended)
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		}()
	}
	open("N1", n1)
	open("N2", n2)
	closes := func() int { smu.Lock(); defer smu.Unlock(); return closed }
	time.Sleep(10 * time.Second)

	if all || want["auth"] {
		p.phaseAuth(authCycles)
	}
	if all || want["cycles"] {
		p.phaseCycles(cycles, hold, closes)
	}
	if want["restart"] { // только по явной фазе: перезапускает задачу Node3
		p.phaseRestart()
	}
	if want["chpass"] { // только по явной фазе: ChangeConfig безопасности на Node1 (П-С-37)
		p.phaseChpass()
	}
	defer p.n3.Close()

	if w := p.where(); w == "nodes" || w == "other_nodes" {
		p.log("W", "Node3 в %s после пробы — исключаю", w)
		p.drop("уборка", d1Node)
		time.Sleep(5 * time.Second)
	}
	p.log("E", "после пробы: Node3 в %s", p.where())
	time.Sleep(5 * time.Second)

	fmt.Println("\n== итог потоков")
	smu.Lock()
	sort.Strings(order)
	for _, name := range order {
		(&evProbe{j: j}).report(streams[name])
	}
	fmt.Printf("закрытий потоков сервером за пробу: %d\n", closed)
	smu.Unlock()
	j.write(map[string]any{"kind": "end"})
	fmt.Printf("== конец, журнал %s\n", path)
}
