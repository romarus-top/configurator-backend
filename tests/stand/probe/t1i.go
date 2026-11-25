package main

import (
	"context"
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
