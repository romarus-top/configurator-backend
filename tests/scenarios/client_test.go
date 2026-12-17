package scenarios

import (
	"bufio"
	"bytes"
	"configurator-backend/internal/ngp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// stand — адреса двух экземпляров и управления поддельного NGP из make run2.
type stand struct {
	a, b, control, alternator string
	replicaControl            string
}

// standFromEnv читает адреса стенда; без них сценарии пропускаются: им нужен make run2.
func standFromEnv(t *testing.T) stand {
	t.Helper()
	s := stand{
		a:              os.Getenv("SCENARIO_A"),
		b:              os.Getenv("SCENARIO_B"),
		control:        os.Getenv("SCENARIO_NGP_CONTROL"),
		alternator:     os.Getenv("SCENARIO_ALTERNATOR"),
		replicaControl: os.Getenv("SCENARIO_REPLICA_CONTROL"),
	}
	if s.a == "" || s.b == "" || s.control == "" {
		t.Skip("нужен стенд make run2: задайте SCENARIO_A, SCENARIO_B, SCENARIO_NGP_CONTROL (make scenarios)")
	}
	return s
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

func do(t *testing.T, method, url string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("%s %s: тело: %v", method, url, err)
	}
	return resp.StatusCode, out
}

func mustDo(t *testing.T, method, url string, body any, want int) []byte {
	t.Helper()
	code, out := do(t, method, url, body)
	if code != want {
		t.Fatalf("%s %s: %d, want %d: %s", method, url, code, want, out)
	}
	return out
}

// reset сбрасывает стенд через экземпляр A и ждёт, пока оба экземпляра подпишутся на события
// нового поколения. B узнаёт поколение опросом раз в 500 мс (StandWatch) и гасит старые подписки,
// поэтому до прогрева выжидаем три опроса.
func (s stand) reset(t *testing.T) {
	t.Helper()
	s.resetFixture(t, nil)
}

func (s stand) resetFixture(t *testing.T, patch any) {
	t.Helper()
	body := map[string]any{"fixture": "one-domain", "freezeClock": false}
	if patch != nil {
		body["fixturePatch"] = patch
	}
	mustDo(t, http.MethodPost, s.a+"/test/reset", body, http.StatusOK)
	if s.replicaControl != "" {
		mustDo(t, http.MethodPost, s.replicaControl+"/control/reset", body, http.StatusOK)
		quietUntil := time.Now().Add(6500 * time.Millisecond)
		eventually(t, 8*time.Second, "не закончились отложенные снимки реплики", func() bool {
			return time.Now().After(quietUntil)
		})
		mustDo(t, http.MethodPost, s.a+"/test/reset", body, http.StatusOK)
		mustDo(t, http.MethodPost, s.replicaControl+"/control/reset", body, http.StatusOK)
	}
	time.Sleep(1500 * time.Millisecond)
	s.warm(t)
}

// warm читает объект на обоих экземплярах: чтение индекса открывает подписку (live.Ensure).
// Затем ждёт две подписки в поддельном NGP, без перемен 300 мс.
func (s stand) warm(t *testing.T) {
	t.Helper()
	for _, base := range []string{s.a, s.b} {
		mustDo(t, http.MethodGet, base+"/units/"+cameraUID, nil, http.StatusOK)
	}
	deadline := time.Now().Add(10 * time.Second)
	var last []string
	stableSince := time.Now()
	for time.Now().Before(deadline) {
		subs := s.allSubscriptions(t)
		if strings.Join(subs, ",") != strings.Join(last, ",") {
			last, stableSince = subs, time.Now()
		}
		if len(subs) >= 2 && time.Since(stableSince) >= 300*time.Millisecond {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("за 10 с в поддельном NGP не появились подписки обоих экземпляров: %v", last)
}

func (s stand) subscriptions(t *testing.T) []string {
	t.Helper()
	var state struct {
		Subscriptions []string `json:"subscriptions"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/state", nil, http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	return state.Subscriptions
}

func (s stand) allSubscriptions(t *testing.T) []string {
	t.Helper()
	result := s.subscriptions(t)
	if s.replicaControl == "" {
		return result
	}
	var state struct {
		Subscriptions []string `json:"subscriptions"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.replicaControl+"/control/state", nil, http.StatusOK), &state); err != nil {
		t.Fatal(err)
	}
	return append(result, state.Subscriptions...)
}

func (s stand) edit(t *testing.T, body map[string]any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/edit", body, http.StatusOK)
}

func (s stand) unitName(t *testing.T, base, uid string) string {
	t.Helper()
	var unit struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, base+"/units/"+uid, nil, http.StatusOK), &unit); err != nil {
		t.Fatal(err)
	}
	return unit.Name
}

// message — сообщение потока SSE: поле id строки «id:» и JSON строки «data:».
type message struct {
	ID   string
	Data map[string]any
}

func (m message) Type() string { s, _ := m.Data["type"].(string); return s }

func (m message) String() string { return fmt.Sprintf("%s %v", m.ID, m.Data) }

// stream — открытый поток GET /stream.
type stream struct {
	name     string
	messages chan message
	cancel   context.CancelFunc
}

// openStream открывает поток и ждёт первое сообщение — stream.hello.
func openStream(t *testing.T, name, base, query, lastEventID string) (*stream, message) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	url := base + "/stream"
	if query != "" {
		url += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("поток %s: %v", name, err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		t.Fatalf("поток %s: %d %s", name, resp.StatusCode, body)
	}
	s := &stream{name: name, messages: make(chan message, 256), cancel: cancel}
	t.Cleanup(cancel)
	go s.read(resp.Body)
	hello := s.next(t, 3*time.Second)
	if hello.Type() != "stream.hello" {
		t.Fatalf("поток %s: первое сообщение %s, want stream.hello", name, hello)
	}
	return s, hello
}

func (s *stream) read(body io.ReadCloser) {
	defer close(s.messages)
	defer body.Close()
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), 1<<20)
	var current message
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if current.Data != nil {
				s.messages <- current
			}
			current = message{}
		case strings.HasPrefix(line, "id:"):
			current.ID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		case strings.HasPrefix(line, "data:"):
			_ = json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &current.Data)
		}
	}
}

func (s *stream) next(t *testing.T, timeout time.Duration) message {
	t.Helper()
	select {
	case msg, ok := <-s.messages:
		if !ok {
			t.Fatalf("поток %s закрылся", s.name)
		}
		return msg
	case <-time.After(timeout):
		t.Fatalf("поток %s: нет сообщения за %s", s.name, timeout)
		return message{}
	}
}

// waitFor ждёт сообщение, подходящее под match, до deadline; прочие сообщения пропускает.
func (s *stream) waitFor(t *testing.T, deadline time.Time, what string, match func(message) bool) message {
	t.Helper()
	var seen []string
	for {
		select {
		case msg, ok := <-s.messages:
			if !ok {
				t.Fatalf("поток %s закрылся до %s; видели %v", s.name, what, seen)
			}
			if match(msg) {
				return msg
			}
			seen = append(seen, msg.Type())
		case <-time.After(time.Until(deadline)):
			t.Fatalf("поток %s: нет %s в срок; видели %v", s.name, what, seen)
			return message{}
		}
	}
}

// quiet проверяет, что за d в поток не пришло ничего, кроме keepalive.
func (s *stream) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case msg, ok := <-s.messages:
		if ok {
			t.Fatalf("поток %s: лишнее сообщение %s", s.name, msg)
		}
	case <-time.After(d):
	}
}

func entityChanged(uid string) func(message) bool {
	return func(m message) bool {
		return m.Type() == "entity.changed" && m.Data["entityId"] == uid
	}
}

const changeConfigMethod = "/axxonsoft.bl.config.ConfigurationService/ChangeConfig"

type unitView struct {
	UID        string         `json:"uid"`
	Name       string         `json:"name"`
	Version    string         `json:"version"`
	Properties map[string]any `json:"properties"`
	Writable   []string       `json:"writable"`
}

func (s stand) unit(t *testing.T, base, uid string) unitView {
	t.Helper()
	raw := mustDo(t, http.MethodGet, base+"/units/"+uid, nil, http.StatusOK)
	var unit unitView
	if err := json.Unmarshal(raw, &unit); err != nil {
		t.Fatalf("GET %s/units/%s: %v", base, uid, err)
	}
	if unit.Version == "" {
		t.Fatalf("GET %s/units/%s: пустая версия: %s", base, uid, raw)
	}
	return unit
}

type patchResult struct {
	code     int
	body     []byte
	err      error
	duration time.Duration
}

func startPatch(t *testing.T, base, uid, version string, body any) <-chan patchResult {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPatch, base+"/units/"+uid, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"`+version+`"`)
	result := make(chan patchResult, 1)
	go func() {
		started := time.Now()
		resp, err := httpClient.Do(req)
		if err != nil {
			result <- patchResult{err: err, duration: time.Since(started)}
			return
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		result <- patchResult{code: resp.StatusCode, body: out, err: err, duration: time.Since(started)}
	}()
	return result
}

func awaitPatch(t *testing.T, result <-chan patchResult, want ...int) patchResult {
	t.Helper()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatalf("PATCH: %v", got.err)
		}
		for _, code := range want {
			if got.code == code {
				return got
			}
		}
		t.Fatalf("PATCH: %d, want %v: %s", got.code, want, got.body)
	case <-time.After(12 * time.Second):
		t.Fatal("PATCH не завершился за 12 с")
	}
	return patchResult{}
}

func patchUnit(t *testing.T, base, uid, version string, body any, want ...int) patchResult {
	t.Helper()
	return awaitPatch(t, startPatch(t, base, uid, version, body), want...)
}

func (r patchResult) unit(t *testing.T) unitView {
	t.Helper()
	var unit unitView
	if err := json.Unmarshal(r.body, &unit); err != nil {
		t.Fatalf("ответ PATCH: %v; %s", err, r.body)
	}
	return unit
}

func problemCurrent(t *testing.T, raw []byte) unitView {
	t.Helper()
	var body struct {
		Current unitView `json:"current"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("Problem: %v; %s", err, raw)
	}
	if body.Current.Version == "" {
		t.Fatalf("Problem без current.version: %s", raw)
	}
	return body.Current
}

func (s stand) resetCalls(t *testing.T) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/calls/reset", nil, http.StatusNoContent)
}

func (s stand) changeCalls(t *testing.T) int {
	t.Helper()
	var calls map[string]int
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/calls", nil, http.StatusOK), &calls); err != nil {
		t.Fatal(err)
	}
	return calls[changeConfigMethod]
}

func (s stand) holdChange(t *testing.T, on, after bool) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/hold-change", map[string]any{"on": on, "after": after}, http.StatusNoContent)
}

func (s stand) waitHold(t *testing.T) {
	t.Helper()
	eventually(t, 5*time.Second, "ChangeConfig не дошёл до удержания", func() bool {
		var state struct {
			Waiting bool `json:"waiting"`
		}
		raw := mustDo(t, http.MethodGet, s.control+"/control/hold-change", nil, http.StatusOK)
		if err := json.Unmarshal(raw, &state); err != nil {
			t.Fatal(err)
		}
		return state.Waiting
	})
}

type kvItem struct {
	Key      string `json:"key"`
	Revision string `json:"revision"`
	Value    []byte `json:"value"`
}

type versionRecord struct {
	Epoch   string `json:"epoch"`
	N       int    `json:"n"`
	Pending *struct {
		Owner    string    `json:"owner"`
		Deadline time.Time `json:"deadline"`
	} `json:"pending"`
}

// scenarioKVKey — ключ бакенда по сырому ключу SharedKV поддельного NGP (internal/ngp.EncodeKVKey).
func scenarioKVKey(stored string) string {
	key, _ := ngp.DecodeKVKey(stored)
	return key
}

func (s stand) versionRecord(t *testing.T, uid string) (kvItem, versionRecord, bool) {
	t.Helper()
	var listing struct {
		Items []kvItem `json:"items"`
	}
	raw := mustDo(t, http.MethodGet, s.control+"/control/kv?prefix=configurator", nil, http.StatusOK)
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatal(err)
	}
	for _, item := range listing.Items {
		if scenarioKVKey(item.Key) != "units/"+uid {
			continue
		}
		var record versionRecord
		if err := json.Unmarshal(item.Value, &record); err != nil {
			t.Fatalf("запись версии %s: %v", uid, err)
		}
		return item, record, true
	}
	return kvItem{}, versionRecord{}, false
}

func (s stand) deleteVersionRecord(t *testing.T, uid string) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/kv/delete", map[string]any{"key": ngp.EncodeKVKey("units/" + uid)}, http.StatusNoContent)
}

func (s stand) cameraConfigETag(t *testing.T, uid string) string {
	t.Helper()
	var body struct {
		ConfigETag string `json:"configEtag"`
	}
	raw := mustDo(t, http.MethodGet, s.control+"/control/camera?uid="+uid, nil, http.StatusOK)
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	return body.ConfigETag
}

func eventually(t *testing.T, timeout time.Duration, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if condition() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type operationItem struct {
	Index     int            `json:"index"`
	TargetID  string         `json:"targetId"`
	State     string         `json:"state"`
	Code      *string        `json:"code"`
	Version   string         `json:"version"`
	CreatedID string         `json:"createdId"`
	Params    map[string]any `json:"params"`
}

type operationView struct {
	ID         string          `json:"id"`
	State      string          `json:"state"`
	CreatedAt  time.Time       `json:"createdAt"`
	FinishedAt *time.Time      `json:"finishedAt"`
	Total      int             `json:"total"`
	Done       int             `json:"done"`
	OK         int             `json:"ok"`
	Failed     int             `json:"failed"`
	Cancelled  int             `json:"cancelled"`
	Items      []operationItem `json:"items"`
	RevertOf   *string         `json:"revertOf"`
}

type operationResult struct {
	code     int
	body     []byte
	err      error
	duration time.Duration
}

func startOperation(t *testing.T, base string, body any) <-chan operationResult {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, base+"/operations", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	result := make(chan operationResult, 1)
	go func() {
		started := time.Now()
		resp, err := httpClient.Do(req)
		if err != nil {
			result <- operationResult{err: err, duration: time.Since(started)}
			return
		}
		defer resp.Body.Close()
		out, err := io.ReadAll(resp.Body)
		result <- operationResult{code: resp.StatusCode, body: out, err: err, duration: time.Since(started)}
	}()
	return result
}

func awaitOperation(t *testing.T, result <-chan operationResult, want ...int) operationResult {
	t.Helper()
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatalf("POST /operations: %v", got.err)
		}
		for _, code := range want {
			if got.code == code {
				return got
			}
		}
		t.Fatalf("POST /operations: %d, want %v: %s", got.code, want, got.body)
	case <-time.After(15 * time.Second):
		t.Fatal("POST /operations не завершился за 15 с")
	}
	return operationResult{}
}

func decodeOperationResult(t *testing.T, result operationResult) operationView {
	t.Helper()
	var op operationView
	if err := json.Unmarshal(result.body, &op); err != nil {
		t.Fatalf("ответ операции: %v; %s", err, result.body)
	}
	if op.ID == "" {
		t.Fatalf("операция без id: %s", result.body)
	}
	return op
}

func createOperation(t *testing.T, base string, body any, want ...int) operationView {
	t.Helper()
	return decodeOperationResult(t, awaitOperation(t, startOperation(t, base, body), want...))
}

func getOperation(t *testing.T, base, id string) operationView {
	t.Helper()
	raw := mustDo(t, http.MethodGet, base+"/operations/"+id, nil, http.StatusOK)
	var op operationView
	if err := json.Unmarshal(raw, &op); err != nil {
		t.Fatalf("GET /operations/%s: %v; %s", id, err, raw)
	}
	return op
}

func waitOperation(t *testing.T, base, id string, timeout time.Duration) operationView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		op := getOperation(t, base, id)
		if op.State == "done" {
			return op
		}
		if time.Now().After(deadline) {
			t.Fatalf("операция %s не завершилась за %s: %+v", id, timeout, op)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func operationProblemCode(t *testing.T, result operationResult) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(result.body, &body); err != nil {
		t.Fatalf("Problem операции: %v; %s", err, result.body)
	}
	return body.Code
}

type storedOperation struct {
	State string `json:"state"`
	Lease *struct {
		Owner    string    `json:"owner"`
		Gen      int       `json:"gen"`
		Deadline time.Time `json:"deadline"`
	} `json:"lease"`
	Intent *struct {
		Index int       `json:"index"`
		Gen   int       `json:"gen"`
		At    time.Time `json:"at"`
	} `json:"intent"`
	Holds map[string]time.Time `json:"holds"`
}

func storedOperationAt(t *testing.T, control, id string) (kvItem, storedOperation, bool) {
	t.Helper()
	var listing struct {
		Items []kvItem `json:"items"`
	}
	raw := mustDo(t, http.MethodGet, control+"/control/kv?prefix=configurator", nil, http.StatusOK)
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatal(err)
	}
	for _, item := range listing.Items {
		if scenarioKVKey(item.Key) != "ops/"+id {
			continue
		}
		var record storedOperation
		if err := json.Unmarshal(item.Value, &record); err != nil {
			t.Fatalf("запись операции %s: %v", id, err)
		}
		return item, record, true
	}
	return kvItem{}, storedOperation{}, false
}

func (s stand) storedOperation(t *testing.T, id string) (kvItem, storedOperation, bool) {
	t.Helper()
	return storedOperationAt(t, s.control, id)
}

// waitLeaseGeneration ждёт аренду поколения не ниже generation или конец операции; Lease в итоге может быть nil.
func (s stand) waitLeaseGeneration(t *testing.T, id string, generation int, timeout time.Duration) storedOperation {
	t.Helper()
	var got storedOperation
	started := time.Now()
	var trace []string
	t.Cleanup(func() {
		if t.Failed() && len(trace) > 0 {
			t.Logf("аренда по опросу теста (с момента ожидания):\n%s", strings.Join(trace, "\n"))
		}
	})
	eventually(t, timeout, "аренда операции не перешла следующему владельцу", func() bool {
		_, record, ok := s.storedOperation(t, id)
		got = record
		if record.Lease != nil {
			line := fmt.Sprintf("%v gen=%d owner=%s deadline=%v state=%s", time.Since(started).Round(10*time.Millisecond),
				record.Lease.Gen, record.Lease.Owner, record.Lease.Deadline.Sub(started).Round(10*time.Millisecond), record.State)
			if len(trace) == 0 || trace[len(trace)-1][strings.Index(trace[len(trace)-1], " "):] != line[strings.Index(line, " "):] {
				trace = append(trace, line)
			}
		}
		// Новый владелец может перехватить аренду и закончить операцию между двумя опросами
		// теста: завершение удаляет lease (ADR-009, п. 6). Вышедшая из running операция — тоже итог.
		return ok && (record.State != "running" || record.Lease != nil && record.Lease.Gen >= generation)
	})
	return got
}

func (s stand) stopB(t *testing.T) {
	t.Helper()
	if s.alternator == "" {
		t.Fatal("нужен SCENARIO_ALTERNATOR для остановки B")
	}
	mustDo(t, http.MethodPost, s.alternator+"/control/b/stop", nil, http.StatusNoContent)
}

func (s stand) startB(t *testing.T) {
	t.Helper()
	mustDo(t, http.MethodPost, s.alternator+"/control/b/start", nil, http.StatusNoContent)
}

func (s stand) pauseB(t *testing.T) {
	t.Helper()
	mustDo(t, http.MethodPost, s.alternator+"/control/b/pause", nil, http.StatusNoContent)
}

func (s stand) resumeB(t *testing.T) {
	t.Helper()
	mustDo(t, http.MethodPost, s.alternator+"/control/b/resume", nil, http.StatusNoContent)
}

func patchOperationBody(t *testing.T, s stand, base, key, prefix string, uids []string, wait bool) map[string]any {
	t.Helper()
	items := make([]map[string]any, 0, len(uids))
	versions := make(map[string]string, len(uids))
	for i, uid := range uids {
		unit := s.unit(t, base, uid)
		versions[uid] = unit.Version
		items = append(items, map[string]any{
			"uid": uid, "patch": map[string]any{"name": fmt.Sprintf("%s %02d", prefix, i+1)},
		})
	}
	return map[string]any{
		"idempotencyKey": key, "items": items, "expectedVersions": versions, "wait": wait,
	}
}

func operationEvent(id, eventType string) func(message) bool {
	return func(m message) bool {
		return m.Type() == eventType && m.Data["kind"] == "operation" && m.Data["entityId"] == id
	}
}

func callsAt(t *testing.T, control string) map[string]int {
	t.Helper()
	var calls map[string]int
	if err := json.Unmarshal(mustDo(t, http.MethodGet, control+"/control/calls", nil, http.StatusOK), &calls); err != nil {
		t.Fatal(err)
	}
	return calls
}
