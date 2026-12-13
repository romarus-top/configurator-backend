package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"time"

	"configurator-backend/internal/problem"
	"configurator-backend/internal/standreset"
)

// Прогрев и частичный ответ стенда (Т10, план доводки пина c7fa9de).
//
// POST /test/warmup {seconds}: следующие seconds секунд чтения индекса отвечают 503, как бэкенд,
// который запускается (../consolem/api/openapi.json, testWarmup; запрос 174500Z).
// POST /test/partial {unavailable}: пока список не пустой, ответы 200 списка объектов и дерева
// несут unavailable (testPartial, контракт 0.65.0). Журнал применяет метку в своих
// обработчиках, чтобы сохранять поток CSV. Образец — ../consolem/api/server.js:6482-6490,
// :7171-7175, :7194.
//
// Флаги живут в состоянии стенда (поддельный NGP или запись SharedKV), а не в памяти экземпляра:
// приёмка идёт через чередователь двух экземпляров, и чтение после /test/warmup может прийти
// на другой экземпляр.

// warmReads — чтения индекса, которые прогрев отвечает 503 (server.js:629, WARM_READS).
var warmReads = map[string]bool{"listUnits": true, "getUnit": true, "getTreeChildren": true, "getTreePaths": true}

// partialReads — чтения, ответ 200 которых несёт unavailable (server.js:632, PARTIAL_READS); GET /units/{uid} — нет.
var partialReads = map[string]bool{"listUnits": true, "getTreeChildren": true, "getTreePaths": true}

// maxWarmupSeconds — предел seconds в TestWarmupRequest.
const maxWarmupSeconds = 3600

func (t TestSupport) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t TestSupport) warmup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Seconds any `json:"seconds"`
	}
	if field, err := decodeStrict(w, r, &req); err != nil {
		problem.Write(w, invalid(field, "тело не подходит под TestWarmupRequest: "+err.Error()))
		return
	}
	if req.Seconds == nil {
		problem.Write(w, invalid("/seconds", "нужно seconds"))
		return
	}
	// Строка "1" в json.Number тоже разбирается, поэтому тип проверяется явно.
	number, ok := req.Seconds.(json.Number)
	seconds, err := strconv.ParseInt(number.String(), 10, 64)
	if !ok || err != nil || seconds < 0 || seconds > maxWarmupSeconds {
		problem.Write(w, invalid("/seconds", fmt.Sprintf("seconds — целое от 0 до %d", maxWarmupSeconds)))
		return
	}
	until := t.now().Add(time.Duration(seconds) * time.Second).UTC()
	if err := t.Flags.Warmup(r.Context(), until); err != nil {
		slog.Warn("прогрев стенда не записан", "error", err)
		problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "прогрев стенда не записан"))
		return
	}
	writeHandlerJSON(w, map[string]string{"until": until.Format(time.RFC3339Nano)})
}

// sourceUnavailable — SourceUnavailable: what и id обязательны и не пусты, reason — строка, других полей нет.
type sourceUnavailable struct {
	What   *string `json:"what"`
	ID     *string `json:"id"`
	Reason *string `json:"reason,omitempty"`
}

func (t TestSupport) partial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Unavailable *[]json.RawMessage `json:"unavailable"`
	}
	if field, err := decodeStrict(w, r, &req); err != nil {
		problem.Write(w, invalid(field, "тело не подходит под TestPartialRequest: "+err.Error()))
		return
	}
	if req.Unavailable == nil {
		problem.Write(w, invalid("/unavailable", "нужен список unavailable"))
		return
	}
	var list bytes.Buffer
	for i, raw := range *req.Unavailable {
		var item sourceUnavailable
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		at := fmt.Sprintf("/unavailable/%d", i)
		if err := dec.Decode(&item); err != nil {
			problem.Write(w, invalid(at, "строка не подходит под SourceUnavailable: "+err.Error()))
			return
		}
		if item.What == nil || *item.What == "" {
			problem.Write(w, invalid(at+"/what", "нужно what"))
			return
		}
		if item.ID == nil || *item.ID == "" {
			problem.Write(w, invalid(at+"/id", "нужен id"))
			return
		}
		// Строка — как прислал клиент (порядок ключей тоже): эталон отдаёт её клоном (server.js:6488).
		if list.Len() == 0 {
			list.WriteByte('[')
		} else {
			list.WriteByte(',')
		}
		_ = json.Compact(&list, raw)
	}
	if list.Len() > 0 {
		list.WriteByte(']')
	}
	if err := t.Flags.Partial(r.Context(), json.RawMessage(list.Bytes())); err != nil {
		slog.Warn("частичный ответ стенда не записан", "error", err)
		problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "частичный ответ стенда не записан"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decodeStrict разбирает тело в v без лишних полей и без данных после объекта; field — поле ошибки типа.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any) (string, error) {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		var ute *json.UnmarshalTypeError
		if errors.As(err, &ute) && ute.Field != "" {
			return "/" + ute.Field, err
		}
		return "", err
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", errors.New("после JSON-объекта лишние данные")
	}
	return "", nil
}

// standFlagsRead применяет флаги стенда к чтению индекса op: прогрев — 503 до обработчика,
// частичный ответ — unavailable в ответе 200. Без флагов — обработчик как есть.
func standFlagsRead(w http.ResponseWriter, r *http.Request, op string, h http.Handler) {
	state := standState(r.Context())
	if r.Method == http.MethodGet && warmReads[op] && !state.warmUntil.IsZero() {
		if left := time.Until(state.warmUntil); left > 0 {
			sec := max(1, int(math.Ceil(left.Seconds())))
			problem.Write(w, startingProblem("Бэкенд запускается: индекс ещё не готов", sec))
			return
		}
	}
	if r.Method != http.MethodGet || !partialReads[op] || len(state.unavailable) == 0 {
		h.ServeHTTP(w, r)
		return
	}
	rec := &bufferedResponse{header: http.Header{}}
	h.ServeHTTP(rec, r)
	body := rec.body.Bytes()
	if rec.status() == http.StatusOK {
		body = withUnavailable(body, state.unavailable)
	}
	for k, v := range rec.header {
		w.Header()[k] = v
	}
	w.Header().Del("Content-Length")
	w.WriteHeader(rec.status())
	_, _ = w.Write(body)
}

// startingProblem — 503 старта: Retry-After и params.reason: starting, params.retryAfter (запрос 174500Z).
func startingProblem(message string, retryAfter int) *problem.Problem {
	p := problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, message)
	p.RetryAfter = retryAfter
	p.Params = map[string]any{"reason": "starting", "retryAfter": retryAfter}
	return p
}

// withUnavailable добавляет поле unavailable в JSON-объект ответа; не объект — тело как есть.
func withUnavailable(body, unavailable json.RawMessage) []byte {
	trimmed := bytes.TrimRight(body, " \t\r\n")
	if len(trimmed) < 2 || trimmed[0] != '{' || trimmed[len(trimmed)-1] != '}' {
		return body
	}
	out := make([]byte, 0, len(trimmed)+len(unavailable)+20)
	out = append(out, trimmed[:len(trimmed)-1]...)
	if len(bytes.TrimSpace(trimmed[1:len(trimmed)-1])) > 0 {
		out = append(out, ',')
	}
	out = append(out, `"unavailable":`...)
	out = append(out, unavailable...)
	out = append(out, '}', '\n')
	return out
}

// bufferedResponse копит ответ обработчика, чтобы дописать в него unavailable.
type bufferedResponse struct {
	header http.Header
	body   bytes.Buffer
	code   int
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.code == 0 {
		b.code = http.StatusOK
	}
	return b.body.Write(p)
}
func (b *bufferedResponse) WriteHeader(code int) {
	if b.code == 0 {
		b.code = code
	}
}
func (b *bufferedResponse) status() int {
	if b.code == 0 {
		return http.StatusOK
	}
	return b.code
}

// actAs — POST /test/act-as (testActAs, контракт 0.51.0, ответ 105437Z). Пользователь сессии стенда
// лежит в его состоянии, как actAs сброса: его читают все экземпляры бакенда, и сессия запроса
// входит под ним (devLogin.Do, пароль — ActAsPasswords). Данные стенда не меняются.
func (t TestSupport) actAs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Login *string `json:"login"`
	}
	if field, err := decodeStrict(w, r, &req); err != nil {
		problem.Write(w, invalid(field, "тело не подходит под TestActAsRequest: "+err.Error()))
		return
	}
	if req.Login == nil || *req.Login == "" {
		problem.Write(w, invalid("/login", "нужен login"))
		return
	}
	if err := t.Flags.ActAs(r.Context(), *req.Login); err != nil {
		if errors.Is(err, standreset.ErrUnknownLogin) {
			problem.Write(w, problem.New(http.StatusNotFound, problem.CodeNotFound, "стенд не знает логин "+*req.Login))
			return
		}
		slog.Warn("пользователь сессии стенда не записан", "error", err)
		problem.Write(w, problem.New(http.StatusServiceUnavailable, problem.CodeUpstreamUnavailable, "пользователь сессии стенда не записан"))
		return
	}
	writeHandlerJSON(w, map[string]string{"login": *req.Login})
}
