package main

// Волна И2 плана docs/plans/С-исправления-по-находкам.md (ЗАПИСЬ в стенд): Л-5 кодом бакенда.
// Проба строит индекс через Node1 и запускает живой индекс (internal/live) с настоящей подпиской.
// Проба печатает связь Node1, Node2 и всех записей камер Node2 (камера, поток) в индексе.
// Супервизор снимает задачу Node2 (DELETE /v1/tasks/ngp/Node2/jobs), через 60 с ставит её снова
// (PUT) и ждёт, пока Node2 вернётся в сеть. Проба печатает изменения Node2 и камер 3, 4 в потоке
// и их связь в индексе. Ожидание (В-И2): пока Node2 не online, камера 3 — unknown, в том числе
// после кэша NGP с is_activated=true; после возврата — online по событию камеры.
// После пробы — python3 scripts/stand-nodes.py (порт Node2 меняется).

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/index"
	"github.com/romarus-top/configurator-backend/internal/live"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

func probeO1Live(nodes, creds map[string]string) {
	start := time.Now()
	fmt.Printf("== И2 (ЗАПИСЬ): старт %s; живой индекс через Node1, остановка и запуск Node2\n", start.Format(time.RFC3339))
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
	// Метки: узлы и все записи их камер (у камеры и главного потока одна точка доступа).
	pub := &d1LivePub{start: start, cache: cache, key: key, nodeUID: map[string]string{}}
	var order []string
	for _, n := range []string{"Node1", "Node2"} {
		node, ok := idx.ByNGP("hosts/" + n)
		if !ok {
			continue
		}
		pub.nodeUID[node.UID] = n
		order = append(order, node.UID)
		if n == "Node1" {
			continue
		}
		for _, uid := range idx.ServerEntries(node.UID) {
			e, _ := idx.Get(uid)
			short := e.NGPUID[len("hosts/"+n+"/"):]
			if i := strings.Index(short, "/"); i > 0 {
				short = short[:i]
			}
			pub.nodeUID[uid] = e.Kind + ":" + short
			order = append(order, uid)
		}
	}
	show := func(label string) {
		cur := cache.Current(key)
		line := ""
		for _, uid := range order {
			e, err := cur.Get(uid)
			if err != nil {
				line += fmt.Sprintf(" %s=нет", pub.nodeUID[uid])
				continue
			}
			line += fmt.Sprintf(" %s=%s", pub.nodeUID[uid], e.Status.Link)
			if e.Unreachable {
				line += "(unreachable)"
			}
		}
		fmt.Printf("+%-8v [%s]%s\n", time.Since(start).Round(time.Millisecond), label, line)
	}
	camera3 := func() string {
		for _, uid := range order {
			if pub.nodeUID[uid] == "camera:DeviceIpint.3" {
				e, _ := cache.Current(key).Get(uid)
				return e.Status.Link
			}
		}
		return ""
	}
	node2 := func() string { e, _ := cache.Current(key).ByNGP("hosts/Node2"); return e.Status.Link }
	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	m := live.New(live.Options{Instance: "probe-i2", Source: n1.conn, Store: cache, Publisher: pub, Build: build, Log: log})
	defer m.Close()
	m.Ensure(key, n1.adm)
	time.Sleep(5 * time.Second)
	show("до")

	code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node2/jobs")
	fmt.Printf("+%-8v DELETE /tasks/ngp/Node2/jobs: %d %s %v\n", time.Since(start).Round(time.Millisecond), code, body, errText(err))
	for range 12 {
		time.Sleep(5 * time.Second)
		show("отказ")
	}
	code, body, err = o1SVCall("PUT", "/tasks/ngp/Node2/jobs")
	fmt.Printf("+%-8v PUT /tasks/ngp/Node2/jobs: %d %s %v\n", time.Since(start).Round(time.Millisecond), code, body, errText(err))
	t0 := time.Now()
	for time.Since(t0) < 4*time.Minute {
		time.Sleep(5 * time.Second)
		show("возврат")
		if camera3() == "online" && node2() == "online" {
			break
		}
	}
	time.Sleep(10 * time.Second)
	show("итог")
}
