package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

var testBinary string

func TestMain(m *testing.M) {
	if os.Getenv("ALTERNATOR_TEST_HELPER") == "1" {
		os.Exit(runHelperProcess())
	}
	dir, err := os.MkdirTemp("", "alternator-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	testBinary = filepath.Join(dir, "alternator")
	build := exec.Command("go", "build", "-o", testBinary, ".")
	if output, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "сборка чередователя: %v\n%s", err, output)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestRestartAfterNRequests(t *testing.T) {
	t.Setenv("ALTERNATOR_TEST_HELPER", "1")
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "A")
	}))
	defer a.Close()
	bAddress := unusedTCPAddress(t)
	logPath := filepath.Join(t.TempDir(), "requests.jsonl")
	command := fmt.Sprintf("%s -test.run=TestMain -- -listen %s", strconv.Quote(os.Args[0]), bAddress)
	alternator, err := newAlternator(config{
		aURL:         a.URL,
		bURL:         "http://" + bAddress,
		bCmd:         command,
		restartAfter: 2,
		logPath:      logPath,
	})
	if err != nil {
		t.Fatalf("запуск прокси и B: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})

	if got := requestBody(t, proxy.URL+"/one"); got != "A" {
		t.Fatalf("первый ответ = %q", got)
	}
	oldPID, err := strconv.Atoi(requestBody(t, proxy.URL+"/two"))
	if err != nil {
		t.Fatalf("PID старого B: %v", err)
	}
	if got := requestBody(t, proxy.URL+"/three"); got != "A" {
		t.Fatalf("третий ответ = %q", got)
	}
	newPID, err := strconv.Atoi(requestBody(t, proxy.URL+"/four"))
	if err != nil {
		t.Fatalf("B после перезапуска не отвечает: %v", err)
	}
	if newPID == oldPID {
		t.Fatalf("PID B не изменился: %d", oldPID)
	}

	entries := readRawJournal(t, logPath)
	foundRestart := false
	for _, entry := range entries {
		if entry["event"] == "restart" && entry["instance"] == "B" && entry["atSeq"] == float64(2) {
			foundRestart = true
		}
	}
	if !foundRestart {
		t.Fatalf("в журнале нет перезапуска после второго запроса: %+v", entries)
	}
}

func TestControlStopStartB(t *testing.T) {
	t.Setenv("ALTERNATOR_TEST_HELPER", "1")
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "A")
	}))
	defer a.Close()
	bAddress := unusedTCPAddress(t)
	command := fmt.Sprintf("%s -test.run=TestMain -- -listen %s", strconv.Quote(os.Args[0]), bAddress)
	alternator, err := newAlternator(config{aURL: a.URL, bURL: "http://" + bAddress, bCmd: command})
	if err != nil {
		t.Fatalf("запуск прокси и B: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})

	control := func(path string) {
		t.Helper()
		resp, err := http.Post(proxy.URL+path, "application/json", nil)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("POST %s: статус %d", path, resp.StatusCode)
		}
	}
	control("/control/b/stop")
	client := &http.Client{Timeout: 200 * time.Millisecond}
	if resp, err := client.Get("http://" + bAddress + "/health"); err == nil {
		resp.Body.Close()
		t.Fatal("B продолжает отвечать после /control/b/stop")
	}
	control("/control/b/start")
	if got := requestBody(t, "http://"+bAddress); got == "" {
		t.Fatal("B не отвечает после /control/b/start")
	}
}

func TestControlPauseResumeB(t *testing.T) {
	t.Setenv("ALTERNATOR_TEST_HELPER", "1")
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "A")
	}))
	defer a.Close()
	bAddress := unusedTCPAddress(t)
	command := fmt.Sprintf("%s -test.run=TestMain -- -listen %s", strconv.Quote(os.Args[0]), bAddress)
	alternator, err := newAlternator(config{aURL: a.URL, bURL: "http://" + bAddress, bCmd: command})
	if err != nil {
		t.Fatalf("запуск прокси и B: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})

	before := requestBody(t, "http://"+bAddress)
	control := func(path string) {
		t.Helper()
		resp, err := http.Post(proxy.URL+path, "application/json", nil)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("POST %s: статус %d", path, resp.StatusCode)
		}
	}
	control("/control/b/pause")
	t.Cleanup(func() { control("/control/b/resume") })
	response := make(chan string, 1)
	go func() { response <- requestBody(t, "http://"+bAddress) }()
	select {
	case got := <-response:
		t.Fatalf("B ответил %q во время SIGSTOP", got)
	case <-time.After(200 * time.Millisecond):
	}
	control("/control/b/resume")
	select {
	case got := <-response:
		if got != before {
			t.Fatalf("PID B после SIGCONT = %q, был %q", got, before)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("B не ответил после SIGCONT")
	}
}

func TestRestartStartsWhileStreamOpen(t *testing.T) {
	t.Setenv("ALTERNATOR_TEST_HELPER", "1")
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "data: 1\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer a.Close()
	bAddress := unusedTCPAddress(t)
	command := fmt.Sprintf("%s -test.run=TestMain -- -listen %s", strconv.Quote(os.Args[0]), bAddress)
	alternator, err := newAlternator(config{
		aURL:         a.URL,
		bURL:         "http://" + bAddress,
		bCmd:         command,
		restartAfter: 1,
	})
	if err != nil {
		t.Fatalf("запуск прокси и B: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})
	alternator.supervisor.mu.Lock()
	oldProcessDone := alternator.supervisor.done
	alternator.supervisor.mu.Unlock()

	resp, err := http.Get(proxy.URL + "/stream")
	if err != nil {
		t.Fatalf("открытие потока: %v", err)
	}
	defer resp.Body.Close()
	select {
	case <-oldProcessDone:
	case <-time.After(2 * time.Second):
		t.Fatal("перезапуск B не начался, пока поток N-го запроса открыт")
	}
}

func TestRetryAfterFailedRestartCountsServingInstance(t *testing.T) {
	t.Setenv("ALTERNATOR_TEST_HELPER", "1")
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "A")
	}))
	defer a.Close()
	bAddress := unusedTCPAddress(t)
	dir := t.TempDir()
	logPath := filepath.Join(dir, "requests.jsonl")
	summaryPath := filepath.Join(dir, "summary.json")
	command := fmt.Sprintf("%s -test.run=TestMain -- -listen %s", strconv.Quote(os.Args[0]), bAddress)
	alternator, err := newAlternator(config{
		aURL:         a.URL,
		bURL:         "http://" + bAddress,
		bCmd:         command,
		restartAfter: 1,
		logPath:      logPath,
		summaryPath:  summaryPath,
	})
	if err != nil {
		t.Fatalf("запуск прокси и B: %v", err)
	}
	proxy := httptest.NewServer(alternator)
	t.Cleanup(func() {
		proxy.Close()
		if err := alternator.Close(); err != nil {
			t.Errorf("закрытие прокси: %v", err)
		}
	})
	alternator.supervisor.mu.Lock()
	alternator.supervisor.command = []string{filepath.Join(dir, "missing-command")}
	alternator.supervisor.mu.Unlock()

	if got := requestBody(t, proxy.URL+"/one"); got != "A" {
		t.Fatalf("первый ответ = %q", got)
	}
	if got := requestBody(t, proxy.URL+"/two"); got != "A" {
		t.Fatalf("ответ после повтора на A = %q", got)
	}
	if err := alternator.writeSummary(summaryPath); err != nil {
		t.Fatalf("запись summary: %v", err)
	}

	entries := readRequestJournal(t, logPath)
	if len(entries) != 2 || entries[1].Instance != "B" || entries[1].Served != "A" || !entries[1].Retried {
		t.Fatalf("журнал повтора после перезапуска = %+v", entries)
	}
	rawEntries := readRawJournal(t, logPath)
	foundRestartFailed := false
	for _, entry := range rawEntries {
		if entry["event"] == "restartFailed" && entry["instance"] == "B" && entry["atSeq"] == float64(1) {
			foundRestartFailed = true
		}
	}
	if !foundRestartFailed {
		t.Fatalf("в журнале нет ошибки перезапуска: %+v", rawEntries)
	}
	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ByInstance    map[string]int `json:"byInstance"`
		BAfterRestart int            `json:"bAfterRestart"`
		RestartFailed bool           `json:"restartFailed"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.ByInstance["A"] != 2 || got.ByInstance["B"] != 0 || got.BAfterRestart != 0 {
		t.Fatalf("счётчики фактических ответов = %+v", got)
	}
	if !got.RestartFailed {
		t.Fatal("в summary нет признака ошибки перезапуска")
	}
}

func TestSummaryWritten(t *testing.T) {
	backend := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	a := httptest.NewServer(backend)
	defer a.Close()
	b := httptest.NewServer(backend)
	defer b.Close()
	dir := t.TempDir()
	summaryPath := filepath.Join(dir, "summary.json")
	command := exec.Command(testBinary,
		"--listen", unusedTCPAddress(t),
		"--a", a.URL,
		"--b", b.URL,
		"--log", filepath.Join(dir, "requests.jsonl"),
		"--summary", summaryPath,
	)
	var output bytes.Buffer
	command.Stdout = &output
	command.Stderr = &output
	if err := command.Start(); err != nil {
		t.Fatalf("запуск чередователя: %v", err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
	})
	address := command.Args[2]
	waitTCP(t, address)

	for range 4 {
		resp, err := http.Get("http://" + address + "/health")
		if err != nil {
			t.Fatalf("запрос через чередователь: %v", err)
		}
		resp.Body.Close()
	}
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("SIGTERM: %v", err)
	}
	wait := make(chan error, 1)
	go func() { wait <- command.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("завершение чередователя: %v\n%s", err, output.String())
		}
	case <-time.After(5 * time.Second):
		command.Process.Kill()
		t.Fatal("чередователь не завершился после SIGTERM")
	}

	data, err := os.ReadFile(summaryPath)
	if err != nil {
		t.Fatalf("чтение summary.json: %v", err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatalf("разбор summary.json: %v", err)
	}
	for _, key := range []string{"total", "byInstance", "restartAtSeq", "bAfterRestart", "badGateway", "maxHeaderMs", "restartFailed"} {
		if _, ok := keys[key]; !ok {
			t.Errorf("в summary.json нет ключа %q", key)
		}
	}
	var summary struct {
		Total         int            `json:"total"`
		ByInstance    map[string]int `json:"byInstance"`
		RestartAtSeq  *int           `json:"restartAtSeq"`
		BAfterRestart int            `json:"bAfterRestart"`
		BadGateway    int            `json:"badGateway"`
		MaxHeaderMS   int64          `json:"maxHeaderMs"`
		RestartFailed bool           `json:"restartFailed"`
	}
	if err := json.Unmarshal(data, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Total != 4 || summary.ByInstance["A"] != 2 || summary.ByInstance["B"] != 2 {
		t.Errorf("счётчики summary = %+v", summary)
	}
	if summary.RestartAtSeq != nil || summary.BAfterRestart != 0 || summary.BadGateway != 0 || summary.MaxHeaderMS < 0 {
		t.Errorf("неожиданная summary = %+v", summary)
	}
}

func runHelperProcess() int {
	args := os.Args[1:]
	for i, arg := range args {
		if arg == "--" {
			args = args[i+1:]
			break
		}
	}
	flags := flag.NewFlagSet("alternator-helper", flag.ContinueOnError)
	listen := flags.String("listen", "", "адрес HTTP-сервера")
	if err := flags.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		fmt.Fprint(w, os.Getpid())
	})}
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func requestBody(t *testing.T, url string) string {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("чтение ответа %s: %v", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: статус %d, тело %q", url, resp.StatusCode, body)
	}
	return strings.TrimSpace(string(body))
}

func readRawJournal(t *testing.T, path string) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("чтение журнала: %v", err)
	}
	var entries []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var entry map[string]any
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("разбор строки журнала %q: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

func unusedTCPAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return address
}

func waitTCP(t *testing.T, address string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", address, 100*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("адрес %s не начал принимать соединения", address)
}
