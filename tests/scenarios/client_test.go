package scenarios

import (
	"bufio"
	"bytes"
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
	a, b, control string
}

// standFromEnv читает адреса стенда; без них сценарии пропускаются: им нужен make run2.
func standFromEnv(t *testing.T) stand {
	t.Helper()
	s := stand{
		a:       os.Getenv("SCENARIO_A"),
		b:       os.Getenv("SCENARIO_B"),
		control: os.Getenv("SCENARIO_NGP_CONTROL"),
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
	mustDo(t, http.MethodPost, s.a+"/test/reset",
		map[string]any{"fixture": "one-domain", "freezeClock": false}, http.StatusOK)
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
		subs := s.subscriptions(t)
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
