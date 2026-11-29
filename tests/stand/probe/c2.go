package main

// Волна С2 плана docs/plans/С-пробы-П-С-29-36.md, раздел 2.4: метаданные записи SharedKV после
// перезапуска узла (П-С-33, Н-Р5). ЗАПИСЬ: ключи configurator/probe/c2/… и перезапуск задачи
// Node1, затем Node2 через супервизор; второй узел всё время остаётся в домене. Для каждого узла-
// писателя: Commit нового ключа через него, снимки «сразу» и «через 5 с», перезапуск задачи
// писателя (DELETE и PUT /v1/tasks/ngp/<узел>/jobs), ожидание проверок passing, входа и чтения
// ключа, снимки «после перезапуска» и «через 30 с». Снимок по каждому пробному ключу: части ключа
// в Consul с ModifyIndex и длиной (без значения), ревизия и размер из GetRecordsStream на Node1 и
// Node2, запись ключа в CollectBackup (SHARED) каждого узла — есть ли Meta, StartupType, Charset,
// ContentType, длина и хеш Data. Остальные записи копии не печатаются: в ней есть секреты.
// В конце проба удаляет свои ключи.
//
//	go run ./tests/stand/probe -c2
//
// После пробы порт NativeBL перезапущенных узлов новый: python3 scripts/stand-nodes.py.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	domainpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/domain"
	maintpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/maintenance"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const c2KeyPrefix = "probe/c2/"

type c2Node struct {
	name, addr, ca string
	user, pass     string
	cc             *grpc.ClientConn
	tok            string
	tokAt          time.Time
}

type c2Probe struct {
	start  time.Time
	shared string
	nodes  map[string]*c2Node
	order  []string
}

func (p *c2Probe) at() string { return fmt.Sprintf("%7.1f", time.Since(p.start).Seconds()) }

func (p *c2Probe) log(format string, a ...any) {
	fmt.Printf("%s  %s\n", p.at(), fmt.Sprintf(format, a...))
}

// loginQuiet — вход без печати claims; пусто — вход не удался.
func (n *c2Node) loginQuiet() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	r, err := authpb.NewAuthenticationServiceClient(n.cc).AuthenticateEx2(ctx,
		&authpb.AuthenticateRequest{UserName: n.user, Password: n.pass})
	if err != nil {
		return "", err
	}
	if r.GetTokenValue() == "" {
		return "", fmt.Errorf("error_code=%v", r.GetErrorCode())
	}
	return r.GetTokenValue(), nil
}

// ctx — контекст с токеном; токен NGP живёт 300 с, поэтому старше 200 с — новый вход.
func (n *c2Node) ctx(d time.Duration) (context.Context, context.CancelFunc) {
	if n.tok == "" || time.Since(n.tokAt) > 200*time.Second {
		tok, err := n.loginQuiet()
		if err != nil {
			fmt.Printf("         вход на %s: %v\n", n.name, errText(err))
		} else {
			n.tok, n.tokAt = tok, time.Now()
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), d)
	return metadata.AppendToOutgoingContext(ctx, "auth_token", n.tok), cancel
}

func (n *c2Node) dial() {
	if n.cc != nil {
		n.cc.Close()
	}
	n.cc = dialOpts(n.addr, n.name, n.ca)
	n.tok = ""
}

func c2Enc(key string) string { return ngp.EncodeKVKey(c2KeyPrefix + key) }

// commit — Set ключей (ревизия пустая — новый ключ) или Removed.
func (n *c2Node) commit(set map[string]string, removed ...string) string {
	req := &configpb.SharedKVCommitRequest{Prefix: k1Prefix}
	for k, v := range set {
		req.Set = append(req.Set, &configpb.SharedKVRecord{Key: c2Enc(k), Value: []byte(v)})
	}
	for _, k := range removed {
		req.Removed = append(req.Removed, &configpb.SharedKVRecordInfo{Key: c2Enc(k)})
	}
	ctx, cancel := n.ctx(time.Minute)
	defer cancel()
	t := time.Now()
	r, err := configpb.NewSharedKVStorageServiceClient(n.cc).Commit(ctx, req)
	if err != nil {
		return "ошибка " + errText(err)
	}
	var u []string
	for _, x := range r.GetUpdated() {
		k, _ := ngp.DecodeKVKey(x.GetKey())
		u = append(u, fmt.Sprintf("%s@%s", strings.TrimPrefix(k, c2KeyPrefix), x.GetRevision()))
	}
	sort.Strings(u)
	return fmt.Sprintf("%s updated=%v за %v", r.GetErrorCode(), u, time.Since(t).Round(time.Millisecond))
}

type c2Rec struct {
	rev   string
	total uint64
	data  int
}

// read — ключи пробы из GetRecordsStream FULL под configurator/.
func (n *c2Node) read() (map[string]c2Rec, error) {
	ctx, cancel := n.ctx(time.Minute)
	defer cancel()
	st, err := configpb.NewSharedKVStorageServiceClient(n.cc).GetRecordsStream(ctx,
		&configpb.GetRecordsStreamRequest{Prefix: k1Prefix, View: configpb.ESharedKVRecordView_ESHKV_FULL, ChunkSizeKb: 1024})
	if err != nil {
		return nil, err
	}
	out := map[string]c2Rec{}
	cur := ""
	for {
		r, err := st.Recv()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, err
		}
		if r.GetChunkIndex() == 0 && r.GetInfo() != nil {
			full, _ := ngp.DecodeKVKey(r.GetInfo().GetKey())
			cur = ""
			if k, ok := strings.CutPrefix(full, c2KeyPrefix); ok {
				cur = k
				out[k] = c2Rec{rev: r.GetInfo().GetRevision(), total: r.GetTotalSizeBytes()}
			}
		}
		if cur != "" {
			x := out[cur]
			x.data += len(r.GetChunkData())
			out[cur] = x
		}
	}
}

type c2BackupRec struct {
	ServiceName string
	Meta        *struct {
		StartupType string
		LauncherId  string
	}
	Main struct {
		Value struct{ Charset, ContentType, Data string }
	}
}

// backup — записи пробных ключей из CollectBackup SHARED узла (по ServiceName roles/configurator/k.…).
func (n *c2Node) backup() (map[string]c2BackupRec, int, error) {
	ctx, cancel := n.ctx(5 * time.Minute)
	defer cancel()
	st, err := maintpb.NewConfigurationManagerClient(n.cc).CollectBackup(ctx, &maintpb.CollectBackupRequest{
		Type: []maintpb.CollectBackupRequest_EBackupType{maintpb.CollectBackupRequest_SHARED}, Node: n.name})
	if err != nil {
		return nil, 0, err
	}
	var buf []byte
	for {
		r, err := st.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		buf = append(buf, r.GetChunkData()...)
	}
	var doc struct{ SharedConfig []c2BackupRec }
	if err := json.Unmarshal(buf, &doc); err != nil {
		return nil, 0, fmt.Errorf("разбор копии (%d байт): %v", len(buf), err)
	}
	out := map[string]c2BackupRec{}
	for _, r := range doc.SharedConfig {
		enc, ok := strings.CutPrefix(r.ServiceName, "roles/"+k1Prefix+"/")
		if !ok {
			continue
		}
		if full, ok := ngp.DecodeKVKey(enc); ok {
			if k, ok := strings.CutPrefix(full, c2KeyPrefix); ok {
				out[k] = r
			}
		}
	}
	return out, len(doc.SharedConfig), nil
}

func (r c2BackupRec) String() string {
	data, _ := base64.StdEncoding.DecodeString(r.Main.Value.Data)
	h := sha256.Sum256(data)
	meta := "Meta нет"
	if r.Meta != nil {
		meta = fmt.Sprintf("Meta{StartupType=%q LauncherId=%q}", r.Meta.StartupType, r.Meta.LauncherId)
	}
	return fmt.Sprintf("%s Charset=%q ContentType=%q Data=%dB sha=%s", meta, r.Main.Value.Charset,
		r.Main.Value.ContentType, len(data), hex.EncodeToString(h[:6]))
}

// consul — части ключа в Consul с ModifyIndex и длиной, без значений.
func (p *c2Probe) consul(key string) string {
	resp, err := http.Get(consulAddr + "/v1/kv/" + p.shared + url.PathEscape(c2Enc(key)) + "/?recurse")
	if err != nil {
		return "ошибка " + err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "нет"
	}
	var es []struct {
		Key                      string
		CreateIndex, ModifyIndex uint64
		Value                    []byte
	}
	_ = json.NewDecoder(resp.Body).Decode(&es)
	var parts []string
	for _, e := range es {
		parts = append(parts, fmt.Sprintf("%s create@%d modify@%d %dB", path.Base(e.Key), e.CreateIndex, e.ModifyIndex, len(e.Value)))
	}
	return strings.Join(parts, "; ")
}

// snap печатает по каждому ключу Consul, GetRecordsStream и CollectBackup обоих узлов.
func (p *c2Probe) snap(label string, keys []string) {
	p.log("=== снимок «%s»", label)
	reads, backs := map[string]map[string]c2Rec{}, map[string]map[string]c2BackupRec{}
	for _, name := range p.order {
		n := p.nodes[name]
		rs, err := n.read()
		if err != nil {
			p.log("%s GetRecordsStream: %s", name, errText(err))
		}
		reads[name] = rs
		bs, total, err := n.backup()
		if err != nil {
			p.log("%s CollectBackup: %s", name, errText(err))
		} else {
			p.log("%s CollectBackup: записей SharedConfig %d", name, total)
		}
		backs[name] = bs
	}
	for _, k := range keys {
		p.log("ключ %s", k)
		p.log("    Consul: %s", p.consul(k))
		for _, name := range p.order {
			if r, ok := reads[name][k]; ok {
				p.log("    %s GetRecordsStream: rev=%s total=%d data=%dB", name, r.rev, r.total, r.data)
			} else {
				p.log("    %s GetRecordsStream: ключа нет", name)
			}
			if b, ok := backs[name][k]; ok {
				p.log("    %s CollectBackup: %s", name, b)
			} else {
				p.log("    %s CollectBackup: записи нет", name)
			}
		}
	}
}

// restart — DELETE и PUT задачи узла, ожидание проверок passing, входа и чтения ключа.
func (p *c2Probe) restart(name, key string) bool {
	n := p.nodes[name]
	oldAddr, checks := o1Health(name)
	p.log("=== перезапуск задачи %s (адрес %s %v)", name, oldAddr, checks)
	tStop := time.Now()
	code, body, err := o1SVCall("DELETE", "/tasks/ngp/"+name+"/jobs")
	p.log("DELETE /tasks/ngp/%s/jobs: %d %.200s %s", name, code, body, errText(err))
	for time.Since(tStop) < 90*time.Second {
		_, body, _ := o1SVCall("GET", "/tasks/ngp/"+name+"/jobs")
		var js map[string]struct{ Desired, Status string }
		_ = json.Unmarshal([]byte(body), &js)
		if js[name].Status != "running" {
			p.log("+%v задача %s: %+v", time.Since(tStop).Round(time.Millisecond), name, js[name])
			break
		}
		time.Sleep(2 * time.Second)
	}
	tStart := time.Now()
	code, body, err = o1SVCall("PUT", "/tasks/ngp/"+name+"/jobs")
	p.log("PUT /tasks/ngp/%s/jobs: %d %.200s %s", name, code, body, errText(err))
	addr := ""
	for time.Since(tStart) < 6*time.Minute {
		a, checks := o1Health(name)
		ok := a != "" && len(checks) > 0
		for _, ch := range checks {
			ok = ok && ch == "passing"
		}
		if ok {
			addr = a
			p.log("+%v %s по супервизору %s %v (был %s)", time.Since(tStart).Round(time.Millisecond), name, a, checks, oldAddr)
			break
		}
		time.Sleep(2 * time.Second)
	}
	if addr == "" {
		p.log("[ОШИБКА] %s не поднялся за 6 мин", name)
		return false
	}
	n.addr = addr
	n.dial()
	for time.Since(tStart) < 9*time.Minute {
		rs, err := n.read()
		if err == nil {
			if _, ok := rs[key]; ok {
				p.log("+%v %s: вход и GetRecordsStream с ключом %s", time.Since(tStart).Round(time.Millisecond), name, key)
				return true
			}
			err = fmt.Errorf("ключа %s нет среди %d ключей пробы", key, len(rs))
		}
		p.log("+%v %s: %s", time.Since(tStart).Round(time.Millisecond), name, errText(err))
		n.tok = ""
		time.Sleep(5 * time.Second)
	}
	p.log("[ОШИБКА] %s не отдал ключ за 9 мин после запуска", name)
	return false
}

// domain — узлы домена и свободные узлы по каждому узлу пробы (EnumerateNodes).
func (p *c2Probe) domain(label string) {
	for _, name := range p.order {
		n := p.nodes[name]
		ctx, cancel := n.ctx(30 * time.Second)
		r, err := domainpb.NewDomainManagerClient(n.cc).EnumerateNodes(ctx, &domainpb.EnumerateNodesRequest{})
		cancel()
		if err != nil {
			p.log("[%s] %s EnumerateNodes: %s", label, name, errText(err))
			continue
		}
		var in, free []string
		for _, x := range r.GetNodes() {
			in = append(in, x.GetName()+":"+x.GetState().String())
		}
		for _, x := range r.GetFreeNodes() {
			free = append(free, x.GetName())
		}
		p.log("[%s] %s: nodes %v free_nodes %v", label, name, in, free)
	}
}

func (p *c2Probe) cleanup() {
	n := p.nodes[p.order[0]]
	rs, err := n.read()
	if err != nil {
		p.log("уборка: %s", errText(err))
		return
	}
	var keys []string
	for k := range rs {
		keys = append(keys, k)
	}
	if len(keys) == 0 {
		p.log("уборка: пробных ключей нет")
		return
	}
	sort.Strings(keys)
	p.log("уборка %v: %s", keys, n.commit(nil, keys...))
	for _, k := range keys {
		p.log("    Consul %s: %s", k, p.consul(k))
	}
}

func probeC2(nodes, creds map[string]string) {
	p := &c2Probe{start: time.Now(), shared: consulBase(), nodes: map[string]*c2Node{}, order: []string{"Node1", "Node2"}}
	fmt.Printf("== С2 (П-С-33): старт %s, Consul %s\n", p.start.Format(time.RFC3339), p.shared)
	for _, name := range p.order {
		n := &c2Node{name: name, addr: nodes["STAND_NODE_"+strings.ToUpper(name)+"_ADDR"], ca: nodes["CONFIGURATOR_NGP_CA_FILE"],
			user: creds["CONFIGURATOR_DEV_NGP_USER"], pass: creds["CONFIGURATOR_DEV_NGP_PASSWORD"]}
		n.dial()
		if _, err := n.loginQuiet(); err != nil {
			fail("вход на %s: %s", name, errText(err))
		}
		p.nodes[name] = n
	}
	defer func() {
		for _, n := range p.nodes {
			n.cc.Close()
		}
	}()
	p.domain("до")
	p.cleanup()
	var keys []string
	for _, w := range p.order {
		key := fmt.Sprintf("%s-%s", strings.ToLower(w), time.Now().Format("20060102T150405"))
		keys = append(keys, key)
		p.log("=== писатель %s: Commit %s: %s", w, key, p.nodes[w].commit(map[string]string{key: "c2 probe value via " + w}))
		p.snap("сразу после Commit через "+w, keys)
		time.Sleep(5 * time.Second)
		p.snap("через 5 с после Commit через "+w, keys)
		if !p.restart(w, key) {
			p.log("[ОШИБКА] волна прервана; восстановление узла — docs/plans/передача.md, «Восстановление узла»")
			return
		}
		p.domain("после перезапуска " + w)
		p.snap("после перезапуска "+w, keys)
		time.Sleep(30 * time.Second)
		p.snap("через 30 с после перезапуска "+w, keys)
	}
	p.cleanup()
	p.domain("после")
	fmt.Println("== конец; адреса узлов: python3 scripts/stand-nodes.py")
}
