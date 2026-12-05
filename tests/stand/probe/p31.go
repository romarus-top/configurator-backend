package main

// Проба этапа 3.1 (S2 плана docs/plans/3.1-домены-и-поиск.md): П-С-82…П-С-87 и часть П-С-80 об имени домена.
// ЗАПИСЬ: запуск поиска устройств на узле (гаснет сам: сторож NGP 3 с или предел 30 с);
// srv меняет уровень журнала узла и возвращает прежний; name меняет имя домена и возвращает прежнее;
// licdev включает камеру -p31-cam и выключает её обратно; lost останавливает задачу узла -p31-lost
// супервизором и запускает её снова. Не создаёт и не удаляет объекты, не меняет права и лицензию.
// Пароли, токены, серийные номера и сертификаты не печатаются.
//
//	go run ./tests/stand/probe -p31 -p31-phases nodes,disc,lic,self,srv,name

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/protobuf/encoding/protojson"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	discoverypb "configurator-backend/gen/ngp/axxonsoft/bl/discovery"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	licensepb "configurator-backend/gen/ngp/axxonsoft/bl/license"
	"configurator-backend/internal/ngp"
)

var p31Phases = []string{"nodes", "disc", "lic", "self", "srv", "name"}

type p31Probe struct {
	nodes, creds map[string]string
	n1           *r2Node
	target       string // узел поиска
	t0           time.Time
}

func (p *p31Probe) say(format string, a ...any) {
	fmt.Printf("[%7.2fs] %s\n", time.Since(p.t0).Seconds(), fmt.Sprintf(format, a...))
}

func (p *p31Probe) adm() context.Context { return ngp.WithToken(context.Background(), p.n1.admin) }

func probeP31(nodes, creds map[string]string, phases, target, cam, lost, via string) {
	want := p21PhaseSet(phases)
	if strings.TrimSpace(phases) == "" {
		want = map[string]bool{}
		for _, ph := range p31Phases {
			want[ph] = true
		}
	}
	p := &p31Probe{nodes: nodes, creds: creds, n1: r2Dial(nodes, creds, via), target: target, t0: time.Now()}
	defer p.n1.close()
	fmt.Printf("== -p31 %s; фазы %v; узел поиска %s\n", time.Now().Format(time.RFC3339), keys(want), target)
	for _, ph := range []string{"nodes", "start", "disc", "state", "snap", "lic", "licdev", "self", "srv", "srvset", "lvldebug", "name", "lost", "lvlinfo"} {
		if !want[ph] {
			continue
		}
		fmt.Printf("\n=== %s\n", ph)
		switch ph {
		case "nodes":
			p.enumerate("EnumerateNodes")
		case "disc":
			p.discovery()
		case "snap":
			p.discSnapshot("снимок", p.n1.admin)
		case "state":
			p.discState("состояние")
		case "start":
			p.discStart("только запуск")
		case "lic":
			p.licenses()
		case "licdev":
			p.licDevice(cam)
		case "self":
			p.selfInfo()
		case "srv":
			p.server(true)
		case "srvset":
			p.server(false)
		case "name":
			p.domainName()
		case "lost":
			p.nodeLost(lost)
		case "lvldebug", "lvlinfo":
			lv := configpb.LogLevel_LOG_LEVEL_DEBUG
			if ph == "lvlinfo" {
				lv = configpb.LogLevel_LOG_LEVEL_INFO
			}
			c, cancel := context.WithTimeout(p.adm(), 10*time.Second)
			r, err := configpb.NewServerSettingsClient(p.n1.cc).SetLogLevel(c, &configpb.SetLogLevelRequest{Nodes: []string{target}, LogLevel: lv})
			cancel()
			p.say("SetLogLevel %s=%v: %s %s", target, lv, r1ErrOK(err), z1JSON(r))
		}
	}
}

// --- узлы ---

func (p *p31Probe) enumerate(label string) *domainpb.EnumerateNodesResponse {
	c, cancel := context.WithTimeout(p.adm(), 20*time.Second)
	defer cancel()
	t := time.Now()
	r, err := domainpb.NewDomainManagerClient(p.n1.cc).EnumerateNodes(c, &domainpb.EnumerateNodesRequest{})
	if err != nil {
		p.say("%s: ошибка %s (%v)", label, r1Err(err), time.Since(t).Round(time.Millisecond))
		return nil
	}
	p.say("%s (%v): %s", label, time.Since(t).Round(time.Millisecond), protojson.Format(r))
	return r
}

// --- П-С-82, П-С-83: поиск ---

type discPacket struct {
	at       time.Duration
	state    discoverypb.EProgressState
	promille int32
	newData  bool
	finished int64
	count    int
}

// discRead читает GetNodeDiscoveryProgress до конца потока, отмены ctx или limit; печатает каждый пакет.
func (p *p31Probe) discRead(ctx context.Context, who, tok string, limit time.Duration, first bool) ([]discPacket, []*discoverypb.DeviceDescription, error) {
	c, cancel := context.WithTimeout(ngp.WithToken(ctx, tok), limit)
	defer cancel()
	start := time.Now()
	st, err := discoverypb.NewDiscoveryServiceClient(p.n1.cc).GetNodeDiscoveryProgress(c, &discoverypb.DiscoveryRequest{Node: p.target})
	if err != nil {
		p.say("%s: открыть поток — %s", who, r1Err(err))
		return nil, nil, err
	}
	var out []discPacket
	var last []*discoverypb.DeviceDescription
	for {
		r, err := st.Recv()
		if err != nil {
			if errors.Is(err, io.EOF) {
				p.say("%s: поток закончен NGP после %d пакетов (%v)", who, len(out), time.Since(start).Round(time.Millisecond))
				return out, last, nil
			}
			p.say("%s: конец потока — %s после %d пакетов (%v)", who, r1Err(err), len(out), time.Since(start).Round(time.Millisecond))
			return out, last, err
		}
		pk := discPacket{at: time.Since(start), state: r.GetState(), promille: r.GetPromille(), newData: r.GetHasNewData(),
			finished: r.GetFinishedTime(), count: len(r.GetDeviceDescription())}
		out = append(out, pk)
		last = r.GetDeviceDescription()
		p.say("%s: пакет %d +%v state=%v promille=%d has_new_data=%v finished_time=%d находок=%d",
			who, len(out), pk.at.Round(time.Millisecond), pk.state, pk.promille, pk.newData, pk.finished, pk.count)
		if first {
			return out, last, nil
		}
	}
}

func (p *p31Probe) discStart(label string) error {
	c, cancel := context.WithTimeout(p.adm(), 30*time.Second)
	defer cancel()
	t := time.Now()
	_, err := discoverypb.NewDiscoveryServiceClient(p.n1.cc).DiscoverNode(c, &discoverypb.DiscoveryRequest{Node: p.target})
	p.say("DiscoverNode %s (%s): %s за %v", p.target, label, r1Err(err), time.Since(t).Round(time.Millisecond))
	return err
}

func r1ErrOK(err error) string {
	if err == nil {
		return "OK"
	}
	return r1Err(err)
}

// discState — одно чтение: первый пакет нового потока (сам опрос продлевает сторож).
func (p *p31Probe) discState(label string) discPacket {
	pk, _, _ := p.discRead(context.Background(), label, p.n1.admin, 10*time.Second, true)
	if len(pk) == 0 {
		return discPacket{state: -1}
	}
	return pk[0]
}

// discSettle ждёт конца поиска без чтения: проверка раз в 5 с (дольше сторожа).
func (p *p31Probe) discSettle(label string) {
	for i := 0; i < 12; i++ {
		time.Sleep(5 * time.Second)
		s := p.discState(label + ": ждём конца")
		if s.state == discoverypb.EProgressState_PROGRESS_STATE_COMPLETED || s.state == discoverypb.EProgressState_PROGRESS_STATE_INTERRUPTED {
			return
		}
	}
	p.say("%s: поиск не закончился за 60 с", label)
}

func (p *p31Probe) discSnapshot(label, tok string) {
	pk, devs, _ := p.discRead(context.Background(), label, tok, 15*time.Second, false)
	if len(pk) > 0 {
		p.discDevices(label, devs)
	}
}

func (p *p31Probe) discDevices(label string, devs []*discoverypb.DeviceDescription) {
	for i, d := range devs {
		if i >= 8 {
			p.say("%s: … ещё %d находок", label, len(devs)-i)
			break
		}
		p.say("%s: находка %d: %s", label, i+1, z1JSON(d))
	}
}

func (p *p31Probe) discovery() {
	p.say("до запуска:")
	p.discSnapshot("до запуска", p.n1.admin)

	// 1. Полный поиск с одним читателем: время до конца, предел 30 с, терминальное состояние.
	fmt.Println("\n--- 1. полный поиск (предел 30 с)")
	if p.discStart("полный") != nil {
		return
	}
	pk, devs, _ := p.discRead(context.Background(), "A", p.n1.admin, 50*time.Second, false)
	if len(pk) > 0 {
		lp := pk[len(pk)-1]
		p.say("ИТОГ 1: последний пакет +%v state=%v находок=%d finished_time=%d", lp.at.Round(time.Millisecond), lp.state, lp.count, lp.finished)
		p.discDevices("A", devs)
	}

	// 2. Итог после конца: второй клиент (новый поток администратора) и u1.
	fmt.Println("\n--- 2. итог после конца: второй клиент и u1 (П-С-82)")
	p.discSnapshot("B (администратор, новый поток)", p.n1.admin)
	if p.n1.u1 != "" {
		p.discSnapshot("u1", p.n1.u1)
	} else {
		p.say("u1 не вошёл")
	}

	// 3. Повтор DiscoverNode во время поиска.
	fmt.Println("\n--- 3. повтор DiscoverNode во время поиска (П-С-83)")
	if p.discStart("третий запуск") == nil {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { p.discRead(ctx, "R", p.n1.admin, 60*time.Second, false); close(done) }()
		time.Sleep(4 * time.Second)
		p.discStart("повтор при RUNNING")
		time.Sleep(4 * time.Second)
		cancel()
		<-done
		p.say("читатель R отменён")
		p.discSettle("3")
	}

	// 4. Сторож: единственный поток отменён; через d — одно контрольное чтение.
	fmt.Println("\n--- 4. сторож: момент INTERRUPTED после отмены единственного потока (П-С-83)")
	for _, d := range []time.Duration{1500 * time.Millisecond, 2500 * time.Millisecond, 3 * time.Second, 3500 * time.Millisecond, 4 * time.Second, 5 * time.Second} {
		fmt.Printf("\n- задержка %v\n", d)
		if p.discStart(fmt.Sprintf("сторож %v", d)) != nil {
			p.discSettle("сторож")
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan []discPacket, 1)
		go func() { pk, _, _ := p.discRead(ctx, "W", p.n1.admin, 60*time.Second, false); done <- pk }()
		time.Sleep(4 * time.Second)
		cancel()
		pkW := <-done
		lastAt := time.Duration(0)
		if len(pkW) > 0 {
			lastAt = pkW[len(pkW)-1].at
		}
		tCancel := time.Now()
		time.Sleep(d)
		s := p.discState(fmt.Sprintf("контроль через %v", d))
		p.say("ИТОГ 4 d=%v: state=%v находок=%d (с отмены %v; последний пакет W +%v)", d, s.state, s.count,
			time.Since(tCancel).Round(time.Millisecond), lastAt.Round(time.Millisecond))
		if s.state == discoverypb.EProgressState_PROGRESS_STATE_RUNNING {
			p.discSettle("сторож")
		}
	}

	// 5. Повтор во время внутренней остановки: DiscoverNode каждые 100 мс от 2,5 до 5 с после отмены.
	fmt.Println("\n--- 5. повтор во время остановки (UNAVAILABLE?)")
	if p.discStart("остановка") == nil {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { p.discRead(ctx, "S", p.n1.admin, 60*time.Second, false); close(done) }()
		time.Sleep(4 * time.Second)
		cancel()
		<-done
		tCancel := time.Now()
		time.Sleep(2500 * time.Millisecond)
		prev := ""
		for time.Since(tCancel) < 5*time.Second {
			c, cc := context.WithTimeout(p.adm(), 5*time.Second)
			_, err := discoverypb.NewDiscoveryServiceClient(p.n1.cc).DiscoverNode(c, &discoverypb.DiscoveryRequest{Node: p.target})
			cc()
			if r := r1ErrOK(err); r != prev {
				p.say("повтор через %v после отмены: %s", time.Since(tCancel).Round(time.Millisecond), r)
				prev = r
			}
			time.Sleep(100 * time.Millisecond)
		}
		p.discSettle("5")
	}

	// 6. Два читателя: A уходит через 4 с, B читает дальше.
	fmt.Println("\n--- 6. два читателя: поиск идёт после ухода одного (П-С-83)")
	if p.discStart("два читателя") == nil {
		ctxA, cancelA := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); p.discRead(ctxA, "A2", p.n1.admin, 60*time.Second, false) }()
		var pkB []discPacket
		go func() { defer wg.Done(); pkB, _, _ = p.discRead(context.Background(), "B2", p.n1.admin, 60*time.Second, false) }()
		time.Sleep(4 * time.Second)
		cancelA()
		p.say("A2 отменён, B2 читает дальше")
		wg.Wait()
		if len(pkB) > 0 {
			lp := pkB[len(pkB)-1]
			p.say("ИТОГ 6: B2 последний пакет +%v state=%v находок=%d", lp.at.Round(time.Millisecond), lp.state, lp.count)
		}
	}

	// 7. Новый запуск после конца очищает итог.
	fmt.Println("\n--- 7. новый запуск после конца: первый пакет")
	if p.discStart("очистка") == nil {
		s := p.discState("первый пакет нового поиска")
		p.say("ИТОГ 7: state=%v находок=%d", s.state, s.count)
		p.discSettle("7")
	}
	p.discSnapshot("после всех шагов", p.n1.admin)
}

// --- П-С-84: лицензии ---

func (p *p31Probe) nodeNames() []string {
	r := p.enumerate("узлы для лицензий")
	var out []string
	for _, n := range r.GetNodes() {
		out = append(out, n.GetName())
	}
	sort.Strings(out)
	return out
}

func (p *p31Probe) licenses() {
	lc := licensepb.NewLicenseServiceClient(p.n1.cc)
	c, cancel := context.WithTimeout(p.adm(), 30*time.Second)
	defer cancel()
	if r, err := lc.LicenseKeyInfo(c, &licensepb.LicenseKeyInfoRequest{}); err != nil {
		p.say("LicenseKeyInfo: %s", r1Err(err))
	} else {
		set := r.GetSerialNumber() != ""
		r.SerialNumber = ""
		p.say("LicenseKeyInfo (серийный номер задан=%v): %s", set, protojson.Format(r))
	}
	if r, err := lc.GetDomainLicenseKeyInfo(c, &licensepb.GetDomainLicenseKeyInfoRequest{}); err != nil {
		p.say("GetDomainLicenseKeyInfo: %s", r1Err(err))
	} else {
		for _, nr := range r.GetResponses() {
			if k := nr.GetKeyInfo(); k != nil {
				set := k.GetSerialNumber() != ""
				k.SerialNumber = ""
				k.ConstraintAttributes = nil
				p.say("GetDomainLicenseKeyInfo узел %s (серийный номер задан=%v, constraintAttributes скрыты): %s", nr.GetNode(), set, z1JSON(k))
			} else {
				p.say("GetDomainLicenseKeyInfo узел %s: rpc_failure %s", nr.GetNode(), z1JSON(nr.GetRpcFailure()))
			}
		}
	}
	p.restrictions("сейчас")
}

func (p *p31Probe) restrictions(label string) {
	lc := licensepb.NewLicenseServiceClient(p.n1.cc)
	c, cancel := context.WithTimeout(p.adm(), 30*time.Second)
	defer cancel()
	if r, err := lc.GetGlobalRestrictions(c, &licensepb.GetGlobalRestrictionsRequest{}); err != nil {
		p.say("GetGlobalRestrictions (%s): %s", label, r1Err(err))
	} else {
		p.say("GetGlobalRestrictions (%s): %s", label, z1JSON(r))
	}
	names := p.nodeNames()
	req := &licensepb.GetNodeRestrictionsRequest{}
	for _, n := range names {
		req.Nodes = append(req.Nodes, &licensepb.Node{Name: n})
	}
	req.Nodes = append(req.Nodes, &licensepb.Node{Name: "NoSuchNode"})
	st, err := lc.GetNodeRestrictions(c, req)
	if err != nil {
		p.say("GetNodeRestrictions (%s): %s", label, r1Err(err))
		return
	}
	for {
		r, err := st.Recv()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				p.say("GetNodeRestrictions (%s): конец %s", label, r1Err(err))
			}
			return
		}
		p.say("GetNodeRestrictions (%s): %s", label, z1JSON(r))
	}
}

// licDevice: событие 48 и acquired при включении и выключении камеры cam.
func (p *p31Probe) licDevice(cam string) {
	if cam == "" {
		p.say("-p31-cam не задан")
		return
	}
	stop := p.events("E", nil)
	defer stop()
	p.restrictions("до")
	units, _, _, err := p.n1.conn.ListUnitsStream(p.adm(), []string{cam}, 0)
	if err != nil || len(units) == 0 {
		p.say("камера %s: %v", cam, err)
		return
	}
	was, _ := units[0].Properties["enabled"].(bool)
	p.say("камера %s %s: enabled=%v", cam, units[0].Type, was)
	set := func(v bool) {
		res, err := p.n1.conn.ChangeConfig(p.adm(), nil, []ngp.UnitChange{{UID: cam, Type: units[0].Type, Props: map[string]any{"enabled": v}}}, nil)
		p.say("enabled=%v: %v failed=%v", v, err, res.Failed)
	}
	set(!was)
	time.Sleep(8 * time.Second)
	p.restrictions(fmt.Sprintf("после enabled=%v", !was))
	set(was)
	time.Sleep(8 * time.Second)
	p.restrictions(fmt.Sprintf("после возврата enabled=%v", was))
}

// events — подписка PullEvents всех типов на Node1; печатает тип 48 и HostStatus целиком, остальное — счётчиком.
func (p *p31Probe) events(name string, filter func(*eventspb.Event) bool) func() {
	ctx, cancel := context.WithCancel(p.adm())
	ev := eventspb.NewDomainNotifierClient(p.n1.cc)
	id := fmt.Sprintf("p31-%d", time.Now().UnixNano())
	st, err := ev.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: evFilters("all")})
	if err != nil {
		p.say("%s: PullEvents %s", name, r1Err(err))
		cancel()
		return func() {}
	}
	counts := map[string]int{}
	var mu sync.Mutex
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			r, err := st.Recv()
			if err != nil {
				return
			}
			for _, it := range r.GetItems() {
				t := it.GetEventType().String()
				mu.Lock()
				counts[t]++
				mu.Unlock()
				show := it.GetEventType() == eventspb.EEventType(48) || it.GetEventType() == eventspb.EEventType_ET_HostStatusChangedEvent
				if filter != nil && filter(it) {
					show = true
				}
				if show {
					p.say("%s: событие %s %s", name, t, z1JSON(it))
				}
			}
		}
	}()
	p.say("%s: подписка %s открыта; тип 48 — %s", name, id, eventspb.EEventType(48))
	return func() {
		cancel()
		<-done
		mu.Lock()
		p.say("%s: счётчики событий %v", name, counts)
		mu.Unlock()
	}
}

// --- П-С-85: GetSelfInfo по адресу ---

func (p *p31Probe) selfInfo() {
	ca := p.nodes["CONFIGURATOR_NGP_CA_FILE"]
	pemData, err := os.ReadFile(ca)
	if err != nil {
		p.say("CA: %v", err)
		return
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pemData)
	type target struct{ label, addr, name string }
	var ts []target
	for _, n := range strings.Fields(p.nodes["STAND_NODES"]) {
		ts = append(ts, target{n + " (своё имя TLS)", p.nodes["STAND_NODE_"+strings.ToUpper(n)+"_ADDR"], n})
	}
	host, _, _ := net.SplitHostPort(p.nodes["STAND_NODE_NODE1_ADDR"])
	ts = append(ts,
		target{"Node2 с именем TLS Node1", p.nodes["STAND_NODE_NODE2_ADDR"], "Node1"},
		target{"Node2 без имени TLS (только цепочка)", p.nodes["STAND_NODE_NODE2_ADDR"], ""},
		target{"закрытый порт того же хоста", net.JoinHostPort(host, "1"), "Node1"},
		target{"недостижимый адрес 10.77.0.1:20109", "10.77.0.1:20109", "Node1"},
	)
	for _, t := range ts {
		for _, withTok := range []bool{true, false} {
			p.selfOne(t.label, t.addr, t.name, pool, withTok)
		}
	}
}

func (p *p31Probe) selfOne(label, addr, name string, pool *x509.CertPool, withTok bool) {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: name, RootCAs: pool}
	if name == "" {
		// Только цепочка до корня стенда, без сверки имени: бакенд не знает имени узла по адресу.
		cfg.InsecureSkipVerify = true
		cfg.VerifyPeerCertificate = func(raw [][]byte, _ [][]*x509.Certificate) error {
			certs := make([]*x509.Certificate, 0, len(raw))
			for _, b := range raw {
				c, err := x509.ParseCertificate(b)
				if err != nil {
					return err
				}
				certs = append(certs, c)
			}
			inter := x509.NewCertPool()
			for _, c := range certs[1:] {
				inter.AddCert(c)
			}
			_, err := certs[0].Verify(x509.VerifyOptions{Roots: pool, Intermediates: inter})
			if err == nil {
				p.say("  сертификат: CN=%q DNS=%v", certs[0].Subject.CommonName, certs[0].DNSNames)
			}
			return err
		}
	}
	cc, err := grpc.NewClient(addr, grpc.WithTransportCredentials(credentials.NewTLS(cfg)))
	if err != nil {
		p.say("%s: клиент %v", label, err)
		return
	}
	defer cc.Close()
	ctx := context.Background()
	if withTok {
		ctx = ngp.WithToken(ctx, p.n1.admin)
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	t := time.Now()
	r, err := domainpb.NewNgpNodeServiceClient(cc).GetSelfInfo(c, &domainpb.GetSelfInfoRequest{}, grpc.WaitForReady(false))
	took := time.Since(t).Round(time.Millisecond)
	tok := "с токеном домена"
	if !withTok {
		tok = "без токена"
	}
	if err != nil {
		p.say("GetSelfInfo %s %s [%s]: %s за %v", label, addr, tok, r1Err(err), took)
		return
	}
	cert := len(r.GetCertificate())
	r.Certificate = ""
	p.say("GetSelfInfo %s %s [%s] за %v (сертификат %d байт): %s", label, addr, tok, took, cert, z1JSON(r))
}

// --- П-С-86: сервер 1.4 ---

func (p *p31Probe) server(restore bool) {
	names := p.nodeNames()
	dc := domainpb.NewDomainServiceClient(p.n1.cc)
	for _, n := range append(names, "") {
		c, cancel := context.WithTimeout(p.adm(), 20*time.Second)
		r, err := dc.GetHostPlatformInfo(c, &domainpb.GetHostPlatformInfoRequest{NodeName: n})
		cancel()
		if err != nil {
			p.say("GetHostPlatformInfo %q: %s", n, r1Err(err))
			continue
		}
		p.say("GetHostPlatformInfo %q: %s", n, z1JSON(r))
	}
	sc := configpb.NewServerSettingsClient(p.n1.cc)
	get := func(label string) map[string]configpb.LogLevel {
		c, cancel := context.WithTimeout(p.adm(), 10*time.Second)
		defer cancel()
		r, err := sc.GetLogLevel(c, &configpb.GetLogLevelRequest{Nodes: append(append([]string{}, names...), "NoSuchNode")})
		if err != nil {
			p.say("GetLogLevel (%s): %s", label, r1Err(err))
			return nil
		}
		p.say("GetLogLevel (%s): %s", label, z1JSON(r))
		return r.GetNodeLogLevel()
	}
	before := get("исходно")
	if !restore {
		return
	}
	node := p.target
	was, ok := before[node]
	if !ok {
		p.say("уровня узла %s нет — запись не делаем", node)
		return
	}
	next := configpb.LogLevel_LOG_LEVEL_DEBUG
	if was == configpb.LogLevel_LOG_LEVEL_DEBUG {
		next = configpb.LogLevel_LOG_LEVEL_INFO
	}
	set := func(lv configpb.LogLevel) {
		c, cancel := context.WithTimeout(p.adm(), 10*time.Second)
		t := time.Now()
		r, err := sc.SetLogLevel(c, &configpb.SetLogLevelRequest{Nodes: []string{node}, LogLevel: lv})
		cancel()
		p.say("SetLogLevel %s=%v: %s %s за %v", node, lv, r1ErrOK(err), z1JSON(r), time.Since(t).Round(time.Millisecond))
		t = time.Now()
		for time.Since(t) < 5*time.Second {
			c, cancel := context.WithTimeout(p.adm(), 5*time.Second)
			g, err := sc.GetLogLevel(c, &configpb.GetLogLevelRequest{Nodes: []string{node}})
			cancel()
			if err == nil && g.GetNodeLogLevel()[node] == lv {
				p.say("ИТОГ: GetLogLevel показал %v через %v после ответа SetLogLevel", lv, time.Since(t).Round(time.Millisecond))
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		p.say("ИТОГ: GetLogLevel не показал %v за 5 с", lv)
	}
	set(next)
	set(was)
	get("после возврата")
}

// --- П-С-80 (часть): имя домена ---

func (p *p31Probe) domainName() {
	read := func(label string) (string, string) {
		roots, _, _, err := p.n1.conn.ListUnitsStream(p.adm(), []string{"root"}, 0)
		if err != nil {
			p.say("%s: ListUnitsStream %v", label, err)
			return "", ""
		}
		var find func([]ngp.Unit) *ngp.Unit
		find = func(us []ngp.Unit) *ngp.Unit {
			for i := range us {
				if us[i].Type == "Domain" {
					return &us[i]
				}
				if d := find(us[i].Children); d != nil {
					return d
				}
			}
			return nil
		}
		if d := find(roots); d != nil {
			p.say("%s: домен uid=%s display_name=%q", label, d.UID, d.DisplayName)
			return d.UID, d.DisplayName
		}
		p.say("%s: домена в корне нет", label)
		return "", ""
	}
	uid, was := read("исходно")
	if uid == "" {
		return
	}
	self := func(label string) {
		c, cancel := context.WithTimeout(p.adm(), 10*time.Second)
		defer cancel()
		r, err := domainpb.NewNgpNodeServiceClient(p.n1.cc).GetSelfInfo(c, &domainpb.GetSelfInfoRequest{})
		if err == nil {
			p.say("%s: GetSelfInfo domain_display_name=%q", label, r.GetDomainDisplayName())
		}
		if r, err := domainpb.NewDomainManagerClient(p.n1.cc).EnumerateNodes(c, &domainpb.EnumerateNodesRequest{}); err == nil {
			p.say("%s: EnumerateNodes domain_name=%q", label, r.GetDomain().GetDisplayName())
		}
	}
	self("исходно")
	stop := p.events("N", func(e *eventspb.Event) bool {
		t := e.GetEventType()
		return t == eventspb.EEventType_ET_SharedConfigChangedEvent || t == eventspb.EEventType_ET_Audit ||
			t == eventspb.EEventType_ET_ConfigChangedEvent
	})
	defer stop()
	setName := func(name string) {
		t := time.Now()
		res, err := p.n1.conn.ChangeConfig(p.adm(), nil, []ngp.UnitChange{{UID: uid, Type: "Domain", Props: map[string]any{"display_name": name}}}, nil)
		short := name
		if len(short) > 40 {
			short = fmt.Sprintf("%s… (%d символов)", string([]rune(name)[:20]), len([]rune(name)))
		}
		p.say("ChangeConfig display_name=%q: %v failed=%v за %v", short, err, res.Failed, time.Since(t).Round(time.Millisecond))
		time.Sleep(2 * time.Second)
		_, got := read("  прочитано")
		p.say("  совпало=%v длина прочитанного=%d", got == name, len([]rune(got)))
		self("  ")
	}
	setName(strings.ToUpper(was))
	setName(strings.Repeat("Д", 101))
	setName(strings.Repeat("x", 1000))
	setName("  с пробелами  ")
	setName("")
	setName(was)
	_, got := read("итог")
	if got != was {
		p.say("ВНИМАНИЕ: имя не вернулось: %q вместо %q", got, was)
	}
}

// --- П-С-87: потеря узла ---

func (p *p31Probe) nodeLost(node string) {
	if node == "" || node == "Node1" {
		p.say("-p31-lost: нужен узел, кроме Node1 (через него идёт проба)")
		return
	}
	stop := p.events("L", nil)
	defer stop()
	snap := func(label string) {
		r := p.enumerate(label)
		_ = r
		c, cancel := context.WithTimeout(p.adm(), 30*time.Second)
		cams, err := p.n1.conn.ListCameras(c, 100)
		cancel()
		n := 0
		for _, cm := range cams {
			if strings.HasPrefix(cm.AccessPoint, "hosts/"+node+"/") {
				n++
			}
		}
		p.say("%s: ListCameras всего=%d узла %s=%d ошибка=%v", label, len(cams), node, n, err)
		units, nf, unr, err := p.n1.conn.ListUnitsStream(p.adm(), []string{"hosts/" + node}, 0)
		ch := 0
		if len(units) > 0 {
			ch = len(units[0].Children)
		}
		p.say("%s: ListUnitsStream hosts/%s: объектов=%d детей=%d not_found=%v unreachable=%v ошибка=%v", label, node, len(units), ch, nf, unr, err)
	}
	snap("до остановки")
	code, body, err := o1SVCall("DELETE", "/tasks/ngp/"+node+"/jobs")
	p.say("супервизор: остановка %s — %d %s %v", node, code, body, err)
	for i := 0; i < 9; i++ {
		time.Sleep(10 * time.Second)
		snap(fmt.Sprintf("после остановки +%ds", (i+1)*10))
	}
	code, body, err = o1SVCall("PUT", "/tasks/ngp/"+node+"/jobs")
	p.say("супервизор: запуск %s — %d %s %v", node, code, body, err)
	for i := 0; i < 18; i++ {
		time.Sleep(10 * time.Second)
		r := p.enumerate(fmt.Sprintf("после запуска +%ds", (i+1)*10))
		ok := false
		for _, n := range r.GetNodes() {
			if n.GetName() == node && n.GetState() == domainpb.NodeStateEnum_STARTED {
				ok = true
			}
		}
		if ok {
			snap("после восстановления")
			return
		}
	}
	p.say("узел %s не вернулся в STARTED за 180 с", node)
}
