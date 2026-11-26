package main

// Флаг -lic-edge (ЗАПИСЬ: включает и снова выключает камеру 4): граница окна демо-ключа (Л-1).
// Ключ стенда действует ежедневно 08:00–18:00 по времени стенда; проба открывает PullEvents на
// Node1 и Node2 (ServiceStatus, состояние устройства, активация, охрана, правки) и раз в 5 с
// через Node1 пишет смену: IsPossibleToLaunch(DeviceIpint, 1), аренды DeviceIpint по узлам,
// Enabled/Activated камер (ListCameras), GetRecordingInfo и GetVolumesState архива AliceBlue.
// В момент -lic-edge-enable включает камеру 4 (Node2, в desired.json выключена) — П12-10, П13-2;
// в конце выключает её обратно. Строки: П13-2, П12-10, П3-10, П3-4. Журнал — JSONL в .run/licedge/.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	licensepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/license"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const licEdgeCam4 = "hosts/Node2/DeviceIpint.4"
const licEdgeStorage = "hosts/Node1/MultimediaStorage.AliceBlue"

func licEdgeAt(day time.Time, hhmmss string) time.Time {
	t, err := time.ParseInLocation("15:04:05", hhmmss, time.Local)
	if err != nil {
		fail("время %q: %v", hhmmss, err)
	}
	return time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
}

// licEdgeState — компактное состояние лицензии, камер и архива через Node1.
func licEdgeState(n *m1Node) map[string]string {
	c, cancel := n.ctx()
	defer cancel()
	out := map[string]string{}
	lc := licensepb.NewLicenseServiceClient(n.cc)
	r, err := lc.IsPossibleToLaunch(c, &licensepb.IsPossibleToLaunchRequest{ServiceName: "DeviceIpint", Quantity: 1})
	if err != nil {
		out["launch"] = errText(err)
	} else {
		out["launch"] = fmt.Sprintf("is_possible=%v error=%v", r.GetIsPossible(), r.GetError())
	}
	st, err := lc.GetNodeRestrictions(c, &licensepb.GetNodeRestrictionsRequest{Nodes: []*licensepb.Node{{Name: "Node1"}, {Name: "Node2"}}})
	if err != nil {
		out["leases"] = errText(err)
	} else {
		var rows []string
		for {
			x, err := st.Recv()
			if err == io.EOF {
				break
			}
			if err != nil {
				rows = append(rows, errText(err))
				break
			}
			if f := x.GetRpcFailure(); f != nil {
				rows = append(rows, fmt.Sprintf("%s rpc_failure %d", x.GetNodeRef().GetName(), f.GetCode()))
				continue
			}
			acq := map[string]int32{}
			for _, l := range x.GetRestrictions().GetAcquired().GetLeasesInfo() {
				acq[l.GetFeature()] += l.GetCount()
			}
			rows = append(rows, fmt.Sprintf("%s DeviceIpint=%d Space=%d", x.GetNodeRef().GetName(), acq["DeviceIpint"], acq["MultimediaStorage_Space"]))
		}
		sort.Strings(rows)
		out["leases"] = strings.Join(rows, "; ")
	}
	cams, err := n.conn.ListCameras(c, 100)
	var cs []string
	for _, cam := range cams {
		cs = append(cs, fmt.Sprintf("%s enabled=%v activated=%v", cam.DisplayID, cam.Enabled, cam.Activated))
	}
	sort.Strings(cs)
	out["cameras"] = strings.Join(cs, "; ") + " " + errText(err)
	ac := archivepb.NewArchiveServiceClient(n.cc)
	ri, err := ac.GetRecordingInfo(c, &archivepb.RecInfoRequest{AccessPoint: licEdgeStorage + "/MultimediaStorage", UpdateCache: true})
	if err != nil {
		out["recording"] = errText(err)
	} else {
		out["recording"] = fmt.Sprintf("rate=%d size=%d", ri.GetRecordingInfo().GetRecordingRate(), ri.GetRecordingInfo().GetRecordingSize())
	}
	vs, err := ac.GetVolumesState(c, &archivepb.GetVolumesStateRequest{AccessPoint: licEdgeStorage + "/MultimediaStorage"})
	if err != nil {
		out["volumes"] = errText(err)
	} else {
		var v []string
		for id, s := range vs.GetVolumesState() {
			v = append(v, fmt.Sprintf("%s=%s", id, s.GetState()))
		}
		sort.Strings(v)
		out["volumes"] = strings.Join(v, "; ")
	}
	return out
}

func probeLicEdge(nodes, creds map[string]string, out, enableAt, until string) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	tEnable, tUntil := licEdgeAt(start, enableAt), licEdgeAt(start, until)
	path := filepath.Join(out, fmt.Sprintf("licedge-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== граница демо-ключа (ЗАПИСЬ): старт %s, включение камеры 4 в %s, конец %s, журнал %s\n",
		start.Format(time.RFC3339), tEnable.Format("15:04:05"), tUntil.Format("15:04:05"), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -lic-edge", "enable": tEnable, "until": tUntil})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	defer n2.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n1.renew(ctx, j)
	go n2.renew(ctx, j)
	p := &d1Probe{j: j, n1: n1}
	streams := map[string]*evStream{}
	for _, x := range []struct {
		n    *m1Node
		name string
	}{{n1, "N1"}, {n2, "N2"}} {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(x.n.cc), filter: m1Filter(z3Types, false)}
		s, err := ev.open(ctx, x.name, fmt.Sprintf("cfg-probe-licedge-%s-%d", x.name, start.UnixNano()), x.n.sys.Token, 10*time.Second)
		if err != nil {
			p.log(x.name, "открыть не удалось: %v", err)
			continue
		}
		streams[x.name] = s
	}

	last := map[string]string{}
	enabled := false
	setCam4 := func(on bool) {
		c, cc := n1.ctx()
		defer cc()
		t0 := time.Now()
		r, err := n1.conn.ChangeConfig(c, nil, []ngp.UnitChange{{UID: licEdgeCam4, Type: "DeviceIpint", Props: map[string]any{"enabled": on}}}, nil)
		j.write(map[string]any{"kind": "write", "stream": "W", "label": fmt.Sprintf("камера 4 enabled=%v", on), "failed": fmt.Sprintf("%+v", r.Failed), "err": errText(err)})
		p.log("W", "ChangeConfig камера 4 enabled=%v за %d мс: err=%v failed=%+v", on, time.Since(t0).Milliseconds(), errText(err), r.Failed)
	}
	for time.Now().Before(tUntil) {
		if !enabled && time.Now().After(tEnable) {
			setCam4(true)
			enabled = true
		}
		st := licEdgeState(n1)
		for _, k := range []string{"launch", "leases", "cameras", "recording", "volumes"} {
			if st[k] != last[k] {
				j.write(map[string]any{"kind": "state", "stream": "S", "key": k, "value": st[k]})
				p.log("S", "%-9s %s", k, st[k])
				last[k] = st[k]
			}
		}
		time.Sleep(5 * time.Second)
	}
	if enabled {
		setCam4(false)
	}
	time.Sleep(5 * time.Second)
	fmt.Println("== итог потоков")
	for _, name := range []string{"N1", "N2"} {
		if s := streams[name]; s != nil {
			(&evProbe{j: j}).report(s)
		}
	}
	j.write(map[string]any{"kind": "end"})
	fmt.Printf("== конец, журнал %s\n", path)
}
