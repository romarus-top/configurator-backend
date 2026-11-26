package main

// Волна Д1 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): состав домена.
// Через Node1 проба принимает свободный Node3 (AddNode) и исключает его (DropNode) при открытых
// PullEvents на Node1, Node2 и самом Node3 (типы адаптера плюс 50 InternalHostStatus). До
// штатного приёма — AddNode под узкой учёткой (права) и с неверным CORBA-адресом (недоступный
// probe); после — повторный AddNode, затем DropNode, повторный DropNode и DropNode
// неизвестного узла. EnumerateNodes (nodes, free_nodes, other_nodes) и корень ListUnitsStream
// опрашиваются каждые 200 мс; uid узла после входа, порядок узлов в 20 подряд вызовах,
// index.Load. Ответы NativeBL Node3 — сырой код gRPC и текст (О1-5). Строки: П1-21, П13-16,
// П-С-6, П-С-13. Журнал — JSONL в .run/d1/. Node1 и Node2 из домена проба не выводит.
// После пробы Node3 должен снова быть свободным: иначе .run/nodeflip drop Node3.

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
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const d1Node = "Node3"

type d1Probe struct {
	j  *evJournal
	n1 *m1Node
}

func (p *d1Probe) log(stream, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	p.j.write(map[string]any{"kind": "note", "stream": stream, "msg": msg})
	fmt.Printf("%s %-6s %s\n", p.j.at(), stream, msg)
}

func d1NodeStr(x *domainpb.Node) string {
	return fmt.Sprintf("%s(display=%q state=%s integrity=%s grpc=%v corba=%d)", x.GetName(), x.GetDisplayName(),
		x.GetState(), x.GetIntegrityState(), x.GetGrpcEndpoints(), len(x.GetCorbaEndpoints()))
}

// enum — сырой EnumerateNodes через cc: имена членов, свободных и чужих узлов в порядке ответа.
func d1Enum(ctx context.Context, cc *grpc.ClientConn) (members, free, other []string, resp *domainpb.EnumerateNodesResponse, err error) {
	resp, err = domainpb.NewDomainManagerClient(cc).EnumerateNodes(ctx, &domainpb.EnumerateNodesRequest{})
	for _, x := range resp.GetNodes() {
		members = append(members, x.GetName())
	}
	for _, x := range resp.GetFreeNodes() {
		free = append(free, x.GetName())
	}
	for _, x := range resp.GetOtherNodes() {
		other = append(other, x.GetName())
	}
	return
}

// rootHosts — узлы среди детей домена в корне ListUnitsStream.
func d1RootHosts(ctx context.Context, conn *ngp.Conn) ([]string, error) {
	roots, _, _, err := conn.ListUnitsStream(ctx, []string{"root"}, 0)
	var hs []string
	for _, r := range roots {
		for _, d := range r.Children {
			for _, c := range d.Children {
				hs = append(hs, c.UID)
			}
		}
	}
	return hs, err
}

// state — строка состояния Node3 через Node1 для опроса.
func (p *d1Probe) state() string {
	c, cancel := p.n1.ctx()
	defer cancel()
	m, f, o, resp, err := d1Enum(c, p.n1.cc)
	where := "нет"
	for _, x := range resp.GetNodes() {
		if x.GetName() == d1Node {
			where = "nodes " + x.GetState().String()
		}
	}
	for _, x := range resp.GetFreeNodes() {
		if x.GetName() == d1Node {
			where = "free_nodes " + x.GetState().String()
		}
	}
	for _, x := range resp.GetOtherNodes() {
		if x.GetName() == d1Node {
			where = "other_nodes " + x.GetState().String()
		}
	}
	hs, rerr := d1RootHosts(c, p.n1.conn)
	inRoot := false
	for _, h := range hs {
		if h == "hosts/"+d1Node {
			inRoot = true
		}
	}
	return fmt.Sprintf("EnumerateNodes %s: Node3 в %s; nodes=%v free=%v other=%v; корень %s: Node3=%v", errText(err), where, m, f, o, errText(rerr), inRoot)
}

// watch опрашивает state каждые 200 мс до cond или limit; пишет только смены.
func (p *d1Probe) watch(label string, t0 time.Time, limit time.Duration, cond func(string) bool) time.Duration {
	last := ""
	for time.Since(t0) < limit {
		st := p.state()
		if st != last {
			p.j.write(map[string]any{"kind": "watch", "stream": "E", "label": label, "since_ms": time.Since(t0).Milliseconds(), "state": st})
			p.log("E", "[%s] +%v %s", label, time.Since(t0).Round(time.Millisecond), st)
			last = st
		}
		if cond(st) {
			return time.Since(t0)
		}
		time.Sleep(200 * time.Millisecond)
	}
	p.log("E", "[%s] условие не наступило за %v", label, limit)
	return -1
}

func (p *d1Probe) add(label string, ctx context.Context, cc *grpc.ClientConn, endpoints []string) string {
	req := &domainpb.AddNodeRequest{NodeName: d1Node}
	if len(endpoints) > 0 {
		req.Option = &domainpb.AddNodeRequest_CorbaInterface{CorbaInterface: &domainpb.AddNodeRequest_CorbaInterfaceOption{Endpoints: endpoints}}
	}
	t0 := time.Now()
	resp, err := domainpb.NewDomainManagerClient(cc).AddNode(ctx, req)
	p.j.write(map[string]any{"kind": "add", "stream": "W", "label": label, "status": resp.GetStatus().String(),
		"node_name": resp.GetNodeName(), "err": errText(err), "ms": time.Since(t0).Milliseconds()})
	p.log("W", "AddNode %s за %d мс: err=%v status=%v node_name=%q", label, time.Since(t0).Milliseconds(), errText(err), resp.GetStatus(), resp.GetNodeName())
	if err != nil {
		return "err"
	}
	return resp.GetStatus().String()
}

func (p *d1Probe) drop(label, node string) string {
	c, cancel := p.n1.ctx()
	defer cancel()
	t0 := time.Now()
	resp, err := domainpb.NewDomainManagerClient(p.n1.cc).DropNode(c, &domainpb.DropNodeRequest{NodeName: node})
	p.j.write(map[string]any{"kind": "drop", "stream": "W", "label": label, "node": node, "status": resp.GetStatus().String(),
		"err": errText(err), "ms": time.Since(t0).Milliseconds()})
	p.log("W", "DropNode %s (%s) за %d мс: err=%v status=%v", label, node, time.Since(t0).Milliseconds(), errText(err), resp.GetStatus())
	if err != nil {
		return "err"
	}
	return resp.GetStatus().String()
}

// snap — EnumerateNodes целиком, корень, ListUnitsStream hosts/Node3, порядок 20 вызовов, index.Load.
func (p *d1Probe) snap(label string) {
	c, cancel := p.n1.ctx()
	defer cancel()
	rec := map[string]any{"kind": "snap", "stream": "S", "label": label}
	_, _, _, resp, err := d1Enum(c, p.n1.cc)
	var ns, fs, os_ []string
	for _, x := range resp.GetNodes() {
		ns = append(ns, d1NodeStr(x))
	}
	for _, x := range resp.GetFreeNodes() {
		fs = append(fs, d1NodeStr(x))
	}
	for _, x := range resp.GetOtherNodes() {
		os_ = append(os_, d1NodeStr(x))
	}
	rec["nodes"], rec["free_nodes"], rec["other_nodes"], rec["enum_err"] = ns, fs, os_, errText(err)
	p.log("S", "[%s] EnumerateNodes %v: nodes=%v free_nodes=%v other_nodes=%v", label, errText(err), ns, fs, os_)

	// П13-16: порядок узлов — 20 вызовов подряд.
	orders := map[string]int{}
	for i := 0; i < 20; i++ {
		m, f, _, _, err := d1Enum(c, p.n1.cc)
		if err != nil {
			orders["err "+errText(err)]++
			continue
		}
		orders[strings.Join(m, ",")+" | "+strings.Join(f, ",")]++
	}
	rec["orders"] = orders
	p.log("S", "[%s] порядок nodes | free_nodes за 20 вызовов: %v", label, orders)

	hs, err := d1RootHosts(c, p.n1.conn)
	rec["root_hosts"], rec["root_err"] = hs, errText(err)
	p.log("S", "[%s] корень: узлы %v %v", label, hs, errText(err))
	us, nf, unr, err := p.n1.conn.ListUnitsStream(c, []string{"hosts/" + d1Node}, 0)
	var got []string
	for _, u := range us {
		var ch []string
		for _, x := range u.Children {
			ch = append(ch, x.UID)
		}
		got = append(got, fmt.Sprintf("%s(%s, display=%q, status=%q, детей %d: %v)", u.UID, u.Type, u.DisplayName, u.Status, len(ch), ch))
	}
	rec["node3_units"] = map[string]any{"units": got, "not_found": nf, "unreachable": unr, "err": errText(err)}
	p.log("S", "[%s] ListUnitsStream hosts/Node3 %v: units=%v not_found=%v unreachable=%v", label, errText(err), got, nf, unr)

	t0 := time.Now()
	sn, err := index.Load(c, p.n1.conn)
	if err != nil {
		rec["index_err"] = errText(err)
		p.log("S", "[%s] index.Load: %v", label, errText(err))
	} else {
		var nodes []string
		for _, n := range sn.Nodes {
			nodes = append(nodes, n.UID)
		}
		_, berr := index.Build(sn)
		rec["index"] = map[string]any{"nodes": nodes, "cameras": len(sn.Cameras), "missing_nodes": sn.MissingNodes, "build_err": errText(berr)}
		p.log("S", "[%s] index.Load за %d мс: узлы %v; камер %d; MissingNodes=%v; Build %v", label, time.Since(t0).Milliseconds(),
			nodes, len(sn.Cameras), sn.MissingNodes, errText(berr))
	}
	p.j.write(rec)
}

// n3 — ответы NativeBL самого Node3: вход root и EnumerateNodes, сырой код gRPC (О1-5).
type d1N3 struct {
	cc         *grpc.ClientConn
	user, pass string
}

// authRaw — AuthenticateEx2 без перевода адаптером: ошибка — сырой статус gRPC или error_code.
func authRaw(ctx context.Context, cc *grpc.ClientConn, user, pass string) (string, error) {
	r, err := authpb.NewAuthenticationServiceClient(cc).AuthenticateEx2(ctx, &authpb.AuthenticateRequest{UserName: user, Password: pass})
	if err != nil {
		return "", err
	}
	if r.GetErrorCode() != authpb.AuthenticateResponseEx_AUTHENTICATE_CODE_OK || r.GetTokenValue() == "" {
		return "", fmt.Errorf("error_code=%v", r.GetErrorCode())
	}
	return r.GetTokenValue(), nil
}

func (n *d1N3) state() string {
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := authRaw(c, n.cc, n.user, n.pass)
	if err != nil {
		return "Authenticate " + errText(err)
	}
	m, f, o, _, err := d1Enum(withTok(c, res), n.cc)
	return fmt.Sprintf("Authenticate ok; EnumerateNodes %s nodes=%v free=%v other=%v", errText(err), m, f, o)
}

func probeD1(nodes, creds map[string]string, out string) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("d1-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== Д1 (ЗАПИСЬ): старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -d1"})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	defer n2.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n1.renew(ctx, j)
	p := &d1Probe{j: j, n1: n1}

	// Сам Node3 — свободный узел со своей базой учёток; вход тем же root.
	addr3, checks3 := o1Health(d1Node)
	p.log("H", "до: Node3 по супервизору %s %v, в stand-nodes.env %s", addr3, checks3, nodes["STAND_NODE_NODE3_ADDR"])
	if addr3 == "" {
		addr3 = nodes["STAND_NODE_NODE3_ADDR"]
	}
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	n3 := &d1N3{cc: dialOpts(addr3, d1Node, ca), user: creds["CONFIGURATOR_DEV_NGP_USER"], pass: creds["CONFIGURATOR_DEV_NGP_PASSWORD"]}
	defer n3.cc.Close()
	p.log("N3", "Node3 %s: %s", addr3, n3.state())

	types := append(append([]eventspb.EEventType(nil), m1Types...), eventspb.EEventType_ET_InternalHostStatus)
	streams := map[string]*evStream{}
	var order []string
	var smu sync.Mutex
	stamp := start.UnixNano()
	// open открывает поток и после закрытия сервером переоткрывает его с тем же subscription_id
	// (как адаптер, internal/ngp/events.go): имена N1, N1#2, N1#3 …
	open := func(name string, cc *grpc.ClientConn, tok func() string, current bool) {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(cc), filter: m1Filter(types, current)}
		id := fmt.Sprintf("cfg-probe-d1-%s-%d", name, stamp)
		go func() {
			for k := 1; ctx.Err() == nil; k++ {
				sname := name
				if k > 1 {
					sname = fmt.Sprintf("%s#%d", name, k)
				}
				s, err := ev.open(ctx, sname, id, tok(), 10*time.Second)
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
				p.log(sname, "поток закрыт: %s; переоткрываю", ended)
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
			}
		}()
	}
	open("N1", n1.cc, func() string { return n1.sys.Token }, false)
	open("N2", n2.cc, func() string { return n2.sys.Token }, false)
	{
		// Свой root у свободного Node3 другой; пробуем системную учётку.
		c, cc := context.WithTimeout(context.Background(), 10*time.Second)
		tok, err := authRaw(c, n3.cc, creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
		cc()
		if err != nil {
			p.log("N3", "вход системной учётки для потока: %v", errText(err))
		} else {
			open("N3", n3.cc, func() string { return tok }, false)
		}
	}
	time.Sleep(10 * time.Second)

	p.snap("до")
	p.log("E", "до: %s", p.state())

	// П13-16: права — AddNode под узкой учёткой.
	{
		c, cc := context.WithTimeout(context.Background(), 60*time.Second)
		narrow, err := n1.conn.Authenticate(c, creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"])
		if err != nil {
			p.log("W", "вход узкой учётки: %v", errText(err))
		} else {
			p.add("узкая учётка", ngp.WithToken(c, narrow.Token), n1.cc, nil)
		}
		cc()
	}
	addedEarly := false
	if strings.Contains(p.state(), "Node3 в nodes") {
		addedEarly = true
		p.log("W", "Node3 вошёл в домен под узкой учёткой")
	}
	// П13-16: недоступный probe — неверный CORBA-адрес.
	if !addedEarly {
		c, cc := n1.ctx()
		st := p.add("неверный CORBA-адрес", c, n1.cc, []string{"corbaloc::127.0.0.1:1/HostAgent"})
		cc()
		if st == "OK" {
			addedEarly = true
		}
	}

	// Штатный приём (П-С-6, П-С-13, П1-21).
	var tAdd time.Time
	if !addedEarly {
		c, cc := n1.ctx()
		tAdd = time.Now()
		p.add("штатно", c, n1.cc, nil)
		cc()
	} else {
		tAdd = time.Now()
	}
	inAt := p.watch("после AddNode", tAdd, 90*time.Second, func(s string) bool {
		return strings.Contains(s, "Node3 в nodes") && strings.Contains(s, "Node3=true")
	})
	p.log("E", "Node3 в nodes и в корне через %v после AddNode", inAt.Round(time.Millisecond))
	// Ответы самого Node3 после приёма: вход по базе домена, EnumerateNodes.
	last := ""
	for t := time.Now(); time.Since(t) < 60*time.Second; time.Sleep(time.Second) {
		st := n3.state()
		if st != last {
			p.log("N3", "+%v %s", time.Since(tAdd).Round(time.Millisecond), st)
			last = st
		}
		if strings.Contains(st, "Node3") && strings.Contains(st, "Authenticate ok") && strings.Contains(st, "nodes=[") && !strings.Contains(st, "nodes=[]") &&
			strings.Contains(st, "Node1") {
			break
		}
	}
	a3, ch3 := o1Health(d1Node)
	p.log("H", "после приёма: Node3 по супервизору %s %v", a3, ch3)
	time.Sleep(10 * time.Second)

	// Повторный приём.
	{
		c, cc := n1.ctx()
		p.add("повтор", c, n1.cc, nil)
		cc()
	}
	p.snap("в домене")
	time.Sleep(20 * time.Second)

	// Исключение.
	tDrop := time.Now()
	p.drop("штатно", d1Node)
	outAt := p.watch("после DropNode", tDrop, 90*time.Second, func(s string) bool {
		return strings.Contains(s, "Node3 в free_nodes") && strings.Contains(s, "Node3=false")
	})
	p.log("E", "Node3 в free_nodes и не в корне через %v после DropNode", outAt.Round(time.Millisecond))
	p.drop("повтор", d1Node)
	p.drop("неизвестный узел", "NodeX")
	last = ""
	for t := time.Now(); time.Since(t) < 30*time.Second; time.Sleep(time.Second) {
		st := n3.state()
		if st != last {
			p.log("N3", "+%v %s", time.Since(tDrop).Round(time.Millisecond), st)
			last = st
		}
	}
	a3, ch3 = o1Health(d1Node)
	p.log("H", "после исключения: Node3 по супервизору %s %v", a3, ch3)
	p.snap("после")

	fmt.Println("== итог потоков")
	smu.Lock()
	sort.Strings(order)
	for _, name := range order {
		(&evProbe{j: j}).report(streams[name])
	}
	smu.Unlock()
	b, _ := json.Marshal(map[string]any{"in_ms": inAt.Milliseconds(), "out_ms": outAt.Milliseconds()})
	j.write(map[string]any{"kind": "end", "timing": json.RawMessage(b)})
	fmt.Printf("== конец, журнал %s\n", path)
}

// probeD1Ident — флаг -d1-ident (ЗАПИСЬ, П13-16): подтверждение личности узла. AddNode с именем
// Node3 и CORBA-адресами Node4 (NGP сверяет HostName по адресу, ../ngp.axxon/BL/NativeBL/DomainManager.cpp:295-313)
// и AddNode неизвестного имени. Узел, который всё же вошёл в домен, проба сразу исключает.
func probeD1Ident(nodes, creds map[string]string, out string) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("d1ident-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== Д1 личность узла (ЗАПИСЬ): старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -d1-ident"})
	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()
	p := &d1Probe{j: j, n1: n1}

	c, cancel := n1.ctx()
	_, _, _, resp, err := d1Enum(c, n1.cc)
	cancel()
	if err != nil {
		fail("EnumerateNodes: %v", err)
	}
	var ep4 []string
	for _, x := range resp.GetFreeNodes() {
		if x.GetName() == "Node4" {
			ep4 = x.GetCorbaEndpoints()
		}
	}
	p.log("S", "CORBA-адреса Node4 из free_nodes: %v", ep4)
	if len(ep4) == 0 {
		fail("Node4 не свободен или без CORBA-адресов")
	}
	members := func() []string {
		c, cancel := n1.ctx()
		defer cancel()
		m, _, _, _, _ := d1Enum(c, n1.cc)
		return m
	}
	check := func(label string) {
		time.Sleep(10 * time.Second)
		m := members()
		p.log("E", "[%s] через 10 с: nodes=%v; %s", label, m, p.state())
		for _, n := range m {
			if n == "Node3" || n == "Node4" {
				p.log("W", "узел %s вошёл в домен — исключаю", n)
				p.drop("возврат", n)
			}
		}
	}
	c, cancel = n1.ctx()
	p.add("имя Node3, адреса Node4", c, n1.cc, ep4)
	cancel()
	check("имя Node3, адреса Node4")

	c, cancel = n1.ctx()
	t0 := time.Now()
	r, err := domainpb.NewDomainManagerClient(n1.cc).AddNode(c, &domainpb.AddNodeRequest{NodeName: "NodeX"})
	cancel()
	j.write(map[string]any{"kind": "add", "stream": "W", "label": "неизвестное имя NodeX", "status": r.GetStatus().String(),
		"node_name": r.GetNodeName(), "err": errText(err), "ms": time.Since(t0).Milliseconds()})
	p.log("W", "AddNode NodeX за %d мс: err=%v status=%v node_name=%q", time.Since(t0).Milliseconds(), errText(err), r.GetStatus(), r.GetNodeName())
	check("NodeX")
	fmt.Printf("== конец, журнал %s\n", path)
}
