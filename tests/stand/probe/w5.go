package main

// Волна В5 части С-ADR-024: цена двух чтений, которые ADR-024 добавил на путь записи.
// Только чтение. (1) признак недавней записи — ключ history SharedKV тем же вызовом, что бакенд
// (oprec.Store.RecentWrite, internal/httpapi/misswait.go); (2) свежая привязка записи камеры —
// ListUnitsStream одного uid ArchiveContext с маской 0x1 (internal/opstep/deletion.go, recordedStream).
// Привязки берутся из детей хранилища AliceBlue на Node1.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	securitypb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/security"
	"github.com/romarus-top/configurator-backend/internal/ngp"
	"github.com/romarus-top/configurator-backend/internal/oprec"
)

func probeW5(nodes, creds map[string]string, node string, repeats int, bind bool) {
	if node == "" {
		node = "Node1"
	}
	n := r2Dial(nodes, creds, node)
	defer n.close()

	records := oprec.New()
	var historyTimes []time.Duration
	for i := 0; i < repeats; i++ {
		c, cancel := n.ctx("admin")
		start := time.Now()
		_, err := records.RecentWrite(c, n.conn, time.Now(), 2*time.Second)
		elapsed := time.Since(start)
		cancel()
		if err != nil {
			fmt.Printf("history: ошибка на %d-м чтении: %v\n", i+1, err)
			return
		}
		historyTimes = append(historyTimes, elapsed)
	}
	w5Print("history (RecentWrite)", historyTimes)

	c, cancel := n.ctx("admin")
	r, err := configpb.NewConfigurationServiceClient(n.cc).ListUnits(c, &configpb.ListUnitsRequest{UnitUids: []string{edgeAlice}})
	cancel()
	if err != nil || len(r.GetUnits()) == 0 {
		fmt.Printf("AliceBlue не читается: %v\n", err)
		return
	}
	var contexts []string
	for _, child := range r.GetUnits()[0].GetUnits() {
		if child.GetType() == "ArchiveContext" {
			contexts = append(contexts, child.GetUid())
		}
	}
	fmt.Printf("привязок ArchiveContext у AliceBlue: %d\n", len(contexts))
	if len(contexts) == 0 && bind {
		uid, cleanup := w5BoundDevice(nodes, creds)
		defer cleanup()
		if uid != "" {
			contexts = []string{uid}
		}
	}
	if len(contexts) == 0 {
		return
	}
	var bindingTimes []time.Duration
	for i := 0; i < repeats; i++ {
		uid := contexts[i%len(contexts)]
		c, cancel := context.WithTimeout(ngp.WithToken(context.Background(), n.admin), 60*time.Second)
		start := time.Now()
		units, _, unreachable, err := n.conn.ListUnitsStream(c, []string{uid}, 0x1)
		elapsed := time.Since(start)
		cancel()
		if err != nil || len(unreachable) > 0 || len(units) == 0 {
			fmt.Printf("привязка %d-я: ошибка %v, недоступны %v, объектов %d\n", i+1, err, unreachable, len(units))
			return
		}
		bindingTimes = append(bindingTimes, elapsed)
	}
	w5Print("ArchiveContext (ListUnitsStream, 0x1)", bindingTimes)
}

func w5Print(label string, times []time.Duration) {
	sorted := slices.Clone(times)
	slices.Sort(sorted)
	at := func(q float64) time.Duration { return sorted[min(len(sorted)-1, int(q*float64(len(sorted))))] }
	fmt.Printf("%s: n=%d мин=%v медиана=%v p95=%v макс=%v\n", label, len(sorted),
		sorted[0].Round(100*time.Microsecond), at(0.5).Round(100*time.Microsecond),
		at(0.95).Round(100*time.Microsecond), sorted[len(sorted)-1].Round(100*time.Microsecond))
}

// w5BoundDevice — ЗАПИСЬ (-w5-bind): пробное устройство Virtual «W5 …» на Node1 с привязкой к AliceBlue,
// как проба -actx (actx.go). Возвращает uid его ArchiveContext и уборку, которая удаляет устройство.
func w5BoundDevice(nodes, creds map[string]string) (string, func()) {
	n := r2Dial(nodes, creds, "Node1")
	p := &edgeProbe{n: n, creds: creds, cfg: configpb.NewConfigurationServiceClient(n.cc),
		dom: domainpb.NewDomainServiceClient(n.cc), sec: securitypb.NewSecurityServiceClient(n.cc)}
	p.tag = time.Now().Format("150405")
	cleanup := func() { p.cleanup(); n.close() }
	r := p.raw("admin", "пробное устройство с привязкой к AliceBlue", &configpb.ChangeConfigRequest{ForceAddUnits: true,
		Added: []*configpb.Unit{{Uid: "hosts/Node1", Type: "Node", Units: []*configpb.Unit{z1Unit("", "DeviceIpint",
			z1Virtual("W5 "+p.tag, map[string]any{"display_id": "W5" + p.tag, "archiveBinding": edgeAlice, "recordingMode": "always"}))}}}})
	for _, uid := range r.GetAdded() {
		if strings.Count(uid, "/") == 2 {
			p.created = append(p.created, uid)
		}
	}
	if len(p.created) == 0 {
		fmt.Println("пробное устройство не создано")
		return "", cleanup
	}
	uid := ngp.ArchiveContextUID(edgeAlice, z1AP(p.created[0], 0))
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if got, err := p.list("admin", uid); err == nil && len(got.GetUnits()) > 0 {
			fmt.Printf("пробная привязка %s\n", uid)
			return uid, cleanup
		}
	}
	fmt.Printf("привязка %s не появилась за 10 с\n", uid)
	return "", cleanup
}
