package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/extid"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

// phaseVolI — приёмка волны Т1и на стенде (ЗАПИСЬ): тома создаёт код бакенда (ngp.VolumeProps),
// читает индекс бакенда (index.Load, index.Build). Проверяет Т1-1 (вложенный путь принят NGP)
// и Т1-2 (диски сервера — корни узла; disk, mode, dir, file тома выводятся из пути).
// Уборка — фаза volrm: хранилища T1*, файлы t1-*.
func (z *z1Probe) phaseVolI(tag string, gap time.Duration) {
	c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), z.n1.tok()), 5*time.Minute)
	defer cancel()

	for _, node := range []string{"Node1", "Node2"} {
		roots, err := z.n1.conn.ListRoots(c, node)
		if err != nil {
			z.say("Т1-2 корни %s: ошибка %v", node, err)
			continue
		}
		var all, usable []string
		for _, r := range roots {
			all = append(all, r.Path+"="+r.Type+"/"+r.Permissions)
		}
		for _, d := range index.UsableDisks(roots) {
			usable = append(usable, d.Path+"="+d.Type)
		}
		z.say("Т1-2 корни %s: все %v; для архива %v", node, all, usable)
	}

	sb := z.add(z.n1, "Т1и SB block Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1ib" + tag, "display_name": "Т1и block " + tag, "storage_type": "block"})
	so := z.add(z.n1, "Т1и SO object Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1io" + tag, "display_name": "Т1и object " + tag, "storage_type": "object"})
	if sb == "" || so == "" {
		return
	}
	file := "/mnt/diskd/t1-i" + tag + ".afs"
	dir := "/mnt/diskf/t1-i" + tag
	for _, v := range []struct{ label, storage, typ, path string }{
		{"Т1-1 block file через ngp.VolumeProps", sb, "block", file},
		{"Т1-1 object dir через ngp.VolumeProps", so, "object", dir},
	} {
		uid, res, err := z.n1.conn.AddVolume(c, v.storage, ngp.VolumeProps(v.typ, v.path, 1<<30))
		z.say("%s: uid=%q failed=%+v err=%v", v.label, uid, res.Failed, err)
	}
	time.Sleep(gap)
	z.t1Files("файлы после Т1и")

	snapshot, err := index.Load(c, z.n1.conn)
	if err != nil {
		z.say("index.Load: %v", err)
		return
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		z.say("index.Build: %v", err)
		return
	}
	for _, node := range snapshot.Nodes {
		if entry, err := idx.Get(extid.FromNGP(node.UID)); err == nil {
			z.say("Т1-2 disks[] сервера %s: %+v", node.UID, index.DisksOf(entry))
		}
	}
	for _, v := range snapshot.Volumes {
		if !strings.Contains(v.StorageUID, "MultimediaStorage.T1i") {
			continue
		}
		entry, err := idx.Get(extid.FromNGP(v.UID))
		if err != nil {
			z.say("том %s нет в индексе: %v", v.UID, err)
			continue
		}
		p := entry.Properties
		z.say("Т1-2 том %s: disk=%v mode=%v dir=%v file=%v volume_id=%v", v.UID, p["disk"], p["mode"], p["dir"], p["file"], p["volume_id"])
	}
}

// probeVolRead — только чтение, находка Т1и-2: индекс бакенда (index.Load, index.Build) по узлу
// печатает у томов disk, mode, dir, file и наличие секретов. Значения секретов не печатаются.
func probeVolRead(nodes, creds map[string]string, node string) {
	addr := nodes["STAND_NODE_"+strings.ToUpper(node)+"_ADDR"]
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	if addr == "" {
		fail("узла %s нет в deploy/stand-nodes.env", node)
	}
	conn, err := ngp.Dial(ngp.Config{Addr: addr, ServerName: node, CAFile: ca, CallTimeout: 60 * time.Second})
	if err != nil {
		fail("ngp.Dial: %v", err)
	}
	defer conn.Close()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	session, err := conn.Authenticate(c, creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if err != nil {
		fail("вход: %v", err)
	}
	c = ngp.WithToken(c, session.Token)
	// ADR-005, правка Т1и: длительность одного ListDirectory корня узла (20 вызовов на узел).
	for _, target := range []string{"Node1", "Node2"} {
		var took []time.Duration
		for range 20 {
			t0 := time.Now()
			if _, err := conn.ListRoots(c, target); err != nil {
				fmt.Printf("ListRoots %s: %v\n", target, err)
				break
			}
			took = append(took, time.Since(t0))
		}
		if len(took) > 0 {
			sort.Slice(took, func(i, j int) bool { return took[i] < took[j] })
			fmt.Printf("ListRoots %s через %s: вызовов %d, медиана %v, максимум %v\n", target, node, len(took), took[len(took)/2], took[len(took)-1])
		}
	}
	snapshot, err := index.Load(c, conn)
	if err != nil {
		fail("index.Load: %v", err)
	}
	idx, err := index.Build(snapshot)
	if err != nil {
		fail("index.Build: %v", err)
	}
	for _, v := range snapshot.Volumes {
		entry, err := idx.Get(extid.FromNGP(v.UID))
		if err != nil {
			continue
		}
		p := entry.Properties
		_, aes := p["aes_key_hex"]
		fmt.Printf("том %s: disk=%v mode=%v dir=%v file=%v login_задан=%v secrets=%v aes_key_hex_в_свойствах=%v\n",
			v.UID, p["disk"], p["mode"], p["dir"], p["file"], p["login"] != nil, entry.Secrets, aes)
	}
}
