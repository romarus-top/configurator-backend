// Волна К1 плана docs/plans/С-проверки-на-стенде.md: SharedKV на стенде с хранилищем Consul.
// ЗАПИСЬ: только ключи configurator/probe/k1/… (в имени SharedKV — k.probe%2Fk1%2F…); в конце
// каждого сценария проба удаляет все свои ключи. Рядом с ответами NGP проба читает ModifyIndex
// ключа в Consul агента (http://127.0.0.1:8500), чтобы отделить отставание снимка NGP от записи.
//
//	go run ./tests/stand/probe -kv-k1 table            # П11-1, П11-7: таблица Commit и STRIPPED
//	go run ./tests/stand/probe -kv-k1 series           # Д11-2: время записи под серией
//	go run ./tests/stand/probe -kv-k1 repl             # П-С-15, П12-3: когда другой узел видит ревизию
//
// Записи с замерами пишутся в JSONL (-kv-out, по умолчанию .run/k1/<сценарий>.jsonl).
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc/metadata"

	authpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/auth"
	configpb "github.com/romarus-top/configurator-backend/gen/ngp/axxonsoft/bl/config"
	"github.com/romarus-top/configurator-backend/internal/ngp"
)

const (
	k1Prefix    = "configurator"
	k1KeyPrefix = "probe/k1/"
	consulAddr  = "http://127.0.0.1:8500"
)

type k1Node struct {
	name string
	kv   configpb.SharedKVStorageServiceClient
	ctx  context.Context
}

type k1Probe struct {
	start  time.Time
	out    *os.File
	shared string // ngp/shared/<GUID домена>/data/roles/configurator/
}

func (p *k1Probe) at() float64 { return time.Since(p.start).Seconds() }

func (p *k1Probe) log(rec map[string]any) {
	rec["t"] = p.at()
	b, _ := json.Marshal(rec)
	fmt.Fprintln(p.out, string(b))
}

func k1Enc(key string) string { return ngp.EncodeKVKey(k1KeyPrefix + key) }

func k1Dec(stored string) string {
	k, ok := ngp.DecodeKVKey(stored)
	if !ok {
		return "?" + stored
	}
	return strings.TrimPrefix(k, k1KeyPrefix)
}

// consulBase находит каталог SharedKV configurator в Consul: ngp/shared/<GUID>/data/roles/configurator/.
func consulBase() string {
	resp, err := http.Get(consulAddr + "/v1/kv/ngp/shared/?keys&separator=/")
	if err != nil {
		fail("Consul: %v", err)
	}
	defer resp.Body.Close()
	var keys []string
	if err := json.NewDecoder(resp.Body).Decode(&keys); err != nil || len(keys) != 1 {
		fail("Consul: ожидался один домен под ngp/shared/, получено %v (%v)", keys, err)
	}
	return keys[0] + "data/roles/" + k1Prefix + "/"
}

// consulKey — ModifyIndex и длина значения части main.conf ключа; 0, -1 — ключа нет.
func (p *k1Probe) consulKey(key string) (uint64, int) {
	u := consulAddr + "/v1/kv/" + p.shared + url.PathEscape(k1Enc(key)) + "/main.conf"
	resp, err := http.Get(u)
	if err != nil {
		fail("Consul: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return 0, -1
	}
	var es []struct {
		ModifyIndex uint64
		Value       []byte
	}
	if err := json.NewDecoder(resp.Body).Decode(&es); err != nil || len(es) != 1 {
		fail("Consul %s: %v", key, err)
	}
	return es[0].ModifyIndex, len(es[0].Value)
}

// consulParts — все части пакета ключа в Consul с ModifyIndex.
func (p *k1Probe) consulParts(key string) string {
	resp, err := http.Get(consulAddr + "/v1/kv/" + p.shared + url.PathEscape(k1Enc(key)) + "/?recurse")
	if err != nil {
		fail("Consul: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "нет"
	}
	var es []struct {
		Key         string
		ModifyIndex uint64
		Value       []byte
	}
	_ = json.NewDecoder(resp.Body).Decode(&es)
	var parts []string
	for _, e := range es {
		parts = append(parts, fmt.Sprintf("%s@%d(%dB)", filepath.Base(e.Key), e.ModifyIndex, len(e.Value)))
	}
	return strings.Join(parts, " ")
}

// consulCount — число ключей Consul под configurator/ и X-Consul-Index.
func (p *k1Probe) consulCount() (int, string) {
	resp, err := http.Get(consulAddr + "/v1/kv/" + p.shared + "?keys")
	if err != nil {
		fail("Consul: %v", err)
	}
	defer resp.Body.Close()
	var keys []string
	_ = json.NewDecoder(resp.Body).Decode(&keys)
	return len(keys), resp.Header.Get("X-Consul-Index")
}

func k1Connect(addr, name, ca string, creds map[string]string) (*k1Node, func()) {
	cc := dial(addr, name, ca)
	ctx := context.Background()
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tok := login(lctx, authpb.NewAuthenticationServiceClient(cc), "администратор З-1 на "+name,
		creds["CONFIGURATOR_DEV_NGP_USER"], creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
	if tok == "" {
		fail("вход на %s не удался", name)
	}
	return &k1Node{name: name, kv: configpb.NewSharedKVStorageServiceClient(cc),
		ctx: metadata.AppendToOutgoingContext(ctx, "auth_token", tok)}, func() { cc.Close() }
}

type k1Commit struct {
	code    string
	updated map[string]string
	took    time.Duration
	err     error
}

func (c k1Commit) String() string {
	if c.err != nil {
		return "ошибка gRPC " + c.err.Error()
	}
	keys := make([]string, 0, len(c.updated))
	for k := range c.updated {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var u []string
	for _, k := range keys {
		u = append(u, fmt.Sprintf("%s@%q", k, c.updated[k]))
	}
	return fmt.Sprintf("error_code=%s updated=[%s] за %v", c.code, strings.Join(u, " "), c.took.Round(time.Millisecond))
}

type kvSet struct{ key, rev, val string }

func (n *k1Node) commit(set []kvSet, removed ...string) k1Commit {
	req := &configpb.SharedKVCommitRequest{Prefix: k1Prefix}
	for _, s := range set {
		req.Set = append(req.Set, &configpb.SharedKVRecord{Key: k1Enc(s.key), Revision: s.rev, Value: []byte(s.val)})
	}
	for _, k := range removed {
		req.Removed = append(req.Removed, &configpb.SharedKVRecordInfo{Key: k1Enc(k)})
	}
	ctx, cancel := context.WithTimeout(n.ctx, time.Minute)
	defer cancel()
	t := time.Now()
	r, err := n.kv.Commit(ctx, req)
	c := k1Commit{took: time.Since(t), err: err, updated: map[string]string{}}
	if err == nil {
		c.code = r.GetErrorCode().String()
		for _, u := range r.GetUpdated() {
			c.updated[k1Dec(u.GetKey())] = u.GetRevision()
		}
	}
	return c
}

type kvRead struct {
	key, rev string
	total    uint64
	chunk    int // байт chunk_data в ответе
}

// read — GetRecordsStream под configurator; items: ключ → ревизия (пусто — все ключи префикса).
// Возвращает только ключи пробы и число чужих ключей.
func (n *k1Node) read(view configpb.ESharedKVRecordView, items map[string]string) ([]kvRead, int, time.Duration, error) {
	req := &configpb.GetRecordsStreamRequest{Prefix: k1Prefix, View: view, ChunkSizeKb: 1024}
	for k, r := range items {
		req.Items = append(req.Items, &configpb.SharedKVRecordInfo{Key: k1Enc(k), Revision: r})
	}
	ctx, cancel := context.WithTimeout(n.ctx, time.Minute)
	defer cancel()
	t := time.Now()
	st, err := n.kv.GetRecordsStream(ctx, req)
	if err != nil {
		return nil, 0, 0, err
	}
	var out []kvRead
	others := 0
	cur := -1 // индекс текущей записи пробы в out; -1 — запись чужая
	for {
		r, err := st.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, others, time.Since(t), err
		}
		if r.GetChunkIndex() == 0 && r.GetInfo() != nil {
			full, _ := ngp.DecodeKVKey(r.GetInfo().GetKey())
			if !strings.HasPrefix(full, k1KeyPrefix) {
				others++
				cur = -1
				continue
			}
			out = append(out, kvRead{key: k1Dec(r.GetInfo().GetKey()), rev: r.GetInfo().GetRevision(), total: r.GetTotalSizeBytes()})
			cur = len(out) - 1
		}
		if cur >= 0 {
			out[cur].chunk += len(r.GetChunkData())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].key < out[j].key })
	return out, others, time.Since(t), nil
}

func fmtReads(rs []kvRead) string {
	var s []string
	for _, r := range rs {
		s = append(s, fmt.Sprintf("%s@%q total=%d chunk=%d", r.key, r.rev, r.total, r.chunk))
	}
	return "[" + strings.Join(s, "; ") + "]"
}

// rev — текущая ревизия ключа в снимке узла: items=[key@sent]; пусто — ключа нет или ревизия = sent.
func (n *k1Node) rev(key, sent string) string {
	rs, _, _, err := n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, map[string]string{key: sent})
	if err != nil {
		return "ERR " + err.Error()
	}
	for _, r := range rs {
		if r.key == key {
			return r.rev
		}
	}
	return sent
}

// settle ждёт, пока снимок узла даст ревизию, отличную от sent (эхо Г-6), до limit.
func (n *k1Node) settle(key, sent string, limit time.Duration) (string, time.Duration) {
	t := time.Now()
	for time.Since(t) < limit {
		if r := n.rev(key, sent); r != sent && r != "" && !strings.HasPrefix(r, "ERR") {
			return r, time.Since(t)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return sent, time.Since(t)
}

// consulRev — ревизия, которую NGP должен отдать для ключа из одной части main.conf.
func consulRev(idx uint64) string { return strconv.FormatUint(idx, 10) + ".0.0.0.0" }

func (p *k1Probe) cleanup(n *k1Node) {
	rs, _, _, err := n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, nil)
	if err != nil {
		fmt.Printf("уборка: чтение %v\n", err)
		return
	}
	var keys []string
	for _, r := range rs {
		keys = append(keys, r.key)
	}
	if len(keys) == 0 {
		fmt.Println("уборка: пробных ключей нет")
		return
	}
	c := n.commit(nil, keys...)
	cnt, _ := p.consulCount()
	fmt.Printf("уборка: удалено %d ключей: %s; в Consul под configurator/ осталось %d\n", len(keys), c.code, cnt)
}

func probeKVK1(nodes, creds map[string]string, mode, out string, n int, valKB int) {
	addr := func(node string) string { return nodes["STAND_NODE_"+strings.ToUpper(node)+"_ADDR"] }
	ca := nodes["CONFIGURATOR_NGP_CA_FILE"]
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		fail("%v", err)
	}
	f, err := os.Create(out)
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	p := &k1Probe{start: time.Now(), out: f, shared: consulBase()}
	fmt.Printf("== К1 %s: Consul %s; журнал %s; старт %s\n", mode, p.shared, out, p.start.Format(time.RFC3339))
	n1, close1 := k1Connect(addr("Node1"), "Node1", ca, creds)
	defer close1()
	p.cleanup(n1)
	switch mode {
	case "table":
		k1Table(p, n1)
	case "series":
		k1Series(p, n1, n, valKB)
	case "repl":
		n2, close2 := k1Connect(addr("Node2"), "Node2", ca, creds)
		defer close2()
		k1Repl(p, n1, n2, n)
		p.cleanup(n2)
	default:
		fail("-kv-k1: неизвестный сценарий %q", mode)
	}
	p.cleanup(n1)
}

// k1Table — П11-1 (таблица Commit) и П11-7 (STRIPPED).
func k1Table(p *k1Probe, n *k1Node) {
	step := func(title string, c k1Commit, keys ...string) k1Commit {
		var cs []string
		for _, k := range keys {
			cs = append(cs, k+": "+p.consulParts(k))
		}
		fmt.Printf("%s\n    NGP: %s\n    Consul после: %s\n", title, c, strings.Join(cs, "; "))
		p.log(map[string]any{"step": title, "code": c.code, "updated": c.updated, "ms": c.took.Milliseconds(), "consul": cs})
		return c
	}
	// Настоящая ревизия после записи: снимок узла догоняет Consul (Г-6).
	real := func(key string, c k1Commit, sent string) string {
		u := c.updated[key]
		if u == "" {
			u = sent
		}
		r, waited := n.settle(key, u, 3*time.Second)
		idx, _ := p.consulKey(key)
		fmt.Printf("    чтение %s: %q через %v; Consul ModifyIndex=%d → %q\n", key, r, waited.Round(time.Millisecond), idx, consulRev(idx))
		return r
	}
	fmt.Println("== П11-1: исходы Commit")
	step("Т1. удаление отсутствующего ключа", n.commit(nil, "absent"), "absent")
	c := step("Т2. создание a, пустая ревизия", n.commit([]kvSet{{"a", "", `{"v":1}`}}), "a")
	revA := real("a", c, "")
	c = step("Т3. создание empty с пустым значением", n.commit([]kvSet{{"empty", "", ""}}), "empty")
	revE := real("empty", c, "")
	rs, _, _, err := n.read(configpb.ESharedKVRecordView_ESHKV_FULL, map[string]string{"empty": ""})
	fmt.Printf("    FULL empty: %s err=%v\n", fmtReads(rs), err)
	c = step("Т4. перезапись empty пустым значением с верной ревизией (no-op пустого)", n.commit([]kvSet{{"empty", revE, ""}}), "empty")
	revE = real("empty", c, revE)
	c = step("Т5. перезапись a пустым значением", n.commit([]kvSet{{"a", revA, ""}}), "a")
	revA = real("a", c, revA)
	rs, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_FULL, map[string]string{"a": ""})
	fmt.Printf("    FULL a: %s err=%v\n", fmtReads(rs), err)
	c = step("Т6. создание b", n.commit([]kvSet{{"b", "", `{"v":1}`}}), "b")
	revB := real("b", c, "")
	idxB0, _ := p.consulKey("b")
	c = step("Т7. no-op: b тем же значением с верной ревизией", n.commit([]kvSet{{"b", revB, `{"v":1}`}}), "b")
	revB2 := real("b", c, revB)
	idxB1, _ := p.consulKey("b")
	fmt.Printf("    no-op: ревизия %q → %q, ModifyIndex %d → %d\n", revB, revB2, idxB0, idxB1)
	p.log(map[string]any{"step": "noop", "rev_before": revB, "rev_after": revB2, "idx_before": idxB0, "idx_after": idxB1, "updated": c.updated})
	step("Т8. b со старой ревизией (ждём EConflict)", n.commit([]kvSet{{"b", revB, `{"v":2}`}}), "b")
	step("Т9. отсутствующий ключ с ненулевой ревизией 5.0.0.0.0", n.commit([]kvSet{{"ghost", "5.0.0.0.0", `{}`}}), "ghost")
	step("Т10. один ключ дважды в set", n.commit([]kvSet{{"dup", "", `{"v":1}`}, {"dup", "", `{"v":2}`}}), "dup")
	step("Т11. один ключ в set и в removed", n.commit([]kvSet{{"both", "", `{}`}}, "both"), "both")
	c = step("Т12. создание c и удаление отсутствующего одним коммитом", n.commit([]kvSet{{"c", "", `{}`}}, "absent2"), "c", "absent2")
	real("c", c, "")
	step("Т13. удаление a без ревизии (removed без CAS) и отсутствующего absent3", n.commit(nil, "a", "absent3"), "a", "absent3")
	step("Т14. b со старой ревизией и удаление c: атомарность при EConflict", n.commit([]kvSet{{"b", revB, `{"v":3}`}}, "c"), "b", "c")
	rs, _, _, _ = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, map[string]string{"c": ""})
	fmt.Printf("    c после Т14: %s\n", fmtReads(rs))

	fmt.Println("== П11-7: GetRecordsStream(ESHKV_STRIPPED)")
	n.commit([]kvSet{{"s1", "", `{"s":1}`}, {"s2", "", `{"s":2}`}})
	time.Sleep(300 * time.Millisecond)
	all, others, took, err := n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, nil)
	fmt.Printf("С1. items пуст: %s; чужих ключей %d; за %v err=%v\n", fmtReads(all), others, took.Round(time.Millisecond), err)
	p.log(map[string]any{"step": "С1", "reads": fmt.Sprint(all)})
	revs := map[string]string{}
	for _, k := range []string{"s1", "s2", "b", "empty"} {
		revs[k] = n.rev(k, "")
	}
	got, _, _, err := n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, revs)
	fmt.Printf("С2. items с текущими ревизиями %v: %s err=%v\n", revs, fmtReads(got), err)
	c = n.commit([]kvSet{{"s2", revs["s2"], `{"s":22}`}})
	newS2 := real("s2", c, revs["s2"])
	got, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, revs)
	fmt.Printf("С3. после правки s2 (%q → %q), те же items: %s err=%v\n", revs["s2"], newS2, fmtReads(got), err)
	n.commit([]kvSet{{"s3", "", `{"s":3}`}})
	time.Sleep(300 * time.Millisecond)
	got, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, revs)
	fmt.Printf("С4. новый s3 между опросами, прежние items (без s3): %s err=%v\n", fmtReads(got), err)
	all, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, nil)
	fmt.Printf("С5. items пуст после s3: %s err=%v\n", fmtReads(all), err)
	got, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, map[string]string{"s3": "", "nokey": "", "nokey2": "7.0.0.0.0"})
	fmt.Printf("С6. items: s3 без ревизии, nokey без ревизии, nokey2 с ревизией: %s err=%v\n", fmtReads(got), err)
	got, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_FULL, revs)
	fmt.Printf("С7. то же, что С3, в ESHKV_FULL: %s err=%v\n", fmtReads(got), err)
	n.commit(nil, "s2")
	time.Sleep(300 * time.Millisecond)
	got, _, _, err = n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, map[string]string{"s1": revs["s1"], "s2": newS2})
	fmt.Printf("С8. s2 удалён, items s1@текущая, s2@последняя: %s err=%v\n", fmtReads(got), err)
}

// k1Series — Д11-2: серия перезаписей одного ключа и создание многих ключей.
func k1Series(p *k1Probe, n *k1Node, count, valKB int) {
	val := strings.Repeat("x", valKB*1024)
	cnt0, idx0 := p.consulCount()
	fmt.Printf("== Д11-2: %d перезаписей ключа series значением %d КиБ; в Consul под configurator/ %d ключей, индекс %s\n", count, valKB, cnt0, idx0)
	rev := ""
	conflicts := 0
	for i := 0; i < count; i++ {
		v := fmt.Sprintf(`{"i":%d,"pad":"%s"}`, i, val)
		c := n.commit([]kvSet{{"series", rev, v}})
		if c.err != nil {
			fmt.Printf("%d: %v\n", i, c.err)
			break
		}
		if c.code != "EOK" {
			conflicts++
			p.log(map[string]any{"kind": "series", "i": i, "code": c.code, "commit_ms": c.took.Milliseconds()})
			time.Sleep(200 * time.Millisecond)
			rev = n.rev("series", "")
			continue
		}
		u := c.updated["series"]
		real, waited := u, time.Duration(0)
		if u == rev || u == "0.0.0.0.0" || (rev == "" && u == "") {
			real, waited = n.settle("series", u, 3*time.Second)
		}
		idx, _ := p.consulKey("series")
		p.log(map[string]any{"kind": "series", "i": i, "code": c.code, "commit_ms": float64(c.took.Microseconds()) / 1000,
			"settle_ms": float64(waited.Microseconds()) / 1000, "echo": u == rev, "rev": real, "consul": idx})
		rev = real
	}
	fmt.Printf("перезаписи: конфликтов %d\n", conflicts)
	// Рост числа ключей: время Commit и чтения списка при 0…batches×50 ключах.
	const batch = 50
	for b := 0; b < 4; b++ {
		var set []kvSet
		for j := 0; j < batch; j++ {
			set = append(set, kvSet{fmt.Sprintf("many/%03d", b*batch+j), "", `{"m":1}`})
		}
		c := n.commit(set)
		_, _, tookList, _ := n.read(configpb.ESharedKVRecordView_ESHKV_STRIPPED, nil)
		_, _, tookFull, _ := n.read(configpb.ESharedKVRecordView_ESHKV_FULL, nil)
		cnt, idx := p.consulCount()
		fmt.Printf("партия %d: Commit %d ключей — %s за %v; затем STRIPPED всех %v, FULL всех %v; в Consul %d ключей, индекс %s\n",
			b, batch, c.code, c.took.Round(time.Millisecond), tookList.Round(time.Millisecond), tookFull.Round(time.Millisecond), cnt, idx)
		p.log(map[string]any{"kind": "batch", "b": b, "keys": (b + 1) * batch, "code": c.code, "commit_ms": c.took.Milliseconds(),
			"list_ms": tookList.Milliseconds(), "full_ms": tookFull.Milliseconds(), "consul_keys": cnt})
	}
	// Перезапись одного ключа при 200 соседях.
	rev = n.rev("series", "")
	var took []float64
	for i := 0; i < 50; i++ {
		c := n.commit([]kvSet{{"series", rev, fmt.Sprintf(`{"j":%d}`, i)}})
		if c.code != "EOK" {
			time.Sleep(200 * time.Millisecond)
			rev = n.rev("series", "")
			continue
		}
		took = append(took, float64(c.took.Microseconds())/1000)
		rev, _ = n.settle("series", c.updated["series"], 3*time.Second)
	}
	p.log(map[string]any{"kind": "series_after", "commit_ms": took})
	cnt1, idx1 := p.consulCount()
	fmt.Printf("после серии: в Consul под configurator/ %d ключей, индекс %s → %s\n", cnt1, idx0, idx1)
}

// k1Repl — П-С-15 и П12-3: запись на одном узле, когда другой узел и Consul видят ревизию.
func k1Repl(p *k1Probe, n1, n2 *k1Node, count int) {
	type pair struct{ w, r *k1Node }
	for _, pr := range []pair{{n1, n2}, {n2, n1}} {
		key := "repl-" + strings.ToLower(pr.w.name)
		fmt.Printf("== %s → %s: %d записей ключа %s с паузой 1 с\n", pr.w.name, pr.r.name, count, key)
		rev := ""
		for i := 0; i < count; i++ {
			replOne(p, pr.w, pr.r, key, &rev, i, "paced")
			time.Sleep(time.Second)
		}
		fmt.Printf("== %s → %s: серия %d записей подряд\n", pr.w.name, pr.r.name, count)
		for i := 0; i < count; i++ {
			replOne(p, pr.w, pr.r, key, &rev, i, "burst")
		}
	}
}

// replOne пишет ключ на w и меряет: Consul (ModifyIndex сменился), w (своя ревизия — read-your-write),
// r (чужой узел вернул ревизию Consul). Опрос — каждые 2 мс, до 30 с.
func replOne(p *k1Probe, w, r *k1Node, key string, rev *string, i int, mode string) {
	idx0, _ := p.consulKey(key)
	c := w.commit([]kvSet{{key, *rev, fmt.Sprintf(`{"i":%d}`, i)}})
	t0 := time.Now()
	if c.err != nil || c.code != "EOK" {
		p.log(map[string]any{"kind": "repl", "mode": mode, "w": w.name, "i": i, "code": c.code, "err": fmt.Sprint(c.err)})
		fmt.Printf("%s %d: %s\n", mode, i, c)
		time.Sleep(200 * time.Millisecond)
		*rev = w.rev(key, "")
		return
	}
	var tc, tw, tr time.Duration = -1, -1, -1
	var idx uint64
	upd := c.updated[key]
	firstW := w.rev(key, "") // read-your-write: первое чтение узла записи сразу после ответа Commit
	for time.Since(t0) < 30*time.Second && (tc < 0 || tw < 0 || tr < 0) {
		if tc < 0 {
			if x, _ := p.consulKey(key); x != idx0 && x != 0 {
				idx, tc = x, time.Since(t0)
			}
		}
		if tc >= 0 {
			want := consulRev(idx)
			if tw < 0 {
				if w.rev(key, "") == want {
					tw = time.Since(t0)
				}
			}
			if tr < 0 && r.rev(key, "") == want {
				tr = time.Since(t0)
			}
		}
		time.Sleep(2 * time.Millisecond)
	}
	ms := func(d time.Duration) float64 {
		if d < 0 {
			return -1
		}
		return float64(d.Microseconds()) / 1000
	}
	p.log(map[string]any{"kind": "repl", "mode": mode, "w": w.name, "r": r.name, "i": i, "code": c.code,
		"commit_ms": ms(c.took), "consul_ms": ms(tc), "writer_ms": ms(tw), "reader_ms": ms(tr),
		"updated": upd, "sent": *rev, "consul_rev": consulRev(idx), "writer_first": firstW})
	if tr < 0 || tw < 0 {
		fmt.Printf("%s %d: за 30 с не догнал: consul=%v writer=%v reader=%v\n", mode, i, tc, tw, tr)
	}
	*rev = consulRev(idx)
}
