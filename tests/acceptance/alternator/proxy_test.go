package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAlternatesRoundRobin(t *testing.T) {
	var mu sync.Mutex
	var order []string
	backend := func(instance string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			order = append(order, instance)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}
	a := httptest.NewServer(backend("A"))
	defer a.Close()
	b := httptest.NewServer(backend("B"))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	for range 10 {
		resp, err := http.Get(proxy.URL + "/resource")
		if err != nil {
			t.Fatalf("запрос через прокси: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("статус = %d, ожидался 204", resp.StatusCode)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{"A", "B", "A", "B", "A", "B", "A", "B", "A", "B"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("порядок = %v, ожидался %v", order, want)
	}
}

// Режим switchReset (К-1, решение владельца 2026-11-24): экземпляр меняется на каждом POST /test/reset — границе
// теста consolem — и держится до следующего сброса. Запросы до первого сброса идут на A, preflight OPTIONS сброс не считается.
func TestSwitchOnResetKeepsInstanceUntilNextReset(t *testing.T) {
	var mu sync.Mutex
	var order []string
	backend := func(instance string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			order = append(order, r.Method+" "+r.URL.Path+" "+instance)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}
	a := httptest.NewServer(backend("A"))
	defer a.Close()
	b := httptest.NewServer(backend("B"))
	defer b.Close()
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, switchMode: switchReset})
	if err != nil {
		t.Fatalf("создание прокси: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	defer func() {
		proxy.Close()
		alternator.Close()
	}()

	steps := []struct{ method, path string }{
		{http.MethodGet, "/reference"},
		{http.MethodPost, "/test/reset"},
		{http.MethodGet, "/units"},
		{http.MethodPost, "/units"},
		{http.MethodOptions, "/test/reset"},
		{http.MethodPost, "/test/reset"},
		{http.MethodGet, "/units"},
		{http.MethodGet, "/units"},
		{http.MethodPost, "/test/reset"},
		{http.MethodGet, "/units"},
	}
	for _, step := range steps {
		req, _ := http.NewRequest(step.method, proxy.URL+step.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", step.method, step.path, err)
		}
		resp.Body.Close()
	}

	mu.Lock()
	defer mu.Unlock()
	want := []string{
		"GET /reference A",
		"POST /test/reset A", "GET /units A", "POST /units A", "OPTIONS /test/reset A",
		"POST /test/reset B", "GET /units B", "GET /units B",
		"POST /test/reset A", "GET /units A",
	}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("порядок:\n%v\nожидался:\n%v", order, want)
	}
}

func TestParseSwitchMode(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want switchMode
		ok   bool
	}{{"request", switchRequest, true}, {"reset", switchReset, true}, {"", 0, false}, {"test", 0, false}} {
		got, err := parseSwitchMode(tc.in)
		if (err == nil) != tc.ok || (tc.ok && got != tc.want) {
			t.Fatalf("parseSwitchMode(%q) = %v, %v", tc.in, got, err)
		}
	}
}

func TestSummaryWrittenAfterRequestsWithoutStop(t *testing.T) {
	backend := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
	a := httptest.NewServer(http.HandlerFunc(backend))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(backend))
	defer b.Close()
	summaryPath := filepath.Join(t.TempDir(), "summary.json")
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, summaryPath: summaryPath})
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		alternator.Close()
	})

	const requests = 4
	for range requests {
		resp, err := http.Get(proxy.URL + "/resource")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(summaryPath)
		if err == nil {
			var got summary
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			served := got.ByInstance["A"] + got.ByInstance["B"]
			if served == requests {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("summary.json не обновлён после %d запросов без остановки", requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSummaryConcurrentRequestsKeepsLatestTotal(t *testing.T) {
	backend := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}
	a := httptest.NewServer(http.HandlerFunc(backend))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(backend))
	defer b.Close()
	summaryPath := filepath.Join(t.TempDir(), "summary.json")
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, summaryPath: summaryPath})
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		alternator.Close()
	})

	const requests = 50
	start := make(chan struct{})
	errs := make(chan error, requests)
	var wg sync.WaitGroup
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			resp, err := http.Get(proxy.URL + "/resource")
			if err != nil {
				errs <- err
				return
			}
			_, err = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if err != nil {
				errs <- err
				return
			}
			if resp.StatusCode != http.StatusNoContent {
				errs <- fmt.Errorf("статус = %d, ожидался 204", resp.StatusCode)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if t.Failed() {
		return
	}

	deadline := time.Now().Add(3 * time.Second)
	lastTotal := -1
	for {
		data, err := os.ReadFile(summaryPath)
		if err == nil {
			var got summary
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			lastTotal = got.Total
			if got.Total == requests {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("total в summary.json = %d, ожидалось %d", lastTotal, requests)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestConcurrentSummaryWritesKeepLatestTotal(t *testing.T) {
	summaryPath := filepath.Join(t.TempDir(), "summary.json")
	alternator, err := newAlternator(config{
		aURL: "http://127.0.0.1:18081", bURL: "http://127.0.0.1:18082", summaryPath: summaryPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { alternator.Close() })

	const requests = 50
	start := make(chan struct{})
	errs := make(chan error, requests)
	var wg sync.WaitGroup
	for range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			alternator.countRequest()
			if err := alternator.writeSummary(summaryPath); err != nil {
				errs <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	var got summary
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != requests {
		t.Fatalf("total в summary.json = %d, ожидалось %d", got.Total, requests)
	}
}

func TestRetriesOnlyDialErrors(t *testing.T) {
	t.Run("dial error", func(t *testing.T) {
		bodySeen := make(chan string, 1)
		a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				body, _ := io.ReadAll(r.Body)
				bodySeen <- string(body)
				w.WriteHeader(http.StatusCreated)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
		defer a.Close()
		closedB := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		bURL := closedB.URL
		closedB.Close()
		proxy, logPath := newTestProxy(t, a.URL, bURL)

		resp, err := http.Get(proxy.URL + "/warmup")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		resp, err = http.Post(proxy.URL+"/submit", "application/json", bytes.NewBufferString(`{"x":1}`))
		if err != nil {
			t.Fatalf("POST с повтором: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("статус = %d, ожидался 201", resp.StatusCode)
		}
		if got := <-bodySeen; got != `{"x":1}` {
			t.Fatalf("тело на A = %q", got)
		}
		entries := readRequestJournal(t, logPath)
		if len(entries) != 2 || entries[1].Retried != true || entries[1].Instance != "B" || entries[1].Served != "A" {
			t.Fatalf("журнал повтора = %+v", entries)
		}
	})

	t.Run("connection lost after request", func(t *testing.T) {
		var aRequests atomic.Int32
		a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			aRequests.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer a.Close()
		b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hijacker, ok := w.(http.Hijacker)
			if !ok {
				t.Error("сервер не поддерживает hijack")
				return
			}
			conn, _, err := hijacker.Hijack()
			if err != nil {
				t.Errorf("hijack: %v", err)
				return
			}
			conn.Close()
		}))
		defer b.Close()
		proxy, logPath := newTestProxy(t, a.URL, b.URL)

		resp, err := http.Get(proxy.URL + "/warmup")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		resp, err = http.Post(proxy.URL+"/submit", "application/json", bytes.NewBufferString(`{"x":1}`))
		if err != nil {
			t.Fatalf("POST с обрывом: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadGateway {
			t.Fatalf("статус = %d, ожидался 502", resp.StatusCode)
		}
		if got := aRequests.Load(); got != 1 {
			t.Fatalf("A получил %d запросов, ожидался только warmup", got)
		}
		entries := readRequestJournal(t, logPath)
		if len(entries) != 2 || entries[1].Retried || entries[1].Status != http.StatusBadGateway {
			t.Fatalf("журнал обрыва = %+v", entries)
		}
	})
}

func TestRequestBodyOverLimitReturns413(t *testing.T) {
	var aRequests atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer a.Close()
	var bRequests atomic.Int32
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		bRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer b.Close()
	proxy, logPath := newTestProxy(t, a.URL, b.URL)

	body := bytes.NewReader(make([]byte, 10_485_761))
	resp, err := http.Post(proxy.URL+"/upload", "application/octet-stream", body)
	if err != nil {
		t.Fatalf("отправка большого тела: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("статус = %d, ожидался 413", resp.StatusCode)
	}
	if aRequests.Load() != 0 || bRequests.Load() != 0 {
		t.Fatalf("большое тело дошло до экземпляров: A=%d, B=%d", aRequests.Load(), bRequests.Load())
	}
	entries := readRequestJournal(t, logPath)
	if len(entries) != 1 || entries[0].Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("журнал большого тела = %+v", entries)
	}
}

func TestHeaderTimeout5s(t *testing.T) {
	oldTimeout := responseHeaderTimeout
	responseHeaderTimeout = 200 * time.Millisecond
	t.Cleanup(func() { responseHeaderTimeout = oldTimeout })

	release := make(chan struct{})
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case <-time.After(6 * time.Second):
			w.WriteHeader(http.StatusOK)
		case <-release:
		}
	}))
	defer a.Close()
	defer close(release)
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	started := time.Now()
	resp, err := http.Get(proxy.URL + "/slow")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("запрос с таймаутом: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("статус = %d, ожидался 502", resp.StatusCode)
	}
	if elapsed > 5500*time.Millisecond {
		t.Fatalf("ответ 502 получен через %v", elapsed)
	}
}

// TestNoHeaderTimeoutWaitsForSlowBackend: --no-header-timeout (стенд, В-1 С-ЧТЕН) ждёт ответ
// дольше предела по умолчанию и не отвечает 502.
func TestNoHeaderTimeoutWaitsForSlowBackend(t *testing.T) {
	oldTimeout := responseHeaderTimeout
	responseHeaderTimeout = 200 * time.Millisecond
	t.Cleanup(func() { responseHeaderTimeout = oldTimeout })

	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer b.Close()
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, noHeaderTimeout: true})
	if err != nil {
		t.Fatalf("создание прокси: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		alternator.Close()
	})

	resp, err := http.Get(proxy.URL + "/slow")
	if err != nil {
		t.Fatalf("запрос: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("статус = %d, ожидался 200 без предела времени", resp.StatusCode)
	}
}

func TestStreamHeadersSentBeforeFirstEvent(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	started := time.Now()
	resp, err := http.Get(proxy.URL + "/stream")
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("открытие потока: %v", err)
	}
	defer resp.Body.Close()
	if elapsed >= 200*time.Millisecond {
		t.Fatalf("заголовки получены через %v, ожидалось меньше 200 мс", elapsed)
	}
}

func TestStreamPassesThroughUnbuffered(t *testing.T) {
	oldTimeout := responseHeaderTimeout
	responseHeaderTimeout = 200 * time.Millisecond
	t.Cleanup(func() { responseHeaderTimeout = oldTimeout })

	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
		fmt.Fprint(w, "data: 2\n\n")
		w.(http.Flusher).Flush()
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	resp, err := http.Get(proxy.URL + "/stream")
	if err != nil {
		t.Fatalf("открытие потока: %v", err)
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	type readResult struct {
		line string
		err  error
	}
	firstCh := make(chan readResult, 1)
	go func() {
		line, err := reader.ReadString('\n')
		firstCh <- readResult{line: line, err: err}
	}()
	var first readResult
	select {
	case first = <-firstCh:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("первая строка SSE задержана до закрытия или следующей записи")
	}
	if first.err != nil || first.line != "data: 1\n" {
		t.Fatalf("первая строка = %q, ошибка = %v", first.line, first.err)
	}
	if line, err := reader.ReadString('\n'); err != nil || line != "\n" {
		t.Fatalf("разделитель первого события = %q, ошибка = %v", line, err)
	}
	second, err := reader.ReadString('\n')
	if err != nil || second != "data: 2\n" {
		t.Fatalf("вторая строка = %q, ошибка = %v", second, err)
	}
}

func TestResponseCopyFailureLogged(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Errorf("hijack: %v", err)
			return
		}
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nContent-Length: 10\r\nConnection: close\r\n\r\nx")
		conn.Close()
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "requests.jsonl")
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, logPath: logPath})
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		alternator.Close()
	})

	resp, err := http.Get(proxy.URL + "/broken-body")
	if err != nil {
		t.Fatal(err)
	}
	_, readErr := io.ReadAll(resp.Body)
	resp.Body.Close()
	if readErr == nil {
		t.Fatal("обрыв тела не дошёл до клиента")
	}
	waitForJournalEvent(t, logPath, "copyFailed")
	summaryPath := filepath.Join(dir, "summary.json")
	if err := alternator.writeSummary(summaryPath); err != nil {
		t.Fatal(err)
	}
	var got struct {
		BadGateway int `json:"badGateway"`
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.BadGateway != 1 {
		t.Fatalf("badGateway = %d, ожидался 1", got.BadGateway)
	}
}

func TestClientCancelDuringResponseCopyIsNotBadGateway(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "requests.jsonl")
	alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, logPath: logPath})
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		alternator.Close()
	})

	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, proxy.URL+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	waitForJournalEvent(t, logPath, "copyFailed")
	summaryPath := filepath.Join(dir, "summary.json")
	if err := alternator.writeSummary(summaryPath); err != nil {
		t.Fatal(err)
	}
	var got struct {
		BadGateway int `json:"badGateway"`
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.BadGateway != 0 {
		t.Fatalf("отмена клиентом увеличила badGateway до %d", got.BadGateway)
	}
}

func TestHeadersPassThrough(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Origin"); got != "null" {
			t.Errorf("Origin = %q", got)
		}
		if got := r.Header.Get("Cookie"); got != "session=abc" {
			t.Errorf("Cookie = %q", got)
		}
		if got := r.Header.Get("Last-Event-ID"); got != "42" {
			t.Errorf("Last-Event-ID = %q", got)
		}
		w.Header().Set("Set-Cookie", "session=abc; Path=/")
		w.Header().Set("Access-Control-Allow-Origin", "null")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	req, err := http.NewRequest(http.MethodGet, proxy.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "null")
	req.Header.Set("Cookie", "session=abc")
	req.Header.Set("Last-Event-ID", "42")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := resp.Header.Get("Set-Cookie"); got != "session=abc; Path=/" {
		t.Errorf("Set-Cookie = %q", got)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "null" {
		t.Errorf("Access-Control-Allow-Origin = %q", got)
	}
}

func TestHopByHopHeadersNotForwarded(t *testing.T) {
	hopHeaders := []string{
		"Connection", "Keep-Alive", "Proxy-Connection", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "X-Connection-Hop",
	}
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range hopHeaders {
			if got := r.Header.Get(name); got != "" {
				t.Errorf("заголовок запроса %s дошёл до A: %q", name, got)
			}
		}
		if got := r.Header.Get("X-End-To-End"); got != "request" {
			t.Errorf("X-End-To-End запроса = %q", got)
		}
		w.Header().Set("Connection", "X-Connection-Hop")
		for _, name := range hopHeaders[1:] {
			w.Header().Set(name, "value")
		}
		w.Header().Set("X-End-To-End", "response")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer b.Close()
	proxy, _ := newTestProxy(t, a.URL, b.URL)

	req, err := http.NewRequest(http.MethodGet, proxy.URL+"/headers", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range hopHeaders {
		req.Header.Set(name, "value")
	}
	req.Header.Set("Connection", "X-Connection-Hop")
	req.Header.Set("X-End-To-End", "request")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for _, name := range hopHeaders {
		if got := resp.Header.Get(name); got != "" {
			t.Errorf("заголовок ответа %s дошёл до клиента: %q", name, got)
		}
	}
	if got := resp.Header.Get("X-End-To-End"); got != "response" {
		t.Errorf("X-End-To-End ответа = %q", got)
	}
}

type requestJournalEntry struct {
	Event    string `json:"event"`
	Seq      int    `json:"seq"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Instance string `json:"instance"`
	Served   string `json:"served"`
	Status   int    `json:"status"`
	Retried  bool   `json:"retried"`
	HeaderMS int64  `json:"headerMs"`
}

func readRequestJournal(t *testing.T, path string) []requestJournalEntry {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("открытие журнала: %v", err)
	}
	defer file.Close()
	var entries []requestJournalEntry
	decoder := json.NewDecoder(file)
	for {
		var entry requestJournalEntry
		if err := decoder.Decode(&entry); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("разбор журнала: %v", err)
		}
		if entry.Event == "" && entry.Seq != 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}

func waitForJournalEvent(t *testing.T, path, event string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, entry := range readRawJournal(t, path) {
			if entry["event"] == event {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("в журнале нет события %q", event)
}

func newTestProxy(t *testing.T, aURL, bURL string) (*httptest.Server, string) {
	t.Helper()
	logPath := filepath.Join(t.TempDir(), "requests.jsonl")
	alternator, err := newAlternator(config{aURL: aURL, bURL: bURL, logPath: logPath})
	if err != nil {
		t.Fatalf("создание прокси: %v", err)
	}
	server := httptest.NewServer(alternator)
	t.Cleanup(func() {
		server.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})
	return server, logPath
}

// Поток событий открыт на одном экземпляре, подписка PUT /stream/{clientId}/watch попала на другой: тот не знает клиента
// и отвечает 404. С watchFallback чередователь повторяет подписку на втором экземпляре; остальные 404 не трогает.
func TestWatchFallbackRetriesUnknownClientOnOtherInstance(t *testing.T) {
	var aHits, bHits atomic.Int32
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		aHits.Add(1)
		http.Error(w, "нет клиента", http.StatusNotFound)
	}))
	defer a.Close()
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bHits.Add(1)
		if r.URL.Path != "/stream/c1/watch" {
			http.Error(w, "нет", http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"ids":["x"]}` {
			http.Error(w, "тело потеряно: "+string(body), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer b.Close()

	for _, tc := range []struct {
		name     string
		fallback bool
		method   string
		path     string
		want     int
		wantB    int32
	}{
		{"подписка без флага — 404 как есть", false, http.MethodPut, "/stream/c1/watch", http.StatusNotFound, 0},
		{"подписка с флагом — повтор на B", true, http.MethodPut, "/stream/c1/watch", http.StatusNoContent, 1},
		{"другой путь с флагом — 404 как есть", true, http.MethodGet, "/units/u1", http.StatusNotFound, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aHits.Store(0)
			bHits.Store(0)
			alternator, err := newAlternator(config{aURL: a.URL, bURL: b.URL, watchFallback: tc.fallback})
			if err != nil {
				t.Fatal(err)
			}
			proxy := httptest.NewServer(alternator)
			defer func() { proxy.Close(); alternator.Close() }()
			// Первый запрос чередователя идёт на A
			req, _ := http.NewRequest(tc.method, proxy.URL+tc.path, bytes.NewBufferString(`{"ids":["x"]}`))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("статус = %d, ожидался %d", resp.StatusCode, tc.want)
			}
			if aHits.Load() != 1 || bHits.Load() != tc.wantB {
				t.Fatalf("A=%d B=%d, ожидалось A=1 B=%d", aHits.Load(), bHits.Load(), tc.wantB)
			}
		})
	}
}
