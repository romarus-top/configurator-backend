package main

// Волна Р1 плана docs/plans/С-проверки-на-стенде.md: пределы сообщений gRPC.
// Строки П-БД-1, П-БД-3, П12-7, П2-5, П3-9.
//
// Два клиента одного узла: «широкий» (приём и отправка до 64 МиБ) показывает пределы сервера NGP,
// «как бакенд» (настройки grpc-go по умолчанию, как internal/ngp/conn.go:86-87) — предел приёма клиента.
// Запросы ListUnitsByAccessPoints и ListCameras только читают. ChangeConfig идёт только в `changed`
// на несуществующие uid (`DeviceIpint.99999`): объект не создаётся, но флаг помечен ЗАПИСЬ.
// Печатаются только размеры, коды, тексты ошибок, uid и типы — не значения свойств.

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const (
	r1MiB  = 1 << 20
	r1Wide = 64 * r1MiB
)

type r1Probe struct {
	ctx        context.Context
	wide, deft *grpc.ClientConn
}

func r1Err(err error) string {
	if err == nil {
		return "ok"
	}
	s, _ := status.FromError(err)
	return fmt.Sprintf("%v %q", s.Code(), s.Message())
}

// r1Fit подбирает длину заполнителя, чтобы proto.Size(build(n)) был равен target или ближайшему сверху.
func r1Fit(target int, build func(pad int) proto.Message) proto.Message {
	lo, hi := 0, target
	for lo < hi {
		mid := (lo + hi) / 2
		if proto.Size(build(mid)) < target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return build(lo)
}

func probeR1(nodes, creds map[string]string, node string, withCC bool) {
	addr := nodes["STAND_NODE_"+strings.ToUpper(node)+"_ADDR"]
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	if addr == "" {
		fail("узла %s нет в deploy/stand-nodes.env", node)
	}
	wide := dialOpts(addr, node, ca, grpc.WithDefaultCallOptions(
		grpc.MaxCallRecvMsgSize(r1Wide), grpc.MaxCallSendMsgSize(r1Wide)))
	defer wide.Close()
	deft := dialOpts(addr, node, ca)
	defer deft.Close()
	c, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	auth := authpb.NewAuthenticationServiceClient(wide)
	resp, err := auth.AuthenticateEx2(c, &authpb.AuthenticateRequest{
		UserName: creds["CONFIGURATOR_DEV_NGP_USER"], Password: creds["CONFIGURATOR_DEV_NGP_PASSWORD"]})
	if err != nil || resp.GetTokenValue() == "" {
		fail("вход: %v %v", err, resp.GetErrorCode())
	}
	p := &r1Probe{ctx: metadata.AppendToOutgoingContext(c, "auth_token", resp.GetTokenValue()), wide: wide, deft: deft}
	fmt.Printf("== -r1 %s, узел %s; клиент «широкий» — приём и отправка %d байт; «как бакенд» — по умолчанию grpc-go\n",
		time.Now().Format(time.RFC3339), node, r1Wide)

	cams := p.listCameras()
	if len(cams) == 0 {
		fail("ListCameras не дал камер")
	}
	byNode := map[string]string{}
	var aps []string
	for _, cam := range cams {
		ap := cam.GetAccessPoint()
		aps = append(aps, ap)
		n := strings.SplitN(strings.TrimPrefix(ap, "hosts/"), "/", 2)[0]
		if byNode[n] == "" {
			byNode[n] = ap
		}
	}
	sort.Strings(aps)
	fmt.Printf("точки доступа камер: %d; первая по узлам: %v\n", len(aps), byNode)

	p.channelShape(aps)
	unitSize := p.repeated(byNode[node], []int{78, 1000})
	p.requestSweep("ListUnitsByAccessPoints, несуществующие точки hosts/"+node, node)
	p.responseSweep(byNode, unitSize)
	p.listUnitsRepeated(byNode)
	p.streamChecks(byNode[node], node, unitSize)
	if withCC {
		p.changeConfigSweep(node, byNode)
	}
	p.listCamerasPages()
	p.adapterNotFound(addr, node, ca, resp.GetTokenValue(), byNode[node])
}

// adapterNotFound — П-БД-3: адаптер бакенда ngp.Conn.ListUnitsByAccessPointsStream на настоящей
// и несуществующей точке. NGP кладёт в not_found uid видеоканала, а не точку доступа.
func (p *r1Probe) adapterNotFound(addr, node, ca, token, ap string) {
	conn, err := ngp.Dial(ngp.Config{Addr: addr, ServerName: node, CAFile: ca, CallTimeout: 60 * time.Second})
	if err != nil {
		fail("ngp.Dial: %v", err)
	}
	defer conn.Close()
	fake := "hosts/" + node + "/DeviceIpint.99999/SourceEndpoint.video:0:0"
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), token), 5*time.Minute)
	defer cancel()
	for _, aps := range [][]string{{ap}, {ap, fake}} {
		t0 := time.Now()
		units, nf, unr, err := conn.ListUnitsByAccessPointsStream(c, aps, 5)
		var uids []string
		for _, u := range units {
			uids = append(uids, u.UID)
		}
		fmt.Printf("\n== П-БД-3: адаптер бакенда ListUnitsByAccessPointsStream %v за %v\n  units=%v not_found=%v unreachable=%v ошибка=%v\n",
			aps, time.Since(t0).Round(time.Millisecond), uids, nf, unr, err)
	}
}

// listCameras — все камеры домена потоком ListCameras, VIEW_MODE_FULL.
func (p *r1Probe) listCameras() []*domainpb.Camera {
	st, err := domainpb.NewDomainServiceClient(p.wide).ListCameras(p.ctx, &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL})
	if err != nil {
		fail("ListCameras: %v", err)
	}
	var out []*domainpb.Camera
	for {
		r, err := st.Recv()
		if err == io.EOF {
			return out
		}
		if err != nil {
			fail("ListCameras: %v", err)
		}
		out = append(out, r.GetItems()...)
	}
}

func (p *r1Probe) unary(cc *grpc.ClientConn, req *configpb.ListUnitsByAccessPointsRequest) (*configpb.ListUnitsResponse, time.Duration, error) {
	t0 := time.Now()
	r, err := configpb.NewConfigurationServiceClient(cc).ListUnitsByAccessPoints(p.ctx, req)
	return r, time.Since(t0).Round(time.Millisecond), err
}

func r1Desc(r *configpb.ListUnitsResponse) string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("ответ %d байт, units=%d, not_found=%d, unreachable=%d, more_data=%v",
		proto.Size(r), len(r.GetUnits()), len(r.GetNotFoundObjects()), len(r.GetUnreachableObjects()), r.GetMoreData())
}

// channelShape — П2-5: форма видеоканала при маске 0 и 5 на настоящих точках доступа.
func (p *r1Probe) channelShape(aps []string) {
	for _, mask := range []int32{0, 5} {
		r, d, err := p.unary(p.wide, &configpb.ListUnitsByAccessPointsRequest{AccessPoints: aps, DisplayMode: mask})
		fmt.Printf("\n== П2-5: ListUnitsByAccessPoints %d точек, display_mode=%d: %s за %v; %s\n", len(aps), mask, r1Err(err), d, r1Desc(r))
		for _, u := range r.GetUnits() {
			var kids []string
			for _, k := range u.GetUnits() {
				kids = append(kids, fmt.Sprintf("%s(%d детей)", k.GetType(), len(k.GetUnits())))
			}
			fmt.Printf("  %s %s stripped=%v свойств=%d детей=%d %d байт: %v\n", u.GetUid(), u.GetType(), u.GetStripped(),
				len(u.GetProperties()), len(u.GetUnits()), proto.Size(u), kids)
		}
	}
}

// repeated — П2-5, П3-9: одна точка доступа, повторённая n раз; дедуплицирует ли NGP и сколько это стоит.
// Возвращает размер одного видеоканала при маске 5.
func (p *r1Probe) repeated(ap string, ns []int) int {
	unitSize := 0
	for _, n := range ns {
		req := &configpb.ListUnitsByAccessPointsRequest{DisplayMode: 5}
		for range n {
			req.AccessPoints = append(req.AccessPoints, ap)
		}
		r, d, err := p.unary(p.wide, req)
		fmt.Printf("\n== П2-5/П3-9: %s ×%d, маска 5, запрос %d байт: %s за %v; %s\n", ap, n, proto.Size(req), r1Err(err), d, r1Desc(r))
		if err == nil && len(r.GetUnits()) > 0 {
			unitSize = proto.Size(r.GetUnits()[0])
		}
	}
	fmt.Printf("размер одного видеоканала (маска 5): %d байт\n", unitSize)
	return unitSize
}

// fakeAPs — запрос из несуществующих точек длиной ~100 байт с заполнителем, точно target байт.
func fakeAPs(node string, target int) func(pad int) proto.Message {
	base := fmt.Sprintf("hosts/%s/DeviceIpint.99999/SourceEndpoint.video:0:", node)
	n := target / 103
	if n > 0 {
		n--
	}
	fixed := make([]string, n)
	for i := range fixed {
		s := fmt.Sprintf("%s%08d", base, i)
		fixed[i] = s + strings.Repeat("x", max(0, 100-len(s)))
	}
	return func(pad int) proto.Message {
		aps := append(append([]string(nil), fixed...), base+"pad"+strings.Repeat("x", pad))
		return &configpb.ListUnitsByAccessPointsRequest{AccessPoints: aps, DisplayMode: 5}
	}
}

var r1Targets = []int{r1MiB, 4*r1MiB - 1024, 4 * r1MiB, 4*r1MiB + 1, 4*r1MiB + 1024, 8 * r1MiB}

// requestSweep — П-БД-1, П-БД-3, П3-9: граница приёма запроса. Ответ эхом повторяет not_found,
// поэтому его размер близок к размеру запроса: «широкий» клиент его принимает, «как бакенд» — нет.
func (p *r1Probe) requestSweep(title, node string) {
	fmt.Printf("\n== П-БД-1/П-БД-3: %s\n", title)
	for _, t := range r1Targets {
		req := r1Fit(t, fakeAPs(node, t)).(*configpb.ListUnitsByAccessPointsRequest)
		for _, cl := range []struct {
			name string
			cc   *grpc.ClientConn
		}{{"широкий", p.wide}, {"как бакенд", p.deft}} {
			r, d, err := p.unary(cl.cc, req)
			fmt.Printf("  запрос %d байт (%d точек), клиент %s: %s за %v; %s\n",
				proto.Size(req), len(req.AccessPoints), cl.name, r1Err(err), d, r1Desc(r))
			if nf := r.GetNotFoundObjects(); t == r1MiB && cl.cc == p.wide && len(nf) > 0 {
				fmt.Printf("  первая точка запроса %q, первый not_found %q\n", req.AccessPoints[0], nf[0])
			}
		}
	}
}

// responseSweep — П-БД-1: ответ больше 4 МиБ при малом запросе (повтор настоящей точки).
// Точка своего узла показывает предел отправки сервера и приёма клиента; точка другого узла — межузловой канал.
func (p *r1Probe) responseSweep(byNode map[string]string, unitSize int) {
	if unitSize == 0 {
		fmt.Println("\n== П-БД-1: ответ больше 4 МиБ — пропущено: видеоканал не прочитан")
		return
	}
	nodes := make([]string, 0, len(byNode))
	for n := range byNode {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	for _, n := range nodes {
		fmt.Printf("\n== П-БД-1: ответ около и больше 4 МиБ, точка %s узла %s\n", byNode[n], n)
		for _, target := range []int{4*r1MiB - 64*1024, 4*r1MiB + 64*1024, 6 * r1MiB} {
			k := target / (unitSize + 3)
			req := &configpb.ListUnitsByAccessPointsRequest{DisplayMode: 5}
			for range k {
				req.AccessPoints = append(req.AccessPoints, byNode[n])
			}
			for _, cl := range []struct {
				name string
				cc   *grpc.ClientConn
			}{{"широкий", p.wide}, {"как бакенд", p.deft}} {
				r, d, err := p.unary(cl.cc, req)
				fmt.Printf("  ×%d (ожидаемый ответ ~%d байт, запрос %d байт), клиент %s: %s за %v; %s\n",
					k, k*(unitSize+3), proto.Size(req), cl.name, r1Err(err), d, r1Desc(r))
			}
		}
	}
}

func (p *r1Probe) stream(cc *grpc.ClientConn, req *configpb.ListUnitsByAccessPointsStreamRequest) string {
	t0 := time.Now()
	st, err := configpb.NewConfigurationServiceClient(cc).ListUnitsByAccessPointsStream(p.ctx, req)
	if err != nil {
		return "открытие: " + r1Err(err)
	}
	msgs, units, nf, maxMsg := 0, 0, 0, 0
	for {
		r, err := st.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Sprintf("%s после %d сообщений (units=%d) за %v", r1Err(err), msgs, units, time.Since(t0).Round(time.Millisecond))
		}
		msgs++
		units += len(r.GetUnits())
		nf += len(r.GetNotFoundObjects())
		maxMsg = max(maxMsg, proto.Size(r))
	}
	return fmt.Sprintf("ok за %v: сообщений %d, units=%d, not_found=%d, наибольшее сообщение %d байт",
		time.Since(t0).Round(time.Millisecond), msgs, units, nf, maxMsg)
}

// streamChecks — П-БД-3, П3-9: потоковый вариант. portion_size делит ответ, но не меняет предел запроса.
func (p *r1Probe) streamChecks(ap, node string, unitSize int) {
	fmt.Printf("\n== П-БД-3/П3-9: ListUnitsByAccessPointsStream, запрос из несуществующих точек\n")
	for _, t := range []int{4 * r1MiB, 4*r1MiB + 1} {
		u := r1Fit(t, fakeAPs(node, t)).(*configpb.ListUnitsByAccessPointsRequest)
		for _, portion := range []int32{0, 100000} {
			req := &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: u.AccessPoints, PortionSize: portion, DisplayMode: 5}
			fmt.Printf("  запрос %d байт (%d точек), portion_size=%d, клиент как бакенд: %s\n",
				proto.Size(req), len(req.AccessPoints), portion, p.stream(p.deft, req))
		}
	}
	if unitSize == 0 {
		return
	}
	k := 6 * r1MiB / (unitSize + 3)
	fmt.Printf("\n== П-БД-1/П3-9: поток, %s ×%d (ответ ~6 МиБ)\n", ap, k)
	for _, portion := range []int32{0, 100, 100000} {
		req := &configpb.ListUnitsByAccessPointsStreamRequest{PortionSize: portion, DisplayMode: 5}
		for range k {
			req.AccessPoints = append(req.AccessPoints, ap)
		}
		fmt.Printf("  portion_size=%d, клиент как бакенд: %s\n", portion, p.stream(p.deft, req))
	}
}

// changeConfigSweep — П12-7: ChangeConfig `changed` с одним свойством-заполнителем на несуществующий uid.
// Ниже предела запрос доходит до обработчика (ответ failed), выше — отказ транспорта.
func (p *r1Probe) changeConfigSweep(node string, byNode map[string]string) {
	cfg := configpb.NewConfigurationServiceClient(p.wide)
	nodes := []string{node}
	for n := range byNode {
		if n != node {
			nodes = append(nodes, n)
		}
	}
	for _, n := range nodes {
		uid := fmt.Sprintf("hosts/%s/DeviceIpint.99999", n)
		fmt.Printf("\n== П12-7: ChangeConfig changed %s (несуществующий) через %s, свойство r1.pad\n", uid, node)
		for _, t := range r1Targets {
			req := r1Fit(t, func(pad int) proto.Message {
				return &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{{Uid: uid, Type: "DeviceIpint",
					Properties: []*configpb.Property{{Id: "r1.pad", Value: &configpb.Property_ValueString{ValueString: strings.Repeat("x", pad)}}}}}}
			}).(*configpb.ChangeConfigRequest)
			t0 := time.Now()
			r, err := cfg.ChangeConfig(p.ctx, req)
			var fails []string
			for i, f := range r.GetFailed() {
				reason := ""
				if i < len(r.GetFailedReason()) {
					fr := r.GetFailedReason()[i]
					reason = fmt.Sprintf(" причина %v %q", fr.GetCode(), fr.GetDescription())
				}
				fails = append(fails, f.GetUid()+reason)
			}
			fmt.Printf("  запрос %d байт: %s за %v; failed=%v added=%v\n", proto.Size(req), r1Err(err),
				time.Since(t0).Round(time.Millisecond), fails, r.GetAdded())
		}
	}
}

// listCamerasPages — П3-9: ListCameras с page_size 0, 1, 1000, 1001.
func (p *r1Probe) listCamerasPages() {
	fmt.Printf("\n== П3-9: ListCameras, VIEW_MODE_FULL\n")
	dc := domainpb.NewDomainServiceClient(p.deft)
	for _, ps := range []int32{0, 1, 1000, 1001, 100000} {
		t0 := time.Now()
		st, err := dc.ListCameras(p.ctx, &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageSize: ps})
		if err != nil {
			fmt.Printf("  page_size=%d: открытие %s\n", ps, r1Err(err))
			continue
		}
		var sizes []int
		tokens := 0
		cams := 0
		res := "ok"
		for {
			r, err := st.Recv()
			if err == io.EOF {
				break
			}
			if err != nil {
				res = r1Err(err)
				break
			}
			cams += len(r.GetItems())
			sizes = append(sizes, len(r.GetItems()))
			if r.GetNextPageToken() != "" {
				tokens++
			}
		}
		fmt.Printf("  page_size=%d: %s за %v; камер %d, по сообщениям %v, сообщений с next_page_token %d\n",
			ps, res, time.Since(t0).Round(time.Millisecond), cams, sizes, tokens)
	}
}

// listUnitsRepeated — П-БД-1: схлопывает ли унарный ListUnits повторённые uid; если нет — ответ больше 4 МиБ
// при малом запросе. Устройство с детьми, display_mode=0.
func (p *r1Probe) listUnitsRepeated(byNode map[string]string) {
	nodes := make([]string, 0, len(byNode))
	for n := range byNode {
		nodes = append(nodes, n)
	}
	sort.Strings(nodes)
	for _, n := range nodes {
		dev := strings.SplitN(byNode[n], "/SourceEndpoint", 2)[0]
		fmt.Printf("\n== П-БД-1: ListUnits %s повтором, display_mode=0\n", dev)
		for _, k := range []int{1, 2, 1000} {
			req := &configpb.ListUnitsRequest{}
			for range k {
				req.UnitUids = append(req.UnitUids, dev)
			}
			for _, cl := range []struct {
				name string
				cc   *grpc.ClientConn
			}{{"широкий", p.wide}, {"как бакенд", p.deft}} {
				t0 := time.Now()
				r, err := configpb.NewConfigurationServiceClient(cl.cc).ListUnits(p.ctx, req)
				fmt.Printf("  ×%d, клиент %s: %s за %v; %s\n", k, cl.name, r1Err(err), time.Since(t0).Round(time.Millisecond), r1Desc(r))
			}
		}
	}
}
