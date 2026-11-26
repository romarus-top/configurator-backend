package main

// Волна С1 плана docs/plans/С-проверки-на-стенде.md: снимок супервизора и возврат к нему (П-С-7).
// Фаза before (только чтение NGP; POST /v1/config/backup создаёт файл снимка у супервизора):
// состояние стенда через Node1 (узлы, корень, камеры, индекс, группы, SharedKV configurator/),
// ключи Consul с хешами значений, задачи супервизора; затем снимок, его копия в .run/c1/ и
// CollectBackup обоих узлов. Фаза restore (ЗАПИСЬ: все узлы останавливаются, только после «да»
// владельца в чате): POST /v1/config/restore с файлом фазы before, раз в 2 с — задачи, проверки
// здоровья, статус агента; если супервизор сам задачи не запустил за -c1-wait, проба запускает
// каждую бывшую задачу PUT .../jobs; ждёт, пока NativeBL Node1 и Node2 отдадут свои устройства,
// и снимает состояние «после» с тем же разбором. Журнал — JSONL в .run/c1/.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	maintpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/maintenance"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const c1Consul = "http://127.0.0.1:8500/v1"

// c1State — сравниваемое состояние стенда.
type c1State struct {
	Label   string            `json:"label"`
	At      string            `json:"at"`
	Jobs    map[string]string `json:"jobs"`    // узел → desired/status
	Nodes   []string          `json:"nodes"`   // EnumerateNodes через Node1
	Root    []string          `json:"root"`    // uid корня и детей ListUnitsStream
	Cameras []string          `json:"cameras"` // ListCameras: access point, имя, включена
	Groups  []string          `json:"groups"`  // uid|имя|родитель
	KV      map[string]string `json:"kv"`      // ключ configurator/ → sha256 значения
	KVRev   map[string]string `json:"kv_rev"`  // ключ → ревизия
	Consul  map[string]string `json:"consul"`  // ключ Consul → sha256 значения
	Errors  []string          `json:"errors,omitempty"`
}

func c1Get(url string) ([]byte, error) {
	cl := &http.Client{Timeout: 30 * time.Second}
	resp, err := cl.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return b, fmt.Errorf("%s: %d %.200s", url, resp.StatusCode, b)
	}
	return b, err
}

func c1Jobs() (map[string]string, error) {
	b, err := c1Get(o1SV + "/tasks/ngp/*/jobs")
	if err != nil {
		return nil, err
	}
	var st map[string]struct{ Desired, Status string }
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("задачи: %v: %.200s", err, b)
	}
	out := map[string]string{}
	for k, v := range st {
		out[k] = v.Desired + "/" + v.Status
	}
	return out, nil
}

func c1Health() string {
	b, err := c1Get(o1SV + "/health/service/axxon-next-node")
	if err != nil {
		return "ошибка " + err.Error()
	}
	var entries []struct {
		Service struct{ Tags []string }
		Checks  []struct{ Status string }
	}
	if err := json.Unmarshal(b, &entries); err != nil {
		return "ошибка " + err.Error()
	}
	var out []string
	for _, e := range entries {
		var cs []string
		for _, c := range e.Checks {
			cs = append(cs, c.Status)
		}
		port := ""
		for _, t := range e.Service.Tags {
			if v, ok := strings.CutPrefix(t, "port-nativebl="); ok {
				port = v
			}
		}
		name := ""
		if len(e.Service.Tags) > 0 {
			name = e.Service.Tags[0]
		}
		out = append(out, fmt.Sprintf("%s:%s%v", name, port, cs))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func c1ConsulKV() (map[string]string, error) {
	b, err := c1Get(c1Consul + "/kv/?recurse")
	if err != nil {
		return nil, err
	}
	var items []struct {
		Key   string
		Value string
	}
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, it := range items {
		v, _ := base64.StdEncoding.DecodeString(it.Value)
		h := sha256.Sum256(v)
		out[it.Key] = hex.EncodeToString(h[:8])
	}
	return out, nil
}

func c1State0(j *evJournal, n *m1Node, label string) *c1State {
	s := &c1State{Label: label, At: time.Now().Format(time.RFC3339), KV: map[string]string{}, KVRev: map[string]string{}}
	e := func(what string, err error) {
		if err != nil {
			s.Errors = append(s.Errors, what+": "+errText(err))
		}
	}
	var err error
	s.Jobs, err = c1Jobs()
	e("задачи", err)
	s.Consul, err = c1ConsulKV()
	e("Consul", err)
	c, cancel := n.ctx()
	defer cancel()
	nodes, err := n.conn.EnumerateNodes(c)
	e("EnumerateNodes", err)
	for _, x := range nodes {
		s.Nodes = append(s.Nodes, fmt.Sprintf("%s state=%s allocated=%v", x.Name, x.State, x.Allocated))
	}
	sort.Strings(s.Nodes)
	// Корень и узлы домена с детьми, маска 5 — как internal/index/load.go:112.
	us, _, unr, err := n.conn.ListUnitsStream(c, []string{"root"}, 0)
	e("ListUnitsStream root", err)
	var hosts []string
	for _, x := range nodes {
		if x.Allocated {
			hosts = append(hosts, "hosts/"+x.Name)
		}
	}
	hu, _, hunr, err := n.conn.ListUnitsStream(c, hosts, 5)
	e("ListUnitsStream узлов", err)
	us, unr = append(us, hu...), append(unr, hunr...)
	var walk func(u ngp.Unit)
	walk = func(u ngp.Unit) {
		s.Root = append(s.Root, u.UID)
		for _, ch := range u.Children {
			walk(ch)
		}
	}
	for _, u := range us {
		walk(u)
	}
	for _, x := range unr {
		s.Root = append(s.Root, "unreachable:"+x)
	}
	sort.Strings(s.Root)
	cams, err := n.conn.ListCameras(c, 1000)
	e("ListCameras", err)
	for _, cam := range cams {
		s.Cameras = append(s.Cameras, fmt.Sprintf("%s|%s|enabled=%v", cam.AccessPoint, cam.DisplayName, cam.Enabled))
	}
	sort.Strings(s.Cameras)
	gs, err := n.conn.ListGroups(c)
	e("ListGroups", err)
	for _, g := range gs {
		s.Groups = append(s.Groups, g.UID+"|"+g.Name+"|"+g.ParentID)
	}
	sort.Strings(s.Groups)
	recs, err := n.conn.KVGet(c, nil, false)
	e("KVGet", err)
	for _, r := range recs {
		h := sha256.Sum256(r.Value)
		s.KV[r.Key] = hex.EncodeToString(h[:8])
		s.KVRev[r.Key] = r.Revision
	}
	j.write(map[string]any{"kind": "state", "stream": "S", "state": s})
	fmt.Printf("%s S      [%s] задачи %v; узлов %d %v; корень %d uid; камер %d; групп %d; ключей configurator/ %d; ключей Consul %d; ошибки %v\n",
		j.at(), label, s.Jobs, len(s.Nodes), s.Nodes, len(s.Root), len(s.Cameras), len(s.Groups), len(s.KV), len(s.Consul), s.Errors)
	return s
}

// c1Diff печатает различия двух состояний.
func c1Diff(a, b *c1State) {
	list := func(name string, x, y []string) {
		mx, my := map[string]bool{}, map[string]bool{}
		for _, v := range x {
			mx[v] = true
		}
		for _, v := range y {
			my[v] = true
		}
		var gone, added []string
		for v := range mx {
			if !my[v] {
				gone = append(gone, v)
			}
		}
		for v := range my {
			if !mx[v] {
				added = append(added, v)
			}
		}
		sort.Strings(gone)
		sort.Strings(added)
		fmt.Printf("  %-8s до %d, после %d, пропало %d %v, появилось %d %v\n", name, len(x), len(y), len(gone), gone, len(added), added)
	}
	maps := func(name string, x, y map[string]string, show int) {
		var gone, added, changed []string
		for k, v := range x {
			w, ok := y[k]
			switch {
			case !ok:
				gone = append(gone, k)
			case w != v:
				changed = append(changed, k)
			}
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				added = append(added, k)
			}
		}
		sort.Strings(gone)
		sort.Strings(added)
		sort.Strings(changed)
		cut := func(s []string) []string {
			if len(s) > show {
				return append(s[:show:show], fmt.Sprintf("…ещё %d", len(s)-show))
			}
			return s
		}
		fmt.Printf("  %-8s до %d, после %d, пропало %d %v, появилось %d %v, изменилось %d %v\n", name, len(x), len(y),
			len(gone), cut(gone), len(added), cut(added), len(changed), cut(changed))
	}
	fmt.Printf("== сравнение [%s] → [%s]\n", a.Label, b.Label)
	maps("задачи", a.Jobs, b.Jobs, 10)
	list("узлы", a.Nodes, b.Nodes)
	list("корень", a.Root, b.Root)
	list("камеры", a.Cameras, b.Cameras)
	list("группы", a.Groups, b.Groups)
	maps("KV", a.KV, b.KV, 20)
	maps("KV-рев", a.KVRev, b.KVRev, 5)
	maps("Consul", a.Consul, b.Consul, 25)
}

func c1Open(out, name string) (*evJournal, *os.File, string) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		fail("каталог журнала: %v", err)
	}
	start := time.Now()
	path := filepath.Join(out, fmt.Sprintf("c1-%s-%s.jsonl", name, start.Format("20060102-150405")))
	f, err := os.Create(path)
	if err != nil {
		fail("журнал: %v", err)
	}
	return &evJournal{f: f, start: start}, f, path
}

func c1SaveState(out string, s *c1State) {
	b, _ := json.MarshalIndent(s, "", " ")
	p := filepath.Join(out, "state-"+s.Label+".json")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		fail("состояние: %v", err)
	}
	fmt.Printf("== состояние [%s] — %s\n", s.Label, p)
}

func probeC1Before(nodes, creds map[string]string, out string) {
	j, f, path := c1Open(out, "before")
	defer f.Close()
	fmt.Printf("== С1 before: старт %s, журнал %s\n", j.start.Format(time.RFC3339), path)
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -c1 before"})
	n1 := m1Connect(j, nodes, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()
	s := c1State0(j, n1, "до")
	c1SaveState(out, s)

	t0 := time.Now()
	code, body, err := o1SVCall("POST", "/config/backup")
	fmt.Printf("%s H      POST /config/backup: %d за %d мс: %s %v\n", j.at(), code, time.Since(t0).Milliseconds(), body, err)
	j.write(map[string]any{"kind": "backup", "code": code, "body": body, "err": errText(err), "ms": time.Since(t0).Milliseconds()})
	if err != nil || code != http.StatusCreated {
		fail("снимок не создан")
	}
	var url string
	if json.Unmarshal([]byte(body), &url) != nil || !strings.HasPrefix(url, "/backups/") {
		fail("путь снимка: %q", body)
	}
	data, err := c1Get("http://127.0.0.1:4000" + url)
	if err != nil {
		fail("скачать снимок: %v", err)
	}
	local := filepath.Join(out, filepath.Base(url))
	if err := os.WriteFile(local, data, 0o600); err != nil {
		fail("снимок: %v", err)
	}
	if err := os.WriteFile(filepath.Join(out, "backup.txt"), []byte(local+"\n"), 0o600); err != nil {
		fail("backup.txt: %v", err)
	}
	h := sha256.Sum256(data)
	fmt.Printf("%s H      снимок %s: %d байт, sha256 %s, копия %s\n", j.at(), url, len(data), hex.EncodeToString(h[:8]), local)
	j.write(map[string]any{"kind": "backup_file", "url": url, "bytes": len(data), "sha": hex.EncodeToString(h[:8]), "local": local})

	for _, name := range []string{"Node1", "Node2"} {
		addr := nodes["STAND_NODE_"+strings.ToUpper(name)+"_ADDR"]
		cc := dialOpts(addr, name, nodes["CONFIGURATOR_NGP_CA_FILE"])
		n := n1
		if name != "Node1" {
			n = m1Connect(j, nodes, creds, name, "CONFIGURATOR_TEST_ACTAS_USER", "CONFIGURATOR_TEST_ACTAS_PASSWORD")
			defer n.conn.Close()
		}
		c, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		probeBackup(withTok(c, n.tok()), maintpb.NewConfigurationManagerClient(cc), name, filepath.Join(out, name+".backup"))
		cancel()
		cc.Close()
	}
	j.write(map[string]any{"kind": "end"})
	fmt.Printf("== конец, журнал %s\n", path)
}

// c1Ready — NativeBL узла отвечает: вход, EnumerateNodes, ListUnitsStream своего узла.
func c1Ready(nodes, creds map[string]string, node string) (addr, out string, ok bool) {
	a, checks := o1Health(node)
	out = fmt.Sprintf("супервизор %q %v", a, checks)
	if a == "" {
		return "", out, false
	}
	conn, err := ngp.Dial(ngp.Config{Addr: a, ServerName: node, CAFile: nodes["CONFIGURATOR_NGP_CA_FILE"], CallTimeout: 10 * time.Second})
	if err != nil {
		return a, out + "; Dial " + errText(err), false
	}
	defer conn.Close()
	c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := conn.Authenticate(c, creds["CONFIGURATOR_SYSTEM_NGP_USER"], creds["CONFIGURATOR_SYSTEM_NGP_PASSWORD"])
	out += "; Authenticate " + errText(err)
	if err != nil {
		return a, out, false
	}
	cc := ngp.WithToken(c, s.Token)
	ns, err := conn.EnumerateNodes(cc)
	var names []string
	for _, x := range ns {
		names = append(names, x.Name+"="+x.State)
	}
	sort.Strings(names)
	out += fmt.Sprintf("; EnumerateNodes %v %v", errText(err), names)
	us, nf, unr, err := conn.ListUnitsStream(cc, []string{"hosts/" + node}, 0)
	kids := 0
	for _, u := range us {
		kids += len(u.Children)
	}
	out += fmt.Sprintf("; ListUnitsStream(hosts/%s) %v units=%d детей %d nf=%v unr=%v", node, errText(err), len(us), kids, nf, unr)
	return a, out, err == nil && len(us) == 1 && kids > 0
}

func probeC1Restore(nodes, creds map[string]string, out string, wait time.Duration) {
	lb, err := os.ReadFile(filepath.Join(out, "backup.txt"))
	if err != nil {
		fail("нет %s/backup.txt: сначала -c1 before", out)
	}
	local := strings.TrimSpace(string(lb))
	data, err := os.ReadFile(local)
	if err != nil {
		fail("снимок: %v", err)
	}
	var before c1State
	if b, err := os.ReadFile(filepath.Join(out, "state-до.json")); err != nil || json.Unmarshal(b, &before) != nil {
		fail("нет state-до.json: %v", err)
	}
	j, f, path := c1Open(out, "restore")
	defer f.Close()
	fmt.Printf("== С1 restore (ЗАПИСЬ): старт %s, журнал %s, снимок %s (%d байт)\n", j.start.Format(time.RFC3339), path, local, len(data))
	j.write(map[string]any{"kind": "start", "probe": "go run ./tests/stand/probe -c1 restore", "backup": local, "wait": wait.String()})
	jobs0, err := c1Jobs()
	if err != nil {
		fail("задачи: %v", err)
	}
	fmt.Printf("%s H      задачи до: %v; здоровье: %s\n", j.at(), jobs0, c1Health())

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("BackupFile", filepath.Base(local))
	fw.Write(data)
	mw.Close()
	type res struct {
		code int
		body string
		err  error
		d    time.Duration
	}
	done := make(chan res, 1)
	tR := time.Now()
	go func() {
		req, _ := http.NewRequest("POST", o1SV+"/config/restore", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := (&http.Client{Timeout: 15 * time.Minute}).Do(req)
		if err != nil {
			done <- res{err: err, d: time.Since(tR)}
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		done <- res{code: resp.StatusCode, body: strings.TrimSpace(string(b)), d: time.Since(tR)}
	}()
	fmt.Printf("%s H      POST /config/restore отправлен\n", j.at())

	lastJ, lastH, lastS := "", "", ""
	poll := func() {
		js, err := c1Jobs()
		cur := fmt.Sprintf("%v %v", js, errText(err))
		if cur != lastJ {
			fmt.Printf("%s J      задачи: %s\n", j.at(), cur)
			j.write(map[string]any{"kind": "jobs", "stream": "J", "jobs": js, "err": errText(err)})
			lastJ = cur
		}
		h := c1Health()
		if h != lastH {
			fmt.Printf("%s H      здоровье: %s\n", j.at(), h)
			j.write(map[string]any{"kind": "health", "stream": "H", "health": h})
			lastH = h
		}
		b, err := c1Get(o1SV + "/status/self")
		s := strings.Join(strings.Fields(string(b)), " ") + " " + errText(err)
		if s != lastS {
			fmt.Printf("%s A      агент: %.300s\n", j.at(), s)
			j.write(map[string]any{"kind": "agent", "stream": "A", "status": s})
			lastS = s
		}
	}
	var r res
	got := false
	for !got {
		select {
		case r = <-done:
			got = true
		case <-time.After(2 * time.Second):
		}
		poll()
	}
	fmt.Printf("%s H      POST /config/restore: %d за %v: %s %v\n", j.at(), r.code, r.d.Round(time.Millisecond), r.body, errText(r.err))
	j.write(map[string]any{"kind": "restore", "code": r.code, "body": r.body, "err": errText(r.err), "ms": r.d.Milliseconds()})

	// Запускает ли супервизор задачи сам.
	tW := time.Now()
	selfStart := false
	for time.Since(tW) < wait {
		poll()
		js, _ := c1Jobs()
		running := 0
		for n := range jobs0 {
			if strings.HasSuffix(js[n], "/running") && strings.HasPrefix(js[n], "run/") {
				running++
			}
		}
		if running == len(jobs0) {
			selfStart = true
			break
		}
		time.Sleep(2 * time.Second)
	}
	fmt.Printf("%s H      супервизор сам запустил все задачи: %v (ждали %v после ответа restore)\n", j.at(), selfStart, time.Since(tW).Round(time.Second))
	j.write(map[string]any{"kind": "self_start", "ok": selfStart, "waited_ms": time.Since(tW).Milliseconds()})
	tPut := time.Now()
	if !selfStart {
		var names []string
		for n := range jobs0 {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			t0 := time.Now()
			code, b, err := o1SVCall("PUT", "/tasks/ngp/"+n+"/jobs")
			fmt.Printf("%s H      PUT /tasks/ngp/%s/jobs: %d за %d мс: %.200s %v\n", j.at(), n, code, time.Since(t0).Milliseconds(), b, errText(err))
			j.write(map[string]any{"kind": "put", "node": n, "code": code, "body": b, "err": errText(err)})
		}
	}

	// Готовность NativeBL Node1 и Node2.
	ready := map[string]string{}
	lastR := map[string]string{}
	deadline := time.Now().Add(10 * time.Minute)
	for len(ready) < 2 && time.Now().Before(deadline) {
		poll()
		for _, n := range []string{"Node1", "Node2"} {
			if ready[n] != "" {
				continue
			}
			a, o, ok := c1Ready(nodes, creds, n)
			if o != lastR[n] {
				fmt.Printf("%s N      %s (после restore %v, после PUT %v): %s\n", j.at(), n, time.Since(tR).Round(time.Second),
					time.Since(tPut).Round(time.Second), o)
				j.write(map[string]any{"kind": "ready", "node": n, "out": o, "ok": ok})
				lastR[n] = o
			}
			if ok {
				ready[n] = a
				fmt.Printf("%s N      %s отвечает: адрес %s, через %v после ответа restore, %v после PUT\n", j.at(), n, a,
					time.Since(tR.Add(r.d)).Round(time.Second), time.Since(tPut).Round(time.Second))
				j.write(map[string]any{"kind": "ready_ok", "node": n, "addr": a, "since_put_ms": time.Since(tPut).Milliseconds()})
			}
		}
		time.Sleep(2 * time.Second)
	}
	if len(ready) < 2 {
		fmt.Printf("== Node1 и Node2 не ответили за 10 мин: %v\n", ready)
		j.write(map[string]any{"kind": "end", "ok": false})
		return
	}
	time.Sleep(20 * time.Second)
	poll()
	nodes2 := map[string]string{}
	for k, v := range nodes {
		nodes2[k] = v
	}
	nodes2["STAND_NODE_NODE1_ADDR"], nodes2["STAND_NODE_NODE2_ADDR"] = ready["Node1"], ready["Node2"]
	n1 := m1Connect(j, nodes2, creds, "Node1", "CONFIGURATOR_DEV_NGP_USER", "CONFIGURATOR_DEV_NGP_PASSWORD")
	defer n1.conn.Close()
	after := c1State0(j, n1, "после")
	c1SaveState(out, after)
	c1Diff(&before, after)
	j.write(map[string]any{"kind": "end", "ok": true})
	fmt.Printf("== конец, журнал %s\n", path)
}
