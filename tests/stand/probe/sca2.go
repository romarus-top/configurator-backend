package main

// Волна А2 плана docs/plans/С-расхождения-событий.md: П-С-20 и П-С-21 (docs/dev-notes/проверки-на-стенде.md).
// П-С-20 (ЗАПИСЬ: имя устройства 1 меняется и возвращается) — фильтры PullEvents типа 44 по subject:
// короткий узел, полное имя пакета, тип пакета, «hosts/узел» и без subject.
// П-С-21 (без записи) — занятость subscription_id после разрыва со стороны клиента и
// DisconnectEventChannel сразу после разрыва. Журнал — .run/sca2/; токены не печатаются.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	eventspb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/events"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

func probeSCA2(nodes, creds map[string]string, out string, repeats int) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("sca2-%s.jsonl", start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	defer f.Close()
	j := &evJournal{f: f, start: start}
	fmt.Printf("== С-А2: старт %s, журнал %s\n", start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -sc-a2"})
	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()
	scSubjects(j, n1, start.UnixNano())
	scLinger(j, n1, start.UnixNano(), repeats)
}

// scSubjects — П-С-20.
func scSubjects(j *evJournal, n *m1Node, stamp int64) {
	const dev1 = "hosts/Node1/DeviceIpint.1"
	subjects := []string{"Node1", dev1, "DeviceIpint", "hosts/Node1", ""}
	client := eventspb.NewDomainNotifierClient(n.cc)
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), n.sys.Token))
	defer cancel()
	var mu sync.Mutex
	got := map[string][]string{} // subject фильтра → etag событий пакета dev1
	subjOf := map[string][]string{}
	for i, subj := range subjects {
		filter := &eventspb.EventFilters{Include: []*eventspb.EventFilter{{EventType: eventspb.EEventType_ET_ConfigChangedEvent, Subject: subj}}}
		id := fmt.Sprintf("cfg-probe-sca2-subj%d-%d", i, stamp)
		stream, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: filter})
		if err != nil {
			j.note("S20", "фильтр %q: PullEvents %v", subj, err)
			continue
		}
		go func(subj string) {
			for {
				packet, err := stream.Recv()
				if err != nil {
					return
				}
				for _, item := range packet.GetItems() {
					var body eventspb.ConfigChangedEvent
					if item.GetBody() == nil || item.GetBody().UnmarshalTo(&body) != nil || body.GetName() != dev1 {
						continue
					}
					j.write(map[string]any{"kind": "event", "stream": "S20", "filter": subj, "item": evItem(item)})
					mu.Lock()
					got[subj] = append(got[subj], body.GetEtag())
					subjOf[subj] = item.GetSubjects()
					mu.Unlock()
				}
			}
		}(subj)
	}
	time.Sleep(3 * time.Second)
	name, _, err := (&m1Probe{j: j}).unitName(n, dev1)
	if err != nil {
		j.note("S20", "имя устройства 1: %v — правки нет", err)
		return
	}
	edit := func(label, value string) {
		c, cl := n.ctx()
		_, err := changeOn(n, dev1, "DeviceIpint", map[string]any{"display_name": value})(c)
		cl()
		j.note("S20", "%s: %q err=%v", label, value, err)
		time.Sleep(4 * time.Second)
	}
	edit("ЗАПИСЬ имя устройства 1", fmt.Sprintf("%s С-А2-%d", name, stamp%1000))
	edit("ЗАПИСЬ возврат имени устройства 1", name)
	mu.Lock()
	defer mu.Unlock()
	for _, subj := range subjects {
		fmt.Printf("ФАКТ П-С-20: фильтр subject=%q — событий пакета %s: %d; subjects события %v\n",
			subj, dev1, len(got[subj]), subjOf[subj])
	}
}

// scOpen открывает PullEvents и ждёт первого пакета: OK — канал открыт, иначе код отказа.
// Фильтр берёт тип 22: снимок кэша приходит сразу после открытия, пульса ждать не нужно.
func scOpen(client eventspb.DomainNotifierClient, token, id string) (codes.Code, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ngp.WithToken(context.Background(), token))
	filter := &eventspb.EventFilters{Include: []*eventspb.EventFilter{
		{EventType: eventspb.EEventType_ET_ObjectActivatedEvent}, {EventType: eventspb.EEventType_ET_ConfigChangedEvent},
	}}
	stream, err := client.PullEvents(ctx, &eventspb.PullEventsRequest{SubscriptionId: id, Filters: filter})
	if err == nil {
		done := make(chan error, 1)
		go func() { _, e := stream.Recv(); done <- e }()
		select {
		case err = <-done:
		case <-time.After(7 * time.Second):
			err = status.Error(codes.DeadlineExceeded, "нет первого пакета за 7 с")
		}
	}
	return status.Code(err), cancel
}

// scLinger — П-С-21.
func scLinger(j *evJournal, n *m1Node, stamp int64, repeats int) {
	client := eventspb.NewDomainNotifierClient(n.cc)
	token := n.sys.Token
	var delays []time.Duration
	for i := range repeats {
		id := fmt.Sprintf("cfg-probe-sca2-linger%d-%d", i, stamp)
		code, cancel := scOpen(client, token, id)
		if code != codes.OK {
			cancel()
			j.note("S21", "повтор %d: первое открытие %v", i, code)
			continue
		}
		cancel() // разрыв со стороны клиента: RST_STREAM
		broke := time.Now()
		refused := 0
		for {
			attempt := time.Now()
			code, c2 := scOpen(client, token, id)
			if code == codes.OK {
				c2()
				d := attempt.Sub(broke)
				delays = append(delays, d)
				j.note("S21", "повтор %d: открыт через %d мс после разрыва, ALREADY_EXISTS %d раз", i, d.Milliseconds(), refused)
				break
			}
			c2()
			if code != codes.AlreadyExists || time.Since(broke) > 15*time.Second {
				j.note("S21", "повтор %d: отказ %v через %d мс", i, code, time.Since(broke).Milliseconds())
				break
			}
			refused++
			time.Sleep(25 * time.Millisecond)
		}
		disconnect(client, token, id)
	}
	sort.Slice(delays, func(a, b int) bool { return delays[a] < delays[b] })
	ms := make([]string, len(delays))
	for i, d := range delays {
		ms[i] = fmt.Sprint(d.Milliseconds())
	}
	fmt.Printf("ФАКТ П-С-21: задержка до открытия тем же id после разрыва, мс (%d повторов): %s\n", len(delays), strings.Join(ms, ", "))

	for i := range repeats / 2 {
		id := fmt.Sprintf("cfg-probe-sca2-disc%d-%d", i, stamp)
		code, cancel := scOpen(client, token, id)
		if code != codes.OK {
			cancel()
			continue
		}
		cancel()
		dErr := disconnect(client, token, id)
		code, c2 := scOpen(client, token, id)
		c2()
		fmt.Printf("ФАКТ П-С-21: разрыв, сразу DisconnectEventChannel (err=%v), открытие тем же id — %v\n", dErr, code)
		j.write(map[string]any{"kind": "note", "stream": "S21", "msg": fmt.Sprintf("disconnect %d: %v → %v", i, dErr, code)})
		disconnect(client, token, id)
	}
}

func disconnect(client eventspb.DomainNotifierClient, token, id string) error {
	ctx, cancel := context.WithTimeout(ngp.WithToken(context.Background(), token), 10*time.Second)
	defer cancel()
	_, err := client.DisconnectEventChannel(ctx, &eventspb.DisconnectEventChannelRequest{SubscriptionId: id})
	return err
}
