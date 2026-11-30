package main

// П-С-27 и П-С-28 (docs/dev-notes/проверки-на-стенде.md): права роли u1 к камере при удалении устройства и канала.
// Сценарии — docs/dev-notes/ngp-ответы-стенд-права-удаление.md, раздел 7.
// ЗАПИСЬ. Проба создаёт только пробные устройства с display_id RD<n><метка> (uid hosts/<узел>/DeviceIpint.<display_id>,
// ../ngp.axxon/BL/NativeBL/IpintConfiguratorHelper.cpp:934-942), пишет роли u1 явные права к их точкам и в конце
// возвращает всем этим точкам CAMERA_ACCESS_UNSPECIFIED («наследуется»), затем удаляет устройства.
//   1 — корень DeviceIpint: явное FORBID, удаление, чтение ACL, новое устройство с тем же uid (П-С-27);
//   2 — SetObjectPermissions FULL и UNSPECIFIED к точке без пакета устройства (П-С-28);
//   3 — отдельный VideoChannel.1 модели Virtual IP server: FORBID, удаление канала, канал с channel_id=1 заново (П-С-27);
//   4 — только с -rightsdel-node2: устройство на Node2, удаление через Node1 при остановленной задаче Node2 (П-С-27).
// Печатаются uid, права и тексты отказов, не пароли.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
)

type rightsDelProbe struct {
	*edgeProbe
	role    string
	touched []string // точки, которым в конце возвращается UNSPECIFIED
}

func probeRightsDel(nodes, creds map[string]string, withNode2 bool) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	if n.u1 == "" {
		fail("нет входа u1: CONFIGURATOR_STAND_NARROW_NGP_* в deploy/stand.env")
	}
	e := &edgeProbe{n: n, creds: creds, tag: time.Now().Format("150405"),
		cfg: configpb.NewConfigurationServiceClient(n.cc), dom: domainpb.NewDomainServiceClient(n.cc),
		sec: securitypb.NewSecurityServiceClient(n.cc)}
	p := &rightsDelProbe{edgeProbe: e}
	fmt.Printf("== -rightsdel %s; метка %s; сценарий 4: %v\n", time.Now().Format(time.RFC3339), p.tag, withNode2)
	p.role = p.u1Role()
	if p.role == "" {
		fmt.Println("ИТОГ: роль u1 не найдена однозначно, проба остановлена")
		return
	}
	gp := p.globalPerms(p.role)
	fmt.Printf("доступ роли u1 к камерам по умолчанию: %v\n", gp.GetDefaultCameraAccess())
	defer p.cleanup()
	defer p.restore()

	p.scenarioRoot()
	p.scenarioChannel()
	if withNode2 {
		p.scenarioNode2()
	}
}

func (p *rightsDelProbe) addDev(node, id, model string) string {
	props := z1Virtual("RD "+model+" "+p.tag, map[string]any{"display_id": id, "model": model})
	r := p.raw("admin", fmt.Sprintf("создать %s/%s display_id=%s", node, model, id), &configpb.ChangeConfigRequest{
		ForceAddUnits: true, Added: []*configpb.Unit{{Uid: "hosts/" + node, Type: "Node",
			Units: []*configpb.Unit{z1Unit("", "DeviceIpint", props)}}}})
	for _, uid := range r.GetAdded() {
		if strings.HasPrefix(uid, "hosts/"+node+"/DeviceIpint.") && strings.Count(uid, "/") == 2 {
			p.mu.Lock()
			p.created = append(p.created, uid)
			p.mu.Unlock()
			return uid
		}
	}
	return ""
}

func (p *rightsDelProbe) perms(label, ap string) {
	fmt.Printf("  [admin] ACL %s: %s\n", label, z1JSON(p.objectPerms(p.role, ap)))
}

func (p *rightsDelProbe) set(label, ap string, v securitypb.ECameraAccess) {
	p.touched = append(p.touched, ap)
	p.setCamera(label, p.role, ap, v)
}

// u1Cameras — новый вход u1 и его ListCameras: есть ли камера ap и с каким camera_access.
func (p *rightsDelProbe) u1Cameras(label, ap string) {
	p.relogin()
	c, cancel := p.ctx("u1")
	defer cancel()
	st, err := p.dom.ListCameras(c, &domainpb.ListCamerasRequest{View: domainpb.EViewMode_VIEW_MODE_NO_CHILD_OBJECTS})
	if err != nil {
		fmt.Printf("  [u1] ListCameras %s: ошибка %s\n", label, r1Err(err))
		return
	}
	total := 0
	for {
		r, err := st.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Printf("  [u1] ListCameras %s: ошибка %s\n", label, r1Err(err))
			return
		}
		for _, cam := range r.GetItems() {
			total++
			if cam.GetAccessPoint() == ap {
				fmt.Printf("  [u1] ListCameras %s: %s есть, camera_access=%v (камер всего %d+)\n", label, ap, cam.GetCameraAccess(), total)
				return
			}
		}
	}
	fmt.Printf("  [u1] ListCameras %s: %s нет (камер всего %d)\n", label, ap, total)
}

func (p *rightsDelProbe) exists(uid string) bool {
	r, err := p.list("admin", uid)
	if err != nil {
		fmt.Printf("  [admin] ListUnits %s: ошибка %s\n", uid, r1Err(err))
		return false
	}
	fmt.Printf("  [admin] ListUnits %s: units=%d not_found=%v unreachable=%v\n", uid, len(r.GetUnits()), r.GetNotFoundObjects(), r.GetUnreachableObjects())
	return len(r.GetUnits()) > 0
}

// scenarioRoot — сценарии 1 и 2 раздела 7: корень DeviceIpint и точка без пакета.
func (p *rightsDelProbe) scenarioRoot() {
	p.section("1. Корень DeviceIpint и повтор uid (П-С-27)")
	id := "RD1" + p.tag
	dev := p.addDev("Node1", id, "Virtual")
	if dev == "" {
		fmt.Println("ИТОГ 1: устройство не создано")
		return
	}
	ap := z1AP(dev, 0)
	p.perms("до записи", ap)
	p.set("явное FORBID", ap, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.perms("после FORBID", ap)
	p.u1Cameras("при FORBID", ap)
	p.remove("admin", "удалить устройство", dev, "DeviceIpint")
	p.perms("сразу после удаления", ap)
	p.exists(dev)
	time.Sleep(2 * time.Second)
	p.perms("через 2 с после удаления", ap)
	dev2 := p.addDev("Node1", id, "Virtual")
	fmt.Printf("  uid: было %s, стало %s, совпадают %v\n", dev, dev2, dev == dev2)
	if dev2 != "" {
		p.perms("новое устройство с тем же uid", z1AP(dev2, 0))
		p.u1Cameras("новое устройство", z1AP(dev2, 0))
		p.remove("admin", "удалить новое устройство", dev2, "DeviceIpint")
		time.Sleep(2 * time.Second)
	}

	p.section("2. Точка без пакета устройства (П-С-28)")
	p.exists(dev)
	p.perms("до записи", ap)
	p.set("явное FULL к точке без пакета", ap, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	p.perms("после FULL", ap)
	p.set("UNSPECIFIED к точке без пакета", ap, securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED)
	p.perms("после UNSPECIFIED", ap)
}

// scenarioChannel — сценарий 3: удаление и повторное создание VideoChannel.1.
func (p *rightsDelProbe) scenarioChannel() {
	p.section("3. Отдельный VideoChannel (П-С-27, П-П-1)")
	dev := p.addDev("Node1", "RD3"+p.tag, "Virtual IP server")
	if dev == "" {
		fmt.Println("ИТОГ 3: устройство не создано")
		return
	}
	ch, ap := dev+"/VideoChannel.1", z1AP(dev, 1)
	p.children("дети устройства", dev)
	p.perms("канала 1 до записи", ap)
	p.set("явное FORBID к каналу 1", ap, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.perms("канала 1 после FORBID", ap)
	p.u1Cameras("канал 1 при FORBID", ap)
	p.u1Cameras("канал 0 для сравнения", z1AP(dev, 0))
	p.remove("admin", "удалить VideoChannel.1", ch, "VideoChannel")
	time.Sleep(2 * time.Second)
	p.children("дети после удаления канала", dev)
	p.perms("канала 1 после удаления канала", ap)
	p.raw("admin", "добавить VideoChannel channel_id=1", &configpb.ChangeConfigRequest{Added: []*configpb.Unit{{
		Uid: dev, Type: "DeviceIpint", Units: []*configpb.Unit{z1Unit("", "VideoChannel", map[string]any{"channel_id": int32(1)})}}}})
	time.Sleep(2 * time.Second)
	p.children("дети после повторного канала", dev)
	p.perms("канала 1 после повторного канала", ap)
	p.u1Cameras("новый канал 1", ap)
	p.set("вернуть каналу 1 UNSPECIFIED", ap, securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED)
	p.remove("admin", "удалить устройство", dev, "DeviceIpint")
	time.Sleep(2 * time.Second)
}

func o1JobStatus(node string) string {
	_, body, _ := o1SVCall("GET", "/tasks/ngp/"+node+"/jobs")
	var st map[string]struct{ Desired, Status string }
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		return strings.TrimSpace(body)
	}
	return st[node].Status
}

// scenarioNode2 — сценарий 4: удаление устройства Node2 через Node1 при остановленной задаче Node2.
func (p *rightsDelProbe) scenarioNode2() {
	p.section("4. Недоступный узел камеры (П-С-27)")
	id := "RD4" + p.tag
	dev := p.addDev("Node2", id, "Virtual")
	if dev == "" {
		fmt.Println("ИТОГ 4: устройство на Node2 не создано")
		return
	}
	ap := z1AP(dev, 0)
	p.set("явное FORBID", ap, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.perms("после FORBID", ap)

	code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node2/jobs")
	fmt.Printf("\n[супервизор] DELETE /tasks/ngp/Node2/jobs: %d %.200s %v\n", code, body, err)
	for i := 0; i < 20 && o1JobStatus("Node2") == "running"; i++ {
		time.Sleep(3 * time.Second)
	}
	fmt.Printf("[супервизор] задача Node2: %s\n", o1JobStatus("Node2"))
	time.Sleep(10 * time.Second)
	p.remove("admin", "удалить устройство Node2 при остановленном Node2", dev, "DeviceIpint")
	p.perms("при остановленном Node2", ap)

	code, body, err = o1SVCall("PUT", "/tasks/ngp/Node2/jobs")
	fmt.Printf("\n[супервизор] PUT /tasks/ngp/Node2/jobs: %d %.200s %v\n", code, body, err)
	t0 := time.Now()
	back := false
	for time.Since(t0) < 6*time.Minute {
		time.Sleep(10 * time.Second)
		r, err := p.list("admin", dev)
		if err == nil && len(r.GetUnits()) > 0 {
			back = true
			break
		}
	}
	fmt.Printf("[супервизор] устройство Node2 читается через Node1: %v через %v\n", back, time.Since(t0).Round(time.Second))
	if !back {
		fmt.Println("ИТОГ 4: Node2 не вернулся за 6 мин — восстановить узел вручную (передача, «Восстановление узла»)")
		return
	}
	p.exists(dev)
	p.perms("после запуска Node2", ap)
	p.remove("admin", "удалить устройство при доступном Node2", dev, "DeviceIpint")
	time.Sleep(2 * time.Second)
	p.perms("после удаления при доступном Node2", ap)
	dev2 := p.addDev("Node2", id, "Virtual")
	fmt.Printf("  uid: было %s, стало %s, совпадают %v\n", dev, dev2, dev == dev2)
	if dev2 != "" {
		p.perms("новое устройство на Node2", z1AP(dev2, 0))
		p.u1Cameras("новое устройство на Node2", z1AP(dev2, 0))
		p.remove("admin", "удалить новое устройство Node2", dev2, "DeviceIpint")
		time.Sleep(2 * time.Second)
	}
}

// restore возвращает всем тронутым точкам UNSPECIFIED; к точке без пакета это no-op (Н-П2).
func (p *rightsDelProbe) restore() {
	fmt.Println("\n=== возврат прав u1")
	seen := map[string]bool{}
	for _, ap := range p.touched {
		if seen[ap] {
			continue
		}
		seen[ap] = true
		p.setCamera("UNSPECIFIED", p.role, ap, securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED)
	}
}
