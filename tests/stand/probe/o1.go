package main

// Волна О1 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): отказ узла Node2.
// Супервизор снимает задачу Node2 (DELETE /v1/tasks/ngp/Node2/jobs) при открытых PullEvents
// на Node1 и Node2. Через Node1 до, во время и после отказа: EnumerateNodes, ListUnitsStream
// узлов и смешанного списка uid, ListCameras, BatchGetCameras, GetCamerasByComponents, индекс
// бакенда (index.Load, index.Build); во время отказа — ChangeConfig и SetObjectsMembership на
// объекты Node2 и смешанные, RenewSession2 на Node1 токеном Node2. Затем PUT задачи и ответы
// NativeBL Node2 до входа в домен. Строки: П0-1, П1-16, С-12, П1-4, П1-10, П3-5, П12-1, П12-10,
// П12-11, П13а-5…П13а-7, П-С-8, П-БД-5, П-БД-25. Журнал — JSONL в .run/o1/. Последний узел
// домена проба не трогает: Node1 остаётся в домене. После пробы — scripts/stand-nodes.py и
// docs/dev-notes/работа/stand_reset.sh.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const o1SV = "http://127.0.0.1:4000/v1"

const (
	o1Dev1 = "hosts/Node1/DeviceIpint.1"
	o1Ap1  = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
	o1Dev3 = "hosts/Node2/DeviceIpint.3"
	o1Ch3  = "hosts/Node2/DeviceIpint.3/VideoChannel.0"
	o1Ap3  = "hosts/Node2/DeviceIpint.3/SourceEndpoint.video:0:0"
	o1Dev4 = "hosts/Node2/DeviceIpint.4"
)

type o1Probe struct {
	j      *evJournal
	n1, n2 *m1Node
	uids   map[string][]string // метка снимка → все uid (П0-1)
}

func (p *o1Probe) log(stream, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	p.j.write(map[string]any{"kind": "note", "stream": stream, "msg": msg})
	fmt.Printf("%s %-6s %s\n", p.j.at(), stream, msg)
}

func errText(err error) string {
	if err == nil {
		return "ok"
	}
	if st, ok := status.FromError(err); ok {
		return fmt.Sprintf("%v %q", st.Code(), st.Message())
	}
	return err.Error()
}

func o1SVCall(method, path string) (int, string, error) {
	req, err := http.NewRequest(method, o1SV+path, nil)
	if err != nil {
		return 0, "", err
	}
	cl := &http.Client{Timeout: 5 * time.Minute}
	resp, err := cl.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, strings.TrimSpace(string(b)), nil
}

type o1HealthEntry struct {
	Service struct {
		Address string
		Tags    []string
	}
	Checks []struct{ Status string }
}

type o1Job struct {
	JobID     string `json:"jobId"`
	TaskGroup string `json:"taskGroup"`
	Allocated struct {
		NetworkPorts []struct {
			Label string
			Value int
		} `json:"networkPorts"`
	} `json:"allocated"`
}

func o1GetJSON(url string, v any) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(v)
}

// o1AddAllocated — выделенные порты NativeBL задач узлов: группа ngp/ngprunner,
// jobId ngprunner.<узел> (../supervisor2/svisor/logmonitor/loader.go:33-34), метка NGP_NATIVE_BL.
func o1AddAllocated(out map[string]map[string]bool, jobs []o1Job) {
	for _, j := range jobs {
		if j.TaskGroup != "ngp/ngprunner" {
			continue
		}
		node := strings.TrimPrefix(j.JobID, "ngprunner.")
		for _, p := range j.Allocated.NetworkPorts {
			if p.Label == "NGP_NATIVE_BL" {
				if out[node] == nil {
					out[node] = map[string]bool{}
				}
				out[node][strconv.Itoa(p.Value)] = true
			}
		}
	}
}

// o1PickHealth — адрес NativeBL и проверки узла по записям здоровья. После restore у узла
// ~2-3 мин две записи: старый порт из снимка (passing, процесса нет) и новый (С1-2,
// docs/dev-notes/работа/stand_c1_restore.out.txt:35-39). Из нескольких записей берётся одна:
// все проверки passing и порт выделен задаче узла; иначе адреса нет. То же правило —
// scripts/stand-nodes.py (nodes_from_health).
func o1PickHealth(node string, entries []o1HealthEntry, alloc map[string]map[string]bool) (string, []string) {
	type rec struct {
		addr, port string
		checks     []string
		passing    bool
	}
	var recs []rec
	for _, e := range entries {
		if len(e.Service.Tags) == 0 || e.Service.Tags[0] != node {
			continue
		}
		r := rec{passing: len(e.Checks) > 0}
		for _, c := range e.Checks {
			r.checks = append(r.checks, c.Status)
			r.passing = r.passing && c.Status == "passing"
		}
		for _, t := range e.Service.Tags {
			if v, ok := strings.CutPrefix(t, "port-nativebl="); ok {
				r.addr, r.port = e.Service.Address+":"+v, v
				break
			}
		}
		recs = append(recs, r)
	}
	switch len(recs) {
	case 0:
		return "", nil
	case 1:
		return recs[0].addr, recs[0].checks
	}
	var good []rec
	for _, r := range recs {
		if r.passing && alloc[node][r.port] {
			good = append(good, r)
		}
	}
	if len(good) == 1 {
		return good[0].addr, good[0].checks
	}
	out := []string{"дубли записей, подождите"}
	for _, r := range recs {
		out = append(out, fmt.Sprintf("%s[%s]", r.port, strings.Join(r.checks, " ")))
	}
	return "", out
}

// o1Health — адрес NativeBL и состояния проверок узла по /health/service/axxon-next-node
// и выделенным портам задач агентов (/nodes, /nodes/<агент>/jobs).
func o1Health(node string) (string, []string) {
	var entries []o1HealthEntry
	if err := o1GetJSON(o1SV+"/health/service/axxon-next-node", &entries); err != nil {
		return "", []string{err.Error()}
	}
	alloc := map[string]map[string]bool{}
	var agents []struct{ Name string }
	if err := o1GetJSON(o1SV+"/nodes", &agents); err != nil {
		return "", []string{err.Error()}
	}
	for _, a := range agents {
		var jobs []o1Job
		if err := o1GetJSON(o1SV+"/nodes/"+a.Name+"/jobs", &jobs); err != nil {
			return "", []string{err.Error()}
		}
		o1AddAllocated(alloc, jobs)
	}
	return o1PickHealth(node, entries, alloc)
}

// snap — снимок чтений через Node1.
func (p *o1Probe) snap(label string) {
	n := p.n1
	c, cancel := n.ctx()
	defer cancel()
	rec := map[string]any{"kind": "snap", "stream": "S", "label": label}
	var all []string
	t0 := time.Now()
	nodes, err := n.conn.EnumerateNodes(c)
	var ns []string
	for _, x := range nodes {
		ns = append(ns, fmt.Sprintf("%s state=%s allocated=%v", x.Name, x.State, x.Allocated))
	}
	sort.Strings(ns)
	rec["enumerate"], rec["enumerate_err"], rec["enumerate_ms"] = ns, errText(err), time.Since(t0).Milliseconds()
	p.log("S", "[%s] EnumerateNodes %v за %d мс: %v", label, errText(err), time.Since(t0).Milliseconds(), ns)

	lu := func(name string, uids []string) {
		t0 := time.Now()
		us, nf, unr, err := n.conn.ListUnitsStream(c, uids, 0)
		var got []string
		for _, u := range us {
			got = append(got, fmt.Sprintf("%s(%s, status=%q, детей %d)", u.UID, u.Type, u.Status, len(u.Children)))
			all = append(all, u.UID)
			for _, ch := range u.Children {
				all = append(all, ch.UID)
			}
		}
		rec[name] = map[string]any{"units": got, "not_found": nf, "unreachable": unr, "err": errText(err), "ms": time.Since(t0).Milliseconds()}
		p.log("S", "[%s] ListUnitsStream %s %v за %d мс: units=%v not_found=%v unreachable=%v", label, name, errText(err),
			time.Since(t0).Milliseconds(), got, nf, unr)
	}
	lu("nodes", []string{"hosts/Node1", "hosts/Node2"})
	lu("mixed", []string{o1Dev1, o1Dev3, o1Dev4, o1Ch3})

	t0 = time.Now()
	cams, err := n.conn.ListCameras(c, 1000)
	var aps []string
	for _, cam := range cams {
		aps = append(aps, cam.AccessPoint)
	}
	sort.Strings(aps)
	all = append(all, aps...)
	rec["list_cameras"], rec["list_cameras_err"] = aps, errText(err)
	p.log("S", "[%s] ListCameras %v за %d мс: %d камер %v", label, errText(err), time.Since(t0).Milliseconds(), len(aps), aps)

	bg := func(name string, fn func(context.Context, []string) ([]ngp.Camera, []string, []string, error)) {
		t0 := time.Now()
		cams, nf, unr, err := fn(c, []string{o1Ap1, o1Ap3})
		var got []string
		for _, cam := range cams {
			got = append(got, cam.AccessPoint)
		}
		rec[name] = map[string]any{"cameras": got, "not_found": nf, "unreachable": unr, "err": errText(err)}
		p.log("S", "[%s] %s(ap1, ap3) %v за %d мс: cameras=%v not_found=%v unreachable=%v", label, name, errText(err),
			time.Since(t0).Milliseconds(), got, nf, unr)
	}
	bg("BatchGetCameras", n.conn.BatchGetCameras)
	bg("GetCamerasByComponents", n.conn.GetCamerasByComponents)

	t0 = time.Now()
	sn, err := index.Load(c, n.conn)
	if err != nil {
		rec["index_err"] = errText(err)
		p.log("S", "[%s] index.Load: %v за %d мс", label, errText(err), time.Since(t0).Milliseconds())
	} else {
		var ic []string
		for _, cam := range sn.Cameras {
			ic = append(ic, cam.AccessPoint)
		}
		sort.Strings(ic)
		var dv []string
		for _, d := range sn.Devices {
			dv = append(dv, d.UID)
		}
		sort.Strings(dv)
		_, berr := index.Build(sn)
		rec["index"] = map[string]any{"cameras": ic, "devices": dv, "missing_nodes": sn.MissingNodes,
			"archives_complete": sn.ArchivesComplete, "storages": len(sn.Storages), "build_err": errText(berr)}
		p.log("S", "[%s] index.Load за %d мс: камер %d %v; устройств %v; MissingNodes=%v; ArchivesComplete=%v; хранилищ %d; Build %v",
			label, time.Since(t0).Milliseconds(), len(ic), ic, dv, sn.MissingNodes, sn.ArchivesComplete, len(sn.Storages), errText(berr))
	}
	sort.Strings(all)
	p.uids[label] = dedup(all)
	p.j.write(rec)
}

func dedup(s []string) []string {
	var out []string
	for i, v := range s {
		if i == 0 || v != s[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// watchNodes пишет смену состояния узлов в EnumerateNodes через Node1 раз в секунду.
func (p *o1Probe) watchNodes(ctx context.Context) {
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
		c, cancel := p.n1.ctx()
		c, cancel2 := context.WithTimeout(c, 10*time.Second)
		nodes, err := p.n1.conn.EnumerateNodes(c)
		cancel2()
		cancel()
		var ns []string
		for _, x := range nodes {
			ns = append(ns, fmt.Sprintf("%s=%s/%v", x.Name, x.State, x.Allocated))
		}
		sort.Strings(ns)
		cur := strings.Join(ns, " ") + " " + errText(err)
		if cur != last {
			p.j.write(map[string]any{"kind": "nodes", "stream": "E", "nodes": ns, "err": errText(err)})
			fmt.Printf("%s E      EnumerateNodes(Node1): %v %v\n", p.j.at(), ns, errText(err))
			last = cur
		}
	}
}

// writes — правки во время отказа Node2 через Node1 (П12-1, П12-10, П12-11, П1-10).
func (p *o1Probe) writes(folderA string, n2tok ngp.Session) {
	n := p.n1
	cc := func(label string, ch []ngp.UnitChange) {
		c, cancel := n.ctx()
		defer cancel()
		t0 := time.Now()
		r, err := n.conn.ChangeConfig(c, nil, ch, nil)
		p.j.write(map[string]any{"kind": "write", "stream": "W", "label": label, "failed": fmt.Sprintf("%+v", r.Failed), "err": errText(err)})
		p.log("W", "ChangeConfig %s за %d мс: err=%v failed=%+v", label, time.Since(t0).Milliseconds(), errText(err), r.Failed)
	}
	cc("dev3 (Node2) display_name", []ngp.UnitChange{{UID: o1Dev3, Type: "DeviceIpint", Props: map[string]any{"display_name": "Камера 3 О1"}}})
	cc("dev1 (Node1) + dev3 (Node2) display_name", []ngp.UnitChange{
		{UID: o1Dev1, Type: "DeviceIpint", Props: map[string]any{"display_name": "Главный вход О1"}},
		{UID: o1Dev3, Type: "DeviceIpint", Props: map[string]any{"display_name": "Камера 3 О1"}},
	})
	cc("dev4 (Node2) enabled=true", []ngp.UnitChange{{UID: o1Dev4, Type: "DeviceIpint", Props: map[string]any{"enabled": true}}})
	if name, _, err := (&m1Probe{j: p.j}).unitName(n, o1Dev1); err == nil {
		p.log("W", "после правки: имя dev1 через Node1 = %q", name)
	}

	sm := func(label string, add, rem []*groupspb.Membership) {
		c, cancel := n.ctx()
		defer cancel()
		t0 := time.Now()
		resp, err := groupspb.NewGroupManagerClient(n.cc).SetObjectsMembership(c, &groupspb.SetObjectsMembershipRequest{AddedObjects: add, RemovedObjects: rem})
		fa, fr := resp.GetFailedAddedObjects(), resp.GetFailedRemovedObjects()
		p.j.write(map[string]any{"kind": "write", "stream": "W", "label": label, "failed_added": fmt.Sprintf("%v", fa),
			"failed_removed": fmt.Sprintf("%v", fr), "err": errText(err)})
		p.log("W", "SetObjectsMembership %s за %d мс: err=%v failed_added=%v failed_removed=%v", label, time.Since(t0).Milliseconds(), errText(err), fa, fr)
	}
	sm("ap3 (Node2) → папка A", []*groupspb.Membership{{Object: o1Ap3, GroupId: folderA}}, nil)
	sm("ap1 (Node1) + ap3 (Node2) → папка A", []*groupspb.Membership{{Object: o1Ap1, GroupId: folderA}, {Object: o1Ap3, GroupId: folderA}}, nil)
	sm("ap1 + ap3 из папки A", nil, []*groupspb.Membership{{Object: o1Ap1, GroupId: folderA}, {Object: o1Ap3, GroupId: folderA}})
	c, cancel := n.ctx()
	g1, err := n.conn.GroupIDs(c, o1Ap1)
	cancel()
	p.log("W", "после: группы ap1 через Node1 = %v %v", g1, errText(err))

	// П1-10: RenewSession2 на Node1 токеном Node2 при остановленном Node2.
	c, cancel = context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	t0 := time.Now()
	rs, err := authpb.NewAuthenticationServiceClient(n.cc).RenewSession2(withTok(c, n2tok.Token), &authpb.RenewSessionRequest{})
	p.j.write(map[string]any{"kind": "renew", "stream": "W", "err": errText(err), "error_code": rs.GetErrorCode().String(),
		"expires_at": rs.GetExpiresAt(), "token_len": len(rs.GetTokenValue())})
	p.log("W", "RenewSession2 на Node1 токеном Node2 за %d мс: %v error_code=%v expires_at=%v длина токена=%d", time.Since(t0).Milliseconds(),
		errText(err), rs.GetErrorCode(), rs.GetExpiresAt(), len(rs.GetTokenValue()))
	_, err = securitypb.NewSecurityServiceClient(n.cc).GetRestrictedConfig(withTok(c, n2tok.Token), &securitypb.GetRestrictedConfigRequest{})
	p.log("W", "GetRestrictedConfig на Node1 токеном Node2: %v", errText(err))
	if rs.GetTokenValue() != "" {
		_, err = securitypb.NewSecurityServiceClient(n.cc).GetRestrictedConfig(withTok(c, rs.GetTokenValue()), &securitypb.GetRestrictedConfigRequest{})
		p.log("W", "GetRestrictedConfig на Node1 продлённым токеном: %v", errText(err))
	}
}

// startWatch — С-12: ответы NativeBL Node2 после PUT, пока узел не отдаёт свою камеру.
func (p *o1Probe) startWatch(nodes, creds map[string]string, limit time.Duration) (addr string) {
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	deadline := time.Now().Add(limit)
	lastH, lastA := "", ""
	var conn *ngp.Conn
	connAddr := ""
	for time.Now().Before(deadline) {
		a, checks := o1Health("Node2")
		h := fmt.Sprintf("%s %v", a, checks)
		if h != lastH {
			p.log("H", "супервизор: Node2 адрес %q проверки %v", a, checks)
			lastH = h
		}
		if a != "" && a != connAddr {
			if conn != nil {
				conn.Close()
			}
			var err error
			conn, err = ngp.Dial(ngp.Config{Addr: a, ServerName: "Node2", CAFile: ca, CallTimeout: 10 * time.Second})
			if err != nil {
				p.log("A", "Dial %s: %v", a, err)
				conn = nil
			}
			connAddr = a
		}
		if conn != nil {
			c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			t0 := time.Now()
			s, err := conn.Authenticate(c, creds["CONFIGURATOR_TEST_ACTAS_USER"], creds["CONFIGURATOR_TEST_ACTAS_PASSWORD"])
			out := "Authenticate " + errText(err)
			done := false
			if err == nil {
				cc := ngp.WithToken(c, s.Token)
				nodesR, err := conn.EnumerateNodes(cc)
				var ns []string
				for _, x := range nodesR {
					ns = append(ns, x.Name+"="+x.State)
				}
				sort.Strings(ns)
				out += fmt.Sprintf("; EnumerateNodes %v %v", errText(err), ns)
				us, nf, unr, err := conn.ListUnitsStream(cc, []string{o1Dev3, o1Dev1}, 0)
				var got []string
				for _, u := range us {
					got = append(got, u.UID)
				}
				out += fmt.Sprintf("; ListUnitsStream(dev3, dev1) %v units=%v nf=%v unr=%v", errText(err), got, nf, unr)
				done = err == nil && len(got) == 2
			}
			cancel()
			if out != lastA {
				p.log("A", "Node2 %s (за %d мс): %s", connAddr, time.Since(t0).Milliseconds(), out)
				lastA = out
			}
			if done {
				conn.Close()
				return connAddr
			}
		}
		time.Sleep(2 * time.Second)
	}
	if conn != nil {
		conn.Close()
	}
	p.log("A", "Node2 не ответил полностью за %v", limit)
	return connAddr
}

func probeO1(nodes, creds map[string]string, out string, hold time.Duration) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	var desired struct {
		Folders []struct{ GUID string } `json:"folders"`
	}
	b, err := os.ReadFile("tests/stand/desired.json")
	if err != nil || json.Unmarshal(b, &desired) != nil || len(desired.Folders) == 0 {
		fail("tests/stand/desired.json: %v", err)
	}
	folderA := desired.Folders[0].GUID
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("o1-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== О1 (ЗАПИСЬ): старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -o1", "hold": hold.String()})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n1.renew(ctx, j)
	p := &o1Probe{j: j, n1: n1, n2: n2, uids: map[string][]string{}}
	addr2, _ := o1Health("Node2")
	p.log("H", "до: Node2 по супервизору %s, в stand-nodes.env %s", addr2, nodes["STAND_NODE_NODE2_ADDR"])

	streams := map[string]*evStream{}
	var order []string
	var smu sync.Mutex
	stamp := start.UnixNano()
	open := func(n *m1Node, name, id, tok string) *evStream {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(n.cc), filter: m1Filter(m1Types, false)}
		s, err := ev.open(ctx, name, id, tok, 10*time.Second)
		if err != nil {
			p.log(name, "открыть не удалось: %v", err)
			return nil
		}
		smu.Lock()
		streams[name] = s
		order = append(order, name)
		smu.Unlock()
		return s
	}
	firstPacket := func(name string) {
		// П-БД-25: что в первых пакетах потока — CameraChangedEvent/IpDeviceState по каждой камере.
		time.Sleep(8 * time.Second)
		smu.Lock()
		s := streams[name]
		smu.Unlock()
		if s == nil {
			return
		}
		s.mu.Lock()
		kinds := map[string]int{}
		for k, v := range s.kinds {
			kinds[k] = v
		}
		s.mu.Unlock()
		p.log(name, "первые 8 с: %v", kinds)
	}
	id1, id2 := fmt.Sprintf("cfg-probe-o1-N1-%d", stamp), fmt.Sprintf("cfg-probe-o1-N2-%d", stamp)
	open(n1, "N1", id1, n1.sys.Token)
	open(n2, "N2", id2, n2.sys.Token)
	firstPacket("N1")
	firstPacket("N2")
	go p.watchNodes(ctx)

	p.snap("до")

	// Остановка Node2.
	p.log("H", "DELETE /tasks/ngp/Node2/jobs")
	t0 := time.Now()
	code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node2/jobs")
	p.log("H", "DELETE ответ %d за %d мс: %.300s %v", code, time.Since(t0).Milliseconds(), body, err)
	tDown := time.Now()
	for i := 0; i < 10; i++ {
		_, body, _ := o1SVCall("GET", "/tasks/ngp/Node2/jobs")
		var st map[string]struct {
			Desired, Status string
		}
		_ = json.Unmarshal([]byte(body), &st)
		p.log("H", "задача Node2: %+v", st["Node2"])
		if st["Node2"].Status != "running" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	c2, cancel2 := n2.ctx()
	_, err = n2.conn.EnumerateNodes(c2)
	cancel2()
	p.log("N2c", "EnumerateNodes на старом адресе Node2: %v", errText(err))

	time.Sleep(time.Until(tDown.Add(15 * time.Second)))
	p.snap("отказ+15с")
	p.writes(folderA, n2.adm)
	// Новый поток на Node1 во время отказа (П-БД-25).
	open(n1, "N1down", fmt.Sprintf("cfg-probe-o1-N1down-%d", stamp), n1.sys.Token)
	firstPacket("N1down")
	time.Sleep(time.Until(tDown.Add(hold)))
	p.snap(fmt.Sprintf("отказ+%v", hold))

	// Запуск Node2.
	p.log("H", "PUT /tasks/ngp/Node2/jobs")
	t0 = time.Now()
	code, body, err = o1SVCall("PUT", "/tasks/ngp/Node2/jobs")
	p.log("H", "PUT ответ %d за %d мс: %.300s %v", code, time.Since(t0).Milliseconds(), body, err)
	newAddr := p.startWatch(nodes, creds, 6*time.Minute)
	p.log("H", "Node2 снова отвечает через %v после PUT, адрес %s (был %s)", time.Since(t0).Round(time.Second), newAddr, addr2)
	time.Sleep(10 * time.Second)
	p.snap("после")

	// П-БД-25 и П13а-7: новый поток на перезапущенном Node2 и повтор того же subscription_id.
	if newAddr != "" {
		nodes2 := map[string]string{}
		for k, v := range nodes {
			nodes2[k] = v
		}
		nodes2["STAND_NODE_NODE2_ADDR"] = newAddr
		n2b := m1Connect(j, nodes2, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
		defer n2b.conn.Close()
		open(n2b, "N2re", id2, n2b.sys.Token)
		open(n2b, "N2new", fmt.Sprintf("cfg-probe-o1-N2new-%d", stamp), n2b.sys.Token)
		open(n1, "N1new", fmt.Sprintf("cfg-probe-o1-N1new-%d", stamp), n1.sys.Token)
		firstPacket("N2re")
		firstPacket("N2new")
		firstPacket("N1new")
	}
	time.Sleep(20 * time.Second)

	// П0-1: стабильность uid после перезапуска узла.
	before, after := p.uids["до"], p.uids["после"]
	fmt.Printf("== uid до %d, после %d, совпадают %v\n", len(before), len(after), strings.Join(before, ",") == strings.Join(after, ","))
	j.write(map[string]any{"kind": "uids", "before": before, "after": after})

	fmt.Println("== итог потоков")
	smu.Lock()
	sort.Strings(order)
	for _, name := range order {
		(&evProbe{j: j}).report(streams[name])
	}
	smu.Unlock()
	j.write(map[string]any{"kind": "end"})
	fmt.Printf("== конец, журнал %s\n", path)
}
