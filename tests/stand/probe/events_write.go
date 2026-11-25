package main

// Волна Е1, шаг 2 (ЗАПИСЬ в стенд): правки объектов Node1 при открытом журнале PullEvents.
// Строки: С-4 (событие конфигурации после срока токена потока), П3-1 (правка во время разрыва),
// П3-2 (переполнение очереди, режим flood), П3-4/П3-10/П-С-12 (камера с адресом вне сети),
// П3-8/П3-12/П-БД-18 (etag события против config_etag), П-БД-7, П-БД-19, П11-2 (создание и удаление).
// После пробы стенд возвращают к tests/stand/desired.json через POST /test/reset бакенда.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type writeProbe struct {
	j      *evJournal
	conn   *ngp.Conn
	mu     sync.Mutex
	sess   ngp.Session
	step   int
	failed int
}

func (w *writeProbe) ctx() (context.Context, context.CancelFunc) {
	w.mu.Lock()
	tok := w.sess.Token
	w.mu.Unlock()
	c, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	return ngp.WithToken(c, tok), cancel
}

// etags читает config_etag объектов; uid, которых нет, — «not_found».
func (w *writeProbe) etags(uids []string) map[string]string {
	out := map[string]string{}
	if len(uids) == 0 {
		return out
	}
	c, cancel := w.ctx()
	defer cancel()
	units, nf, unr, err := w.conn.ListUnitsStream(c, uids, 0)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	for _, u := range units {
		out[u.UID] = u.ConfigETag
	}
	for _, u := range nf {
		out[u] = "not_found"
	}
	for _, u := range unr {
		out[u] = "unreachable"
	}
	return out
}

// edit выполняет правку, пишет в журнал начало и конец, затем через settle читает config_etag.
func (w *writeProbe) edit(label string, read []string, settle time.Duration, do func(context.Context) (ngp.ChangeResult, error)) ngp.ChangeResult {
	w.step++
	n := w.step
	w.j.write(map[string]any{"kind": "edit_start", "stream": "W", "step": n, "label": label})
	c, cancel := w.ctx()
	res, err := do(c)
	cancel()
	rec := map[string]any{"kind": "edit_done", "stream": "W", "step": n, "label": label}
	var added []string
	for _, a := range res.Added {
		added = append(added, a.UID)
	}
	if len(added) > 0 {
		rec["added"] = added
	}
	if err != nil {
		rec["err"] = err.Error()
		w.failed++
	}
	if len(res.Failed) > 0 {
		rec["failed"] = fmt.Sprintf("%+v", res.Failed)
		w.failed++
	}
	w.j.write(rec)
	fmt.Printf("%s W      шаг %d %s: added=%v failed=%v err=%v\n", w.j.at(), n, label, added, res.Failed, err)
	if settle > 0 {
		time.Sleep(settle)
		et := w.etags(append(append([]string(nil), read...), added...))
		w.j.write(map[string]any{"kind": "etag", "stream": "W", "step": n, "label": label, "etags": et})
	}
	return res
}

func (w *writeProbe) change(uid, typ string, props map[string]any) func(context.Context) (ngp.ChangeResult, error) {
	return func(c context.Context) (ngp.ChangeResult, error) {
		return w.conn.ChangeConfig(c, nil, []ngp.UnitChange{{UID: uid, Type: typ, Props: props}}, nil)
	}
}

// findDetector — первый AVDetector среди детей узла; на стенде он один (tests/stand/desired.json).
func (w *writeProbe) findDetector(node string) string {
	c, cancel := w.ctx()
	defer cancel()
	units, _, _, err := w.conn.ListUnitsStream(c, []string{"hosts/" + node}, 5)
	if err != nil {
		fail("ListUnitsStream %s: %v", node, err)
	}
	for _, u := range units {
		for _, ch := range u.Children {
			if ch.Type == "AVDetector" {
				return ch.UID
			}
		}
	}
	return ""
}

func probeEventsWrite(addr, name, ca string, creds map[string]string, out, mode string, floodN int) {
	if name != "Node1" {
		fail("-events-write рассчитан на объекты Node1 (tests/stand/desired.json)")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("events-write-%s-%s-%s.jsonl", mode, name, start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== Е1 шаг 2 (ЗАПИСЬ, %s): старт %s, журнал %s\n", mode, start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "node": name, "addr": addr, "filter": "adapter", "write": mode})

	conn, err := ngp.Dial(ngp.Config{Addr: addr, ServerName: name, CAFile: ca, CallTimeout: 60 * time.Second})
	if err != nil {
		fail("ngp.Dial: %v", err)
	}
	defer conn.Close()
	lc, lcancel := context.WithTimeout(context.Background(), 30*time.Second)
	adm, err := conn.Authenticate(lc, creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if err != nil {
		fail("вход администратора: %v", err)
	}
	sys, err := conn.Authenticate(lc, creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
	lcancel()
	if err != nil {
		fail("вход системной учётки: %v", err)
	}
	w := &writeProbe{j: j, conn: conn, sess: adm}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Продление токена правок; токен потока A (sys) не продлевается — С-4.
	go func() {
		t := time.NewTicker(3 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.mu.Lock()
				s := w.sess
				w.mu.Unlock()
				rc, c := context.WithTimeout(ctx, 30*time.Second)
				ns, err := conn.Renew(rc, s, time.Now())
				c()
				if err != nil {
					j.note("W", "продление токена правок: %v", err)
					continue
				}
				w.mu.Lock()
				w.sess = ns
				w.mu.Unlock()
			}
		}
	}()

	evcc := dialOpts(addr, name, ca)
	defer evcc.Close()
	p := &evProbe{j: j, ev: eventspb.NewDomainNotifierClient(evcc), filter: evFilters("adapter")}
	stamp := start.UnixNano()
	a, err := p.open(ctx, "A", fmt.Sprintf("cfg-probe-e1w-A-%d", stamp), sys.Token, 10*time.Second)
	if err != nil {
		fail("поток A: %v", err)
	}
	j.note("A", "открыт токеном системной учётки без продления, срок до %s", sys.ExpiresAt.Format(time.RFC3339))

	if mode == "flood" {
		floodRun(ctx, w, p, addr, name, ca, sys.Token, stamp, floodN)
		time.Sleep(10 * time.Second)
		fmt.Println("== итог")
		p.report(a)
		j.note("-", "конец, журнал %s, ошибок правок %d", path, w.failed)
		return
	}

	const (
		dev1 = "hosts/Node1/DeviceIpint.1"
		dev2 = "hosts/Node1/DeviceIpint.2"
		ch2  = "hosts/Node1/DeviceIpint.2/VideoChannel.0"
		stA  = "hosts/Node1/MultimediaStorage.AliceBlue"
	)
	det := w.findDetector("Node1")
	j.note("W", "детектор Node1: %q", det)
	gap := 8 * time.Second
	settle := 2 * time.Second
	time.Sleep(5 * time.Second) // снимок кэша и первый пульс — до правок
	w.edit("переименовать устройство 1", []string{dev1}, settle, w.change(dev1, "DeviceIpint", map[string]any{"display_name": "Главный вход Е1"}))
	time.Sleep(gap)
	w.edit("имя канала устройства 2", []string{dev2, ch2}, settle, w.change(ch2, "VideoChannel", map[string]any{"display_name": "Канал Е1"}))
	time.Sleep(gap)
	w.edit("пустое имя канала устройства 2", []string{dev2, ch2}, settle, w.change(ch2, "VideoChannel", map[string]any{"display_name": ""}))
	time.Sleep(gap)
	w.edit("порт устройства 2 = 81", []string{dev2}, settle, w.change(dev2, "DeviceIpint", map[string]any{"port": int32(81)}))
	time.Sleep(gap)
	w.edit("порт устройства 2 = 80", []string{dev2}, settle, w.change(dev2, "DeviceIpint", map[string]any{"port": int32(80)}))
	time.Sleep(gap)
	w.edit("переименовать хранилище AliceBlue", []string{stA}, settle, w.change(stA, "MultimediaStorage", map[string]any{"display_name": "Archive AliceBlue Е1"}))
	time.Sleep(gap)
	w.edit("выключить хранилище AliceBlue", []string{stA}, settle, w.change(stA, "MultimediaStorage", map[string]any{"enabled": false}))
	time.Sleep(gap)
	w.edit("включить хранилище AliceBlue", []string{stA}, settle, w.change(stA, "MultimediaStorage", map[string]any{"enabled": true}))
	time.Sleep(gap)
	if det != "" {
		w.edit("переименовать детектор", []string{det}, settle, w.change(det, "AVDetector", map[string]any{"display_name": "Детектор движения Е1"}))
		time.Sleep(gap)
		w.edit("выключить детектор", []string{det}, settle, w.change(det, "AVDetector", map[string]any{"enabled": false}))
		time.Sleep(gap)
		w.edit("включить детектор", []string{det}, settle, w.change(det, "AVDetector", map[string]any{"enabled": true}))
		time.Sleep(gap)
	}
	// Создание и удаление: ADDED, REMOVED и etag в REMOVED (П11-2, П-БД-7, П-БД-19).
	res := w.edit("создать детектор на канале устройства 2", []string{ch2}, settle, func(c context.Context) (ngp.ChangeResult, error) {
		return conn.ChangeConfig(c, []ngp.UnitAdd{{ParentUID: ch2, ParentType: "VideoChannel", Type: "AVDetector",
			Props: map[string]any{"detector": "MotionDetection", "display_name": "Детектор Е1"}}}, nil, nil)
	})
	time.Sleep(gap)
	if len(res.Added) > 0 && res.Added[0].UID != "" {
		uid := res.Added[0].UID
		w.edit("удалить созданный детектор", []string{uid, ch2}, settle, func(c context.Context) (ngp.ChangeResult, error) {
			return conn.Remove(c, []ngp.UnitRemove{{UID: uid, Type: "AVDetector"}})
		})
		time.Sleep(gap)
	}
	var stUID string
	w.edit("создать хранилище Lavender", nil, settle, func(c context.Context) (ngp.ChangeResult, error) {
		uid, r, err := conn.AddStorage(c, "Node1", map[string]any{"color": "Lavender", "display_name": "Archive Lavender Е1"})
		stUID = uid
		return ngp.ChangeResult{Added: []ngp.AddResult{{UID: uid}}, Failed: r.Failed}, err
	})
	time.Sleep(gap)
	if stUID != "" {
		w.edit("удалить хранилище Lavender", []string{stUID}, settle, func(c context.Context) (ngp.ChangeResult, error) {
			return conn.Remove(c, []ngp.UnitRemove{{UID: stUID, Type: "MultimediaStorage"}})
		})
		time.Sleep(gap)
	}
	var devUID string
	w.edit("создать выключенное устройство Virtual", nil, settle, func(c context.Context) (ngp.ChangeResult, error) {
		uid, r, err := conn.AddDevice(c, "Node1", map[string]any{"display_name": "Устройство Е1", "vendor": "Virtual",
			"model": "Virtual", "enabled": false, "address": "127.0.0.1", "port": int32(80), "user": "root"})
		devUID = uid
		return ngp.ChangeResult{Added: []ngp.AddResult{{UID: uid}}, Failed: r.Failed}, err
	})
	time.Sleep(gap)
	if devUID != "" {
		w.edit("удалить созданное устройство", []string{devUID}, settle, func(c context.Context) (ngp.ChangeResult, error) {
			return conn.Remove(c, []ngp.UnitRemove{{UID: devUID, Type: "DeviceIpint"}})
		})
		time.Sleep(gap)
	}
	// Три правки подряд без паузы (П3-8): etag каждого события против итогового config_etag.
	for i := 1; i <= 3; i++ {
		st := time.Duration(0)
		if i == 3 {
			st = settle
		}
		w.edit(fmt.Sprintf("серия: имя устройства 1, правка %d из 3", i), []string{dev1}, st,
			w.change(dev1, "DeviceIpint", map[string]any{"display_name": fmt.Sprintf("Главный вход Е1-%d", i)}))
	}
	time.Sleep(gap)

	// Разрыв (П3-1): правка, пока подписка B закрыта; затем тот же id.
	idB := fmt.Sprintf("cfg-probe-e1w-B-%d", stamp)
	if b1, err := p.open(ctx, "B1", idB, sys.Token, 10*time.Second); err != nil {
		j.note("B1", "открыть не удалось: %v", err)
	} else {
		time.Sleep(3 * time.Second)
		j.note("B1", "клиент отменяет поток")
		b1.cancel()
		<-b1.done
		w.edit("правка во время разрыва B", []string{dev1}, 0, w.change(dev1, "DeviceIpint", map[string]any{"display_name": "Главный вход разрыв"}))
		if b3, _ := p.reopen(ctx, "B3", idB, sys.Token, 50*time.Millisecond, 30*time.Second); b3 != nil {
			time.Sleep(10 * time.Second)
			b3.cancel()
			<-b3.done
			p.report(b3)
		}
	}
	time.Sleep(gap)

	// Камера с адресом вне сети (П3-4, П3-10, П-С-12): состояние, затем восстановление.
	w.edit("адрес устройства 2 вне сети 10.255.255.1", []string{dev2}, settle, w.change(dev2, "DeviceIpint", map[string]any{"address": "10.255.255.1"}))
	time.Sleep(60 * time.Second)
	w.edit("адрес устройства 2 = 127.0.0.1", []string{dev2}, settle, w.change(dev2, "DeviceIpint", map[string]any{"address": "127.0.0.1"}))
	time.Sleep(30 * time.Second)

	// С-4: правка после срока токена потока A.
	if d := time.Until(sys.ExpiresAt.Add(20 * time.Second)); d > 0 {
		j.note("W", "жду срока токена потока A: %v", d.Round(time.Second))
		time.Sleep(d)
	}
	w.edit("после срока токена A: имя устройства 1", []string{dev1}, settle, w.change(dev1, "DeviceIpint", map[string]any{"display_name": "Главный вход"}))
	time.Sleep(gap)
	// Остальные имена вернёт /test/reset; хранилищу и каналу — сразу.
	w.edit("вернуть имя хранилища AliceBlue", []string{stA}, settle, w.change(stA, "MultimediaStorage", map[string]any{"display_name": "Archive AliceBlue"}))
	if det != "" {
		w.edit("вернуть имя детектора", []string{det}, settle, w.change(det, "AVDetector", map[string]any{"display_name": "Детектор движения"}))
	}
	time.Sleep(gap)
	fmt.Println("== итог")
	p.report(a)
	j.note("-", "конец, журнал %s, ошибок правок %d", path, w.failed)
}

// floodRun — П3-2: подписка Q открыта, но не читается; серия правок; затем Q читается до конца.
func floodRun(ctx context.Context, w *writeProbe, p *evProbe, addr, name, ca, tok string, stamp int64, n int) {
	// Явное окно выключает рост окна по BDP: непрочитанные пакеты копятся на сервере.
	qcc := dialOpts(addr, name, ca, grpc.WithInitialWindowSize(65535), grpc.WithInitialConnWindowSize(65535))
	defer qcc.Close()
	qctx, qcancel := context.WithCancel(ctx)
	defer qcancel()
	cs, err := eventspb.NewDomainNotifierClient(qcc).PullEvents(withTok(qctx, tok),
		&eventspb.PullEventsRequest{SubscriptionId: fmt.Sprintf("cfg-probe-e1w-Q-%d", stamp), Filters: p.filter})
	if err != nil {
		fail("поток Q: %v", err)
	}
	w.j.note("Q", "открыт, не читается")
	det := w.findDetector("Node1")
	if det == "" {
		fail("нет детектора Node1 для серии правок")
	}
	t0 := time.Now()
	for i := 1; i <= n; i++ {
		c, cancel := w.ctx()
		_, err := w.conn.ChangeConfig(c, nil, []ngp.UnitChange{{UID: det, Type: "AVDetector",
			Props: map[string]any{"display_name": fmt.Sprintf("Детектор Е1 серия %d", i)}}}, nil)
		cancel()
		if err != nil {
			w.j.note("W", "правка %d: %v", i, err)
			w.failed++
		}
		if i%100 == 0 {
			w.j.note("W", "серия: %d правок за %.1f с", i, time.Since(t0).Seconds())
		}
	}
	w.j.note("W", "серия: всего %d правок за %.1f с", n, time.Since(t0).Seconds())
	c, cancel := w.ctx()
	w.conn.ChangeConfig(c, nil, []ngp.UnitChange{{UID: det, Type: "AVDetector", Props: map[string]any{"display_name": "Детектор движения"}}}, nil)
	cancel()
	time.Sleep(5 * time.Second)
	w.j.note("Q", "начинаю читать")
	var packets, items, names int
	seen := map[string]bool{}
	end := "открыт"
	deadline := time.AfterFunc(60*time.Second, qcancel)
	defer deadline.Stop()
	for {
		pk, err := cs.Recv()
		if err != nil {
			end = err.Error()
			break
		}
		packets++
		items += len(pk.GetItems())
		for _, it := range pk.GetItems() {
			if it.GetEventType() == eventspb.EEventType_ET_ConfigChangedEvent {
				m := &eventspb.ConfigChangedEvent{}
				if it.GetBody().UnmarshalTo(m) == nil {
					names++
					seen[m.GetEtag()] = true
				}
			}
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	w.j.write(map[string]any{"kind": "flood_q", "stream": "Q", "packets": packets, "items": items, "config_events": names, "etags": len(keys), "end": end})
	w.j.note("Q", "прочитано пакетов %d, событий %d, ConfigChangedEvent %d (разных etag %d); конец: %s",
		packets, items, names, len(keys), strings.TrimSpace(end))
}
