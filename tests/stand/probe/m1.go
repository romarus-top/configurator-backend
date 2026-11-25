package main

// Волна М1 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): два узла, оба живы.
// Подписки PullEvents на Node1 и Node2 одновременно; правки через один узел и чтение через другой.
// Строки: Д11-1, С-5, С-6, С-10, П3-3, П3-7, П3-11, П12-4, П11-4, П13-17, П13-18, П-БД-17,
// П-БД-24, П-БД-26, П-БД-8 (малая группа с page_size=1). Журнал — JSONL в .run/m1/;
// разбор — docs/dev-notes/работа/stand_m1_events.py. После пробы стенд возвращают
// к tests/stand/desired.json скриптом docs/dev-notes/работа/stand_reset.sh.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	logicpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/logic"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// m1Types — белый список адаптера и тип 4 (как -events adapter) плюс 19, 21, 45, 72 для М1.
var m1Types = append(append([]eventspb.EEventType(nil), evTypesAdapter...),
	eventspb.EEventType_ET_GroupMembershipChangedEvent, // уже в списке; повтор безвреден
	eventspb.EEventType_ET_CameraArmStateEvent,
	eventspb.EEventType_ET_ConfigLinkageChangedEvent,
	eventspb.EEventType_ET_MacroConfigEvent,
)

func m1Filter(types []eventspb.EEventType, current bool, exclude ...eventspb.EEventType) *eventspb.EventFilters {
	seen := map[eventspb.EEventType]bool{}
	f := &eventspb.EventFilters{}
	for _, t := range types {
		if !seen[t] {
			seen[t] = true
			f.Include = append(f.Include, &eventspb.EventFilter{EventType: t, CurrentNodeEventsOnly: current})
		}
	}
	for _, t := range exclude {
		f.Exclude = append(f.Exclude, &eventspb.EventFilter{EventType: t})
	}
	return f
}

type m1Node struct {
	name string
	conn *ngp.Conn
	cc   *grpc.ClientConn // сырые вызовы: DomainNotifier, ListCameras по страницам, LogicService
	mu   sync.Mutex
	adm  ngp.Session // root на Node1, root2 на Node2
	sys  ngp.Session
}

func (n *m1Node) tok() string { n.mu.Lock(); defer n.mu.Unlock(); return n.adm.Token }

func (n *m1Node) ctx() (context.Context, context.CancelFunc) {
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	return ngp.WithToken(c, n.tok()), cancel
}

type m1Probe struct {
	j      *evJournal
	n1, n2 *m1Node
	step   int
	failed int
}

func m1UUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// do — шаг пробы: edit_start, вызов, edit_done; ошибка не прерывает пробу.
func (p *m1Probe) do(n *m1Node, label string, fn func(context.Context) (any, error)) (any, error) {
	p.step++
	st := p.step
	p.j.write(map[string]any{"kind": "edit_start", "stream": "W", "step": st, "node": n.name, "label": label})
	c, cancel := n.ctx()
	t0 := time.Now()
	res, err := fn(c)
	cancel()
	rec := map[string]any{"kind": "edit_done", "stream": "W", "step": st, "node": n.name, "label": label,
		"took_ms": time.Since(t0).Milliseconds()}
	if res != nil {
		rec["res"] = fmt.Sprintf("%+v", res)
	}
	if err != nil {
		rec["err"] = err.Error()
		p.failed++
	}
	p.j.write(rec)
	fmt.Printf("%s W      шаг %d [%s] %s: %v err=%v\n", p.j.at(), st, n.name, label, res, err)
	return res, err
}

func changeOn(n *m1Node, uid, typ string, props map[string]any) func(context.Context) (any, error) {
	return func(c context.Context) (any, error) {
		r, err := n.conn.ChangeConfig(c, nil, []ngp.UnitChange{{UID: uid, Type: typ, Props: props}}, nil)
		if len(r.Failed) > 0 && err == nil {
			err = fmt.Errorf("failed: %+v", r.Failed)
		}
		return nil, err
	}
}

// unitName читает display_name и config_etag объекта через узел n.
func (p *m1Probe) unitName(n *m1Node, uid string) (string, string, error) {
	c, cancel := n.ctx()
	defer cancel()
	us, nf, unr, err := n.conn.ListUnitsStream(c, []string{uid}, 0)
	if err != nil {
		return "", "", err
	}
	if len(us) != 1 {
		return "", "", fmt.Errorf("not_found=%v unreachable=%v", nf, unr)
	}
	return us[0].DisplayName, us[0].ConfigETag, nil
}

// camName читает имя камеры через BatchGetCameras узла n.
func (p *m1Probe) camName(n *m1Node, ap string) (string, error) {
	c, cancel := n.ctx()
	defer cancel()
	cams, nf, unr, err := n.conn.BatchGetCameras(c, []string{ap})
	if err != nil {
		return "", err
	}
	if len(cams) != 1 {
		return "", fmt.Errorf("not_found=%v unreachable=%v", nf, unr)
	}
	return cams[0].DisplayName, nil
}

// visible — П11-4: опрос раз в 20 мс через оба узла, пока ListUnitsStream и BatchGetCameras
// не отдадут новое имя; до limit.
func (p *m1Probe) visible(step int, uid, ap, want string, limit time.Duration) {
	type res struct {
		node, how string
		ms        int64
		tries     int
		last      string
	}
	var wg sync.WaitGroup
	out := make(chan res, 4)
	t0 := time.Now()
	for _, n := range []*m1Node{p.n1, p.n2} {
		for _, how := range []string{"ListUnitsStream", "BatchGetCameras"} {
			wg.Add(1)
			go func(n *m1Node, how string) {
				defer wg.Done()
				r := res{node: n.name, how: how, ms: -1}
				for time.Since(t0) < limit {
					r.tries++
					var got string
					var err error
					if how == "ListUnitsStream" {
						got, _, err = p.unitName(n, uid)
					} else {
						got, err = p.camName(n, ap)
					}
					if err != nil {
						r.last = "err: " + err.Error()
					} else {
						r.last = got
					}
					if err == nil && got == want {
						r.ms = time.Since(t0).Milliseconds()
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				out <- r
			}(n, how)
		}
	}
	wg.Wait()
	close(out)
	for r := range out {
		p.j.write(map[string]any{"kind": "visible", "stream": "R", "step": step, "node": r.node, "how": r.how,
			"uid": uid, "want": want, "ms": r.ms, "tries": r.tries, "last": r.last})
		fmt.Printf("%s R      шаг %d: %s через %s — %d мс (%d попыток, последнее %q)\n", p.j.at(), step, r.how, r.node, r.ms, r.tries, r.last)
	}
}

// pages — П-БД-8: ListCameras(group_ids) по страницам с page_size; каждый пакет в журнал.
func (p *m1Probe) pages(n *m1Node, label string, groups []string, size int32) {
	cl := domainpb.NewDomainServiceClient(n.cc)
	token := ""
	var all []string
	var packets []map[string]any
	for page := 0; page < 20; page++ {
		c, cancel := n.ctx()
		cs, err := cl.ListCameras(c, &domainpb.ListCamerasRequest{
			PageToken: token, PageSize: size, View: domainpb.EViewMode_VIEW_MODE_NO_CHILD_OBJECTS, GroupIds: groups})
		if err != nil {
			cancel()
			packets = append(packets, map[string]any{"page": page, "err": err.Error()})
			break
		}
		next := ""
		for {
			r, err := cs.Recv()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				packets = append(packets, map[string]any{"page": page, "err": status.Convert(err).Message()})
				break
			}
			aps := []string{}
			for _, it := range r.GetItems() {
				aps = append(aps, it.GetAccessPoint())
				all = append(all, it.GetAccessPoint())
			}
			packets = append(packets, map[string]any{"page": page, "items": aps, "next": r.GetNextPageToken() != ""})
			if r.GetNextPageToken() != "" {
				next = r.GetNextPageToken()
			}
		}
		cancel()
		if next == "" {
			break
		}
		token = next
	}
	p.j.write(map[string]any{"kind": "pages", "stream": "R", "node": n.name, "label": label, "size": size, "packets": packets, "all": all})
	fmt.Printf("%s R      %s через %s: пакетов %d, камеры %v\n", p.j.at(), label, n.name, len(packets), all)
}

// armState — П-БД-26: armed камеры в ListCameras и свойства пакета устройства, похожие на охрану.
func (p *m1Probe) armState(n *m1Node, label, ap, dev string) {
	c, cancel := n.ctx()
	defer cancel()
	rec := map[string]any{"kind": "arm_read", "stream": "R", "node": n.name, "label": label, "ap": ap}
	cs, err := domainpb.NewDomainServiceClient(n.cc).BatchGetCameras(c, &domainpb.BatchGetCamerasRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: ap}}})
	if err != nil {
		rec["err"] = err.Error()
	} else {
		for {
			r, err := cs.Recv()
			if err != nil {
				break
			}
			for _, it := range r.GetItems() {
				rec["armed"] = it.GetArmed()
			}
		}
	}
	us, _, _, err := n.conn.ListUnitsStream(c, []string{dev}, 0)
	if err == nil && len(us) == 1 {
		props := map[string]any{}
		for k, v := range us[0].Properties {
			if strings.Contains(strings.ToLower(k), "arm") {
				props[k] = v
			}
		}
		rec["unit_arm_props"] = props
	}
	p.j.write(rec)
	fmt.Printf("%s R      %s через %s: armed=%v props=%v\n", p.j.at(), label, n.name, rec["armed"], rec["unit_arm_props"])
}

func (p *m1Probe) arm(n *m1Node, ap string, st eventspb.CameraArmStateEvent_ECameraArmState, timeout time.Duration) {
	label := fmt.Sprintf("охрана %s: %s", strings.TrimPrefix(st.String(), "CS_"), n.adm.Login)
	if timeout > 0 {
		label += fmt.Sprintf(", timeout %v", timeout)
	}
	p.do(n, label, func(c context.Context) (any, error) {
		req := &logicpb.ChangeArmStateRequest{CameraAp: ap, State: st}
		if timeout > 0 {
			req.Timeout = durationpb.New(timeout)
		}
		_, err := logicpb.NewLogicServiceClient(n.cc).ChangeArmState(c, req)
		return nil, err
	})
}

// groupIDs — П13-18: group_ids камеры через узел n.
func (p *m1Probe) groupIDs(n *m1Node, step int, ap string) []string {
	c, cancel := n.ctx()
	defer cancel()
	g, err := n.conn.GroupIDs(c, ap)
	rec := map[string]any{"kind": "group_ids", "stream": "R", "step": step, "node": n.name, "ap": ap, "groups": g}
	if err != nil {
		rec["err"] = err.Error()
	}
	p.j.write(rec)
	return g
}

// waitGroups — опрос group_ids через оба узла раз в 50 мс, пока has(g) == want; до limit.
func (p *m1Probe) waitGroups(step int, ap, g string, want bool, limit time.Duration) {
	for _, n := range []*m1Node{p.n1, p.n2} {
		t0 := time.Now()
		ms, tries := int64(-1), 0
		for time.Since(t0) < limit {
			tries++
			has := false
			c, cancel := n.ctx()
			ids, err := n.conn.GroupIDs(c, ap)
			cancel()
			for _, id := range ids {
				has = has || id == g
			}
			if err == nil && has == want {
				ms = time.Since(t0).Milliseconds()
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		p.j.write(map[string]any{"kind": "group_wait", "stream": "R", "step": step, "node": n.name, "ap": ap, "group": g,
			"want": want, "ms": ms, "tries": tries})
		fmt.Printf("%s R      шаг %d: группа %s у %s = %v через %s — %d мс\n", p.j.at(), step, g[:8], ap, want, n.name, ms)
	}
}

// crossToken — С-5: токен одного узла на другом узле (унарный вызов и PullEvents).
func (p *m1Probe) crossToken(from, to *m1Node) {
	c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err := securitypb.NewSecurityServiceClient(to.cc).GetRestrictedConfig(withTok(c, from.tok()), &securitypb.GetRestrictedConfigRequest{})
	st := status.Convert(err)
	rec := map[string]any{"kind": "cross_token", "stream": "X", "from": from.name, "to": to.name,
		"unary_code": st.Code().String(), "unary_msg": st.Message()}
	ev := &evProbe{j: p.j, ev: eventspb.NewDomainNotifierClient(to.cc), filter: m1Filter(m1Types, false)}
	name := "X" + from.name[4:] + to.name[4:]
	s, err := ev.open(c, name, fmt.Sprintf("cfg-probe-m1-%s-%d", name, time.Now().UnixNano()), from.tok(), 5*time.Second)
	if err != nil {
		rec["pull_err"] = err.Error()
	} else {
		s.mu.Lock()
		rec["pull_packets"], rec["pull_items"] = s.packets, s.items
		s.mu.Unlock()
		s.cancel()
		<-s.done
	}
	p.j.write(rec)
	fmt.Printf("%s X      токен %s на %s: GetRestrictedConfig %v %q; PullEvents %v\n", p.j.at(), from.name, to.name,
		st.Code(), st.Message(), rec["pull_err"])
}

func m1Connect(j *evJournal, nodes, creds map[string]string, name, userKey, passKey string) *m1Node {
	addr := nodes["STAND_NODE_"+strings.ToUpper(name)+"_ADDR"]
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	if addr == "" {
		fail("узла %s нет в deploy/stand-nodes.env", name)
	}
	conn, err := ngp.Dial(ngp.Config{Addr: addr, ServerName: name, CAFile: ca, CallTimeout: 60 * time.Second})
	if err != nil {
		fail("ngp.Dial %s: %v", name, err)
	}
	pass := creds[passKey]
	if pass == "" {
		pass = creds["CONFIGURATOR_DEV_NGP_PASSWORD"]
	}
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	adm, err := conn.Authenticate(c, creds[userKey], pass)
	if err != nil {
		fail("вход %s на %s: %v", creds[userKey], name, err)
	}
	sys, err := conn.Authenticate(c, creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
	if err != nil {
		fail("вход системной учётки на %s: %v", name, err)
	}
	j.note(name, "вход %s и системной учётки; срок администратора до %s", adm.Login, adm.ExpiresAt.Format(time.RFC3339))
	return &m1Node{name: name, conn: conn, cc: dialOpts(addr, name, ca), adm: adm, sys: sys}
}

// renew продлевает сессию администратора узла раз в 3 мин.
func (n *m1Node) renew(ctx context.Context, j *evJournal) {
	t := time.NewTicker(3 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n.mu.Lock()
			s := n.adm
			n.mu.Unlock()
			rc, c := context.WithTimeout(ctx, 30*time.Second)
			ns, err := n.conn.Renew(rc, s, time.Now())
			c()
			if err != nil {
				j.note(n.name, "продление: %v", err)
				continue
			}
			n.mu.Lock()
			n.adm = ns
			n.mu.Unlock()
		}
	}
}

func probeM1(nodes, creds map[string]string, out, phases string) {
	want := func(ph string) bool { return phases == "" || strings.Contains(","+phases+",", ","+ph+",") }
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	var desired struct {
		Domain struct {
			RootGroup string `json:"rootGroup"`
		} `json:"domain"`
		Folders []struct {
			GUID, Name string
		} `json:"folders"`
	}
	b, err := os.ReadFile("tests/stand/desired.json")
	if err != nil || json.Unmarshal(b, &desired) != nil || desired.Domain.RootGroup == "" || len(desired.Folders) == 0 {
		fail("tests/stand/desired.json: %v", err)
	}
	root, folderA := desired.Domain.RootGroup, desired.Folders[0].GUID

	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("m1-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== М1 (ЗАПИСЬ): старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -m1", "root_group": root, "folder_a": folderA, "phases": phases})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	defer n2.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n1.renew(ctx, j)
	go n2.renew(ctx, j)
	p := &m1Probe{j: j, n1: n1, n2: n2}
	stamp := start.UnixNano()
	gS := m1UUID()

	// Подписки (системная учётка, как у бакенда): основные, только свой узел, с исключениями и по subject.
	streams := map[string]*evStream{}
	var order []string
	open := func(n *m1Node, name, tok string, f *eventspb.EventFilters) {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(n.cc), filter: f}
		s, err := ev.open(ctx, name, fmt.Sprintf("cfg-probe-m1-%s-%d", name, stamp), tok, 10*time.Second)
		if err != nil {
			j.note(name, "открыть не удалось: %v", err)
			return
		}
		j.write(map[string]any{"kind": "stream_info", "stream": name, "node": n.name, "filter": fmt.Sprintf("%v", f)})
		streams[name] = s
		order = append(order, name)
	}
	ex := []eventspb.EEventType{eventspb.EEventType_ET_IpDeviceStateChangedEvent, eventspb.EEventType_ET_ComponentChangedEvent}
	open(n1, "N1", n1.sys.Token, m1Filter(m1Types, false))
	open(n2, "N2", n2.sys.Token, m1Filter(m1Types, false))
	open(n1, "N1cur", n1.sys.Token, m1Filter(m1Types, true))
	open(n2, "N2cur", n2.sys.Token, m1Filter(m1Types, true))
	open(n1, "N1ex", n1.sys.Token, m1Filter(m1Types, false, ex...))
	subj := &eventspb.EventFilters{Include: []*eventspb.EventFilter{
		{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: "hosts/Node1"},
		{EventType: eventspb.EEventType_ET_CameraChangedEvent, Subject: "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"},
		{EventType: eventspb.EEventType_ET_CameraArmStateEvent, Subject: "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"},
	}}
	open(n2, "N2subj", n2.sys.Token, subj)
	// Узкая учётка без прав на камеры (Ч3) — охрана без фильтра по правам (П-БД-24).
	if u := creds["CONFIGURATOR_STAND_NARROW_NGP_USER"]; u != "" {
		c, cl := context.WithTimeout(ctx, 30*time.Second)
		ns, err := n1.conn.Authenticate(c, u, creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"])
		cl()
		if err != nil {
			j.note("N1nar", "вход узкой учётки: %v", err)
		} else {
			open(n1, "N1nar", ns.Token, m1Filter([]eventspb.EEventType{eventspb.EEventType_ET_CameraArmStateEvent,
				eventspb.EEventType_ET_CameraChangedEvent, eventspb.EEventType_ET_ConfigChangedEvent}, false))
		}
	}
	time.Sleep(8 * time.Second) // кэш подписки и первый пульс — до правок
	mark := func(phase string) {
		j.write(map[string]any{"kind": "phase", "stream": "W", "phase": phase})
		fmt.Printf("%s ==     фаза %s\n", j.at(), phase)
	}
	gap := 5 * time.Second

	const (
		dev1 = "hosts/Node1/DeviceIpint.1"
		ap1  = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
		ap2  = "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
		dev3 = "hosts/Node2/DeviceIpint.3"
		ch3  = "hosts/Node2/DeviceIpint.3/VideoChannel.0"
		ap3  = "hosts/Node2/DeviceIpint.3/SourceEndpoint.video:0:0"
		stB  = "hosts/Node1/MultimediaStorage.AntiqueWhite"
	)

	// С-5: токен узла на другом узле.
	if want("token") {
		mark("token")
		p.crossToken(n1, n2)
		p.crossToken(n2, n1)

		// П11-4, П3-3, С-6: правка через один узел, чтение через оба.
	}
	if want("edit") {
		mark("edit")
		name1 := fmt.Sprintf("Главный вход М1-%d", stamp%1000)
		p.do(n1, "имя устройства 1 через Node1", changeOn(n1, dev1, "DeviceIpint", map[string]any{"display_name": name1}))
		p.visible(p.step, dev1, ap1, name1, 10*time.Second)
		time.Sleep(gap)
		name3 := fmt.Sprintf("Камера 3 М1-%d", stamp%1000)
		p.do(n2, "имя устройства 3 через Node2", changeOn(n2, dev3, "DeviceIpint", map[string]any{"display_name": name3}))
		p.visible(p.step, dev3, ap3, name3, 10*time.Second)
		time.Sleep(gap)
		p.do(n1, "имя устройства 3 через Node1 (чужой узел)", changeOn(n1, dev3, "DeviceIpint", map[string]any{"display_name": name3 + "x"}))
		p.visible(p.step, dev3, ap3, name3+"x", 10*time.Second)
		time.Sleep(gap)

		// Д11-1, С-10, П12-4: SharedKV через один узел — тип 80 на обоих.
	}
	if want("kv") {
		mark("kv")
		kvKey := "configurator/probe/m1/a"
		p.do(n1, "SharedKV запись через Node1", func(c context.Context) (any, error) {
			r, err := n1.conn.KVCommit(c, []ngp.KVRecord{{Key: kvKey, Value: []byte("m1-1")}})
			return r, err
		})
		time.Sleep(gap)
		p.do(n2, "SharedKV запись через Node2", func(c context.Context) (any, error) {
			c2, cancel := n2.ctx()
			defer cancel()
			cur, err := n2.conn.KVGet(c2, []ngp.KVRecord{{Key: kvKey}}, false)
			rev := ""
			if err == nil && len(cur) == 1 {
				rev = cur[0].Revision
			}
			return n2.conn.KVCommit(c, []ngp.KVRecord{{Key: kvKey, Revision: rev, Value: []byte("m1-2")}})
		})
		time.Sleep(gap)
		p.do(n1, "SharedKV удаление через Node1", func(c context.Context) (any, error) { return n1.conn.KVRemove(c, []string{kvKey}) })
		time.Sleep(gap)

		// П-БД-8: малая группа, page_size=1, на двух узлах; смена членства.
	}
	if want("pages") {
		mark("pages")
		p.do(n1, "создать группу S", func(c context.Context) (any, error) {
			return nil, n1.conn.ChangeGroups(c, []ngp.Group{{UID: gS, Name: "М1 группа S", ParentID: root}}, nil)
		})
		p.do(n1, "камеры 1 и 3 в группу S", func(c context.Context) (any, error) {
			f1, err := n1.conn.SetMembership(c, ap1, []string{gS}, nil)
			if err != nil {
				return f1, err
			}
			return n1.conn.SetMembership(c, ap3, []string{gS}, nil)
		})
		time.Sleep(2 * time.Second)
		for _, n := range []*m1Node{n1, n2} {
			p.pages(n, "группа S: камеры 1 и 3", []string{gS}, 1)
		}
		p.do(n2, "группа S: камера 2 в, камера 1 из (через Node2)", func(c context.Context) (any, error) {
			if _, err := n2.conn.SetMembership(c, ap2, []string{gS}, nil); err != nil {
				return nil, err
			}
			return n2.conn.SetMembership(c, ap1, nil, []string{gS})
		})
		for _, d := range []time.Duration{0, 500 * time.Millisecond, 2 * time.Second} {
			time.Sleep(d)
			for _, n := range []*m1Node{n1, n2} {
				p.pages(n, fmt.Sprintf("группа S после смены, +%v", d), []string{gS}, 1)
			}
		}
		time.Sleep(gap)

		p.do(n1, "удалить группу S", func(c context.Context) (any, error) {
			return nil, n1.conn.ChangeGroups(c, nil, []ngp.Group{{UID: gS}})
		})
	}
	if want("groups") {
		// П13-17, П13-18: группа P с потомками P1, P2; камера 2 в P1 и в уцелевшей «Папке A».
		mark("groups")
		gP, gP1, gP2 := m1UUID(), m1UUID(), m1UUID()
		p.do(n1, "создать P, P1, P2", func(c context.Context) (any, error) {
			return nil, n1.conn.ChangeGroups(c, []ngp.Group{{UID: gP, Name: "М1 P", ParentID: root},
				{UID: gP1, Name: "М1 P1", ParentID: gP}, {UID: gP2, Name: "М1 P2", ParentID: gP}}, nil)
		})
		time.Sleep(gap)
		p.do(n1, "камера 2 в P1", func(c context.Context) (any, error) { return n1.conn.SetMembership(c, ap2, []string{gP1}, nil) })
		p.waitGroups(p.step, ap2, gP1, true, 10*time.Second)
		p.groupIDs(n1, p.step, ap2)
		time.Sleep(gap)
		_, err = p.do(n1, "удалить P (без потомков в запросе)", func(c context.Context) (any, error) {
			return nil, n1.conn.ChangeGroups(c, nil, []ngp.Group{{UID: gP}})
		})
		if err == nil {
			p.waitGroups(p.step, ap2, gP1, false, 15*time.Second)
		}
		c0, cl0 := n1.ctx()
		gl, _ := n1.conn.ListGroups(c0)
		cl0()
		left := []string{}
		for _, g := range gl {
			if g.UID == gP || g.UID == gP1 || g.UID == gP2 {
				left = append(left, g.Name)
			}
		}
		j.write(map[string]any{"kind": "groups_left", "stream": "R", "step": p.step, "left": left})
		j.note("R", "после удаления P остались группы: %v", left)
		if len(left) > 0 {
			var rm []ngp.Group
			for _, g := range []string{gP1, gP2, gP} {
				rm = append(rm, ngp.Group{UID: g})
			}
			p.do(n1, "удалить P1, P2, P", func(c context.Context) (any, error) { return nil, n1.conn.ChangeGroups(c, nil, rm) })
			p.waitGroups(p.step, ap2, gP1, false, 15*time.Second)
		}
		p.groupIDs(n1, p.step, ap2)
		p.groupIDs(n2, p.step, ap2)
		time.Sleep(gap)
		p.do(n2, "пересоздать P и P1 с прежними GUID (через Node2)", func(c context.Context) (any, error) {
			return nil, n2.conn.ChangeGroups(c, []ngp.Group{{UID: gP, Name: "М1 P", ParentID: root}, {UID: gP1, Name: "М1 P1", ParentID: gP}}, nil)
		})
		time.Sleep(2 * time.Second)
		p.groupIDs(n1, p.step, ap2)
		p.groupIDs(n2, p.step, ap2)
		p.pages(n1, "группа P1 после пересоздания", []string{gP1}, 10)
		time.Sleep(gap)
		p.do(n1, "удалить P1, P, S", func(c context.Context) (any, error) {
			return nil, n1.conn.ChangeGroups(c, nil, []ngp.Group{{UID: gP1}, {UID: gP}, {UID: gS}})
		})
		_ = folderA
		time.Sleep(gap)

		// П-БД-17: привязка камеры 3 (Node2) к хранилищу AntiqueWhite (Node1), детектор на Node2.
	}
	if want("binding") {
		mark("binding")
		c1, cl1 := n1.ctx()
		us, _, _, err := n1.conn.ListUnitsStream(c1, []string{stB}, 5)
		cl1()
		if err == nil && len(us) == 1 {
			for _, ch := range us[0].Children {
				j.write(map[string]any{"kind": "storage_child", "stream": "R", "uid": ch.UID, "type": ch.Type, "props": ch.Properties})
			}
		}
		bindAP := ap2 // первый прогон: камера 3 (Node2) к хранилищу Node1 — CONFIG_ERROR_NOT_FOUND
		if phases == "" {
			bindAP = ap3
		}
		var ctxUID string
		p.do(n1, "привязать камеру "+bindAP[24:25]+" к AntiqueWhite", func(c context.Context) (any, error) {
			r, err := n1.conn.ChangeConfig(c, []ngp.UnitAdd{{ParentUID: stB, ParentType: "MultimediaStorage", Type: "ArchiveContext",
				Props: map[string]any{"camera_ref": bindAP, "constant_recording": false}}}, nil, nil)
			if len(r.Added) > 0 {
				ctxUID = r.Added[0].UID
			}
			if len(r.Failed) > 0 && err == nil {
				err = fmt.Errorf("failed: %+v", r.Failed)
			}
			return r.Added, err
		})
		time.Sleep(gap)
		if ctxUID != "" {
			p.do(n2, "привязка: constant_recording=true (через Node2)", changeOn(n2, ctxUID, "ArchiveContext", map[string]any{"constant_recording": true}))
			time.Sleep(gap)
			p.do(n1, "удалить привязку", func(c context.Context) (any, error) {
				return n1.conn.Remove(c, []ngp.UnitRemove{{UID: ctxUID, Type: "ArchiveContext"}})
			})
			time.Sleep(gap)
		}
		var detUID string
		p.do(n2, "создать детектор на канале камеры 3", func(c context.Context) (any, error) {
			r, err := n2.conn.ChangeConfig(c, []ngp.UnitAdd{{ParentUID: ch3, ParentType: "VideoChannel", Type: "AVDetector",
				Props: map[string]any{"detector": "MotionDetection", "display_name": "Детектор М1"}}}, nil, nil)
			if len(r.Added) > 0 {
				detUID = r.Added[0].UID
			}
			return r.Added, err
		})
		time.Sleep(gap)
		if detUID != "" {
			p.do(n1, "переименовать детектор камеры 3 (через Node1)", changeOn(n1, detUID, "AVDetector", map[string]any{"display_name": "Детектор М1 x"}))
			time.Sleep(gap)
			p.do(n2, "удалить детектор камеры 3", func(c context.Context) (any, error) {
				return n2.conn.Remove(c, []ngp.UnitRemove{{UID: detUID, Type: "AVDetector"}})
			})
			time.Sleep(gap)
		}

		// П-БД-24, П-БД-26: охрана камеры 1 двумя пользователями с разных узлов.
	}
	if want("arm") {
		mark("arm")
		reads := func(label string) {
			for _, n := range []*m1Node{n1, n2} {
				p.armState(n, label, ap1, dev1)
			}
		}
		reads("до охраны")
		A, D, P := eventspb.CameraArmStateEvent_CS_Arm, eventspb.CameraArmStateEvent_CS_Disarm, eventspb.CameraArmStateEvent_CS_ArmPrivate
		seq := []struct {
			n  *m1Node
			st eventspb.CameraArmStateEvent_ECameraArmState
			to time.Duration
			w  time.Duration
		}{
			{n1, D, 0, 3 * time.Second}, {n1, A, 0, 3 * time.Second}, {n1, P, 0, 3 * time.Second},
			{n2, P, 0, 3 * time.Second}, {n2, P, 0, 3 * time.Second}, {n1, A, 0, 3 * time.Second},
			{n2, P, 0, 3 * time.Second}, {n1, D, 0, 3 * time.Second},
			{n1, P, 8 * time.Second, 13 * time.Second},
			{n2, A, 0, 3 * time.Second}, {n1, P, 8 * time.Second, 13 * time.Second},
			{n1, D, 0, 3 * time.Second},
		}
		for _, s := range seq {
			p.arm(s.n, ap1, s.st, s.to)
			time.Sleep(s.w)
			reads(fmt.Sprintf("после шага %d", p.step))
		}
		time.Sleep(gap)

		// П3-11: камера 3 вне сети, затем новые подписчики на обоих узлах читают кэш.
	}
	if want("offline") {
		mark("offline")
		p.do(n2, "адрес устройства 3 вне сети 10.255.255.1", changeOn(n2, dev3, "DeviceIpint", map[string]any{"address": "10.255.255.1"}))
		time.Sleep(45 * time.Second)
		open(n1, "N1late", n1.sys.Token, m1Filter(m1Types, false))
		open(n2, "N2late", n2.sys.Token, m1Filter(m1Types, false))
		time.Sleep(10 * time.Second)
		p.do(n2, "адрес устройства 3 = 127.0.0.1", changeOn(n2, dev3, "DeviceIpint", map[string]any{"address": "127.0.0.1"}))
		time.Sleep(30 * time.Second)
	}
	if want("rearm") {
		// Исходно все камеры стенда под охраной CS_Arm (кэш подписки); /test/reset охрану не трогает.
		mark("rearm")
		p.arm(n1, ap1, eventspb.CameraArmStateEvent_CS_Arm, 0)
		p.armState(n1, "после rearm", ap1, dev1)
	}
	mark("end")

	fmt.Println("== итог")
	sort.Strings(order)
	for _, name := range order {
		p.report(streams[name])
	}
	j.note("-", "конец, журнал %s, ошибок шагов %d", path, p.failed)
}

func (p *m1Probe) report(s *evStream) { (&evProbe{j: p.j}).report(s) }
