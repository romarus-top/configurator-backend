package main

// Волна З4 плана docs/plans/С-проверки-на-стенде.md (ЗАПИСЬ в стенд): детекторы и маски приватности.
// Фаза detmask пробы -z1 (`-z1-phases detmask`). Строки: П2-3, П2-7, П12-8, П12-9, П-С-14, П13а-1…П13а-4.
// Только пробные объекты: устройство Virtual под Node1 с привязкой к AliceBlue, его маски и детекторы.
// Уборка — удаление устройства (каскад) и явное удаление оставшихся детекторов; затем stand_reset.sh.

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	primitivepb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/primitive"
)

// z4Poly — многоугольник из n точек на окружности с центром (cx, cy) и радиусом r (доли кадра).
func z4Poly(n int, cx, cy, r float64) *primitivepb.SimplePolygon {
	p := &primitivepb.SimplePolygon{}
	for i := 0; i < n; i++ {
		a := 2 * math.Pi * float64(i) / float64(n)
		p.Points = append(p.Points, &primitivepb.Point{X: cx + r*math.Cos(a), Y: cy + r*math.Sin(a)})
	}
	return p
}

// z4Mask — Unit PrivacyMask; typ == nil — без свойства privacy_mask_type.
func z4Mask(uid string, poly *primitivepb.SimplePolygon, typ *int32) *configpb.Unit {
	u := &configpb.Unit{Uid: uid, Type: "PrivacyMask"}
	if poly != nil {
		u.Properties = append(u.Properties, &configpb.Property{Id: "privacy_mask", Value: &configpb.Property_ValueSimplePolygon{ValueSimplePolygon: poly}})
	}
	if typ != nil {
		u.Properties = append(u.Properties, &configpb.Property{Id: "privacy_mask_type", Value: &configpb.Property_ValueInt32{ValueInt32: *typ}})
	}
	return u
}

func z4I(v int32) *int32 { return &v }

func z4PolyStr(p *primitivepb.SimplePolygon) string {
	if p == nil {
		return "нет"
	}
	pts := p.GetPoints()
	s := fmt.Sprintf("%d точек", len(pts))
	if len(pts) > 0 {
		s += fmt.Sprintf(", первая (%g, %g)", pts[0].GetX(), pts[0].GetY())
	}
	return s
}

// addMask — added PrivacyMask под каналом; возвращает uid из response.added или "".
func (z *z1Probe) addMask(label, ch string, poly *primitivepb.SimplePolygon, typ *int32) string {
	r := z.raw(z.n1, label, &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: ch, Type: "VideoChannel", Units: []*configpb.Unit{z4Mask("", poly, typ)}}}})
	if len(r.GetAdded()) == 0 || len(r.GetFailed()) > 0 {
		return ""
	}
	return r.GetAdded()[0]
}

// masksTree — маски канала в ListUnitsStream: дети канала и каждая маска своим uid.
func (z *z1Probe) masksTree(label, ch string) []string {
	us, _ := z.tree(z.n1, label+" канал", []string{ch}, z1Mask5)
	c := z1Find(us, ch)
	if c == nil {
		z.say("%s: канал %s не найден", label, ch)
		return nil
	}
	var ms []string
	for _, k := range c.GetUnits() {
		if k.GetType() == "PrivacyMask" {
			ms = append(ms, k.GetUid())
		}
	}
	z.say("%s: ListUnitsStream канала — масок %d, config_etag канала %s", label, len(ms), c.GetConfigEtag())
	if len(ms) == 0 || len(ms) > 4 {
		return ms
	}
	mu, nf := z.tree(z.n1, label+" маски", ms, z1Mask7)
	for _, m := range mu {
		typ, _ := z1PropStr(m, "privacy_mask_type")
		var poly *primitivepb.SimplePolygon
		for _, p := range m.GetProperties() {
			if p.GetId() == "privacy_mask" {
				poly = p.GetValueSimplePolygon()
			}
		}
		z.say("%s: маска %s stripped=%v тип=%s полигон %s config_etag=%s диапазон типа %s", label, m.GetUid(), m.GetStripped(), typ, z4PolyStr(poly), m.GetConfigEtag(), z1Attrs(m, "privacy_mask_type"))
	}
	if len(nf) > 0 {
		z.say("%s: not_found %v", label, nf)
	}
	return ms
}

// masksCam — Camera.privacy_mask в BatchGetCameras и ListCameras.
func (z *z1Probe) masksCam(label, ap, prefix string) int {
	n := -1
	for _, cam := range z.cams(z.n1, label+" BatchGetCameras", ap) {
		n = len(cam.GetPrivacyMask())
		var parts []string
		for _, m := range cam.GetPrivacyMask() {
			parts = append(parts, fmt.Sprintf("%s:%s:%s", m.GetId(), m.GetValue().GetType(), z4PolyStr(m.GetValue().GetValue())))
		}
		if len(parts) > 4 {
			parts = append(parts[:4], "…")
		}
		z.say("%s: BatchGetCameras privacy_mask — %d %v", label, n, parts)
	}
	for _, cam := range z.listCams(z.n1, label+" ListCameras", prefix) {
		z.say("%s: ListCameras %s privacy_mask — %d", label, cam.GetAccessPoint(), len(cam.GetPrivacyMask()))
	}
	return n
}

// waitMasks — опрос BatchGetCameras до want масок (задержка обновления предложения), не дольше limit.
func (z *z1Probe) waitMasks(label, ap string, want int, limit time.Duration) {
	t0 := time.Now()
	last := -1
	for time.Since(t0) < limit {
		n, err := z4CountMasks(z.n1, ap)
		if err == nil {
			last = n
			if last == want {
				z.say("%s: BatchGetCameras показал %d масок через %d мс", label, want, time.Since(t0).Milliseconds())
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	z.say("%s: за %v BatchGetCameras не показал %d масок, последнее %d", label, limit, want, last)
}

// unitEtag — config_etag объекта своим uid.
func (z *z1Probe) unitEtag(label, uid string) string {
	us, nf := z.tree(z.n1, label, []string{uid}, z1Mask5)
	if u := z1Find(us, uid); u != nil {
		return u.GetConfigEtag()
	}
	return fmt.Sprintf("нет (not_found=%v)", nf)
}

// detLine — Camera.detectors: тип, родитель, группы, access_point.
func (z *z1Probe) detLine(label, ap string) {
	for _, cam := range z.cams(z.n1, label, ap) {
		z.say("%s: Camera.detectors — %d", label, len(cam.GetDetectors()))
		for _, d := range cam.GetDetectors() {
			z.say("%s:   %s type=%q type_name=%q parent=%q display_id=%q name=%q groups=%v enabled=%v activated=%v",
				label, d.GetAccessPoint(), d.GetType(), d.GetTypeName(), d.GetParentDetector(), d.GetDisplayId(), d.GetDisplayName(), d.GetGroups(), d.GetEnabled(), d.GetIsActivated())
		}
	}
}

// subtree — объект своим uid с детьми: свойства detector и display_name у детей.
func (z *z1Probe) subtree(label, uid string) {
	us, nf := z.tree(z.n1, label, []string{uid}, z1Mask5)
	u := z1Find(us, uid)
	if u == nil {
		z.say("%s: %s не найден (not_found=%v)", label, uid, nf)
		return
	}
	det, _ := z1PropStr(u, "detector")
	name, _ := z1PropStr(u, "display_name")
	z.say("%s: %s [%s] detector=%q display_name=%q config_etag=%s детей %d", label, uid, u.GetType(), det, name, u.GetConfigEtag(), len(u.GetUnits()))
	for _, line := range z1Children(u, 1) {
		z.say("%s: %s", label, line)
	}
}

// phaseDetMask — П13а-1…П13а-4, затем П-С-14, П12-8, П12-9, П2-3, П2-7.
func (z *z1Probe) phaseDetMask(tag string, gap time.Duration) {
	props := z1Virtual("З4 D "+tag, map[string]any{"archiveBinding": z1StA, "recordingMode": "always"})
	d := z.add(z.n1, "D Virtual, always, AliceBlue", "hosts/Node1", "Node", "DeviceIpint", props)
	if d == "" {
		z.say("З4: устройство не создано, фаза прервана")
		return
	}
	ch := d + "/VideoChannel.0"
	ap := z1AP(d, 0)
	z.devSummary(z.n1, "D сразу", d)
	time.Sleep(gap)
	z.z4Masks(d, ch, ap, gap)
	z.z4Detectors(tag, d, ch, ap, gap)
}

func (z *z1Probe) z4Masks(d, ch, ap string, gap time.Duration) {
	// П13а-1: добавить, изменить, удалить.
	e0 := z.unitEtag("П13а-1 канал до маски", ch)
	m1 := z.addMask("П13а-1 добавить маску: 4 точки, тип 1 (Mosaic)", ch, z4Poly(4, 0.3, 0.3, 0.1), z4I(1))
	z.say("П13а-1: response.added = %q", m1)
	time.Sleep(gap)
	e1 := z.unitEtag("П13а-1 канал после добавления", ch)
	z.say("П13а-1: config_etag канала %s → %s", e0, e1)
	z.masksTree("П13а-1 после добавления", ch)
	z.masksCam("П13а-1 после добавления", ap, d+"/")
	if m1 == "" {
		z.say("П13а-1: маска не создана, проверки масок прерваны")
		return
	}
	z.raw(z.n1, "П13а-1 изменить маску: 5 точек и тип 1", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z4Mask(m1, z4Poly(5, 0.4, 0.4, 0.1), z4I(1))}})
	time.Sleep(gap)
	e2 := z.unitEtag("П13а-1 канал после правки", ch)
	z.say("П13а-1: правка маски — config_etag канала %s → %s, маски %s", e1, e2, z.unitEtag("П13а-1 маска после правки", m1))
	z.masksTree("П13а-1 после правки", ch)
	z.masksCam("П13а-1 после правки", ap, d+"/")

	// П13а-4: правка только полигона без типа; затем значения типа вне 0/1; правка только типа.
	z.raw(z.n1, "П13а-4 изменить только полигон без privacy_mask_type", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z4Mask(m1, z4Poly(6, 0.4, 0.4, 0.1), nil)}})
	time.Sleep(gap)
	z.masksTree("П13а-4 после правки без типа", ch)
	z.masksCam("П13а-4 после правки без типа", ap, d+"/")
	for _, t := range []int32{2, -1, 7} {
		z.raw(z.n1, fmt.Sprintf("П13а-4 тип %d", t), &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z4Mask(m1, z4Poly(6, 0.4, 0.4, 0.1), z4I(t))}})
		z.masksTree(fmt.Sprintf("П13а-4 после типа %d", t), ch)
	}
	z.raw(z.n1, "П13а-4 изменить только тип 1 без полигона", &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z4Mask(m1, nil, z4I(1))}})
	z.masksTree("П13а-4 после правки только типа", ch)
	time.Sleep(gap)
	z.masksCam("П13а-4 итог", ap, d+"/")

	// Камера включена: ListCameras у полной (не incomplete) камеры.
	z.change(z.n1, "D включить", d, "DeviceIpint", map[string]any{"enabled": true})
	time.Sleep(2 * gap)
	z.masksCam("П13а-1 включённая камера", ap, d+"/")

	z.remove(z.n1, "П13а-1 удалить маску", [2]string{m1, "PrivacyMask"})
	time.Sleep(gap)
	z.say("П13а-1: удаление — config_etag канала %s", z.unitEtag("П13а-1 канал после удаления", ch))
	z.masksTree("П13а-1 после удаления", ch)
	z.masksCam("П13а-1 после удаления", ap, d+"/")

	// П13а-2: пределы точек и координат.
	nan, inf := math.NaN(), math.Inf(1)
	cases := []struct {
		label string
		poly  *primitivepb.SimplePolygon
	}{
		{"2 точки", z4Poly(2, 0.5, 0.5, 0.1)},
		{"3 точки", z4Poly(3, 0.5, 0.5, 0.1)},
		{"64 точки", z4Poly(64, 0.5, 0.5, 0.1)},
		{"65 точек", z4Poly(65, 0.5, 0.5, 0.1)},
		{"500 точек", z4Poly(500, 0.5, 0.5, 0.1)},
		{"координаты вне 0–1 (-0.5…1.5)", z4Poly(4, 0.5, 0.5, 1.0)},
		{"координаты 10 и -10", &primitivepb.SimplePolygon{Points: []*primitivepb.Point{{X: -10, Y: -10}, {X: 10, Y: -10}, {X: 10, Y: 10}}}},
		{"NaN", &primitivepb.SimplePolygon{Points: []*primitivepb.Point{{X: nan, Y: 0.1}, {X: 0.2, Y: nan}, {X: 0.3, Y: 0.3}}}},
		{"Inf", &primitivepb.SimplePolygon{Points: []*primitivepb.Point{{X: inf, Y: 0.1}, {X: 0.2, Y: -inf}, {X: 0.3, Y: 0.3}}}},
		{"пустой полигон", &primitivepb.SimplePolygon{}},
		{"без свойства privacy_mask", nil},
	}
	var made []string
	for _, c := range cases {
		uid := z.addMask("П13а-2 маска: "+c.label, ch, c.poly, z4I(0))
		z.say("П13а-2: %s → added %q", c.label, uid)
		if uid != "" {
			made = append(made, uid)
			us, _ := z.tree(z.n1, "П13а-2 чтение "+c.label, []string{uid}, z1Mask5)
			if m := z1Find(us, uid); m != nil {
				for _, p := range m.GetProperties() {
					if p.GetId() == "privacy_mask" {
						z.say("П13а-2: %s — сохранено %s", c.label, z4PolyStr(p.GetValueSimplePolygon()))
					}
				}
			}
		}
	}
	time.Sleep(gap)
	z.masksCam("П13а-2 после пределов точек", ap, d+"/")
	if len(made) > 0 {
		var rm [][2]string
		for _, u := range made {
			rm = append(rm, [2]string{u, "PrivacyMask"})
		}
		z.remove(z.n1, "П13а-2 удалить маски пределов точек", rm...)
	}

	// П13а-2: число областей — 16, 99, 100, 101; factory PrivacyMask у канала.
	factoryHas := func(label string) {
		us, _ := z.tree(z.n1, label, []string{ch}, z1Fact)
		has := false
		if c := z1Find(us, ch); c != nil {
			for _, f := range c.GetFactory() {
				if f.GetType() == "PrivacyMask" {
					has = true
				}
			}
		}
		z.say("%s: factory PrivacyMask у канала есть=%v", label, has)
	}
	var all []string
	for i := 1; i <= 101; i++ {
		x := 0.05 + 0.09*float64((i-1)%10)
		y := 0.05 + 0.09*float64((i-1)/10%10)
		uid := z.addMask(fmt.Sprintf("П13а-2 область %d", i), ch, z4Poly(3, x, y, 0.03), z4I(int32(i%2)))
		if uid == "" {
			z.say("П13а-2: область %d отклонена", i)
		} else {
			all = append(all, uid)
		}
		switch i {
		case 16, 99, 100:
			z.say("П13а-2: после области %d масок создано %d", i, len(all))
			factoryHas(fmt.Sprintf("П13а-2 factory после %d", i))
		}
	}
	factoryHas("П13а-2 factory после 101")
	z.masksTree("П13а-2 после 101 попытки", ch)
	z.waitMasks("П13а-2 предложение после 101 попытки", ap, len(all), 15*time.Second)
	z.masksCam("П13а-2 после 101 попытки", ap, d+"/")

	// П13а-3: удалить все маски одним removed.
	if len(all) > 0 {
		var rm [][2]string
		for _, u := range all {
			rm = append(rm, [2]string{u, "PrivacyMask"})
		}
		t0 := time.Now()
		r := z.remove(z.n1, fmt.Sprintf("П13а-3 удалить все %d масок одним removed", len(all)), rm...)
		z.say("П13а-3: ответ за %d мс, failed %d", time.Since(t0).Milliseconds(), len(r.GetFailed()))
		z.waitMasks("П13а-3 предложение после удаления всех", ap, 0, 15*time.Second)
	}
	z.masksTree("П13а-3 после удаления всех", ch)
	z.masksCam("П13а-3 после удаления всех", ap, d+"/")
	// Пустой removed.
	z.raw(z.n1, "П13а-3 пустой ChangeConfig", &configpb.ChangeConfigRequest{})
	z.change(z.n1, "D выключить", d, "DeviceIpint", map[string]any{"enabled": false})
	time.Sleep(gap)
}

func (z *z1Probe) z4Detectors(tag, d, ch, ap string, gap time.Duration) {
	z.ctxRead(z.n1, "П12-9 привязки до детекторов", z1StA, d+"/")
	eDev0, eCh0 := z.unitEtag("П12-9 устройство до", d), z.unitEtag("П12-9 канал до", ch)

	// П-С-14, П12-8: трекер SceneDescription с заданным клиентом uid.
	given := "hosts/Node1/AVDetector.77777"
	r := z.raw(z.n1, "П-С-14 трекер SceneDescription (клиентский uid "+given+")", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: ch, Type: "VideoChannel", Units: []*configpb.Unit{
			z1Unit(given, "AVDetector", map[string]any{"detector": "SceneDescription", "display_name": "З4 трекер " + tag})}}}})
	tr := ""
	if len(r.GetAdded()) > 0 {
		tr = r.GetAdded()[0]
	}
	z.say("П12-8: заданный uid %q, response.added %q", given, tr)
	if tr == "" {
		z.say("П-С-14: трекер не создан, проверки детекторов прерваны")
		return
	}
	z.subtree("П-С-14 трекер", tr)
	// П12-8: поиск ребёнка канала после потери ответа — дети канала с detector и display_name.
	us, _ := z.tree(z.n1, "П12-8 дети канала", []string{ch}, z1Mask5)
	if c := z1Find(us, ch); c != nil {
		for _, k := range c.GetUnits() {
			if k.GetType() == "AVDetector" || k.GetType() == "DetectorEx" || k.GetType() == "AppDataDetector" {
				det, _ := z1PropStr(k, "detector")
				name, _ := z1PropStr(k, "display_name")
				z.say("П12-8: ребёнок канала %s [%s] stripped=%v detector=%q display_name=%q", k.GetUid(), k.GetType(), k.GetStripped(), det, name)
			}
		}
	}

	// П-С-14: factory AppDataDetector под трекером.
	fu, _ := z.tree(z.n1, "П-С-14 factory трекера", []string{tr}, z1Fact)
	var subs []string
	if t := z1Find(fu, tr); t != nil {
		for _, f := range t.GetFactory() {
			var ids []string
			for _, p := range f.GetProperties() {
				ids = append(ids, p.GetId())
				if p.GetId() == "detector" {
					for _, it := range p.GetEnumConstraint().GetItems() {
						subs = append(subs, it.GetValueString())
						z.say("П-С-14: factory %s detector %q — %q", f.GetType(), it.GetValueString(), it.GetName())
					}
				}
			}
			z.say("П-С-14: factory %s у трекера, свойства %v", f.GetType(), ids)
		}
	}
	// Свойства factory CrossOneLine с диапазонами: создать и прочитать с маской 7.
	line := z.add(z.n1, "П-С-14 поддетектор AppDataDetector CrossOneLine", tr, "AVDetector", "AppDataDetector",
		map[string]any{"detector": "CrossOneLine", "display_name": "З4 линия " + tag})
	z.say("П-С-14: CrossOneLine → %q", line)
	if line != "" {
		lu, _ := z.tree(z.n1, "П-С-14 CrossOneLine с диапазонами", []string{line}, z1Mask7)
		if l := z1Find(lu, line); l != nil {
			var props []string
			for _, p := range l.GetProperties() {
				v, _ := z1PropStr(l, p.GetId())
				if len(v) > 60 {
					v = v[:60] + "…"
				}
				props = append(props, p.GetId()+"="+v)
			}
			sort.Strings(props)
			z.say("П-С-14: CrossOneLine свойства: %s", strings.Join(props, "; "))
		}
	}
	z.subtree("П-С-14 трекер с поддетектором", tr)
	z.subtree("П-С-14 канал с детекторами", ch)
	time.Sleep(gap)
	z.detLine("П-С-14 BatchGetCameras", ap)
	for _, cam := range z.listCams(z.n1, "П-С-14 ListCameras", d+"/") {
		var dets []string
		for _, dd := range cam.GetDetectors() {
			dets = append(dets, dd.GetAccessPoint()+" parent="+dd.GetParentDetector())
		}
		z.say("П-С-14 ListCameras: %s детекторы %v", cam.GetAccessPoint(), dets)
	}

	// П2-3: каждый поддетектор factory — группы в Camera.detectors.
	var extra [][2]string
	for _, s := range subs {
		if s == "CrossOneLine" {
			continue
		}
		u := z.add(z.n1, "П2-3 поддетектор "+s, tr, "AVDetector", "AppDataDetector", map[string]any{"detector": s, "display_name": "З4 " + s})
		if u != "" {
			extra = append(extra, [2]string{u, "AppDataDetector"})
		}
	}
	// П2-7: внешний DetectorEx и встроенный Detector.
	ex := z.add(z.n1, "П2-7 DetectorEx ExternalDetector", ch, "VideoChannel", "DetectorEx", map[string]any{"detector": "ExternalDetector", "display_name": "З4 внешний"})
	z.say("П2-7: DetectorEx → %q", ex)
	bi := z.add(z.n1, "П2-7 встроенный Detector (detector_name=MotionDetection)", ch, "VideoChannel", "Detector", map[string]any{"detector_name": "MotionDetection"})
	z.say("П2-7: встроенный Detector → %q", bi)
	time.Sleep(gap)
	z.detLine("П2-3 П2-7 BatchGetCameras со всеми детекторами", ap)
	z.subtree("П2-7 канал со всеми детекторами", ch)
	if len(extra) > 0 {
		z.remove(z.n1, "П2-3 удалить поддетекторы, кроме CrossOneLine", extra...)
	}
	if ex != "" {
		z.remove(z.n1, "П2-7 удалить DetectorEx", [2]string{ex, "DetectorEx"})
	}
	if bi != "" {
		z.remove(z.n1, "П2-7 удалить встроенный Detector", [2]string{bi, "Detector"})
	}

	// П12-9: переименование AVDetector и AppDataDetector — config_etag детектора, канала и устройства.
	eTr1, eCh1, eDev1 := z.unitEtag("П12-9 трекер до переименования", tr), z.unitEtag("П12-9 канал до переименования", ch), z.unitEtag("П12-9 устройство до переименования", d)
	z.say("П12-9: config_etag до детекторов: устройство %s, канал %s; после создания: устройство %s, канал %s", eDev0, eCh0, eDev1, eCh1)
	z.change(z.n1, "П12-9 переименовать AVDetector", tr, "AVDetector", map[string]any{"display_name": "З4 трекер переименован " + tag})
	eTr2, eCh2, eDev2 := z.unitEtag("П12-9 трекер после", tr), z.unitEtag("П12-9 канал после", ch), z.unitEtag("П12-9 устройство после", d)
	z.say("П12-9: переименование AVDetector — трекер %s → %s, канал %s → %s, устройство %s → %s", eTr1, eTr2, eCh1, eCh2, eDev1, eDev2)
	if line != "" {
		eL1 := z.unitEtag("П12-9 CrossOneLine до", line)
		z.change(z.n1, "П12-9 переименовать AppDataDetector", line, "AppDataDetector", map[string]any{"display_name": "З4 линия переименована " + tag})
		z.say("П12-9: переименование AppDataDetector — поддетектор %s → %s, трекер %s → %s, канал %s → %s",
			eL1, z.unitEtag("П12-9 CrossOneLine после", line), eTr2, z.unitEtag("П12-9 трекер после поддетектора", tr), eCh2, z.unitEtag("П12-9 канал после поддетектора", ch))
	}
	time.Sleep(gap)
	z.ctxRead(z.n1, "П12-9 привязки с детекторами", z1StA, d+"/")

	// П12-9: удалить трекер с поддетектором; повторить removed.
	rr := z.remove(z.n1, "П12-9 удалить трекер", [2]string{tr, "AVDetector"})
	z.say("П12-9: удаление трекера — removed_macros %v, failed %d", rr.GetRemovedMacros(), len(rr.GetFailed()))
	time.Sleep(gap)
	_, nf := z.tree(z.n1, "П12-9 после удаления трекера", []string{tr, line}, z1Mask5)
	z.say("П12-9: после удаления трекера not_found=%v", nf)
	z.ctxRead(z.n1, "П12-9 привязки после удаления", z1StA, d+"/")
	z.detLine("П12-9 BatchGetCameras после удаления", ap)
	z.subtree("П12-9 канал после удаления", ch)
	rep := z.raw(z.n1, "П12-9 повторить removed трекера", &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: tr, Type: "AVDetector"}}})
	z.say("П12-9: повтор removed — failed %s", z1JSON(rep))
	if line != "" {
		rep2 := z.raw(z.n1, "П12-9 removed поддетектора после каскада", &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: line, Type: "AppDataDetector"}}})
		z.say("П12-9: removed поддетектора после каскада — %s", z1JSON(rep2))
	}

	// П-С-14: каскад при удалении камеры.
	tr2 := z.add(z.n1, "П-С-14 трекер 2", ch, "VideoChannel", "AVDetector", map[string]any{"detector": "SceneDescription", "display_name": "З4 трекер 2 " + tag})
	line2 := ""
	if tr2 != "" {
		line2 = z.add(z.n1, "П-С-14 CrossOneLine 2", tr2, "AVDetector", "AppDataDetector", map[string]any{"detector": "CrossOneLine", "display_name": "З4 линия 2 " + tag})
	}
	z.say("П-С-14: перед удалением камеры трекер %q, поддетектор %q", tr2, line2)
	time.Sleep(gap)
	rd := z.remove(z.n1, "П-С-14 удалить устройство D", [2]string{d, "DeviceIpint"})
	z.say("П-С-14: удаление устройства — removed_macros %v, failed %d", rd.GetRemovedMacros(), len(rd.GetFailed()))
	time.Sleep(2 * gap)
	left := []string{}
	for _, u := range []string{tr2, line2} {
		if u != "" {
			left = append(left, u)
		}
	}
	if len(left) > 0 {
		us, nf := z.tree(z.n1, "П-С-14 после удаления камеры", left, z1Mask5)
		var found []string
		for _, u := range us {
			found = append(found, u.GetUid())
		}
		z.say("П-С-14: после удаления камеры найдены %v, not_found %v", found, nf)
		// Уборка: оставшиеся детекторы удалить явно.
		for _, u := range us {
			z.remove(z.n1, "уборка детектора "+u.GetUid(), [2]string{u.GetUid(), u.GetType()})
		}
	}
}

// z4CountMasks — число масок камеры в BatchGetCameras без записи в журнал (опрос).
func z4CountMasks(n *m1Node, ap string) (int, error) {
	c, cancel := n.ctx()
	defer cancel()
	cs, err := domainpb.NewDomainServiceClient(n.cc).BatchGetCameras(c, &domainpb.BatchGetCamerasRequest{Items: []*domainpb.ResourceLocator{{AccessPoint: ap}}})
	if err != nil {
		return 0, err
	}
	cnt := -1
	for {
		r, e := cs.Recv()
		if e != nil {
			if errors.Is(e, io.EOF) {
				break
			}
			return 0, e
		}
		for _, cam := range r.GetItems() {
			cnt = len(cam.GetPrivacyMask())
		}
	}
	if cnt < 0 {
		return 0, fmt.Errorf("камера %s не найдена", ap)
	}
	return cnt, nil
}
