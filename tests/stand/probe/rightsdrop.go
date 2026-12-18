package main

// П-С-183 (docs/dev-notes/проверки-на-стенде.md, Н-251 docs/dev-notes/ngp-ответы-снятие-прав.md): какой одиночный
// ChangeConfig.removed на Node1 снимает явные права ролей к уцелевшим камерам этого узла (находка ПЗ-2 ФВ-1).
// ЗАПИСЬ. Проба создаёт на Node1 три пробные камеры RX<n><метка> (A удаляется, B привязана к пробному хранилищу,
// C — контроль без привязки) и хранилище T1rx<метка> с томом /mnt/diskd/t1-rx*-<метка>.afs (остатки убирает
// -z1 -z1-phases volrm). Ролям u1 и visNarrow пишутся явные права к A, B, C; к камерам стенда права не пишутся,
// их только читают. Шаги — по одному RPC, как шлёт бакенд (internal/opstep/deletion.go:378-408):
//   1 — DeviceIpint A; 2 — ArchiveVolume (remove_file, erase_volume_data); 3 — ArchiveContext B→хранилище;
//   4 — привязка B заново и новый том (без удаления); 5 — MultimediaStorage со стиранием.
// После каждого шага права читаются сразу и через 3 с. В конце правам пробных камер возвращается UNSPECIFIED,
// камеры и хранилище удаляются.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	configpb "configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "configurator-backend/gen/ngp/axxonsoft/bl/security"
)

type rightsDropProbe struct {
	*rightsDelProbe
	roles   map[string]string // имя → id: u1 и visNarrow
	want    map[string]map[string]securitypb.ECameraAccess
	cams    map[string]string // метка → AP
	storage string
	extra   []string // ещё хранилища для уборки (вариант two)
}

func probeRightsDrop(nodes, creds map[string]string, two, emb bool) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	if n.u1 == "" {
		fail("нет входа u1: CONFIGURATOR_STAND_NARROW_NGP_* в deploy/stand.env")
	}
	e := &edgeProbe{n: n, creds: creds, tag: time.Now().Format("150405"),
		cfg: configpb.NewConfigurationServiceClient(n.cc), dom: domainpb.NewDomainServiceClient(n.cc),
		sec: securitypb.NewSecurityServiceClient(n.cc)}
	p := &rightsDropProbe{rightsDelProbe: &rightsDelProbe{edgeProbe: e}, roles: map[string]string{},
		want: map[string]map[string]securitypb.ECameraAccess{}, cams: map[string]string{}}
	fmt.Printf("== -rightsdrop %s; метка %s\n", time.Now().Format(time.RFC3339), p.tag)
	if u1 := p.u1Role(); u1 != "" {
		p.roles["u1"] = u1
	}
	if v := p.roleByName("visNarrow"); v != "" {
		p.roles["visNarrow"] = v
	}
	if len(p.roles) == 0 {
		fmt.Println("ИТОГ: ролей u1 и visNarrow нет, проба остановлена")
		return
	}
	defer p.cleanup()
	defer p.dropStorage()
	defer p.restore()
	if two {
		p.runTwo()
		return
	}
	if emb {
		p.runEmb()
		return
	}
	p.run()
}

func (p *rightsDropProbe) roleByName(name string) string {
	c, cancel := p.ctx("admin")
	defer cancel()
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 1000})
	if err != nil {
		fmt.Printf("ListRoles: ошибка %s\n", r1Err(err))
		return ""
	}
	for _, r := range roles.GetRoles() {
		if r.GetName() == name {
			fmt.Printf("роль %s: id=%s\n", name, r.GetIndex())
			return r.GetIndex()
		}
	}
	return ""
}

func (p *rightsDropProbe) grant(cam string, v securitypb.ECameraAccess) {
	ap := p.cams[cam]
	for name, id := range p.roles {
		p.touched = append(p.touched, ap)
		p.setCameraRetry(name+" "+cam, id, ap, v)
		if p.want[name] == nil {
			p.want[name] = map[string]securitypb.ECameraAccess{}
		}
		p.want[name][cam] = v
	}
}

// check читает права ролей ко всем живым пробным камерам и к двум камерам стенда (ФВ-1) и печатает расхождения.
func (p *rightsDropProbe) check(step string) int {
	lost := 0
	names := make([]string, 0, len(p.roles))
	for name := range p.roles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		id := p.roles[name]
		var line []string
		for _, cam := range []string{"A", "B", "C"} {
			ap, ok := p.cams[cam]
			if !ok {
				continue
			}
			got := p.objectPerms(id, ap).GetCameraAccess()[ap]
			want := p.want[name][cam]
			mark := ""
			if got != want {
				mark = " ≠ " + want.String()
				lost++
			}
			line = append(line, fmt.Sprintf("%s=%v%s", cam, got, mark))
		}
		stand := p.objectPerms(id, fv1ForbidAP).GetCameraAccess()[fv1ForbidAP]
		node2 := p.objectPerms(id, fv1ArchiveAP).GetCameraAccess()[fv1ArchiveAP]
		fmt.Printf("  [%s] %s: %s; стенд FORBID-камера=%v, Node2 Камера3=%v\n", step, name, strings.Join(line, " "), stand, node2)
	}
	return lost
}

func (p *rightsDropProbe) checkTwice(step string) {
	a := p.check(step + ", сразу")
	time.Sleep(3 * time.Second)
	b := p.check(step + ", +3 с")
	p.defaultArchive(step, "B")
	fmt.Printf("ИТОГ шага «%s»: расхождений сразу %d, через 3 с %d\n", step, a, b)
}

// defaultArchive печатает default_archive видеоканала камеры: меняет ли его шаг (путь Н-251, раздел 1, п. 4).
func (p *rightsDropProbe) defaultArchive(step, cam string) {
	ap, ok := p.cams[cam]
	if !ok {
		return
	}
	ch := strings.TrimSuffix(ap, "/SourceEndpoint.video:0:0") + "/VideoChannel.0"
	r, err := p.list("admin", ch)
	if err != nil {
		fmt.Printf("  [%s] %s default_archive: ошибка %s\n", step, cam, r1Err(err))
		return
	}
	for _, u := range r.GetUnits() {
		for _, pr := range u.GetProperties() {
			if pr.GetId() == "default_archive" {
				fmt.Printf("  [%s] %s default_archive=%q\n", step, cam, pr.GetValueString())
				return
			}
		}
	}
	fmt.Printf("  [%s] %s default_archive: свойства нет (units=%d)\n", step, cam, len(r.GetUnits()))
}

func (p *rightsDropProbe) addTo(label, parent, parentType, typ string, props map[string]any, extra ...*configpb.Property) string {
	u := z1Unit("", typ, props)
	u.Properties = append(u.Properties, extra...)
	r := p.raw("admin", label, &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: parent, Type: parentType, Units: []*configpb.Unit{u}}}})
	if len(r.GetAdded()) == 0 {
		return ""
	}
	return r.GetAdded()[0]
}

func (p *rightsDropProbe) addVolume(label, suffix string) string {
	return p.addTo(label, p.storage, "MultimediaStorage", "ArchiveVolume", nil,
		t1S("volume_type", "block", t1S("path", "/mnt/diskd/t1-rx"+suffix+"-"+p.tag+".afs")), t1U("volume_size", t1GiB), t1B("format", true))
}

func (p *rightsDropProbe) erase(label, uid, typ string) *configpb.ChangeConfigResponse {
	return p.raw("admin", label, &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: uid, Type: typ,
		Properties: []*configpb.Property{t1B("remove_file", true), t1B("erase_volume_data", true)}}}})
}

func (p *rightsDropProbe) run() {
	p.section("0. Подготовка: камеры A, B, C, хранилище, том, привязка B")
	for _, cam := range []string{"A", "B", "C"} {
		dev := p.addDev("Node1", "RX"+cam+p.tag, "Virtual")
		if dev == "" {
			fmt.Printf("ИТОГ: камера %s не создана, проба остановлена\n", cam)
			return
		}
		p.cams[cam] = z1AP(dev, 0)
	}
	p.storage = p.addTo("хранилище T1rx", "hosts/Node1", "Node", "MultimediaStorage",
		map[string]any{"color": "T1rx" + p.tag, "display_name": "П-С-183 " + p.tag, "storage_type": "block"})
	if p.storage == "" {
		fmt.Println("ИТОГ: хранилище не создано, проба остановлена")
		return
	}
	vol := p.addVolume("том 1", "1")
	bind := p.addTo("привязка B → T1rx (constant_recording)", p.storage, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p.cams["B"], "constant_recording": true})
	fmt.Printf("  хранилище %s, том %q, привязка %q\n", p.storage, vol, bind)
	time.Sleep(5 * time.Second)
	p.defaultArchive("после привязки", "B")
	p.grant("A", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.grant("B", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.grant("C", securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE)
	time.Sleep(2 * time.Second)
	p.checkTwice("0 исходно")

	p.section("1. Удалить DeviceIpint A")
	devA := strings.TrimSuffix(p.cams["A"], "/SourceEndpoint.video:0:0")
	p.remove("admin", "удалить A", devA, "DeviceIpint")
	delete(p.cams, "A")
	p.checkTwice("1 после A")

	p.section("2. Удалить ArchiveVolume со стиранием")
	if vol != "" {
		p.erase("удалить том 1", vol, "ArchiveVolume")
		p.checkTwice("2 после тома")
	}

	p.section("3. Удалить ArchiveContext B")
	if bind != "" {
		p.remove("admin", "удалить привязку B", bind, "ArchiveContext")
		p.checkTwice("3 после привязки")
	}

	p.section("4. Привязать B заново и добавить том (без удаления)")
	vol2 := p.addVolume("том 2", "2")
	bind2 := p.addTo("привязка B → T1rx заново", p.storage, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p.cams["B"], "constant_recording": true})
	fmt.Printf("  том 2 %q, привязка %q\n", vol2, bind2)
	time.Sleep(5 * time.Second)
	p.checkTwice("4 после новой привязки")
	p.grant("B", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.grant("C", securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE)
	time.Sleep(2 * time.Second)
	p.checkTwice("4 права записаны заново")

	p.section("5. Удалить MultimediaStorage со стиранием (одним RPC)")
	p.erase("удалить хранилище", p.storage, "MultimediaStorage")
	p.storage = ""
	p.checkTwice("5 после хранилища")
	time.Sleep(10 * time.Second)
	p.checkTwice("5 после хранилища, +13 с")
}

func (p *rightsDropProbe) restore() {
	fmt.Println("\n=== возврат прав пробных камер")
	seen := map[string]bool{}
	for _, ap := range p.touched {
		if seen[ap] {
			continue
		}
		seen[ap] = true
		for name, id := range p.roles {
			p.setCamera(name+" UNSPECIFIED", id, ap, securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED)
		}
	}
}

func (p *rightsDropProbe) dropStorage() {
	for _, st := range append([]string{p.storage}, p.extra...) {
		if st != "" {
			p.erase("уборка хранилища "+st, st, "MultimediaStorage")
		}
	}
}

// setCameraRetry повторяет запись права при ошибке: подряд две записи к одному пакету NGP отвечает
// Internal "Operation failed" (П-С-183, первый прогон).
func (p *rightsDropProbe) setCameraRetry(label, role, ap string, v securitypb.ECameraAccess) {
	for i := 1; i <= 4; i++ {
		c, cancel := p.ctx("admin")
		_, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{
			RoleToPermissions: map[string]*securitypb.ObjectsPermissions{role: {CameraAccess: map[string]securitypb.ECameraAccess{ap: v}}}})
		cancel()
		fmt.Printf("[admin] права: %s — %s=%v, попытка %d, ошибка=%v\n", label, ap, v, i, edgeErr(err))
		if err == nil {
			return
		}
		time.Sleep(time.Duration(i) * time.Second)
	}
}

// runTwo — вариант теста consolem «Групповое удаление: хранилище» (../consolem/tests/api-bulk.js:35-43): камера B
// привязана к двум хранилищам, основное удаляется так, как удаляет бакенд: том со стиранием, затем хранилище.
func (p *rightsDropProbe) runTwo() {
	p.section("0. Подготовка: камеры B, C; хранилища S1 и S2 с томами; B привязана к обоим")
	for _, cam := range []string{"B", "C"} {
		dev := p.addDev("Node1", "RX2"+cam+p.tag, "Virtual")
		if dev == "" {
			fmt.Printf("ИТОГ: камера %s не создана, проба остановлена\n", cam)
			return
		}
		p.cams[cam] = z1AP(dev, 0)
	}
	mk := func(n string) string {
		return p.addTo("хранилище T1rx"+n, "hosts/Node1", "Node", "MultimediaStorage",
			map[string]any{"color": "T1rx" + n + p.tag, "display_name": "П-С-183 " + n + " " + p.tag, "storage_type": "block"})
	}
	s1 := mk("a")
	s2 := mk("b")
	if s1 == "" || s2 == "" {
		fmt.Println("ИТОГ: хранилища не созданы, проба остановлена")
		p.extra = []string{s1, s2}
		return
	}
	p.storage, p.extra = s1, []string{s2}
	v1 := p.addVolume("том S1", "a")
	p.storage = s2
	v2 := p.addVolume("том S2", "b")
	p.storage = s1
	b1 := p.addTo("привязка B → S1", s1, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p.cams["B"], "constant_recording": true})
	time.Sleep(3 * time.Second)
	b2 := p.addTo("привязка B → S2", s2, "MultimediaStorage", "ArchiveContext",
		map[string]any{"camera_ref": p.cams["B"], "constant_recording": true})
	fmt.Printf("  S1 %s том %q привязка %q; S2 %s том %q привязка %q\n", s1, v1, b1, s2, v2, b2)
	time.Sleep(5 * time.Second)
	p.defaultArchive("после привязок", "B")
	p.grant("B", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.grant("C", securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE)
	time.Sleep(2 * time.Second)
	p.checkTwice("0 исходно")
	if p.check("0 перед удалением") != 0 {
		fmt.Println("ИТОГ: исходные права не записались, проба остановлена")
		return
	}

	p.section("1. Удалить основное хранилище, как бакенд: том со стиранием, затем хранилище")
	if v1 != "" {
		p.erase("удалить том S1", v1, "ArchiveVolume")
	}
	p.erase("удалить хранилище S1", s1, "MultimediaStorage")
	p.storage = ""
	p.checkTwice("1 после S1")
	time.Sleep(10 * time.Second)
	p.checkTwice("1 после S1, +13 с")
}

// embedded — uid дочернего EmbeddedStorage устройства или "".
func (p *rightsDropProbe) embedded(dev string) string {
	r, err := p.list("admin", dev)
	if err != nil {
		fmt.Printf("  ListUnits %s: ошибка %s\n", dev, r1Err(err))
		return ""
	}
	for _, u := range r.GetUnits() {
		for _, ch := range u.GetUnits() {
			if ch.GetType() == "EmbeddedStorage" {
				return ch.GetUid()
			}
		}
	}
	return ""
}

// runEmb — тест consolem «Групповое удаление: устройства, папка, том» на стенде удаляет том
// hosts/Node1/DeviceIpint.2/MultimediaStorage.0 — встроенное хранилище камеры 2, и её FORBID пропадает.
// Здесь то же прямыми RPC: удалить EmbeddedStorage пробной камеры B, затем добавить его заново (как сброс стенда).
func (p *rightsDropProbe) runEmb() {
	p.section("0. Подготовка: камеры B (со встроенным хранилищем) и C")
	for _, cam := range []string{"B", "C"} {
		dev := p.addDev("Node1", "RX3"+cam+p.tag, "Virtual")
		if dev == "" {
			fmt.Printf("ИТОГ: камера %s не создана, проба остановлена\n", cam)
			return
		}
		p.cams[cam] = z1AP(dev, 0)
	}
	devB := strings.TrimSuffix(p.cams["B"], "/SourceEndpoint.video:0:0")
	p.children("дети B", devB)
	es := p.embedded(devB)
	if es == "" {
		p.addStorage("admin", "добавить EmbeddedStorage к B", devB, nil)
		time.Sleep(2 * time.Second)
		es = p.embedded(devB)
	}
	fmt.Printf("  встроенное хранилище B: %q\n", es)
	if es == "" {
		fmt.Println("ИТОГ: у B нет EmbeddedStorage, проба остановлена")
		return
	}
	p.grant("B", securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.grant("C", securitypb.ECameraAccess_CAMERA_ACCESS_ONLY_ARCHIVE)
	time.Sleep(2 * time.Second)
	p.checkTwice("0 исходно")
	if p.check("0 перед удалением") != 0 {
		fmt.Println("ИТОГ: исходные права не записались, проба остановлена")
		return
	}

	p.section("1. Удалить EmbeddedStorage B")
	p.remove("admin", "удалить EmbeddedStorage B", es, "EmbeddedStorage")
	p.children("дети B после удаления", devB)
	p.checkTwice("1 после EmbeddedStorage")

	p.section("2. Добавить EmbeddedStorage B заново (как сброс стенда)")
	p.addStorage("admin", "добавить EmbeddedStorage к B", devB, nil)
	time.Sleep(2 * time.Second)
	p.children("дети B после добавления", devB)
	p.checkTwice("2 после нового EmbeddedStorage")
}
