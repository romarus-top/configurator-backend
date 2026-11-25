package main

// Волна З2 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): многоканальное устройство.
// Фаза multi пробы -z1 (`-z1-phases multi`). Строки: П1-12, П2-8, П11-13, П-С-11.
// Только пробные объекты: устройство «Virtual IP server» (4 канала) под Node1, детектор, членство в папках A и B
// из tests/stand/desired.json и привязка к AliceBlue. Уборка — общая cleanup пробы З1.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

func z2Channels(dev string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = z1AP(dev, i)
	}
	return out
}

// etags — config_etag устройства и каждого канала через ListUnitsStream их uid (дети в дереве stripped, З1-5).
func (z *z1Probe) etags(n *m1Node, label, dev string) map[string]string {
	out := map[string]string{}
	us, _ := z.tree(n, label+" устройство", []string{dev}, z1Mask5)
	d := z1Find(us, dev)
	if d == nil {
		return out
	}
	out[dev] = d.GetConfigEtag()
	var chs []string
	for _, c := range d.GetUnits() {
		if c.GetType() == "VideoChannel" {
			chs = append(chs, c.GetUid())
		}
	}
	cu, _ := z.tree(n, label+" каналы", chs, z1Mask5)
	for _, c := range cu {
		out[c.GetUid()] = c.GetConfigEtag()
		for _, id := range []string{"user", "password", "address", "display_name"} {
			if v, ok := z1PropStr(c, id); ok {
				if id == "password" {
					v = fmt.Sprintf("<%d символов>", len(v))
				}
				z.say("%s: канал %s сам несёт свойство %s=%q", label, c.GetUid(), id, v)
			}
		}
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, k+"="+out[k])
	}
	z.say("%s: config_etag %s", label, strings.Join(parts, " "))
	return out
}

// byAP — ListUnitsByAccessPointsStream по точкам каналов: uid, тип, config_etag и user/password ответа (П2-8, П11-13).
func (z *z1Probe) byAP(n *m1Node, label string, aps []string) {
	for _, ap := range aps {
		c, cancel := n.ctx()
		us, nf, unr, err := n.conn.ListUnitsByAccessPointsStream(c, []string{ap}, z1Mask5)
		cancel()
		var desc []string
		for _, u := range us {
			_, hasUser := u.Properties["user"]
			desc = append(desc, fmt.Sprintf("%s [%s] ap=%q etag=%s user=%v (есть=%v) secrets=%v", u.UID, u.Type, u.AccessPoint, u.ConfigETag, u.Properties["user"], hasUser, u.SecretsSet))
		}
		z.j.write(map[string]any{"kind": "by_ap", "stream": "R", "node": n.name, "label": label, "ap": ap, "units": desc, "not_found": nf, "unreachable": unr, "err": fmt.Sprint(err)})
		z.say("%s: ListUnitsByAccessPoints %s → %v not_found=%v unreachable=%v err=%v", label, ap, desc, nf, unr, err)
	}
}

func (z *z1Probe) camsLine(n *m1Node, label string, aps []string) map[string][]string {
	out := map[string][]string{}
	for _, cam := range z.cams(n, label, aps...) {
		out[cam.GetAccessPoint()] = cam.GetGroupIds()
		var dets []string
		for _, d := range cam.GetDetectors() {
			dets = append(dets, d.GetAccessPoint())
		}
		var vs []string
		for _, s := range cam.GetVideoStreams() {
			vs = append(vs, s.GetStreamAcessPoint())
		}
		z.say("%s: камера %s display_id=%q display_name=%q ip=%q группы %v потоки %v детекторы %v привязок %d",
			label, cam.GetAccessPoint(), cam.GetDisplayId(), cam.GetDisplayName(), cam.GetIpAddress(), cam.GetGroupIds(), vs, dets, len(cam.GetArchiveBindings()))
	}
	return out
}

func (z *z1Probe) folderCams(n *m1Node, label string, folders []string, prefix string) {
	for _, g := range folders {
		c, cancel := n.ctx()
		cs, err := n.conn.ListCamerasByGroups(c, []string{g}, 100)
		cancel()
		var aps []string
		for _, cam := range cs {
			if strings.HasPrefix(cam.AccessPoint, prefix) {
				aps = append(aps, cam.AccessPoint)
			}
		}
		z.say("%s: папка %s — камеры устройства %v err=%v", label, g, aps, err)
	}
}

// phaseMulti — П1-12, П2-8, П11-13, П-С-11.
func (z *z1Probe) phaseMulti(tag string, folders []string, gap time.Duration) {
	fA, fB := folders[0], folders[1]
	props := z1Virtual("З2 M "+tag, map[string]any{"model": "Virtual IP server", "archiveBinding": z1StA, "recordingMode": "always", "password": z1Secret})
	m := z.add(z.n1, "M Virtual IP server, always, AliceBlue", "hosts/Node1", "Node", "DeviceIpint", props)
	if m == "" {
		z.say("З2: устройство не создано, фаза прервана")
		return
	}
	d := z.devSummary(z.n1, "M сразу", m)
	nch := 0
	if d != nil {
		for _, c := range d.GetUnits() {
			if c.GetType() == "VideoChannel" {
				nch++
			}
		}
	}
	z.say("П2-8: каналов VideoChannel у M — %d", nch)
	if nch == 0 {
		nch = 4
	}
	aps := z2Channels(m, nch)
	// П2-8: свой access_point у каждой камеры в BatchGetCameras и ListCameras; свой ответ ListUnitsByAccessPoints.
	z.camsLine(z.n1, "П2-8 BatchGetCameras", aps)
	for _, cam := range z.listCams(z.n1, "П2-8 ListCameras", m+"/") {
		z.say("П2-8 ListCameras: %s display_id=%q display_name=%q", cam.GetAccessPoint(), cam.GetDisplayId(), cam.GetDisplayName())
	}
	z.byAP(z.n1, "П2-8", aps)
	z.ctxRead(z.n1, "П2-8 привязки каналов", z1StA, m+"/")

	// П1-12: у каждого канала свои group_ids.
	z.do(z.n1, "канал 0 → папка A", func(c context.Context) (any, error) { return z.n1.conn.SetMembership(c, aps[0], []string{fA}, nil) })
	z.do(z.n1, "канал 1 → папка B", func(c context.Context) (any, error) { return z.n1.conn.SetMembership(c, aps[1], []string{fB}, nil) })
	z.do(z.n1, "канал 2 → папки A и B", func(c context.Context) (any, error) { return z.n1.conn.SetMembership(c, aps[2], []string{fA, fB}, nil) })
	time.Sleep(gap)
	z.camsLine(z.n1, "П1-12 после членства", aps)
	z.camsLine(z.n2, "П1-12 через Node2", aps)
	z.folderCams(z.n1, "П1-12", folders[:2], m+"/")

	// П11-13: общие user/password и один config_etag пакета.
	e0 := z.etags(z.n1, "П11-13 до правки", m)
	z.byAP(z.n1, "П11-13 до правки", aps[:2])
	z.change(z.n1, "П11-13 правка устройства: user", m, "DeviceIpint", map[string]any{"user": "z2user"})
	e1 := z.etags(z.n1, "П11-13 после правки user", m)
	z.byAP(z.n1, "П11-13 после правки user", aps[:2])
	z.change(z.n1, "П11-13 правка устройства: password", m, "DeviceIpint", map[string]any{"password": z1Secret + "-2"})
	e2 := z.etags(z.n1, "П11-13 после правки password", m)
	z.change(z.n1, "П11-13 правка канала 1: display_name", m+"/VideoChannel.1", "VideoChannel", map[string]any{"display_name": "З2 канал 1 " + tag})
	e3 := z.etags(z.n1, "П11-13 после правки канала 1", m)
	diff := func(a, b map[string]string) []string {
		var out []string
		for k, v := range b {
			if a[k] != v {
				out = append(out, k)
			}
		}
		sort.Strings(out)
		return out
	}
	z.say("П11-13: правка user сменила config_etag у %v", diff(e0, e1))
	z.say("П11-13: правка password сменила config_etag у %v", diff(e1, e2))
	z.say("П11-13: правка канала 1 сменила config_etag у %v", diff(e2, e3))
	z.camsLine(z.n1, "П11-13 камеры после правок", aps[:2])

	// П-С-11: детектор, две папки, привязка; удаление и пересоздание.
	det := z.add(z.n1, "детектор MotionDetection на канале 0", m+"/VideoChannel.0", "VideoChannel", "AVDetector",
		map[string]any{"detector": "MotionDetection", "display_name": "З2 детектор M"})
	z.do(z.n1, "канал 0 → ещё и папка B", func(c context.Context) (any, error) { return z.n1.conn.SetMembership(c, aps[0], []string{fB}, nil) })
	time.Sleep(gap)
	before := z.devSummary(z.n1, "П-С-11 до удаления", m)
	oldID := ""
	if before != nil {
		oldID, _ = z1PropStr(before, "display_id")
		for _, c := range before.GetUnits() {
			if c.GetType() == "VideoChannel" {
				cu, _ := z.tree(z.n1, "П-С-11 до удаления "+c.GetUid(), []string{c.GetUid()}, z1Mask5)
				if cd := z1Find(cu, c.GetUid()); cd != nil {
					for _, line := range z1Children(cd, 1) {
						z.say("П-С-11 до удаления %s: %s", c.GetUid(), line)
					}
				}
			}
		}
	}
	z.camsLine(z.n1, "П-С-11 до удаления", aps)
	z.folderCams(z.n1, "П-С-11 до удаления", folders[:2], m+"/")
	z.ctxRead(z.n1, "П-С-11 привязки до удаления", z1StA, m+"/")
	z.say("П-С-11: детектор %s, display_id устройства %q", det, oldID)

	r := z.remove(z.n1, "П-С-11 удалить M", [2]string{m, "DeviceIpint"})
	z.say("П-С-11: удаление — added_macros %v, removed_macros %v, failed %d", r.GetAddedMacros(), r.GetRemovedMacros(), len(r.GetFailed()))
	time.Sleep(gap)
	_, nf := z.tree(z.n1, "П-С-11 после удаления", []string{m, det}, 0)
	z.say("П-С-11: после удаления not_found=%v", nf)
	z.camsLine(z.n1, "П-С-11 после удаления", aps)
	z.folderCams(z.n1, "П-С-11 после удаления", folders[:2], m+"/")
	z.ctxRead(z.n1, "П-С-11 привязки после удаления", z1StA, m+"/")
	for _, ap := range aps[:3] {
		c, cancel := z.n1.ctx()
		gids, err := z.n1.conn.GroupIDs(c, ap)
		cancel()
		z.say("П-С-11: группы удалённой камеры %s: %v err=%v", ap, gids, err)
	}

	// Пересоздание с прежним display_id; детектор и папки заново.
	rprops := z1Virtual("З2 M "+tag, map[string]any{"model": "Virtual IP server", "archiveBinding": z1StA, "recordingMode": "always", "password": z1Secret})
	if oldID != "" {
		rprops["display_id"] = oldID
	}
	m2 := z.add(z.n1, "П-С-11 пересоздать M", "hosts/Node1", "Node", "DeviceIpint", rprops)
	z.say("П-С-11: прежний uid %s, новый %s", m, m2)
	if m2 == "" {
		return
	}
	aps2 := z2Channels(m2, nch)
	z.devSummary(z.n1, "П-С-11 пересозданный сразу", m2)
	z.camsLine(z.n1, "П-С-11 пересозданный до папок", aps2)
	z.folderCams(z.n1, "П-С-11 пересозданный до папок", folders[:2], m2+"/")
	det2 := z.add(z.n1, "детектор на пересозданном канале 0", m2+"/VideoChannel.0", "VideoChannel", "AVDetector",
		map[string]any{"detector": "MotionDetection", "display_name": "З2 детектор M"})
	z.say("П-С-11: детектор прежний %s, новый %s", det, det2)
	z.do(z.n1, "пересозданный канал 0 → папки A и B", func(c context.Context) (any, error) {
		return z.n1.conn.SetMembership(c, aps2[0], []string{fA, fB}, nil)
	})
	time.Sleep(gap)
	z.camsLine(z.n1, "П-С-11 пересозданный после папок", aps2)
	z.folderCams(z.n1, "П-С-11 пересозданный после папок", folders[:2], m2+"/")
	z.ctxRead(z.n1, "П-С-11 привязки пересозданного", z1StA, m2+"/")
	z.byAP(z.n1, "П-С-11 пересозданный", aps2[:1])
	time.Sleep(gap)
}
