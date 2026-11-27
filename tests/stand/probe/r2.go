package main

// Волна Р2 плана docs/plans/С-пробы-кластера-В.md: форма not_found_objects для точек доступа (П-С-25, Н-В1).
// Только чтение. Шесть случаев раздела 2.1 плана: четыре RPC ConfigurationService (ListUnits, ListUnitsStream,
// ListUnitsByAccessPoints, ListUnitsByAccessPointsStream) под администратором и узкой учёткой u1, каждый —
// отдельно и вместе со знакомой точкой; затем адаптер бакенда ngp.Conn.ListUnitsByAccessPointsStream
// с журналом кругов (slog). Печатаются uid, коды и тексты ошибок, не значения свойств.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type r2Case struct {
	label, ap, who, want string
}

type r2Node struct {
	name  string
	cc    *grpc.ClientConn
	conn  *ngp.Conn
	admin string
	u1    string
}

func r2Dial(nodes, creds map[string]string, node string) *r2Node {
	addr := nodes["STAND_NODE_"+strings.ToUpper(node)+"_ADDR"]
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	if addr == "" {
		fail("узла %s нет в deploy/stand-nodes.env", node)
	}
	conn, err := ngp.Dial(ngp.Config{Addr: addr, ServerName: node, CAFile: ca, CallTimeout: 60 * time.Second})
	if err != nil {
		fail("ngp.Dial %s: %v", node, err)
	}
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := conn.Authenticate(c, creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if err != nil {
		fail("вход администратора на %s: %v", node, err)
	}
	n := &r2Node{name: node, cc: dial(addr, node, ca), conn: conn, admin: admin.Token}
	if u, pw := creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"]; u != "" && pw != "" {
		s, err := conn.Authenticate(c, u, pw)
		if err != nil {
			fmt.Printf("вход u1 на %s: %v\n", node, err)
		} else {
			n.u1 = s.Token
		}
	}
	return n
}

func (n *r2Node) close() {
	n.cc.Close()
	n.conn.Close()
}

func (n *r2Node) ctx(who string) (context.Context, context.CancelFunc) {
	token := n.admin
	if who == "u1" {
		token = n.u1
	}
	return context.WithTimeout(ngp.WithToken(context.Background(), token), 60*time.Second)
}

func r2Resp(r *configpb.ListUnitsResponse, err error) string {
	if err != nil {
		return "ошибка " + r1Err(err)
	}
	var uids []string
	for _, u := range r.GetUnits() {
		uids = append(uids, u.GetUid())
	}
	return fmt.Sprintf("units=%v not_found=%v unreachable=%v", uids, r.GetNotFoundObjects(), r.GetUnreachableObjects())
}

// r2Stream собирает поток в один ответ: units, not_found и unreachable всех порций.
func r2Stream(recv func() (*configpb.ListUnitsResponse, error)) (*configpb.ListUnitsResponse, error) {
	out := &configpb.ListUnitsResponse{}
	for {
		r, err := recv()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		out.Units = append(out.Units, r.GetUnits()...)
		out.NotFoundObjects = append(out.NotFoundObjects, r.GetNotFoundObjects()...)
		out.UnreachableObjects = append(out.UnreachableObjects, r.GetUnreachableObjects()...)
	}
}

func (n *r2Node) rpcs(who string, ids []string) {
	cl := configpb.NewConfigurationServiceClient(n.cc)
	c, cancel := n.ctx(who)
	defer cancel()
	r, err := cl.ListUnitsByAccessPoints(c, &configpb.ListUnitsByAccessPointsRequest{AccessPoints: ids})
	fmt.Printf("    ListUnitsByAccessPoints:       %s\n", r2Resp(r, err))
	var rs *configpb.ListUnitsResponse
	st, err := cl.ListUnitsByAccessPointsStream(c, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: ids, PortionSize: 100})
	if err == nil {
		rs, err = r2Stream(st.Recv)
	}
	fmt.Printf("    ListUnitsByAccessPointsStream: %s\n", r2Resp(rs, err))
	r, err = cl.ListUnits(c, &configpb.ListUnitsRequest{UnitUids: ids})
	fmt.Printf("    ListUnits:                     %s\n", r2Resp(r, err))
	su, err := cl.ListUnitsStream(c, &configpb.ListUnitsStreamRequest{UnitUids: ids, PortionSize: 100})
	rs = nil
	if err == nil {
		rs, err = r2Stream(su.Recv)
	}
	fmt.Printf("    ListUnitsStream:               %s\n", r2Resp(rs, err))
}

// r2Adapter — адаптер бакенда (В-В5): незнакомая точка должна попасть в notFound с первого круга.
// Круги видны в журнале slog: «порция уменьшается» — лишний круг; Debug «завершено iterations=1» — один.
func (n *r2Node) r2Adapter(who string, aps []string) {
	c, cancel := n.ctx(who)
	defer cancel()
	t0 := time.Now()
	units, nf, unr, err := n.conn.ListUnitsByAccessPointsStream(c, aps, 0)
	var uids []string
	for _, u := range units {
		uids = append(uids, u.UID+" ap="+u.AccessPoint)
	}
	fmt.Printf("    адаптер за %v: units=%v notFound=%v unreachable=%v ошибка=%v\n",
		time.Since(t0).Round(time.Millisecond), uids, nf, unr, err)
}

// r2Storage — точка доступа первого хранилища узла из детей hosts/<узел> (ListUnits под администратором).
func (n *r2Node) r2Storage() string {
	c, cancel := n.ctx("admin")
	defer cancel()
	r, err := configpb.NewConfigurationServiceClient(n.cc).ListUnits(c, &configpb.ListUnitsRequest{UnitUids: []string{"hosts/" + n.name}})
	if err != nil || len(r.GetUnits()) == 0 {
		fail("ListUnits hosts/%s: %v", n.name, err)
	}
	var aps []string
	for _, ch := range r.GetUnits()[0].GetUnits() {
		if ch.GetType() == "MultimediaStorage" {
			aps = append(aps, ch.GetAccessPoint())
		}
	}
	sort.Strings(aps)
	if len(aps) == 0 {
		fail("у hosts/%s нет хранилищ", n.name)
	}
	return aps[0]
}

func probeR2(nodes, creds map[string]string) {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})))
	n1 := r2Dial(nodes, creds, "Node1")
	defer n1.close()
	n2 := r2Dial(nodes, creds, "Node2")
	defer n2.close()
	fmt.Printf("== -r2 %s; u1 вошла: Node1=%v Node2=%v\n", time.Now().Format(time.RFC3339), n1.u1 != "", n2.u1 != "")

	storage := n1.r2Storage()
	const camera = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"
	fmt.Printf("знакомые точки: хранилище %s, камера %s\n", storage, camera)
	cases := []r2Case{
		{"1 нет хранилища", "hosts/Node1/MultimediaStorage.NoSuch/MultimediaStorage", "admin", "AP: hosts/Node1/MultimediaStorage.NoSuch; ListUnits*: исходная строка"},
		{"2 u1 без FEATURE_ACCESS_ARCHIVES_SETUP", storage, "u1", "AP: исходная точка; ListUnits*: исходная строка"},
		{"3 канала 7 нет", "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:7:0", "admin", "AP: hosts/Node1/DeviceIpint.1/VideoChannel.7; ListUnits*: исходная строка"},
		{"4 нет устройства", "hosts/Node1/DeviceIpint.99999/SourceEndpoint.video:0:0", "admin", "не выведено — записать факт"},
		{"5 u1 без FEATURE_ACCESS_DEVICES_SETUP", camera, "u1", "AP: исходная точка; ListUnits*: исходная строка"},
	}
	for _, k := range cases {
		if k.who == "u1" && n1.u1 == "" {
			fmt.Printf("\n== случай %s: пропущен, нет входа u1\n", k.label)
			continue
		}
		known := camera
		if k.ap == camera {
			known = storage
		}
		fmt.Printf("\n== случай %s (%s, Node1): %s\n  ждём: %s\n", k.label, k.who, k.ap, k.want)
		fmt.Printf("  одна точка [%s]\n", k.ap)
		n1.rpcs(k.who, []string{k.ap})
		fmt.Printf("  со знакомой [%s %s]\n", known, k.ap)
		n1.rpcs(k.who, []string{known, k.ap})
		fmt.Printf("  адаптер, одна точка\n")
		n1.r2Adapter(k.who, []string{k.ap})
		fmt.Printf("  адаптер, со знакомой\n")
		n1.r2Adapter(k.who, []string{known, k.ap})
	}
	fmt.Printf("\n== случай 6: точки случаев 1 и 3 через Node2 (объекты Node1)\n  ждём: как случаи 1 и 3\n")
	n2.rpcs("admin", []string{cases[0].ap, cases[2].ap, camera})
	n2.r2Adapter("admin", []string{cases[0].ap, cases[2].ap, camera})
}
