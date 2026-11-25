package main

// Волна Ч2 плана docs/plans/С-проверки-на-стенде.md: снимок ответов чтения NGP с временами.
// Только чтение. Ответы пишутся как есть в каталог -dump (под .run/, вне git): в них могут быть
// пароли камер и томов. Разбор и печать без паролей — docs/dev-notes/работа/stand_ch2_read.py.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
)

type dumper struct {
	dir  string
	node string
	meta map[string]any
}

// save пишет ответы (один или пакеты потока) и время запроса.
func (d *dumper) save(key string, msgs []proto.Message, took time.Duration, err error) {
	var parts []json.RawMessage
	for _, m := range msgs {
		b, _ := protojson.MarshalOptions{EmitUnpopulated: false}.Marshal(m)
		parts = append(parts, b)
	}
	rec := map[string]any{"node": d.node, "ms": float64(took.Microseconds()) / 1000, "packets": parts}
	if err != nil {
		rec["error"] = err.Error()
	}
	b, _ := json.MarshalIndent(rec, "", " ")
	if werr := os.WriteFile(filepath.Join(d.dir, d.node+"."+key+".json"), b, 0o600); werr != nil {
		fail("запись %s: %v", key, werr)
	}
	fmt.Printf("%s %-34s %8.1f мс пакетов %d ошибка=%v\n", d.node, key, float64(took.Microseconds())/1000, len(msgs), err)
}

func collect[T any, PT interface {
	*T
	proto.Message
}](s grpc.ServerStreamingClient[T], err error) ([]proto.Message, error) {
	if err != nil {
		return nil, err
	}
	var out []proto.Message
	for {
		m, rerr := s.Recv()
		if errors.Is(rerr, io.EOF) {
			return out, nil
		}
		if rerr != nil {
			return out, rerr
		}
		out = append(out, PT(m))
	}
}

func (d *dumper) units(ctx context.Context, cfg configpb.ConfigurationServiceClient, key string, uids []string, mask int32) *configpb.ListUnitsResponse {
	t := time.Now()
	r, err := cfg.ListUnits(ctx, &configpb.ListUnitsRequest{UnitUids: uids, DisplayMode: mask})
	d.save(key, []proto.Message{r}, time.Since(t), err)
	return r
}

func (d *dumper) unitsStream(ctx context.Context, cfg configpb.ConfigurationServiceClient, key string, uids []string, mask int32) {
	t := time.Now()
	msgs, err := collect(cfg.ListUnitsStream(ctx, &configpb.ListUnitsStreamRequest{UnitUids: uids, DisplayMode: mask, PortionSize: 50}))
	d.save(key, msgs, time.Since(t), err)
}

func (d *dumper) cameras(ctx context.Context, dom domainpb.DomainServiceClient, key string, req *domainpb.ListCamerasRequest) []proto.Message {
	t := time.Now()
	msgs, err := collect(dom.ListCameras(ctx, req))
	d.save(key, msgs, time.Since(t), err)
	return msgs
}

// findUID ищет в ответе первый объект нужного типа (обход детей).
func findUID(units []*configpb.UnitDescriptor, typ string) string {
	for _, u := range units {
		if u.GetType() == typ {
			return u.GetUid()
		}
		if s := findUID(u.GetUnits(), typ); s != "" {
			return s
		}
	}
	return ""
}

// probeDump снимает ответы волны Ч2 на узле. Узел, устройство и канал — из desired.json стенда.
func probeDump(ctx context.Context, cc *grpc.ClientConn, node, dir string) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail("каталог: %v", err)
	}
	d := &dumper{dir: dir, node: node}
	cfg := configpb.NewConfigurationServiceClient(cc)
	dom := domainpb.NewDomainServiceClient(cc)
	fmt.Printf("== Ч2: снимок чтения через %s в %s\n", node, dir)

	// П0-4, П0-12: корень при разных масках.
	d.units(ctx, cfg, "lu_empty_m0", nil, 0)
	d.units(ctx, cfg, "lu_empty_m7", nil, 7)
	// П0-13, П1-7, П1-14, П1-15, П1-20, П0-1: дети узлов; П1-18 — свободный узел; П0-10 — нет такого узла.
	n1 := d.units(ctx, cfg, "lu_node1_m5", []string{"hosts/Node1"}, 5)
	d.units(ctx, cfg, "lu_node2_m5", []string{"hosts/Node2"}, 5)
	d.units(ctx, cfg, "lu_node3_m5", []string{"hosts/Node3"}, 5)
	d.units(ctx, cfg, "lu_nonexist", []string{"hosts/NoSuchNode/DeviceIpint.1"}, 5)
	d.units(ctx, cfg, "lu_nonexist_dev", []string{"hosts/Node1/DeviceIpint.999"}, 5)
	// П11-11, П2-1: устройство по uid.
	d.units(ctx, cfg, "lu_dev1_m1", []string{"hosts/Node1/DeviceIpint.1"}, 1)
	d.units(ctx, cfg, "lu_dev1_m5", []string{"hosts/Node1/DeviceIpint.1"}, 5)
	// П2-2: канал с диапазонами и без, по пять раз.
	ch := "hosts/Node1/DeviceIpint.1/VideoChannel.0"
	for i := range 5 {
		d.units(ctx, cfg, fmt.Sprintf("lu_ch_m5_%d", i), []string{ch}, 5)
		d.units(ctx, cfg, fmt.Sprintf("lu_ch_m7_%d", i), []string{ch}, 7)
	}
	// П1-17: прямой uid точки доступа и привязки архива.
	d.units(ctx, cfg, "lu_ap", []string{"hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"}, 5)
	if ac := findUID(n1.GetUnits(), "ArchiveContext"); ac != "" {
		d.meta = map[string]any{"archiveContext": ac}
		d.units(ctx, cfg, "lu_archivecontext", []string{ac}, 5)
	} else {
		fmt.Println("ArchiveContext среди детей Node1 не найден")
	}
	// Д11-8, С-8: домен целиком так, как строит индекс (корень, затем узлы домена).
	for i := range 3 {
		d.unitsStream(ctx, cfg, fmt.Sprintf("lus_root_%d", i), []string{"root"}, 5)
		d.unitsStream(ctx, cfg, fmt.Sprintf("lus_nodes_%d", i), []string{"hosts/Node1", "hosts/Node2"}, 5)
	}
	// П1-1: группы.
	gm := groupspb.NewGroupManagerClient(cc)
	t := time.Now()
	g, err := gm.ListGroups(ctx, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
	d.save("groups_default", []proto.Message{g}, time.Since(t), err)
	t = time.Now()
	gt, err := gm.ListGroups(ctx, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_TREE})
	d.save("groups_tree", []proto.Message{gt}, time.Since(t), err)
	// П1-2, П1-13, П2-6, П2-7: камеры целиком; П1-3: страницы по одной.
	all := d.cameras(ctx, dom, "lc_full", &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageSize: 1000})
	token := ""
	for i := 0; i < 20; i++ {
		msgs := d.cameras(ctx, dom, fmt.Sprintf("lc_p1_%02d", i), &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageSize: 1, PageToken: token})
		token = ""
		for _, m := range msgs {
			if nt := m.(*domainpb.ListCamerasResponse).GetNextPageToken(); nt != "" {
				token = nt
			}
		}
		if token == "" {
			break
		}
	}
	for _, grp := range g.GetGroups() {
		if grp.GetGroupId() != "" {
			d.cameras(ctx, dom, "lc_group_"+grp.GetGroupId(), &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, GroupIds: []string{grp.GetGroupId()}})
		}
	}
	// П11-12: BatchGetCameras по точкам доступа камер.
	var items []*domainpb.ResourceLocator
	for _, m := range all {
		for _, c := range m.(*domainpb.ListCamerasResponse).GetItems() {
			items = append(items, &domainpb.ResourceLocator{AccessPoint: c.GetAccessPoint()})
		}
	}
	t = time.Now()
	bmsgs, err := collect(dom.BatchGetCameras(ctx, &domainpb.BatchGetCamerasRequest{Items: items}))
	d.save("bgc_full", bmsgs, time.Since(t), err)
	// П1-21, П2-4, П1-14: узлы.
	t = time.Now()
	en, err := domainpb.NewDomainManagerClient(cc).EnumerateNodes(ctx, &domainpb.EnumerateNodesRequest{})
	d.save("enumerate_nodes", []proto.Message{en}, time.Since(t), err)
	// Ч3, П-БД-15: верхнее устройство потоком против ребёнка узла (lus_nodes_*).
	d.unitsStream(ctx, cfg, "lus_dev1", []string{"hosts/Node1/DeviceIpint.1"}, 5)
	// Ч3, П-БД-6, П1-5: хранилища — ListArchives, чтение по точке доступа и по uid.
	t = time.Now()
	arch, err := collect(dom.ListArchives(ctx, &domainpb.ListArchivesRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageSize: 100}))
	d.save("la_full", arch, time.Since(t), err)
	for _, m := range arch {
		for _, a := range m.(*domainpb.ListArchivesResponse).GetItems() {
			ap := a.GetAccessPoint()
			t = time.Now()
			msgs, err := collect(cfg.ListUnitsByAccessPointsStream(ctx, &configpb.ListUnitsByAccessPointsStreamRequest{AccessPoints: []string{ap}, PortionSize: 5, DisplayMode: 5}))
			d.save("luap_"+safeKey(ap), msgs, time.Since(t), err)
		}
	}
	for _, st := range []string{"hosts/Node1/MultimediaStorage.AliceBlue", "hosts/Node1/MultimediaStorage.AntiqueWhite", "hosts/Node1/DeviceIpint.1/EmbeddedStorage.0"} {
		d.unitsStream(ctx, cfg, "lus_"+safeKey(st), []string{st}, 5)
	}
	if d.meta != nil {
		b, _ := json.Marshal(d.meta)
		_ = os.WriteFile(filepath.Join(dir, node+".meta.json"), b, 0o600)
	}
}

// safeKey делает из uid или точки доступа часть имени файла.
func safeKey(s string) string {
	return strings.NewReplacer("/", "_", ":", "_", ".", "-").Replace(s)
}
