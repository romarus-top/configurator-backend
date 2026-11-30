package main

// Волна 0 этапа 1.3б (задача S0 плана docs/plans/1.3б-новые-возможности.md): фазы пробы -z1.
//
//   - grpmove — П-С-46 (Н-102): перенос папки ChangeGroups.changed_groups_info. Группы G13б* под корнем домена:
//     P с подпапками S1, S2 и камерой 1 в P и S1, цель T. Перенос P в T, в корень пустым parent,
//     под потомка S1, под себя, под несуществующий GUID; обратный перенос. Коды gRPC — сырым клиентом.
//     События типа 80 и 45 пишет общий журнал PullEvents пробы (Z1 — Node1, Z2 — Node2). Группы удаляются.
//   - iss — П-С-48 (Н-104): JWT iss после входа и RenewSession2 через Node1 и Node2; только чтение.
//   - space — П-С-49, П-С-56 (Н-105, Н-112): GetSpace против statfs, ошибки пути; логический и
//     физический размер block- и object-тома до и после создания и после записи камеры 2;
//     тома больше свободного места. Хранилища T3b*, файлы t3-b*; уборка — volrm.
//   - volro — П-С-50 (Н-106): readonly block- и object-тома во время записи камеры 2: ChangeConfig,
//     ListUnitsStream, GetVolumesState, GetHistory2; снятие флага. Уборка — volrm.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc/status"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	groupspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/groups"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const p13bCam1 = "hosts/Node1/DeviceIpint.1/SourceEndpoint.video:0:0"

// grpcText — код и сообщение gRPC; nil — «OK».
func grpcText(err error) string {
	if err == nil {
		return "OK"
	}
	st := status.Convert(err)
	return fmt.Sprintf("%v %q", st.Code(), st.Message())
}

// moveGroup — сырой ChangeGroups.changed_groups_info; печатает код gRPC и время.
func (z *z1Probe) moveGroup(n *m1Node, label, id, name, parent string) error {
	var callErr error
	z.do(n, label, func(c context.Context) (any, error) {
		t0 := time.Now()
		_, err := groupspb.NewGroupManagerClient(n.cc).ChangeGroups(c, &groupspb.ChangeGroupsRequest{
			ChangedGroupsInfo: []*groupspb.Group{{GroupId: id, Name: name, Parent: parent}}})
		callErr = err
		return fmt.Sprintf("gRPC %s за %d мс", grpcText(err), time.Since(t0).Milliseconds()), nil
	})
	return callErr
}

// groupState — родители групп ids и группы камеры 1 через оба узла.
func (z *z1Probe) groupState(label string, names map[string]string, ids ...string) {
	for _, n := range []*m1Node{z.n1, z.n2} {
		c, cancel := n.ctx()
		gl, err := groupspb.NewGroupManagerClient(n.cc).ListGroups(c, &groupspb.ListGroupsRequest{View: groupspb.EViewMode_VIEW_MODE_DEFAULT})
		var rows []string
		if err != nil {
			rows = append(rows, "ListGroups "+grpcText(err))
		}
		byID := map[string]*groupspb.Group{}
		for _, g := range gl.GetGroups() {
			byID[g.GetGroupId()] = g
		}
		for _, id := range ids {
			g, ok := byID[id]
			if !ok {
				rows = append(rows, names[id]+"=нет")
				continue
			}
			p := g.GetParent()
			if pn, ok := names[p]; ok {
				p = pn
			} else if p == "" {
				p = `""`
			}
			rows = append(rows, fmt.Sprintf("%s(%q)→%s", names[id], g.GetName(), p))
		}
		gids, err := n.conn.GroupIDs(c, p13bCam1)
		cancel()
		var cg []string
		for _, g := range gids {
			if nm, ok := names[g]; ok {
				cg = append(cg, nm)
			}
		}
		z.say("%s [%s]: %s; камера 1 в %v (ошибка %v)", label, n.name, strings.Join(rows, ", "), cg, err)
	}
}

// phaseGroupMove — П-С-46.
func (z *z1Probe) phaseGroupMove(root string, gap time.Duration) {
	p, s1, s2, t := m1UUID(), m1UUID(), m1UUID(), m1UUID()
	missing := m1UUID()
	names := map[string]string{p: "P", s1: "S1", s2: "S2", t: "T", root: "корень", missing: "нет-GUID"}
	n1 := z.n1
	z.do(n1, "создать P, T под корнем; S1, S2 под P", func(c context.Context) (any, error) {
		return nil, n1.conn.ChangeGroups(c, []ngp.Group{
			{UID: p, Name: "G13б P", ParentID: root}, {UID: t, Name: "G13б T", ParentID: root},
			{UID: s1, Name: "G13б S1", ParentID: p}, {UID: s2, Name: "G13б S2", ParentID: p}}, nil)
	})
	z.do(n1, "камера 1 в P и S1", func(c context.Context) (any, error) {
		return n1.conn.SetMembership(c, p13bCam1, []string{p, s1}, nil)
	})
	time.Sleep(gap)
	z.groupState("исходно", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P в T", p, "G13б P", t)
	time.Sleep(gap)
	z.groupState("после переноса P→T", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P в корень пустым parent", p, "G13б P", "")
	time.Sleep(gap)
	z.groupState("после переноса P→\"\"", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P в T повторно", p, "G13б P", t)
	time.Sleep(gap)
	z.moveGroup(n1, "П-С-46 перенос P в корень явным GUID корня", p, "G13б P", root)
	time.Sleep(gap)
	z.groupState("после переноса P→корень (GUID)", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P под потомка S1 (цикл)", p, "G13б P", s1)
	time.Sleep(gap)
	z.groupState("после попытки цикла", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P под себя", p, "G13б P", p)
	time.Sleep(gap)
	z.moveGroup(n1, "П-С-46 перенос P под несуществующий GUID", p, "G13б P", missing)
	time.Sleep(gap)
	z.groupState("после попыток под себя и несуществующего", names, p, s1, s2, t)

	z.moveGroup(n1, "П-С-46 перенос P с пустым name в T", p, "", t)
	time.Sleep(gap)
	z.groupState("после переноса с пустым name", names, p, s1, s2, t)
	z.moveGroup(n1, "П-С-46 обратный перенос (откат) в корень с прежним name", p, "G13б P", root)
	time.Sleep(gap)

	z.moveGroup(z.n2, "П-С-46 перенос P в T через Node2", p, "G13б P", t)
	time.Sleep(gap)
	z.groupState("после переноса через Node2", names, p, s1, s2, t)
	z.moveGroup(z.n2, "П-С-46 обратный перенос через Node2", p, "G13б P", root)
	time.Sleep(gap)
	z.groupState("после обратного переноса", names, p, s1, s2, t)

	z.do(n1, "уборка: камера 1 из P и S1", func(c context.Context) (any, error) {
		return n1.conn.SetMembership(c, p13bCam1, nil, []string{p, s1})
	})
	z.do(n1, "уборка: удалить S1, S2, P, T", func(c context.Context) (any, error) {
		return nil, n1.conn.ChangeGroups(c, nil, []ngp.Group{{UID: s1}, {UID: s2}, {UID: p}, {UID: t}})
	})
	time.Sleep(gap)
	z.groupState("после уборки", names, p, s1, s2, t)
}

// phaseIssuer — П-С-48: iss токенов входа и продления через оба узла.
func (z *z1Probe) phaseIssuer() {
	iss := func(tok string) string {
		cl := jwtClaims(tok)
		if cl == nil {
			return "не JWT"
		}
		return fmt.Sprintf("iss=%v", cl["iss"])
	}
	for _, n := range []*m1Node{z.n1, z.n2} {
		c, cancel := n.ctx()
		ns, err := n.conn.EnumerateNodes(c)
		cancel()
		var names []string
		for _, x := range ns {
			names = append(names, x.Name)
		}
		z.say("iss: EnumerateNodes через %s: %v ошибка %v", n.name, names, err)
	}
	user, pass := z.creds["CONFIGURATOR_DEV_NGP_USER"], z.creds["CONFIGURATOR_DEV_NGP_PASSWORD"]
	renewOn := func(n *m1Node, label, tok string) string {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := authpb.NewAuthenticationServiceClient(n.cc).RenewSession2(ngp.WithToken(c, tok), &authpb.RenewSessionRequest{})
		if err != nil {
			z.say("iss: %s: %s", label, grpcText(err))
			return ""
		}
		z.say("iss: %s: error_code=%v %s", label, r.GetErrorCode(), iss(r.GetTokenValue()))
		return r.GetTokenValue()
	}
	for _, n := range []*m1Node{z.n1, z.n2} {
		other := z.n2
		if n == z.n2 {
			other = z.n1
		}
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		s, err := n.conn.Authenticate(c, user, pass)
		cancel()
		if err != nil {
			z.say("iss: вход через %s: %v", n.name, err)
			continue
		}
		z.say("iss: вход через %s: %s", n.name, iss(s.Token))
		// Старый токен на другом узле до продления: вызов проходит, iss прежний.
		c2, cancel2 := context.WithTimeout(context.Background(), 30*time.Second)
		_, err = domainpb.NewDomainManagerClient(other.cc).EnumerateNodes(ngp.WithToken(c2, s.Token), &domainpb.EnumerateNodesRequest{})
		cancel2()
		z.say("iss: токен %s на %s до продления: EnumerateNodes %s, %s", n.name, other.name, grpcText(err), iss(s.Token))
		t1 := renewOn(n, fmt.Sprintf("продление токена %s через %s", n.name, n.name), s.Token)
		if t1 == "" {
			continue
		}
		t2 := renewOn(other, fmt.Sprintf("продление того же токена через %s", other.name), t1)
		if t2 != "" {
			renewOn(n, fmt.Sprintf("продление токена %s обратно через %s", other.name, n.name), t2)
		}
	}
}

// statfs — свободное и полное место ФС пути глазами ОС (как df): Bavail и Bfree.
func statfs(path string) string {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return "statfs ошибка " + err.Error()
	}
	bs := uint64(s.Bsize)
	return fmt.Sprintf("statfs total=%d avail=%d free=%d", s.Blocks*bs, s.Bavail*bs, s.Bfree*bs)
}

// fileSize — логический размер и физически занятые байты (st_blocks*512) файла или дерева каталога.
func fileSize(path string) string {
	var logical, physical int64
	n := 0
	err := filepath.Walk(path, func(_ string, fi os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		n++
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			physical += st.Blocks * 512
		}
		if !fi.IsDir() {
			logical += fi.Size()
		}
		return nil
	})
	if err != nil || n == 0 {
		return path + " нет"
	}
	return fmt.Sprintf("%s логический=%d физический=%d (объектов %d)", path, logical, physical, n)
}

// space — GetSpace через узел n с node_name; печатает рядом statfs.
func (z *z1Probe) space(n *m1Node, label, node, path string) uint64 {
	c, cancel := n.ctx()
	defer cancel()
	r, err := configpb.NewFileSystemBrowserClient(n.cc).GetSpace(c, &configpb.GetSpaceRequest{NodeName: node, Path: path})
	local := ""
	if strings.HasPrefix(path, "/") {
		local = "; " + statfs(path)
	}
	if err != nil {
		z.say("%s: GetSpace(%q, %q) через %s: gRPC %s%s", label, node, path, n.name, grpcText(err), local)
		return 0
	}
	z.j.write(map[string]any{"kind": "getspace", "stream": "R", "node": n.name, "label": label, "path": path, "resp": z1JSON(r)})
	z.say("%s: GetSpace(%q, %q) через %s: capacity=%d free=%d error=%v %q%s", label, node, path, n.name,
		r.GetSpaceInfo().GetCapacityBytes(), r.GetSpaceInfo().GetFreeBytes(), r.GetError().GetStatus(), r.GetError().GetMessage(), local)
	return r.GetSpaceInfo().GetFreeBytes()
}

// phaseSpace — П-С-49 и П-С-56.
func (z *z1Probe) phaseSpace(tag string, gap time.Duration) {
	for _, d := range []string{"/mnt/diskd", "/mnt/diske", "/mnt/diskf", "/opt/AxxonSoft/AxxonNext/Archive"} {
		z.space(z.n1, "место", "Node1", d)
	}
	z.space(z.n2, "место через Node2 для Node1", "Node1", "/mnt/diske")
	z.space(z.n2, "место через Node2 без node_name", "", "/mnt/diske")
	z.space(z.n1, "место без node_name", "", "/mnt/diske")
	for _, p := range []string{"/mnt/diske/нет-такого", "/etc/hostname", "/mnt/diskd/lost+found", "/root", "", "relative/path"} {
		z.space(z.n1, "ошибка пути", "Node1", p)
	}
	z.space(z.n1, "SMB без учётки", "Node1", `\\192.168.1.138\D`)
	z.space(z.n1, "узел не в домене", "Node3", "/mnt/diske")

	// Block-том 512 МиБ в /mnt/diske.
	fileB := "/mnt/diske/t3-b-" + tag + ".afs"
	sb := z.add(z.n1, "хранилище T3bB block", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T3bBx" + tag, "display_name": "1.3б block " + tag, "storage_type": "block"})
	// Object-том с квотой 1 ГиБ в /mnt/diskf.
	dirO := "/mnt/diskf/t3-bo-" + tag
	so := z.add(z.n1, "хранилище T3bO object", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T3bOx" + tag, "display_name": "1.3б object " + tag, "storage_type": "object"})
	if sb == "" || so == "" {
		return
	}
	time.Sleep(gap)
	z.space(z.n1, "до block-тома", "Node1", "/mnt/diske")
	uidB, res, err := z.n1.conn.AddVolume(z.t2Ctx(), sb, ngp.VolumeProps("block", fileB, t3Size))
	z.say("block-том 512 МиБ uid=%q failed=%+v err=%v", uidB, res.Failed, err)
	z.say("сразу после block-тома: %s", fileSize(fileB))
	z.space(z.n1, "сразу после block-тома", "Node1", "/mnt/diske")
	z.space(z.n2, "сразу после block-тома через Node2", "Node1", "/mnt/diske")
	z.watch(z.n1, "block-том до MOUNTED", sb, 30*time.Second)
	z.say("block-том MOUNTED: %s", fileSize(fileB))
	z.space(z.n1, "block-том MOUNTED", "Node1", "/mnt/diske")

	z.space(z.n1, "до object-тома", "Node1", "/mnt/diskf")
	uidO, res, err := z.n1.conn.AddVolume(z.t2Ctx(), so, ngp.VolumeProps("object", dirO, uint64(1)<<30))
	z.say("object-том 1 ГиБ uid=%q failed=%+v err=%v", uidO, res.Failed, err)
	z.say("сразу после object-тома: %s", fileSize(dirO))
	z.space(z.n1, "сразу после object-тома", "Node1", "/mnt/diskf")
	z.watch(z.n1, "object-том до MOUNTED", so, 40*time.Second)
	z.say("object-том MOUNTED: %s", fileSize(dirO))
	z.space(z.n1, "object-том MOUNTED", "Node1", "/mnt/diskf")
	z.say("ProbeVolume/GetVolumesState: block %s; object %s", t1StateStr(z.states(z.n1, "VS block", sb)), t1StateStr(z.states(z.n1, "VS object", so)))

	// Запись камеры 2 в оба хранилища 60 с.
	cb := z.add(z.n1, "привязка камеры 2 → T3bB", sb, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	co := z.add(z.n1, "привязка камеры 2 → T3bO", so, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	z.say("привязки %q %q", cb, co)
	for i := 1; i <= 3; i++ {
		time.Sleep(30 * time.Second)
		z.say("запись +%d с: %s; %s", 30*i, fileSize(fileB), fileSize(dirO))
		z.space(z.n1, fmt.Sprintf("запись +%d с, block", 30*i), "Node1", "/mnt/diske")
		z.space(z.n1, fmt.Sprintf("запись +%d с, object", 30*i), "Node1", "/mnt/diskf")
		z.space(z.n2, fmt.Sprintf("запись +%d с, object через Node2", 30*i), "Node1", "/mnt/diskf")
	}
	z.recState("запись +90 с, block", sb)
	z.recState("запись +90 с, object", so)
	z.say("состояние томов после записи: block %s; object %s", t1StateStr(z.states(z.n1, "VS block", sb)), t1StateStr(z.states(z.n1, "VS object", so)))

	// Тома больше свободного места: /mnt/diskd около 1,95 ГБ свободно.
	z.space(z.n1, "до больших томов", "Node1", "/mnt/diskd")
	big := uint64(3) << 30
	fileBig := "/mnt/diskd/t3-bbig-" + tag + ".afs"
	z.addVol(z.n1, "П-С-49 block-том 3 ГиБ больше места", sb,
		t1S("volume_type", "block", t1S("path", fileBig)), t1U("volume_size", big), t1B("format", true))
	z.say("после block 3 ГиБ: %s", fileSize(fileBig))
	z.space(z.n1, "после block 3 ГиБ", "Node1", "/mnt/diskd")
	z.watch(z.n1, "block 3 ГиБ до MOUNTED", sb, 30*time.Second)
	dirBig := "/mnt/diskd/t3-bobig-" + tag
	z.addVol(z.n1, "П-С-49 object-том 3 ГиБ больше места", so,
		t1S("volume_type", "object", t1S("label", "t3-bobig-"+tag),
			t1G("connection_params", t1S("schema", "file"), t1S("path", dirBig))),
		t1U("volume_size", big), t1B("format", true))
	z.say("после object 3 ГиБ: %s", fileSize(dirBig))
	z.space(z.n1, "после больших томов", "Node1", "/mnt/diskd")
	z.volDesc(z.n1, "тома T3bB", sb)
	z.volDesc(z.n1, "тома T3bO", so)
}

// volROState — привязка и интервалы записи камеры 2 в хранилище storage, состояние томов, размер файлов.
func (z *z1Probe) volROState(label, storage, path string) {
	z.recState(label, storage)
	z.say("%s: %s", label, fileSize(path))
}

// phaseVolRO — П-С-50.
func (z *z1Probe) phaseVolRO(tag string, gap time.Duration) {
	fileB := "/mnt/diske/t3-brb-" + tag + ".afs"
	dirO := "/mnt/diskf/t3-bro-" + tag
	sb := z.add(z.n1, "хранилище T3bRB block", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T3bRBx" + tag, "display_name": "1.3б ro block " + tag, "storage_type": "block"})
	so := z.add(z.n1, "хранилище T3bRO object", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T3bROx" + tag, "display_name": "1.3б ro object " + tag, "storage_type": "object"})
	if sb == "" || so == "" {
		return
	}
	uidB, res, err := z.n1.conn.AddVolume(z.t2Ctx(), sb, ngp.VolumeProps("block", fileB, t3Size))
	z.say("block-том uid=%q failed=%+v err=%v", uidB, res.Failed, err)
	uidO, res, err := z.n1.conn.AddVolume(z.t2Ctx(), so, ngp.VolumeProps("object", dirO, t3Size))
	z.say("object-том uid=%q failed=%+v err=%v", uidO, res.Failed, err)
	z.watch(z.n1, "block до MOUNTED", sb, 30*time.Second)
	z.watch(z.n1, "object до MOUNTED", so, 40*time.Second)
	for _, st := range []string{sb, so} {
		z.add(z.n1, "привязка камеры 2 → "+st, st, "MultimediaStorage", "ArchiveContext",
			map[string]any{"camera_ref": volrecAP, "constant_recording": true})
	}
	time.Sleep(40 * time.Second)
	z.volROState("запись 40 с, block", sb, fileB)
	z.volROState("запись 40 с, object", so, dirO)

	for _, v := range [][3]string{{"block", uidB, sb}, {"object", uidO, so}} {
		if v[1] == "" {
			continue
		}
		z.change(z.n1, "П-С-50 readonly=true "+v[0], v[1], "ArchiveVolume", map[string]any{"readonly": true})
		for _, d := range []time.Duration{0, time.Second, 5 * time.Second} {
			time.Sleep(d)
			z.say("readonly=true %s +%v: %s", v[0], d, t1StateStr(z.states(z.n1, "VS", v[2])))
		}
		z.volDesc(z.n1, "readonly=true "+v[0], v[2])
		z.volDesc(z.n2, "readonly=true "+v[0]+" через Node2", v[2])
	}
	time.Sleep(40 * time.Second)
	z.volROState("readonly +40 с, block", sb, fileB)
	z.volROState("readonly +40 с, object", so, dirO)
	time.Sleep(20 * time.Second)
	z.volROState("readonly +60 с, block", sb, fileB)
	z.volROState("readonly +60 с, object", so, dirO)

	for _, v := range [][3]string{{"block", uidB, sb}, {"object", uidO, so}} {
		if v[1] == "" {
			continue
		}
		z.change(z.n1, "П-С-50 readonly=false "+v[0], v[1], "ArchiveVolume", map[string]any{"readonly": false})
		for _, d := range []time.Duration{0, time.Second, 5 * time.Second} {
			time.Sleep(d)
			z.say("readonly=false %s +%v: %s", v[0], d, t1StateStr(z.states(z.n1, "VS", v[2])))
		}
		z.volDesc(z.n1, "readonly=false "+v[0], v[2])
	}
	time.Sleep(40 * time.Second)
	z.volROState("после снятия +40 с, block", sb, fileB)
	z.volROState("после снятия +40 с, object", so, dirO)
}
