package main

// Волна Е2 плана docs/plans/С-пробы-П-С-29-36.md. ЗАПИСЬ. Всю пробу открыты PullEvents администратора
// со всеми типами на Node1 и Node2 (журнал .run/e2/events.jsonl).
//   arch  — П-С-34 (Н-Р6): пробное устройство «Е2 …» модели Virtual IP server на Node1 (включено),
//           BatchGetArchives(FULL) по точке встроенного архива …/MultimediaStorage.0 при выключенном и включённом
//           EmbeddedStorage.0, сверка с ListCameras; под u1 — как есть и с CAMERA_ACCESS_FORBID к каналу 3
//           (право возвращается к исходному значению, и при сбое — через defer).
//   kv    — П-С-35 (Н-Р7): по 30 созданий, перезаписей и удалений ключей SharedKV configurator/probe/k1/e2/<метка>/…
//           через Node1, затем через Node2; разбор SharedConfigChangedEvent на обеих подписках.
//   cache — П-С-36 (Н-Р8): интервалы RenewCachedEvent по тегам от открытия подписок (не меньше -e2-cache-wait),
//           затем удаление пробного устройства, пары WithdrawCachedEvent и снимок новой подписки.
// Печатаются uid, теги, ревизии, коды отказов; не пароли и не токены. В конце пробные устройства и ключи удаляются.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type e2Ev struct {
	at  time.Time
	sub string
	it  *eventspb.Event
}

type e2Probe struct {
	n1, n2 *r2Node
	nodes  map[string]string
	creds  map[string]string
	tag    string
	j      *evJournal
	start  time.Time

	mu      sync.Mutex
	evs     []e2Ev
	opened  map[string]time.Time
	created []string
}

func probeE2(nodes, creds map[string]string, phases string, cacheWait time.Duration) {
	want := map[string]bool{}
	for _, ph := range strings.Split(phases, ",") {
		if ph = strings.TrimSpace(ph); ph != "" {
			want[ph] = true
		}
	}
	if len(want) == 0 {
		want = map[string]bool{"arch": true, "kv": true, "cache": true}
	}
	out := ".run/e2"
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог %s: %v", out, err)
	}
	f, err := os.Create(filepath.Join(out, "events.jsonl"))
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	p := &e2Probe{nodes: nodes, creds: creds, tag: time.Now().Format("150405"), start: time.Now(),
		opened: map[string]time.Time{}}
	p.j = &evJournal{f: f, start: p.start}
	p.n1 = r2Dial(nodes, creds, "Node1")
	defer p.n1.close()
	p.n2 = r2Dial(nodes, creds, "Node2")
	defer p.n2.close()
	fmt.Printf("== -e2 %s; метка %s; фазы %v; журнал %s/events.jsonl\n", p.start.Format(time.RFC3339), p.tag, keys(want), out)

	stop1 := p.subscribe(p.n1, "N1")
	defer stop1()
	stop2 := p.subscribe(p.n2, "N2")
	defer stop2()
	defer p.cleanup()

	var dev string
	if want["arch"] || want["cache"] {
		dev = p.addDevice()
	}
	if want["arch"] && dev != "" {
		p.arch(dev)
	}
	if want["kv"] {
		p.kv()
	}
	if want["cache"] {
		p.cache(dev, cacheWait)
	}
}

func keys(m map[string]bool) []string {
	var s []string
	for k := range m {
		s = append(s, k)
	}
	sort.Strings(s)
	return s
}

// --- подписки ---

func (p *e2Probe) subscribe(n *r2Node, sub string) func() {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), n.admin))
	client := eventspb.NewDomainNotifierClient(n.cc)
	id := fmt.Sprintf("cfg-probe-e2-%s-%s", sub, p.tag)
	st, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: evFilters("all")})
	if err != nil {
		fmt.Printf("PullEvents %s: ошибка %s\n", sub, r1Err(err))
		return cancel
	}
	p.mu.Lock()
	p.opened[sub] = time.Now()
	p.mu.Unlock()
	go func() {
		for {
			pk, err := st.Recv()
			if err != nil {
				if ctx.Err() == nil {
					p.j.note(sub, "PullEvents закрыт: %s", r1Err(err))
				}
				return
			}
			now := time.Now()
			for _, it := range pk.GetItems() {
				rec := evItem(it)
				rec["kind"], rec["stream"] = "event", sub
				p.j.write(rec)
				p.mu.Lock()
				p.evs = append(p.evs, e2Ev{at: now, sub: sub, it: it})
				p.mu.Unlock()
			}
		}
	}()
	fmt.Printf("PullEvents %s (%s) открыт, все типы\n", sub, id)
	return func() {
		cancel()
		disconnect(client, n.admin, id)
	}
}

func (p *e2Probe) since(t time.Time, sub string) []e2Ev {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []e2Ev
	for _, e := range p.evs {
		if !e.at.Before(t) && (sub == "" || e.sub == sub) {
			out = append(out, e)
		}
	}
	return out
}

// cacheBody — тег, id и признак повтора служебного элемента кэша; kind пуст, если элемент не служебный.
func cacheBody(it *eventspb.Event) (kind, tag, id string, retransmit bool) {
	b := it.GetBody()
	if b == nil {
		return
	}
	switch b.MessageName() {
	case (&eventspb.CacheableEvent{}).ProtoReflect().Descriptor().FullName():
		var m eventspb.CacheableEvent
		if b.UnmarshalTo(&m) == nil {
			return "cacheable", m.GetTag(), m.GetId(), m.GetIsRetransmit()
		}
	case (&eventspb.RenewCachedEvent{}).ProtoReflect().Descriptor().FullName():
		var m eventspb.RenewCachedEvent
		if b.UnmarshalTo(&m) == nil {
			return "renew", m.GetTag(), m.GetId(), false
		}
	case (&eventspb.WithdrawCachedEvent{}).ProtoReflect().Descriptor().FullName():
		var m eventspb.WithdrawCachedEvent
		if b.UnmarshalTo(&m) == nil {
			return "withdraw", m.GetTag(), m.GetId(), false
		}
	}
	return
}

// relogin — новый токен администратора на обоих узлах: токен NGP живёт 300 с, а проба идёт дольше.
// Открытые PullEvents живут и после срока токена (волна Ч1), новые вызовы — нет.
func (p *e2Probe) relogin() {
	for _, n := range []*r2Node{p.n1, p.n2} {
		c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		s, err := n.conn.Authenticate(c, p.creds["CONFIGURATOR_DEV_NGP_USER"], p.creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
		cancel()
		if err != nil {
			fmt.Printf("повторный вход администратора на %s: %v\n", n.name, err)
			continue
		}
		n.admin = s.Token
	}
}

// --- устройство ---

func (p *e2Probe) edge() *edgeProbe {
	return &edgeProbe{n: p.n1, creds: p.creds, tag: p.tag,
		cfg: configpb.NewConfigurationServiceClient(p.n1.cc), dom: domainpb.NewDomainServiceClient(p.n1.cc),
		sec: securitypb.NewSecurityServiceClient(p.n1.cc)}
}

func (p *e2Probe) addDevice() string {
	e := p.edge()
	props := z1Virtual("Е2 "+p.tag, map[string]any{"model": "Virtual IP server", "enabled": true})
	r := e.raw("admin", "подготовка: устройство Virtual IP server, enabled=true", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint", props)}}}})
	for _, uid := range r.GetAdded() {
		if strings.HasPrefix(uid, "hosts/Node1/DeviceIpint.") && strings.Count(uid, "/") == 2 {
			p.mu.Lock()
			p.created = append(p.created, uid)
			p.mu.Unlock()
			time.Sleep(5 * time.Second)
			e.children("дети устройства", uid)
			return uid
		}
	}
	fmt.Println("ИТОГ: пробное устройство не создано")
	return ""
}

func (p *e2Probe) cleanup() {
	p.relogin()
	e := p.edge()
	p.mu.Lock()
	created := append([]string(nil), p.created...)
	p.mu.Unlock()
	fmt.Println("\n=== уборка")
	for _, uid := range created {
		r, err := e.list("admin", uid)
		if err != nil || len(r.GetUnits()) == 0 {
			fmt.Printf("  %s уже удалено\n", uid)
			continue
		}
		e.remove("admin", "уборка "+uid, uid, "DeviceIpint")
	}
	p.mu.Lock()
	fmt.Printf("событий всего за пробу: %d\n", len(p.evs))
	p.mu.Unlock()
}

// --- arch: П-С-34 ---

func (p *e2Probe) batchArchive(who, label, ap string) {
	c, cancel := p.n1.ctx(who)
	defer cancel()
	st, err := domainpb.NewDomainServiceClient(p.n1.cc).BatchGetArchives(c, &domainpb.BatchGetArchivesRequest{
		Items: []*domainpb.ResourceLocator{{AccessPoint: ap, View: domainpb.ResourceLocator_FULL}}})
	if err != nil {
		fmt.Printf("  [%s] %s: ошибка %s\n", who, label, r1Err(err))
		return
	}
	for {
		r, err := st.Recv()
		if err == io.EOF {
			return
		}
		if err != nil {
			fmt.Printf("  [%s] %s: ошибка потока %s\n", who, label, r1Err(err))
			return
		}
		fmt.Printf("  [%s] %s: items=%d not_found=%v unreachable=%v\n", who, label, len(r.GetItems()), r.GetNotFoundObjects(), r.GetUnreachableObjects())
		for _, a := range r.GetItems() {
			fmt.Printf("    archive %s display_name=%q storage_type=%v enabled=%v activated=%v access=%v incomplete=%v bindings=%d\n",
				a.GetAccessPoint(), a.GetDisplayName(), a.GetStorageType(), a.GetEnabled(), a.GetIsActivated(),
				a.GetArchiveAccess(), a.GetIncomplete(), len(a.GetBindings()))
			for _, b := range a.GetBindings() {
				var origins []string
				for _, s := range b.GetSources() {
					origins = append(origins, fmt.Sprintf("{ap=%s origin=%s media=%s}", s.GetAccessPoint(), s.GetOrigin(), s.GetMediaSource()))
				}
				fmt.Printf("      binding name=%s storage=%s default=%v live=%v camera.access_point=%q camera.display_id=%q sources=%v\n",
					b.GetName(), b.GetStorage(), b.GetIsDefault(), b.GetHasLiveSources(),
					b.GetCamera().GetAccessPoint(), b.GetCamera().GetDisplayId(), origins)
			}
		}
	}
}

func (p *e2Probe) cameras(who, label, dev string) {
	c, cancel := p.n1.ctx(who)
	defer cancel()
	conn := p.n1.conn
	cams, err := conn.ListCameras(c, 1000)
	if err != nil {
		fmt.Printf("  [%s] %s: ошибка %s\n", who, label, r1Err(err))
		return
	}
	var hit []string
	for _, cam := range cams {
		if strings.HasPrefix(cam.AccessPoint, dev+"/") {
			hit = append(hit, fmt.Sprintf("%s display_id=%s enabled=%v", cam.AccessPoint, cam.DisplayID, cam.Enabled))
		}
	}
	sort.Strings(hit)
	fmt.Printf("  [%s] %s: камер всего %d, устройства %d\n", who, label, len(cams), len(hit))
	for _, h := range hit {
		fmt.Printf("    %s\n", h)
	}
}

func (p *e2Probe) arch(dev string) {
	e := p.edge()
	es, ap := dev+"/EmbeddedStorage.0", dev+"/MultimediaStorage.0"
	p.relogin()
	fmt.Println("\n=== arch: П-С-34, BatchGetArchives(FULL) по встроенному архиву (Н-Р6)")
	p.cameras("admin", "ListCameras", dev)
	e.showStorage("admin", "EmbeddedStorage.0 как создано", es)
	p.batchArchive("admin", "как создано", ap)
	e.change("admin", "EmbeddedStorage.0 enabled=true", es, map[string]any{"enabled": true})
	time.Sleep(5 * time.Second)
	p.batchArchive("admin", "хранилище включено", ap)
	p.batchArchive("u1", "хранилище включено, права u1 как есть", ap)
	p.cameras("u1", "ListCameras u1 как есть", dev)

	role := e.u1Role()
	if role != "" {
		cam := dev + "/SourceEndpoint.video:3:0"
		orig := e.objectPerms(role, cam)
		if orig != nil {
			was := orig.GetCameraAccess()[cam]
			fmt.Printf("  исходное право роли u1 к %s: %v\n", cam, was)
			var once sync.Once
			restore := func() { once.Do(func() { e.setCamera("возврат", role, cam, was) }) }
			defer restore()
			e.setCamera("запрет канала 3", role, cam, securitypb.ECameraAccess_CAMERA_ACCESS_FORBID)
			e.relogin()
			time.Sleep(3 * time.Second)
			p.batchArchive("u1", "права u1: канал 3 FORBID", ap)
			p.cameras("u1", "ListCameras u1: канал 3 FORBID", dev)
			restore()
			fmt.Printf("  право роли u1 к %s после возврата: %s\n", cam, z1JSON(e.objectPerms(role, cam)))
		}
	}

	e.change("admin", "EmbeddedStorage.0 enabled=false", es, map[string]any{"enabled": false})
	time.Sleep(5 * time.Second)
	p.batchArchive("admin", "хранилище выключено", ap)
	e.change("admin", "EmbeddedStorage.0 enabled=true (для фазы cache)", es, map[string]any{"enabled": true})
	time.Sleep(3 * time.Second)
}

// --- kv: П-С-35 ---

type e2Op struct {
	kind, writer, key, sent, got string
	t0, t1                       time.Time
	res                          string
}

func (p *e2Probe) kvNode(name string) (*k1Node, func()) {
	addr := p.nodes["STAND_NODE_"+strings.ToUpper(name)+"_ADDR"]
	return k1Connect(addr, name, p.nodes["CONFIGURATOR_NGP_CA_FILE"], p.creds)
}

func (p *e2Probe) kv() {
	fmt.Println("\n=== kv: П-С-35, SharedConfigChangedEvent на create, overwrite, remove (Н-Р7)")
	const n = 30
	var ops []*e2Op
	for _, w := range []string{"Node1", "Node2"} {
		node, closeFn := p.kvNode(w)
		short := map[string]string{"Node1": "n1", "Node2": "n2"}[w]
		key := func(i int) string { return fmt.Sprintf("e2/%s/%s/k%02dx", p.tag, short, i) }
		revs := map[int]string{}
		do := func(kind string, i int, c func() k1Commit, sent string) {
			op := &e2Op{kind: kind, writer: w, key: key(i), sent: sent, t0: time.Now()}
			r := c()
			op.t1 = time.Now()
			op.res = r.String()
			op.got = r.updated[op.key]
			if kind != "remove" {
				revs[i] = op.got
			}
			ops = append(ops, op)
			time.Sleep(300 * time.Millisecond)
		}
		for i := 0; i < n; i++ {
			do("create", i, func() k1Commit { return node.commit([]kvSet{{key: key(i), val: "v1 " + p.tag}}) }, "")
		}
		for i := 0; i < n; i++ {
			old := revs[i]
			do("overwrite", i, func() k1Commit { return node.commit([]kvSet{{key: key(i), rev: old, val: "v2 " + p.tag}}) }, old)
		}
		for i := 0; i < n; i++ {
			old := revs[i]
			do("remove", i, func() k1Commit { return node.commit(nil, key(i)) }, old)
		}
		closeFn()
	}
	time.Sleep(5 * time.Second)

	// Имя пакета в событии: печатаем пример, сопоставляем по закодированному ключу.
	evs := p.since(ops[0].t0.Add(-time.Second), "")
	var kvEvs []e2Ev
	for _, e := range evs {
		if e.it.GetEventType() == eventspb.EEventType_ET_SharedConfigChangedEvent && strings.Contains(string(z1JSON(e.it)), p.tag) {
			kvEvs = append(kvEvs, e)
		}
	}
	fmt.Printf("операций %d, событий SharedConfigChangedEvent с меткой %d\n", len(ops), len(kvEvs))
	if len(kvEvs) > 0 {
		fmt.Printf("пример события: %s\n", edgeShort(string(z1JSON(kvEvs[0].it))))
	}
	var bad []string
	for _, op := range ops {
		if !strings.HasPrefix(op.res, "error_code=EOK ") {
			bad = append(bad, op.kind+" "+op.key+": "+op.res)
		}
	}
	fmt.Printf("ответов Commit не OK: %d\n", len(bad))
	for i, b := range bad {
		if i < 5 {
			fmt.Printf("  %s\n", b)
		}
	}

	// Событие относится к последней операции над тем же ключом, начатой не позже события.
	per := map[*e2Op]map[string]*e2Seq{}
	enc := map[string]string{}
	for _, op := range ops {
		enc[op.key] = k1Enc(op.key)
	}
	for _, e := range kvEvs {
		var body eventspb.SharedConfigChangedEvent
		if e.it.GetBody().UnmarshalTo(&body) != nil {
			continue
		}
		var owner *e2Op
		for _, op := range ops {
			if strings.Contains(body.GetName(), enc[op.key]) && !op.t0.After(e.at) {
				owner = op
			}
		}
		if owner == nil {
			fmt.Printf("  событие без операции: %s %s\n", e.sub, edgeShort(string(z1JSON(&body))))
			continue
		}
		role := "сосед"
		if (owner.writer == "Node1") == (e.sub == "N1") {
			role = "писатель"
		}
		if per[owner] == nil {
			per[owner] = map[string]*e2Seq{}
		}
		if per[owner][role] == nil {
			per[owner][role] = &e2Seq{}
		}
		et := body.GetEtag()
		mark := "?"
		switch et {
		case owner.sent:
			mark = "старая"
		case owner.got:
			mark = "новая"
		}
		if owner.kind == "create" && et == owner.got {
			mark = "новая"
		}
		dt := e.at.Sub(owner.t1).Milliseconds()
		per[owner][role].items = append(per[owner][role].items, fmt.Sprintf("%s:%s(%+dмс)", strings.TrimPrefix(body.GetAction().String(), "CHANGE_ACTION_"), mark, dt))
	}
	// Сводка: вид операции × писатель × роль подписки → форма последовательности (без времени).
	sum := map[string]int{}
	for _, op := range ops {
		for _, role := range []string{"писатель", "сосед"} {
			form := "нет событий"
			if s := per[op][role]; s != nil {
				var f []string
				for _, it := range s.items {
					f = append(f, it[:strings.Index(it, "(")])
				}
				form = strings.Join(f, " → ")
			}
			sum[fmt.Sprintf("%-9s через %s, %-8s: %s", op.kind, op.writer, role, form)]++
		}
	}
	var lines []string
	for k, v := range sum {
		lines = append(lines, fmt.Sprintf("  %s — %d", k, v))
	}
	sort.Strings(lines)
	fmt.Println("сводка форм (вид, узел записи, подписка: последовательность — число операций):")
	for _, l := range lines {
		fmt.Println(l)
	}
	fmt.Println("подробно (первые 3 операции каждого вида и узла; время — от ответа Commit):")
	shown := map[string]int{}
	for _, op := range ops {
		k := op.kind + op.writer
		if shown[k] >= 3 {
			continue
		}
		shown[k]++
		fmt.Printf("  %s %s %s sent=%q got=%q Commit %v: писатель %v; сосед %v\n", op.kind, op.writer, op.key, op.sent, op.got,
			op.t1.Sub(op.t0).Round(time.Millisecond), itemsOf(per[op], "писатель"), itemsOf(per[op], "сосед"))
	}
	// Все случаи «новая раньше старой» у писателя — подробно.
	for _, op := range ops {
		if s := per[op]["писатель"]; s != nil && len(s.items) >= 2 && strings.Contains(s.items[0], "новая") {
			fmt.Printf("  ОБРАТНЫЙ ПОРЯДОК: %s %s %s: %v\n", op.kind, op.writer, op.key, s.items)
		}
	}
}

type e2Seq struct{ items []string }

func itemsOf(m map[string]*e2Seq, role string) []string {
	if m == nil || m[role] == nil {
		return nil
	}
	return m[role].items
}

// --- cache: П-С-36 ---

func (p *e2Probe) cache(dev string, wait time.Duration) {
	fmt.Println("\n=== cache: П-С-36, RenewCachedEvent и WithdrawCachedEvent (Н-Р8)")
	p.mu.Lock()
	o1 := p.opened["N1"]
	p.mu.Unlock()
	if left := wait - time.Since(o1); left > 0 {
		fmt.Printf("ждём %v до %v от открытия подписок\n", left.Round(time.Second), wait)
		time.Sleep(left)
	}
	for _, sub := range []string{"N1", "N2"} {
		p.mu.Lock()
		opened := p.opened[sub]
		p.mu.Unlock()
		renews := map[string][]time.Time{}
		snapshot := map[string]bool{}
		live := 0
		for _, e := range p.since(opened, sub) {
			kind, tag, _, re := cacheBody(e.it)
			switch kind {
			case "renew":
				renews[tag] = append(renews[tag], e.at)
			case "cacheable":
				if re {
					snapshot[tag] = true
				} else {
					live++
				}
			}
		}
		var gaps []float64
		var first []float64
		perTag := map[int]int{}
		for _, ts := range renews {
			perTag[len(ts)]++
			first = append(first, ts[0].Sub(opened).Seconds())
			for i := 1; i < len(ts); i++ {
				gaps = append(gaps, ts[i].Sub(ts[i-1]).Seconds())
			}
		}
		sort.Float64s(gaps)
		sort.Float64s(first)
		fmt.Printf("[%s] подписка %v: тегов в начальном снимке %d, живых CacheableEvent %d, тегов с продлением %d, продлений на тег %v\n",
			sub, time.Since(opened).Round(time.Second), len(snapshot), live, len(renews), perTag)
		if len(gaps) > 0 {
			fmt.Printf("[%s] интервалы между продлениями одного тега, с: n=%d min=%.1f median=%.1f max=%.1f\n",
				sub, len(gaps), gaps[0], gaps[len(gaps)/2], gaps[len(gaps)-1])
		}
		if len(first) > 0 {
			fmt.Printf("[%s] первое продление от открытия, с: min=%.1f max=%.1f\n", sub, first[0], first[len(first)-1])
		}
		// Волны продления: продления разных тегов в пределах 2 с — одно срабатывание таймера.
		var all []time.Time
		for _, ts := range renews {
			all = append(all, ts...)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].Before(all[j]) })
		var waves []string
		for i := 0; i < len(all); {
			j := i
			for j+1 < len(all) && all[j+1].Sub(all[i]) < 2*time.Second {
				j++
			}
			waves = append(waves, fmt.Sprintf("%.1fс×%d", all[i].Sub(opened).Seconds(), j-i+1))
			i = j + 1
		}
		fmt.Printf("[%s] срабатывания (время от открытия × тегов): %v\n", sub, waves)
		var notInSnap []string
		for tag := range renews {
			if !snapshot[tag] {
				notInSnap = append(notInSnap, tag)
			}
		}
		sort.Strings(notInSnap)
		fmt.Printf("[%s] продлённых тегов вне начального снимка: %d %v\n", sub, len(notInSnap), firstN(notInSnap, 5))
	}
	if dev == "" {
		return
	}

	fmt.Printf("\n-- снятие кэша: удаление %s\n", dev)
	devTags := func(sub string, from time.Time) map[string]string {
		m := map[string]string{}
		for _, e := range p.since(from, sub) {
			if kind, tag, id, _ := cacheBody(e.it); kind != "" && strings.HasPrefix(tag, dev+"/") {
				if kind == "withdraw" {
					delete(m, tag)
				} else {
					m[tag] = id
				}
			}
		}
		return m
	}
	before := map[string]map[string]string{}
	for _, sub := range []string{"N1", "N2"} {
		p.mu.Lock()
		o := p.opened[sub]
		p.mu.Unlock()
		before[sub] = devTags(sub, o)
		fmt.Printf("[%s] кэшируемых тегов устройства до удаления: %d %v\n", sub, len(before[sub]), sortedKeys(before[sub]))
	}
	p.relogin()
	t0 := time.Now()
	e := p.edge()
	e.remove("admin", "удалить устройство", dev, "DeviceIpint")
	if l, err := e.list("admin", dev); err != nil || len(l.GetUnits()) > 0 {
		fmt.Printf("ИТОГ: устройство не удалено (%s), снятие кэша не проверено\n", r1Err(err))
		return
	}
	time.Sleep(10 * time.Second)
	for _, sub := range []string{"N1", "N2"} {
		evs := p.since(t0, sub)
		var pairs []string
		for i, ev := range evs {
			kind, tag, id, _ := cacheBody(ev.it)
			if kind != "withdraw" || !strings.HasPrefix(tag, dev+"/") {
				continue
			}
			next := "нет следующего"
			if i+1 < len(evs) && evs[i+1].sub == sub {
				nk, _, _, _ := cacheBody(evs[i+1].it)
				next = fmt.Sprintf("%s %s", evs[i+1].it.GetEventType(), nk)
			}
			match := "id не совпал с кэшируемым"
			if before[sub][tag] == id {
				match = "id совпал"
			}
			pairs = append(pairs, fmt.Sprintf("%s (+%dмс, %s, тип %s; следом: %s)", tag, ev.at.Sub(t0).Milliseconds(), match, ev.it.GetEventType(), next))
		}
		sort.Strings(pairs)
		fmt.Printf("[%s] WithdrawCachedEvent по устройству за 10 с: %d\n", sub, len(pairs))
		for _, s := range pairs {
			fmt.Printf("    %s\n", s)
		}
	}
	// Новая подписка: снятых тегов в снимке быть не должно.
	t1 := time.Now()
	stop := p.subscribe(p.n1, "N1b")
	time.Sleep(4 * time.Second)
	stop()
	snap := devTags("N1b", t1)
	total := 0
	for _, ev := range p.since(t1, "N1b") {
		if k, _, _, _ := cacheBody(ev.it); k == "cacheable" {
			total++
		}
	}
	fmt.Printf("[N1b] новая подписка после удаления: CacheableEvent в снимке %d, тегов устройства %d %v\n", total, len(snap), sortedKeys(snap))
}

func sortedKeys(m map[string]string) []string {
	var s []string
	for k := range m {
		s = append(s, k)
	}
	sort.Strings(s)
	return s
}

func firstN(s []string, n int) []string {
	if len(s) > n {
		return append(append([]string(nil), s[:n]...), "…")
	}
	return s
}
