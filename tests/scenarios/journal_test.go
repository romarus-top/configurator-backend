// Сценарии журнала этапа 4 (план docs/plans/4-журнал.md, раздел 4.3): T-CSV, T-Курсор, T-Полнота,
// T-Права, T-Адрес. Записи кладёт ручка /control/journal/insert поддельного NGP в узкое окно
// времени; отбор from/to отделяет их от набора FX.journal.
package scenarios

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/anypb"

	eventspb "configurator-backend/gen/ngp/axxonsoft/bl/events"
)

// Узлы набора one-domain, на которых подделка держит журнал (tests/fakengp/journal_fixture.go:94-95).
const (
	journalNode1 = "20000001-0000-4000-8000-000000000000"
	journalNode2 = "20000004-0000-4000-8000-000000000000"
)

const readEventsMethod = "/axxonsoft.bl.events.EventHistoryService/ReadEvents"

type journalEntry struct {
	ID       string `json:"id"`
	At       string `json:"at"`
	Kind     string `json:"kind"`
	Category string `json:"category"`
	DeviceID string `json:"deviceId"`
	Actor    string `json:"actor"`
	Text     string `json:"text"`
	Fields   *struct {
		IP string `json:"ip"`
	} `json:"fields"`
}

type journalPage struct {
	Items       []journalEntry       `json:"items"`
	NextCursor  string               `json:"nextCursor"`
	Truncated   bool                 `json:"truncated"`
	Unavailable []journalUnavailable `json:"unavailable"`
}

type journalUnavailable struct {
	What   string `json:"what"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// journalWindow — окно отбора сценария: секунды без записей набора, в прошлом (CSV режет
// отбор моментом запроса, В-164).
type journalWindow struct{ from, to time.Time }

func newJournalWindow() journalWindow {
	from := time.Now().Add(-90 * time.Minute).Truncate(time.Second)
	return journalWindow{from: from, to: from.Add(time.Minute)}
}

func (w journalWindow) at(offset time.Duration) time.Time { return w.from.Add(offset) }

func (w journalWindow) query(extra string) string {
	q := "from=" + url.QueryEscape(w.from.UTC().Format(time.RFC3339)) + "&to=" + url.QueryEscape(w.to.UTC().Format(time.RFC3339))
	if extra != "" {
		q += "&" + extra
	}
	return q
}

// newUUID — UUIDv4; crypto/rand.Read не возвращает ошибку (Go 1.24).
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// insertAudit кладёт в журнал узла запись аудита с GUID тела — он же id записи (ADR-034, п. 2).
func (s stand) insertAudit(t *testing.T, node string, at time.Time, login, ip string) string {
	t.Helper()
	guid := newUUID()
	body := &eventspb.AuditEvent{
		Guid: guid, NodeInfo: &eventspb.NodeRef{Name: node, FriendlyName: node},
		User: &eventspb.AuditEvent_UserInfo{Name: login, FriendlyName: login}, IpAddress: ip,
		Operation: eventspb.AuditEvent_AE_USER_LOGIN,
	}
	packed, err := anypb.New(body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := protojson.Marshal(&eventspb.Event{EventType: eventspb.EEventType_ET_Audit, Body: packed, Subjects: []string{"hosts/" + node}})
	if err != nil {
		t.Fatal(err)
	}
	body2 := map[string]any{"node": node, "at": at.UTC().Format(time.RFC3339Nano), "event": json.RawMessage(raw)}
	mustDo(t, http.MethodPost, s.control+"/control/journal/insert", body2, http.StatusNoContent)
	return guid
}

// insertMany кладёт n записей на каждый из двух узлов с шагом step, параллельно.
func (s stand) insertMany(t *testing.T, w journalWindow, n int, step time.Duration) {
	t.Helper()
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// t.Fatal из чужой горутины не останавливает тест: ошибки — через t.Error.
			for i := range jobs {
				at := w.at(time.Duration(i) * step)
				for _, node := range []string{journalNode1, journalNode2} {
					if err := s.tryInsertAudit(node, at); err != nil {
						t.Error(err)
					}
				}
			}
		}()
	}
	for i := range n {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
}

func (s stand) tryInsertAudit(node string, at time.Time) error {
	packed, err := anypb.New(&eventspb.AuditEvent{Guid: newUUID(), User: &eventspb.AuditEvent_UserInfo{Name: "operator"},
		Operation: eventspb.AuditEvent_AE_USER_LOGIN})
	if err != nil {
		return err
	}
	raw, err := protojson.Marshal(&eventspb.Event{EventType: eventspb.EEventType_ET_Audit, Body: packed, Subjects: []string{"hosts/" + node}})
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]any{"node": node, "at": at.UTC().Format(time.RFC3339Nano), "event": json.RawMessage(raw)})
	if err != nil {
		return err
	}
	resp, err := httpClient.Post(s.control+"/control/journal/insert", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		out, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("journal/insert: %d %s", resp.StatusCode, out)
	}
	return nil
}

func (s stand) journalControl(t *testing.T, path string, body any) {
	t.Helper()
	mustDo(t, http.MethodPost, s.control+"/control/journal/"+path, body, http.StatusNoContent)
}

// getRaw — GET с заголовками; ответ целиком.
func getRaw(t *testing.T, url string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("GET %s: тело: %v", url, err)
	}
	return resp, out
}

func journalGet(t *testing.T, base, query string) journalPage {
	t.Helper()
	// Первый запрос нового набора ролей отвечает 503, пока фильтр видимости читает его права (ФВ-1,
	// решение 3 плана): повторяем до 10 с.
	deadline := time.Now().Add(10 * time.Second)
	code, raw := do(t, http.MethodGet, base+"/journal?"+query, nil)
	for code == http.StatusServiceUnavailable && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		code, raw = do(t, http.MethodGet, base+"/journal?"+query, nil)
	}
	if code != http.StatusOK {
		t.Fatalf("GET %s/journal?%s: %d, want 200: %s", base, query, code, raw)
	}
	var page journalPage
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("GET /journal?%s: %v; %s", query, err, raw)
	}
	return page
}

func entryIDs(items []journalEntry) []string {
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	return ids
}

// walkJournal проходит отбор страницами по limit, чередуя экземпляры, и возвращает id по порядку.
func walkJournal(t *testing.T, bases []string, query string, limit int) []string {
	t.Helper()
	var ids []string
	cursor := ""
	for i := 0; ; i++ {
		q := query + fmt.Sprintf("&limit=%d", limit)
		if cursor != "" {
			q += "&cursor=" + url.QueryEscape(cursor)
		}
		page := journalGet(t, bases[i%len(bases)], q)
		ids = append(ids, entryIDs(page.Items)...)
		if page.NextCursor == "" {
			return ids
		}
		if i > 1000 {
			t.Fatal("обход журнала не закончился за 1000 страниц")
		}
		cursor = page.NextCursor
	}
}

func requireSameIDs(t *testing.T, what string, got, want []string) {
	t.Helper()
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Fatalf("%s: id %v, want %v", what, got, want)
	}
}

func problemCode(t *testing.T, raw []byte) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("Problem: %v; %s", err, raw)
	}
	return p.Code
}

func parseCSV(t *testing.T, raw []byte, delimiter rune) [][]string {
	t.Helper()
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))))
	r.Comma = delimiter
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("CSV: %v; %q", err, raw)
	}
	return rows
}

// T-CSV: весь отбор одним файлом, BOM, CRLF, заголовок по lang, время в поясе tz со смещением,
// «Кто», защита от формул; jexport виден первым в GET /journal и не попадает в файл; 422 на
// неизвестный пояс.
func TestJournalCSV(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	w := newJournalWindow()
	var want []string
	for i := range 250 {
		node := journalNode1
		if i%2 == 1 {
			node = journalNode2
		}
		want = append(want, s.insertAudit(t, node, w.at(time.Duration(i)*100*time.Millisecond), "operator", "10.0.0.1"))
	}
	formula := s.insertAudit(t, journalNode1, w.at(30*time.Second), "=HYPERLINK(1)", "10.0.0.2")
	want = append(want, formula)

	started := time.Now()
	resp, raw := getRaw(t, s.a+"/journal/export?"+w.query("tz=Asia%2FTokyo&lang=en&delimiter=%3B"), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /journal/export: %d: %s", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("Content-Type = %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename="journal-`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if !bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")) {
		t.Error("нет BOM в начале файла")
	}
	if n, crlf := bytes.Count(raw, []byte("\n")), bytes.Count(raw, []byte("\r\n")); n != crlf {
		t.Errorf("переводов строки %d, из них CRLF %d", n, crlf)
	}
	rows := parseCSV(t, raw, ';')
	if got := rows[0]; got[0] != "ID" || got[8] != "Who" || got[1] != "Occurred" {
		t.Errorf("заголовок lang=en: %v", got)
	}
	var got []string
	for _, row := range rows[1:] {
		got = append(got, row[0])
		if !strings.HasSuffix(row[1], "+09:00") {
			t.Errorf("время %q не в поясе Asia/Tokyo", row[1])
		}
		switch row[0] {
		case formula:
			if row[8] != "'=HYPERLINK(1)" {
				t.Errorf("«Кто» с формулой: %q, want апостроф впереди", row[8])
			}
		default:
			if row[8] != "operator" || row[9] != "10.0.0.1" {
				t.Errorf("строка %s: «Кто» %q, IP %q", row[0], row[8], row[9])
			}
		}
	}
	requireSameIDs(t, "CSV", got, want)

	ru := parseCSV(t, func() []byte {
		_, raw := getRaw(t, s.b+"/journal/export?"+w.query("lang=ru"), nil)
		return raw
	}(), ',')
	if ru[0][8] != "Кто" || ru[0][1] != "Случилось" {
		t.Errorf("заголовок lang=ru: %v", ru[0])
	}
	if len(ru) != len(rows) {
		t.Errorf("строк ru %d, en %d", len(ru), len(rows))
	}

	// jexport: запись первой в журнале после выгрузки, в файл не попала (В-164).
	var jexport journalEntry
	eventually(t, 5*time.Second, "jexport не появился в журнале за 5 с", func() bool {
		page := journalGet(t, s.b, "limit=5&from="+url.QueryEscape(started.Add(-time.Second).UTC().Format(time.RFC3339)))
		for _, item := range page.Items {
			if item.Kind == "jexport" {
				jexport = item
				return true
			}
		}
		return false
	})
	if first := journalGet(t, s.a, "limit=1"); len(first.Items) != 1 || first.Items[0].Kind != "jexport" {
		t.Errorf("первая запись журнала после выгрузки: %+v, want jexport", first.Items)
	}
	if slices.Contains(got, jexport.ID) {
		t.Errorf("jexport %s попал в файл", jexport.ID)
	}

	for _, query := range []string{"tz=Mars/Base", "tz=Local", "lang=de", "delimiter=|"} {
		resp, raw := getRaw(t, s.a+"/journal/export?"+query, nil)
		if resp.StatusCode != http.StatusUnprocessableEntity || problemCode(t, raw) != "VALIDATION_FAILED" {
			t.Errorf("%s: %d %s, want 422 VALIDATION_FAILED", query, resp.StatusCode, raw)
		}
	}
}

// T-Курсор: курсор одного экземпляра читается на другом; новые записи не сдвигают страницу;
// равные времена на двух узлах — без потерь и повторов; поздняя вставка позади курсора
// в текущий обход не попадает, а новое чтение её видит (К-52).
func TestJournalCursor(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	w := newJournalWindow()
	var want []string
	// По три записи на каждое из четырёх времён на обоих узлах: равные времена на двух узлах.
	for i := range 4 {
		at := w.at(time.Duration(10+i) * time.Second)
		for range 3 {
			want = append(want, s.insertAudit(t, journalNode1, at, "operator", ""))
			want = append(want, s.insertAudit(t, journalNode2, at, "operator", ""))
		}
	}
	all := walkJournal(t, []string{s.a, s.b}, w.query(""), 1)
	requireSameIDs(t, "обход по одной записи на двух экземплярах", all, want)
	if len(slices.Compact(slices.Sorted(slices.Values(all)))) != len(all) {
		t.Fatalf("повтор в обходе: %v", all)
	}
	if paged := walkJournal(t, []string{s.b, s.a}, w.query(""), 5); !slices.Equal(paged, all) {
		t.Errorf("обход по 5 даёт другой порядок: %v, по 1: %v", paged, all)
	}

	// Первая страница на A, затем новая запись новее всех и поздняя вставка в пройденную часть.
	first := journalGet(t, s.a, w.query("limit=6"))
	if first.NextCursor == "" || len(first.Items) != 6 {
		t.Fatalf("первая страница: %d записей, курсор %q", len(first.Items), first.NextCursor)
	}
	newest := s.insertAudit(t, journalNode1, w.at(50*time.Second), "operator", "")
	// Порядок — от новых к старым: запись на 13,5 с ложится в уже пройденную часть (К-52).
	late := s.insertAudit(t, journalNode2, w.at(13500*time.Millisecond), "operator", "")
	var rest []string
	cursor := first.NextCursor
	for i := 0; cursor != ""; i++ {
		page := journalGet(t, []string{s.b, s.a}[i%2], w.query("limit=6&cursor="+url.QueryEscape(cursor)))
		rest = append(rest, entryIDs(page.Items)...)
		cursor = page.NextCursor
	}
	if !slices.Equal(rest, all[6:]) {
		t.Errorf("продолжение обхода после новых записей: %v, want %v", rest, all[6:])
	}
	again := walkJournal(t, []string{s.a}, w.query(""), 100)
	if !slices.Contains(again, newest) || !slices.Contains(again, late) {
		t.Errorf("новое чтение с начала не видит новые записи: %v", again)
	}

	resp, raw := getRaw(t, s.a+"/journal?cursor=garbage", nil)
	if resp.StatusCode != http.StatusUnprocessableEntity || problemCode(t, raw) != "INVALID_CURSOR" {
		t.Errorf("негодный курсор: %d %s", resp.StatusCode, raw)
	}
}

// T-Полнота: узел в unreachable_subjects и обрыв потока — 503 с Retry-After у списка и CSV;
// узел, который не на связи до чтения, — 200 без его записей (В-170, К-54); обрыв посреди CSV —
// ответ без завершения.
func TestJournalCompleteness(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() {
		mustDo(t, http.MethodPost, s.control+"/control/node-offline", map[string]any{"node": journalNode2, "offline": false}, http.StatusNoContent)
		s.reset(t)
	})

	w := newJournalWindow()
	var node1, node2 []string
	for i := range 300 {
		at := w.at(time.Duration(i) * 100 * time.Millisecond)
		node1 = append(node1, s.insertAudit(t, journalNode1, at, "operator", ""))
		node2 = append(node2, s.insertAudit(t, journalNode2, at, "operator", ""))
	}
	all := append(slices.Clone(node1), node2...)
	requireSameIDs(t, "полный отбор", walkJournal(t, []string{s.a}, w.query(""), 1000), all)

	unavailable := func(base, path, what string) {
		t.Helper()
		resp, raw := getRaw(t, base+path, nil)
		if resp.StatusCode != http.StatusServiceUnavailable || problemCode(t, raw) != "UPSTREAM_UNAVAILABLE" || resp.Header.Get("Retry-After") != "5" {
			t.Errorf("%s: %d Retry-After=%q %s, want 503 UPSTREAM_UNAVAILABLE и Retry-After: 5", what, resp.StatusCode, resp.Header.Get("Retry-After"), raw)
		}
	}

	// Узел отвечает unreachable_subjects на первом пакете. NGP называет недоступные AP только
	// у отбора с AP (S1, docs/dev-notes/работа/stand_p4_down.out.txt:88-106), поэтому отбор —
	// по камере; отказ задан обоим узлам, чтобы не зависеть от узла камеры.
	s.journalControl(t, "node-failure", map[string]any{"node": journalNode1, "after": 0})
	s.journalControl(t, "node-failure", map[string]any{"node": journalNode2, "after": 0})
	byCamera := "deviceId=" + cameraUID
	unavailable(s.a, "/journal?"+w.query("limit=10&"+byCamera), "узел в unreachable_subjects, список")
	unavailable(s.b, "/journal/export?"+w.query(byCamera), "узел в unreachable_subjects, CSV до первого байта")
	s.reset(t)

	// Обрыв потока UNAVAILABLE посреди чтения. Порция подделки — 1000 записей
	// (tests/fakengp/events_read.go:19): у каждого узла четыре порции.
	s.insertMany(t, w, 3500, 10*time.Millisecond)
	// Страница останавливается на limit + 1 записи, а первых порций двух узлов хватило бы и на
	// limit=1000. Отбор, под который не подходит ни одна запись, вынуждает читать до обрыва.
	s.journalControl(t, "stream-failure", map[string]any{"after": 1})
	unavailable(s.a, "/journal?"+w.query("limit=1000&category=alarm"), "обрыв потока, список")

	// Обрыв после начала CSV: ответ без завершающего фрагмента. Поток CSV читает узлы
	// отдельными вызовами (ADR-034, п. 1), очередь узла — две пачки (internal/journal/reader.go,
	// Stream): ошибку после четвёртого пакета узел получит, только когда выгрузка заберёт его
	// вторую пачку, то есть уже выдаст первую. Отказ раньше дал бы законный 503 до первого байта.
	s.journalControl(t, "stream-failure", map[string]any{"after": 4})
	req, err := http.NewRequest(http.MethodGet, s.b+"/journal/export?"+w.query(""), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("CSV с обрывом: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		t.Fatalf("CSV с обрывом после начала: %d %s, want 200 и оборванное тело", resp.StatusCode, raw)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err == nil {
		t.Errorf("CSV с обрывом прочитан целиком (%d байт), want ошибку чтения тела", len(body))
	}
	s.reset(t)

	// Узел без связи до чтения: 200 без его записей.
	node1, node2 = nil, nil
	for i := range 20 {
		at := w.at(time.Duration(i) * time.Second)
		node1 = append(node1, s.insertAudit(t, journalNode1, at, "operator", ""))
		node2 = append(node2, s.insertAudit(t, journalNode2, at, "operator", ""))
	}
	mustDo(t, http.MethodPost, s.control+"/control/node-offline", map[string]any{"node": journalNode2, "offline": true}, http.StatusNoContent)
	for _, base := range []string{s.a, s.b} {
		var last []string
		var lastUnavailable []journalUnavailable
		var lastCode int
		ok := false
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			resp, raw := getRaw(t, base+"/journal?"+w.query("limit=100"), nil)
			lastCode = resp.StatusCode
			if resp.StatusCode == http.StatusOK {
				var page journalPage
				if err := json.Unmarshal(raw, &page); err != nil {
					t.Fatal(err)
				}
				last = entryIDs(page.Items)
				lastUnavailable = page.Unavailable
				// ReadEvents перестаёт отдавать записи узла сразу. Метка появляется,
				// когда снимок индекса экземпляра увидит его новое состояние.
				if slices.Contains(lastUnavailable, journalUnavailable{What: "server", ID: journalNode2, Reason: "Нет связи"}) &&
					!slices.ContainsFunc(last, func(id string) bool { return slices.Contains(node2, id) }) {
					ok = true
					break
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !ok {
			t.Fatalf("%s: последний ответ %d, id %v, unavailable %+v; ожидали 200 с меткой узла 2 и без его записей",
				base, lastCode, last, lastUnavailable)
		}
		requireSameIDs(t, base+": записи узла на связи", last, node1)
	}
	for _, base := range []string{s.a, s.b} {
		resp, raw := getRaw(t, base+"/journal/export?"+w.query(""), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: CSV при узле без связи до чтения: %d %s", base, resp.StatusCode, raw)
		}
		if header := resp.Header.Get("X-Unavailable"); !slices.Contains(strings.Split(header, ", "), "server:"+journalNode2) {
			t.Errorf("%s: в X-Unavailable не назван узел 2 без связи: %q", base, header)
		}
		if rows := parseCSV(t, raw, ','); len(rows)-1 != len(node1) {
			t.Errorf("%s: CSV при узле без связи: %d строк, want %d", base, len(rows)-1, len(node1))
		}
	}
}

// T-Права: без FEATURE_ACCESS_SYSTEM_JOURNAL — 403 у списка, каталога видов и CSV; у пользователя
// без доступа к части камер записи их детекторов и тревог скрыты, аудит виден целиком.
func TestJournalRights(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	full := journalGet(t, s.a, "limit=1000")
	if len(full.Items) == 0 {
		t.Fatal("журнал набора пуст")
	}

	actAs := func(login string) {
		t.Helper()
		mustDo(t, http.MethodPost, s.a+"/test/act-as", map[string]any{"login": login}, http.StatusOK)
	}
	actAs("commissioning") // роль «Пусконаладчик» без SYSTEM_JOURNAL
	for _, path := range []string{"/journal?limit=10", "/journal/kinds", "/journal/export"} {
		for _, base := range []string{s.a, s.b} {
			resp, raw := getRaw(t, base+path, nil)
			if resp.StatusCode != http.StatusForbidden || problemCode(t, raw) != "PERMISSION_DENIED" {
				t.Errorf("%s%s без права журнала: %d %s, want 403 PERMISSION_DENIED", base, path, resp.StatusCode, raw)
			}
		}
	}

	actAs("olga") // роль «Охрана»: журнал есть, камеры — не все
	limited := journalGet(t, s.b, "limit=1000")
	seen := map[string]bool{}
	for _, item := range limited.Items {
		seen[item.ID] = true
	}
	hidden := 0
	for _, item := range full.Items {
		switch {
		case item.Category == "audit" && !seen[item.ID]:
			t.Errorf("аудит %s скрыт от пользователя без доступа к камере", item.ID)
		case item.DeviceID != "" && item.Category != "audit" && !seen[item.ID]:
			hidden++
		}
	}
	for id := range seen {
		if !slices.ContainsFunc(full.Items, func(e journalEntry) bool { return e.ID == id }) {
			t.Errorf("пользователь с меньшими правами видит лишнюю запись %s", id)
		}
	}
	if hidden == 0 {
		t.Errorf("у olga не скрыта ни одна запись камер: %d из %d", len(limited.Items), len(full.Items))
	}
	t.Logf("olga: %d из %d записей, скрыто записей камер %d", len(limited.Items), len(full.Items), hidden)
}

// T-Адрес: вызовы NGP из запроса пользователя несут адрес клиента; клиентский X-Forwarded-For
// от недоверенного адреса его не подменяет. Правка камеры и выгрузка CSV — оба пути, jexport
// в журнале хранит адрес клиента.
func TestJournalOriginAddress(t *testing.T) {
	s := standFromEnv(t)
	s.reset(t)
	t.Cleanup(func() { s.reset(t) })

	spoof := map[string]string{"X-Forwarded-For": "203.0.113.9", "X-Real-IP": "203.0.113.10"}
	s.resetCalls(t)
	unit := s.unit(t, s.a, cameraUID)
	raw, err := json.Marshal(map[string]any{"name": "Главный вход T-Адрес"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPatch, s.a+"/units/"+cameraUID, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"`+unit.Version+`"`)
	for k, v := range spoof {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH камеры: %d %s", resp.StatusCode, out)
	}
	started := time.Now()
	if resp, raw := getRaw(t, s.b+"/journal/export?from="+url.QueryEscape(started.Add(-time.Hour).UTC().Format(time.RFC3339)), spoof); resp.StatusCode != http.StatusOK {
		t.Fatalf("CSV: %d %s", resp.StatusCode, raw)
	}

	var calls struct {
		Origins []struct {
			Method  string `json:"method"`
			Address string `json:"address"`
		} `json:"origins"`
	}
	if err := json.Unmarshal(mustDo(t, http.MethodGet, s.control+"/control/calls?details=1", nil, http.StatusOK), &calls); err != nil {
		t.Fatal(err)
	}
	methods := map[string]bool{}
	for _, call := range calls.Origins {
		methods[call.Method] = true
		if call.Address != "127.0.0.1" {
			t.Errorf("%s: адрес клиента %q, want 127.0.0.1 (адрес сокета, X-Forwarded-For не доверен)", call.Method, call.Address)
		}
	}
	for _, method := range []string{changeConfigMethod, readEventsMethod} {
		if !methods[method] {
			t.Errorf("вызов %s без x-ngp-request-origin-address; вызовы с адресом: %v", method, methods)
		}
	}

	eventually(t, 5*time.Second, "jexport с адресом клиента не появился в журнале за 5 с", func() bool {
		page := journalGet(t, s.a, "limit=5&from="+url.QueryEscape(started.Add(-time.Second).UTC().Format(time.RFC3339)))
		for _, item := range page.Items {
			if item.Kind == "jexport" {
				if item.Fields == nil || item.Fields.IP != "127.0.0.1" {
					t.Fatalf("jexport: fields %+v, want ip 127.0.0.1", item.Fields)
				}
				return true
			}
		}
		return false
	})
}
