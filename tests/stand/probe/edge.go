package main

// Волна Е1 плана docs/plans/С-встроенные-хранилища.md: встроенное хранилище устройства (EmbeddedStorage) на стенде.
// ЗАПИСЬ. Проба создаёт на Node1 пробные устройства «Е1 …» (Virtual/Virtual и Virtual/Virtual several streams),
// читает и правит их EmbeddedStorage.0, проверяет границы, повторный added, removed и added, П-С-22 (модель без
// embeddedStorageRef), П-С-23 (ListArchives при выключенном устройстве и без хранилища) и П-С-24 по В-Е2: роли u1
// на время пробы выдаются FEATURE_ACCESS_DEVICES_SETUP и CAMERA_ACCESS_FULL к пробной камере, затем права
// возвращаются как было (и при сбое — через defer). Всё время открыт PullEvents администратора на Node1 со всеми
// типами; после каждого шага печатаются события, где встречается uid пробного устройства. В конце пробные
// устройства удаляются. Печатаются uid, свойства хранилища, коды и тексты отказов, не пароли.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

const edgeAlice = "hosts/Node1/MultimediaStorage.AliceBlue"

type edgeProbe struct {
	n     *r2Node
	creds map[string]string
	cfg   configpb.ConfigurationServiceClient
	dom   domainpb.DomainServiceClient
	sec   securitypb.SecurityServiceClient
	tag   string

	mu      sync.Mutex
	events  []string // все события после прошлого drain
	watch   []string // uid пробных устройств
	evTotal int
	created []string
}

func probeEdge(nodes, creds map[string]string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	if n.u1 == "" {
		fail("нет входа u1: CONFIGURATOR_STAND_NARROW_NGP_* в deploy/stand.env")
	}
	p := &edgeProbe{n: n, creds: creds, tag: time.Now().Format("150405"),
		cfg: configpb.NewConfigurationServiceClient(n.cc), dom: domainpb.NewDomainServiceClient(n.cc),
		sec: securitypb.NewSecurityServiceClient(n.cc)}
	fmt.Printf("== -edge %s; метка %s\n", time.Now().Format(time.RFC3339), p.tag)
	stop := p.openEvents()
	defer stop()
	defer p.cleanup()

	dev := p.addDevice("подготовка: устройство Virtual/Virtual, enabled=false", "Virtual", "Virtual")
	if dev == "" {
		fmt.Println("ИТОГ: пробное устройство не создано, проба остановлена")
		return
	}
	es, ap := dev+"/EmbeddedStorage.0", dev+"/MultimediaStorage.0"
	p.drain("создание устройства")

	p.section("1. Свойства по умолчанию (Н-Е1)")
	p.children("дети устройства", dev)
	p.showStorage("admin", "по uid", es)
	p.showByAP("admin", "по точке доступа", ap)
	p.archives("ListArchives, устройство выключено, хранилище enabled=false", dev)

	p.section("2. Правка свойств и границы (Н-Е1)")
	p.change("admin", "enabled=true", es, map[string]any{"enabled": true})
	p.showStorage("admin", "после enabled=true", es)
	p.drain("enabled=true")
	p.archives("ListArchives, устройство выключено, хранилище enabled=true (П-С-23)", dev)
	p.change("admin", "display_name, cacheDepth=5, cacheUpdatePeriod=60", es,
		map[string]any{"display_name": "Е1 встроенное " + p.tag, "cacheDepth": int32(5), "cacheUpdatePeriod": int32(60)})
	p.showStorage("admin", "после правки трёх свойств", es)
	p.drain("три свойства")
	for _, c := range []struct {
		id string
		v  int32
	}{{"cacheDepth", 365}, {"cacheDepth", 366}, {"cacheDepth", -1}, {"cacheUpdatePeriod", 86400}, {"cacheUpdatePeriod", 86401}, {"cacheUpdatePeriod", -1}} {
		p.change("admin", fmt.Sprintf("граница %s=%d", c.id, c.v), es, map[string]any{c.id: c.v})
	}
	p.change("admin", "неизвестное свойство noSuchProp", es, map[string]any{"noSuchProp": "x"})
	p.showStorage("admin", "после границ", es)
	p.drain("границы")

	p.section("3. Устройство включено, хранилище включено и выключено (Н-Е4, П-С-23)")
	p.change("admin", "устройство enabled=true", dev, map[string]any{"enabled": true}, "DeviceIpint")
	time.Sleep(3 * time.Second)
	p.drain("устройство включено")
	p.archives("ListArchives, устройство и хранилище включены", dev)
	p.change("admin", "хранилище enabled=false", es, map[string]any{"enabled": false})
	time.Sleep(3 * time.Second)
	p.showStorage("admin", "после enabled=false", es)
	p.drain("хранилище выключено")
	p.archives("ListArchives, устройство включено, хранилище выключено", dev)
	p.change("admin", "хранилище enabled=true", es, map[string]any{"enabled": true})
	time.Sleep(3 * time.Second)
	p.drain("хранилище включено")

	p.section("4. Повторный added, removed, added (Н-Е5)")
	p.addStorage("admin", "повторный added EmbeddedStorage при существующем", dev, nil)
	p.children("дети после повторного added", dev)
	p.drain("повторный added")
	p.remove("admin", "removed EmbeddedStorage.0", es, "EmbeddedStorage")
	time.Sleep(2 * time.Second)
	p.children("дети после removed", dev)
	p.factory("factory после removed", dev)
	p.showStorage("admin", "по uid после removed", es)
	p.showByAP("admin", "по точке после removed", ap)
	p.drain("removed")
	p.archives("ListArchives после removed (П-С-23: без хранилища)", dev)
	p.addStorage("admin", "added EmbeddedStorage без свойств", dev, nil)
	time.Sleep(2 * time.Second)
	p.children("дети после added", dev)
	p.showStorage("admin", "по uid после added", es)
	p.drain("added")
	p.archives("ListArchives после added", dev)

	p.section("5. П-С-22: модель без embeddedStorageRef (Virtual several streams, Ipint.Virtual.rep:388-419)")
	dev2 := p.addDevice("подготовка: устройство Virtual/Virtual several streams", "Virtual", "Virtual several streams")
	if dev2 != "" {
		p.drain("создание устройства без хранилища")
		p.children("дети устройства без хранилища", dev2)
		p.factory("factory устройства без хранилища", dev2)
		r := p.addStorage("admin", "added EmbeddedStorage на модели без хранилища", dev2, nil)
		time.Sleep(2 * time.Second)
		p.children("дети после added", dev2)
		for _, uid := range r.GetAdded() {
			p.showStorage("admin", "uid из ответа added", uid)
		}
		p.showStorage("admin", "по uid EmbeddedStorage.0", dev2+"/EmbeddedStorage.0")
		p.showByAP("admin", "по точке MultimediaStorage.0", dev2+"/MultimediaStorage.0")
		p.drain("added на модели без хранилища")
		p.archives("ListArchives устройства без хранилища", dev2)
	}

	p.section("6. П-С-24: права u1 по В-Е2")
	p.rights(dev, es, ap)

	p.section("7. Удаление устройства (Н-Е5)")
	p.remove("admin", "удалить устройство", dev, "DeviceIpint")
	time.Sleep(2 * time.Second)
	p.showStorage("admin", "по uid после удаления устройства", es)
	p.showByAP("admin", "по точке после удаления устройства", ap)
	p.drain("удаление устройства")
	p.archives("ListArchives после удаления устройства", dev)
}

func (p *edgeProbe) section(title string) { fmt.Printf("\n=== %s\n", title) }

// --- события ---

func (p *edgeProbe) openEvents() func() {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), p.n.admin))
	client := eventspb.NewDomainNotifierClient(p.n.cc)
	id := fmt.Sprintf("cfg-probe-edge-%s", p.tag)
	st, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: evFilters("all")})
	if err != nil {
		fmt.Printf("PullEvents: ошибка %s — проба идёт без событий\n", r1Err(err))
		return cancel
	}
	go func() {
		for {
			pk, err := st.Recv()
			if err != nil {
				if ctx.Err() == nil {
					fmt.Printf("PullEvents закрыт: %s\n", r1Err(err))
				}
				return
			}
			for _, it := range pk.GetItems() {
				b, _ := json.Marshal(evItem(it))
				s := string(b)
				// Фильтр по uid — в drain: события создания приходят раньше ответа ChangeConfig с новым uid.
				p.mu.Lock()
				p.evTotal++
				p.events = append(p.events, fmt.Sprintf("%s %s", time.Now().Format("15:04:05.000"), s))
				p.mu.Unlock()
			}
		}
	}()
	time.Sleep(2 * time.Second) // снимок кэша событий при открытии
	p.mu.Lock()
	p.events = nil
	p.mu.Unlock()
	fmt.Printf("PullEvents %s открыт, все типы\n", id)
	return func() {
		cancel()
		disconnect(client, p.n.admin, id)
	}
}

func edgeShort(s string) string {
	if len(s) > 700 {
		return s[:700] + "…"
	}
	return s
}

// drain ждёт 2 с и печатает события пробных устройств, пришедшие после прошлого drain.
func (p *edgeProbe) drain(step string) {
	time.Sleep(2 * time.Second)
	p.mu.Lock()
	var evs []string
	for _, e := range p.events {
		for _, w := range p.watch {
			if strings.Contains(e, w+"/") || strings.Contains(e, w+`"`) {
				evs = append(evs, edgeShort(e))
				break
			}
		}
	}
	p.events = nil
	p.mu.Unlock()
	fmt.Printf("  события после шага «%s»: %d\n", step, len(evs))
	for _, e := range evs {
		fmt.Printf("    %s\n", e)
	}
}

// --- конфигурация ---

func (p *edgeProbe) ctx(who string) (context.Context, context.CancelFunc) { return p.n.ctx(who) }

func (p *edgeProbe) raw(who, label string, req *configpb.ChangeConfigRequest) *configpb.ChangeConfigResponse {
	c, cancel := p.ctx(who)
	defer cancel()
	t0 := time.Now()
	resp, err := p.cfg.ChangeConfig(c, req)
	took := time.Since(t0).Round(time.Millisecond)
	if err != nil {
		fmt.Printf("\n[%s] %s: ошибка %s (%v)\n", who, label, r1Err(err), took)
		return &configpb.ChangeConfigResponse{}
	}
	fmt.Printf("\n[%s] %s (%v): %s\n", who, label, took, z1JSON(resp))
	return resp
}

func (p *edgeProbe) change(who, label, uid string, props map[string]any, typ ...string) *configpb.ChangeConfigResponse {
	t := "EmbeddedStorage"
	if len(typ) > 0 {
		t = typ[0]
	}
	return p.raw(who, label, &configpb.ChangeConfigRequest{Changed: []*configpb.Unit{z1Unit(uid, t, props)}})
}

func (p *edgeProbe) remove(who, label, uid, typ string) *configpb.ChangeConfigResponse {
	return p.raw(who, label, &configpb.ChangeConfigRequest{Removed: []*configpb.Unit{{Uid: uid, Type: typ}}})
}

func (p *edgeProbe) addStorage(who, label, dev string, props map[string]any) *configpb.ChangeConfigResponse {
	return p.raw(who, label, &configpb.ChangeConfigRequest{Added: []*configpb.Unit{{
		Uid: dev, Type: "DeviceIpint", Units: []*configpb.Unit{z1Unit("", "EmbeddedStorage", props)}}}})
}

func (p *edgeProbe) addDevice(label, vendor, model string) string {
	props := z1Virtual("Е1 "+model+" "+p.tag, map[string]any{"vendor": vendor, "model": model})
	r := p.raw("admin", label, &configpb.ChangeConfigRequest{ForceAddUnits: true, Added: []*configpb.Unit{{
		Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint", props)}}}})
	for _, uid := range r.GetAdded() {
		if strings.HasPrefix(uid, "hosts/Node1/DeviceIpint.") && strings.Count(uid, "/") == 2 {
			p.mu.Lock()
			p.watch = append(p.watch, uid)
			p.created = append(p.created, uid)
			p.mu.Unlock()
			return uid
		}
	}
	return ""
}

func (p *edgeProbe) list(who, uid string) (*configpb.ListUnitsResponse, error) {
	c, cancel := p.ctx(who)
	defer cancel()
	return p.cfg.ListUnits(c, &configpb.ListUnitsRequest{UnitUids: []string{uid}})
}

// children — дети устройства (тип, uid, status), без свойств: у устройства есть пароль.
func (p *edgeProbe) children(label, dev string) {
	r, err := p.list("admin", dev)
	if err != nil {
		fmt.Printf("  %s: ошибка %s\n", label, r1Err(err))
		return
	}
	var kids []string
	for _, u := range r.GetUnits() {
		for _, ch := range u.GetUnits() {
			kids = append(kids, fmt.Sprintf("%s %s %s", ch.GetType(), ch.GetUid(), ch.GetStatus()))
		}
	}
	sort.Strings(kids)
	fmt.Printf("  %s: units=%d not_found=%v\n", label, len(r.GetUnits()), r.GetNotFoundObjects())
	for _, k := range kids {
		fmt.Printf("    %s\n", k)
	}
}

// factory — типы factory устройства и, для EmbeddedStorage, свойства предложения.
func (p *edgeProbe) factory(label, dev string) {
	c, cancel := p.ctx("admin")
	defer cancel()
	r, err := p.cfg.ListUnits(c, &configpb.ListUnitsRequest{UnitUids: []string{dev}, DisplayMode: int32(configpb.EUnitDisplayMode_VM_WITH_FACTORY)})
	if err != nil {
		fmt.Printf("  %s: ошибка %s\n", label, r1Err(err))
		return
	}
	for _, u := range r.GetUnits() {
		var types []string
		for _, f := range u.GetFactory() {
			types = append(types, f.GetType())
			if f.GetType() == "EmbeddedStorage" {
				fmt.Printf("  %s: предложение EmbeddedStorage %s\n", label, edgeDesc(f))
			}
		}
		fmt.Printf("  %s: типы factory %v\n", label, types)
	}
}

// edgeDesc — дескриптор хранилища без детей и factory одной строкой.
func edgeDesc(u *configpb.UnitDescriptor) string {
	c := proto.Clone(u).(*configpb.UnitDescriptor)
	c.Units, c.Factory = nil, nil
	return string(z1JSON(c))
}

func (p *edgeProbe) showStorage(who, label, uid string) {
	r, err := p.list(who, uid)
	p.printStorage(who, label, r, err)
}

func (p *edgeProbe) showByAP(who, label, ap string) {
	c, cancel := p.ctx(who)
	defer cancel()
	r, err := p.cfg.ListUnitsByAccessPoints(c, &configpb.ListUnitsByAccessPointsRequest{AccessPoints: []string{ap}})
	p.printStorage(who, label+" "+ap, r, err)
}

func (p *edgeProbe) printStorage(who, label string, r *configpb.ListUnitsResponse, err error) {
	if err != nil {
		fmt.Printf("  [%s] %s: ошибка %s\n", who, label, r1Err(err))
		return
	}
	fmt.Printf("  [%s] %s: units=%d not_found=%v unreachable=%v\n", who, label, len(r.GetUnits()), r.GetNotFoundObjects(), r.GetUnreachableObjects())
	for _, u := range r.GetUnits() {
		if u.GetType() == "DeviceIpint" {
			fmt.Printf("    DeviceIpint %s (свойства не печатаются)\n", u.GetUid())
			continue
		}
		fmt.Printf("    %s\n", edgeDesc(u))
	}
}

// archives — ListArchives(VIEW_MODE_FULL): архивы, чья точка доступа или привязки касаются устройства.
func (p *edgeProbe) archives(label, dev string) {
	c, cancel := p.ctx("admin")
	defer cancel()
	st, err := p.dom.ListArchives(c, &domainpb.ListArchivesRequest{View: domainpb.EViewMode_VIEW_MODE_FULL, PageSize: 1000})
	if err != nil {
		fmt.Printf("  %s: ошибка %s\n", label, r1Err(err))
		return
	}
	var total int
	var hits []string
	for {
		r, err := st.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			fmt.Printf("  %s: ошибка потока %s\n", label, r1Err(err))
			break
		}
		for _, a := range r.GetItems() {
			total++
			if s := string(z1JSON(a)); strings.Contains(s, dev+"/") {
				hits = append(hits, edgeArchive(a))
			}
		}
	}
	fmt.Printf("  %s: архивов всего %d, с устройством %d\n", label, total, len(hits))
	for _, h := range hits {
		fmt.Printf("    %s\n", h)
	}
}

// edgeArchive — поля архива и его привязок без описания камеры (оно длинное и есть в ListCameras).
func edgeArchive(a *domainpb.Archive) string {
	var bs []string
	for _, b := range a.GetBindings() {
		bs = append(bs, fmt.Sprintf("{name=%s storage=%s default=%v permanent=%v live_sources=%v replica_sources=%v camera_enabled=%v camera_activated=%v}",
			b.GetName(), b.GetStorage(), b.GetIsDefault(), b.GetIsPermanent(), b.GetHasLiveSources(), b.GetHasReplicaSources(),
			b.GetCamera().GetEnabled(), b.GetCamera().GetIsActivated()))
	}
	return fmt.Sprintf("archive %s display_name=%q display_id=%s embedded=%v storage_type=%v activated=%v enabled=%v access=%v incomplete=%v bindings=%v",
		a.GetAccessPoint(), a.GetDisplayName(), a.GetDisplayId(), a.GetIsEmbedded(), a.GetStorageType(), a.GetIsActivated(), a.GetEnabled(),
		a.GetArchiveAccess(), a.GetIncomplete(), bs)
}

// --- права (П-С-24, В-Е2) ---

func (p *edgeProbe) u1Role() string {
	c, cancel := p.ctx("admin")
	defer cancel()
	login := p.creds["CONFIGURATOR_STAND_NARROW_NGP_USER"]
	roles, err := p.sec.ListRoles(c, &securitypb.ListRolesRequest{PageSize: 100})
	if err != nil {
		fmt.Printf("ListRoles: ошибка %s\n", r1Err(err))
		return ""
	}
	var found []string
	for _, role := range roles.GetRoles() {
		users, err := p.sec.ListUsers(c, &securitypb.ListUsersRequest{RoleIds: []string{role.GetIndex()}, PageSize: 100})
		if err != nil {
			continue
		}
		for _, u := range users.GetUsers() {
			if u.GetLogin() == login {
				found = append(found, role.GetIndex())
				fmt.Printf("роль u1: %q id=%s, пользователей в роли %d\n", role.GetName(), role.GetIndex(), len(users.GetUsers()))
			}
		}
	}
	if len(found) != 1 {
		fmt.Printf("ролей u1 %d — П-С-24 пропущена: выдача прав рассчитана на одну роль\n", len(found))
		return ""
	}
	return found[0]
}

func (p *edgeProbe) globalPerms(role string) *securitypb.GlobalPermissions {
	c, cancel := p.ctx("admin")
	defer cancel()
	r, err := p.sec.ListGlobalPermissions(c, &securitypb.ListGlobalPermissionsRequest{RoleIds: []string{role}})
	if err != nil {
		fmt.Printf("ListGlobalPermissions: ошибка %s\n", r1Err(err))
		return nil
	}
	return r.GetPermissions()[role]
}

func (p *edgeProbe) objectPerms(role, camAP string) *securitypb.ObjectsPermissions {
	c, cancel := p.ctx("admin")
	defer cancel()
	r, err := p.sec.ListObjectPermissions(c, &securitypb.ListObjectPermissionsRequest{RoleId: role, CameraIds: []string{camAP}})
	if err != nil {
		fmt.Printf("ListObjectPermissions: ошибка %s\n", r1Err(err))
		return nil
	}
	return r.GetPermissions()
}

func (p *edgeProbe) setFeatures(label, role string, fa []securitypb.EFeatureAccess) {
	if len(fa) == 0 {
		fa = []securitypb.EFeatureAccess{securitypb.EFeatureAccess_FEATURE_ACCESS_FORBID_ALL}
	}
	c, cancel := p.ctx("admin")
	defer cancel()
	_, err := p.sec.SetGlobalPermissions(c, &securitypb.SetGlobalPermissionsRequest{
		Permissions: map[string]*securitypb.GlobalPermissions{role: {FeatureAccess: fa}}})
	fmt.Printf("\n[admin] права: %s — feature_access=%v, ошибка=%v\n", label, fa, edgeErr(err))
}

func (p *edgeProbe) setCamera(label, role, camAP string, v securitypb.ECameraAccess) {
	c, cancel := p.ctx("admin")
	defer cancel()
	r, err := p.sec.SetObjectPermissions(c, &securitypb.SetObjectPermissionsRequest{
		RoleToPermissions: map[string]*securitypb.ObjectsPermissions{role: {CameraAccess: map[string]securitypb.ECameraAccess{camAP: v}}}})
	fmt.Printf("[admin] права: %s — %s=%v, failed=%v, ошибка=%v\n", label, camAP, v, r.GetFailed(), edgeErr(err))
}

func edgeErr(err error) string {
	if err == nil {
		return "нет"
	}
	return r1Err(err)
}

// relogin — новый вход u1 после смены прав роли.
func (p *edgeProbe) relogin() {
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, err := p.n.conn.Authenticate(c, p.creds["CONFIGURATOR_STAND_NARROW_NGP_USER"], p.creds["CONFIGURATOR_STAND_NARROW_NGP_PASSWORD"])
	if err != nil {
		fmt.Printf("повторный вход u1: %v\n", err)
		return
	}
	p.n.u1 = s.Token
}

// u1Round — чтение встроенного и обычного хранилища и три правки под u1, затем чтение администратором.
func (p *edgeProbe) u1Round(label, dev, es, ap string) {
	fmt.Printf("\n-- %s\n", label)
	p.relogin()
	c, cancel := p.ctx("u1")
	gp, err := p.sec.ListUserGlobalPermissions(c, &emptypb.Empty{})
	cancel()
	if err == nil {
		fmt.Printf("  [u1] ListUserGlobalPermissions: %s\n", z1JSON(gp))
	}
	p.showStorage("u1", "встроенное по uid", es)
	p.showByAP("u1", "встроенное по точке", ap)
	p.showStorage("u1", "обычное по uid", edgeAlice)
	p.showByAP("u1", "обычное по точке", edgeAlice+"/MultimediaStorage")
	r, err := p.list("u1", dev)
	if err != nil {
		fmt.Printf("  [u1] устройство: ошибка %s\n", r1Err(err))
	} else {
		fmt.Printf("  [u1] устройство: units=%d not_found=%v\n", len(r.GetUnits()), r.GetNotFoundObjects())
	}
	p.change("u1", label+": enabled=false", es, map[string]any{"enabled": false})
	p.change("u1", label+": display_name", es, map[string]any{"display_name": "Е1 u1 " + p.tag})
	p.change("u1", label+": cacheDepth=7", es, map[string]any{"cacheDepth": int32(7)})
	p.showStorage("admin", label+": администратор после правок u1", es)
	// Вернуть значения, чтобы следующий круг видел ту же исходную точку.
	p.change("admin", "возврат значений", es, map[string]any{"enabled": true, "display_name": "Е1 встроенное " + p.tag, "cacheDepth": int32(5)})
}

// edgeUnset возвращает праву роли u1 к камерам aps значение CAMERA_ACCESS_UNSPECIFIED («наследуется»).
// Нужен один раз: первый прогон -edge оставил явное CAMERA_ACCESS_ARCHIVE к удалённой hosts/Node1/DeviceIpint.3.
func edgeUnset(nodes, creds map[string]string, aps []string) {
	n := r2Dial(nodes, creds, "Node1")
	defer n.close()
	p := &edgeProbe{n: n, creds: creds, sec: securitypb.NewSecurityServiceClient(n.cc)}
	role := p.u1Role()
	if role == "" {
		return
	}
	for _, ap := range aps {
		fmt.Printf("до: %s\n", z1JSON(p.objectPerms(role, ap)))
		p.setCamera("наследуется", role, ap, securitypb.ECameraAccess_CAMERA_ACCESS_UNSPECIFIED)
		fmt.Printf("после: %s\n", z1JSON(p.objectPerms(role, ap)))
	}
}

func (p *edgeProbe) rights(dev, es, ap string) {
	role := p.u1Role()
	if role == "" {
		return
	}
	camAP := dev + "/SourceEndpoint.video:0:0"
	origG := p.globalPerms(role)
	origO := p.objectPerms(role, camAP)
	if origG == nil || origO == nil {
		fmt.Println("исходные права не прочитаны — П-С-24 пропущена")
		return
	}
	origGJSON, origOJSON := string(z1JSON(origG)), string(z1JSON(origO))
	fmt.Printf("исходные глобальные права роли u1: %s\n", origGJSON)
	fmt.Printf("исходные права роли u1 к %s: %s\n", camAP, origOJSON)
	// CAMERA_ACCESS_UNSPECIFIED — «наследуется» (../ngp.axxon/BL/NativeBL/SecurityService.cpp:2181-2182): возвращается как есть.
	origCam := origO.GetCameraAccess()[camAP]
	origFA := append([]securitypb.EFeatureAccess(nil), origG.GetFeatureAccess()...)

	var once sync.Once
	restore := func() {
		once.Do(func() {
			p.setFeatures("возврат", role, origFA)
			p.setCamera("возврат", role, camAP, origCam)
			g, o := p.globalPerms(role), p.objectPerms(role, camAP)
			fmt.Printf("после возврата: глобальные совпадают с исходными: %v; права к камере совпадают: %v\n",
				string(z1JSON(g)) == origGJSON, string(z1JSON(o)) == origOJSON)
			fmt.Printf("  глобальные: %s\n  к камере: %s\n", z1JSON(g), z1JSON(o))
		})
	}
	defer restore()

	p.u1Round("0 исходные права u1", dev, es, ap)

	withSetup := origFA
	has := false
	for _, f := range origFA {
		if f == securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP {
			has = true
		}
	}
	if !has {
		withSetup = append(append([]securitypb.EFeatureAccess(nil), origFA...), securitypb.EFeatureAccess_FEATURE_ACCESS_DEVICES_SETUP)
	}
	// FORBID_ALL нельзя смешивать с другими правами.
	clean := withSetup[:0:0]
	for _, f := range withSetup {
		if f != securitypb.EFeatureAccess_FEATURE_ACCESS_FORBID_ALL {
			clean = append(clean, f)
		}
	}
	p.setFeatures("выдать DEVICES_SETUP", role, clean)
	p.setCamera("выдать FULL", role, camAP, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	p.u1Round("1 DEVICES_SETUP и CAMERA_ACCESS_FULL", dev, es, ap)
	p.drain("правки u1 с правами")

	p.setCamera("только MONITORING", role, camAP, securitypb.ECameraAccess_CAMERA_ACCESS_MONITORING)
	p.u1Round("2 DEVICES_SETUP и CAMERA_ACCESS_MONITORING", dev, es, ap)

	p.setCamera("FORBID", role, camAP, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
	p.u1Round("3 DEVICES_SETUP и CAMERA_ACCESS_FORBID", dev, es, ap)

	p.setFeatures("убрать DEVICES_SETUP", role, origFA)
	p.setCamera("FULL", role, camAP, securitypb.ECameraAccess_CAMERA_ACCESS_FULL)
	p.u1Round("4 без DEVICES_SETUP, CAMERA_ACCESS_FULL", dev, es, ap)

	restore()
	p.drain("права")
}

// cleanup удаляет пробные устройства, оставшиеся к концу или после сбоя.
func (p *edgeProbe) cleanup() {
	p.mu.Lock()
	created := append([]string(nil), p.created...)
	p.mu.Unlock()
	fmt.Println("\n=== уборка")
	for _, uid := range created {
		r, err := p.list("admin", uid)
		if err != nil || len(r.GetUnits()) == 0 {
			fmt.Printf("  %s уже удалено\n", uid)
			continue
		}
		p.remove("admin", "уборка "+uid, uid, "DeviceIpint")
	}
	p.mu.Lock()
	fmt.Printf("событий всего за пробу: %d\n", p.evTotal)
	p.mu.Unlock()
}
