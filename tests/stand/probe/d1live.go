package main

// Волна И1 плана docs/plans/С-исправления-по-находкам.md (ЗАПИСЬ в стенд): Д1-1 кодом бакенда.
// Проба строит индекс через Node1 (index.Load, index.Rebuild), запускает живой индекс
// (internal/live) с настоящей подпиской и через Node1 принимает свободный Node3 (AddNode),
// затем исключает его (DropNode). Проба печатает каждое изменение узлов, которое живой индекс
// отдал в поток, и связь и allocated Node3 в индексе. Ожидание: ни одного StatusOnly у узлов,
// Node3 после приёма allocated=true, после исключения — allocated=false, пересборки с причиной
// domain-membership в журнале. Node1 и Node2 из домена проба не выводит.
// После пробы Node3 должен снова быть свободным: иначе .run/nodeflip drop Node3.

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/live"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

type d1LivePub struct {
	mu      sync.Mutex
	start   time.Time
	cache   *index.Cache
	key     index.Key
	nodeUID map[string]string // внешний uid → метка (узел или камера)
	status  int               // StatusOnly у отслеживаемых записей
}

func (p *d1LivePub) Publish(_ string, changes []index.Change) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cur := p.cache.Current(p.key)
	for _, c := range changes {
		if p.nodeUID[c.UID] == "" {
			continue
		}
		link, allocated := "", any(nil)
		if cur != nil {
			if e, err := cur.Get(c.UID); err == nil {
				link, allocated = e.Status.Link, e.Properties["allocated"]
			}
		}
		if c.StatusOnly {
			p.status++
		}
		fmt.Printf("+%-8v поток: %s %s %s status_only=%v link=%s allocated=%v\n",
			time.Since(p.start).Round(time.Millisecond), c.Type, c.Kind, p.nodeUID[c.UID], c.StatusOnly, link, allocated)
	}
}

func d1LiveNode(idx *index.Index, name string) (index.Entry, bool) {
	if idx == nil {
		return index.Entry{}, false
	}
	return idx.ByNGP("hosts/" + name)
}

func probeD1Live(nodes, creds map[string]string) {
	start := time.Now()
	fmt.Printf("== И1 (ЗАПИСЬ): старт %s; живой индекс через Node1, AddNode и DropNode %s\n", start.Format(time.RFC3339), d1Node)
	n1 := m1Connect(&evJournal{f: devNull(), start: start}, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()

	build := func(ctx context.Context, s ngp.Session, prev *index.Index) (*index.Index, error) {
		snap, err := index.Load(ngp.WithToken(ctx, s.Token), n1.conn)
		if err != nil {
			return nil, err
		}
		return index.Rebuild(snap, prev)
	}
	cache := index.NewCache(time.Now)
	defer cache.Close()
	key := index.Key{Generation: 1}
	c, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	idx, err := cache.Get(c, key, func(ctx context.Context) (*index.Index, error) { return build(ctx, n1.adm, nil) })
	cancel()
	if err != nil {
		fail("индекс: %v", err)
	}
	before, ok := d1LiveNode(idx, d1Node)
	if !ok {
		fail("%s нет в индексе", d1Node)
	}
	if a, _ := before.Properties["allocated"].(bool); a {
		fail("%s уже в домене: сначала .run/nodeflip drop %s", d1Node, d1Node)
	}
	pub := &d1LivePub{start: start, cache: cache, key: key, nodeUID: map[string]string{}}
	for _, name := range []string{"Node1", "Node2", "Node3", "Node4"} {
		if e, ok := d1LiveNode(idx, name); ok {
			pub.nodeUID[e.UID] = name
		}
	}
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	m := live.New(live.Options{Instance: "probe-i1", Source: n1.conn, Store: cache, Publisher: pub, Build: build, Log: log})
	defer m.Close()
	m.Ensure(key, n1.adm)
	time.Sleep(5 * time.Second) // подписка и первая пересборка (resync)
	fmt.Printf("+%-8v до приёма: %s uid=%s link=%s allocated=%v\n", time.Since(start).Round(time.Millisecond),
		d1Node, before.UID, before.Status.Link, before.Properties["allocated"])

	wait := func(label string, want bool) {
		t0 := time.Now()
		for time.Since(t0) < 90*time.Second {
			if e, ok := d1LiveNode(cache.Current(key), d1Node); ok {
				if a, _ := e.Properties["allocated"].(bool); a == want {
					fmt.Printf("+%-8v %s: индекс через %v — %s link=%s allocated=%v\n", time.Since(start).Round(time.Millisecond),
						label, time.Since(t0).Round(time.Millisecond), d1Node, e.Status.Link, a)
					return
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		e, ok := d1LiveNode(cache.Current(key), d1Node)
		fmt.Printf("+%-8v %s: за 90 с индекс не сменил allocated (есть=%v link=%s allocated=%v)\n",
			time.Since(start).Round(time.Millisecond), label, ok, e.Status.Link, e.Properties["allocated"])
	}

	c, cancel = n1.ctx()
	add, err := domainpb.NewDomainManagerClient(n1.cc).AddNode(c, &domainpb.AddNodeRequest{NodeName: d1Node})
	cancel()
	fmt.Printf("+%-8v AddNode %s: %s %v\n", time.Since(start).Round(time.Millisecond), d1Node, add.GetStatus(), errText(err))
	wait("приём", true)
	time.Sleep(10 * time.Second) // хвост событий приёма

	c, cancel = n1.ctx()
	drop, err := domainpb.NewDomainManagerClient(n1.cc).DropNode(c, &domainpb.DropNodeRequest{NodeName: d1Node})
	cancel()
	fmt.Printf("+%-8v DropNode %s: %s %v\n", time.Since(start).Round(time.Millisecond), d1Node, drop.GetStatus(), errText(err))
	wait("исключение", false)
	time.Sleep(10 * time.Second)

	after, _ := d1LiveNode(cache.Current(key), d1Node)
	pub.mu.Lock()
	status := pub.status
	pub.mu.Unlock()
	fmt.Printf("== итог: StatusOnly у узлов %d (ждали 0); %s link %s → %s, allocated %v → %v\n",
		status, d1Node, before.Status.Link, after.Status.Link, before.Properties["allocated"], after.Properties["allocated"])
}

func devNull() *os.File {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		fail("%v", err)
	}
	return f
}
