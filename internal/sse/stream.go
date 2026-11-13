// Пакет sse отдаёт поток событий GET /stream (SSE) по контракту consolem.
package sse

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/romarus-top/configurator-backend/internal/problem"
)

// Options — настройки потока.
type Options struct {
	// Keepalive — период строки-комментария «: keepalive»; 0 — не слать.
	Keepalive time.Duration
	// Now — часы; по умолчанию time.Now.
	Now func() time.Time
	// NewClientID — выдаёт clientId потока; по умолчанию 16 случайных байт в hex.
	NewClientID func() string
	// WatchMax — предел числа id в параметре watch (limits.watchMax); 0 — не проверять.
	WatchMax int
}

// RandomClientID — 16 случайных байт в hex.
func RandomClientID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// countWatch считает непустые части списка через запятую (как .filter(Boolean)).
func countWatch(q string) int {
	n := 0
	for _, part := range strings.Split(q, ",") {
		if part != "" {
			n++
		}
	}
	return n
}

// Handler обслуживает GET /stream. Формат — ../consolem/api/server.js:1155:
// строки id: и data: без event:. Параметр watch в 0.0 не даёт событий, но предел WatchMax судится до открытия.
func Handler(o Options) http.Handler {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.NewClientID == nil {
		o.NewClientID = RandomClientID
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			// Отдельного кода внутренней ошибки в ProblemCode нет; NOT_SUPPORTED точнее
			// всего называет причину: сервер не умеет отдавать поток.
			problem.Write(w, problem.New(http.StatusInternalServerError, problem.CodeNotSupported,
				"сервер не поддерживает поток: нет http.Flusher"))
			return
		}
		// Предел судится до открытия потока: ../consolem/api/server.js:5198-5201.
		// События по watch в 0.0 не идут.
		if o.WatchMax > 0 {
			if n := countWatch(r.URL.Query().Get("watch")); n > o.WatchMax {
				p := problem.New(http.StatusUnprocessableEntity, problem.CodeValidationFailed,
					fmt.Sprintf("в параметре watch %d идентификаторов, больше, чем watchMax (%d)", n, o.WatchMax))
				p.Field = "watch"
				problem.Write(w, p)
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fl.Flush()

		seq := 0
		send := func(msg map[string]any) bool {
			seq++
			id := fmt.Sprint(seq)
			msg["id"] = id
			msg["at"] = o.Now().UTC().Format(time.RFC3339)
			data, _ := json.Marshal(msg)
			if _, err := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", id, data); err != nil {
				return false
			}
			fl.Flush()
			return true
		}
		if !send(map[string]any{"type": "stream.hello", "clientId": o.NewClientID()}) {
			return
		}
		if r.Header.Get("Last-Event-ID") != "" {
			if !send(map[string]any{"type": "stream.reset"}) {
				return
			}
		}
		var tick <-chan time.Time
		if o.Keepalive > 0 {
			t := time.NewTicker(o.Keepalive)
			defer t.Stop()
			tick = t.C
		}
		for {
			select {
			case <-r.Context().Done():
				return
			case <-tick:
				if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
					return
				}
				fl.Flush()
			}
		}
	})
}
