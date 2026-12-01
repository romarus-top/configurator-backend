package main

// Волна З1 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): запись устройств и номеров.
// Подписки PullEvents на Node1 и Node2 (как М1), создание, правка и удаление пробных устройств,
// хранилищ, потоков, привязок и шаблона. Строки: Д11-7, П0-6, П0-9, П11-5, П11-6, П11-9, П13-3,
// П13-4, П13-5, П13-6, П13-11, П13-13, П13-15, П13-21, П1-7, П1-15, П1-17, П2-6.
// Объекты стенда из tests/stand/desired.json проба меняет только в фазе batch и сразу возвращает;
// П13-4 (занятый display_id) — только на пробных устройствах. Пароли в журнале маскируются.
// Журнал — JSONL в .run/z1/; после пробы — docs/dev-notes/работа/stand_reset.sh.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

const (
	z1Mask5 = int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTIES | configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS)
	z1Mask7 = z1Mask5 | int32(configpb.EUnitDisplayMode_VM_WITH_PROPERTY_RANGES)
	z1Fact  = int32(configpb.EUnitDisplayMode_VM_WITH_SUB_UNITS | configpb.EUnitDisplayMode_VM_WITH_FACTORY)
	z1StA   = "hosts/Node1/MultimediaStorage.AliceBlue"
	z1StB   = "hosts/Node1/MultimediaStorage.AntiqueWhite"
	z1Dev1  = "hosts/Node1/DeviceIpint.1"
)

// z1Secret — пароль, который проба записывает в пробное устройство (П1-7); в журнал не попадает.
var z1Secret = "z1-Пароль-" + fmt.Sprint(time.Now().Unix()%10000)

type z1Probe struct {
	*m1Probe
	created []string // uid пробных объектов для уборки
	creds   map[string]string
}

func z1Prop(name string, v any) *configpb.Property {
	p := &configpb.Property{Id: name}
	switch v := v.(type) {
	case string:
		p.Value = &configpb.Property_ValueString{ValueString: v}
	case bool:
		p.Value = &configpb.Property_ValueBool{ValueBool: v}
	case int32:
		p.Value = &configpb.Property_ValueInt32{ValueInt32: v}
	case float64:
		p.Value = &configpb.Property_ValueDouble{ValueDouble: v}
	default:
		fail("z1Prop %s: тип %T", name, v)
	}
	return p
}

func z1Unit(uid, typ string, props map[string]any, children ...*configpb.Unit) *configpb.Unit {
	u := &configpb.Unit{Uid: uid, Type: typ, Units: children}
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		u.Properties = append(u.Properties, z1Prop(k, props[k]))
	}
	return u
}

// mask заменяет значения паролей в дескрипторах: длина, совпадение с z1Secret, атрибуты остаются.
func z1MaskSecrets(us []*configpb.UnitDescriptor) {
	for _, u := range us {
		for _, p := range u.GetProperties() {
			if strings.Contains(strings.ToLower(p.GetId()), "password") {
				if s, ok := p.GetValue().(*configpb.PropertyDescriptor_ValueString); ok {
					s.ValueString = fmt.Sprintf("<скрыт: длина %d, равен записанному паролю: %v>", len(s.ValueString), s.ValueString == z1Secret)
				}
			}
		}
		z1MaskSecrets(u.GetUnits())
		z1MaskSecrets(u.GetFactory())
	}
}

func z1JSON(m proto.Message) json.RawMessage {
	b, _ := protojson.MarshalOptions{EmitUnpopulated: false}.Marshal(m)
	return b
}

// raw — ChangeConfig целиком: added_macros, removed_macros и failed_reason, которых нет в ngp.ChangeResult.
func (z *z1Probe) raw(n *m1Node, label string, req *configpb.ChangeConfigRequest) *configpb.ChangeConfigResponse {
	var resp *configpb.ChangeConfigResponse
	z.do(n, label, func(c context.Context) (any, error) {
		r, err := configpb.NewConfigurationServiceClient(n.cc).ChangeConfig(c, req)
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
	return resp
}

// add — один added под родителем; возвращает первый uid из response.added.
func (z *z1Probe) add(n *m1Node, label, parent, parentType, typ string, props map[string]any, templates ...string) string {
	child := z1Unit("", typ, props)
	child.AssignedTemplates = templates
	r := z.raw(n, label, &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: parent, Type: parentType, Units: []*configpb.Unit{child}}}})
	if len(r.GetAdded()) == 0 {
		return ""
	}
	if typ == "DeviceIpint" || typ == "MultimediaStorage" {
		z.created = append(z.created, r.GetAdded()[0])
	}
	return r.GetAdded()[0]
}

func (z *z1Probe) change(n *m1Node, label, uid, typ string, props map[string]any) *configpb.ChangeConfigResponse {
	return z.raw(n, label, &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z1Unit(uid, typ, props)}})
}

func (z *z1Probe) remove(n *m1Node, label string, units ...[2]string) *configpb.ChangeConfigResponse {
	req := &configpb.ChangeConfigRequest{}
	for _, u := range units {
		req.Removed = append(req.Removed, &configpb.Unit{Uid: u[0], Type: u[1]})
	}
	r := z.raw(n, label, req)
	failed := map[string]bool{}
	for _, f := range r.GetFailed() {
		failed[f.GetUid()] = true
	}
	for _, u := range units {
		if !failed[u[0]] {
			z.forget(u[0])
		}
	}
	return r
}

func (z *z1Probe) forget(uid string) {
	out := z.created[:0]
	for _, c := range z.created {
		if c != uid {
			out = append(out, c)
		}
	}
	z.created = out
}

// tree — сырой ListUnitsStream: пишет дескрипторы в журнал (пароли скрыты) и возвращает их.
func (z *z1Probe) tree(n *m1Node, label string, uids []string, mask int32) ([]*configpb.UnitDescriptor, []string) {
	c, cancel := n.ctx()
	defer cancel()
	rec := map[string]any{"kind": "tree", "stream": "R", "node": n.name, "label": label, "uids": uids, "mask": mask}
	var units []*configpb.UnitDescriptor
	var nf []string
	cs, err := configpb.NewConfigurationServiceClient(n.cc).ListUnitsStream(c, &configpb.ListUnitsStreamRequest{UnitUids: uids, DisplayMode: mask})
	if err == nil {
		for {
			r, e := cs.Recv()
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				err = e
				break
			}
			units = append(units, r.GetUnits()...)
			nf = append(nf, r.GetNotFoundObjects()...)
		}
	}
	z1MaskSecrets(units)
	if err != nil {
		rec["err"] = err.Error()
	}
	js := make([]json.RawMessage, 0, len(units))
	for _, u := range units {
		js = append(js, z1JSON(u))
	}
	rec["units"], rec["not_found"] = js, nf
	z.j.write(rec)
	return units, nf
}

// cams — BatchGetCameras (полный вид) по точкам доступа.
func (z *z1Probe) cams(n *m1Node, label string, aps ...string) []*domainpb.Camera {
	c, cancel := n.ctx()
	defer cancel()
	req := &domainpb.BatchGetCamerasRequest{}
	for _, ap := range aps {
		req.Items = append(req.Items, &domainpb.ResourceLocator{AccessPoint: ap})
	}
	rec := map[string]any{"kind": "cams", "stream": "R", "node": n.name, "label": label, "aps": aps}
	var out []*domainpb.Camera
	var nf []string
	cs, err := domainpb.NewDomainServiceClient(n.cc).BatchGetCameras(c, req)
	if err == nil {
		for {
			r, e := cs.Recv()
			if errors.Is(e, io.EOF) {
				break
			}
			if e != nil {
				err = e
				break
			}
			out = append(out, r.GetItems()...)
			nf = append(nf, r.GetNotFoundObjects()...)
		}
	}
	if err != nil {
		rec["err"] = err.Error()
	}
	js := make([]json.RawMessage, 0, len(out))
	for _, cam := range out {
		js = append(js, z1JSON(cam))
	}
	rec["items"], rec["not_found"] = js, nf
	z.j.write(rec)
	return out
}

// listCams — ListCameras(VIEW_MODE_FULL) всего домена, только камеры с префиксом uid.
func (z *z1Probe) listCams(n *m1Node, label, prefix string) []*domainpb.Camera {
	c, cancel := n.ctx()
	defer cancel()
	var out []*domainpb.Camera
	token := ""
	for page := 0; page < 20; page++ {
		cs, err := domainpb.NewDomainServiceClient(n.cc).ListCameras(c, &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageToken: token, PageSize: 100})
		if err != nil {
			z.j.note(n.name, "ListCameras: %v", err)
			break
		}
		next := ""
		for {
			r, e := cs.Recv()
			if e != nil {
				break
			}
			for _, cam := range r.GetItems() {
				if strings.HasPrefix(cam.GetAccessPoint(), prefix) {
					out = append(out, cam)
				}
			}
			if r.GetNextPageToken() != "" {
				next = r.GetNextPageToken()
			}
		}
		if next == "" || next == token {
			break
		}
		token = next
	}
	js := make([]json.RawMessage, 0, len(out))
	for _, cam := range out {
		js = append(js, z1JSON(cam))
	}
	z.j.write(map[string]any{"kind": "list_cams", "stream": "R", "node": n.name, "label": label, "prefix": prefix, "items": js})
	return out
}

func z1PropStr(u *configpb.UnitDescriptor, id string) (string, bool) {
	for _, p := range u.GetProperties() {
		if p.GetId() == id {
			switch v := p.GetValue().(type) {
			case *configpb.PropertyDescriptor_ValueString:
				return v.ValueString, true
			case *configpb.PropertyDescriptor_ValueBool:
				return fmt.Sprint(v.ValueBool), true
			case *configpb.PropertyDescriptor_ValueInt32:
				return fmt.Sprint(v.ValueInt32), true
			default:
				return fmt.Sprintf("%v", p.GetValue()), true
			}
		}
	}
	return "", false
}

func z1Attrs(u *configpb.UnitDescriptor, id string) string {
	for _, p := range u.GetProperties() {
		if p.GetId() == id {
			return string(z1JSON(&configpb.PropertyDescriptor{Attributes: p.GetAttributes(), Readonly: p.GetReadonly(), Internal: p.GetInternal()}))
		}
	}
	return "нет свойства"
}

func z1Find(us []*configpb.UnitDescriptor, uid string) *configpb.UnitDescriptor {
	for _, u := range us {
		if u.GetUid() == uid {
			return u
		}
		if f := z1Find(u.GetUnits(), uid); f != nil {
			return f
		}
	}
	return nil
}

// z1Children — краткий состав: uid, тип и display_id детей (рекурсивно).
func z1Children(u *configpb.UnitDescriptor, depth int) []string {
	var out []string
	for _, c := range u.GetUnits() {
		out = append(out, fmt.Sprintf("%s%s [%s] display_id=%q", strings.Repeat("  ", depth), c.GetUid(), c.GetType(), c.GetDisplayId()))
		out = append(out, z1Children(c, depth+1)...)
	}
	return out
}

func (z *z1Probe) say(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	z.j.write(map[string]any{"kind": "fact", "stream": "R", "text": msg})
	fmt.Printf("%s ФАКТ   %s\n", z.j.at(), msg)
}

func z1AP(dev string, ch int) string { return fmt.Sprintf("%s/SourceEndpoint.video:%d:0", dev, ch) }

func z1Virtual(name string, extra map[string]any) map[string]any {
	p := map[string]any{"vendor": "Virtual", "model": "Virtual", "display_name": name, "address": "127.0.0.1",
		"port": int32(80), "user": "root", "enabled": false}
	for k, v := range extra {
		p[k] = v
	}
	return p
}

// devSummary — П13-21 и П13-3: состав устройства, display_id дескрипторов и сырое свойство канала, ListCameras.
func (z *z1Probe) devSummary(n *m1Node, label, dev string) *configpb.UnitDescriptor {
	us, nf := z.tree(n, label, []string{dev}, z1Mask5)
	d := z1Find(us, dev)
	if d == nil {
		z.say("%s: %s не найден (not_found=%v)", label, dev, nf)
		return nil
	}
	did, _ := z1PropStr(d, "display_id")
	z.say("%s: %s дескриптор display_id=%q, свойство display_id=%q, детей %d, config_etag=%s", label, dev, d.GetDisplayId(), did, len(d.GetUnits()), d.GetConfigEtag())
	for _, line := range z1Children(d, 1) {
		z.say("%s:   %s", label, line)
	}
	// Дети в дереве устройства приходят stripped: канал читается своим uid.
	var chs []string
	for _, ch := range d.GetUnits() {
		if ch.GetType() == "VideoChannel" {
			chs = append(chs, ch.GetUid())
		}
	}
	if len(chs) > 0 {
		cu, _ := z.tree(n, label+" каналы", chs, z1Mask5)
		for _, ch := range cu {
			v, ok := z1PropStr(ch, "display_id")
			var kids []string
			for _, k := range ch.GetUnits() {
				kids = append(kids, k.GetType())
			}
			z.say("%s: канал %s stripped=%v дескриптор display_id=%q, сырое свойство display_id есть=%v значение=%q, дети %v", label, ch.GetUid(), ch.GetStripped(), ch.GetDisplayId(), ok, v, kids)
		}
	}
	for _, cam := range z.cams(n, label+" BatchGetCameras", z1AP(dev, 0)) {
		z.say("%s: BatchGetCameras %s display_id=%q потоков %d привязок %d групп %v", label, cam.GetAccessPoint(), cam.GetDisplayId(), len(cam.GetVideoStreams()), len(cam.GetArchiveBindings()), cam.GetGroupIds())
	}
	return d
}

// ctxRead — привязки ArchiveContext хранилища своим uid (в дереве хранилища они stripped): камера, поток, constant_recording, источники.
func (z *z1Probe) ctxRead(n *m1Node, label, storage, camPrefix string) {
	su, _ := z.tree(n, label+" хранилище", []string{storage}, z1Mask5)
	var uids []string
	if s := z1Find(su, storage); s != nil {
		for _, c := range s.GetUnits() {
			if c.GetType() == "ArchiveContext" && (camPrefix == "" || strings.HasPrefix(c.GetDisplayId(), camPrefix)) {
				uids = append(uids, c.GetUid())
			}
		}
	}
	if len(uids) == 0 {
		z.say("%s: привязок в %s нет", label, storage)
		return
	}
	cu, _ := z.tree(n, label+" привязки", uids, z1Mask5)
	for _, c := range cu {
		var props []string
		for _, p := range c.GetProperties() {
			v, _ := z1PropStr(c, p.GetId())
			props = append(props, p.GetId()+"="+v)
		}
		var kids []string
		for _, k := range c.GetUnits() {
			kids = append(kids, k.GetType()+":"+k.GetDisplayId())
		}
		z.say("%s: %s %s; дети %v", label, c.GetDisplayId(), strings.Join(props, " "), kids)
	}
}

func probeZ1(nodes, creds map[string]string, out, phases string) {
	want := func(ph string) bool { return phases == "" || strings.Contains(","+phases+",", ","+ph+",") }
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	var desired struct {
		Folders []struct{ GUID, Name string } `json:"folders"`
		Domain  struct {
			RootGroup string `json:"rootGroup"`
		} `json:"domain"`
	}
	b, err := os.ReadFile("tests/stand/desired.json")
	if err != nil || json.Unmarshal(b, &desired) != nil || len(desired.Folders) == 0 {
		fail("tests/stand/desired.json: %v", err)
	}
	folderA := desired.Folders[0].GUID
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("z1-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== З1 (ЗАПИСЬ): старт %s, журнал %s, фазы %q\n", start.Format(time.RFC3339), path, phases)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -z1", "phases": phases})

	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	n2 := m1Connect(j, nodes, creds, "Node2", "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
	defer n1.conn.Close()
	defer n2.conn.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go n1.renew(ctx, j)
	go n2.renew(ctx, j)
	z := &z1Probe{m1Probe: &m1Probe{j: j, n1: n1, n2: n2}, creds: creds}
	stamp := start.UnixNano()
	streams := map[string]*evStream{}
	for _, n := range []*m1Node{n1, n2} {
		ev := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(n.cc), filter: m1Filter(z1EventTypes(phases), false)}
		name := "Z" + n.name[4:]
		if s, err := ev.open(ctx, name, fmt.Sprintf("cfg-probe-z1-%s-%d", name, stamp), n.sys.Token, 10*time.Second); err != nil {
			j.note(name, "открыть не удалось: %v", err)
		} else {
			streams[name] = s
		}
	}
	time.Sleep(6 * time.Second)
	mark := func(phase string) {
		j.write(map[string]any{"kind": "phase", "stream": "W", "phase": phase})
		fmt.Printf("%s ==     фаза %s\n", j.at(), phase)
	}
	gap := 3 * time.Second
	tag := fmt.Sprint(stamp % 1000)

	if want("template") {
		mark("template")
		z.phaseTemplate(tag, gap)
	}
	var v1, v2, v4 string
	if want("create") || want("edit") || want("bind") || want("remove") || want("streams") {
		mark("create")
		v1, v2, v4 = z.phaseCreate(tag, gap)
	}
	if want("streams") && v4 != "" {
		mark("streams")
		z.phaseStreams(v4, gap)
	}
	if want("edit") && v1 != "" {
		mark("edit")
		z.phaseEdit(v1, v2, gap)
	}
	if want("bind") && v1 != "" {
		mark("bind")
		z.phaseBind(v1, gap)
	}
	if want("remove") && v1 != "" {
		mark("remove")
		z.phaseRemove(tag, v1, v2, folderA, gap)
	}
	if want("dup") {
		mark("dup")
		z.phaseDup(tag, folderA, gap)
	}
	if want("mainst") {
		mark("mainst")
		z.phaseMainStorage(tag, gap)
	}
	if want("batch") {
		mark("batch")
		z.phaseBatch(gap)
	}
	if want("multi") {
		mark("multi")
		var fs []string
		for _, f := range desired.Folders {
			fs = append(fs, f.GUID)
		}
		if len(fs) < 2 {
			fail("tests/stand/desired.json: для multi нужны две папки")
		}
		z.phaseMulti(tag, fs, gap)
	}
	if want("detmask") {
		mark("detmask")
		z.phaseDetMask(tag, gap)
	}
	if want("lic") {
		mark("lic")
		z.phaseLic(ctx, tag, gap)
	}
	// relay — только по явному -z1-phases relay: пробное устройство TestDevice с реле (П13-10).
	if phases != "" && want("relay") {
		mark("relay")
		z.phaseRelay(ctx, tag, gap)
	}
	// stalearch — только по явному -z1-phases stalearch: камера с привязкой к удалённому хранилищу (В3).
	if phases != "" && want("stalearch") {
		mark("stalearch")
		z.phaseStaleArchive(tag, gap, true)
	}
	// stalearchnf — то же без force_add_units (открытый вопрос ACR-89595), только явно.
	if phases != "" && want("stalearchnf") {
		mark("stalearchnf")
		z.phaseStaleArchive(tag, gap, false)
	}
	// Волна 0 этапа 1.3б (p13b.go): grpmove, iss, space, volro — только явно.
	if phases != "" && want("grpmove") {
		mark("grpmove")
		z.phaseGroupMove(desired.Domain.RootGroup, gap)
	}
	if phases != "" && want("iss") {
		mark("iss")
		z.phaseIssuer()
	}
	if phases != "" && want("space") {
		mark("space")
		z.phaseSpace(tag, gap)
	}
	if phases != "" && want("volro") {
		mark("volro")
		z.phaseVolRO(tag, gap)
	}
	// Этап 2.1, пробы томов (p21vol.go): только явно, после любой выбранной фазы — vol21rm.
	vol21 := p21VolPhaseSet(phases)
	if phases != "" {
		for _, ph := range p21VolPhaseOrder {
			if ph != "vol21rm" && vol21[ph] {
				mark(ph)
				z.phaseVol21(ph, tag)
			}
		}
		if len(vol21) > 0 {
			mark("vol21rm")
			z.phaseVol21Rm()
		}
	}
	// Этап 2.1, S1 (tests/stand/probe/p21arch.go): только по явному списку фаз.
	for _, ph := range []string{"hist21", "bm21", "bind21", "edge21", "rec21", "rec21off"} {
		if phases != "" && want(ph) {
			mark(ph)
			z.phase21(ph, tag)
		}
	}
	if want("vol") {
		mark("vol")
		z.phaseVol(tag, gap)
	}
	if want("voli") {
		mark("voli")
		z.phaseVolI(tag, gap)
	}
	if want("volrec") {
		mark("volrec")
		z.phaseVolRec(tag, gap)
	}
	if want("volst") {
		mark("volst")
		z.phaseVolSt(tag, gap, z1T2Manual)
	}
	if want("volfmt") {
		mark("volfmt")
		z.phaseVolFmt(tag, gap)
	}
	if want("volfmto") {
		mark("volfmto")
		z.phaseVolFmtObject(tag, gap)
	}
	if want("volfmtro") {
		mark("volfmtro")
		z.phaseVolFmtRO(tag, gap)
	}
	// volfmttr — П-С-39: «в» и «г» Т3 при TRACE на Node1, только явно.
	if phases != "" && want("volfmttr") {
		mark("volfmttr")
		z.phaseVolFmtTrace(tag, gap)
	}
	if want("vol") || want("voli") || want("volrec") || want("volst") || want("volfmt") || want("volfmto") || want("volfmtro") || (phases != "" && want("volfmttr")) || (phases != "" && (want("space") || want("volro"))) || want("volrm") {
		mark("volrm")
		z.phaseVolRm(tag, gap)
	}
	if want("num1") {
		mark("num1")
		z.phaseNumbers(tag, true)
	}
	if want("num2") {
		mark("num2")
		z.phaseNumbers(tag, false)
	}
	mark("cleanup")
	z.cleanup()
	time.Sleep(gap)
	fmt.Println("== итог")
	for _, name := range []string{"Z1", "Z2"} {
		if s := streams[name]; s != nil {
			z.report(s)
		}
	}
	j.note("-", "конец, журнал %s, ошибок шагов %d", path, z.failed)
}

// cleanup удаляет оставшиеся пробные устройства и хранилища по одному.
func (z *z1Probe) cleanup() {
	left := append([]string(nil), z.created...)
	for _, uid := range left {
		typ := "DeviceIpint"
		if strings.Contains(uid, "MultimediaStorage") {
			typ = "MultimediaStorage"
		}
		z.remove(z.n1, "уборка "+uid, [2]string{uid, typ})
	}
}

// П0-6 и шаблон из П13-11: дети hosts/Node1 при пустом списке шаблонов, с одним шаблоном и с назначением.
func (z *z1Probe) phaseTemplate(tag string, gap time.Duration) {
	count := func(label string) {
		us, _ := z.tree(z.n1, label, []string{"hosts/Node1"}, z1Fact)
		if len(us) == 1 {
			var kids []string
			for _, c := range us[0].GetUnits() {
				kids = append(kids, c.GetUid())
			}
			z.say("П0-6 %s: детей hosts/Node1 %d, factory %d: %v", label, len(us[0].GetUnits()), len(us[0].GetFactory()), kids)
		}
	}
	cl := configpb.NewConfigurationServiceClient(z.n1.cc)
	lt := func(label string) {
		c, cancel := z.n1.ctx()
		r, err := cl.ListTemplates(c, &configpb.ListTemplatesRequest{View: configpb.ListTemplatesRequest_VIEW_MODE_FULL})
		cancel()
		z.j.write(map[string]any{"kind": "templates", "stream": "R", "label": label, "resp": z1JSON(r), "err": fmt.Sprint(err)})
		z.say("шаблоны %s: %d (err=%v)", label, len(r.GetItems()), err)
	}
	lt("до")
	count("без шаблонов")
	tid := m1UUID()
	z.do(z.n1, "создать шаблон z1", func(c context.Context) (any, error) {
		return cl.ChangeTemplates(c, &configpb.ChangeTemplatesRequest{Created: []*configpb.Template{{Id: tid, Name: "z1-шаблон-" + tag,
			Unit: z1Unit("", "DeviceIpint", map[string]any{"user": "z1tmpl"})}}})
	})
	lt("после создания")
	count("шаблон есть, назначений нет")
	time.Sleep(5 * time.Second)
	count("шаблон есть, назначений нет, через 5 с")
	t0 := time.Now()
	dev := z.add(z.n1, "создать устройство с assigned_templates", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 шаблон "+tag, nil), tid)
	count("шаблон назначен пробному устройству")
	if dev != "" {
		applied := time.Duration(-1)
		for time.Since(t0) < 60*time.Second {
			us, _ := z.tree(z.n1, "ждать применения шаблона", []string{dev}, z1Mask5)
			if d := z1Find(us, dev); d != nil {
				if v, _ := z1PropStr(d, "user"); v == "z1tmpl" {
					applied = time.Since(t0)
					break
				}
			}
			time.Sleep(time.Second)
		}
		z.say("П13-11: user=z1tmpl из шаблона на устройстве через %v после ответа создания (-1ns — не за 60 с)", applied)
		count("шаблон назначен, через 60 с")
		z.tree(z.n1, "устройство с шаблоном", []string{dev}, z1Mask5)
		z.remove(z.n1, "удалить устройство с шаблоном", [2]string{dev, "DeviceIpint"})
	}
	z.do(z.n1, "удалить шаблон z1", func(c context.Context) (any, error) {
		return cl.ChangeTemplates(c, &configpb.ChangeTemplatesRequest{Removed: []string{tid}})
	})
	lt("после удаления")
	count("шаблон удалён")
	time.Sleep(gap)
}

// П13-3, П13-11, П13-21: модели с привязкой и разными recordingMode, generic и RTSP, детектор вторым вызовом, гонка.
func (z *z1Probe) phaseCreate(tag string, gap time.Duration) (v1, v2, v4 string) {
	before, _ := z.tree(z.n1, "дети Node1 до создания", []string{"hosts/Node1"}, 4)
	known := map[string]bool{}
	if len(before) == 1 {
		for _, c := range before[0].GetUnits() {
			known[c.GetUid()] = true
		}
	}
	bind := func(mode string) map[string]any {
		return map[string]any{"archiveBinding": z1StA, "recordingMode": mode}
	}
	v1 = z.add(z.n1, "V1 Virtual, always, AliceBlue", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 V1 "+tag, bind("always")))
	if v1 != "" {
		z.devSummary(z.n1, "V1 сразу после ответа", v1)
		z.devSummary(z.n2, "V1 через Node2", v1)
	}
	v2 = z.add(z.n1, "V2 Virtual IP server, on_motion, AliceBlue", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 V2 "+tag, map[string]any{"model": "Virtual IP server", "archiveBinding": z1StA, "recordingMode": "on_motion"}))
	if v2 != "" {
		z.devSummary(z.n1, "V2", v2)
	}
	v3 := z.add(z.n1, "V3 TestDevice, on_motion/embedded, AliceBlue", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 V3 "+tag, map[string]any{"model": "TestDevice", "archiveBinding": z1StA, "recordingMode": "on_motion/embedded"}))
	if v3 != "" {
		z.devSummary(z.n1, "V3", v3)
	}
	v4 = z.add(z.n1, "V4 Virtual several streams, без recordingMode, AliceBlue", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 V4 "+tag, map[string]any{"vendor": "Virtual bench", "model": "Virtual several streams", "archiveBinding": z1StA, "recordingMode": ""}))
	if v4 != "" {
		z.devSummary(z.n1, "V4", v4)
	}
	g1 := z.add(z.n1, "G1 Virtual Generic/generic", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 G1 "+tag, map[string]any{"vendor": "Virtual Generic", "model": "generic"}))
	if g1 != "" {
		d := z.devSummary(z.n1, "G1", g1)
		if d != nil {
			mac, ok := z1PropStr(d, "mac_address")
			_, gd := z1PropStr(d, "genericDeviceDescription2")
			z.say("П13-11 G1: mac есть=%v %q, genericDeviceDescription2 есть=%v", ok, mac, gd)
		}
	}
	r1 := z.add(z.n1, "R1 RTSP/1_channel_device", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 R1 "+tag, map[string]any{"vendor": "RTSP", "model": "1_channel_device", "port": int32(554)}))
	if r1 != "" {
		z.devSummary(z.n1, "R1", r1)
	}
	z.ctxRead(z.n1, "П13-3 привязки новых камер", z1StA, "hosts/Node1/DeviceIpint.")
	// Детектор вторым вызовом на V1: виден ли сразу.
	if v1 != "" {
		det := z.add(z.n1, "детектор MotionDetection на V1 вторым вызовом", v1+"/VideoChannel.0", "VideoChannel", "AVDetector",
			map[string]any{"detector": "MotionDetection", "display_name": "З1 детектор V1"})
		if det != "" {
			us, nf := z.tree(z.n1, "детектор сразу", []string{det}, z1Mask5)
			cams := z.cams(z.n1, "V1 с детектором", z1AP(v1, 0))
			nd := 0
			if len(cams) == 1 {
				nd = len(cams[0].GetDetectors())
			}
			z.say("П13-11: детектор %s сразу после ответа — ListUnitsStream найден=%v (not_found=%v), BatchGetCameras детекторов %d", det, len(us) == 1, nf, nd)
		}
	}
	// Поиск после потери ответа (П13-3): по имени среди детей узла.
	all, _ := z.tree(z.n1, "дети Node1 после создания", []string{"hosts/Node1"}, z1Mask5)
	if len(all) == 1 {
		var fresh []string
		match := 0
		for _, c := range all[0].GetUnits() {
			if !known[c.GetUid()] {
				fresh = append(fresh, c.GetUid()+" ["+c.GetType()+"]")
			}
			if c.GetDisplayName() == "З1 V1 "+tag {
				match++
			}
		}
		z.say("П13-3: новые дети hosts/Node1 (устройства, детекторы, макросы): %v", fresh)
		z.say("П13-3 поиск после потери ответа: устройств с именем V1 среди детей Node1 — %d", match)
	}
	// Гонка (П13-11): два клиента создают на одном узле и на разных узлах.
	race := func(label string, a, b *m1Node, nodeA, nodeB string) {
		var wg sync.WaitGroup
		res := make([]string, 2)
		for i, pair := range []struct {
			n    *m1Node
			node string
		}{{a, nodeA}, {b, nodeB}} {
			wg.Add(1)
			go func(i int, n *m1Node, node string) {
				defer wg.Done()
				res[i] = z.add(n, fmt.Sprintf("%s: клиент %d через %s на %s", label, i+1, n.name, node), "hosts/"+node, "Node", "DeviceIpint",
					z1Virtual(fmt.Sprintf("З1 гонка %s %d %s", label, i+1, tag), nil))
			}(i, pair.n, pair.node)
		}
		wg.Wait()
		z.say("П13-11 гонка %s: %v", label, res)
	}
	race("один узел", z.n1, z.n2, "Node1", "Node1")
	race("разные узлы", z.n1, z.n2, "Node1", "Node2")
	time.Sleep(gap)
	return v1, v2, v4
}

// П2-6, П13-13: потоки модели «Virtual several streams».
func (z *z1Probe) phaseStreams(v4 string, gap time.Duration) {
	ch := v4 + "/VideoChannel.0"
	streamsOf := func(label string) {
		us, _ := z.tree(z.n1, label, []string{ch}, z1Mask5)
		if c := z1Find(us, ch); c != nil {
			var ss []string
			for _, s := range c.GetUnits() {
				if s.GetType() == "Streaming" {
					sid, _ := z1PropStr(s, "streaming_id")
					ss = append(ss, fmt.Sprintf("%s ap=%s streaming_id=%s", s.GetUid(), s.GetAccessPoint(), sid))
				}
			}
			z.say("%s: Streaming в ListUnits %d: %v", label, len(ss), ss)
		}
		for _, cam := range z.listCams(z.n1, label+" ListCameras FULL", v4) {
			var vs []string
			for _, s := range cam.GetVideoStreams() {
				vs = append(vs, fmt.Sprintf("stream_acess_point=%s", s.GetStreamAcessPoint()))
			}
			z.say("%s: ListCameras FULL video_streams %d: %v", label, len(vs), vs)
		}
	}
	streamsOf("П2-6 до")
	z.ctxRead(z.n1, "П13-13 привязка V4 до", z1StA, v4+"/")
	us, _ := z.tree(z.n1, "П13-13 resOptions (маска 7), 1", []string{ch}, z1Mask7)
	e1 := ""
	if c := z1Find(us, ch); c != nil {
		e1 = c.GetConfigEtag()
	}
	devBefore, _ := z.tree(z.n1, "etag устройства до", []string{v4}, z1Mask5)
	us2, _ := z.tree(z.n1, "П13-13 resOptions (маска 7), 2", []string{ch}, z1Mask7)
	devAfter, _ := z.tree(z.n1, "etag устройства после", []string{v4}, z1Mask5)
	if c := z1Find(us2, ch); c != nil && len(devBefore) == 1 && len(devAfter) == 1 {
		z.say("П13-13: config_etag канала %q → %q, устройства %q → %q после двух чтений маской 7", e1, c.GetConfigEtag(), devBefore[0].GetConfigEtag(), devAfter[0].GetConfigEtag())
		for _, s := range c.GetUnits() {
			if s.GetType() != "Streaming" {
				continue
			}
			for _, p := range s.GetProperties() {
				if p.GetId() == "resOptions" || p.GetId() == "resolution" || p.GetId() == "fps" {
					z.say("П13-13: %s %s = %s", s.GetUid(), p.GetId(), z1JSON(p))
				}
			}
		}
	}
	fu, _ := z.tree(z.n1, "factory канала", []string{ch}, z1Fact)
	if c := z1Find(fu, ch); c != nil {
		for _, f := range c.GetFactory() {
			z.say("П13-13: factory канала %s: %s", f.GetType(), z1JSON(f))
		}
	}
	// Третий поток: перебор streaming_id 0..4, пока NGP не примет.
	var added string
	for sid := int32(0); sid < 5 && added == ""; sid++ {
		r := z.raw(z.n1, fmt.Sprintf("добавить Streaming streaming_id=%d", sid), &configpb.ChangeConfigRequest{ForceAddUnits: true,
			Added: []*configpb.Unit{{Uid: ch, Type: "VideoChannel", Units: []*configpb.Unit{z1Unit("", "Streaming", map[string]any{"streaming_id": sid})}}}})
		if len(r.GetAdded()) > 0 && len(r.GetFailed()) == 0 {
			added = r.GetAdded()[0]
		}
	}
	z.say("П13-13: response.added нового потока = %q", added)
	streamsOf("П2-6 после добавления потока")
	z.ctxRead(z.n1, "П13-13 привязка V4 после добавления потока", z1StA, v4+"/")
	// Удалить последний поток по фактическому uid (последний Streaming в ListUnits).
	us3, _ := z.tree(z.n1, "канал перед удалением потока", []string{ch}, z1Mask5)
	last := ""
	if c := z1Find(us3, ch); c != nil {
		for _, s := range c.GetUnits() {
			if s.GetType() == "Streaming" {
				last = s.GetUid()
			}
		}
	}
	if added != "" && added != last {
		z.remove(z.n1, "удалить поток по uid из response.added", [2]string{added, "Streaming"})
	}
	if last != "" {
		z.remove(z.n1, "удалить последний поток "+last, [2]string{last, "Streaming"})
	}
	streamsOf("П2-6 после удаления потока")
	z.ctxRead(z.n1, "П13-13 привязка V4 после удаления потока", z1StA, v4+"/")
	time.Sleep(gap)
}

// П11-5, П11-6, П1-7, П11-9.
func (z *z1Probe) phaseEdit(v1, v2 string, gap time.Duration) {
	clear := func(dev string, ch int) {
		chUID := fmt.Sprintf("%s/VideoChannel.%d", dev, ch)
		z.change(z.n1, "display_id канала = Z1CH", chUID, "VideoChannel", map[string]any{"display_id": fmt.Sprintf("Z1CH%d", ch)})
		z.devSummary(z.n1, "П11-5 после Z1CH "+chUID, dev)
		z.change(z.n1, "display_id канала = \"\"", chUID, "VideoChannel", map[string]any{"display_id": ""})
		z.devSummary(z.n1, "П11-5 после очистки "+chUID, dev)
		for _, cam := range z.listCams(z.n1, "П11-5 ListCameras "+chUID, dev) {
			z.say("П11-5 ListCameras %s display_id=%q", cam.GetAccessPoint(), cam.GetDisplayId())
		}
	}
	clear(v1, 0)
	if v2 != "" {
		clear(v2, 1)
	}
	pw := func(label string) {
		us, _ := z.tree(z.n1, label, []string{v1}, z1Mask5)
		if d := z1Find(us, v1); d != nil {
			p, _ := z1PropStr(d, "password")
			u, _ := z1PropStr(d, "useDefaultAuthentication")
			z.say("%s: password=%s атрибуты %s; useDefaultAuthentication=%s", label, p, z1Attrs(d, "password"), u)
		}
	}
	pw("П1-7 до записи пароля")
	z.change(z.n1, "пароль устройства V1 (значение скрыто)", v1, "DeviceIpint", map[string]any{"password": z1Secret})
	pw("П1-7 после записи пароля")
	z.change(z.n1, "пустой пароль V1", v1, "DeviceIpint", map[string]any{"password": ""})
	pw("П11-6 после пустого пароля")
	// П11-9: микрофон любого пробного устройства.
	for _, dev := range []string{v1, v2} {
		if dev == "" {
			continue
		}
		us, _ := z.tree(z.n1, "поиск микрофона", []string{dev}, z1Mask5)
		d := z1Find(us, dev)
		if d == nil {
			continue
		}
		var mic *configpb.UnitDescriptor
		var walk func([]*configpb.UnitDescriptor)
		walk = func(xs []*configpb.UnitDescriptor) {
			for _, x := range xs {
				if x.GetType() == "Microphone" && mic == nil {
					mic = x
				}
				walk(x.GetUnits())
			}
		}
		walk(d.GetUnits())
		if mic == nil {
			var chs []string
			for _, c := range d.GetUnits() {
				if c.GetType() == "VideoChannel" {
					chs = append(chs, c.GetUid())
				}
			}
			cu, _ := z.tree(z.n1, "поиск микрофона в каналах", chs, z1Mask5)
			walk(cu)
		}
		if mic == nil {
			z.say("П11-9: у %s нет Microphone", dev)
			continue
		}
		camB := z.cams(z.n1, "П11-9 камера до", z1AP(dev, 0))
		z.change(z.n1, "Microphone.display_name", mic.GetUid(), "Microphone", map[string]any{"display_name": "З1 микрофон"})
		us2, _ := z.tree(z.n1, "П11-9 после", []string{dev}, z1Mask5)
		camA := z.cams(z.n1, "П11-9 камера после", z1AP(dev, 0))
		same := len(camB) == 1 && len(camA) == 1 && proto.Equal(camB[0], camA[0])
		diff := ""
		if !same && len(camB) == 1 && len(camA) == 1 {
			diff = fmt.Sprintf("до %s\nпосле %s", z1JSON(camB[0]), z1JSON(camA[0]))
		}
		if d2 := z1Find(us2, dev); d2 != nil {
			z.say("П11-9: микрофон %s; config_etag устройства %q → %q; BatchGetCameras без изменений=%v %s", mic.GetUid(), d.GetConfigEtag(), d2.GetConfigEtag(), same, diff)
		}
		break
	}
	time.Sleep(gap)
}

// П1-15, П1-17: две привязки камеры V1, основная, прямой uid ArchiveContext.
func (z *z1Probe) phaseBind(v1 string, gap time.Duration) {
	ap := z1AP(v1, 0)
	ctxB := z.add(z.n1, "вторая привязка V1 → AntiqueWhite (constant_recording=false)", z1StB, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": ap, "constant_recording": false})
	for _, cam := range z.cams(z.n1, "П1-15 камера с двумя привязками", ap) {
		for _, b := range cam.GetArchiveBindings() {
			z.say("П1-15: привязка %s", z1JSON(b))
		}
	}
	us, _ := z.tree(z.n1, "П1-15 устройство V1", []string{v1}, z1Mask5)
	if d := z1Find(us, v1); d != nil {
		for _, p := range d.GetProperties() {
			if strings.Contains(strings.ToLower(p.GetId()), "archive") {
				z.say("П1-15 свойство устройства %s = %s", p.GetId(), z1JSON(p))
			}
		}
		for _, c := range d.GetUnits() {
			for _, p := range c.GetProperties() {
				if strings.Contains(strings.ToLower(p.GetId()), "archive") {
					z.say("П1-15 свойство %s %s = %s", c.GetUid(), p.GetId(), z1JSON(p))
				}
			}
		}
	}
	// Привязки в хранилищах: uid ArchiveContext камеры V1.
	var ctxs []string
	for _, st := range []string{z1StA, z1StB} {
		su, _ := z.tree(z.n1, "П1-17 хранилище "+st, []string{st}, z1Mask5)
		if s := z1Find(su, st); s != nil {
			for _, c := range s.GetUnits() {
				if ref, _ := z1PropStr(c, "camera_ref"); ref == ap || c.GetUid() == ctxB {
					ctxs = append(ctxs, c.GetUid())
					z.say("П1-17: в %s привязка %s [%s] %s", st, c.GetUid(), c.GetType(), z1JSON(c))
				}
			}
		}
	}
	if len(ctxs) == 0 && ctxB != "" {
		ctxs = append(ctxs, ctxB)
	}
	us2, nf := z.tree(z.n1, "П1-17 прямой uid ArchiveContext", ctxs, z1Mask5)
	var found []string
	for _, u := range us2 {
		found = append(found, u.GetUid())
	}
	z.say("П1-17: ListUnitsStream по uid привязок %v — найдено %v, not_found %v", ctxs, found, nf)
	time.Sleep(gap)
}

// П13-5, П13-6: удаление устройства со связями, повтор, смешанное удаление; восстановление.
func (z *z1Probe) phaseRemove(tag, v1, v2, folderA string, gap time.Duration) {
	ap := z1AP(v1, 0)
	z.do(z.n1, "V1 в папку A", func(c context.Context) (any, error) { return z.n1.conn.SetMembership(c, ap, []string{folderA}, nil) })
	before := z.devSummary(z.n1, "П13-5 V1 до удаления", v1)
	oldID := ""
	if before != nil {
		oldID, _ = z1PropStr(before, "display_id")
		if oldID == "" {
			oldID = before.GetDisplayId()
		}
	}
	nodeKids := func(label string) map[string]string {
		us, _ := z.tree(z.n1, label, []string{"hosts/Node1"}, 4)
		out := map[string]string{}
		if len(us) == 1 {
			for _, c := range us[0].GetUnits() {
				out[c.GetUid()] = c.GetType()
			}
		}
		return out
	}
	kb := nodeKids("П13-5 дети Node1 до")
	z.tree(z.n1, "П13-5 хранилища до", []string{z1StA, z1StB}, z1Mask5)
	r := z.remove(z.n1, "удалить V1", [2]string{v1, "DeviceIpint"})
	z.say("П13-5: удаление V1 — added_macros %v, removed_macros %v, failed %d", r.GetAddedMacros(), r.GetRemovedMacros(), len(r.GetFailed()))
	ka := nodeKids("П13-5 дети Node1 после")
	var gone []string
	for uid, t := range kb {
		if _, ok := ka[uid]; !ok {
			gone = append(gone, uid+" ["+t+"]")
		}
	}
	sort.Strings(gone)
	z.say("П13-5: исчезли дети Node1: %v", gone)
	su, _ := z.tree(z.n1, "П13-5 хранилища после", []string{z1StA, z1StB}, z1Mask5)
	left := 0
	for _, s := range su {
		for _, c := range s.GetUnits() {
			if ref, _ := z1PropStr(c, "camera_ref"); strings.HasPrefix(ref, v1+"/") {
				left++
			}
		}
	}
	z.say("П13-5: привязок V1 в хранилищах после удаления — %d", left)
	c, cancel := z.n1.ctx()
	gids, err := z.n1.conn.GroupIDs(c, ap)
	cancel()
	z.say("П13-5: группы удалённой камеры: %v err=%v", gids, err)
	r2 := z.raw(z.n1, "повторно удалить V1", &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: v1, Type: "DeviceIpint"}}})
	z.say("П13-5: повторное удаление — %s", z1JSON(r2))
	// Смешанное удаление: устройство Node1 (если есть), устройство Node2 (гонка), несуществующее Node2.
	var mixed [][2]string
	for _, uid := range z.created {
		if strings.HasPrefix(uid, "hosts/Node2/DeviceIpint.") {
			mixed = append(mixed, [2]string{uid, "DeviceIpint"})
			break
		}
	}
	if v2 != "" {
		mixed = append(mixed, [2]string{v2, "DeviceIpint"})
	}
	mixed = append(mixed, [2]string{"hosts/Node2/DeviceIpint.999", "DeviceIpint"})
	r3 := z.remove(z.n1, "смешанное удаление: Node2, Node1, несуществующий", mixed...)
	z.say("П13-5: смешанное удаление %v — %s", mixed, z1JSON(r3))
	z.tree(z.n1, "после смешанного удаления", func() []string {
		var u []string
		for _, m := range mixed {
			u = append(u, m[0])
		}
		return u
	}(), 0)
	// П13-6: восстановить V1 с прежним display_id.
	if oldID != "" {
		nv := z.add(z.n1, "восстановить V1 с прежним display_id "+oldID, "hosts/Node1", "Node", "DeviceIpint",
			z1Virtual("З1 V1 "+tag, map[string]any{"display_id": oldID, "archiveBinding": z1StA, "recordingMode": "always"}))
		z.say("П13-6: прежний uid %s, новый %s", v1, nv)
		if nv != "" {
			z.devSummary(z.n1, "П13-6 восстановленный V1", nv)
			det := z.add(z.n1, "детектор на восстановленном V1", nv+"/VideoChannel.0", "VideoChannel", "AVDetector",
				map[string]any{"detector": "MotionDetection", "display_name": "З1 детектор V1"})
			z.say("П13-6: новый детектор %s (прежний см. «детектор MotionDetection на V1»)", det)
		}
	}
	// Хранилище с прежним color.
	st := z.add(z.n1, "хранилище Lavender", "hosts/Node1", "Node", "MultimediaStorage", map[string]any{"color": "Lavender", "display_name": "З1 Lavender"})
	if st != "" {
		z.remove(z.n1, "удалить Lavender", [2]string{st, "MultimediaStorage"})
		st2 := z.add(z.n1, "Lavender снова", "hosts/Node1", "Node", "MultimediaStorage", map[string]any{"color": "Lavender", "display_name": "З1 Lavender"})
		z.say("П13-6: хранилище %s → %s", st, st2)
	}
	time.Sleep(gap)
}

// П13-4: создание с занятым display_id — только на пробном устройстве.
func (z *z1Probe) phaseDup(tag, folderA string, gap time.Duration) {
	id := "Z1DUP" + tag
	old := z.add(z.n1, "старое устройство display_id="+id, "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 dup старый "+tag, map[string]any{"display_id": id}))
	if old == "" {
		return
	}
	z.do(z.n1, "старое в папку A", func(c context.Context) (any, error) {
		return z.n1.conn.SetMembership(c, z1AP(old, 0), []string{folderA}, nil)
	})
	z.change(z.n1, "старое: comment", old, "DeviceIpint", map[string]any{"comment": "старый пакет"})
	z.devSummary(z.n1, "П13-4 старое", old)
	time.Sleep(gap)
	nw := z.add(z.n1, "новое устройство с тем же display_id (Virtual IP server)", "hosts/Node1", "Node", "DeviceIpint",
		z1Virtual("З1 dup новый "+tag, map[string]any{"display_id": id, "model": "Virtual IP server"}))
	z.say("П13-4: старый uid %s, ответ на второе создание %q", old, nw)
	time.Sleep(gap)
	d := z.devSummary(z.n1, "П13-4 после второго создания", old)
	if d != nil {
		cm, _ := z1PropStr(d, "comment")
		md, _ := z1PropStr(d, "model")
		z.say("П13-4: под %s имя %q, модель %q, comment %q, детей %d", old, d.GetDisplayName(), md, cm, len(d.GetUnits()))
	}
	z.devSummary(z.n2, "П13-4 через Node2", old)
	time.Sleep(gap)
}

// П13-15: удаление основного хранилища при постоянной и дополнительной записи и без дополнительной.
func (z *z1Probe) phaseMainStorage(tag string, gap time.Duration) {
	st := z.add(z.n1, "хранилище Thistle (основное)", "hosts/Node1", "Node", "MultimediaStorage", map[string]any{"color": "Thistle", "display_name": "З1 Thistle основное"})
	if st == "" {
		return
	}
	v5 := z.add(z.n1, "V5 always → Thistle", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 V5 "+tag, map[string]any{"archiveBinding": st, "recordingMode": "always"}))
	v6 := z.add(z.n1, "V6 always → Thistle, без дополнительной", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 V6 "+tag, map[string]any{"archiveBinding": st, "recordingMode": "always"}))
	if v5 != "" {
		z.add(z.n1, "V5 дополнительная → AliceBlue", z1StA, "MultimediaStorage", "ArchiveContext", map[string]any{"camera_ref": z1AP(v5, 0), "constant_recording": false})
	}
	show := func(label string) {
		for _, cam := range z.cams(z.n1, label, z1AP(v5, 0), z1AP(v6, 0)) {
			z.say("П13-15 %s: %s привязки %s", label, cam.GetAccessPoint(), func() string {
				var s []string
				for _, b := range cam.GetArchiveBindings() {
					s = append(s, string(z1JSON(b)))
				}
				return strings.Join(s, "; ")
			}())
		}
		z.ctxRead(z.n1, label+" AliceBlue", z1StA, "")
		z.ctxRead(z.n1, label+" основное", st, "")
		z.tree(z.n1, label+" V5 V6", []string{v5, v6}, z1Mask5)
	}
	show("до удаления основного")
	r := z.remove(z.n1, "удалить основное хранилище Thistle", [2]string{st, "MultimediaStorage"})
	z.say("П13-15: удаление хранилища — %s", z1JSON(r))
	time.Sleep(gap)
	show("после удаления основного")
	time.Sleep(gap)
}

// Д11-7: один ChangeConfig с правкой устройства, хранилища и несуществующего объекта.
func (z *z1Probe) phaseBatch(gap time.Duration) {
	read := func(label string) {
		us, _ := z.tree(z.n1, label, []string{z1Dev1, z1StA}, 1)
		for _, u := range us {
			z.say("Д11-7 %s: %s имя %q config_etag %s", label, u.GetUid(), u.GetDisplayName(), u.GetConfigEtag())
		}
	}
	read("до")
	r := z.raw(z.n1, "Д11-7: устройство 1 + AliceBlue + несуществующий", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{
		z1Unit(z1Dev1, "DeviceIpint", map[string]any{"display_name": "Главный вход Д11-7"}),
		z1Unit(z1StA, "MultimediaStorage", map[string]any{"display_name": "Archive AliceBlue Д11-7"}),
		z1Unit("hosts/Node1/DeviceIpint.999", "DeviceIpint", map[string]any{"display_name": "нет такого"}),
	}})
	z.say("Д11-7: ответ %s", z1JSON(r))
	read("после")
	time.Sleep(gap)
	z.raw(z.n1, "Д11-7: вернуть имена", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{
		z1Unit(z1Dev1, "DeviceIpint", map[string]any{"display_name": "Главный вход"}),
		z1Unit(z1StA, "MultimediaStorage", map[string]any{"display_name": "Archive AliceBlue"}),
	}})
	read("возврат")
	time.Sleep(gap)
}

// П0-9: номер после удаления наибольшего. num1 — до перезапуска узла, num2 — после.
func (z *z1Probe) phaseNumbers(tag string, first bool) {
	ids := func(label string) []string {
		us, _ := z.tree(z.n1, label, []string{"hosts/Node1"}, 4)
		var out []string
		if len(us) == 1 {
			for _, c := range us[0].GetUnits() {
				if c.GetType() == "DeviceIpint" {
					out = append(out, c.GetUid())
				}
			}
		}
		sort.Strings(out)
		z.say("П0-9 %s: устройства Node1 %v", label, out)
		return out
	}
	ids("до")
	a := z.add(z.n1, "П0-9 устройство A", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 номер A "+tag, nil))
	z.say("П0-9: A = %s", a)
	if first {
		z.remove(z.n1, "П0-9 удалить A (наибольший номер)", [2]string{a, "DeviceIpint"})
		b := z.add(z.n1, "П0-9 устройство B без перезапуска", "hosts/Node1", "Node", "DeviceIpint", z1Virtual("З1 номер B "+tag, nil))
		z.say("П0-9: после удаления A без перезапуска B = %s", b)
		z.remove(z.n1, "П0-9 удалить B", [2]string{b, "DeviceIpint"})
	} else {
		z.remove(z.n1, "П0-9 удалить A после перезапуска", [2]string{a, "DeviceIpint"})
	}
	ids("после")
}
