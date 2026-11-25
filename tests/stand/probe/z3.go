package main

// Волна З3 плана docs/plans/С-проверки-на-стенде.md: лицензия, поиск, охрана и реле.
// licRead — только чтение: GetNodeRestrictions по узлам и IsPossibleToLaunch для DeviceIpint и DeviceNVR.

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"

	acfapb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/acfa"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
	logicpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/logic"
	statepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/state"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// z3LicRead печатает выданные и общие лицензии узлов и предварительную проверку запуска.
func z3LicRead(ctx context.Context, cc *grpc.ClientConn, label string, nodes []string) map[string]string {
	out := map[string]string{}
	lc := licensepb.NewLicenseServiceClient(cc)
	req := &licensepb.GetNodeRestrictionsRequest{}
	for _, n := range nodes {
		req.Nodes = append(req.Nodes, &licensepb.Node{Name: n})
	}
	fmt.Printf("== %s: GetNodeRestrictions %v\n", label, nodes)
	st, err := lc.GetNodeRestrictions(ctx, req)
	if err != nil {
		fmt.Printf("ошибка открытия: %v\n", err)
	} else {
		for {
			r, err := st.Recv()
			if err == io.EOF {
				break
			}
			if err != nil {
				fmt.Printf("ошибка потока: %v\n", err)
				break
			}
			name := r.GetNodeRef().GetName()
			if f := r.GetRpcFailure(); f != nil {
				fmt.Printf("узел %s: rpc_failure %d %s\n", name, f.GetCode(), f.GetMessage())
				out[name] = "rpc_failure"
				continue
			}
			acq := map[string]int32{}
			for _, l := range r.GetRestrictions().GetAcquired().GetLeasesInfo() {
				acq[l.GetFeature()] += l.GetCount()
			}
			var rows []string
			for _, c := range r.GetRestrictions().GetTotal().GetConstraints() {
				if c.GetCount() == 0 && acq[c.GetFeature()] == 0 {
					continue
				}
				rows = append(rows, fmt.Sprintf("%s %d/%d", c.GetFeature(), acq[c.GetFeature()], c.GetCount()))
				delete(acq, c.GetFeature())
			}
			for f, n := range acq {
				rows = append(rows, fmt.Sprintf("%s %d/— (нет в total)", f, n))
			}
			sort.Strings(rows)
			s := strings.Join(rows, "; ")
			fmt.Printf("узел %s (%s): acquired/total, ненулевые: %s\n", name, r.GetNodeRef().GetFriendlyName(), s)
			out[name] = s
		}
	}
	for _, svc := range []string{"DeviceIpint", "DeviceNVR"} {
		for _, q := range []uint32{1, 100} {
			r, err := lc.IsPossibleToLaunch(ctx, &licensepb.IsPossibleToLaunchRequest{ServiceName: svc, Quantity: q})
			if err != nil {
				fmt.Printf("IsPossibleToLaunch(%s,%d): ошибка %v\n", svc, q, err)
				continue
			}
			fmt.Printf("IsPossibleToLaunch(%s,%d): is_possible=%v error=%v\n", svc, q, r.GetIsPossible(), r.GetError())
			out[fmt.Sprintf("%s,%d", svc, q)] = fmt.Sprint(r.GetIsPossible())
		}
	}
	return out
}

// probeLicRead — флаг -lic-read: только чтение лицензии через Node1.
func probeLicRead(nodes, creds map[string]string) {
	f, err := os.Create(os.DevNull)
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	n1 := m1Connect(&evJournal{f: f, start: time.Now()}, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), n1.adm.Token), 60*time.Second)
	defer cancel()
	fmt.Printf("== -lic-read %s\n", time.Now().Format(time.RFC3339))
	z3LicRead(c, n1.cc, "лицензия", []string{"Node1", "Node2"})
}

// ---- Фаза lic пробы -z1 (`-z1-phases lic`, ЗАПИСЬ). Строки П13-1, П13-2, П13-9, П13-10, П13-12.
// Только пробные объекты: устройства Virtual и Virtual IP server под Node1, их реле и детектор.
// Охрана и реле проверяются ответом и правами: без лицензии процесс устройства не запущен.

// z3Types — подписка фазы: ServiceStatus, реле, охрана, состояние устройства, активация.
var z3Types = []eventspb.EEventType{
	eventspb.EEventType_ET_ServiceStatus,
	eventspb.EEventType_ET_StateControlStateChangeEvent,
	eventspb.EEventType_ET_CameraArmStateEvent,
	eventspb.EEventType_ET_IpDeviceStateChangedEvent,
	eventspb.EEventType_ET_ObjectActivatedEvent,
	eventspb.EEventType_ET_HostStatusChangedEvent,
	eventspb.EEventType_ET_ConfigChangedEvent,
}

// u1 входит узкой учёткой на Node1 заново: срок её токена не продлевается.
func (z *z1Probe) u1() *m1Node {
	u, pw := z.creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], z.creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]
	if u == "" || pw == "" {
		z.say("узкая учётка u1 не задана в deploy/stand.env")
		return nil
	}
	c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := z.n1.conn.Authenticate(c, u, pw)
	if err != nil {
		z.say("вход u1: %v", err)
		return nil
	}
	return &m1Node{name: "Node1.u1", conn: z.n1.conn, cc: z.n1.cc, adm: s, sys: z.n1.sys}
}

func (z *z1Probe) licFacts(label string) map[string]string {
	c, cancel := z.n1.ctx()
	defer cancel()
	r := z3LicRead(c, z.n1.cc, label, []string{"Node1", "Node2"})
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := r[k]
		if strings.HasPrefix(k, "Node") {
			// только строки, где что-то выдано, и feature камер
			var keep []string
			for _, part := range strings.Split(v, "; ") {
				if strings.HasPrefix(part, "Device") || !strings.HasPrefix(strings.SplitN(part, " ", 2)[1], "0/") {
					keep = append(keep, part)
				}
			}
			v = strings.Join(keep, "; ")
		}
		z.say("П13-1 %s: %s = %s", label, k, v)
	}
	return r
}

// z3Disc — сводка одного сообщения GetNodeDiscoveryProgress.
func z3Disc(r *discoverypb.GetDiscoveryProgressResponse) (string, []string) {
	var macs []string
	for _, d := range r.GetDeviceDescription() {
		macs = append(macs, d.GetMacAddress()+"@"+d.GetIpAddress())
	}
	return fmt.Sprintf("state=%s has_new_data=%v promille=%d finished_time=%d устройств=%d",
		strings.TrimPrefix(r.GetState().String(), "PROGRESS_STATE_"), r.GetHasNewData(), r.GetPromille(), r.GetFinishedTime(), len(macs)), macs
}

// discRead читает поток прогресса поиска узла node через n до терминального состояния, limit или stopAfter сообщений.
// onMsg вызывается после каждого сообщения с его номером (с 1).
func (z *z1Probe) discRead(n *m1Node, label, node string, limit time.Duration, stopAfter int, onMsg func(int)) (string, []string) {
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), n.tok()), limit)
	defer cancel()
	t0 := time.Now()
	st, err := discoverypb.NewDiscoveryServiceClient(n.cc).GetNodeDiscoveryProgress(c, &discoverypb.DiscoveryRequest{Node: node})
	if err != nil {
		z.say("%s: открыть поток прогресса: %v", label, err)
		return "", nil
	}
	var last string
	var macs []string
	seen := map[string]int{}
	for i := 1; ; i++ {
		r, err := st.Recv()
		if err != nil {
			z.say("%s: конец потока через %.1fs после %d сообщений: %v", label, time.Since(t0).Seconds(), i-1, err)
			break
		}
		s, m := z3Disc(r)
		for _, x := range m {
			seen[x]++
		}
		dup := len(m) - len(uniq(m))
		z.j.write(map[string]any{"kind": "disc", "stream": "R", "node": n.name, "label": label, "n": i, "t": time.Since(t0).Seconds(), "summary": s, "macs": m})
		z.say("%s #%d t=%.1fs: %s, повторов внутри сообщения %d, первые: %v", label, i, time.Since(t0).Seconds(), s, dup, first(m, 4))
		last, macs = r.GetState().String(), m
		if onMsg != nil {
			onMsg(i)
		}
		if stopAfter > 0 && i >= stopAfter {
			z.say("%s: поток отменён клиентом после %d сообщений", label, i)
			break
		}
	}
	return last, macs
}

func uniq(xs []string) []string {
	m := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !m[x] {
			m[x] = true
			out = append(out, x)
		}
	}
	return out
}

func first(xs []string, n int) []string {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}

func (z *z1Probe) discover(n *m1Node, label, node string) error {
	_, err := z.do(n, label, func(c context.Context) (any, error) {
		_, err := discoverypb.NewDiscoveryServiceClient(n.cc).DiscoverNode(c, &discoverypb.DiscoveryRequest{Node: node})
		return nil, err
	})
	return err
}

func (z *z1Probe) probeAddr(n *m1Node, label, info, brand, node string) {
	z.do(n, label, func(c context.Context) (any, error) {
		t0 := time.Now()
		r, err := discoverypb.NewDiscoveryServiceClient(n.cc).Probe(c, &discoverypb.ProbeRequest{ConnectionInfo: info, Brand: brand, Node: node})
		if err != nil {
			z.say("%s: ошибка за %.1fs: %v", label, time.Since(t0).Seconds(), err)
			return nil, err
		}
		var rows []string
		for _, d := range r.GetDeviceDescription() {
			rows = append(rows, fmt.Sprintf("driver=%s vendor=%q model=%q mac=%q ip=%s:%d fw=%q support=%s cat=%v",
				d.GetDriver(), d.GetVendor(), d.GetModel(), d.GetMacAddress(), d.GetIpAddress(), d.GetIpPort(),
				d.GetFirmwareVersion(), d.GetSupportMode(), d.GetCategories()))
		}
		z.say("%s: за %.1fs устройств %d: %v", label, time.Since(t0).Seconds(), len(rows), rows)
		return len(rows), nil
	})
}

func (z *z1Probe) setState(n *m1Node, label, ap string, d statepb.EStateDirective) {
	z.do(n, label, func(c context.Context) (any, error) {
		r, err := statepb.NewStateControlServiceClient(n.cc).SetState(c, &statepb.SetStateRequest{
			AccessPoint: ap, ControllerId: "configurator-probe-z3", Priority: statepb.EPriority_PRIORITY_USER, Directive: d})
		if err != nil {
			z.say("%s: ошибка %v", label, err)
			return nil, err
		}
		z.say("%s: result=%v", label, r.GetResult())
		return r.GetResult(), nil
	})
}

func (z *z1Probe) relayRead(n *m1Node, label, ap string) {
	c, cancel := n.ctx()
	defer cancel()
	sc := statepb.NewStateControlServiceClient(n.cc)
	cur, err1 := sc.GetCurrentState(c, &statepb.GetCurrentStateRequest{AccessPoint: ap})
	def, err2 := sc.GetDefaultState(c, &statepb.GetDefaultStateRequest{AccessPoint: ap})
	z.say("%s через %s: GetCurrentState=%v err=%v; GetDefaultState=%v err=%v", label, n.name, cur.GetResult(), err1, def.GetResult(), err2)
}

func (z *z1Probe) armAs(n *m1Node, label, ap string, st eventspb.CameraArmStateEvent_ECameraArmState) {
	z.do(n, label, func(c context.Context) (any, error) {
		_, err := logicpb.NewLogicServiceClient(n.cc).ChangeArmState(c, &logicpb.ChangeArmStateRequest{CameraAp: ap, State: st})
		z.say("%s: ответ err=%v", label, err)
		return nil, err
	})
}

func (z *z1Probe) acfa(n *m1Node, label string, uids []string) {
	c, cancel := n.ctx()
	defer cancel()
	req := &acfapb.ListUnitsActionsRequest{}
	for _, u := range uids {
		req.Items = append(req.Items, &acfapb.ListUnitsActionsRequest_Unit{Uid: u})
	}
	st, err := acfapb.NewAcfaServiceClient(n.cc).ListUnitsActions(c, req)
	if err != nil {
		z.say("%s: ListUnitsActions открыть: %v", label, err)
		return
	}
	for {
		r, err := st.Recv()
		if err != nil {
			if err != io.EOF {
				z.say("%s: ListUnitsActions: %v", label, err)
			}
			break
		}
		for _, it := range r.GetItems() {
			var ids []string
			for _, a := range it.GetActions() {
				ids = append(ids, a.GetId())
			}
			z.say("%s: ListUnitsActions %s действия %v", label, it.GetUid(), ids)
		}
	}
}

func (z *z1Probe) perform(n *m1Node, label, uid, id string) {
	z.do(n, label, func(c context.Context) (any, error) {
		r, err := acfapb.NewAcfaServiceClient(n.cc).PerformAction(c, &acfapb.PerformActionRequest{Uid: uid, Id: id})
		z.say("%s: error_message=%q свойств=%d err=%v", label, r.GetErrorMessage(), len(r.GetProperties()), err)
		return nil, err
	})
}

func (z *z1Probe) phaseLic(ctx context.Context, tag string, gap time.Duration) {
	// Отдельные подписки фазы: типы 81, 2, 21 и состояние устройства.
	streams := map[string]*evStream{}
	open := func(n *m1Node, name string) {
		ev := &evProbe{j: z.j, ev: eventspb.NewDomainNotifierClient(n.cc), filter: m1Filter(z3Types, false)}
		s, err := ev.open(ctx, name, fmt.Sprintf("cfg-probe-z3-%s-%s-%d", name, tag, time.Now().UnixNano()), n.sys.Token, 10*time.Second)
		if err != nil {
			z.j.note(name, "открыть не удалось: %v", err)
			return
		}
		streams[name] = s
	}
	open(z.n1, "L1")
	open(z.n2, "L2")
	time.Sleep(6 * time.Second)
	defer func() {
		for _, name := range []string{"L1", "L2", "L1late"} {
			if s := streams[name]; s != nil {
				z.report(s)
			}
		}
	}()

	// П13-1, П13-2: лицензия до и после включения одно- и многоканального устройства.
	z.licFacts("до включения")
	v := z.add(z.n1, "П13-2 Virtual выключен", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З3 V "+tag, nil))
	if v != "" {
		t0 := time.Now()
		z.change(z.n1, "П13-2 включить Virtual", v, "DeviceIpint", map[string]any{"enabled": true})
		z.say("П13-2: ответ ChangeConfig включения %s получен в %s (t=%.1fs от начала фазы)", v, time.Now().Format("15:04:05.000"), time.Since(t0).Seconds())
		time.Sleep(20 * time.Second)
		z.devSummary(z.n1, "П13-2 после включения", v)
		open(z.n1, "L1late")
		time.Sleep(8 * time.Second)
		z.licFacts("после включения одноканального")
	}
	m := z.add(z.n1, "П13-1 Virtual IP server включён", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З3 M "+tag, map[string]any{"model": "Virtual IP server", "enabled": true}))
	if m != "" {
		time.Sleep(20 * time.Second)
		z.licFacts("после включения многоканального")
	}

	// П13-9, П13-12: поиск на двух узлах.
	var found []string
	for _, n := range []*m1Node{z.n1, z.n2} {
		node := n.name
		z.discRead(n, "П13-9 прогресс "+node+" до запуска", node, 20*time.Second, 1, nil)
		if z.discover(n, "П13-9 DiscoverNode "+node, node) != nil {
			continue
		}
		var once bool
		_, macs := z.discRead(n, "П13-9 прогресс "+node, node, 240*time.Second, 0, func(i int) {
			if i == 2 && !once {
				once = true
				z.discover(n, "П13-12 DiscoverNode "+node+" во время работы", node)
			}
		})
		if node == "Node1" {
			found = macs
		}
	}
	// Отмена потока и повторный запуск после завершения.
	if z.discover(z.n1, "П13-12 DiscoverNode Node1 после завершения", "Node1") == nil {
		z.discRead(z.n1, "П13-9 отмена потока Node1", "Node1", 60*time.Second, 2, nil)
		time.Sleep(3 * time.Second)
		z.discRead(z.n1, "П13-9 поток после отмены Node1", "Node1", 240*time.Second, 0, nil)
	}

	// П13-9 и П13-12: Probe.
	z.probeAddr(z.n1, "П13-9 Probe адрес без brand", "127.0.0.1:80:root:", "", "Node1")
	z.probeAddr(z.n1, "П13-9 Probe с brand Virtual", "127.0.0.1:80:root:", "Virtual", "Node1")
	z.probeAddr(z.n1, "П13-12 Probe с неверным brand", "127.0.0.1:80:root:", "НетТакогоBrand", "Node1")
	z.probeAddr(z.n1, "П13-12 Probe адрес без устройства", "192.0.2.1:80:root:", "", "Node1")
	z.probeAddr(z.n1, "П13-12 Probe пустая строка", "", "", "Node1")
	z.probeAddr(z.n2, "П13-9 Probe через Node2 для Node1", "127.0.0.1:80:root:", "", "Node1")
	if u := z.u1(); u != nil {
		z.discover(u, "П13-9 DiscoverNode Node1 узкой u1", "Node1")
		z.probeAddr(u, "П13-9 Probe узкой u1", "127.0.0.1:80:root:", "", "Node1")
	}

	// П13-12: создание по найденному MAC.
	mac := "02:00:5e:00:53:01"
	if len(found) > 0 {
		mac = strings.SplitN(found[0], "@", 2)[0]
	}
	mv := z.add(z.n1, "П13-12 Virtual с mac_address "+mac, "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З3 MAC "+tag, map[string]any{"mac_address": mac}))
	if mv != "" {
		us, _ := z.tree(z.n1, "П13-12 устройство с MAC", []string{mv}, 0)
		if d := z1Find(us, mv); d != nil {
			got, ok := z1PropStr(d, "mac_address")
			z.say("П13-12: записан mac_address=%q, прочитан %q (есть=%v)", mac, got, ok)
		}
		if z.discover(z.n1, "П13-12 DiscoverNode Node1 после создания по MAC", "Node1") == nil {
			_, macs := z.discRead(z.n1, "П13-12 прогресс после создания", "Node1", 240*time.Second, 0, nil)
			in := false
			for _, x := range macs {
				in = in || strings.HasPrefix(x, mac+"@")
			}
			z.say("П13-12: MAC %s в итоге поиска после создания устройства: %v", mac, in)
		}
	}

	// П13-10: охрана, реле, ACFA и streaming_id — на включённом пробном устройстве v.
	if v == "" {
		return
	}
	ap := z1AP(v, 0)
	io0, relay := v+"/IO.0", v+"/IO.0/Relay.0"
	z.change(z.n1, "П13-10 включить IO.0", io0, "IO", map[string]any{"enabled": true})
	z.change(z.n1, "П13-10 включить Relay.0", relay, "Relay", map[string]any{"enabled": true})
	time.Sleep(gap)
	rap := v + "/StateControl.relay0:0"
	u := z.u1()
	z.armState(z.n1, "П13-10 охрана до", ap, v)
	if u != nil {
		z.armAs(u, "П13-10 охрана CS_Arm узкой u1", ap, eventspb.CameraArmStateEvent_CS_Arm)
	}
	z.armAs(z.n1, "П13-10 охрана CS_Arm администратором", ap, eventspb.CameraArmStateEvent_CS_Arm)
	time.Sleep(gap)
	z.armState(z.n1, "П13-10 охрана после CS_Arm", ap, v)
	z.armAs(z.n1, "П13-10 охрана CS_Disarm администратором", ap, eventspb.CameraArmStateEvent_CS_Disarm)
	time.Sleep(gap)
	z.relayRead(z.n1, "П13-10 реле до", rap)
	if u != nil {
		z.relayRead(u, "П13-10 реле до", rap)
		z.setState(u, "П13-10 SetState ON узкой u1", rap, statepb.EStateDirective_STATE_DIRECTIVE_ON)
	}
	z.setState(z.n1, "П13-10 SetState ON администратором", rap, statepb.EStateDirective_STATE_DIRECTIVE_ON)
	time.Sleep(gap)
	z.relayRead(z.n1, "П13-10 реле после ON", rap)
	z.setState(z.n1, "П13-10 SetState OFF администратором", rap, statepb.EStateDirective_STATE_DIRECTIVE_OFF)
	z.setState(z.n1, "П13-10 SetState NEUTRAL администратором", rap, statepb.EStateDirective_STATE_DIRECTIVE_NEUTRAL)
	z.setState(z.n1, "П13-10 SetState ON несуществующего реле", v+"/StateControl.relay0:99", statepb.EStateDirective_STATE_DIRECTIVE_ON)
	time.Sleep(gap)
	z.relayRead(z.n1, "П13-10 реле после OFF и NEUTRAL", rap)

	z.acfa(z.n1, "П13-10 ACFA", []string{v, relay, "hosts/Node1"})
	z.perform(z.n1, "П13-10 PerformAction на камере администратором", v, "nonexistent-action")
	if u != nil {
		z.perform(u, "П13-10 PerformAction на камере узкой u1", v, "nonexistent-action")
	}

	// streaming_id потока другой камеры.
	ch := v + "/VideoChannel.0"
	tr := z.add(z.n1, "П13-10 трекер на пробной камере", ch, "VideoChannel", "AVDetector", map[string]any{"detector": "SceneDescription", "display_name": "З3 трекер " + tag})
	if tr != "" {
		other := "hosts/Node1/DeviceIpint.2/SourceEndpoint.video:0:0"
		r := z.change(z.n1, "П13-10 streaming_id трекера на поток камеры 2", tr, "AVDetector", map[string]any{"streaming_id": other})
		z.say("П13-10: смена streaming_id на %s — failed=%d ответ=%s", other, len(r.GetFailed()), z1JSON(&configpb.ChangeConfigResponse{Failed: r.GetFailed(), FailedReason: r.GetFailedReason()}))
		us, _ := z.tree(z.n1, "П13-10 трекер после смены", []string{tr}, 0)
		if d := z1Find(us, tr); d != nil {
			s, _ := z1PropStr(d, "streaming_id")
			z.say("П13-10: streaming_id трекера после попытки = %s", s)
		}
	}
}
