package sse_test

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/romarus-top/configurator-backend/internal/sse"
)

func newServer(t *testing.T, o sse.Options) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(sse.Handler(o))
	t.Cleanup(srv.Close)
	return srv
}

func open(t *testing.T, url string, hdr map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("GET", url+"/stream?watch=a", nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// readMessage читает одно сообщение: строки до пустой строки.
func readMessage(t *testing.T, sc *bufio.Scanner) []string {
	t.Helper()
	var lines []string
	for sc.Scan() {
		if sc.Text() == "" {
			return lines
		}
		lines = append(lines, sc.Text())
	}
	t.Fatalf("поток закончился: %v, прочитано %v", sc.Err(), lines)
	return nil
}

func parse(t *testing.T, lines []string) (id string, data map[string]any) {
	t.Helper()
	for _, l := range lines {
		if strings.HasPrefix(l, "event:") {
			t.Errorf("в потоке строка event: %q", l)
		}
		if v, ok := strings.CutPrefix(l, "id: "); ok {
			id = v
		}
		if v, ok := strings.CutPrefix(l, "data: "); ok {
			if err := json.Unmarshal([]byte(v), &data); err != nil {
				t.Fatalf("data не JSON: %v: %s", err, v)
			}
		}
	}
	validateMessage(t, id, data)
	return id, data
}

func validateMessage(t *testing.T, id string, data map[string]any) {
	t.Helper()
	if id == "" || data["id"] != id {
		t.Errorf("id строки и data не совпадают или пусты: id=%q data=%v", id, data)
	}
	typeName, _ := data["type"].(string)
	if typeName == "" {
		t.Errorf("нет type: %v", data)
	}
	at, _ := data["at"].(string)
	if _, err := time.Parse(time.RFC3339, at); err != nil {
		t.Errorf("at = %q: %v", at, err)
	}
	requireString := func(name string) {
		t.Helper()
		if value, _ := data[name].(string); value == "" {
			t.Errorf("%s: поле %s отсутствует или пусто: %v", typeName, name, data)
		}
	}
	switch typeName {
	case "stream.hello":
		requireString("clientId")
	case "entity.created", "entity.changed", "entity.deleted":
		requireString("kind")
		requireString("entityId")
		requireString("version")
	case "tree.changed":
		requireString("layout")
		if _, ok := data["parentIds"].([]any); !ok {
			t.Errorf("tree.changed: parentIds не массив: %v", data)
		}
	case "stream.reset", "test.reset":
	default:
		t.Errorf("неожиданный type = %q", typeName)
	}
}

func TestStreamSendsHelloFirst(t *testing.T) {
	srv := newServer(t, sse.Options{NewClientID: func() string { return "cid-1" }})
	resp := open(t, srv.URL, nil)
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("Cache-Control = %q", cc)
	}
	sc := bufio.NewScanner(resp.Body)
	_, d := parse(t, readMessage(t, sc))
	if d["type"] != "stream.hello" {
		t.Errorf("data=%v", d)
	}
	if d["clientId"] != "cid-1" {
		t.Errorf("clientId = %v", d["clientId"])
	}
	at, _ := d["at"].(string)
	if _, err := time.Parse(time.RFC3339, at); err != nil {
		t.Errorf("at = %q: %v", at, err)
	}
}

func TestStreamDefaultsGiveClientID(t *testing.T) {
	srv := newServer(t, sse.Options{})
	resp := open(t, srv.URL, nil)
	_, d := parse(t, readMessage(t, bufio.NewScanner(resp.Body)))
	if s, _ := d["clientId"].(string); s == "" {
		t.Errorf("clientId пуст: %v", d)
	}
}

func TestStreamResetOnLastEventID(t *testing.T) {
	srv := newServer(t, sse.Options{})
	resp := open(t, srv.URL, map[string]string{"Last-Event-ID": "5"})
	sc := bufio.NewScanner(resp.Body)
	readMessage(t, sc)
	_, d := parse(t, readMessage(t, sc))
	if d["type"] != "stream.reset" {
		t.Errorf("data=%v", d)
	}
}

func TestStreamKeepalive(t *testing.T) {
	srv := newServer(t, sse.Options{Keepalive: 20 * time.Millisecond})
	resp := open(t, srv.URL, nil)
	got := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if sc.Text() == ": keepalive" {
				got <- true
				return
			}
		}
		got <- false
	}()
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("поток закончился без keepalive")
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("нет строки : keepalive за 100 мс")
	}
}

func TestStreamStopsOnClientClose(t *testing.T) {
	done := make(chan struct{})
	h := sse.Handler(sse.Options{Keepalive: 20 * time.Millisecond})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r)
		close(done)
	}))
	t.Cleanup(srv.Close)
	resp := open(t, srv.URL, nil)
	readMessage(t, bufio.NewScanner(resp.Body))
	resp.Body.Close()
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("ServeHTTP не вернулся за 100 мс после закрытия клиента")
	}
}

func ids(n int) string {
	parts := make([]string, n)
	for i := range parts {
		parts[i] = strconv.Itoa(i)
	}
	return strings.Join(parts, ",")
}

func getWatch(t *testing.T, url, watch string) *http.Response {
	t.Helper()
	cl := &http.Client{Timeout: 3 * time.Second}
	resp, err := cl.Get(url + "/stream?watch=" + watch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestStreamWatchOverLimitIs422(t *testing.T) {
	srv := newServer(t, sse.Options{WatchMax: 200})
	resp := getWatch(t, srv.URL, ids(201))
	if resp.StatusCode != 422 {
		t.Fatalf("статус = %d, ожидали 422", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	body, err := io.ReadAll(resp.Body) // тело конечно, иначе упадёт по таймауту клиента
	if err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("тело не JSON: %v: %s", err, body)
	}
	if p["code"] != "VALIDATION_FAILED" || p["field"] != "watch" {
		t.Errorf("тело = %v", p)
	}
}

func TestStreamWatchAtLimitOpens(t *testing.T) {
	srv := newServer(t, sse.Options{WatchMax: 200})
	resp := getWatch(t, srv.URL, ids(200))
	if resp.StatusCode != 200 {
		t.Fatalf("статус = %d, ожидали 200", resp.StatusCode)
	}
	_, data := parse(t, readMessage(t, bufio.NewScanner(resp.Body)))
	if data["type"] != "stream.hello" {
		t.Errorf("первое сообщение = %v", data)
	}
}

func TestStreamWatchEmptyPartsIgnored(t *testing.T) {
	srv := newServer(t, sse.Options{WatchMax: 1})
	resp := getWatch(t, srv.URL, ",,1,")
	if resp.StatusCode != 200 {
		t.Fatalf("статус = %d, ожидали 200 (одна непустая часть)", resp.StatusCode)
	}
}

// noFlush — ResponseWriter без http.Flusher.
type noFlush struct{ w http.ResponseWriter }

func (n noFlush) Header() http.Header         { return n.w.Header() }
func (n noFlush) Write(b []byte) (int, error) { return n.w.Write(b) }
func (n noFlush) WriteHeader(code int)        { n.w.WriteHeader(code) }

// Без http.Flusher поток не открыть: ответ — Problem 500, а не текст http.Error.
func TestStreamWithoutFlusherIsProblem500(t *testing.T) {
	rec := httptest.NewRecorder()
	sse.Handler(sse.Options{}).ServeHTTP(noFlush{rec}, httptest.NewRequest("GET", "/stream", nil))
	if rec.Code != 500 {
		t.Fatalf("статус = %d, ожидали 500", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("тело не JSON: %v: %s", err, rec.Body)
	}
	if p["code"] != "NOT_SUPPORTED" || p["message"] == "" || p["message"] == nil {
		t.Errorf("тело = %v", p)
	}
}
