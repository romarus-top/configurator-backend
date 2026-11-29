package main

// Волна Т1 плана docs/plans/С-проверки-на-стенде.md: тома на дисках /mnt/diskd, /mnt/diske, /mnt/diskf.
// Фаза vol (ЗАПИСЬ): пробные хранилища block на Node1 и Node2 и object на Node1, тома-файлы в каталогах,
// форма свойств бакенда против вложенной формы NGP, ProbeVolume, FormatVolumes, GetVolumesState,
// удаление и повторное создание тома (П-С-5), уборка с remove_file и erase_volume_data.
// Блочные устройства (/dev/sd*) проба не трогает: смонтированный раздел как том NGP перезаписал бы ext4.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	archivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/archive"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const t1GiB = uint64(1) << 30

func t1S(id, v string, nested ...*configpb.Property) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueString{ValueString: v}, Properties: nested}
}
func t1U(id string, v uint64) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueUint64{ValueUint64: v}}
}
func t1B(id string, v bool) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueBool{ValueBool: v}}
}
func t1G(id string, ps ...*configpb.Property) *configpb.Property {
	return &configpb.Property{Id: id, Value: &configpb.Property_ValueProperties{ValueProperties: &configpb.PropertyGroup{Properties: ps}}}
}

// rawLong — ChangeConfig с таймаутом 5 мин: форматирование тома NGP делает до ответа.
func (z *z1Probe) rawLong(n *m1Node, label string, req *configpb.ChangeConfigRequest) (*configpb.ChangeConfigResponse, time.Duration) {
	var resp *configpb.ChangeConfigResponse
	var took time.Duration
	z.do(n, label, func(c context.Context) (any, error) {
		c2, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		c2 = ngp.WithToken(c2, n.tok())
		t0 := time.Now()
		r, err := configpb.NewConfigurationServiceClient(n.cc).ChangeConfig(c2, req)
		took = time.Since(t0)
		resp = r
		if err != nil {
			return nil, err
		}
		z.j.write(map[string]any{"kind": "change_resp", "stream": "W", "step": z.step, "node": n.name, "label": label, "resp": z1JSON(r)})
		if len(r.GetFailed()) > 0 {
			return string(z1JSON(r)), fmt.Errorf("failed %d", len(r.GetFailed()))
		}
		return string(z1JSON(r)), nil
	})
	if resp == nil {
		resp = &configpb.ChangeConfigResponse{}
	}
	return resp, took
}

// addVol — том под хранилищем; возвращает uid из added или "".
func (z *z1Probe) addVol(n *m1Node, label, storage string, props ...*configpb.Property) string {
	req := &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
		Uid: storage, Type: "MultimediaStorage",
		Units: []*configpb.Unit{{Type: "ArchiveVolume", Properties: props}},
	}}}
	r, took := z.rawLong(n, label, req)
	uid := ""
	if len(r.GetAdded()) > 0 {
		uid = r.GetAdded()[0]
	}
	reason := ""
	for i, f := range r.GetFailed() {
		reason += "[" + f.GetUid()
		if i < len(r.GetFailedReason()) {
			fr := r.GetFailedReason()[i]
			reason += fmt.Sprintf(" %v %v %q", fr.GetCode(), fr.GetProperties(), fr.GetDescription())
		}
		reason += "] "
	}
	z.say("%s: %.1f с, uid=%q, failed=%s", label, took.Seconds(), uid, reason)
	return uid
}

func (z *z1Probe) removeUnit(n *m1Node, label, uid, typ string, props ...*configpb.Property) bool {
	r, _ := z.rawLong(n, label, &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: uid, Type: typ, Properties: props}}})
	ok := len(r.GetFailed()) == 0
	z.say("%s: ok=%v failed=%s", label, ok, z1JSON(r))
	return ok
}

func t1Stat(path string) string {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "нет"
		}
		return "ошибка " + err.Error()
	}
	if fi.IsDir() {
		es, _ := os.ReadDir(path)
		var names []string
		for _, e := range es {
			names = append(names, e.Name())
		}
		return fmt.Sprintf("каталог %v", names)
	}
	return fmt.Sprintf("файл %d байт", fi.Size())
}

func (z *z1Probe) t1Files(label string) {
	for _, d := range []string{"/mnt/diskd", "/mnt/diske", "/mnt/diskf"} {
		z.say("%s: %s — %s", label, d, t1Stat(d))
	}
}

func (z *z1Probe) listDir(n *m1Node, label, node, path string) {
	c, cancel := n.ctx()
	defer cancel()
	r, err := configpb.NewFileSystemBrowserClient(n.cc).ListDirectory(c, &configpb.ListDirectoryRequest{NodeName: node, Path: path})
	if err != nil {
		z.say("%s: ошибка %v", label, err)
		return
	}
	var rows []string
	for _, e := range r.GetEntries() {
		rows = append(rows, fmt.Sprintf("%s %s %s %d", e.GetPath(), e.GetType(), e.GetPerms(), e.GetSizeBytes()))
	}
	z.j.write(map[string]any{"kind": "listdir", "stream": "R", "node": n.name, "label": label, "entries": rows})
	z.say("%s: %v", label, rows)
}

// states — GetVolumesState; ids пусто — все тома хранилища.
func (z *z1Probe) states(n *m1Node, label, storage string, ids ...string) map[string]*archivepb.VolumeState {
	c, cancel := n.ctx()
	defer cancel()
	r, err := archivepb.NewArchiveServiceClient(n.cc).GetVolumesState(c, &archivepb.GetVolumesStateRequest{
		AccessPoint: storage + "/MultimediaStorage", VolumeIds: ids})
	if err != nil {
		z.say("%s: ошибка %v", label, err)
		z.j.write(map[string]any{"kind": "vstate", "stream": "R", "node": n.name, "label": label, "err": err.Error()})
		return nil
	}
	z.j.write(map[string]any{"kind": "vstate", "stream": "R", "node": n.name, "label": label, "resp": z1JSON(r)})
	return r.GetVolumesState()
}

func t1StateStr(m map[string]*archivepb.VolumeState) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var rows []string
	for _, k := range keys {
		s := m[k]
		p := "—"
		if s.GetProgress() != nil {
			p = fmt.Sprint(s.GetProgress().GetValue())
		}
		rows = append(rows, fmt.Sprintf("%s=%s ro=%v progress=%s used=%d cap=%d", k, s.GetState(), s.GetReadonly(), p, s.GetUsedBytes(), s.GetCapacityBytes()))
	}
	return strings.Join(rows, "; ")
}

// watch — опрос GetVolumesState до maxWait; печатает только смену состояния или хода.
func (z *z1Probe) watch(n *m1Node, label, storage string, maxWait time.Duration, ids ...string) {
	t0 := time.Now()
	last := ""
	for time.Since(t0) < maxWait {
		s := t1StateStr(z.states(n, label, storage, ids...))
		if s != last {
			z.say("%s +%.1f с: %s", label, time.Since(t0).Seconds(), s)
			last = s
		}
		if strings.Contains(s, "MOUNTED") && !strings.Contains(s, "UNMOUNTED") && !strings.Contains(s, "FORMATTING") {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	z.say("%s: ожидание %s кончилось, последнее %s", label, maxWait, last)
}

func (z *z1Probe) format(n *m1Node, label, storage string, ids ...string) {
	c, cancel := n.ctx()
	defer cancel()
	req := &archivepb.FormatVolumesRequest{AccessPoint: storage + "/MultimediaStorage"}
	for _, id := range ids {
		req.Volumes = append(req.Volumes, &archivepb.FormatVolumesRequest_Volume{Id: id})
	}
	t0 := time.Now()
	r, err := archivepb.NewArchiveServiceClient(n.cc).FormatVolumes(c, req)
	if err != nil {
		z.say("%s: %.1f с, ошибка %v", label, time.Since(t0).Seconds(), err)
		return
	}
	z.j.write(map[string]any{"kind": "format", "stream": "W", "node": n.name, "label": label, "resp": z1JSON(r)})
	var rows []string
	for _, it := range r.GetResults() {
		rows = append(rows, fmt.Sprintf("%s=%s", it.GetVolumeId(), it.GetStatusCode()))
	}
	z.say("%s: %.1f с, %v", label, time.Since(t0).Seconds(), rows)
}

func (z *z1Probe) probeVol(n *m1Node, label, node, vtype string, params map[string]string) {
	c, cancel := n.ctx()
	defer cancel()
	t0 := time.Now()
	r, err := archivepb.NewArchiveVolumeServiceClient(n.cc).ProbeVolume(c, &archivepb.ProbeVolumeRequest{
		VolumeType: vtype, ConnectionParams: params, NodeName: node})
	if err != nil {
		z.say("%s: %.1f с, ошибка %v", label, time.Since(t0).Seconds(), err)
		z.j.write(map[string]any{"kind": "probe_volume", "stream": "R", "node": n.name, "label": label, "err": err.Error()})
		return
	}
	z.j.write(map[string]any{"kind": "probe_volume", "stream": "R", "node": n.name, "label": label, "resp": z1JSON(r)})
	z.say("%s: %.1f с, %s %q label=%q cap=%d used=%d details=%v", label, time.Since(t0).Seconds(),
		r.GetStatusCode(), r.GetErrorDetails(), r.GetLabel(), r.GetCapacityBytes(), r.GetUsedBytes(), r.GetDetails())
}

// volDesc печатает свойства томов хранилища (П13-19, П13-20).
func (z *z1Probe) volDesc(n *m1Node, label, storage string) []string {
	us, nf := z.tree(n, label, []string{storage}, z1Mask5)
	if len(us) != 1 {
		z.say("%s: хранилища нет, not_found=%v", label, nf)
		return nil
	}
	var uids []string
	for _, u := range us[0].GetUnits() {
		if u.GetType() != "ArchiveVolume" {
			continue
		}
		uids = append(uids, u.GetUid())
		var ps []string
		var walk func(prefix string, p []*configpb.PropertyDescriptor)
		walk = func(prefix string, p []*configpb.PropertyDescriptor) {
			for _, x := range p {
				v := fmt.Sprint(x.GetValue())
				if strings.Contains(strings.ToLower(x.GetId()), "password") || strings.Contains(x.GetId(), "secret") {
					v = "<скрыт>"
				}
				ps = append(ps, prefix+x.GetId()+"="+v)
				if g := x.GetValueProperties(); g != nil {
					walk(prefix+x.GetId()+"/", g.GetProperties())
				}
				for _, it := range x.GetEnumConstraint().GetItems() {
					if it.GetValueString() == x.GetValueString() && len(it.GetProperties()) > 0 {
						walk(prefix+x.GetId()+"["+it.GetValueString()+"].", it.GetProperties())
					}
				}
			}
		}
		walk("", u.GetProperties())
		z.say("%s: том %s display_id=%q display_name=%q свойства %v", label, u.GetUid(), u.GetDisplayId(), u.GetDisplayName(), ps)
	}
	if len(uids) == 0 {
		z.say("%s: томов нет", label)
	}
	return uids
}

// factory — описание фабрики ArchiveVolume у хранилища: варианты volume_type и вложенные свойства.
func (z *z1Probe) factory(n *m1Node, label, storage string) {
	us, _ := z.tree(n, label, []string{storage}, z1Fact)
	if len(us) != 1 {
		z.say("%s: нет хранилища", label)
		return
	}
	for _, f := range us[0].GetFactory() {
		if f.GetType() != "ArchiveVolume" {
			continue
		}
		for _, p := range f.GetProperties() {
			z.say("%s: верхнее свойство %s", label, p.GetId())
			if p.GetId() != "volume_type" {
				continue
			}
			for _, it := range p.GetEnumConstraint().GetItems() {
				var names []string
				for _, q := range it.GetProperties() {
					sub := ""
					if g := q.GetValueProperties(); g != nil {
						var gs []string
						for _, x := range g.GetProperties() {
							gs = append(gs, x.GetId())
						}
						sub = fmt.Sprint(gs)
					}
					names = append(names, q.GetId()+sub)
				}
				z.say("%s: volume_type=%q вложенные %v", label, it.GetValueString(), names)
			}
		}
	}
}

// t1VolID — id тома для GetVolumesState: последний сегмент uid после «ArchiveVolume.».
func t1VolID(uid string) string {
	_, id, ok := strings.Cut(uid, "/ArchiveVolume.")
	if !ok {
		return ""
	}
	return id
}

func (z *z1Probe) phaseVol(tag string, gap time.Duration) {
	z.t1Files("файлы до")
	z.listDir(z.n1, "ListDirectory Node1 /mnt", "Node1", "/mnt")
	z.listDir(z.n1, "ListDirectory Node2 /mnt через Node1", "Node2", "/mnt")

	blkD := "/mnt/diskd/t1-" + tag + ".afs"
	blkE := "/mnt/diske/t1-" + tag + ".afs"
	objF := "/mnt/diskf/t1-" + tag

	// Хранилища.
	sb1 := z.add(z.n1, "SB1 block Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1b1x" + tag, "display_name": "Т1 block Node1 " + tag, "storage_type": "block"})
	sb2 := z.add(z.n1, "SB2 block Node2 через Node1", "hosts/Node2", "Node", "MultimediaStorage",
		map[string]any{"color": "T1b2x" + tag, "display_name": "Т1 block Node2 " + tag, "storage_type": "block"})
	so := z.add(z.n1, "SO object Node1", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1o1x" + tag, "display_name": "Т1 object Node1 " + tag, "storage_type": "object"})
	z.say("хранилища: SB1=%q SB2=%q SO=%q", sb1, sb2, so)
	if sb1 == "" {
		return
	}
	z.factory(z.n1, "фабрика тома SB1", sb1)
	if so != "" {
		z.factory(z.n1, "фабрика тома SO", so)
	}
	time.Sleep(gap)

	// П13-7: форма бакенда (internal/opstep/creation.go:204-207) — path и mode плоско.
	z.addVol(z.n1, "П13-7 форма бакенда: плоские path/mode", sb1,
		t1S("volume_type", "block"), t1S("path", "/mnt/diskd/t1-flat-"+tag+".afs"), t1S("mode", "file"),
		t1U("volume_size", t1GiB), t1B("format", true))
	z.t1Files("после формы бакенда")

	// Вложенная форма NGP: path под volume_type.
	v1 := z.addVol(z.n1, "П13-7 block вложенный path, 1 ГиБ, format", sb1,
		t1S("volume_type", "block", t1S("path", blkD)), t1U("volume_size", t1GiB), t1B("format", true))
	z.t1Files("после V1")
	z.addVol(z.n1, "П13-7 тот же путь второй раз", sb1,
		t1S("volume_type", "block", t1S("path", blkD)), t1U("volume_size", t1GiB), t1B("format", true))
	z.addVol(z.n1, "П13-7 путь — каталог /mnt/diskd, без размера и format", sb1,
		t1S("volume_type", "block", t1S("path", "/mnt/diskd")))
	z.addVol(z.n1, "П13-7 путь без размера и format (файла нет)", sb1,
		t1S("volume_type", "block", t1S("path", "/mnt/diskd/t1-none-"+tag+".afs")))
	z.addVol(z.n1, "П13-7 volume_type=local (старая схема)", sb1,
		t1S("volume_type", "local", t1S("path", "/mnt/diskd/t1-local-"+tag+".afs")), t1U("volume_size", t1GiB), t1B("format", false))
	z.t1Files("после отказов")
	vids1 := z.volDesc(z.n1, "П13-19/П13-20 тома SB1", sb1)
	z.say("тома SB1: %v; id V1 по uid: %q", vids1, t1VolID(v1))
	z.say("GetVolumesState SB1 все: %s", t1StateStr(z.states(z.n1, "VS SB1 все", sb1)))
	z.watch(z.n1, "VS SB1 после создания", sb1, 30*time.Second)

	// П13-14: FormatVolumes block — момент DONE относительно FORMATTING/MOUNTED.
	ids := []string{}
	for id := range z.states(z.n1, "VS SB1 ids", sb1) {
		ids = append(ids, id)
	}
	if len(ids) > 0 {
		z.format(z.n1, "П13-14 FormatVolumes SB1 "+ids[0], sb1, ids[0])
		z.watch(z.n1, "П13-14 VS после FormatVolumes", sb1, 90*time.Second, ids[0])
		z.format(z.n1, "П13-14 FormatVolumes дважды подряд (1)", sb1, ids[0])
		z.format(z.n1, "П13-14 FormatVolumes дважды подряд (2)", sb1, ids[0])
		z.watch(z.n1, "П13-14 VS после двух", sb1, 90*time.Second, ids[0])
	}
	z.format(z.n1, "П13-14 FormatVolumes неизвестный id", sb1, "no-such-volume")
	z.format(z.n1, "П13-14 FormatVolumes без томов", sb1)

	// Том на Node2 через Node1.
	var v2 string
	if sb2 != "" {
		v2 = z.addVol(z.n1, "П13-7 block на Node2 через Node1", sb2,
			t1S("volume_type", "block", t1S("path", blkE)), t1U("volume_size", t1GiB), t1B("format", true))
		z.volDesc(z.n2, "тома SB2 через Node2", sb2)
		z.watch(z.n1, "VS SB2 через Node1", sb2, 30*time.Second)
		z.say("VS SB2 через Node2: %s", t1StateStr(z.states(z.n2, "VS SB2 через Node2", sb2)))
	}

	// ProbeVolume (П13-7, П13-14).
	z.probeVol(z.n1, "ProbeVolume block", "Node1", "block", map[string]string{"path": blkD})
	z.probeVol(z.n1, "ProbeVolume object file до создания", "Node1", "object", map[string]string{"schema": "file", "path": objF})
	z.probeVol(z.n1, "ProbeVolume object file /mnt/diskf", "Node1", "object", map[string]string{"schema": "file", "path": "/mnt/diskf"})
	z.probeVol(z.n1, "ProbeVolume object file без path", "Node1", "object", map[string]string{"schema": "file"})
	z.probeVol(z.n1, "ProbeVolume object smb без полей", "Node1", "object", map[string]string{"schema": "smb"})
	z.probeVol(z.n1, "ProbeVolume object s3 без полей", "Node1", "object", map[string]string{"schema": "s3"})
	z.probeVol(z.n1, "ProbeVolume object azure без полей", "Node1", "object", map[string]string{"schema": "azure"})
	z.probeVol(z.n1, "ProbeVolume без schema", "Node1", "object", map[string]string{})
	z.probeVol(z.n1, "ProbeVolume Node2 через Node1, file /mnt/diske", "Node2", "object", map[string]string{"schema": "file", "path": "/mnt/diske"})

	// Объектный том file.
	objID := m1UUID()
	var vo string
	if so != "" {
		vo = z.addVol(z.n1, "П13-7 object file, volume_id задан, 1 ГиБ, format", so,
			t1S("volume_type", "object", t1S("label", "t1-"+tag), t1S("volume_id", objID),
				t1G("connection_params", t1S("schema", "file"), t1S("path", objF))),
			t1U("volume_size", t1GiB), t1B("format", true))
		z.t1Files("после объектного тома")
		z.volDesc(z.n1, "тома SO", so)
		z.watch(z.n1, "VS SO", so, 60*time.Second)
		z.probeVol(z.n1, "ProbeVolume object file после создания", "Node1", "object", map[string]string{"schema": "file", "path": objF})
		z.format(z.n1, "П13-14 FormatVolumes object", so, objID)
		z.watch(z.n1, "VS SO после FormatVolumes", so, 60*time.Second)
	}

	// П13-8 и П-С-5: удаление и повторное создание.
	if v1 != "" {
		z.removeUnit(z.n1, "П13-8 удалить том V1 (флаги по умолчанию)", v1, "ArchiveVolume")
		z.t1Files("после удаления V1")
		z.say("VS SB1 после удаления V1: %s", t1StateStr(z.states(z.n1, "VS SB1 после удаления", sb1)))
		v1b := z.addVol(z.n1, "П-С-5 V1 снова: тот же путь, без format и размера", sb1,
			t1S("volume_type", "block", t1S("path", blkD)))
		z.say("П-С-5 block: uid до %q после %q совпадает=%v", v1, v1b, v1 == v1b && v1 != "")
		z.watch(z.n1, "VS SB1 после повторного V1", sb1, 30*time.Second)
	}
	if v2 != "" {
		z.removeUnit(z.n1, "П13-8 удалить последний том SB2 (флаги по умолчанию)", v2, "ArchiveVolume")
		z.t1Files("после удаления V2")
		z.volDesc(z.n1, "SB2 без томов", sb2)
		z.say("VS SB2 без томов: %s", t1StateStr(z.states(z.n1, "VS SB2 без томов", sb2)))
	}
	if vo != "" {
		z.removeUnit(z.n1, "П13-8 удалить объектный том (флаги по умолчанию)", vo, "ArchiveVolume")
		z.t1Files("после удаления объектного")
		vo2 := z.addVol(z.n1, "П-С-5 объектный снова: тот же volume_id и путь, без format", so,
			t1S("volume_type", "object", t1S("label", "t1-"+tag), t1S("volume_id", objID),
				t1G("connection_params", t1S("schema", "file"), t1S("path", objF))))
		z.say("П-С-5 object: uid до %q после %q совпадает=%v", vo, vo2, vo == vo2 && vo != "")
		z.watch(z.n1, "VS SO после повторного", so, 30*time.Second)
	}
	time.Sleep(gap)

	// Уборка с удалением файлов и данных.
	for _, s := range []string{sb1, sb2} {
		if s == "" {
			continue
		}
		if z.removeUnit(z.n1, "уборка "+s+" remove_file=true", s, "MultimediaStorage", t1B("remove_file", true)) {
			z.forget(s)
		}
	}
	if so != "" {
		if z.removeUnit(z.n1, "уборка "+so+" erase_volume_data=true", so, "MultimediaStorage", t1B("erase_volume_data", true)) {
			z.forget(so)
		}
	}
	time.Sleep(gap)
	z.t1Files("файлы после уборки")
}

// phaseVolRm — уборка волны Т1 (ЗАПИСЬ): хранилища T1* на Node1 и Node2 удаляются с remove_file=true
// и erase_volume_data=true; файлы t1-* в /mnt/disk{d,e,f}, оставшиеся без тома, подключаются
// к временному хранилищу и удаляются вместе с ним. Каталоги объектных томов NGP удаляет сам.
func (z *z1Probe) phaseVolRm(tag string, gap time.Duration) {
	rm := func(uid string) bool {
		for try := 1; try <= 3; try++ {
			if z.removeUnit(z.n1, fmt.Sprintf("уборка %s, попытка %d", uid, try), uid, "MultimediaStorage",
				t1B("remove_file", true), t1B("erase_volume_data", true)) {
				z.forget(uid)
				return true
			}
			time.Sleep(5 * time.Second)
		}
		return false
	}
	for _, node := range []string{"hosts/Node1", "hosts/Node2"} {
		us, _ := z.tree(z.n1, "дети "+node, []string{node}, 4)
		if len(us) != 1 {
			continue
		}
		for _, u := range us[0].GetUnits() {
			if u.GetType() == "MultimediaStorage" && (strings.Contains(u.GetUid(), "/MultimediaStorage.T1") || strings.Contains(u.GetUid(), "/MultimediaStorage.T2") || strings.Contains(u.GetUid(), "/MultimediaStorage.T3")) {
				z.volDesc(z.n1, "перед уборкой", u.GetUid())
				rm(u.GetUid())
			}
		}
	}
	time.Sleep(gap)
	var orphans []string
	for _, d := range []string{"/mnt/diskd", "/mnt/diske", "/mnt/diskf"} {
		es, _ := os.ReadDir(d)
		for _, e := range es {
			if (strings.HasPrefix(e.Name(), "t1-") || strings.HasPrefix(e.Name(), "t2-") || strings.HasPrefix(e.Name(), "t3-")) && !e.IsDir() {
				orphans = append(orphans, d+"/"+e.Name())
			}
		}
	}
	z.say("файлы-сироты: %v", orphans)
	if len(orphans) > 0 {
		tmp := z.add(z.n1, "временное хранилище для сирот", "hosts/Node1", "Node", "MultimediaStorage",
			map[string]any{"color": "T1rmx" + tag, "display_name": "Т1 уборка " + tag, "storage_type": "block"})
		if tmp != "" {
			for _, p := range orphans {
				z.addVol(z.n1, "подключить "+p, tmp, t1S("volume_type", "block", t1S("path", p)))
			}
			time.Sleep(gap)
			rm(tmp)
		}
	}
	time.Sleep(gap)
	z.t1Files("файлы после volrm")
}
