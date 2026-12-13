package main

// Фазы T2 пробы -p4 (план docs/plans/4-журнал.md, задача T2; С4, С6 — docs/dev-notes/ngp-ответы-4.md,
// раздел 14; П-С-157, П-С-159, П-С-161). Бакенды поднимает scripts/accept-stand.sh, проба идёт в STAND_CMD:
//
//	CONFIGURATOR_TRUSTED_PROXIES=127.0.0.1/32 \
//	STAND_CMD='go run ./tests/stand/probe -p4 -p4-phases origin,volume,gap' scripts/accept-stand.sh
//
//   origin — ЗАПИСЬ: /test/reset в начале и в конце; с адресом клиента IPv4, IPv6 (X-Forwarded-For от
//            доверенного 127.0.0.1) и с подменой от недоверенного сокета 127.0.0.2 — правка имени камеры,
//            комментария роли, выключение правила и выгрузка CSV через бакенд; вход и
//            выход — прямым gRPC с x-ngp-request-origin-address. Печатает аудит NGP и журнал бакенда.
//   volume — чтение и ЗАПИСЬ аудита выгрузок: размер сообщений ReadEvents, порядок порций одного узла,
//            ResourceExhausted, скорость listJournal, listJournalKinds и CSV, память бакенда A,
//            видимость jexport и отмена CSV после начала.
//   cancel — только последние два раздела volume: видимость jexport и отмена CSV.
//   gap    — ЗАПИСЬ: остановка и запуск задачи Node2; окно между остановкой, пропажей записей из
//            ReadEvents и сменой связи узла в индексе бакенда. После фазы — python3 scripts/stand-nodes.py.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	authpb "configurator-backend/gen/ngp/axxonsoft/bl/auth"
	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/ngp"
)

// p4Client — откуда идёт запрос к бакенду: сокет и заголовки.
type p4Client struct {
	label, local string
	header       map[string]string
	want         string // ожидаемый адрес в аудите
}

func (c p4Client) do(method, rawURL string, body any, extra map[string]string) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, rawURL, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range c.header {
		req.Header.Set(k, v)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	tr := &http.Transport{DisableKeepAlives: true}
	if c.local != "" {
		tr.DialContext = (&net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(c.local)}}).DialContext
	}
	return (&http.Client{Transport: tr, Timeout: 10 * time.Minute}).Do(req)
}

// call — запрос с чтением тела целиком.
func (p *p4Probe) call(c p4Client, method, path string, body any, extra map[string]string) (int, []byte) {
	resp, err := c.do(method, p34Backend+path, body, extra)
	if err != nil {
		p.say("%s %s: %v", method, path, err)
		return 0, nil
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		p.say("%s %s: тело: %v", method, path, err)
	}
	if resp.StatusCode >= 300 {
		p.say("%s %s: %d %.300s", method, path, resp.StatusCode, out)
	}
	return resp.StatusCode, out
}

type p4Item struct {
	ID, At, Kind, Category, Actor, Text, DeviceID string
	Fields                                        *struct{ IP string }
}

type p4Page struct {
	Items      []p4Item
	NextCursor string
	Truncated  bool
}

func (p *p4Probe) journal(query string) (p4Page, int) {
	code, raw := p.call(p4Client{}, http.MethodGet, "/journal?"+query, nil, nil)
	var page p4Page
	if code == http.StatusOK {
		if err := json.Unmarshal(raw, &page); err != nil {
			p.say("разбор /journal: %v", err)
		}
	}
	return page, code
}

func p4Q(from, to time.Time) string {
	q := url.Values{"from": {from.UTC().Format(time.RFC3339Nano)}}
	if !to.IsZero() {
		q.Set("to", to.UTC().Format(time.RFC3339Nano))
	}
	return q.Encode()
}

func (p *p4Probe) reset() {
	code, _ := p.call(p4Client{}, http.MethodPost, "/test/reset", map[string]any{"fixture": "one-domain", "freezeClock": false}, nil)
	p.say("POST /test/reset → %d", code)
}

// --- origin ---

type p4Audit struct {
	Operation string `json:"operation"`
	IP        string `json:"ip_address"`
	User      struct {
		Name string `json:"name"`
		Role string `json:"role_name"`
	} `json:"user"`
	Params []struct{ Name, Value string } `json:"params"`
	Loc    struct {
		Text string `json:"text"`
	} `json:"localization"`
}

// audit — новые записи аудита после шага; ждёт операцию want, затем ещё 2,5 с на хвост.
func (p *p4Probe) audit(step string, before map[string]p4Row, since time.Time, want ...string) []p4Audit {
	p.waitNew(before, since, 15*time.Second, func(rows []p4Row) bool {
		return slices.ContainsFunc(rows, func(r p4Row) bool {
			return r.typ == "Audit" && containsAny(r.body, want...)
		})
	})
	time.Sleep(2500 * time.Millisecond)
	var out []p4Audit
	for _, row := range p.recent(p.n1.admin, 10).rows {
		if _, old := before[row.key()]; old || row.typ != "Audit" {
			continue
		}
		var a p4Audit
		if err := json.Unmarshal([]byte(row.body), &a); err != nil {
			p.say("разбор аудита: %v", err)
			continue
		}
		out = append(out, a)
		var params []string
		for _, pr := range a.Params {
			v := []rune(pr.Value)
			if len(v) > 80 {
				v = append(v[:80], '…')
			}
			params = append(params, pr.Name+"="+string(v))
		}
		fmt.Printf("      [%s] %s ts=%s узел=%s user=%q role=%q ip=%q text=%q params=%q\n",
			step, a.Operation, row.ts, row.node, a.User.Name, a.User.Role, a.IP, a.Loc.Text, params)
	}
	return out
}

func (p *p4Probe) verdict(step string, got []p4Audit, op, wantIP string) {
	n, ok := 0, 0
	for _, a := range got {
		if !strings.HasPrefix(a.Operation, op) {
			continue
		}
		n++
		if a.IP == wantIP {
			ok++
		}
	}
	mark := "ДА"
	if n == 0 || n != ok {
		mark = "НЕТ"
	}
	p.say("ИТОГ %s: записей %s* — %d, с адресом %s — %d: %s", step, op, n, wantIP, ok, mark)
}

func (p *p4Probe) originStep(c p4Client, step, op string, act func() bool) {
	before := p4Keys(p.recent(p.n1.admin, 10))
	at := time.Now()
	if !act() {
		p.say("шаг %q (%s) не выполнен", step, c.label)
		return
	}
	p.verdict(c.label+", "+step, p.audit(step, before, at, op), op, c.want)
}

func (p *p4Probe) patchName(c p4Client, uid, name string) bool {
	_, raw := p.call(c, http.MethodGet, "/units/"+uid, nil, nil)
	var unit struct{ Version string }
	if json.Unmarshal(raw, &unit) != nil || unit.Version == "" {
		return false
	}
	code, _ := p.call(c, http.MethodPatch, "/units/"+uid, map[string]any{"name": name}, map[string]string{"If-Match": `"` + unit.Version + `"`})
	return code == http.StatusOK
}

func (p *p4Probe) roleComment(c p4Client, comment string) bool {
	_, raw := p.call(c, http.MethodGet, "/access", nil, nil)
	var view struct {
		Version string
		Roles   []map[string]any
	}
	if err := json.Unmarshal(raw, &view); err != nil {
		p.say("GET /access: %v", err)
		return false
	}
	for _, role := range view.Roles {
		if role["builtin"] == true || role["name"] == "Администратор" {
			continue
		}
		role["comment"] = comment
		code, _ := p.call(c, http.MethodPost, "/access/apply", map[string]any{"version": view.Version,
			"changes": []any{map[string]any{"kind": "role", "id": role["id"], "op": "set", "value": role}},
			"history": []any{map[string]any{"text": "проба p4 origin"}}, "cellHistory": []any{}}, nil)
		p.say("комментарий роли %v → %q: %d", role["name"], comment, code)
		return code == http.StatusOK
	}
	p.say("роли для правки нет")
	return false
}

func (p *p4Probe) ruleOff(c p4Client, tag string) bool {
	_, raw := p.call(c, http.MethodGet, "/rules", nil, nil)
	var list struct {
		Items []struct {
			ID, Version, Name string
			Enabled           bool
		}
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		p.say("GET /rules: %v", err)
		return false
	}
	for _, r := range list.Items {
		if !r.Enabled {
			continue
		}
		code, out := p.call(c, http.MethodPost, "/rules/update", map[string]any{"idempotencyKey": "probe-p4-" + tag + fmt.Sprint(time.Now().UnixNano()),
			"items": []any{map[string]any{"ruleId": r.ID, "version": r.Version, "set": map[string]any{"enabled": false}}}}, nil)
		p.say("правило %q выключено: %d %.200s", r.Name, code, out)
		return code == http.StatusOK
	}
	p.say("включённого правила нет")
	return false
}

func (p *p4Probe) phOrigin() {
	p.reset()
	defer p.reset()
	code, raw := p.call(p4Client{}, http.MethodGet, "/units?kind=camera", nil, nil)
	var units struct {
		Items []struct {
			UID, Name  string
			Properties map[string]any
		}
	}
	if code != http.StatusOK || json.Unmarshal(raw, &units) != nil {
		return
	}
	cam, name := "", ""
	for _, u := range units.Items {
		if fmt.Sprint(u.Properties["identifier"]) == "1" {
			cam, name = u.UID, u.Name
		}
	}
	if cam == "" {
		p.say("камеры 1 нет")
		return
	}
	clients := []p4Client{
		{label: "IPv4", header: map[string]string{"X-Forwarded-For": "198.51.100.7"}, want: "198.51.100.7"},
		{label: "IPv6", header: map[string]string{"X-Forwarded-For": "2001:db8::7"}, want: "2001:db8::7"},
		{label: "подмена", local: "127.0.0.2", header: map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Real-IP": "203.0.113.10"}, want: "127.0.0.2"},
	}
	start := time.Now()
	for i, c := range clients {
		fmt.Printf("\n--- клиент %s, ждём адрес %s\n", c.label, c.want)
		p.originStep(c, "правка камеры", "AE_DEVICE", func() bool { return p.patchName(c, cam, fmt.Sprintf("%s p4-%d", name, i)) })
		p.originStep(c, "изменение прав", "AE_ROLE", func() bool { return p.roleComment(c, "p4 "+c.label) })
		p.originStep(c, "изменение макроса", "AE_MACRO", func() bool { return p.ruleOff(c, c.label) })
		from := time.Now().Add(-time.Hour)
		p.originStep(c, "экспорт", "AE_JOURNAL_EXPORT", func() bool {
			code, body := p.call(c, http.MethodGet, "/journal/export?tz=Asia%2FTokyo&"+p4Q(from, time.Time{}), nil, nil)
			p.say("CSV: %d, %d байт; from=%s", code, len(body), from.UTC().Format(time.RFC3339Nano))
			return code == http.StatusOK
		})
		// Вход и выход: у бакенда вход пока разработческий (З-1), поэтому — прямой вызов с той же metadata.
		var token string
		p.originStep(c, "вход", "AE_USER_LOGIN", func() bool {
			ctx, cancel := context.WithTimeout(ngp.WithOrigin(context.Background(), c.want), 30*time.Second)
			defer cancel()
			s, err := p.n1.conn.Authenticate(ctx, p.creds["CONFIGURATOR_DEV_NGP_USER"], p.creds["CONFIGURATOR_DEV_NGP_PASSWORD"])
			if err != nil {
				p.say("вход: %v", err)
				return false
			}
			token = s.Token
			return true
		})
		if token != "" {
			p.originStep(c, "выход", "AE_USER_LOGOUT", func() bool {
				ctx, cancel := context.WithTimeout(ngp.WithToken(ngp.WithOrigin(context.Background(), c.want), token), 30*time.Second)
				defer cancel()
				r, err := p.n1.conn.Auth().CloseSession(ctx, &authpb.CloseSessionRequest{})
				p.say("CloseSession: %s %v", r1Err(err), r.GetErrorCode())
				return err == nil
			})
		}
	}
	fmt.Println("\n--- те же записи в GET /journal бакенда")
	page, _ := p.journal("category=audit&limit=200&" + p4Q(start, time.Time{}))
	for _, it := range page.Items {
		ip := ""
		if it.Fields != nil {
			ip = it.Fields.IP
		}
		fmt.Printf("      %s kind=%s actor=%q ip=%q text=%q\n", it.At, it.Kind, it.Actor, ip, it.Text)
	}
}

// --- volume ---

type p4Size struct {
	rows, pkts, max, maxRows, total int
	first, dur                      time.Duration
	mono                            bool // порции одного узла идут по убыванию без возвратов
	keys                            []string
	stamps                          []string
	err                             error
}

// sized — ReadEvents по убыванию с размером сообщений; limitMB — предел приёма клиента.
func (p *p4Probe) sized(from, to time.Time, node string, recvLimit int) p4Size {
	req := &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true}
	if node != "" {
		req.NodeDescriptions = []*eventspb.NodeDescription{{NodeName: node}}
	}
	ctx, cancel := context.WithTimeout(p.ctx(p.n1.admin), 5*time.Minute)
	defer cancel()
	start := time.Now()
	out := p4Size{mono: true}
	st, err := p.h1.ReadEvents(ctx, req, grpc.MaxCallRecvMsgSize(recvLimit))
	if err != nil {
		out.err = err
		return out
	}
	prev := ""
	for {
		resp, err := st.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			out.err = err
			break
		}
		if out.pkts == 0 {
			out.first = time.Since(start)
		}
		out.pkts++
		size := proto.Size(resp)
		out.total += size
		if size > out.max {
			out.max, out.maxRows = size, len(resp.GetItems())
		}
		for _, it := range resp.GetItems() {
			r := p4RowOf(it)
			if r.ts != "" {
				if prev != "" && r.ts > prev {
					out.mono = false
				}
				prev = r.ts
			}
			out.keys = append(out.keys, r.key())
			out.stamps = append(out.stamps, r.ts)
		}
		out.rows += len(resp.GetItems())
	}
	out.dur = time.Since(start)
	return out
}

func (p *p4Probe) saySize(label string, s p4Size) {
	avg := 0
	if s.rows > 0 {
		avg = s.total / s.rows
	}
	p.say("%s: записей %d, порций %d, первый пакет %v, весь поток %v, всего %d КиБ, наибольшее сообщение %d КиБ (%d записей), средняя запись %d байт, порядок по убыванию насквозь — %v, ошибка %s",
		label, s.rows, s.pkts, s.first.Round(time.Millisecond), s.dur.Round(time.Millisecond), s.total>>10, s.max>>10, s.maxRows, avg, s.mono, r1Err(s.err))
}

func p4Pcts(ds []time.Duration) string {
	if len(ds) == 0 {
		return "нет замеров"
	}
	ds = slices.Sorted(slices.Values(ds))
	at := func(q float64) time.Duration {
		return ds[min(len(ds)-1, int(q*float64(len(ds))))].Round(time.Millisecond)
	}
	return fmt.Sprintf("n=%d мин %v, p50 %v, p95 %v, макс %v", len(ds), ds[0].Round(time.Millisecond), at(0.5), at(0.95), ds[len(ds)-1].Round(time.Millisecond))
}

// p4BackendPID — процесс экземпляра A по командной строке.
func p4BackendPID() string {
	u, err := url.Parse(p34Backend)
	if err != nil {
		return ""
	}
	dirs, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range dirs {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		if filepath.Base(args[0]) == "configurator" && slices.Contains(args, u.Host) {
			return filepath.Base(filepath.Dir(f))
		}
	}
	return ""
}

func p4Mem(pid string) string {
	raw, err := os.ReadFile("/proc/" + pid + "/status")
	if err != nil {
		return "память неизвестна: " + err.Error()
	}
	var out []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmRSS") || strings.HasPrefix(line, "VmHWM") {
			out = append(out, strings.Join(strings.Fields(line), " "))
		}
	}
	return strings.Join(out, ", ")
}

type p4CSV struct {
	first, dur  time.Duration
	rows, bytes int
	fresh       []string // строки «Записано» не раньше начала запроса
	code        int
	err         error
}

// export — CSV потоком: первый байт, весь файл, число строк и записи не раньше момента запроса.
func (p *p4Probe) export(query string) p4CSV {
	start := time.Now()
	resp, err := (p4Client{}).do(http.MethodGet, p34Backend+"/journal/export?tz=UTC&"+query, nil, nil)
	if err != nil {
		return p4CSV{err: err}
	}
	defer resp.Body.Close()
	out := p4CSV{code: resp.StatusCode}
	br := bufio.NewReader(resp.Body)
	if _, err := br.Peek(1); err != nil {
		out.err = err
		return out
	}
	out.first = time.Since(start)
	raw, err := io.ReadAll(br)
	out.dur, out.bytes, out.err = time.Since(start), len(raw), err
	if resp.StatusCode != http.StatusOK || err != nil {
		return out
	}
	records, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\ufeff")))).ReadAll()
	if err != nil {
		out.err = err
		return out
	}
	out.rows = len(records) - 1
	for _, rec := range records[1:] {
		if at, err := time.Parse("2006-01-02T15:04:05-07:00", rec[2]); err == nil && !at.Before(start.Truncate(time.Second)) {
			out.fresh = append(out.fresh, rec[2]+" "+rec[4])
		}
	}
	return out
}

// jexportSeen — через сколько после since запись jexport появилась в GET /journal.
func (p *p4Probe) jexportSeen(since time.Time) (time.Duration, int) {
	for time.Since(since) < 20*time.Second {
		page, _ := p.journal("limit=50&" + p4Q(since, time.Time{}))
		n := 0
		for _, it := range page.Items {
			if it.Kind == "jexport" {
				n++
			}
		}
		if n > 0 {
			return time.Since(since), n
		}
		time.Sleep(200 * time.Millisecond)
	}
	return 0, 0
}

func (p *p4Probe) phVolume() {
	const big = 256 << 20
	from, to := p.window()
	pid := p4BackendPID()
	p.say("бакенд A pid %s: %s", pid, p4Mem(pid))

	fmt.Println("\n--- ReadEvents: объём 30 суток, порядок порций узла, повтор")
	all := p.sized(from, to, "", big)
	p.saySize("домен, 30 суток", all)
	nodes := map[string]p4Size{}
	for _, n := range []string{"Node1", "Node2", "Node3"} {
		for i := range 3 {
			s := p.sized(from, to, n, big)
			p.saySize(fmt.Sprintf("%s, проход %d", n, i+1), s)
			if i > 0 {
				prev := map[string]bool{}
				for _, k := range nodes[n].keys {
					prev[k] = true
				}
				now := map[string]bool{}
				for _, k := range s.keys {
					now[k] = true
					delete(prev, k)
				}
				p.say("%s: из записей прошлого прохода не пришло %d; повторов ключа в проходе %d", n, len(prev), len(s.keys)-len(now))
			}
			nodes[n] = s
		}
	}

	fmt.Println("\n--- ReadEvents: 2000 записей")
	stamps := slices.Sorted(slices.Values(all.stamps))
	from2k := from
	if len(stamps) > 2000 {
		if t, err := time.Parse("20060102T150405.999999", stamps[len(stamps)-2000]); err == nil {
			from2k = t
		}
	}
	upTo := time.Now()
	for i := range 3 {
		p.saySize(fmt.Sprintf("домен, 2000 записей с %s, проход %d", p4TS(from2k), i+1), p.sized(from2k, upTo, "", big))
	}

	fmt.Println("\n--- ResourceExhausted: предел приёма клиента меньше сообщения (у бакенда — 4 МиБ по умолчанию)")
	if all.max > 0 {
		p.saySize(fmt.Sprintf("предел %d КиБ", all.max/2>>10), p.sized(from, to, "", all.max/2))
		p.say("запас до 4 МиБ: наибольшее сообщение — %.1f %% предела", 100*float64(all.max)/(4<<20))
	}

	fmt.Println("\n--- бакенд: список и виды")
	lat := func(label, path string, n int) {
		var ds []time.Duration
		codes := map[string]int{}
		for range n {
			at := time.Now()
			code, _ := p.call(p4Client{}, http.MethodGet, path, nil, nil)
			ds = append(ds, time.Since(at))
			codes[fmt.Sprint(code)]++
		}
		p.say("%s: %s; статусы %s", label, p4Pcts(ds), p4Map(codes))
	}
	lat("listJournalKinds", "/journal/kinds", 20)
	lat("listJournal limit=200, вся история", "/journal?limit=200", 20)
	lat("listJournal limit=200, 30 суток", "/journal?limit=200&"+p4Q(from, time.Time{}), 20)
	lat("listJournal limit=200, 2000 записей", "/journal?limit=200&"+p4Q(from2k, time.Time{}), 20)
	lat("listJournal limit=200, сутки", "/journal?limit=200&"+p4Q(time.Now().Add(-24*time.Hour), time.Time{}), 20)
	page, _ := p.journal("limit=200")
	if page.NextCursor != "" {
		lat("listJournal limit=200, вторая страница всей истории", "/journal?limit=200&cursor="+url.QueryEscape(page.NextCursor), 20)
	}
	serverID := ""
	for _, kind := range []string{"camera", "server"} {
		_, raw := p.call(p4Client{}, http.MethodGet, "/units?kind="+kind, nil, nil)
		var units struct{ Items []struct{ UID, Name string } }
		if json.Unmarshal(raw, &units) == nil && len(units.Items) > 0 {
			u := units.Items[0]
			if kind == "server" {
				serverID = u.UID
			}
			lat(fmt.Sprintf("listJournal limit=200, deviceId %s «%s»", kind, u.Name), "/journal?limit=200&deviceId="+u.UID, 10)
		}
	}
	p.say("память после списков: %s", p4Mem(pid))

	fmt.Println("\n--- бакенд: CSV")
	csvRun := func(label, query string, n int) {
		var first, dur []time.Duration
		for i := range n {
			c := p.export(query)
			if c.err != nil || c.code != http.StatusOK || i == 0 {
				p.say("%s: код %d, строк %d, %d КиБ, ошибка %v, записей не раньше запроса: %v", label, c.code, c.rows, c.bytes>>10, c.err, c.fresh)
			}
			first, dur = append(first, c.first), append(dur, c.dur)
		}
		p.say("%s: первый байт %s", label, p4Pcts(first))
		p.say("%s: весь файл %s; память %s", label, p4Pcts(dur), p4Mem(pid))
	}
	csvRun("CSV 2000 записей", p4Q(from2k, upTo), 20)
	csvRun("CSV 30 суток", p4Q(from, time.Time{}), 5)
	if serverID != "" {
		csvRun("CSV 30 суток, deviceId server", p4Q(from, time.Time{})+"&deviceId="+serverID, 5)
	}

	p.cancels(from, lat)
	p.say("память в конце: %s", p4Mem(pid))
}

// cancels — видимость jexport целой и отменённой выгрузки; отдельная фаза cancel.
func (p *p4Probe) cancels(from time.Time, lat func(label, path string, n int)) {
	fmt.Println("\n--- видимость jexport")
	for i := range 3 {
		at := time.Now()
		c := p.export(p4Q(at.Add(-time.Hour), time.Time{}))
		d, n := p.jexportSeen(at)
		p.say("выгрузка %d (файл готов через %v): jexport в GET /journal через %v после запроса, записей %d", i+1, c.dur.Round(time.Millisecond), d.Round(10*time.Millisecond), n)
		time.Sleep(time.Second)
	}

	fmt.Println("\n--- отмена CSV после начала: читаем 64 байта и закрываем соединение")
	for _, tz := range []string{"tz=UTC&", ""} {
		lost := 0
		for i := range 10 {
			at := time.Now()
			resp, err := (p4Client{}).do(http.MethodGet, p34Backend+"/journal/export?"+tz+p4Q(from, time.Time{}), nil, nil)
			if err != nil {
				p.say("CSV: %v", err)
				return
			}
			headers := time.Since(at)
			_, err = io.ReadFull(resp.Body, make([]byte, 64))
			resp.Body.Close()
			closed := time.Since(at)
			d, n := p.jexportSeen(at)
			if n == 0 {
				lost++
			}
			p.say("%q отмена %d: заголовки %v, закрыто %v, код %d, чтение %v; jexport через %v, записей %d", tz, i+1,
				headers.Round(time.Millisecond), closed.Round(time.Millisecond), resp.StatusCode, err, d.Round(10*time.Millisecond), n)
			time.Sleep(time.Second)
		}
		p.say("ИТОГ %q: выгрузок без jexport за 20 с — %d из 10", tz, lost)
	}
	if lat != nil {
		lat("listJournal limit=200 после отмены, сутки", "/journal?limit=200&"+p4Q(time.Now().Add(-24*time.Hour), time.Time{}), 3)
	}
}

// --- gap ---

type p4GapHit struct {
	at, took time.Duration
	what, s  string
}

// phGap опрашивает параллельно каждые 250 мс: ReadEvents с node_descriptions Node2, связь Node2 в
// индексе бакенда и страницу журнала по интервалу, где до остановки есть записи Node2.
// Неполная страница — 200 с меньшим числом записей, чем до остановки.
func (p *p4Probe) phGap() {
	from, to := p.window()
	node2 := func() p4Read {
		return p.read(p.ctx(p.n1.admin), p.h1, &eventspb.ReadEventsRequest{Range: p4Range(from, to), Descending: true,
			NodeDescriptions: []*eventspb.NodeDescription{{NodeName: "Node2"}}}, nil)
	}
	rows := node2().rows
	if len(rows) < 100 {
		p.say("у Node2 только %d записей — фаза пропущена", len(rows))
		return
	}
	// Интервал вокруг свежих записей Node2, который целиком помещается на одну страницу: иначе
	// страницу доверху заполнит Node1 и пропажа записей Node2 не видна.
	var query string
	full, from2 := 0, 0
	for _, n := range []int{100, 50, 20, 10, 5, 2} {
		newest, err1 := time.Parse("20060102T150405.999999", rows[0].ts)
		oldest, err2 := time.Parse("20060102T150405.999999", rows[n-1].ts)
		if err1 != nil || err2 != nil {
			p.say("время записей Node2: %v %v", err1, err2)
			return
		}
		query = "limit=1000&" + p4Q(oldest, newest)
		page, code := p.journal(query)
		if code == http.StatusOK && !page.Truncated {
			full, from2 = len(page.Items), n
			p.say("интервал %s … %s: в GET /journal до остановки %d записей, из них Node2 — %d", p4TS(oldest), p4TS(newest), full, n)
			break
		}
	}
	if from2 == 0 {
		p.say("интервала с записями Node2 на одну страницу нет")
		return
	}

	start := time.Now()
	watch := func(limit time.Duration, done func(p4GapHit) bool) []p4GapHit {
		hits := make(chan p4GapHit, 4096)
		var wg sync.WaitGroup
		probes := map[string]func() string{
			"ReadEvents Node2": func() string { r := node2(); return fmt.Sprintf("%d записей, порций %d, %s", len(r.rows), len(r.pkts), r1Err(r.err)) },
			"связь Node2": func() string {
				resp, err := (p4Client{}).do(http.MethodGet, p34Backend+"/units?kind=server", nil, nil)
				if err != nil {
					return err.Error()
				}
				defer resp.Body.Close()
				var units struct {
					Items []struct {
						Name   string
						Status struct{ Link string }
					}
				}
				_ = json.NewDecoder(resp.Body).Decode(&units)
				for _, u := range units.Items {
					if strings.Contains(u.Name, "2") {
						return u.Status.Link
					}
				}
				return fmt.Sprintf("узла нет, код %d", resp.StatusCode)
			},
			"GET /journal": func() string {
				resp, err := (p4Client{}).do(http.MethodGet, p34Backend+"/journal?"+query, nil, nil)
				if err != nil {
					return err.Error()
				}
				defer resp.Body.Close()
				var page p4Page
				_ = json.NewDecoder(resp.Body).Decode(&page)
				if resp.StatusCode != http.StatusOK {
					return fmt.Sprint(resp.StatusCode)
				}
				if len(page.Items) < full {
					return fmt.Sprintf("200 НЕПОЛНАЯ, %d", len(page.Items))
				}
				return "200 полная"
			},
		}
		var all []p4GapHit
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		stop := false
		for at := time.Now(); !stop && time.Since(at) < limit; <-tick.C {
			for what, probe := range probes {
				wg.Add(1)
				go func() {
					defer wg.Done()
					t := time.Now()
					s := probe()
					hits <- p4GapHit{t.Sub(start), time.Since(t), what, s}
				}()
			}
			for len(hits) > 0 {
				h := <-hits
				all = append(all, h)
				stop = stop || done(h)
			}
		}
		wg.Wait()
		close(hits)
		for h := range hits {
			all = append(all, h)
		}
		slices.SortFunc(all, func(a, b p4GapHit) int { return int(a.at - b.at) })
		return all
	}
	// print сжимает подряд идущие одинаковые ответы каждого опроса в одну строку.
	print := func(all []p4GapHit) {
		for _, what := range []string{"ReadEvents Node2", "связь Node2", "GET /journal"} {
			var run []p4GapHit
			flush := func() {
				if len(run) == 0 {
					return
				}
				slow := time.Duration(0)
				for _, h := range run {
					slow = max(slow, h.took)
				}
				fmt.Printf("      %-17s начаты %6.2f…%6.2f с: %-34s ×%d, самый долгий %v\n", what, run[0].at.Seconds(),
					run[len(run)-1].at.Seconds(), run[0].s, len(run), slow.Round(time.Millisecond))
				run = nil
			}
			for _, h := range all {
				if h.what != what {
					continue
				}
				if len(run) > 0 && run[0].s != h.s {
					flush()
				}
				run = append(run, h)
			}
			flush()
		}
	}

	code, body, err := o1SVCall("DELETE", "/tasks/ngp/Node2/jobs")
	p.say("DELETE задачи Node2 → %d %q %v за %v; время ниже — от отправки DELETE", code, body, err, time.Since(start).Round(time.Millisecond))
	print(watch(40*time.Second, func(p4GapHit) bool { return false }))

	start = time.Now()
	code, body, err = o1SVCall("PUT", "/tasks/ngp/Node2/jobs")
	p.say("PUT задачи Node2 → %d %q %v; время ниже — от отправки PUT", code, body, err)
	streak := 0
	print(watch(8*time.Minute, func(h p4GapHit) bool {
		if h.what == "GET /journal" {
			if h.s == "200 полная" {
				streak++
			} else {
				streak = 0
			}
		}
		return streak >= 20
	}))
}
