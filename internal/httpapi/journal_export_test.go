package httpapi

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	events "configurator-backend/gen/ngp/axxonsoft/bl/events"
	"configurator-backend/internal/index"
	"configurator-backend/internal/journal"
	"configurator-backend/internal/kinds"
	"configurator-backend/internal/ngp"
	"configurator-backend/internal/problem"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

var exportNow = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

// exportLog фиксирует порядок событий выгрузки: чтение порций, запись
// ответа и вызов аудита.
type exportLog struct {
	mu     sync.Mutex
	steps  []string
	audits [][2]string
}

func (l *exportLog) add(step string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.steps = append(l.steps, step)
}

func (l *exportLog) InjectJournalExport(_ context.Context, start, end string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.steps = append(l.steps, "audit")
	l.audits = append(l.audits, [2]string{start, end})
	return nil
}

func (l *exportLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.steps)
}

type exportWriter struct {
	http.ResponseWriter
	log *exportLog
}

func (w exportWriter) WriteHeader(code int) {
	w.log.add("header")
	w.ResponseWriter.WriteHeader(code)
}

func (w exportWriter) Flush() {
	w.ResponseWriter.(http.Flusher).Flush()
}

func journalEvent(t *testing.T, id string, at time.Time, text string) *events.Event {
	t.Helper()
	body, err := anypb.New(&events.AuditEvent{
		Guid: id, Timestamp: at.Format(time.RFC3339Nano),
		User: &events.AuditEvent_UserInfo{Name: "operator"}, IpAddress: "192.0.2.10",
	})
	if err != nil {
		t.Fatal(err)
	}
	return &events.Event{EventType: events.EEventType_ET_Audit, Body: body, Localization: &events.Localization{Text: text}}
}

func exportHandler(t *testing.T, backend journalBackend, log *exportLog, zone string) http.Handler {
	t.Helper()
	idx := journalHTTPIndex(t)
	reader := journal.Reader{Events: backend, Index: journalIndexFunc(func() *index.Index { return idx })}
	location := func(context.Context) (*time.Location, error) { return time.LoadLocation(zone) }
	handler := exportJournal(reader, backend, log, tokenSessions("journal-user"), kinds.Default(), location,
		func() time.Time { return exportNow })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(exportWriter{w, log}, r)
	})
}

func exportResponse(t *testing.T, backend journalBackend, log *exportLog, query string) *httptest.ResponseRecorder {
	t.Helper()
	res := httptest.NewRecorder()
	exportHandler(t, backend, log, "Europe/Moscow").ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/journal/export"+query, nil))
	return res
}

func allowedBackend(read func(ngp.EventQuery, func(ngp.EventPortion) error) error) journalBackend {
	return journalBackend{permissions: ngp.GlobalPermissions{UnrestrictedAccess: ngp.UnrestrictedYes}, read: read}
}

func portions(items ...[]*events.Event) func(ngp.EventQuery, func(ngp.EventPortion) error) error {
	return func(_ ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		for _, portion := range items {
			if err := consume(ngp.EventPortion{Items: portion}); err != nil {
				return err
			}
		}
		return nil
	}
}

// csvLines проверяет BOM и CRLF и возвращает строки файла.
func csvLines(t *testing.T, body string) []string {
	t.Helper()
	if !strings.HasPrefix(body, "\ufeff") {
		t.Fatalf("нет BOM: %q", body)
	}
	if !strings.HasSuffix(body, "\r\n") || strings.Contains(strings.ReplaceAll(body, "\r\n", ""), "\n") {
		t.Fatalf("строки не через CRLF: %q", body)
	}
	return strings.Split(strings.TrimSuffix(strings.TrimPrefix(body, "\ufeff"), "\r\n"), "\r\n")
}

func TestCSVHeaderByLang(t *testing.T) {
	backend := allowedBackend(portions([]*events.Event{journalEvent(t, "c1", exportNow.Add(-time.Minute), "Вход")}))
	res := exportResponse(t, backend, &exportLog{}, "")
	if res.Code != http.StatusOK {
		t.Fatalf("ответ %d %s", res.Code, res.Body)
	}
	if got := res.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	// Имя файла — время запроса в поясе выгрузки (умолчание — пояс /me).
	if got := res.Header().Get("Content-Disposition"); got != `attachment; filename="journal-20261212-1300.csv"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	lines := csvLines(t, res.Body.String())
	if want := "ID,Случилось,Записано,Группа,Код события,Событие,Объект,ID объекта,Кто,IP-адрес,Было → стало,Описание"; lines[0] != want {
		t.Fatalf("заголовок ru = %q", lines[0])
	}
	if want := "c1,2026-12-12T12:59:00+03:00,2026-12-12T12:59:00+03:00,Аудит,audit,Аудит,,,operator,192.0.2.10,,Вход"; lines[1] != want {
		t.Fatalf("строка ru = %q,\nожидали %q", lines[1], want)
	}

	res = exportResponse(t, backend, &exportLog{}, "?lang=en&delimiter=%3B")
	lines = csvLines(t, res.Body.String())
	if want := "ID;Occurred;Recorded;Group;Event code;Event;Object;Object ID;Who;IP address;Change;Description"; lines[0] != want {
		t.Fatalf("заголовок en = %q", lines[0])
	}
	if fields := strings.Split(lines[1], ";"); fields[3] != "Audit" {
		t.Fatalf("группа en = %q", fields[3])
	}

	for _, query := range []string{"?lang=de", "?delimiter=%7C"} {
		res := exportResponse(t, backend, &exportLog{}, query)
		requireJournalProblem(t, res, http.StatusUnprocessableEntity, problem.CodeValidationFailed)
	}
	res = exportResponse(t, backend, &exportLog{}, "?level=audit")
	if p := requireJournalProblem(t, res, http.StatusUnprocessableEntity, problem.CodeNotSupported); p.Field != "level" {
		t.Fatalf("field = %q", p.Field)
	}
}

func TestCSVTimeWithOffset(t *testing.T) {
	at := time.Date(2026, 12, 12, 9, 2, 5, 700000000, time.UTC)
	backend := allowedBackend(portions([]*events.Event{journalEvent(t, "c1", at, "x")}))
	res := exportResponse(t, backend, &exportLog{}, "?tz=Asia/Tokyo")
	fields := strings.Split(csvLines(t, res.Body.String())[1], ",")
	if fields[1] != "2026-12-12T18:02:05+09:00" || fields[2] != fields[1] {
		t.Fatalf("время = %q, %q", fields[1], fields[2])
	}
	parsed, err := time.Parse(time.RFC3339, fields[1])
	if err != nil || !parsed.Equal(at.Truncate(time.Second)) {
		t.Fatalf("мгновение %v, ожидали %v (%v)", parsed, at, err)
	}
	res = exportResponse(t, backend, &exportLog{}, "?tz=UTC")
	if got := strings.Split(csvLines(t, res.Body.String())[1], ",")[1]; got != "2026-12-12T09:02:05+00:00" {
		t.Fatalf("время UTC = %q", got)
	}
}

func TestCSVFormulaEscape(t *testing.T) {
	backend := allowedBackend(portions([]*events.Event{
		journalEvent(t, "c3", exportNow.Add(-1*time.Second), "=SUM(A1)"),
		journalEvent(t, "c2", exportNow.Add(-2*time.Second), "-1, \"два\""),
		journalEvent(t, "c1", exportNow.Add(-3*time.Second), "@cmd;x"),
	}))
	res := exportResponse(t, backend, &exportLog{}, "?delimiter=%3B")
	lines := csvLines(t, res.Body.String())
	want := []string{`'=SUM(A1)`, `"'-1, ""два"""`, `"'@cmd;x"`}
	for i, line := range lines[1:] {
		if !strings.HasSuffix(line, ";"+want[i]) {
			t.Errorf("строка %d = %q, ожидали описание %s", i+1, line, want[i])
		}
	}
}

// Первая строка доходит до клиента, пока NGP ещё не отдал следующую порцию.
func TestCSVStreamsWithoutBuffer(t *testing.T) {
	firstRow := make(chan struct{})
	backend := allowedBackend(func(q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		if err := consume(ngp.EventPortion{Items: []*events.Event{
			journalEvent(t, "c3", exportNow.Add(-1*time.Second), "первая"),
			journalEvent(t, "c2", exportNow.Add(-2*time.Second), "вторая"),
		}}); err != nil {
			return err
		}
		select {
		case <-firstRow:
		case <-time.After(5 * time.Second):
			return errors.New("клиент не получил первую строку до конца чтения")
		}
		return consume(ngp.EventPortion{Items: []*events.Event{journalEvent(t, "c1", exportNow.Add(-3*time.Second), "третья")}})
	})
	server := httptest.NewServer(exportHandler(t, backend, &exportLog{}, "UTC"))
	defer server.Close()
	res, err := http.Get(server.URL + "/journal/export")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	for _, want := range []string{"ID,", "c3,"} {
		line, err := reader.ReadString('\n')
		if err != nil || !strings.HasPrefix(strings.TrimPrefix(line, "\ufeff"), want) {
			t.Fatalf("строка %q (%v), ожидали начало %q", line, err, want)
		}
	}
	close(firstRow)
	rest, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(rest), "c2,") || !strings.Contains(string(rest), "\r\nc1,") {
		t.Fatalf("остаток файла = %q", rest)
	}
}

func TestJexportAfterFirstPacket(t *testing.T) {
	log := &exportLog{}
	backend := allowedBackend(func(q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		log.add("portion")
		return consume(ngp.EventPortion{Items: []*events.Event{journalEvent(t, "c1", exportNow.Add(-time.Second), "x")}})
	})
	res := exportResponse(t, backend, log, "?from=2026-12-12T09:00:00Z")
	if res.Code != http.StatusOK {
		t.Fatalf("ответ %d %s", res.Code, res.Body)
	}
	if steps := log.snapshot(); !slices.Equal(steps, []string{"portion", "header", "audit"}) {
		t.Fatalf("порядок = %v, ожидали чтение, заголовки, аудит", steps)
	}
	if got := log.audits[0]; got != [2]string{"2026-12-12T12:00:00+03:00", "2026-12-12T13:00:00+03:00"} {
		t.Fatalf("диапазон аудита = %v", got)
	}

	// Пустой отбор — тоже выгрузка: файл из заголовка и запись аудита.
	log = &exportLog{}
	res = exportResponse(t, allowedBackend(portions()), log, "")
	if lines := csvLines(t, res.Body.String()); len(lines) != 1 || len(log.audits) != 1 || log.audits[0][0] != "" {
		t.Fatalf("пустой отбор: строки %q, аудит %v", lines, log.audits)
	}

	// Отказ до первого байта — 503 без аудита (В-162, В-164).
	log = &exportLog{}
	res = exportResponse(t, allowedBackend(func(ngp.EventQuery, func(ngp.EventPortion) error) error {
		return status.Error(codes.Unavailable, "узел недоступен")
	}), log, "")
	assertJournalUnavailable(t, res)
	if len(log.audits) != 0 {
		t.Fatalf("аудит при отказе до начала: %v", log.audits)
	}
}

// Верхняя граница — момент запроса: запись jexport, сделанная после
// начала ответа, в файл не попадает, даже если NGP её уже видит.
func TestJexportNotInFile(t *testing.T) {
	var until time.Time
	backend := allowedBackend(func(q ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		until = q.Until
		return consume(ngp.EventPortion{Items: []*events.Event{
			journalEvent(t, "jexport", exportNow.Add(time.Millisecond), "Выгрузка журнала"),
			journalEvent(t, "c1", exportNow, "на границе"),
		}})
	})
	res := exportResponse(t, backend, &exportLog{}, "?to=2027-01-01T00:00:00Z")
	if want := exportNow.Add(time.Microsecond); !until.Equal(want) {
		t.Fatalf("Until = %v, ожидали %v", until, want)
	}
	lines := csvLines(t, res.Body.String())
	if len(lines) != 2 || !strings.HasPrefix(lines[1], "c1,") {
		t.Fatalf("строки = %q", lines)
	}
}

func TestUnknownTZ422(t *testing.T) {
	backend := allowedBackend(func(ngp.EventQuery, func(ngp.EventPortion) error) error {
		t.Fatal("журнал читается при неизвестном поясе")
		return nil
	})
	for _, zone := range []string{"Mars/Base", "Local"} {
		log := &exportLog{}
		res := exportResponse(t, backend, log, "?tz="+zone)
		if p := requireJournalProblem(t, res, http.StatusUnprocessableEntity, problem.CodeValidationFailed); p.Field != "tz" {
			t.Fatalf("field = %q", p.Field)
		}
		if len(log.audits) != 0 {
			t.Fatal("аудит при отказе")
		}
	}
}

func TestExportNoJournalRight403(t *testing.T) {
	log := &exportLog{}
	res := exportResponse(t, journalBackend{}, log, "")
	requireJournalProblem(t, res, http.StatusForbidden, problem.CodePermissionDenied)
	if len(log.audits) != 0 {
		t.Fatal("аудит без права")
	}
}

// Отказ NGP после начала ответа обрывает его без завершающего фрагмента:
// клиент видит неполный файл, а не полный под видом целого (В-162).
func TestCSVBreaksAfterStart(t *testing.T) {
	backend := allowedBackend(func(_ ngp.EventQuery, consume func(ngp.EventPortion) error) error {
		if err := consume(ngp.EventPortion{Items: []*events.Event{
			journalEvent(t, "c2", exportNow.Add(-1*time.Second), "x"),
			journalEvent(t, "c1", exportNow.Add(-2*time.Second), "y"),
		}}); err != nil {
			return err
		}
		return status.Error(codes.Internal, "поток оборвался")
	})
	log := &exportLog{}
	server := httptest.NewServer(exportHandler(t, backend, log, "UTC"))
	defer server.Close()
	res, err := http.Get(server.URL + "/journal/export")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || err == nil {
		t.Fatalf("ответ %d, ошибка чтения %v, тело %q: ожидали обрыв", res.StatusCode, err, body)
	}
	if len(log.audits) != 1 {
		t.Fatalf("аудит оборванной выгрузки: %v", log.audits)
	}
}

type auditFunc func(context.Context) error

func (f auditFunc) InjectJournalExport(ctx context.Context, _, _ string) error { return f(ctx) }

// Клиент закрыл соединение сразу после начала файла: запись аудита всё равно
// уходит в NGP, но со своим сроком (В-164).
func TestJexportSurvivesClientCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	called := false
	audit := auditFunc(func(auditCtx context.Context) error {
		called = true
		cancel()
		if err := auditCtx.Err(); err != nil {
			t.Errorf("запись аудита отменена вместе с запросом: %v", err)
		}
		if _, ok := auditCtx.Deadline(); !ok {
			t.Error("у записи аудита нет своего срока")
		}
		return nil
	})
	idx := journalHTTPIndex(t)
	backend := allowedBackend(portions([]*events.Event{journalEvent(t, "c1", exportNow.Add(-time.Second), "x")}))
	handler := exportJournal(journal.Reader{Events: backend, Index: journalIndexFunc(func() *index.Index { return idx })},
		backend, audit, tokenSessions("journal-user"), kinds.Default(), nil, func() time.Time { return exportNow })
	func() {
		// Обрыв начатого ответа — panic(http.ErrAbortHandler), её ловит net/http.
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				panic(v)
			}
		}()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/journal/export?tz=UTC", nil))
	}()
	if !called {
		t.Fatal("запись аудита не вызвана")
	}
}

func TestCSVUnavailable(t *testing.T) {
	const nodeB = "20000002-0000-4000-8000-000000000000"
	const nodeC = "20000003-0000-4000-8000-000000000000"
	full := journalHTTPIndex(t,
		index.Node{UID: nodeC, ID: nodeC, Allocated: true, State: "STARTED"},
		index.Node{UID: nodeB, ID: nodeB, Allocated: true, State: "STARTED"},
	)
	partial := full.WithStatus(nodeB, index.Status{Link: "offline"}).WithStatus(nodeC, index.Status{Link: "unknown"})
	entry := journalEvent(t, "row", exportNow.Add(-time.Minute), "audit")
	natural := "server:" + nodeB + ", server:" + nodeC
	for _, tc := range []struct {
		name, flag, want string
		idx              *index.Index
		items            []*events.Event
	}{
		{name: "с записями", want: natural, idx: partial, items: []*events.Event{entry}},
		{name: "без записей", want: natural, idx: partial},
		{name: "без узлов на связи", want: "server:" + journalNode + ", " + natural, idx: partial.WithStatus(journalNode, index.Status{Link: "offline"})},
		{name: "метка заменяет список", flag: `[{"what":"cluster","id":"stand","reason":"проверка"}]`, want: "cluster:stand", idx: partial, items: []*events.Event{entry}},
		{name: "метка снята", want: natural, idx: partial},
		{name: "все на связи", idx: full},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := allowedBackend(portions(tc.items))
			reader := journal.Reader{Events: backend, Index: staticIndexSource{idx: tc.idx}}
			handler := exportJournal(reader, backend, &exportLog{}, tokenSessions("journal-user"), kinds.Default(), nil,
				func() time.Time { return exportNow })
			flags := &memFlags{unavailable: []byte(tc.flag)}
			rec := doReq(WithStandState(handler, flags, true), http.MethodGet, "/journal/export?tz=UTC", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("ответ %d %s", rec.Code, rec.Body)
			}
			// Result фиксирует заголовки, отправленные с WriteHeader.
			header := rec.Result().Header
			if got := header.Get("X-Unavailable"); got != tc.want || (tc.want == "" && len(header.Values("X-Unavailable")) != 0) {
				t.Errorf("X-Unavailable = %q, ожидали %q", got, tc.want)
			}
			if rows := len(csvLines(t, rec.Body.String())) - 1; rows != len(tc.items) {
				t.Errorf("строк CSV = %d, ожидали %d", rows, len(tc.items))
			}
		})
	}
}
