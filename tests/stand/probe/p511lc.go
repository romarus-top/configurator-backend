package main

// Проба П-С-137 (С-Н4 доводки 0.11.1, П1-5): пересечение линии парой SceneDescription → CrossOneLine.
// ЗАПИСЬ. На видеоканале -lc-channel создаёт трекер AVDetector SceneDescription и под ним AppDataDetector
// CrossOneLine, печатает factory поддетектора, дерево трекера и узла, затем удаляет трекер и смотрит,
// ушёл ли поддетектор. Всё созданное удаляется (повтор — через defer). Права, учётки и камеры не меняет.
//
//	go run ./tests/stand/probe -lc [-lc-channel hosts/Node1/DeviceIpint.1/VideoChannel.0]

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	"configurator-backend/internal/ngp"
)

func probeLineCross(nodes, creds map[string]string, channel string) {
	n1 := r2Dial(nodes, creds, "Node1")
	defer n1.close()
	ctx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(ngp.WithToken(context.Background(), n1.admin), 60*time.Second)
	}
	fmt.Printf("== -lc %s; канал %s\n", time.Now().Format(time.RFC3339), channel)

	c, stop := ctx()
	lcFactory(c, n1, channel, "AVDetector", "detector")
	stop()

	c, stop = ctx()
	res, err := n1.conn.ChangeConfig(c, []ngp.UnitAdd{{ParentUID: channel, Type: "AVDetector",
		Props: map[string]any{"detector": "SceneDescription", "display_name": "П-С-137 трекер"}}}, nil, nil)
	stop()
	fmt.Printf("\nтрекер: added=%+v failed=%+v err=%v\n", res.Added, res.Failed, err)
	if len(res.Added) != 1 || res.Added[0].UID == "" {
		return
	}
	tracker := res.Added[0].UID
	sub := ""
	defer func() {
		c, stop := ctx()
		defer stop()
		var removes []ngp.UnitRemove
		if sub != "" {
			removes = append(removes, ngp.UnitRemove{UID: sub, Type: "AppDataDetector"})
		}
		removes = append(removes, ngp.UnitRemove{UID: tracker, Type: "AVDetector"})
		for _, r := range removes {
			out, err := n1.conn.Remove(c, []ngp.UnitRemove{r})
			fmt.Printf("уборка %s: failed=%+v err=%v\n", r.UID, out.Failed, err)
		}
	}()
	time.Sleep(2 * time.Second)

	c, stop = ctx()
	lcFactory(c, n1, tracker, "AppDataDetector", "")
	stop()

	c, stop = ctx()
	res, err = n1.conn.ChangeConfig(c, []ngp.UnitAdd{{ParentUID: tracker, ParentType: "AVDetector", Type: "AppDataDetector",
		Props: map[string]any{"detector": "CrossOneLine", "display_name": "П-С-137 линия"}}}, nil, nil)
	stop()
	fmt.Printf("\nподдетектор: added=%+v failed=%+v err=%v\n", res.Added, res.Failed, err)
	if len(res.Added) == 1 {
		sub = res.Added[0].UID
	}
	time.Sleep(2 * time.Second)

	c, stop = ctx()
	lcTree(c, n1, "канал", channel)
	lcTree(c, n1, "трекер", tracker)
	if sub != "" {
		lcTree(c, n1, "поддетектор", sub)
	}
	stop()
	node := channel[:strings.Index(channel[len("hosts/"):], "/")+len("hosts/")]
	c, stop = ctx()
	units, _, _, err := n1.conn.ListUnitsStream(c, []string{node}, 0)
	stop()
	fmt.Printf("\nдети узла %s (err=%v), детекторы:\n", node, err)
	for _, u := range units {
		var lines []string
		for _, child := range u.Children {
			if child.Type == "AVDetector" || child.Type == "AppDataDetector" {
				lines = append(lines, fmt.Sprintf("  %s %s %q detector=%v traits=%v", child.Type, child.UID, child.DisplayName, child.Properties["detector"], child.Traits))
			}
		}
		sort.Strings(lines)
		fmt.Println(strings.Join(lines, "\n"))
	}

	// Удаление одного трекера: уходит ли поддетектор вместе с ним.
	c, stop = ctx()
	out, err := n1.conn.Remove(c, []ngp.UnitRemove{{UID: tracker, Type: "AVDetector"}})
	stop()
	fmt.Printf("\nудаление трекера: failed=%+v err=%v\n", out.Failed, err)
	time.Sleep(2 * time.Second)
	if sub != "" {
		c, stop = ctx()
		units, missing, _, err := n1.conn.ListUnitsStream(c, []string{sub}, 0)
		stop()
		fmt.Printf("поддетектор после удаления трекера: найдено=%d нет=%v err=%v\n", len(units), missing, err)
		if len(units) == 0 {
			sub = ""
		}
	}
	c, stop = ctx()
	units, missing, _, err := n1.conn.ListUnitsStream(c, []string{tracker}, 0)
	stop()
	fmt.Printf("трекер после удаления: найдено=%d нет=%v err=%v\n", len(units), missing, err)
}

func lcTree(ctx context.Context, n *r2Node, label, uid string) {
	units, missing, _, err := n.conn.ListUnitsStream(ctx, []string{uid}, 5)
	fmt.Printf("\n%s %s: нет=%v err=%v\n", label, uid, missing, err)
	for _, u := range units {
		fmt.Printf("  %s %s %q access_point=%s status=%s etag=%s\n  props=%v\n  traits=%v\n", u.Type, u.UID, u.DisplayName, u.AccessPoint, u.Status, u.ConfigETag, u.Properties, u.Traits)
		for _, child := range u.Children {
			fmt.Printf("    ребёнок %s %s %q detector=%v\n", child.Type, child.UID, child.DisplayName, child.Properties["detector"])
		}
	}
}

func lcFactory(ctx context.Context, n *r2Node, uid, unitType, prop string) {
	cfg := configpb.NewConfigurationServiceClient(n.cc)
	stream, err := cfg.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{
		UnitUids: []string{uid}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY),
	})
	if err != nil {
		fmt.Printf("factory %s: %v\n", uid, err)
		return
	}
	for {
		resp, err := stream.Recv()
		if err != nil {
			if err != io.EOF {
				fmt.Printf("factory %s: %v\n", uid, err)
			}
			return
		}
		for _, unit := range resp.GetUnits() {
			for _, f := range unit.GetFactory() {
				if f.GetType() != unitType {
					continue
				}
				fmt.Printf("\n== factory %s у %s\n", f.GetType(), unit.GetUid())
				for _, p := range f.GetProperties() {
					if prop != "" && p.GetId() != prop {
						continue
					}
					fmt.Printf("  %s %s\n", p.GetId(), z1JSON(p))
					for _, item := range p.GetEnumConstraint().GetItems() {
						fmt.Printf("    %q — %q\n", item.GetValueString(), item.GetName())
					}
				}
			}
		}
	}
}
