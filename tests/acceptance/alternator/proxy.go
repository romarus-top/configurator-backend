package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const maxRequestBodySize = 10 << 20

var responseHeaderTimeout = 5 * time.Second

type config struct {
	listen       string
	aURL         string
	bURL         string
	bCmd         string
	restartAfter int
	logPath      string
	summaryPath  string
	// watchFallback: подписка PUT /stream/{clientId}/watch с ответом 404 повторяется на другом экземпляре.
	// Поток событий живёт на одном экземпляре, а чередователь шлёт подписку на любой. Для показа WebUI
	// (run2.sh с WEBUI=1); приёмка идёт без флага и видит 404, как без закрепляющего балансировщика.
	watchFallback bool
	// noHeaderTimeout: ждать заголовок ответа экземпляра без предела. Для стенда (accept-stand.sh):
	// создание устройства и проба ждут настоящий драйвер дольше 5 с (В-1 С-ЧТЕН, решение владельца
	// 2026-11-24). На поддельном NGP предел остаётся.
	noHeaderTimeout bool
	// switchMode: когда менять экземпляр. switchRequest — на каждом запросе (прежний К-1);
	// switchReset — на каждом POST /test/reset, границе теста consolem (решение владельца 2026-11-24:
	// жёсткая связь бакенда с сервером NGP, штатного балансировщика нет).
	switchMode switchMode
}

type switchMode int

const (
	switchRequest switchMode = iota
	switchReset
)

func parseSwitchMode(value string) (switchMode, error) {
	switch value {
	case "request":
		return switchRequest, nil
	case "reset":
		return switchReset, nil
	}
	return 0, fmt.Errorf("режим переключения %q: нужен request или reset", value)
}

type alternator struct {
	a             *url.URL
	b             *url.URL
	transport     *http.Transport
	sequence      atomic.Uint64
	switchMode    switchMode
	resets        atomic.Uint64
	restartAfter  int
	watchFallback bool
	supervisor    *supervisor
	logFile       *os.File
	logEncoder    *json.Encoder
	summaryPath   string
	logMu         sync.Mutex
	summaryMu     sync.Mutex
	statsMu       sync.Mutex
	total         int
	aRequests     int
	bRequests     int
	bAfterRestart int
	badGateway    int
	maxHeaderMS   int64
	restartAtSeq  *int
	restartFailed bool
	restartDone   chan struct{}
}

type requestLogEntry struct {
	Seq      int    `json:"seq"`
	Method   string `json:"method"`
	Path     string `json:"path"`
	Instance string `json:"instance"`
	Served   string `json:"served"`
	Status   int    `json:"status"`
	Retried  bool   `json:"retried"`
	HeaderMS int64  `json:"headerMs"`
}

type restartJournalEntry struct {
	Event    string `json:"event"`
	Instance string `json:"instance"`
	AtSeq    int    `json:"atSeq"`
}

type copyJournalEntry struct {
	Event  string `json:"event"`
	Seq    int    `json:"seq"`
	Served string `json:"served"`
	Error  string `json:"error"`
}

type summary struct {
	Total         int            `json:"total"`
	ByInstance    map[string]int `json:"byInstance"`
	RestartAtSeq  *int           `json:"restartAtSeq"`
	BAfterRestart int            `json:"bAfterRestart"`
	BadGateway    int            `json:"badGateway"`
	MaxHeaderMS   int64          `json:"maxHeaderMs"`
	RestartFailed bool           `json:"restartFailed"`
}

func newAlternator(cfg config) (*alternator, error) {
	a, err := backendURL(cfg.aURL)
	if err != nil {
		return nil, fmt.Errorf("адрес A: %w", err)
	}
	b, err := backendURL(cfg.bURL)
	if err != nil {
		return nil, fmt.Errorf("адрес B: %w", err)
	}
	p := &alternator{
		a:             a,
		b:             b,
		restartAfter:  cfg.restartAfter,
		watchFallback: cfg.watchFallback,
		switchMode:    cfg.switchMode,
		summaryPath:   cfg.summaryPath,
		transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   5 * time.Second,
			ExpectContinueTimeout: time.Second,
			ResponseHeaderTimeout: responseHeaderTimeout,
			DisableCompression:    true,
		},
	}
	if cfg.noHeaderTimeout {
		p.transport.ResponseHeaderTimeout = 0
	}
	logWriter := io.Writer(io.Discard)
	if cfg.logPath != "" {
		p.logFile, err = os.Create(cfg.logPath)
		if err != nil {
			p.transport.CloseIdleConnections()
			return nil, fmt.Errorf("создание журнала: %w", err)
		}
		logWriter = p.logFile
	}
	p.logEncoder = json.NewEncoder(logWriter)
	if cfg.bCmd != "" {
		p.supervisor, err = startSupervisor(cfg.bCmd, cfg.bURL)
		if err != nil {
			p.Close()
			return nil, fmt.Errorf("запуск B: %w", err)
		}
	}
	return p, nil
}

func backendURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("нужен абсолютный HTTP URL")
	}
	return u, nil
}

func (p *alternator) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.serveControl(w, r) {
		return
	}
	defer func() {
		if err := p.writeSummary(p.summaryPath); err != nil {
			log.Printf("запись summary.json: %v", err)
		}
	}()
	seq := int(p.sequence.Add(1))
	instance, target := p.pick(r, seq)
	p.countRequest()
	if instance == "B" {
		p.waitForRestart(seq)
	}

	body, status, err := readRequestBody(w, r)
	if err != nil {
		p.writeRequestJournal(requestLogEntry{
			Seq: seq, Method: r.Method, Path: r.URL.Path, Instance: instance, Status: status,
		})
		http.Error(w, http.StatusText(status), status)
		return
	}

	started := time.Now()
	resp, err := p.roundTrip(r, body, target)
	served := instance
	retried := false
	if err != nil && isDialError(err) {
		other := p.a
		served = "A"
		if target == p.a {
			other = p.b
			served = "B"
		}
		resp, err = p.roundTrip(r, body, other)
		retried = true
	}
	if err == nil && p.watchFallback && resp.StatusCode == http.StatusNotFound && isWatchRequest(r) {
		other, otherName := p.b, "B"
		if target == p.b {
			other, otherName = p.a, "A"
		}
		if second, secondErr := p.roundTrip(r, body, other); secondErr == nil {
			resp.Body.Close()
			resp, served, retried = second, otherName, true
		}
	}
	headerMS := time.Since(started).Milliseconds()
	p.recordHeaderTime(headerMS)
	p.restartAfterRequest(seq)
	if err != nil {
		p.recordBadGateway()
		p.writeRequestJournal(requestLogEntry{
			Seq: seq, Method: r.Method, Path: r.URL.Path, Instance: instance, Served: "",
			Status: http.StatusBadGateway, Retried: retried, HeaderMS: headerMS,
		})
		http.Error(w, http.StatusText(http.StatusBadGateway), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	p.recordServed(served, seq)
	// Запись журнала — до ответа клиенту: клиент, получивший заголовки, уже видит её в журнале.
	p.writeRequestJournal(requestLogEntry{
		Seq: seq, Method: r.Method, Path: r.URL.Path, Instance: instance, Served: served,
		Status: resp.StatusCode, Retried: retried, HeaderMS: headerMS,
	})
	copyHeaders(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if _, err := io.Copy(flushWriter{writer: w}, resp.Body); err != nil {
		p.writeJournal(copyJournalEntry{Event: "copyFailed", Seq: seq, Served: served, Error: err.Error()})
		if !errors.Is(err, context.Canceled) && !errors.Is(r.Context().Err(), context.Canceled) {
			p.recordBadGateway()
		}
	}
}

// pick выбирает экземпляр. В режиме switchReset сброс стенда открывает новый тест: первый сброс — A,
// второй — B и так далее; запросы до первого сброса идут на A.
func (p *alternator) pick(r *http.Request, seq int) (string, *url.URL) {
	odd := seq%2 == 1
	if p.switchMode == switchReset {
		n := p.resets.Load()
		if r.Method == http.MethodPost && r.URL.Path == "/test/reset" {
			n = p.resets.Add(1)
		}
		odd = n == 0 || n%2 == 1
	}
	if odd {
		return "A", p.a
	}
	return "B", p.b
}

func (p *alternator) serveControl(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/control/b/stop", "/control/b/start", "/control/b/pause", "/control/b/resume":
	default:
		return false
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "нужен POST", http.StatusMethodNotAllowed)
		return true
	}
	if p.supervisor == nil {
		http.Error(w, "управление B не настроено", http.StatusServiceUnavailable)
		return true
	}
	var err error
	switch r.URL.Path {
	case "/control/b/stop":
		err = p.supervisor.stop()
	case "/control/b/start":
		err = p.supervisor.start()
	case "/control/b/pause":
		err = p.supervisor.pause()
	case "/control/b/resume":
		err = p.supervisor.resume()
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	w.WriteHeader(http.StatusNoContent)
	return true
}

func readRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, int, error) {
	if r.Body == nil {
		return nil, 0, nil
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodySize))
	if err == nil {
		return body, 0, nil
	}
	var maxBytesError *http.MaxBytesError
	if errors.As(err, &maxBytesError) {
		return nil, http.StatusRequestEntityTooLarge, err
	}
	return nil, http.StatusBadRequest, err
}

func (p *alternator) roundTrip(r *http.Request, body []byte, target *url.URL) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.URL.Scheme = target.Scheme
	req.URL.Host = target.Host
	req.Host = ""
	req.RequestURI = ""
	removeHopByHopHeaders(req.Header)
	req.TransferEncoding = nil
	req.ContentLength = int64(len(body))
	req.Body = io.NopCloser(bytes.NewReader(body))
	if len(body) == 0 {
		req.Body = http.NoBody
	}
	return p.transport.RoundTrip(req)
}

// PUT /stream/{clientId}/watch — подписка потока событий
func isWatchRequest(r *http.Request) bool {
	if r.Method != http.MethodPut {
		return false
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	return len(parts) == 3 && parts[0] == "stream" && parts[1] != "" && parts[2] == "watch"
}

func isDialError(err error) bool {
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return false
	}
	var operationError *net.OpError
	if errors.As(err, &operationError) && operationError.Op == "dial" {
		return true
	}
	return errors.Is(err, syscall.ECONNREFUSED)
}

var hopByHopHeaders = []string{
	"Connection",
	"Keep-Alive",
	"Proxy-Authenticate",
	"Proxy-Authorization",
	"Proxy-Connection",
	"Te",
	"Trailer",
	"Transfer-Encoding",
	"Upgrade",
}

func removeHopByHopHeaders(header http.Header) {
	for _, value := range header.Values("Connection") {
		for _, name := range strings.Split(value, ",") {
			header.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range hopByHopHeaders {
		header.Del(name)
	}
}

func copyHeaders(destination, source http.Header) {
	source = source.Clone()
	removeHopByHopHeaders(source)
	for name, values := range source {
		for _, value := range values {
			destination.Add(name, value)
		}
	}
}

type flushWriter struct {
	writer http.ResponseWriter
}

func (w flushWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	if flusher, ok := w.writer.(http.Flusher); ok {
		flusher.Flush()
	}
	return n, err
}

func (p *alternator) countRequest() {
	p.statsMu.Lock()
	p.total++
	p.statsMu.Unlock()
}

func (p *alternator) recordServed(instance string, seq int) {
	p.statsMu.Lock()
	defer p.statsMu.Unlock()
	if instance == "A" {
		p.aRequests++
		return
	}
	p.bRequests++
	if p.restartAtSeq != nil && seq > *p.restartAtSeq {
		p.bAfterRestart++
	}
}

func (p *alternator) recordHeaderTime(headerMS int64) {
	p.statsMu.Lock()
	if headerMS > p.maxHeaderMS {
		p.maxHeaderMS = headerMS
	}
	p.statsMu.Unlock()
}

func (p *alternator) recordBadGateway() {
	p.statsMu.Lock()
	p.badGateway++
	p.statsMu.Unlock()
}

func (p *alternator) restartAfterRequest(seq int) {
	if p.supervisor == nil || p.restartAfter <= 0 || seq != p.restartAfter {
		return
	}
	p.statsMu.Lock()
	if p.restartAtSeq != nil {
		p.statsMu.Unlock()
		return
	}
	p.restartAtSeq = new(int)
	*p.restartAtSeq = seq
	p.restartDone = make(chan struct{})
	done := p.restartDone
	p.statsMu.Unlock()
	p.writeJournal(restartJournalEntry{Event: "restart", Instance: "B", AtSeq: seq})
	go func() {
		if err := p.supervisor.restart(); err != nil {
			log.Printf("перезапуск B: %v", err)
			p.statsMu.Lock()
			p.restartFailed = true
			p.statsMu.Unlock()
			p.writeJournal(restartJournalEntry{Event: "restartFailed", Instance: "B", AtSeq: seq})
		}
		close(done)
	}()
}

func (p *alternator) waitForRestart(seq int) {
	p.statsMu.Lock()
	var done chan struct{}
	if p.restartAtSeq != nil && seq > *p.restartAtSeq {
		done = p.restartDone
	}
	p.statsMu.Unlock()
	if done != nil {
		<-done
	}
}

func (p *alternator) writeRequestJournal(entry requestLogEntry) {
	p.writeJournal(entry)
}

func (p *alternator) writeJournal(entry any) {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if err := p.logEncoder.Encode(entry); err != nil {
		log.Printf("запись журнала: %v", err)
	}
}

func (p *alternator) writeSummary(path string) error {
	if path == "" {
		return nil
	}
	p.summaryMu.Lock()
	defer p.summaryMu.Unlock()
	p.statsMu.Lock()
	value := summary{
		Total: p.total,
		ByInstance: map[string]int{
			"A": p.aRequests,
			"B": p.bRequests,
		},
		RestartAtSeq:  p.restartAtSeq,
		BAfterRestart: p.bAfterRestart,
		BadGateway:    p.badGateway,
		MaxHeaderMS:   p.maxHeaderMS,
		RestartFailed: p.restartFailed,
	}
	p.statsMu.Unlock()
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".summary-*.json")
	if err != nil {
		return err
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(0o644); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func (p *alternator) Close() error {
	p.transport.CloseIdleConnections()
	p.statsMu.Lock()
	done := p.restartDone
	p.statsMu.Unlock()
	if done != nil {
		<-done
	}
	var err error
	if p.supervisor != nil {
		err = p.supervisor.stop()
	}
	if p.logFile != nil {
		err = errors.Join(err, p.logFile.Close())
	}
	return err
}
